package session

import (
	"bytes"
	"io"
	"sync"
	"time"
)

// 只预览已确认会逐字回显的命令行，远端内容始终优先。
type predictor struct {
	mu        sync.Mutex
	out       io.Writer
	line      promptLine
	cols      int
	pending   []byte
	typed     []byte // 仅记录本行已确认的可打印字符，用于撤销退格预览。
	shown     int
	confirmed bool
	timer     *time.Timer
}

func (p *predictor) clear() {
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
	if p.shown > 0 {
		// 从最左侧改动处恢复远端已确认的内容。
		pos, left := len(p.typed), len(p.typed)
		for _, key := range p.pending[:p.shown] {
			if key == 127 {
				pos--
				left = min(left, pos)
			} else {
				pos++
			}
		}
		buf := bytes.Repeat([]byte("\b"), pos-left)
		buf = append(buf, p.typed[left:]...)
		extra := max(0, pos-len(p.typed))
		buf = append(buf, bytes.Repeat([]byte(" "), extra)...)
		buf = append(buf, bytes.Repeat([]byte("\b"), extra)...)
		p.out.Write(buf)
	}
	clear(p.typed)
	p.typed = nil
	clear(p.pending)
	p.pending = nil
	p.shown = 0
	p.confirmed = false
}

func (p *predictor) reset(cols int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.clear()
	p.cols = cols
	p.line = promptLine{unknown: true, alternate: p.line.alternate}
}

func (p *predictor) input(data []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cols == 0 || !p.line.ready {
		return
	}
	// 回车之后停止预测，但保留正在路上的回显，避免整行闪烁。
	if len(data) == 1 && data[0] == '\r' && p.shown > 0 {
		p.line.ready = false
		return
	}
	// 只允许删除本行已跟踪的字符，避免退到提示符内。
	del := len(data) == 1 && (data[0] == 127 || data[0] == '\b')
	delta := len(p.pending) - 2*bytes.Count(p.pending, []byte{127})
	if len(data) != 1 || len(p.pending) >= 32 || p.line.unknown || p.line.alternate ||
		(del && (!p.confirmed || len(p.typed)+delta <= 0)) ||
		(!del && (data[0] < ' ' || data[0] > '~' || p.line.col+delta+1 >= p.cols)) {
		p.clear()
		p.line.ready = false
		return
	}
	if len(p.pending) == 0 {
		var timer *time.Timer
		timer = time.AfterFunc(2*time.Second, func() {
			p.mu.Lock()
			defer p.mu.Unlock()
			if p.timer == timer {
				p.clear()
				p.line.ready = false
			}
		})
		p.timer = timer
	}
	key := data[0]
	if del {
		key = 127
	}
	p.pending = append(p.pending, key)
	p.preview()
}

func (p *predictor) preview() {
	if !p.confirmed || len(p.pending) == p.shown {
		return
	}
	p.out.Write(bytes.ReplaceAll(p.pending[p.shown:], []byte{127}, []byte("\b \b")))
	p.shown = len(p.pending)
}

func (p *predictor) output(data []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	// 与预览相同的前缀只确认，不重复显示。偏移仍按完整远端帧计算。
	for len(data) > 0 && len(p.pending) > 0 {
		key := p.pending[0]
		size := 1
		if key == 127 {
			// Readline 可用空格覆盖或清除行尾。
			switch {
			case bytes.HasPrefix(data, []byte("\b \b")):
				size = 3
			case bytes.HasPrefix(data, []byte("\b\x1b[K")):
				size = 4
			default:
				return p.fallback(data)
			}
			p.line.col--
			p.typed[len(p.typed)-1] = 0
			p.typed = p.typed[:len(p.typed)-1]
		} else {
			if data[0] != key {
				break
			}
			p.line.col++
			p.typed = append(p.typed, key)
		}
		if p.shown > 0 {
			p.shown--
		} else if _, err := p.out.Write(data[:size]); err != nil {
			return err
		}
		data = data[size:]
		p.pending[0] = 0
		p.pending = p.pending[1:]
		p.confirmed = p.line.ready
		if len(p.pending) == 0 {
			p.timer.Stop()
			p.timer = nil
		} else {
			p.timer.Reset(2 * time.Second)
		}
	}
	if len(data) == 0 {
		p.preview()
		return nil
	}
	// Fish 重绘后若光标回到原位，补画尚未确认的输入。
	if p.confirmed && bytes.HasPrefix(data, []byte("\r\x1b[")) && !bytes.ContainsAny(data, "\n") && !bytes.Contains(data, []byte("\x1b]")) {
		line := p.line
		line.observe(data)
		if line.col == p.line.col && !line.unknown && !line.alternate {
			if _, err := p.out.Write(data); err != nil {
				return err
			}
			p.shown = 0
			p.preview()
			return nil
		}
	}
	return p.fallback(data)
}

func (p *predictor) fallback(data []byte) error {
	p.clear()
	p.line.observe(data)
	_, err := p.out.Write(data)
	return err
}
