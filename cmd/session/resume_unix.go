//go:build linux || darwin

package session

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"net"
	"os"
	"sync"
	"time"

	"github.com/apernet/quic-go"
	"github.com/creack/pty"
	"github.com/orgmio/qcsh/cmd/auth"
)

const gracePeriod = 2 * time.Minute

type registry struct {
	ctx     context.Context
	mu      sync.Mutex
	entries map[token]*terminal
	grace   time.Duration
}

type terminal struct {
	brotli  bool
	account auth.Account
	key     string
	master  *os.File
	cancel  context.CancelFunc
	timer   *time.Timer // 非空表示等待重连，由 registry.mu 保护
	in      chan []byte
	out     chan []byte
	status  chan byte
	history []byte
	total   uint64
}

func peerKey(state tls.ConnectionState) string {
	if len(state.PeerCertificates) == 0 {
		return ""
	}
	return string(state.PeerCertificates[0].RawSubjectPublicKeyInfo)
}

func (s *Server) interactive(a auth.Account, stream *quic.Stream, r request, state tls.ConnectionState) error {
	reg := &s.sessions
	ctx, cancel := context.WithCancel(reg.ctx)
	cmd := shell(ctx, a, r)
	master, err := pty.StartWithSize(cmd, &pty.Winsize{Rows: r.Rows, Cols: r.Cols})
	f := &frames{out: stream, brotli: r.Brotli}
	if err != nil {
		cancel()
		f.send(stderr, []byte("Cannot start terminal\n"))
		return f.send(exit, []byte{125})
	}
	t := &terminal{brotli: r.Brotli, account: a, key: peerKey(state), master: master, cancel: cancel, in: make(chan []byte), out: make(chan []byte, 8), status: make(chan byte, 1)}
	var id token
	rand.Read(id[:])
	reg.mu.Lock()
	reg.entries[id] = t
	reg.mu.Unlock()
	context.AfterFunc(ctx, func() {
		reg.mu.Lock()
		delete(reg.entries, id)
		if t.timer != nil {
			t.timer.Stop()
		}
		reg.mu.Unlock()
		master.Close()
	})
	go func() {
		code, err := waitShell(cmd)
		if err != nil {
			code = 125
		}
		t.status <- code
	}()
	go t.readPTY(ctx)
	// PTY 写入可能阻塞，保持输出和断线检测独立运行。
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case data := <-t.in:
				if _, err := master.Write(data); err != nil {
					return
				}
			}
		}
	}()
	if err := f.send(ticket, id[:]); err != nil {
		cancel()
		return err
	}
	return reg.attach(id, t, stream, f)
}

// 队列填满后暂停读取，让终端自行施加背压。
func (t *terminal) readPTY(ctx context.Context) {
	defer close(t.out)
	for {
		buf := make([]byte, 16384)
		n, err := t.master.Read(buf)
		if n > 0 {
			select {
			case t.out <- buf[:n]:
			case <-ctx.Done():
				return
			}
		}
		if err != nil {
			return
		}
	}
}

func (s *Server) resume(stream *quic.Stream, peer net.Addr, state tls.ConnectionState, data []byte) error {
	f := &frames{out: stream}
	if len(data) != 40 {
		return f.send(expired, nil)
	}
	id := token(data[:32])
	offset := binary.BigEndian.Uint64(data[32:])
	reg := &s.sessions
	reg.mu.Lock()
	t := reg.entries[id]
	reg.mu.Unlock()
	host, _, _ := net.SplitHostPort(peer.String())
	if t == nil || t.key != peerKey(state) || !s.Policy.CanResume(t.account, host, state) {
		return f.send(expired, nil)
	}
	reg.mu.Lock()
	if reg.entries[id] != t {
		reg.mu.Unlock()
		return f.send(expired, nil)
	}
	if t.timer == nil {
		reg.mu.Unlock()
		return f.send(retry, nil)
	}
	if offset > t.total {
		reg.mu.Unlock()
		return f.send(expired, nil)
	}
	t.timer.Stop()
	t.timer = nil
	reg.mu.Unlock()
	stream.SetReadDeadline(time.Time{})
	f.brotli = t.brotli
	first := t.total - uint64(len(t.history))
	offset = max(first, offset)
	err := f.send(resumed, binary.BigEndian.AppendUint64(nil, offset))
	for rest := t.history[offset-first:]; len(rest) > 0 && err == nil; {
		n := min(len(rest), maxFrame)
		err = f.send(stdout, rest[:n])
		rest = rest[n:]
	}
	if err != nil {
		reg.detach(id, t)
		return err
	}
	return reg.attach(id, t, stream, f)
}

func (reg *registry) detach(id token, t *terminal) {
	reg.mu.Lock()
	defer reg.mu.Unlock()
	if reg.entries[id] != t {
		return
	}
	var timer *time.Timer
	timer = time.AfterFunc(reg.grace, func() {
		reg.mu.Lock()
		defer reg.mu.Unlock()
		if t.timer == timer {
			delete(reg.entries, id)
			t.cancel()
		}
	})
	t.timer = timer
}

func (reg *registry) attach(id token, t *terminal, stream *quic.Stream, f *frames) error {
	defer reg.detach(id, t)
	done := make(chan struct{})
	defer close(done)
	defer stream.CancelRead(0)
	failed := make(chan error, 1)
	go func() { failed <- t.readInput(stream, done) }()
	for {
		select {
		case <-reg.ctx.Done():
			return reg.ctx.Err()
		case <-stream.Context().Done():
			return stream.Context().Err()
		case err := <-failed:
			return err
		case data, ok := <-t.out:
			if !ok {
				select {
				case code := <-t.status:
					t.cancel()
					return f.send(exit, []byte{code})
				case <-stream.Context().Done():
					return stream.Context().Err()
				case <-reg.ctx.Done():
					return reg.ctx.Err()
				}
			}
			// 写入成功不代表对端已收到，保留最近的输出供按偏移补发。
			t.total += uint64(len(data))
			t.history = append(t.history, data...)
			if len(t.history) > 256<<10 {
				t.history = t.history[len(t.history)-(256<<10):]
			}
			if err := f.send(stdout, data); err != nil {
				return err
			}
		}
	}
}

func (t *terminal) readInput(stream *quic.Stream, done <-chan struct{}) error {
	for {
		kind, data, err := readFrame(stream, t.brotli)
		if err != nil {
			return err
		}
		switch kind {
		case resize:
			if len(data) != 4 {
				return errors.New("invalid terminal size")
			}
			if err := resizeTerminal(t.master, data); err != nil {
				return err
			}
		case stdin, eof:
			if kind == eof {
				data = []byte{4}
			}
			select {
			case t.in <- data:
			case <-done:
				return nil
			}
		default:
			return errors.New("invalid terminal input")
		}
	}
}
