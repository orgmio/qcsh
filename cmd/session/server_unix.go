//go:build linux || darwin

package session

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"net"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/apernet/quic-go"

	"github.com/orgmio/qcsh/cmd/auth"
)

// Server 使用同一份认证策略处理多个连接。
type Server struct {
	Policy   *auth.Policy
	sessions registry
}

func NewServer(ctx context.Context, policy *auth.Policy) *Server {
	return &Server{Policy: policy, sessions: registry{ctx: ctx, entries: make(map[token]*terminal), grace: gracePeriod}}
}

func (s *Server) Serve(stream *quic.Stream, peer net.Addr, state tls.ConnectionState) error {
	stream.SetReadDeadline(time.Now().Add(15 * time.Second))
	kind, password, err := receive(stream)
	if err != nil {
		return err
	}
	defer clear(password)
	if kind == resume {
		return s.resume(stream, peer, state, password)
	}
	if kind != keyFrame && kind != passwordFrame {
		return errors.New("invalid authentication frame")
	}
	byKey := kind == keyFrame
	kind, data, err := receive(stream)
	if err != nil {
		return err
	}
	stream.SetReadDeadline(time.Time{})
	f := &frames{out: stream}
	var r request
	var a auth.Account
	if kind == start && json.Unmarshal(data, &r) == nil {
		host, _, _ := net.SplitHostPort(peer.String())
		a, err = s.Policy.Authenticate(r.User, host, byKey, password, state)
		clear(password)
	}
	if err != nil || a.User == nil {
		if err := f.send(stderr, []byte("Authentication failed\n")); err != nil {
			return err
		}
		return f.send(exit, []byte{126})
	}
	if r.Brotli {
		if err := f.send(brotliReady, nil); err != nil {
			return err
		}
		f.brotli = true
	}
	if len(r.Command) == 0 {
		return s.interactive(a, stream, r, state)
	}
	code, err := runSession(a, stream, f, r)
	if err != nil {
		if e := f.send(stderr, []byte(err.Error()+"\n")); e != nil {
			return e
		}
		code = 125
	}
	return f.send(exit, []byte{code})
}

func shell(ctx context.Context, a auth.Account, r request) *exec.Cmd {
	args := []string{"-i"}
	interactive := len(r.Command) == 0
	if !interactive {
		args = []string{"-c", strings.Join(r.Command, " ")}
	}
	cmd := exec.CommandContext(ctx, "/bin/sh", args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: a.Credential, Setpgid: !interactive}
	cmd.Dir = a.HomeDir
	cmd.Env = []string{"HOME=" + a.HomeDir, "USER=" + a.Username, "LOGNAME=" + a.Username, "SHELL=/bin/sh", "PATH=/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin", "TERM=" + r.Term}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 2 * time.Second
	return cmd
}

// 单次命令始终绑定原连接，避免重连时重复执行。
func runSession(a auth.Account, stream *quic.Stream, f *frames, r request) (byte, error) {
	ctx, cancel := context.WithCancel(stream.Context())
	defer cancel()
	cmd := shell(ctx, a, r)
	cmd.Stdout = output{f, stdout}
	cmd.Stderr = output{f, stderr}
	pipe, err := cmd.StdinPipe()
	if err != nil {
		return 0, err
	}
	if err = cmd.Start(); err != nil {
		return 0, err
	}
	go func() {
		defer pipe.Close()
		for {
			kind, data, err := readFrame(stream, r.Brotli)
			if err != nil {
				cancel()
				return
			}
			switch kind {
			case stdin:
				if _, err := pipe.Write(data); err != nil {
					return
				}
			case eof:
				return
			default:
				cancel()
				return
			}
		}
	}()
	return waitShell(cmd)
}

func waitShell(cmd *exec.Cmd) (byte, error) {
	err := cmd.Wait()
	if err == nil {
		return 0, nil
	}
	if cmd.ProcessState == nil {
		return 0, err
	}
	status := cmd.ProcessState.Sys().(syscall.WaitStatus)
	if status.Signaled() {
		return byte(128 + status.Signal()), nil
	}
	return byte(status.ExitStatus()), nil
}
