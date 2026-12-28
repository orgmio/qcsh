//go:build linux || darwin

package cmd

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/orgmio/qcsh/internal/auth"
	"github.com/orgmio/qcsh/internal/config"
	"github.com/orgmio/qcsh/internal/session"
	"github.com/orgmio/qcsh/internal/transport"
)

const testPassword = "qcsh-test-fixture"

func testServer(t *testing.T) (string, auth.Account) {
	t.Helper()
	return configuredServer(t, func(*config.Config) {})
}

func configuredServer(t *testing.T, configure func(*config.Config)) (string, auth.Account) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("run shell tests as a regular user")
	}
	if _, err := os.Stat("../config.toml"); os.IsNotExist(err) {
		t.Skip("local config.toml required")
	}
	cfg, err := config.Load("../config.toml")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Clean(cfg.Server.WorkDir) != "config" {
		t.Fatal("expected config/ for local tests")
	}
	configure(&cfg)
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
	backend.Begin = func(name, remote string, password []byte) (auth.Login, error) {
		if password != nil {
			if err := backend.Password(name, remote, password); err != nil {
				return nil, err
			}
		} else if err := backend.KeyAccount(name, remote); err != nil {
			return nil, err
		}
		login := &testLogin{}
		t.Cleanup(func() {
			if !login.closed.Load() {
				t.Error("login session not closed")
			}
		})
		return login, nil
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
	listener, err := transport.Listen("127.0.0.1:0", auth.ServerCertificateGetter(dir, cert))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		log := slog.New(slog.DiscardHandler)
		server := session.NewServer(ctx, auth.NewPolicyWithBackend(backend, cfg.Auth), cfg, log)
		done <- transport.Serve(ctx, listener, cfg.Session.MaxConnections, log, server.Serve)
	}()
	t.Cleanup(func() { cancel(); <-done })
	return listener.Addr().String(), a
}

const testWelcome = "QCSH login fixture"

type testLogin struct{ closed atomic.Bool }

func (*testLogin) Open(tty string) (string, error) {
	if !strings.HasPrefix(tty, "/dev/") {
		return "", fmt.Errorf("invalid terminal")
	}
	return testWelcome + "\n", nil
}
func (l *testLogin) Close() error { l.closed.Store(true); return nil }
