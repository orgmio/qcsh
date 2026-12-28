//go:build linux || darwin

package cmd

import (
	"bufio"
	"path/filepath"
	"strings"
	"testing"

	"github.com/orgmio/qcsh/internal/auth"
	"github.com/orgmio/qcsh/internal/transport"
)

func TestHostTrust(t *testing.T) {
	addr, _ := testServer(t)
	path := filepath.Join(t.TempDir(), "known_hosts")
	for _, answer := range []string{"no\n", "yes\n", ""} {
		conn, err := transport.Dial(t.Context(), addr, func(key string) error {
			return auth.VerifyHost(path, addr, key, bufio.NewReader(strings.NewReader(answer)))
		})
		if answer == "no\n" {
			if err == nil {
				t.Fatal("accepted rejected key")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if got := conn.ConnectionState().TLS.NegotiatedProtocol; got != "h3" {
			t.Fatalf("unexpected protocol %q", got)
		}
		conn.CloseWithError(0, "")
	}
	if err := auth.VerifyHost(path, addr, "changed", bufio.NewReader(strings.NewReader("yes\n"))); err == nil {
		t.Fatal("accepted changed key")
	}
}
