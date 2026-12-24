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
	near("never less than the encoding", second(1, 1, time.Second).FrameMs, 5.1)
}
