package bbr

import (
	"testing"
	"time"

	"github.com/apernet/quic-go/congestion"
	"github.com/apernet/quic-go/monotime"
)

func TestModel(t *testing.T) {
	var m model
	now := monotime.Now()
	const rtt = 50 * time.Millisecond
	tick := func(flight bytes) { now = now.Add(rtt); m.update(now, rtt, 1000000, true, false, flight, 4800, false) }
	for range 4 {
		tick(90000)
	}
	if m.phase != drain || m.bdp() != 50000 || m.gain() >= 1 {
		t.Fatalf("drain: %+v", m)
	}
	tick(45000)
	if m.phase != probeBW {
		t.Fatal("failed to drain")
	}
	start := m.cycle
	for range 8 {
		tick(80000)
	}
	if m.cycle != start {
		t.Fatal("incomplete gain cycle")
	}
	now = now.Add(11 * time.Second)
	tick(4800)
	if m.phase != probeRTT {
		t.Fatal("expected RTT probe")
	}
	for range 3 {
		tick(4800)
	}
	if m.phase != probeRTT {
		t.Fatal("probe ended too soon")
	}
	tick(4800)
	if m.phase != probeBW {
		t.Fatal("probe did not finish")
	}
}

func TestBandwidthWindow(t *testing.T) {
	var m model
	now := monotime.Now()
	tick := func(rate float64, idle bool) {
		now = now.Add(20 * time.Millisecond)
		m.update(now, 20*time.Millisecond, rate, true, idle, 10000, 4800, false)
	}
	tick(2000000, false)
	for range 12 {
		tick(1000, true)
	}
	for range 9 {
		tick(100000, false)
	}
	if m.bandwidth != 2000000 {
		t.Fatal("peak discarded early")
	}
	tick(100000, false)
	if m.bandwidth != 100000 {
		t.Fatal("stale peak")
	}
}

func TestPacingAndDelivery(t *testing.T) {
	s := NewSender(1200)
	now := monotime.Now()
	var ack []congestion.AckedPacketInfo
	for i := number(1); i <= 10; i++ {
		s.OnPacketSent(now, bytes(i)*1200, i, 1200, true)
		ack = append(ack, congestion.AckedPacketInfo{PacketNumber: i, BytesAcked: 1200})
	}
	if s.CanSend(12000) || s.HasPacingBudget(now) || !s.HasPacingBudget(s.TimeUntilSend(12000)) {
		t.Fatal("bad pacing deadline")
	}
	now = now.Add(50 * time.Millisecond)
	s.OnCongestionEventEx(12000, now, ack, nil)
	if s.delivered != 12000 || s.bandwidth != 240000 || s.window != 24000 {
		t.Fatalf("unexpected sample: %+v", s)
	}
	s.OnCongestionEventEx(12000, now, ack, nil)
	if s.delivered != 12000 {
		t.Fatal("duplicate delivery")
	}
	s.OnPacketSent(now, 1200, 11, 1200, true)
	s.OnCongestionEventEx(1200, now, nil, []congestion.LostPacketInfo{{PacketNumber: 11, BytesLost: 1200}})
	if !s.InRecovery() || s.window != 22800 || len(s.packets) != 0 {
		t.Fatal("loss not accounted for")
	}
	s.OnPacketSent(now, 1200, 12, 1200, true)
	s.OnCongestionEventEx(1200, now.Add(time.Millisecond), []congestion.AckedPacketInfo{{PacketNumber: 12, BytesAcked: 1200}}, nil)
	if s.InRecovery() {
		t.Fatal("stuck in recovery")
	}
	s.OnRetransmissionTimeout(true)
	if s.window != 12000 || !s.InSlowStart() || s.bandwidth != 0 {
		t.Fatal("bad timeout reset")
	}
}
