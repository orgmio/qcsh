package session

import (
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"
)

type reconnectStatus struct {
	out   io.Writer
	width int
	lost  bool
}

func newReconnectStatus(out io.Writer) *reconnectStatus {
	s := &reconnectStatus{out: out}
	if file, ok := out.(*os.File); ok && os.Getenv("TERM") != "dumb" {
		if cols, rows, err := term.GetSize(int(file.Fd())); err == nil && cols > 1 && rows > 1 {
			s.width = cols - 1
		}
	}
	if s.width > 0 {
		// 下移一行并保留原列，即使原光标在屏幕底部也能滚动。
		io.WriteString(out, "\x1bD")
	} else {
		io.WriteString(out, "\r\n")
	}
	s.show("Reconnecting, input paused (Ctrl+C to cancel)...")
	return s
}

func (s *reconnectStatus) show(message string) {
	if s.width == 0 {
		fmt.Fprint(s.out, message, "\r\n")
		return
	}
	// 将提示限制在一行，避免错误信息换行后无法返回原输入位置。
	message = strings.Map(func(r rune) rune {
		if r < 32 || r > 126 {
			return '?'
		}
		return r
	}, message)
	fmt.Fprintf(s.out, "\x1b7\r\x1b[2K%.*s\x1b8", s.width, message)
}

func (s *reconnectStatus) finish(success bool) {
	if s.width > 0 {
		io.WriteString(s.out, "\x1b[2K\x1b[A")
	} else if success {
		io.WriteString(s.out, "Reconnected.\r\n")
	}
	if s.lost {
		io.WriteString(s.out, "\r\nSome terminal output was lost.\r\n")
	}
}
