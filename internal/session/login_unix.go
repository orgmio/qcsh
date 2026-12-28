//go:build linux || darwin

package session

import (
	"context"
	"os"
	"os/exec"
	"strings"

	"github.com/creack/pty"
	"github.com/orgmio/qcsh/internal/auth"
)

// 先分配真实终端供 PAM 建立会话，再启动用户的登录 Shell。
func startTerminal(cmd *exec.Cmd, login auth.Login, r request) (*os.File, string, error) {
	master, tty, err := pty.Open()
	if err != nil {
		return nil, "", err
	}
	defer tty.Close()
	if err := pty.Setsize(master, &pty.Winsize{Rows: r.Rows, Cols: r.Cols}); err != nil {
		master.Close()
		return nil, "", err
	}
	var message string
	if login != nil {
		message, err = login.Open(tty.Name())
		if err != nil {
			master.Close()
			return nil, "", err
		}
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = tty, tty, tty
	cmd.SysProcAttr.Setsid = true
	cmd.SysProcAttr.Setctty = true
	if err := cmd.Start(); err != nil {
		master.Close()
		return nil, "", err
	}
	return master, message, nil
}

// 欢迎信息与终端输出共用重放偏移，恢复连接时只补发尚未收到的部分。
func (t *terminal) greet(ctx context.Context, message string) {
	data := []byte(strings.ReplaceAll(strings.ReplaceAll(message, "\r\n", "\n"), "\n", "\r\n"))
	for len(data) > 0 {
		n := min(len(data), maxFrame)
		select {
		case t.out <- data[:n]:
		case <-ctx.Done():
			return
		}
		data = data[n:]
	}
}
