package session

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sync/atomic"

	"github.com/apernet/quic-go"
	"golang.org/x/term"
)

var ErrPasswordRejected = errors.New("password authentication failed")

// Client 连接本地输入输出与远端会话。
type Client struct {
	Compress       bool
	Predict        bool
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
	ctx, cancel := context.WithCancelCause(parent)
	defer cancel(nil)
	// 每次绑定当前流，取消会话时唤醒阻塞的读写。
	watchStream := func(active *quic.Stream) func() bool {
		return context.AfterFunc(ctx, func() {
			active.CancelRead(0)
			active.CancelWrite(0)
		})
	}
	stopWatch := watchStream(stream)
	defer func() { stopWatch() }()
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
	// 仅重连期间在本地消费 Ctrl+C，正常连接时交给远端 PTY。
	var retrying atomic.Bool
	interruptRetry := func() bool {
		if retrying.Swap(false) {
			cancel(nil)
			return true
		}
		return false
	}
	var ready chan struct{}
	var echo *predictor
	if tty != nil {
		ready = make(chan struct{})
		if out, ok := c.Stdout.(*os.File); c.Predict && ok && term.IsTerminal(int(out.Fd())) && req.Term != "dumb" {
			echo = &predictor{out: out, cols: int(req.Cols)}
			defer echo.reset(0)
		}
		go watchSize(ctx, f, tty, echo)
		// 部分终端直接向客户端发送中断信号，交给远端 PTY 按当前前台进程组处理。
		interrupts := make(chan os.Signal, 1)
		signal.Notify(interrupts, os.Interrupt)
		defer signal.Stop(interrupts)
		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case <-interrupts:
					if interruptRetry() {
						return
					}
					if echo != nil {
						echo.input([]byte{3})
					}
					f.send(stdin, []byte{3})
				}
			}
		}()
	}
	go func() {
		// 收到会话票据后才读键盘，避免失败的登录抢读下一次密码。
		if ready != nil {
			select {
			case <-ready:
			case <-ctx.Done():
				return
			}
		}
		buf := make([]byte, 16384)
		for ctx.Err() == nil {
			n, err := c.Stdin.Read(buf)
			if ctx.Err() != nil {
				return
			}
			if err != nil && err != io.EOF {
				cancel(fmt.Errorf("Failed to read stdin: %w", err))
				return
			}
			if tty != nil && bytes.IndexByte(buf[:n], 3) >= 0 && interruptRetry() {
				return
			}
			if n > 0 && echo != nil {
				echo.input(buf[:n])
			}
			if n > 0 && f.send(stdin, buf[:n]) != nil && tty == nil {
				return
			}
			if err == io.EOF {
				f.send(eof, nil)
				return
			}
		}
	}()
	var rejected bool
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
		if cause := context.Cause(ctx); cause != nil {
			return cause
		}
		if err != nil {
			if serverShutdown(err) {
				if echo != nil {
					echo.reset(0)
				}
				io.WriteString(c.Stderr, "\r\nConnection closed by server.\r\n")
				return nil
			}
			if secret == nil || c.Reconnect == nil {
				return err
			}
			if echo != nil {
				echo.reset(0)
			}
			stopWatch()
			stream.CancelWrite(0)
			f.replace(nil)
			if conn != nil {
				conn.CloseWithError(0, "")
			}
			retrying.Store(true)
			status := newReconnectStatus(c.Stderr)
			conn, stream, offset, err = c.restore(ctx, secret, offset, status)
			if !retrying.Swap(false) {
				status.finish(false)
				io.WriteString(c.Stderr, "\r\nReconnect canceled.\r\n")
				return ExitStatus(130)
			}
			if cause := context.Cause(ctx); cause != nil {
				status.finish(false)
				return cause
			}
			if serverShutdown(err) {
				status.finish(false)
				io.WriteString(c.Stderr, "\r\nConnection closed by server.\r\n")
				return nil
			}
			if err != nil {
				status.finish(false)
				return err
			}
			// 提示结束后用户可能立即输入，先恢复发送通道。
			stopWatch = watchStream(stream)
			f.replace(stream)
			status.finish(true)
			if cols, rows, e := term.GetSize(int(tty.Fd())); e == nil {
				if echo != nil {
					echo.reset(cols)
				}
				size := binary.BigEndian.AppendUint16(nil, uint16(rows))
				f.send(resize, binary.BigEndian.AppendUint16(size, uint16(cols)))
			}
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
			close(ready)
		case stdout:
			if echo != nil {
				err = echo.output(data)
			} else {
				_, err = c.Stdout.Write(data)
			}
			offset += uint64(len(data))
		case stderr:
			if tty != nil && secret == nil && password != nil && string(data) == "Authentication failed\n" {
				rejected = true
				// 原始模式下换行不会自动回到行首。
				if out, ok := c.Stderr.(*os.File); ok && term.IsTerminal(int(out.Fd())) {
					data = []byte("Authentication failed\r\n")
				}
			}
			_, err = c.Stderr.Write(data)
		case exit:
			if len(data) != 1 {
				return errors.New("invalid exit status")
			}
			if rejected && secret == nil && data[0] == 126 {
				return ErrPasswordRejected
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
