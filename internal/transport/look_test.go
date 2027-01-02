package transport

import (
	"encoding/binary"
	"testing"
	"time"
)

// A way is timed the same with pictures on it and without.
func TestLookTimesAWay(t *testing.T) {
	l := dial(t, netShape{oneWay: 20 * time.Millisecond})
	ask := func(d time.Duration) {
		for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			l.host.Ask()
		}
		time.Sleep(200 * time.Millisecond)
	}
	ask(time.Second)
	idle := l.host.Look()
	go ask(2 * time.Second)
	l.stream(t, 2*time.Second, 29000, false)
	busy := l.host.Look()
	for name, k := range map[string]Look{"idle": idle, "busy": busy} {
		if k.N < 10 || k.Lost > 0 || k.Missed > 0 || k.RTT < 40*time.Millisecond || k.RTT > 75*time.Millisecond {
			t.Errorf("%s: %v, %d answers, %d missed; want 40 ms and a little", name, k, k.N, k.Missed)
		}
	}
	// Only looking doesn't have the sender think that the network takes any amount.
	was := l.host.media.rate
	ask(2 * time.Second)
	l.host.media.mu.Lock()
	defer l.host.media.mu.Unlock()
	if r := l.host.media.rate; r > was*1.05 {
		t.Errorf("the rate went from %.0f to %.0f with nothing sent", was, r)
	}
}

func TestLookCounts(t *testing.T) {
	s := &mediaSender{start: time.Now()}
	now := time.Now()
	for i := range 20 {
		s.asks = append(s.asks, mediaAsk{clock: uint32(i + 1), at: now.Add(-time.Duration(20-i) * AskEvery)})
	}
	for i := range 14 {
		if i != 3 {
			s.asks[i].took = 30 * time.Millisecond
		}
	}
	k := s.look(now)
	if k.N != 13 || k.Missed != 6 || k.Lost != 3 || k.RTT != 30*time.Millisecond { // 3, and those over a second old: 14, 15
		t.Errorf("%+v", k)
	}
	if later := s.look(now.Add(time.Minute)); later != (Look{}) {
		t.Errorf("from before a pause: %+v", later)
	}
	if c := (Look{N: 9, Lost: 1, RTT: time.Millisecond}).Cost(); c != time.Millisecond {
		t.Errorf("a single lost probe costs %v", c)
	}
}

// Older versions at either end: a report without a time tells nothing, and one with it does no harm.
func TestLookWithOlderVersions(t *testing.T) {
	var sent [][]byte
	r := newMediaReceiver(func(b []byte) { sent = append(sent, b) }, func([]byte) {})
	s := &mediaSender{start: time.Now(), wake: make(chan struct{}, 1), next: map[uint32]uint32{}, low: 1}
	r.onPacket(s.asking(time.Now()))
	if len(sent) != 1 || len(sent[0]) != mediaReportHead+8 || binary.BigEndian.Uint32(sent[0][mediaReportHead:]) != mediaEcho {
		t.Fatalf("answered with %d reports", len(sent))
	}
	s.onReport(sent[0][:mediaReportHead]) // as an older phone answers
	if k := s.look(time.Now()); k.N != 0 || k.Cost() < time.Minute {
		t.Errorf("known: %+v", k)
	}
	s.onReport(sent[0])
	if k := s.look(time.Now()); k.N != 1 || len(s.next) != 0 {
		t.Errorf("%+v, %d windows", k, len(s.next))
	}
}

func TestLookNoticesNewCongestion(t *testing.T) {
	now := time.Now()
	s := &mediaSender{}
	for i := range 24 {
		rtt := 20 * time.Millisecond
		if i >= 20 {
			rtt = 180 * time.Millisecond
		}
		s.asks = append(s.asks, mediaAsk{at: now.Add(-time.Duration(24-i) * AskEvery), took: rtt})
	}
	l := s.look(now)
	if l.RecentRTT != 180*time.Millisecond || l.RTT != 100*time.Millisecond {
		t.Fatalf("recent %s, smoothed %s", l.RecentRTT, l.RTT)
	}
}

func TestMediaRTTWithoutPathComparison(t *testing.T) {
	now := time.Now()
	s := &mediaSender{heard: now}
	if s.look(now).MediaRTT != 0 {
		t.Fatal("no measurement yet")
	}
	s.noteRTT(30 * time.Millisecond)
	if s.look(now).MediaRTT != 30*time.Millisecond || s.look(now.Add(4*time.Second)).MediaRTT != 0 {
		t.Fatal("expected fresh packet RTT only")
	}
}
