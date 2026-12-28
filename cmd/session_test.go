//go:build linux || darwin

package cmd

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/creack/pty"
	"github.com/orgmio/qcsh/internal/session"
	"github.com/orgmio/qcsh/internal/transport"
)

func TestSession(t *testing.T) {
	addr, a := testServer(t)
	for _, tc := range []struct {
		name, user, password, wantOut, wantErr string
		status                                 session.ExitStatus
	}{
		{"brotli", a.Username, testPassword, strings.Repeat("hello", 4096), "err", 17},
		{"shell", a.Username, testPassword, a.Shell, "err", 17},
		{"command", a.Username, testPassword, "hello", "err", 17},
		{"account", "root", testPassword, "", "Authentication failed\n", 126},
		{"password", a.Username, "wrong", "", "Authentication failed\n", 126},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conn, err := transport.Dial(t.Context(), addr, func(string) error { return nil })
			if err != nil {
				t.Fatal(err)
			}
			defer conn.CloseWithError(0, "")
			stream, err := conn.OpenStreamSync(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			stream.SetDeadline(time.Now().Add(6 * time.Second))
			var out, errOut bytes.Buffer
			input := "hello"
			if tc.name == "brotli" {
				input = tc.wantOut
			}
			client := session.Client{Compress: tc.name == "brotli", Stdin: strings.NewReader(input), Stdout: &out, Stderr: &errOut}
			command := "cat; printf err >&2; exit 17"
			if tc.name == "shell" {
				command = `printf %s "$SHELL"; printf err >&2; exit 17`
			}
			err = client.Run(stream, tc.user, []string{command}, []byte(tc.password))
			if err != tc.status || out.String() != tc.wantOut || errOut.String() != tc.wantErr {
				t.Fatalf("exit=%v stdout=%q stderr=%q", err, out.String(), errOut.String())
			}
		})
	}
}

// 用真实终端运行客户端子进程，检查指纹确认、键盘输入和退出状态。
func TestInteractiveClient(t *testing.T) {
	if os.Getenv("QCSH_TEST_CLIENT") == "1" {
		host, port, _ := net.SplitHostPort(os.Getenv("QCSH_TEST_ADDR"))
		var n uint16
		fmt.Sscan(port, &n)
		err := runClient(t.Context(), os.Getenv("QCSH_TEST_USER"), host, n, nil)
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	addr, a := testServer(t)
	dir, err := os.MkdirTemp("../config", "client-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	dir, _ = filepath.Abs(dir)
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestInteractiveClient$")
	child.Env = append(os.Environ(), "QCSH_TEST_CLIENT=1", "HOME="+dir, "QCSH_TEST_ADDR="+addr, "QCSH_TEST_USER="+a.Username)
	master, err := pty.StartWithSize(child, &pty.Winsize{Cols: 81, Rows: 35})
	if err != nil {
		t.Fatal(err)
	}
	defer master.Close()
	var result bytes.Buffer
	buf := make([]byte, 4096)
	for !bytes.Contains(result.Bytes(), []byte("yes/no")) {
		n, err := master.Read(buf)
		result.Write(buf[:n])
		if err != nil {
			t.Fatalf("prompt: %s: %v", result.String(), err)
		}
	}
	io.WriteString(master, "yes\n")
	for !bytes.Contains(result.Bytes(), []byte("Password: ")) {
		n, err := master.Read(buf)
		result.Write(buf[:n])
		if err != nil {
			t.Fatalf("password prompt: %v", err)
		}
	}
	io.WriteString(master, testPassword+"\n")
	for {
		n, err := master.Read(buf)
		result.Write(buf[:n])
		if err != nil {
			t.Fatalf("shell: %s: %v", result.String(), err)
		}
		if bytes.ContainsAny(buf[:n], "$#%>") {
			break
		}
	}
	io.WriteString(master, "stty size\r")
	for !bytes.Contains(result.Bytes(), []byte("35 81")) {
		n, err := master.Read(buf)
		result.Write(buf[:n])
		if err != nil {
			t.Fatalf("initial size: %s: %v", result.String(), err)
		}
	}
	if err := pty.Setsize(master, &pty.Winsize{Rows: 37, Cols: 99}); err != nil {
		t.Fatal(err)
	}
	io.WriteString(master, "sleep 0.5; stty size; exit 0\r")
	io.Copy(&result, master)
	if bytes.Count(result.Bytes(), []byte(testWelcome)) != 1 {
		t.Fatal("expected one login message")
	}
	if bytes.Contains(result.Bytes(), []byte(testPassword)) {
		t.Fatal("password echoed")
	}
	if err := child.Wait(); err != nil || !bytes.Contains(result.Bytes(), []byte("37 99")) {
		t.Fatalf("terminal: %s: %v", result.String(), err)
	}
}
