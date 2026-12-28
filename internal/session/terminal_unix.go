//go:build linux || darwin

package session

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"os"
	"time"

	"github.com/apernet/quic-go"

	"github.com/orgmio/qcsh/internal/auth"
)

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

func (s *Server) interactive(a auth.Account, stream *quic.Stream, r request, state tls.ConnectionState, release func()) error {
	reg := &s.sessions
	ctx, cancel := context.WithCancel(reg.ctx)
	cmd := shell(ctx, a, r)
	login := a.Login
	a.Login = nil
	closeLogin := func() {
		if login != nil {
			if err := login.Close(); err != nil {
				s.log.Error("PAM session cleanup failed", "user", a.Username, "error", err)
			}
		}
	}
	master, message, err := startTerminal(cmd, login, r)
	f := &frames{out: stream, brotli: r.Brotli}
	if err != nil {
		cancel()
		closeLogin()
		release()
		s.log.Error("Terminal failed", "error", err)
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
		release()
		master.Close()
	})
	go func() {
		code, err := waitShell(cmd)
		closeLogin()
		if err != nil {
			code = 125
		}
		t.status <- code
	}()
	go t.readPTY(ctx, message)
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
func (t *terminal) readPTY(ctx context.Context, message string) {
	t.greet(ctx, message)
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

func (t *terminal) readInput(stream *quic.Stream, done <-chan struct{}, idle *idleTimer) error {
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
			idle.touch()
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
