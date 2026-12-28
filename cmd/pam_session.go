//go:build cgo && (linux || darwin)

package cmd

import (
	"os"

	"github.com/orgmio/qcsh/internal/auth"
)

// 独立进程只处理 PAM 会话，不接受远程命令。
func init() {
	if len(os.Args) == 4 && os.Args[1] == "--pam-session" {
		if auth.RunPAMSession(os.Args[2], os.Args[3]) != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
}
