//go:build linux || darwin

package cmd

import (
	"context"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"testing"

	"github.com/orgmio/qcsh/internal/auth"
	"github.com/orgmio/qcsh/internal/session"
	"github.com/orgmio/qcsh/internal/transport"
)

const testPassword = "qcsh-test-fixture"

func testServer(t *testing.T) (string, auth.Account) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("run shell tests as a regular user")
	}
	cfg, err := loadServerConfig("../config.toml", false)
	if os.IsNotExist(err) {
		t.Skip("local config.toml required")
	}
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Clean(cfg.Directory) != "config" {
		t.Fatal("expected config/ for local tests")
	}
	dir, err := os.MkdirTemp("../config", "session-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	dir, _ = filepath.Abs(dir)
	current, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	u := *current
	u.HomeDir = dir
	loginShell, err := auth.CheckLogin(current)
	if err != nil {
		t.Fatal(err)
	}
	a := auth.Account{User: &u, Shell: loginShell}
	backend := auth.Backend{Password: func(name, remote string, password []byte) error {
		if name != current.Username || remote != "127.0.0.1" || string(password) != testPassword {
			return fmt.Errorf("unexpected login")
		}
		return nil
	}}
	backend.KeyAccount = func(name, remote string) error {
		if name != current.Username {
			return fmt.Errorf("unexpected login")
		}
		return nil
	}
	backend.Check = func(_ *user.User) (string, error) { return auth.CheckLogin(current) }
	backend.Lookup = func(name string) (*user.User, error) {
		if name == current.Username {
			return &u, nil
		}
		return user.Lookup(name)
	}
	cert, err := auth.LoadServerCertificate(dir)
	if err != nil {
		t.Fatal(err)
	}
	listener, err := transport.Listen("127.0.0.1:0", cert)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- transport.Serve(ctx, listener, session.NewServer(ctx, auth.NewPolicyWithBackend(backend)).Serve)
	}()
	t.Cleanup(func() { cancel(); <-done })
	return listener.Addr().String(), a
}
