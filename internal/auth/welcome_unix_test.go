//go:build linux || darwin

package auth

import (
	"strings"
	"testing"
)

func TestWelcome(t *testing.T) {
	const record = "alice pts/0 192.0.2.1 Fri Jan 10 10:15 - 11:00"
	for _, out := range []string{"", "wtmp begins Fri Jan 10 2014", "bob pts/0 host Fri Jan 10", "alice pts/0 \x1b[2J Fri Jan 10"} {
		if lastEntry("alice", out) != "" {
			t.Fatalf("invalid history accepted: %q", out)
		}
	}
	last := lastEntry("alice", record)
	if !strings.HasPrefix(last, "Last login: ") || !strings.Contains(last, "192.0.2.1") {
		t.Fatal(last)
	}
	if got := welcome("Welcome\n", "", true); got != "Welcome\n" {
		t.Fatal(got)
	}
	if got := welcome("Welcome\nLast login: yesterday\n", last, true); strings.Count(got, "Last login:") != 1 {
		t.Fatal(got)
	}
}
