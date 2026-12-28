package auth

import (
	"context"
	"os/exec"
	"os/user"
	"strings"
	"time"
)

func CheckLogin(u *user.User) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/bin/dscl", ".", "-read", "/Users/"+u.Username, "UserShell").Output()
	shell := strings.TrimSpace(strings.TrimPrefix(string(out), "UserShell:"))
	if err != nil || !validShell(shell) {
		return "", denied
	}
	return shell, nil
}
