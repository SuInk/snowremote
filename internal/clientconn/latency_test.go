package clientconn

import (
	"testing"
	"time"

	"anyremote/internal/protocol"
)

func TestInputFrameTiming(t *testing.T) {
	for _, statsFirst := range []bool{false, true} {
		var l latencyStats
		start := time.Now()
		ev := protocol.InputEvent{WindowID: 7, QueuedAt: start}
		probe := l.sample(ev, start.Add(10*time.Millisecond))
		if probe == 0 || l.sample(ev, start.Add(15*time.Millisecond)) != 0 {
			t.Fatal("sample rate")
		}
		mark := []protocol.InputFrame{{Probe: probe, WindowID: 7, SentUs: 123}}
		frame := protocol.VideoFrame{WindowID: 7, TimestampUs: 123}
		l.picture(protocol.VideoFrame{WindowID: 8, TimestampUs: 123}, start.Add(15*time.Millisecond))
		l.picture(protocol.VideoFrame{WindowID: 7, TimestampUs: 122}, start.Add(20*time.Millisecond))
		if statsFirst {
			if l.response(mark, start.Add(30*time.Millisecond)) != 0 {
				t.Fatal("matched an unrelated frame")
			}
			mark = nil
		}
		l.picture(frame, start.Add(65*time.Millisecond))
		if got := l.response(mark, start.Add(time.Second)); got != 65 {
			t.Fatalf("stats first %t: %v ms", statsFirst, got)
		}
		if l.response(nil, start.Add(4*time.Second)) != 0 {
			t.Fatal("stale sample")
		}
		l.reset()
		if l.response(mark, start.Add(time.Second)) != 0 {
			t.Fatal("previous stream")
		}
	}
}

func TestControlPingMedian(t *testing.T) {
	var l latencyStats
	now := time.Now()
	for i, v := range []int64{24, 26, 349, 350, 30, 28} {
		want := []int64{24, 26, 26, 349, 349, 30}[i]
		if got := l.network(v, now); got != want {
			t.Fatalf("ping %d: %d want %d", i, got, want)
		}
		now = now.Add(clientPingInterval)
	}
	if l.network(19, now.Add(time.Minute)) != 19 {
		t.Fatal("old pings after pause")
	}
}
