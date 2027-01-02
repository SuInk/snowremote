package clientconn

import (
	"math"
	"testing"
	"time"

	"anyremote/internal/protocol"
)

func TestMeasureTellsWhatCame(t *testing.T) {
	c := &Client{}
	c.rttMs.Store(20)
	now := time.Now()
	second := func(frames, bytes int64, after time.Duration) protocol.StreamStats {
		c.recv.frames.Add(frames)
		c.recv.bytes.Add(bytes)
		now = now.Add(after)
		st := protocol.StreamStats{FPS: 60, KBPerFrame: 10, HostMs: 5, DeliveryMs: 31}
		c.measure(&st, now)
		return st
	}
	near := func(what string, got, want float64) {
		t.Helper()
		if math.Abs(got-want) > 0.01 {
			t.Errorf("%s: %.2f, want %.2f", what, got, want)
		}
	}
	st := second(3, 1024, time.Second)
	near("the first report is the computer's own", st.RecvFPS, 60)
	near("and its bandwidth", st.RecvKBps, 600)
	near("5 to encode, 31 there and back less 10 back", st.FrameMs, 26)
	near("one second", second(40, 40<<10, time.Second).RecvFPS, 40)
	st = second(20, 80<<10, time.Second)
	near("two seconds", st.RecvFPS, 30)
	near("their bandwidth", st.RecvKBps, 60)
	near("after a pause only the new pictures", second(50, 50<<10, time.Minute).RecvFPS, 50)
	c.rttMs.Store(500)
	near("concurrent control spike cannot erase frame transit", second(1, 1, time.Second).FrameMs, 20.5)
}

func TestMeasureDoesNotSpikeOnBurst(t *testing.T) {
	c := &Client{}
	now := time.Now()
	tick := func(frames, bytes int64, after time.Duration, hostFPS float64) protocol.StreamStats {
		c.recv.frames.Add(frames)
		c.recv.bytes.Add(bytes)
		now = now.Add(after)
		st := protocol.StreamStats{FPS: hostFPS, KBPerFrame: 10}
		c.measure(&st, now)
		return st
	}
	_ = tick(60, 60<<10, time.Second, 60)
	_ = tick(60, 60<<10, time.Second, 60)
	// Two queued StreamStats arrive 10ms apart with a burst of frames after a stall.
	st1 := tick(80, 80<<10, 10*time.Millisecond, 60)
	st2 := tick(80, 80<<10, 10*time.Millisecond, 60)
	if st1.RecvFPS > 60 || st2.RecvFPS > 60 {
		t.Fatalf("burst spiked RecvFPS: st1=%.1f st2=%.1f", st1.RecvFPS, st2.RecvFPS)
	}
	// After a 6s stall where frames queued up in TCP, RecvFPS must still not exceed host FPS.
	st3 := tick(240, 240<<10, 6*time.Second, 60)
	if st3.RecvFPS > 60 {
		t.Fatalf("post-stall burst spiked RecvFPS: %.1f", st3.RecvFPS)
	}
}
