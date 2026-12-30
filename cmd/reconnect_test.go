//go:build linux || darwin

package cmd

import (
	"context"
	"io"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/apernet/quic-go"
	"github.com/creack/pty"
	"github.com/orgmio/qcsh/internal/config"
	"github.com/orgmio/qcsh/internal/session"
	"github.com/orgmio/qcsh/internal/transport"
)

type testWriter func([]byte)

func (w testWriter) Write(p []byte) (int, error) { w(p); return len(p), nil }

func TestReconnect(t *testing.T) {
	testReconnect(t, false)
}

func TestReconnectAfterNetworkChange(t *testing.T) {
	testReconnect(t, true)
}

func testReconnect(t *testing.T, changeNetwork bool) {
	addr, a := testServer(t)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	master, slave, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer slave.Close()
	defer master.Close()
	dial := func(ctx context.Context) (*quic.Conn, error) {
		return transport.DialInteractive(ctx, addr, func(string) error { return nil }, nil)
	}
	var offline atomic.Bool
	initial := addr
	if changeNetwork {
		initial = relayUDP(t, addr, &offline)
	}
	conn, err := transport.DialInteractive(ctx, initial, func(string) error { return nil }, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.CloseWithError(0, "")
	stream, err := conn.OpenStreamSync(ctx)
	if err != nil {
		t.Fatal(err)
	}
	stream.SetDeadline(time.Now().Add(17 * time.Second))
	testCtx := ctx
	var out strings.Builder
	var disconnected time.Time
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
			if changeNetwork {
				disconnected = time.Now()
				offline.Store(true)
			} else {
				conn.CloseWithError(1, "test disconnect")
			}
		}
	})
	c.Stderr = testWriter(func(b []byte) {
		if strings.Contains(string(b), "Reconnected.") {
			if changeNetwork {
				elapsed := time.Since(disconnected)
				t.Logf("network change recovery: %v", elapsed)
				if elapsed > 7*time.Second {
					t.Errorf("slow recovery: %v", elapsed)
				}
			}
			io.WriteString(master, "echo after-$PWD; exit 17\r")
		}
	})
	err = c.RunContext(ctx, stream, a.Username, nil, []byte(testPassword))
	if strings.Count(out.String(), testWelcome) != 1 || err != session.ExitStatus(17) || strings.Count(out.String(), "before-/") != 1 || !strings.Contains(out.String(), "after-/") || reused {
		t.Fatalf("exit=%v TLS resumed=%v output=%q", err, reused, out.String())
	}
}

// 首次连接经过中继，换网后旧路径双向丢包，新连接直接访问服务端。
func relayUDP(t *testing.T, addr string, offline *atomic.Bool) string {
	server, err := net.ResolveUDPAddr("udp", addr)
	if err != nil {
		t.Fatal(err)
	}
	relay, err := net.ListenUDP("udp", &net.UDPAddr{IP: server.IP})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { relay.Close() })
	go func() {
		buf := make([]byte, 65535)
		var client *net.UDPAddr
		for {
			n, from, err := relay.ReadFromUDP(buf)
			if err != nil {
				return
			}
			if offline.Load() {
				continue
			}
			to := server
			if from.Port == server.Port && from.IP.Equal(server.IP) {
				to = client
			} else {
				client = from
			}
			if to != nil {
				relay.WriteToUDP(buf[:n], to)
			}
		}
	}()
	return relay.LocalAddr().String()
}

func TestReconnectStop(t *testing.T) {
	for _, mode := range []string{"shutdown", "dial", "response"} {
		t.Run(mode, func(t *testing.T) {
			addr, a, shutdown := stoppableServer(t, func(*config.Config) {})
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			master, slave, err := pty.Open()
			if err != nil {
				t.Fatal(err)
			}
			defer master.Close()
			defer slave.Close()
			dial := func(address string) (*quic.Conn, error) {
				return transport.DialInteractive(ctx, address, func(string) error { return nil }, nil)
			}
			conn, err := dial(addr)
			if err != nil {
				t.Fatal(err)
			}
			defer conn.CloseWithError(0, "")
			stream, err := conn.OpenStreamSync(ctx)
			if err != nil {
				t.Fatal(err)
			}
			stream.SetDeadline(time.Now().Add(6 * time.Second))
			var offline atomic.Bool
			relay := relayUDP(t, addr, &offline)
			var status strings.Builder
			var started bool
			var interrupted time.Time
			c := session.Client{Stdin: slave, Stderr: &status}
			c.Stdout = testWriter(func([]byte) {
				if started {
					return
				}
				started = true
				if mode == "shutdown" {
					shutdown()
				} else {
					conn.CloseWithError(1, "test disconnect")
				}
			})
			c.Reconnect = func(attempt context.Context) (*quic.Conn, error) {
				if mode == "shutdown" {
					t.Fatal("retried after shutdown")
				}
				if mode == "dial" {
					interrupted = time.Now()
					master.Write([]byte{3})
					<-attempt.Done()
					return nil, attempt.Err()
				}
				next, e := dial(relay)
				if e != nil {
					t.Fatal(e)
				}
				offline.Store(true)
				interrupted = time.Now()
				time.AfterFunc(100*time.Millisecond, func() { master.Write([]byte{3}) })
				return next, nil
			}
			err = c.RunContext(ctx, stream, a.Username, nil, []byte(testPassword))
			if mode == "shutdown" {
				if err != nil || !strings.Contains(status.String(), "Connection closed by server.") {
					t.Fatalf("exit=%v status=%q", err, status.String())
				}
			} else if err != session.ExitStatus(130) || time.Since(interrupted) > time.Second {
				t.Fatalf("exit=%v elapsed=%v status=%q", err, time.Since(interrupted), status.String())
			}
		})
	}
}
