//go:build darwin || linux

package cmd

import (
	"bytes"
	"crypto/ed25519"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/orgmio/qcsh/internal/auth"
	"github.com/orgmio/qcsh/internal/config"
	"github.com/orgmio/qcsh/internal/session"
	"github.com/orgmio/qcsh/internal/transport"
)

func TestKeyLogin(t *testing.T) {
	addr, a := testServer(t)
	home := filepath.Join(a.HomeDir, "client")
	t.Setenv("HOME", home)
	if err := keygenCmd.RunE(keygenCmd, nil); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".qcsh", auth.IdentityName)
	identity, err := auth.SelectIdentity(home, path, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = auth.GenerateIdentity(path); err == nil {
		t.Fatal("replaced existing key")
	}
	pub, err := os.ReadFile(path + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	keys := filepath.Join(a.HomeDir, ".qcsh", "authorized_keys")
	if err = os.Mkdir(filepath.Dir(keys), 0700); err != nil {
		t.Fatal(err)
	}
	attempt := func(want byte) {
		t.Helper()
		conn, err := transport.DialIdentity(t.Context(), addr, func(string) error { return nil }, identity)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.CloseWithError(0, "")
		s, err := conn.OpenStreamSync(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		s.SetDeadline(time.Now().Add(5 * time.Second))
		client := session.Client{Stdin: bytes.NewReader(nil), Stdout: io.Discard, Stderr: io.Discard}
		if err := client.Run(s, a.Username, []string{"exit 19"}, nil); err != session.ExitStatus(want) {
			t.Fatalf("expected %d got %v", want, err)
		}
	}
	attempt(126)
	if err = os.WriteFile(keys, append([]byte("# laptop\n"), pub...), 0600); err != nil {
		t.Fatal(err)
	}
	attempt(19)
	if err = os.Chmod(keys, 0666); err != nil {
		t.Fatal(err)
	}
	attempt(126)
	if err = os.Remove(keys); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(path+".pub", keys); err != nil {
		t.Fatal(err)
	}
	attempt(126)
}

func TestSelectIdentity(t *testing.T) {
	if _, err := os.Stat("../config.toml"); os.IsNotExist(err) {
		t.Skip("local config.toml required")
	}
	cfg, err := config.Load("../config.toml")
	if err != nil || filepath.Clean(cfg.Server.WorkDir) != "config" {
		t.Fatal("expected config/ for local tests")
	}
	home, err := os.MkdirTemp("../config", "identity-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)
	if key, err := auth.SelectIdentity(home, "", false); key != nil || err != nil {
		t.Fatal("missing default should select password")
	}
	custom := filepath.Join(home, "custom.key")
	if _, err := auth.SelectIdentity(home, custom, false); !os.IsNotExist(err) {
		t.Fatal("missing explicit key should return error")
	}
	path := filepath.Join(home, ".qcsh", auth.IdentityName)
	for _, p := range []string{path, custom} {
		if err := auth.GenerateIdentity(p); err != nil {
			t.Fatal(err)
		}
	}
	first, err := auth.SelectIdentity(home, "", false)
	if err != nil || first == nil {
		t.Fatal("default key not selected")
	}
	second, err := auth.SelectIdentity(home, custom, false)
	if err != nil || second == nil || bytes.Equal(first.PrivateKey.(ed25519.PrivateKey), second.PrivateKey.(ed25519.PrivateKey)) {
		t.Fatal("custom key not selected")
	}
	if key, err := auth.SelectIdentity(home, "", true); key != nil || err != nil {
		t.Fatal("forced password not selected")
	}
	if err := os.WriteFile(path, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := auth.SelectIdentity(home, "", false); err == nil {
		t.Fatal("invalid default key should return error")
	}
}
