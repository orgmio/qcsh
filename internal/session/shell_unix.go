//go:build linux || darwin

package session

import (
	"context"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/apernet/quic-go"

	"github.com/orgmio/qcsh/internal/auth"
)

func shell(ctx context.Context, a auth.Account, r request) *exec.Cmd {
	args := []string{"-i"}
	interactive := len(r.Command) == 0
	if !interactive {
		args = []string{"-c", strings.Join(r.Command, " ")}
	}
	cmd := exec.CommandContext(ctx, a.Shell, args...)
	if interactive {
		cmd.Args[0] = "-" + filepath.Base(a.Shell)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: a.Credential, Setpgid: !interactive}
	cmd.Dir = a.HomeDir
	cmd.Env = []string{"HOME=" + a.HomeDir, "USER=" + a.Username, "LOGNAME=" + a.Username, "SHELL=" + a.Shell, "PATH=/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin", "TERM=" + r.Term}
	if interactive {
		// 只指定字符编码，让行编辑器识别中文，同时保留默认的英文消息。
		ctype := "C.UTF-8"
		if runtime.GOOS == "darwin" {
			ctype = "en_US.UTF-8"
		}
		cmd.Env = append(cmd.Env, "LC_CTYPE="+ctype)
	}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 2 * time.Second
	return cmd
}

// 单次命令始终绑定原连接，避免重连时重复执行。
func runSession(a auth.Account, stream *quic.Stream, f *frames, r request, timeout time.Duration) (byte, error) {
	ctx, cancel := context.WithCancel(stream.Context())
	defer cancel()
	cmd := shell(ctx, a, r)
	idle := watchIdle(timeout, func() {
		stream.SetWriteDeadline(time.Now().Add(time.Second))
		cancel()
	})
	defer idle.stop()
	cmd.Stdout = output{f, stdout, idle}
	cmd.Stderr = output{f, stderr, idle}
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
				idle.touch()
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

type output struct {
	f    *frames
	kind byte
	idle *idleTimer
}

func (o output) Write(p []byte) (int, error) {
	o.idle.touch()
	if err := o.f.send(o.kind, p); err != nil {
		return 0, err
	}
	return len(p), nil
}
