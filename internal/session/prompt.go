package session

import (
	"bytes"
	"strconv"
)

// 只跟踪单行提示符和光标列，不推测全屏程序或跨行编辑。
type promptLine struct {
	col                       int
	last                      byte
	ready, unknown, alternate bool
}

func (l *promptLine) observe(data []byte) {
	for len(data) > 0 {
		b := data[0]
		data = data[1:]
		switch b {
		case '\r':
			l.col, l.last, l.unknown = 0, 0, false
		case '\n':
			l.last, l.ready = 0, false
		case '\x1b':
			if len(data) == 0 {
				l.unknown = true
				return
			}
			kind := data[0]
			data = data[1:]
			switch kind {
			case ']':
				end := bytes.IndexAny(data, "\a\x1b")
				if end < 0 {
					l.unknown = true
					return
				}
				// OSC 133 标记命令行输入的起点。
				if bytes.Equal(data[:end], []byte("133;B")) {
					l.ready = true
				}
				data = data[end+1:]
				if len(data) > 0 && data[0] == '\\' {
					data = data[1:]
				}
			case '[':
				i := 0
				for i < len(data) && data[i] >= 0x20 && data[i] < 0x40 {
					i++
				}
				if i == len(data) {
					l.unknown = true
					return
				}
				l.control(data[i], data[:i])
				data = data[i+1:]
			default:
				l.unknown = true
			}
		default:
			if b < 32 || b == 127 {
				l.unknown = true
				continue
			}
			l.col++
			l.ready = b == ' ' && bytes.IndexByte([]byte("$#%>"), l.last) >= 0
			l.last = b
		}
	}
}

func (l *promptLine) control(final byte, params []byte) {
	switch final {
	case 'm', 'K':
	case 'C', 'D', 'G':
		n, err := strconv.Atoi(string(params))
		if len(params) == 0 {
			n, err = 1, nil
		}
		if err != nil || n < 1 || n > 65535 {
			l.unknown = true
			return
		}
		switch final {
		case 'C':
			l.col += n
		case 'D':
			l.col = max(0, l.col-n)
		case 'G':
			l.col = n - 1
		}
	case 'h', 'l':
		switch string(params) {
		case "?1049", "?47", "?1047":
			l.alternate = final == 'h'
			l.ready = false
			l.unknown = true
		}
	default:
		l.unknown = true
	}
}
