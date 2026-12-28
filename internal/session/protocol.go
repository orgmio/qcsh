// Package session 管理单条 QUIC 双向流上的命令和交互终端。
package session

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/andybalholm/brotli"
)

// ExitStatus 保留远端程序的非零退出码。
type ExitStatus byte

func (e ExitStatus) Error() string { return fmt.Sprintf("remote exit %d", e) }

const (
	start byte = iota + 1
	stdin
	resize
	eof
	stdout
	stderr
	exit
	passwordFrame
	keyFrame
	ticket
	resume
	resumed
	retry
	expired
	brotliReady
	compressed byte = 0x80
	maxFrame        = 64 << 10
)

type request struct {
	Brotli     bool `json:",omitempty"`
	User, Term string
	Command    []string
	Rows, Cols uint16
}

// 帧头为一个类型字节和四个长度字节，输出和错误可并发写入。
type frames struct {
	mu     sync.Mutex
	out    io.Writer
	brotli bool
}

func compressible(kind byte) bool {
	return kind == stdin || kind == stdout || kind == stderr
}

func (f *frames) send(kind byte, data []byte) error {
	if len(data) > maxFrame {
		return errors.New("frame too large")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.out == nil {
		return nil
	}
	// 每帧独立压缩，重连时可以从任意原始字节偏移重放。
	if f.brotli && compressible(kind) && len(data) >= 256 {
		var buf bytes.Buffer
		w := brotli.NewWriterLevel(&buf, brotli.BestSpeed)
		if _, err := w.Write(data); err != nil {
			return err
		}
		if err := w.Close(); err != nil {
			return err
		}
		if buf.Len() < len(data) {
			kind |= compressed
			data = buf.Bytes()
		}
	}
	// 短输入和回显一次写入，避免拆开帧头和正文。大帧仍直接使用原缓冲区。
	if len(data) <= 1024 && (kind == stdin || kind == stdout || kind == stderr || kind == resize) {
		packet := make([]byte, 5+len(data))
		packet[0] = kind
		binary.BigEndian.PutUint32(packet[1:], uint32(len(data)))
		copy(packet[5:], data)
		_, err := f.out.Write(packet)
		return err
	}
	var header [5]byte
	header[0] = kind
	binary.BigEndian.PutUint32(header[1:], uint32(len(data)))
	if _, err := f.out.Write(header[:]); err != nil {
		return err
	}
	if len(data) == 0 {
		return nil
	}
	_, err := f.out.Write(data)
	return err
}

func receive(in io.Reader) (byte, []byte, error) {
	return readFrame(in, false)
}

func readFrame(in io.Reader, allowBrotli bool) (byte, []byte, error) {
	var h [5]byte
	if _, err := io.ReadFull(in, h[:]); err != nil {
		return 0, nil, err
	}
	n := binary.BigEndian.Uint32(h[1:])
	if n > maxFrame {
		return 0, nil, errors.New("frame too large")
	}
	data := make([]byte, n)
	_, err := io.ReadFull(in, data)
	if err != nil || h[0]&compressed == 0 {
		return h[0], data, err
	}
	kind := h[0] &^ compressed
	if !allowBrotli || !compressible(kind) {
		return 0, nil, errors.New("unexpected compressed frame")
	}
	decoded, err := io.ReadAll(io.LimitReader(brotli.NewReader(bytes.NewReader(data)), maxFrame+1))
	if err != nil {
		return 0, nil, err
	}
	if len(decoded) > maxFrame {
		return 0, nil, errors.New("decompressed frame too large")
	}
	return kind, decoded, nil
}

type token [32]byte

func (f *frames) replace(w io.Writer) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.out = w
}
