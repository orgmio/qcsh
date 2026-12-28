//go:build cgo && (linux || darwin)

package auth

import (
	"encoding/binary"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"os/user"
	"runtime"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// PAM 会话模块可能调整进程资源限制或登录身份，每个终端单独运行一个进程。
// 父进程退出时套接字会关闭，子进程仍可完成 PAM 清理。
type loginWorker struct {
	cmd     *exec.Cmd
	channel *os.File
}

func beginLogin(name, host string, password []byte) (Login, error) {
	path, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if runtime.GOOS == "linux" {
		path = "/proc/self/exe"
	}
	syscall.ForkLock.RLock()
	pair, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	if err != nil {
		syscall.ForkLock.RUnlock()
		return nil, err
	}
	unix.CloseOnExec(pair[0])
	unix.CloseOnExec(pair[1])
	syscall.ForkLock.RUnlock()
	parent := os.NewFile(uintptr(pair[0]), "login")
	child := os.NewFile(uintptr(pair[1]), "pam")

	cmd := exec.Command(path, "--pam-session", name, host)
	cmd.ExtraFiles = []*os.File{child}
	if err := cmd.Start(); err != nil {
		child.Close()
		parent.Close()
		return nil, err
	}
	child.Close()
	w := &loginWorker{cmd, parent}
	timeout := time.AfterFunc(30*time.Second, func() { cmd.Process.Kill() })
	defer timeout.Stop()
	var ready [1]byte
	if binary.Write(parent, binary.BigEndian, uint16(len(password))) != nil {
		w.Close()
		return nil, denied
	}
	if _, err := parent.Write(password); err != nil {
		w.Close()
		return nil, denied
	}
	if _, err := io.ReadFull(parent, ready[:]); err != nil || ready[0] != 1 {
		w.Close()
		return nil, denied
	}
	return w, nil
}

func (w *loginWorker) Open(tty string) (string, error) {
	timeout := time.AfterFunc(30*time.Second, func() { w.cmd.Process.Kill() })
	defer timeout.Stop()
	if err := json.NewEncoder(w.channel).Encode(tty); err != nil {
		return "", err
	}
	var msg string
	err := json.NewDecoder(w.channel).Decode(&msg)
	return msg, err
}

func (w *loginWorker) Close() error {
	w.channel.Close()
	timeout := time.AfterFunc(10*time.Second, func() { w.cmd.Process.Kill() })
	defer timeout.Stop()
	return w.cmd.Wait()
}

// 只有服务端验证账户和公钥后才启动此进程，口令仅经私有套接字传递。
func RunPAMSession(name, host string) error {
	if name == "" || strings.HasPrefix(name, "-") || strings.ContainsAny(name, "/:\r\n") {
		return denied
	}
	if os.Geteuid() != 0 {
		u, err := user.Current()
		if err != nil || name != u.Username {
			return denied
		}
	}
	ch := os.NewFile(3, "pam")
	if ch == nil {
		return denied
	}
	defer ch.Close()
	unix.CloseOnExec(3)
	var n uint16
	if binary.Read(ch, binary.BigEndian, &n) != nil || n > 1024 {
		return denied
	}
	password := make([]byte, n)
	defer clear(password)
	if _, err := io.ReadFull(ch, password); err != nil {
		return denied
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	return pamLogin(name, host, password, n == 0, ch)
}
