//go:build cgo && (linux || darwin)

package auth

import (
	"encoding/json"
	"io"
	"os"
	"strings"

	"github.com/msteinert/pam/v2"
)

const pamAvailable = true

// 每个连接仅允许一次密码验证。拒绝免密、用户重映射及额外的交互挑战。
func systemLogin(name, remote string, password []byte) error {
	return pamLogin(name, remote, password, false, nil)
}

func keyAccount(name, remote string) error { return pamLogin(name, remote, nil, true, nil) }

func pamLogin(name, remote string, password []byte, byKey bool, ch *os.File) (result error) {
	var info strings.Builder
	prompted := false
	tx, err := pam.StartFunc("login", name, func(style pam.Style, message string) (string, error) {
		switch style {
		case pam.PromptEchoOff:
			if byKey || prompted {
				return "", denied
			}
			prompted = true
			return string(password), nil
		case pam.PromptEchoOn:
			return name, nil
		case pam.TextInfo:
			if ch != nil && info.Len() < maxWelcome {
				info.WriteString(message)
				info.WriteByte('\n')
			}
			return "", nil
		case pam.ErrorMsg:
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
	if ch == nil {
		return nil
	}
	clear(password)
	if _, err = ch.Write([]byte{1}); err != nil {
		return err
	}
	var tty string
	if err = json.NewDecoder(ch).Decode(&tty); err != nil {
		return err
	}
	if !strings.HasPrefix(tty, "/dev/") || tx.SetItem(pam.Tty, tty) != nil {
		return denied
	}
	last := lastLogin(name)
	if err = tx.OpenSession(0); err != nil {
		return err
	}
	defer func() {
		if err := tx.CloseSession(0); result == nil {
			result = err
		}
	}()
	if actual, err = tx.GetItem(pam.User); err != nil || actual != name {
		return denied
	}
	msg := welcome(info.String(), last, tx.GetEnv("MOTD_SHOWN") == "pam")
	if err = json.NewEncoder(ch).Encode(msg); err != nil {
		return err
	}
	_, err = io.Copy(io.Discard, ch)
	return err
}
