package auth

import (
	"os"
	"os/user"
	"strings"
)

// 仅接受本地账户，无法确认账户状态时拒绝登录。
func CheckLogin(u *user.User) (string, error) {
	raw, err := os.ReadFile("/etc/passwd")
	if err != nil {
		return "", err
	}
	var shell string
	for _, line := range strings.Split(string(raw), "\n") {
		f := strings.Split(line, ":")
		if len(f) == 7 && f[0] == u.Username && f[2] == u.Uid && f[3] == u.Gid && f[5] == u.HomeDir && validShell(f[6]) {
			shell = f[6]
			break
		}
	}
	if shell == "" {
		return "", denied
	}
	if u.Uid != "0" {
		for _, path := range []string{"/etc/nologin", "/run/nologin"} {
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				return "", denied
			}
		}
	}
	return shell, nil
}
