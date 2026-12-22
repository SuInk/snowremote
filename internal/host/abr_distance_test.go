package host

import (
	"testing"
	"time"
)

// settle feeds n acks of ms each, as if long enough passed between them for any step.
func settle(a *adaptiveController, ms float64, n int) {
	for i := 0; i < n; i++ {
		a.lastTierChange = a.lastTierChange.Add(-time.Minute)
		a.ObserveAck(ms, 0, 1, false)
	}
}

// A computer far away with nothing queued keeps its 60 fps; the same delay as a queue doesn't.
func TestABRTellsDistanceFromCongestion(t *testing.T) {
	for _, ms := range []float64{40, 100, 180} {
		a := newAdaptiveController(true)
		settle(a, ms, 60)
		if o := a.CurrentOptions(1, false); o.MaxFPS != 60 || o.MaxWidth != 2880 {
			t.Errorf("%v ms away: %d fps %d px, want 60 fps 2880 px", ms, o.MaxFPS, o.MaxWidth)
		}
	}
	a := newAdaptiveController(true)
	settle(a, 20, 5)
	settle(a, 130, 30)
	if o := a.CurrentOptions(1, false); o.MaxFPS != 30 {
		t.Errorf("110 ms of queue: %d fps, want 30", o.MaxFPS)
	}
	b := newAdaptiveController(true)
	settle(b, 700, 10)
	if b.tier != 0 {
		t.Errorf("slow from the first picture: tier %d, want 0", b.tier)
	}
}

// Moving to a network with a longer way: the picture recovers once that is known to be its delay.
func TestABRLearnsALongerWay(t *testing.T) {
	a := newAdaptiveController(true)
	settle(a, 10, 10)
	settle(a, 120, 30)
	if a.tier >= abrStartTier {
		t.Fatal("a sudden 110 ms should first count as a queue")
	}
	for i := 0; i < 2; i++ {
		a.baseSince = a.baseSince.Add(-2 * abrBaseWindow)
		settle(a, 120, 40)
	}
	if a.tier < abrStartTier {
		t.Errorf("tier %d, want %d", a.tier, abrStartTier)
	}
}

// A step up the network can't carry is tried less and less often.
func TestABRStopsTryingWhatDoesNotHold(t *testing.T) {
	a := newAdaptiveController(true)
	a.ObserveAck(40, 0, 1, false)
	for i := 0; i < 8; i++ {
		a.lastUp = time.Now()
		a.tier = abrStartTier
		a.lastTierChange = time.Now().Add(-time.Second)
		a.ObserveAck(2000, 0, 1, false)
	}
	if a.upWait != abrMaxUpWait {
		t.Errorf("waits %v, want %v", a.upWait, abrMaxUpWait)
	}
}
