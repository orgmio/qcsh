package auth

import (
	"errors"
	"io"
	"os"
	"runtime"

	"golang.org/x/term"
)

// 密码仅从终端读取，标准输入保留给远端命令。
func ReadPassword() ([]byte, error) {
	tty := os.Stdin
	if !term.IsTerminal(int(tty.Fd())) {
		path := "/dev/tty"
		if runtime.GOOS == "windows" {
			path = "CONIN$"
		}
		var err error
		tty, err = os.OpenFile(path, os.O_RDWR, 0)
		if err != nil {
			return nil, errors.New("password login requires a terminal")
		}
		defer tty.Close()
	}
	// 先关闭回显再打印提示，避免快速粘贴时泄露密码。
	fd := int(tty.Fd())
	old, err := term.MakeRaw(fd)
	if err != nil {
		return nil, err
	}
	defer term.Restore(fd, old)
	terminal := term.NewTerminal(struct {
		io.Reader
		io.Writer
	}{tty, os.Stderr}, "")
	line, err := terminal.ReadPassword("Password: ")
	password := []byte(line)
	if err != nil || len(password) == 0 || len(password) > 1024 {
		clear(password)
		return nil, errors.New("invalid password input")
	}
	return password, nil
}
