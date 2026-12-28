//go:build linux || darwin

package auth

import (
	"context"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
	"unicode"
)

const maxWelcome = 256 << 10

// 在 PAM 登记此次登录前查询系统历史。没有可用记录时不生成占位信息。
func lastLogin(name string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/last", "-1", name)
	cmd.Env = []string{"LC_ALL=C", "PATH=/usr/bin:/bin"}
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return lastEntry(name, string(out))
}

func lastEntry(name, out string) string {
	line, _, _ := strings.Cut(out, "\n")
	fields := strings.Fields(line)
	if len(fields) < 5 || fields[0] != name || strings.IndexFunc(line, unicode.IsControl) >= 0 {
		return ""
	}
	return "Last login: " + strings.Join(fields[1:], " ")
}

func welcome(info, last string, shown bool) string {
	if !shown {
		for _, path := range []string{"/run/motd.dynamic", "/etc/motd"} {
			f, err := os.Open(path)
			if err != nil {
				continue
			}
			data, err := io.ReadAll(io.LimitReader(f, maxWelcome))
			f.Close()
			text := strings.TrimRight(string(data), "\r\n")
			if err == nil && text != "" && !strings.Contains(info, text) {
				info += text + "\n"
			}
		}
	}
	if last != "" && !strings.Contains(strings.ToLower(info), "last login:") {
		info += last + "\n"
	}
	if len(info) > maxWelcome {
		info = info[:maxWelcome]
	}
	return info
}
