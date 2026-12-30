package session

import (
	"bytes"
	"strings"
	"testing"
)

func TestImmediateEcho(t *testing.T) {
	var out bytes.Buffer
	p := predictor{out: &out, cols: 80}
	defer p.reset(0)
	p.output([]byte("$ "))
	p.input([]byte("a"))
	p.input([]byte("b"))
	if out.String() != "$ " {
		t.Fatal("predicted before confirmation")
	}
	p.output([]byte("a"))
	p.input([]byte("c"))
	if out.String() != "$ abc" {
		t.Fatalf("preview: %q", out.String())
	}
	p.output([]byte("bc"))
	if out.String() != "$ abc" {
		t.Fatalf("duplicate: %q", out.String())
	}
}

func TestEchoConfirmationPerLine(t *testing.T) {
	var out bytes.Buffer
	p := predictor{out: &out, cols: 80}
	defer p.reset(0)
	p.output([]byte("$ "))
	for line := 1; line <= 3; line++ {
		out.Reset()
		p.input([]byte("a"))
		p.input([]byte("b"))
		if out.Len() != 0 {
			t.Fatalf("line %d predicted before first echo: %q", line, out.String())
		}
		p.output([]byte("a"))
		p.input([]byte("c"))
		if out.String() != "abc" {
			t.Fatalf("line %d delayed preview: %q", line, out.String())
		}
		// 覆盖按回车时回显已到齐和仍在传输的两种情况。
		if line == 1 {
			p.output([]byte("bc"))
			p.input([]byte("\r"))
			p.output([]byte("\r\n$ "))
		} else {
			p.input([]byte("\r"))
			p.output([]byte("bc\r\n$ "))
		}
		if out.String() != "abc\r\n$ " {
			t.Fatalf("line %d unexpected output: %q", line, out.String())
		}
	}
}

func TestBackspaceEcho(t *testing.T) {
	for _, erase := range []string{"\b \b", "\b\x1b[K"} {
		var out bytes.Buffer
		p := predictor{out: &out, cols: 80}
		defer p.reset(0)
		p.output([]byte("$ "))
		p.input([]byte("a"))
		p.output([]byte("a"))
		out.Reset()
		for _, key := range []byte("b\x7f\x7fc") {
			p.input([]byte{key})
		}
		if out.String() != "b\b \b\b \bc" {
			t.Fatalf("preview: %q", out.String())
		}
		out.Reset()
		p.output([]byte("b" + erase + erase + "c"))
		if out.Len() != 0 {
			t.Fatalf("duplicate: %q", out.String())
		}
		p.input([]byte{127})
		p.output([]byte("X"))
		if out.String() != "\b \bcX" {
			t.Fatalf("rollback: %q", out.String())
		}
	}
}

func TestEchoBoundaries(t *testing.T) {
	for _, key := range []string{"\r", "\x1b[A", "\x03", "\t", "中文", "paste"} {
		var out bytes.Buffer
		p := predictor{out: &out, cols: 80}
		p.output([]byte("# "))
		p.input([]byte("a"))
		p.output([]byte("a"))
		p.input([]byte(key))
		out.Reset()
		p.input([]byte("s"))
		if out.Len() != 0 {
			t.Fatalf("predicted after %q", key)
		}
		p.reset(0)
	}
	for _, prompt := range []string{"Password: ", "\x1b[?1049h\r# ", "long prompt$ ", "\x1b[H$ "} {
		var out bytes.Buffer
		p := predictor{out: &out, cols: 10}
		p.output([]byte(prompt))
		p.input([]byte("a"))
		p.output([]byte("a"))
		out.Reset()
		p.input([]byte("b"))
		if out.Len() != 0 {
			t.Fatalf("predicted at %q", prompt)
		}
		p.reset(0)
	}
}

func TestFishEchoCorrection(t *testing.T) {
	var out bytes.Buffer
	p := predictor{out: &out, cols: 80}
	p.output([]byte("\rhost> \x1b]133;B\x1b\\\x1b[K\r\x1b[6C"))
	p.input([]byte("e"))
	p.output([]byte("e\r\x1b[7C\be\r\x1b[7C"))
	out.Reset()
	p.input([]byte("c"))
	if out.String() != "c" {
		t.Fatal("missing prediction")
	}
	p.output([]byte("X"))
	if !strings.HasSuffix(out.String(), "\b \bX") {
		t.Fatalf("correction: %q", out.String())
	}
	p.reset(0)
}

func TestEnterWhileEchoPending(t *testing.T) {
	var out bytes.Buffer
	p := predictor{out: &out, cols: 80}
	p.output([]byte("$ "))
	p.input([]byte("a"))
	p.output([]byte("a"))
	p.input([]byte("b"))
	p.input([]byte("\r"))
	p.input([]byte("s"))
	if out.String() != "$ ab" {
		t.Fatalf("unexpected preview: %q", out.String())
	}
	p.output([]byte("b\r\nPassword: "))
	p.input([]byte("x"))
	if out.String() != "$ ab\r\nPassword: " {
		t.Fatalf("unexpected output: %q", out.String())
	}
	p.reset(0)
}

func TestFishPendingRedraw(t *testing.T) {
	for _, split := range []bool{false, true} {
		var out bytes.Buffer
		p := predictor{out: &out, cols: 80}
		defer p.reset(0)
		p.output([]byte("> "))
		p.input([]byte("a"))
		p.output([]byte("a"))
		p.input([]byte("b"))
		p.input([]byte("c"))
		out.Reset()
		const redraw = "\r\x1b[4C\x1b[K"
		if split {
			p.output([]byte("b"))
			p.output([]byte(redraw))
		} else {
			p.output([]byte("b" + redraw))
		}
		p.output([]byte("c"))
		if out.String() != redraw+"c" {
			t.Fatalf("split=%v: %q", split, out.String())
		}
	}
}
