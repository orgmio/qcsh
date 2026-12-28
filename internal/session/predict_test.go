package session

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

func TestEchoDelay(t *testing.T) {
	for _, delay := range []time.Duration{10 * time.Millisecond, 150 * time.Millisecond} {
		var out bytes.Buffer
		p := predictor{out: &out, cols: 80}
		now := time.Now()
		p.output([]byte("user@host:~$ "), now)
		out.Reset()
		p.input([]byte("a"), now)
		p.input([]byte("b"), now.Add(time.Millisecond))
		if out.Len() != 0 {
			t.Fatal("predicted before confirmation")
		}
		now = now.Add(delay)
		p.output([]byte("a"), now)
		p.input([]byte("c"), now)
		want := "a"
		if delay >= echoDelay {
			want = "abc"
		}
		if out.String() != want {
			t.Fatalf("delay=%v: %q", delay, out.String())
		}
		p.output([]byte("bc"), now.Add(delay))
		if out.String() != "abc" {
			t.Fatalf("duplicate output: %q", out.String())
		}
		p.reset(0)
	}
}

func TestEchoBoundaries(t *testing.T) {
	now := time.Now()
	for _, key := range []string{"\r", "\x1b[A", "\x03", "\t", "\x7f", "中文", "paste"} {
		var out bytes.Buffer
		p := predictor{out: &out, cols: 80}
		p.output([]byte("# "), now)
		p.input([]byte("a"), now)
		p.output([]byte("a"), now.Add(time.Second))
		p.input([]byte(key), now.Add(time.Second))
		out.Reset()
		p.input([]byte("s"), now.Add(time.Second))
		if out.Len() != 0 {
			t.Fatalf("predicted after %q", key)
		}
		p.reset(0)
	}
	for _, prompt := range []string{"Password: ", "\x1b[?1049h\r# ", "long prompt$ ", "\x1b[H$ "} {
		var out bytes.Buffer
		p := predictor{out: &out, cols: 10}
		p.output([]byte(prompt), now)
		p.input([]byte("a"), now)
		p.output([]byte("a"), now.Add(time.Second))
		out.Reset()
		p.input([]byte("b"), now.Add(time.Second))
		if out.Len() != 0 {
			t.Fatalf("predicted at %q", prompt)
		}
		p.reset(0)
	}
}

func TestFishEchoCorrection(t *testing.T) {
	var out bytes.Buffer
	p := predictor{out: &out, cols: 80}
	now := time.Now()
	p.output([]byte("\rhost> \x1b]133;B\x1b\\\x1b[K\r\x1b[6C"), now)
	p.input([]byte("e"), now)
	p.output([]byte("e\r\x1b[7C\be\r\x1b[7C"), now.Add(time.Second))
	out.Reset()
	p.input([]byte("c"), now.Add(time.Second))
	if out.String() != "c" {
		t.Fatal("missing prediction")
	}
	p.output([]byte("X"), now.Add(2*time.Second))
	if !strings.HasSuffix(out.String(), "\b \bX") {
		t.Fatalf("correction: %q", out.String())
	}
	p.reset(0)
}

func TestEnterWhileEchoPending(t *testing.T) {
	var out bytes.Buffer
	p := predictor{out: &out, cols: 80}
	now := time.Now()
	p.output([]byte("$ "), now)
	p.input([]byte("a"), now)
	p.output([]byte("a"), now.Add(time.Second))
	p.input([]byte("b"), now.Add(time.Second))
	p.input([]byte("\r"), now.Add(time.Second))
	p.input([]byte("s"), now.Add(time.Second))
	if out.String() != "$ ab" {
		t.Fatalf("unexpected preview: %q", out.String())
	}
	p.output([]byte("b\r\nPassword: "), now.Add(2*time.Second))
	p.input([]byte("x"), now.Add(2*time.Second))
	if out.String() != "$ ab\r\nPassword: " {
		t.Fatalf("unexpected output: %q", out.String())
	}
	p.reset(0)
}
