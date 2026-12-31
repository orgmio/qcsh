//go:build linux || darwin

package cmd

import (
	"bufio"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/orgmio/qcsh/internal/auth"
	"github.com/orgmio/qcsh/internal/transport"
)

func TestHostTrust(t *testing.T) {
	addr, account := testServer(t)
	path := filepath.Join(account.HomeDir, "known_hosts")
	for _, tc := range []struct {
		answer string
		accept bool
	}{
		{"no\n", false},
		{"", false},
		{" \n", false},
		{"\n", true},
		{"", true},
	} {
		conn, err := transport.Dial(t.Context(), addr, func(key string) error {
			return auth.VerifyHost(path, addr, key, bufio.NewReader(strings.NewReader(tc.answer)))
		})
		if !tc.accept {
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
	for _, answer := range []string{"n\n", "no\n", "", "y", " \n", "invalid\n"} {
		if err := auth.VerifyHost(path, addr, "changed", bufio.NewReader(strings.NewReader(answer))); err == nil {
			t.Fatalf("accepted changed key with %q", answer)
		}
	}
	for i, answer := range []string{"\n", "y\n", "yes\n", "Y\r\n", "invalid\ny\n"} {
		key := fmt.Sprintf("changed-%d", i)
		if err := auth.VerifyHost(path, addr, key, nil); err == nil {
			t.Fatal("trusted changed key without confirmation")
		}
		if err := auth.VerifyHost(path, addr, key, bufio.NewReader(strings.NewReader(answer))); err != nil {
			t.Fatalf("rejected %q: %v", answer, err)
		}
		if err := auth.VerifyHost(path, addr, key, nil); err != nil {
			t.Fatalf("confirmed key was not saved: %v", err)
		}
	}
}
