//go:build linux || darwin

package auth

import (
	"bytes"
	"crypto/ed25519"
	"crypto/tls"
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/orgmio/qcsh/internal/config"
)

var denied = errors.New("account not permitted")

// Login 对应一次交互登录，认证通过后才绑定终端。
type Login interface {
	Open(tty string) (string, error)
	Close() error
}

type Account struct {
	Login Login
	*user.User
	Shell      string
	Credential *syscall.Credential
}

// Policy 在同一个服务的所有会话间共享登录限制。
type Policy struct {
	guard   loginGuard
	rules   config.Auth
	uid     int
	backend Backend
	groups  func(*user.User) ([]string, error)
}

func NewPolicy(rules config.Auth) (*Policy, error) {
	if !pamAvailable {
		return nil, errors.New("server requires a CGO build with PAM")
	}
	return NewPolicyWithBackend(Backend{
		Lookup:     user.Lookup,
		Begin:      beginLogin,
		Password:   systemLogin,
		KeyAccount: keyAccount,
		Check:      CheckLogin,
	}, rules), nil
}

// Backend 提供系统账户查询和认证操作，便于集成测试使用隔离账户。
type Backend struct {
	Begin      func(string, string, []byte) (Login, error)
	Lookup     func(string) (*user.User, error)
	Password   func(string, string, []byte) error
	KeyAccount func(string, string) error
	Check      func(*user.User) (string, error)
}

func NewPolicyWithBackend(b Backend, rules config.Auth) *Policy {
	return &Policy{rules: rules, guard: loginGuard{limit: rules.MaxAttempts}, uid: os.Geteuid(), backend: b, groups: (*user.User).GroupIds}
}

// Authenticate 只接受与本次 TLS 握手相匹配的认证方式。
func (p *Policy) Authenticate(name, host string, byKey bool, password []byte, state tls.ConnectionState, interactive bool) (Account, error) {
	if byKey && !p.rules.PublicKey || !byKey && !p.rules.Password || name == "root" && !p.rules.PermitRoot {
		return Account{}, denied
	}
	var key ed25519.PublicKey
	if byKey {
		if len(password) != 0 || len(state.PeerCertificates) != 1 {
			return Account{}, denied
		}
		var ok bool
		key, ok = state.PeerCertificates[0].PublicKey.(ed25519.PublicKey)
		if !ok || len(key) != ed25519.PublicKeySize {
			return Account{}, denied
		}
	} else if len(password) == 0 || bytes.IndexByte(password, 0) >= 0 || len(password) > 1024 || len(state.PeerCertificates) != 0 {
		return Account{}, denied
	}
	if !p.guard.begin(host, time.Now()) {
		return Account{}, denied
	}
	a, err := p.login(name, host, password, key, interactive)
	p.guard.finish(host, err == nil, time.Now())
	return a, err
}

func parseID(s string) (uint32, error) {
	n, err := strconv.ParseUint(s, 10, 32)
	if err != nil || n == 1<<32-1 {
		return 0, denied
	}
	return uint32(n), nil
}

func credentials(u *user.User, groups []string) (*syscall.Credential, error) {
	uid, err := parseID(u.Uid)
	if err != nil {
		return nil, err
	}
	gid, err := parseID(u.Gid)
	if err != nil {
		return nil, err
	}
	c := &syscall.Credential{Uid: uid, Gid: gid}
	for _, id := range groups {
		group, err := parseID(id)
		if err != nil {
			return nil, err
		}
		c.Groups = append(c.Groups, group)
	}
	return c, nil
}

// 使用系统查到的身份和家目录。客户端只提供登录名，不能指定 UID 或组。
func (p *Policy) login(name, remote string, password []byte, key ed25519.PublicKey, interactive bool) (Account, error) {
	if name == "" || len(name) > 255 || strings.HasPrefix(name, "-") || strings.ContainsAny(name, "/:\x00\r\n") {
		return Account{}, denied
	}
	u, err := p.backend.Lookup(name)
	if err != nil || u.Username != name {
		return Account{}, denied
	}
	uid, err := parseID(u.Uid)
	if err != nil || (uid == 0 && name != "root") || (p.uid != 0 && int(uid) != p.uid) {
		return Account{}, denied
	}
	if key != nil && verifyUserKey(u.HomeDir, uid, key) != nil {
		return Account{}, denied
	}
	shell, err := p.backend.Check(u)
	if err != nil || shell == "" {
		return Account{}, denied
	}
	a := Account{User: u, Shell: shell}
	if p.uid == 0 {
		groups, err := p.groups(u)
		if err != nil {
			return Account{}, err
		}
		a.Credential, err = credentials(u, groups)
		if err != nil {
			return Account{}, err
		}
	}
	if interactive && p.backend.Begin != nil {
		a.Login, err = p.backend.Begin(name, remote, password)
	} else if key != nil {
		err = p.backend.KeyAccount(name, remote)
	} else {
		err = p.backend.Password(name, remote, password)
	}
	if err != nil {
		return Account{}, denied
	}
	return a, nil
}

func validShell(shell string) bool {
	if !filepath.IsAbs(shell) {
		return false
	}
	switch filepath.Base(shell) {
	case "false", "nologin", "true", "sync", "halt", "shutdown":
		return false
	}
	shells, err := os.ReadFile("/etc/shells")
	if err != nil {
		return false
	}
	listed := false
	for _, line := range strings.Split(string(shells), "\n") {
		if strings.TrimSpace(line) == shell {
			listed = true
			break
		}
	}
	if !listed {
		return false
	}
	info, err := os.Stat(shell)
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0
}

// 恢复前重新检查账户状态及公钥授权，不需要保留密码。
func (p *Policy) CanResume(a Account, host string, state tls.ConnectionState) bool {
	if len(state.PeerCertificates) > 0 {
		b, err := p.Authenticate(a.Username, host, true, nil, state, false)
		return err == nil && *b.User == *a.User
	}
	u, err := p.backend.Lookup(a.Username)
	if err != nil || *u != *a.User {
		return false
	}
	_, err = p.backend.Check(u)
	return err == nil && p.backend.KeyAccount(a.Username, host) == nil
}
