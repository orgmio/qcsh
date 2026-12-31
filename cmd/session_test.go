//go:build linux || darwin

package cmd

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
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
		if err == session.ExitStatus(126) {
			os.Exit(126)
		}
		if err != nil {
			t.Fatal(err)
		}
		return
	}
	t.Run("third-success", func(t *testing.T) { testPasswordAttempts(t, testPassword) })
	t.Run("third-failure", func(t *testing.T) { testPasswordAttempts(t, "wrong-three") })
}

func testPasswordAttempts(t *testing.T, last string) {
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
	for !bytes.Contains(result.Bytes(), []byte("Trust this key? [Y/n]")) {
		n, err := master.Read(buf)
		result.Write(buf[:n])
		if err != nil {
			t.Fatalf("prompt: %s: %v", result.String(), err)
		}
	}
	io.WriteString(master, "\n")
	for i, password := range []string{"wrong-one", "wrong-two", last} {
		for bytes.Count(result.Bytes(), []byte("Password: ")) <= i {
			n, err := master.Read(buf)
			result.Write(buf[:n])
			if err != nil {
				t.Fatalf("password prompt %d: %v", i+1, err)
			}
		}
		if i > 0 && !bytes.HasSuffix(result.Bytes(), []byte("Authentication failed\r\nPassword: ")) {
			t.Fatalf("password prompt %d did not start at column one", i+1)
		}
		io.WriteString(master, password+"\n")
	}
	if last != testPassword {
		io.Copy(&result, master)
		err := child.Wait()
		if child.ProcessState.ExitCode() != 126 || bytes.Count(result.Bytes(), []byte("Password: ")) != 3 || bytes.Contains(result.Bytes(), []byte("wrong-")) {
			t.Fatalf("unexpected password retry result: %v", err)
		}
		return
	}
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
	// 同时覆盖原始终端的控制字节和直接送达客户端的中断信号。
	for _, direct := range []bool{false, true} {
		waitFor := func(marker string) {
			start := result.Len()
			for !bytes.Contains(result.Bytes()[start:], []byte(marker)) {
				n, err := master.Read(buf)
				result.Write(buf[:n])
				if err != nil {
					t.Fatalf("waiting for %s (signal=%v): %v", marker, direct, err)
				}
			}
		}
		io.WriteString(master, "sh -c 'tag=interrupt; trap \"echo got-$tag; exit 0\" INT; echo rea\"\"dy-$$; while :; do sleep 1; done'\r")
		waitFor("ready-")
		if direct {
			if err := child.Process.Signal(os.Interrupt); err != nil {
				t.Fatal(err)
			}
		} else {
			io.WriteString(master, "\x03")
		}
		waitFor("got-interrupt")
	}
	if err := pty.Setsize(master, &pty.Winsize{Rows: 37, Cols: 99}); err != nil {
		t.Fatal(err)
	}
	// 分两次写入一个汉字，检查远端命令的实际输出。
	io.WriteString(master, "locale charmap; printf 'utf8-%s\\n' '\xe4")
	io.WriteString(master, "\xb8\xad文'\r")
	io.WriteString(master, "sleep 0.5; stty size\r")
	for !bytes.Contains(result.Bytes(), []byte("37 99")) {
		n, err := master.Read(buf)
		result.Write(buf[:n])
		if err != nil {
			t.Fatalf("resized terminal: %v", err)
		}
	}
	// 空命令行的 Ctrl+D 由远端 shell 处理，正常退出交互会话。
	io.WriteString(master, "\x04")
	io.Copy(&result, master)
	if bytes.Count(result.Bytes(), []byte(testWelcome)) != 1 {
		t.Fatal("expected one login message")
	}
	if bytes.Contains(result.Bytes(), []byte(testPassword)) {
		t.Fatal("password echoed")
	}
	if err := child.Wait(); err != nil || !bytes.Contains(result.Bytes(), []byte("utf8-中文")) || !bytes.Contains(result.Bytes(), []byte("UTF-8")) || !bytes.Contains(result.Bytes(), []byte("37 99")) {
		t.Fatalf("terminal: %s: %v", result.String(), err)
	}
}

func TestStdinReadError(t *testing.T) {
	addr, a := testServer(t)
	conn, err := transport.Dial(t.Context(), addr, func(string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseWithError(0, "")
	stream, err := conn.OpenStreamSync(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	stream.SetDeadline(time.Now().Add(4 * time.Second))
	fault := errors.New("input failure")
	client := session.Client{Stdin: io.MultiReader(strings.NewReader("partial"), iotest.ErrReader(fault)), Stdout: io.Discard, Stderr: io.Discard}
	err = client.Run(stream, a.Username, []string{"cat"}, []byte(testPassword))
	if !errors.Is(err, fault) {
		t.Fatalf("expected stdin error, got %v", err)
	}
}
