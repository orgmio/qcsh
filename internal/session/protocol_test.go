package session

import (
	"bytes"
	"testing"

	"github.com/andybalholm/brotli"
)

func TestFrameRoundTrip(t *testing.T) {
	var wire bytes.Buffer
	f := frames{out: &wire}
	for _, data := range [][]byte{nil, []byte("hello\x00\n"), make([]byte, maxFrame)} {
		if err := f.send(stdout, data); err != nil {
			t.Fatal(err)
		}
		kind, got, err := receive(&wire)
		if err != nil || kind != stdout || !bytes.Equal(got, data) {
			t.Fatalf("frame size %d: %v", len(data), err)
		}
	}
	if err := f.send(stdin, make([]byte, maxFrame+1)); err == nil {
		t.Fatal("accepted oversized frame")
	}
	if _, _, err := receive(bytes.NewReader([]byte{stdin, 0, 0, 0, 2, 1})); err == nil {
		t.Fatal("accepted truncated frame")
	}
}

func TestBrotliFrames(t *testing.T) {
	for _, kind := range []byte{stdin, stdout, stderr, passwordFrame, ticket, start} {
		for _, size := range []int{255, 256, maxFrame} {
			var wire bytes.Buffer
			f := frames{out: &wire, brotli: true}
			data := bytes.Repeat([]byte("a"), size)
			if err := f.send(kind, data); err != nil {
				t.Fatal(err)
			}
			want := (kind == stdin || kind == stdout || kind == stderr) && size >= 256
			if (wire.Bytes()[0]&compressed != 0) != want {
				t.Fatalf("unexpected compression for kind %d size %d", kind, size)
			}
			if want {
				if _, _, err := receive(bytes.NewReader(wire.Bytes())); err == nil {
					t.Fatal("accepted unnegotiated compression")
				}
			}
			k, got, err := readFrame(&wire, true)
			if err != nil || k != kind || !bytes.Equal(data, got) {
				t.Fatalf("round trip kind %d size %d: %v", kind, size, err)
			}
		}
	}
}

func TestBrotliLimits(t *testing.T) {
	var buf bytes.Buffer
	w := brotli.NewWriter(&buf)
	if _, err := w.Write(make([]byte, maxFrame+1)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	for _, payload := range [][]byte{buf.Bytes(), {0xff}} {
		var wire bytes.Buffer
		f := frames{out: &wire}
		if err := f.send(stdout|compressed, payload); err != nil {
			t.Fatal(err)
		}
		if _, _, err := readFrame(&wire, true); err == nil {
			t.Fatal("accepted invalid compressed frame")
		}
	}
}

type countWriter struct {
	bytes.Buffer
	writes int
}

func (w *countWriter) Write(p []byte) (int, error) {
	w.writes++
	return w.Buffer.Write(p)
}

func TestInteractiveFrameWrite(t *testing.T) {
	for _, kind := range []byte{stdin, stdout, resize} {
		var w countWriter
		f := frames{out: &w}
		if err := f.send(kind, []byte("x")); err != nil {
			t.Fatal(err)
		}
		if w.writes != 1 {
			t.Fatalf("got %d writes for one key", w.writes)
		}
		k, data, err := receive(&w.Buffer)
		if err != nil || k != kind || string(data) != "x" {
			t.Fatal("invalid frame")
		}
	}
}
