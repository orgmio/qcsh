// Package bbr 实现面向 QUIC 的简化 BBRv1 控制器，每个连接独立采样。
package bbr

import (
	"time"

	"github.com/apernet/quic-go/congestion"
	"github.com/apernet/quic-go/monotime"
)

type (
	bytes   = congestion.ByteCount
	number  = congestion.PacketNumber
	instant = monotime.Time
)

var _ congestion.CongestionControlEx = (*Sender)(nil)

// 记录发包时的交付进度，避免把一批同时到达的确认误判成带宽突增。
type sample struct {
	sent, firstSent, lastAck instant
	delivered                bytes
	idle                     bool
}

type Sender struct {
	model
	stats                             congestion.RTTStatsProvider
	packets                           map[number]sample
	delivered                         bytes
	firstSent, lastAck, lastSend      instant
	lastPacket, roundEnd, recoveryEnd number
	recovering                        bool
	mtu, window                       bytes
	budget                            float64
}

func NewSender(size bytes) *Sender {
	s := &Sender{packets: make(map[number]sample), roundEnd: -1}
	s.SetMaxDatagramSize(size)
	s.window = 10 * s.mtu
	s.budget = float64(s.window)
	return s
}

func (s *Sender) SetRTTStatsProvider(r congestion.RTTStatsProvider) { s.stats = r }
func (s *Sender) SetMaxDatagramSize(size bytes) {
	if size > 0 {
		s.mtu = size
		s.window = max(s.window, 4*size)
	}
}
func (s *Sender) InSlowStart() bool { return s.phase == startup }
func (s *Sender) InRecovery() bool  { return s.recovering }
func (s *Sender) GetCongestionWindow() bytes {
	if s.phase == probeRTT {
		return 4 * s.mtu
	}
	return s.window
}
func (s *Sender) CanSend(flight bytes) bool { return flight < s.GetCongestionWindow() }

// 按字节计费的令牌桶。空闲后限制突发量，避免瞬间发完整个窗口。
func (s *Sender) rate() float64 {
	if s.bandwidth > 0 {
		return max(1, s.bandwidth*s.gain())
	}
	rtt := 100 * time.Millisecond
	if s.stats != nil && s.stats.SmoothedRTT() > 0 {
		rtt = s.stats.SmoothedRTT()
	}
	return float64(s.window) * highGain / rtt.Seconds()
}
func (s *Sender) available(now instant) float64 {
	if s.lastSend.IsZero() {
		return s.budget
	}
	rate := s.rate()
	burst := max(10*float64(s.mtu), rate*0.002)
	return min(burst, s.budget+max(0, now.Sub(s.lastSend).Seconds())*rate)
}
func (s *Sender) HasPacingBudget(now instant) bool { return s.available(now) >= float64(s.mtu) }
func (s *Sender) TimeUntilSend(_ bytes) instant {
	missing := float64(s.mtu) - s.budget
	if missing <= 0 {
		return 0
	}
	delay := time.Duration(missing/s.rate()*float64(time.Second)) + 1
	return s.lastSend.Add(max(congestion.MinPacingDelay, delay))
}

func (s *Sender) OnPacketSent(now instant, flight bytes, pn number, size bytes, tracked bool) {
	if !tracked {
		return
	}
	s.budget = max(0, s.available(now)-float64(size))
	s.lastSend = now
	s.lastPacket = pn
	// apernet 的在途字节数已包含当前包。
	idle := flight <= size
	if idle || s.lastAck.IsZero() {
		s.firstSent = now
		s.lastAck = now
	}
	if len(s.packets) >= 2*congestion.MaxCongestionWindowPackets {
		clear(s.packets)
	}
	s.packets[pn] = sample{now, s.firstSent, s.lastAck, s.delivered, idle}
}

// 单包与批量回调会同时触发，交付量和丢包只在批量回调中结算。
func (*Sender) OnPacketAcked(number, bytes, bytes, instant) {}
func (*Sender) MaybeExitSlowStart()                         {}
func (s *Sender) OnCongestionEvent(_ number, lost, _ bytes) {
	if lost == 0 && !s.recovering {
		s.recover()
		s.window = max(4*s.mtu, s.window-s.mtu)
	}
}
func (s *Sender) recover() { s.recovering = true; s.recoveryEnd = s.lastPacket }
func (s *Sender) OnRetransmissionTimeout(retransmitted bool) {
	if !retransmitted {
		return
	}
	stats := s.stats
	*s = *NewSender(s.mtu)
	s.stats = stats
}

func (s *Sender) OnCongestionEventEx(flight bytes, now instant, acks []congestion.AckedPacketInfo, losses []congestion.LostPacketInfo) {
	var lost, acked bytes
	for _, l := range losses {
		delete(s.packets, l.PacketNumber)
		lost += l.BytesLost
	}
	var anchor sample
	largest := number(-1)
	var rtt time.Duration
	for _, a := range acks {
		p, ok := s.packets[a.PacketNumber]
		if !ok {
			continue
		}
		delete(s.packets, a.PacketNumber)
		acked += a.BytesAcked
		if a.PacketNumber > largest {
			largest = a.PacketNumber
			anchor = p
			rtt = now.Sub(p.sent)
		}
	}
	if largest > s.recoveryEnd {
		s.recovering = false
	}
	if lost > 0 {
		if !s.recovering {
			s.recover()
		}
		s.window = max(4*s.mtu, s.window-lost)
	}
	if acked == 0 {
		return
	}
	s.delivered += acked
	s.lastAck = now
	s.firstSent = max(s.firstSent, anchor.sent)
	interval := max(now.Sub(anchor.lastAck), anchor.sent.Sub(anchor.firstSent))
	rate := 0.0
	if interval > 0 {
		rate = float64(s.delivered-anchor.delivered) / interval.Seconds()
	}
	if s.stats != nil && s.stats.LatestRTT() > 0 {
		rtt = s.stats.LatestRTT()
	}
	next := largest > s.roundEnd
	if next {
		s.roundEnd = s.lastPacket
	}
	remaining := max(0, flight-acked-lost)
	s.update(now, rtt, rate, next, anchor.idle, remaining, 4*s.mtu, lost > 0)
	if s.recovering {
		s.window = min(s.window, max(4*s.mtu, remaining+acked))
	} else if s.phase != probeRTT {
		s.window += acked
		if s.full {
			s.window = min(s.window, 2*s.bdp()+3*s.mtu)
		}
	}
	s.window = max(4*s.mtu, min(s.window, congestion.MaxCongestionWindowPackets*s.mtu))
}
