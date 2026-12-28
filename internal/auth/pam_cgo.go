//go:build cgo && (linux || darwin)

package auth

import (
	"github.com/msteinert/pam/v2"
)

const pamAvailable = true

// 每个连接仅允许一次密码验证。拒绝免密、用户重映射及额外的交互挑战。
func systemLogin(name, remote string, password []byte) error {
	return pamLogin(name, remote, password, false)
}

func keyAccount(name, remote string) error { return pamLogin(name, remote, nil, true) }

func pamLogin(name, remote string, password []byte, byKey bool) error {
	prompted := false
	tx, err := pam.StartFunc("login", name, func(style pam.Style, _ string) (string, error) {
		switch style {
		case pam.PromptEchoOff:
			if byKey || prompted {
				return "", denied
			}
			prompted = true
			return string(password), nil
		case pam.PromptEchoOn:
			return name, nil
		case pam.TextInfo, pam.ErrorMsg:
			return "", nil
		default:
			return "", denied
		}
	})
	if err != nil {
		return denied
	}
	defer tx.End()
	if tx.SetItem(pam.Rhost, remote) != nil || (!byKey && (tx.Authenticate(pam.DisallowNullAuthtok) != nil || !prompted)) || tx.AcctMgmt(0) != nil {
		return denied
	}
	actual, err := tx.GetItem(pam.User)
	if err != nil || actual != name {
		return denied
	}
	return nil
}
