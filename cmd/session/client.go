package session

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/apernet/quic-go"
	"golang.org/x/term"
)

// Client 连接本地输入输出与远端会话。
type Client struct {
	Compress       bool
	Reconnect      func(context.Context) (*quic.Conn, error)
	Stdin          io.Reader
	Stdout, Stderr io.Writer
}

// Run 在已连接的流上启动会话。nil 表示使用 TLS 客户端密钥，密码发送后会被清空。
func (c Client) Run(stream *quic.Stream, user string, command []string, password []byte) error {
	return c.RunContext(context.Background(), stream, user, command, password)
}
func (c Client) RunContext(parent context.Context, stream *quic.Stream, user string, command []string, password []byte) error {
	f := &frames{out: stream}
	kind := byte(keyFrame)
	if password != nil {
		kind = passwordFrame
	}
	err := f.send(kind, password)
	clear(password)
	if err != nil {
		return err
	}
	req := request{Brotli: c.Compress, User: user, Command: command, Term: os.Getenv("TERM")}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	var tty *os.File
	if len(command) == 0 {
		var ok bool
		tty, ok = c.Stdin.(*os.File)
		if !ok {
			return errors.New("interactive login requires a terminal")
		}
		fd := int(tty.Fd())
		cols, rows, err := term.GetSize(fd)
		if err != nil {
			return errors.New("interactive login requires a terminal")
		}
		req.Rows, req.Cols = uint16(rows), uint16(cols)
		old, err := term.MakeRaw(fd)
		if err != nil {
			return err
		}
		defer term.Restore(fd, old)
	}
	data, err := json.Marshal(req)
	if err != nil {
		return err
	}
	if err = f.send(start, data); err != nil {
		return err
	}
	if len(command) == 0 {
		go watchSize(ctx, f, tty)
	}
	go func() {
		buf := make([]byte, 16384)
		for ctx.Err() == nil {
			n, err := c.Stdin.Read(buf)
			if ctx.Err() != nil {
				return
			}
			if n > 0 && f.send(stdin, buf[:n]) != nil && tty == nil {
				return
			}
			if err != nil {
				if err == io.EOF {
					f.send(eof, nil)
				}
				return
			}
		}
	}()
	var secret []byte
	defer func() { clear(secret) }()
	var offset uint64
	var conn *quic.Conn
	defer func() {
		if conn != nil {
			conn.CloseWithError(0, "")
		}
	}()
	for {
		kind, data, err := readFrame(stream, f.brotli)
		if err != nil {
			if secret == nil || c.Reconnect == nil {
				return err
			}
			stream.CancelWrite(0)
			f.replace(nil)
			if conn != nil {
				conn.CloseWithError(0, "")
			}
			fmt.Fprint(c.Stderr, "\r\nDisconnected. Reconnecting, input paused...\r\n")
			conn, stream, offset, err = c.restore(ctx, secret, offset)
			if err != nil {
				return err
			}
			f.replace(stream)
			if cols, rows, e := term.GetSize(int(tty.Fd())); e == nil {
				size := binary.BigEndian.AppendUint16(nil, uint16(rows))
				f.send(resize, binary.BigEndian.AppendUint16(size, uint16(cols)))
			}
			fmt.Fprint(c.Stderr, "Reconnected.\r\n")
			continue
		}
		switch kind {
		case brotliReady:
			if !c.Compress || f.brotli || len(data) != 0 {
				return errors.New("unexpected Brotli acknowledgement")
			}
			f.mu.Lock()
			f.brotli = true
			f.mu.Unlock()
		case ticket:
			if tty == nil || secret != nil || len(data) != len(token{}) {
				return errors.New("invalid session ticket")
			}
			secret = data
		case stdout:
			_, err = c.Stdout.Write(data)
			offset += uint64(len(data))
		case stderr:
			_, err = c.Stderr.Write(data)
		case exit:
			if len(data) != 1 {
				return errors.New("invalid exit status")
			}
			if data[0] != 0 {
				return ExitStatus(data[0])
			}
			return nil
		default:
			return errors.New("unknown server response")
		}
		if err != nil {
			return err
		}
	}
}

func (f *frames) replace(w io.Writer) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.out = w
}

func (c Client) restore(parent context.Context, secret []byte, offset uint64) (*quic.Conn, *quic.Stream, uint64, error) {
	ctx, cancel := context.WithTimeout(parent, 90*time.Second)
	defer cancel()
	payload := binary.BigEndian.AppendUint64(secret, offset)
	defer clear(payload[len(secret):])
	delay := 250 * time.Millisecond
	for {
		conn, err := c.Reconnect(ctx)
		if err == nil {
			stream, start, e := requestResume(ctx, conn, payload, offset)
			if e == nil {
				if start > offset {
					fmt.Fprint(c.Stderr, "Some terminal output was lost.\r\n")
				}
				return conn, stream, start, nil
			}
			conn.CloseWithError(0, "")
			err = e
		}
		if errors.Is(err, ErrResumeDenied) {
			return nil, nil, 0, err
		}
		select {
		case <-ctx.Done():
			return nil, nil, 0, fmt.Errorf("cannot resume session: %w", err)
		case <-time.After(delay):
			delay = min(3*time.Second, delay*2)
		}
	}
}

var ErrResumeDenied = errors.New("session expired or denied")

func requestResume(ctx context.Context, conn *quic.Conn, payload []byte, offset uint64) (*quic.Stream, uint64, error) {
	stream, err := conn.OpenStreamSync(ctx)
	if err != nil {
		return nil, 0, err
	}
	deadline, _ := ctx.Deadline()
	if d := time.Now().Add(5 * time.Second); d.Before(deadline) {
		deadline = d
	}
	stream.SetDeadline(deadline)
	f := frames{out: stream}
	if err = f.send(resume, payload); err != nil {
		return nil, 0, err
	}
	kind, data, err := receive(stream)
	if err != nil {
		return nil, 0, err
	}
	if kind == retry {
		return nil, 0, errors.New("previous connection still active")
	}
	if kind != resumed || len(data) != 8 || binary.BigEndian.Uint64(data) < offset {
		return nil, 0, ErrResumeDenied
	}
	stream.SetDeadline(time.Time{})
	return stream, binary.BigEndian.Uint64(data), nil
}
