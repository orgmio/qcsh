//go:build linux || darwin

package session

import (
	"io"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"
)

func TestReconnectRestoresCursor(t *testing.T) {
	t.Setenv("TERM", "xterm")
	master, slave, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer master.Close()
	defer slave.Close()
	if err := pty.Setsize(slave, &pty.Winsize{Rows: 24, Cols: 16}); err != nil {
		t.Fatal(err)
	}
	status := newReconnectStatus(slave)
	status.show("retry\n" + strings.Repeat("x", 80))
	status.finish(true)
	want := "\x1bD\x1b7\r\x1b[2KReconnecting, i\x1b8\x1b7\r\x1b[2Kretry?xxxxxxxxx\x1b8\x1b[2K\x1b[A"
	timer := time.AfterFunc(3*time.Second, func() { slave.Close() })
	defer timer.Stop()
	data := make([]byte, len(want))
	if _, err := io.ReadFull(master, data); err != nil {
		t.Fatal(err)
	}
	if string(data) != want {
		t.Fatalf("unexpected status output: %q", data)
	}
}
