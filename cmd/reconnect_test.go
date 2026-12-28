//go:build linux || darwin

package cmd

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/apernet/quic-go"
	"github.com/creack/pty"
	"github.com/orgmio/qcsh/internal/session"
	"github.com/orgmio/qcsh/internal/transport"
)

type testWriter func([]byte)

func (w testWriter) Write(p []byte) (int, error) { w(p); return len(p), nil }

func TestReconnect(t *testing.T) {
	addr, a := testServer(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	master, slave, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer slave.Close()
	defer master.Close()
	dial := func(ctx context.Context) (*quic.Conn, error) {
		return transport.Dial(ctx, addr, func(string) error { return nil })
	}
	conn, err := dial(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseWithError(0, "")
	stream, err := conn.OpenStreamSync(ctx)
	if err != nil {
		t.Fatal(err)
	}
	stream.SetDeadline(time.Now().Add(8 * time.Second))
	testCtx := ctx
	var out strings.Builder
	started, dropped, reused := false, false, false
	c := session.Client{Stdin: slave, Reconnect: func(ctx context.Context) (*quic.Conn, error) {
		next, e := dial(ctx)
		if e == nil {
			reused = reused || next.ConnectionState().TLS.DidResume
			context.AfterFunc(testCtx, func() { next.CloseWithError(0, "") })
		}
		return next, e
	}}
	c.Stdout = testWriter(func(b []byte) {
		out.Write(b)
		if !started {
			started = true
			io.WriteString(master, "cd /; echo before-$PWD\r")
		}
		if !dropped && strings.Contains(out.String(), "before-/") {
			dropped = true
			conn.CloseWithError(1, "test disconnect")
		}
	})
	c.Stderr = testWriter(func(b []byte) {
		if strings.Contains(string(b), "Reconnected.") {
			io.WriteString(master, "echo after-$PWD; exit 17\r")
		}
	})
	err = c.RunContext(ctx, stream, a.Username, nil, []byte(testPassword))
	if strings.Count(out.String(), testWelcome) != 1 || err != session.ExitStatus(17) || strings.Count(out.String(), "before-/") != 1 || !strings.Contains(out.String(), "after-/") || reused {
		t.Fatalf("exit=%v TLS resumed=%v output=%q", err, reused, out.String())
	}
}
