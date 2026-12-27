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
	"os/user"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/apernet/quic-go"
	"github.com/creack/pty"
	"github.com/orgmio/qcsh/cmd/auth"
	"github.com/orgmio/qcsh/cmd/session"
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
	a := auth.Account{User: &u}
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
	backend.Check = func(_ *user.User) error { return auth.CheckLogin(current) }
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

func TestSession(t *testing.T) {
	addr, a := testServer(t)
	for _, tc := range []struct {
		name, user, password, wantOut, wantErr string
		status                                 session.ExitStatus
	}{
		{"brotli", a.Username, testPassword, strings.Repeat("hello", 4096), "err", 17},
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
			err = client.Run(stream, tc.user, []string{"cat; printf err >&2; exit 17"}, []byte(tc.password))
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
		if bytes.ContainsAny(buf[:n], "$#%") {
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
	io.WriteString(master, "for i in 1 2 3 4 5; do stty size; sleep 0.1; done; exit 0\r")
	io.Copy(&result, master)
	if bytes.Contains(result.Bytes(), []byte(testPassword)) {
		t.Fatal("password echoed")
	}
	if err := child.Wait(); err != nil || !bytes.Contains(result.Bytes(), []byte("37 99")) {
		t.Fatalf("terminal: %s: %v", result.String(), err)
	}
}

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
			io.WriteString(master, "v=alive; echo before-$v\r")
		}
		if !dropped && strings.Contains(out.String(), "before-alive") {
			dropped = true
			conn.CloseWithError(1, "test disconnect")
		}
	})
	c.Stderr = testWriter(func(b []byte) {
		if strings.Contains(string(b), "Reconnected.") {
			io.WriteString(master, "echo after-$v; exit 17\r")
		}
	})
	err = c.RunContext(ctx, stream, a.Username, nil, []byte(testPassword))
	if err != session.ExitStatus(17) || strings.Count(out.String(), "before-alive") != 1 || !strings.Contains(out.String(), "after-alive") || reused {
		t.Fatalf("exit=%v TLS resumed=%v output=%q", err, reused, out.String())
	}
}
