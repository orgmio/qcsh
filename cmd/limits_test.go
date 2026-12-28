//go:build linux || darwin

package cmd

import (
	"bytes"
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/orgmio/qcsh/internal/config"
	"github.com/orgmio/qcsh/internal/session"
	"github.com/orgmio/qcsh/internal/transport"
)

func TestSessionSettings(t *testing.T) {
	for _, tc := range []struct {
		name    string
		change  func(*config.Config)
		command string
		want    error
	}{
		{"password", func(c *config.Config) { c.Auth.Password = false }, "exit 0", session.ExitStatus(126)},
		{"idle", func(c *config.Config) { c.Session.Idle = config.Duration(300 * time.Millisecond) }, "sleep 5", session.ExitStatus(137)},
		{"compression", func(c *config.Config) { c.Transport.Compression = false }, "cat", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			addr, a := configuredServer(t, tc.change)
			conn, err := transport.Dial(t.Context(), addr, func(string) error { return nil })
			if err != nil {
				t.Fatal(err)
			}
			defer conn.CloseWithError(0, "")
			stream, err := conn.OpenStreamSync(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			stream.SetDeadline(time.Now().Add(3 * time.Second))
			var out bytes.Buffer
			input := strings.Repeat("test", 1024)
			client := session.Client{Compress: true, Stdin: strings.NewReader(input), Stdout: &out, Stderr: io.Discard}
			if err := client.Run(stream, a.Username, []string{tc.command}, []byte(testPassword)); err != tc.want {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if tc.command == "cat" && out.String() != input {
				t.Fatal("uncompressed output mismatch")
			}
		})
	}
}

func TestConnectionLimit(t *testing.T) {
	addr, _ := configuredServer(t, func(c *config.Config) { c.Session.MaxConnections = 1 })
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	first, err := transport.Dial(ctx, addr, func(string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	defer first.CloseWithError(0, "")
	stream, err := first.OpenStreamSync(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := stream.Write([]byte{1}); err != nil {
		t.Fatal(err)
	}
	second, err := transport.Dial(ctx, addr, func(string) error { return nil })
	if err != nil {
		if !strings.Contains(err.Error(), "connection limit") {
			t.Fatal(err)
		}
		return
	}
	defer second.CloseWithError(0, "")
	select {
	case <-second.Context().Done():
		if !strings.Contains(context.Cause(second.Context()).Error(), "connection limit") {
			t.Fatal(context.Cause(second.Context()))
		}
	case <-ctx.Done():
		t.Fatal("second connection was not rejected")
	}
}
