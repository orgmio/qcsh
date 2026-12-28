package session

import (
	"bytes"
	"io"
	"sync"
	"time"
)

const echoDelay = 60 * time.Millisecond

// 只预览已确认会逐字回显的命令行，远端内容始终优先。
type predictor struct {
	mu              sync.Mutex
	out             io.Writer
	line            promptLine
	cols            int
	pending         []byte
	sent            time.Time
	shown           int
	confirmed, slow bool
	timer           *time.Timer
}

func (p *predictor) clear() {
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
	if p.shown > 0 {
		// 仅擦除本地多画的字符，不清空整行。
		p.out.Write(bytes.Repeat([]byte("\b"), p.shown))
		p.out.Write(bytes.Repeat([]byte(" "), p.shown))
		p.out.Write(bytes.Repeat([]byte("\b"), p.shown))
	}
	clear(p.pending)
	p.pending = nil
	p.shown = 0
	p.confirmed = false
	p.slow = false
}

func (p *predictor) reset(cols int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.clear()
	p.cols = cols
	p.line = promptLine{unknown: true, alternate: p.line.alternate}
}

func (p *predictor) input(data []byte, now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cols == 0 {
		return
	}
	// 回车之后停止预测，但保留正在路上的回显，避免整行闪烁。
	if len(data) == 1 && data[0] == '\r' && p.shown > 0 {
		p.line.ready = false
		return
	}
	if len(data) != 1 || data[0] < ' ' || data[0] > '~' || len(p.pending) >= 32 {
		p.clear()
		p.line.ready = false
		return
	}
	if !p.line.ready || p.line.unknown || p.line.alternate || p.line.col+len(p.pending)+1 >= p.cols {
		return
	}
	if len(p.pending) == 0 {
		p.sent = now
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
	p.pending = append(p.pending, data[0])
	p.preview(now)
}

func (p *predictor) preview(now time.Time) {
	if !p.confirmed || (!p.slow && now.Sub(p.sent) < echoDelay) || len(p.pending) == p.shown {
		return
	}
	n, _ := p.out.Write(p.pending[p.shown:])
	p.shown += n
}

func (p *predictor) output(data []byte, now time.Time) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	// 与预览相同的前缀只确认，不重复显示。偏移仍按完整远端帧计算。
	n := min(len(data), len(p.pending))
	if n > 0 && bytes.Equal(p.pending[:n], data[:n]) {
		hidden := min(n, p.shown)
		p.shown -= hidden
		p.line.col += n
		p.confirmed = p.line.ready
		p.slow = now.Sub(p.sent) >= echoDelay
		clear(p.pending[:n])
		p.pending = p.pending[n:]
		if len(p.pending) == 0 {
			p.timer.Stop()
			p.timer = nil
		} else {
			p.timer.Reset(2 * time.Second)
		}
		if n == len(data) {
			if hidden < n {
				if _, err := p.out.Write(data[hidden:]); err != nil {
					return err
				}
			}
			p.preview(now)
			return nil
		}
		// Fish 会在回显后重绘补全内容并把光标移回输入位置。
		tail := data[n:]
		col := p.line.col
		p.line.observe(tail)
		if p.confirmed && p.line.col == col && !p.line.unknown && !p.line.alternate && bytes.Contains(tail, []byte("\r\x1b[")) && !bytes.ContainsAny(tail, "\n") && !bytes.Contains(tail, []byte("\x1b]")) {
			p.line.ready = true
		} else {
			p.clear()
		}
		_, err := p.out.Write(data[hidden:])
		return err
	}
	p.clear()
	p.line.observe(data)
	_, err := p.out.Write(data)
	return err
}
