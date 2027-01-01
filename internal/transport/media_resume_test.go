package transport

import (
	"testing"
	"testing/synctest"
	"time"
)

// The path delivered ~14 Mbit/s before congestion made it yield to the
// other path. Probes continued while no pictures were going this way.
func standbySender(now time.Time, bytesPerSecond int) *mediaSender {
	last := now.Add(-10 * time.Second)
	s := &mediaSender{
		frames: make(map[uint32]uint32), seq: 1000, low: 1001,
		rate: mediaRate0, rtt: 20 * time.Millisecond,
		ackAt: last.Add(-time.Second / 4), ackBytes: bytesPerSecond / 4,
	}
	s.pace(0, last)
	s.rate, s.cutAt = 130e3, last.Add(time.Second)
	for i := 3; i >= 0; i-- {
		s.asks = append(s.asks, mediaAsk{at: now.Add(-time.Duration(i) * AskEvery), took: 5 * time.Millisecond})
	}
	s.asks[3].took = 0 // still on the way
	return s
}

func TestRecoveredPathResumesWithItsOwnDeliveryRate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, rate := range []int{1700000, 12000000} {
			now := time.Now()
			s := standbySender(now, rate)
			if err := s.send(1, make([]byte, 174000), true); err != nil {
				t.Fatal(err)
			}
			if s.rate != min(float64(rate), mediaRate0) || s.ackAt != now {
				t.Fatalf("previous delivery %d, resumed at %.0f with baseline %v", rate, s.rate, s.ackAt)
			}
			// A low stale rate would drop the very next picture.
			if err := s.send(1, make([]byte, 29000), false); err != nil {
				t.Fatal(err)
			}
		}
	})
}

func TestStandbyKeepsRateWithoutRecovery(t *testing.T) {
	now := time.Now()
	for name, change := range map[string]func(*mediaSender){
		"no delivery history": func(s *mediaSender) { s.goodRate = 0 },
		"recent data":         func(s *mediaSender) { s.ackAt = now.Add(-time.Second) },
		"queued data":         func(s *mediaSender) { s.waiting = 1 },
		"unsettled data":      func(s *mediaSender) { s.low = s.seq },
		"no probe support":    func(s *mediaSender) { s.asks = nil },
		"old probes":          func(s *mediaSender) { s.asks[0].at = now.Add(-2 * time.Second) },
		"missed probe":        func(s *mediaSender) { s.asks[1].took = 0 },
		"still slow":          func(s *mediaSender) { s.asks[1].took = 180 * time.Millisecond },
		"already faster":      func(s *mediaSender) { s.rate = mediaRate0 },
	} {
		t.Run(name, func(t *testing.T) {
			s := standbySender(now, 1700000)
			change(s)
			rate, at := s.rate, s.ackAt
			s.resumeAfterStandby(now)
			if s.rate != rate || s.ackAt != at {
				t.Fatalf("changed rate %.0f to %.0f or reset the sampling period", rate, s.rate)
			}
		})
	}
}

func TestLANProbeUnlocksLowLatencyRate(t *testing.T) {
	now := time.Now()
	s := newMediaSender(func([]byte) {})
	defer s.close()
	s.noteRTT(2 * time.Millisecond)
	if !s.rttKnown || s.rtt != 2*time.Millisecond || s.rate != mediaLANRate0 {
		t.Fatalf("LAN probe: rttKnown=%v rtt=%v rate=%.0f, want %.0f", s.rttKnown, s.rtt, s.rate, float64(mediaLANRate0))
	}
	// Once congestion cut has occurred on a weak Wi-Fi link, noteRTT must not force mediaLANRate0 back.
	s.cutAt = now
	s.rate = 2e6
	s.noteRTT(3 * time.Millisecond)
	if s.rate != 2e6 {
		t.Fatalf("post-cut LAN rate jumped to %.0f, want 2000000", s.rate)
	}

	// WAN RTT (>10ms) keeps the conservative startup rate mediaRate0.
	wan := newMediaSender(func([]byte) {})
	defer wan.close()
	wan.noteRTT(25 * time.Millisecond)
	if wan.rate != mediaRate0 {
		t.Fatalf("WAN probe rate=%.0f, want %.0f", wan.rate, float64(mediaRate0))
	}
}
