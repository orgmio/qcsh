//go:build linux || darwin

package auth

import (
	"crypto/tls"
	"os/user"
	"slices"
	"testing"

	"github.com/orgmio/qcsh/internal/config"
)

// 模拟账户数据库，不启动特权进程。
func TestRootPolicy(t *testing.T) {
	accounts := map[string]*user.User{
		"root":  {Username: "root", Uid: "0", Gid: "0", HomeDir: "/root"},
		"alice": {Username: "alice", Uid: "1001", Gid: "100", HomeDir: "/home/alice"},
	}
	peers := map[string][]byte{"root": []byte("root-fixture"), "alice": []byte("alice-fixture")}
	policy := Policy{
		uid: 0, rules: config.Auth{Password: true, PermitRoot: true}, guard: loginGuard{limit: 100},
		backend: Backend{Lookup: func(name string) (*user.User, error) {
			if u := accounts[name]; u != nil {
				return u, nil
			}
			return nil, denied
		},
			Password: func(name, addr string, p []byte) error {
				if string(p) != string(peers[name]) {
					return denied
				}
				return nil
			},
			Check: func(*user.User) (string, error) { return "/bin/zsh", nil }},
		groups: func(u *user.User) ([]string, error) { return []string{u.Gid, "200"}, nil },
	}
	for name, peer := range peers {
		for target := range accounts {
			a, err := policy.Authenticate(target, "127.0.0.1", false, peer, tls.ConnectionState{}, false)
			if name != target {
				if err == nil {
					t.Fatalf("%s authorized as %s", name, target)
				}
				continue
			}
			if err != nil || a.Credential == nil {
				t.Fatalf("missing credentials for %s: %v", name, err)
			}
			if a.Shell != "/bin/zsh" {
				t.Fatal("incorrect login shell")
			}
			if name == "alice" && (a.Credential.Uid != 1001 || a.Credential.Gid != 100 || a.Credential.NoSetGroups || !slices.Equal(a.Credential.Groups, []uint32{100, 200})) {
				t.Fatal("incorrect child credentials")
			}
			if name == "root" && a.Credential.Uid != 0 {
				t.Fatal("incorrect root credentials")
			}
		}
	}
	policy.uid = 1001
	if _, err := policy.Authenticate("root", "127.0.0.1", false, peers["root"], tls.ConnectionState{}, false); err == nil {
		t.Fatal("unprivileged server accepted root")
	}
	policy.uid = 0
	policy.backend.Check = func(*user.User) (string, error) { return "", denied }
	if _, err := policy.Authenticate("alice", "127.0.0.1", false, peers["alice"], tls.ConnectionState{}, false); err == nil {
		t.Fatal("disabled account accepted")
	}
	if validShell("/usr/sbin/nologin") || validShell("/bin/false") {
		t.Fatal("invalid login shell")
	}
}
