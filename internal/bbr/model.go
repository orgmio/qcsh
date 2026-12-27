package bbr

import (
	"math/rand/v2"
	"time"
)

// 参考早期 BBR 草案的四阶段模型，速率单位为字节每秒。
type phase uint8

const (
	startup phase = iota
	drain
	probeBW
	probeRTT
	highGain = 2.885
)

var cycleGains = [...]float64{1.25, 0.75, 1, 1, 1, 1, 1, 1}

type model struct {
	phase                      phase
	bandwidth, baseline        float64
	peaks                      [10]float64
	slot, flat, cycle          int
	full                       bool
	minRTT                     time.Duration
	minAt, cycleAt, probeUntil instant
	probeRound                 bool
}

func (m *model) gain() float64 {
	switch m.phase {
	case startup:
		return highGain
	case drain:
		return 1 / highGain
	case probeBW:
		return cycleGains[m.cycle]
	default:
		return 1
	}
}

func (m *model) bdp() bytes { return bytes(m.bandwidth * m.minRTT.Seconds()) }

func (m *model) startCycle(now instant) {
	m.phase = probeBW
	m.cycleAt = now
	// 随机错开多个连接的探测时刻，跳过初始排空阶段。
	m.cycle = (rand.IntN(7) + 2) % 8
}

func (m *model) update(now instant, rtt time.Duration, rate float64, next, idle bool, flight, floor bytes, loss bool) {
	if rtt <= 0 {
		return
	}
	expired := !m.minAt.IsZero() && now.Sub(m.minAt) >= 10*time.Second
	if m.minRTT == 0 || rtt < m.minRTT || expired {
		m.minRTT = rtt
		m.minAt = now
	}
	// 带宽取最近十个传输轮次的最大交付速率，空闲样本只能抬高估计。
	if !idle || rate >= m.bandwidth {
		if next {
			m.slot = (m.slot + 1) % len(m.peaks)
			m.peaks[m.slot] = 0
		}
		m.peaks[m.slot] = max(m.peaks[m.slot], rate)
		m.bandwidth = 0
		for _, v := range m.peaks {
			m.bandwidth = max(m.bandwidth, v)
		}
	}
	if expired && !idle && m.phase != probeRTT {
		m.phase = probeRTT
		m.probeUntil = 0
		m.probeRound = false
	}
	switch m.phase {
	case startup:
		if !next || idle || m.bandwidth == 0 {
			return
		}
		if m.bandwidth >= 1.25*m.baseline {
			m.baseline = m.bandwidth
			m.flat = 0
			return
		}
		m.flat++
		if m.flat >= 3 {
			m.full = true
			m.phase = drain
		}
	case drain:
		if flight <= max(floor, m.bdp()) {
			m.startCycle(now)
		}
	case probeBW:
		elapsed := now.Sub(m.cycleAt) >= m.minRTT
		switch m.cycle {
		case 0:
			elapsed = elapsed && (loss || flight >= bytes(1.25*float64(m.bdp())))
		case 1:
			elapsed = elapsed || flight <= m.bdp()
		}
		if elapsed {
			m.cycle = (m.cycle + 1) % len(cycleGains)
			m.cycleAt = now
		}
	case probeRTT:
		if m.probeUntil.IsZero() {
			if flight <= floor {
				m.probeUntil = now.Add(200 * time.Millisecond)
			}
			return
		}
		m.probeRound = m.probeRound || next
		if m.probeRound && now >= m.probeUntil {
			m.minAt = now
			if m.full {
				m.startCycle(now)
			} else {
				m.phase = startup
			}
		}
	}
}
