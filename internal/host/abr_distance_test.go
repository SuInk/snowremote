package host

import (
	"testing"
	"time"
)

// abrRun plays d of a stream to a controller, whose pictures take ms(t) to arrive, as many a second
// as its tier sends. It returns how long each tier lasted.
func abrRun(a *adaptiveController, from time.Time, d time.Duration, ms func(t time.Duration, tier int) float64) (now time.Time, in [5]time.Duration) {
	for t := time.Duration(0); t < d; {
		step := time.Second / time.Duration(abrLadder[a.tier].MaxFPS)
		t += step
		in[a.tier] += step
		now = from.Add(t)
		a.observe(now, ms(t, a.tier), 0, 1, false)
	}
	return now, in
}

func steady(ms float64) func(time.Duration, int) float64 {
	return func(time.Duration, int) float64 { return ms }
}

// A computer far away with nothing queued keeps its 60 fps; the same delay as a queue doesn't.
func TestABRTellsDistanceFromCongestion(t *testing.T) {
	for _, ms := range []float64{40, 100, 180} {
		a := newAdaptiveController(true)
		abrRun(a, time.Now(), 20*time.Second, steady(ms))
		if a.tier != abrStartTier {
			t.Errorf("%v ms away: tier %d, want %d", ms, a.tier, abrStartTier)
		}
	}
	a := newAdaptiveController(true)
	now, _ := abrRun(a, time.Now(), 2*time.Second, steady(35))
	abrRun(a, now, 5*time.Second, steady(145))
	if a.tier != 2 {
		t.Errorf("110 ms of queue: tier %d, want 2", a.tier)
	}
	b := newAdaptiveController(true)
	abrRun(b, time.Now(), 6*time.Second, steady(700))
	if b.tier != 0 {
		t.Errorf("slow from the first picture: tier %d, want 0", b.tier)
	}
}

// Moving to a network with a longer way: the picture recovers once that is known to be its delay.
func TestABRLearnsALongerWay(t *testing.T) {
	a := newAdaptiveController(true)
	now, _ := abrRun(a, time.Now(), 5*time.Second, steady(35))
	now, _ = abrRun(a, now, 5*time.Second, steady(145))
	if a.tier >= abrStartTier {
		t.Fatal("a sudden 110 ms should first count as a queue")
	}
	abrRun(a, now, 2*abrBaseWindow+15*time.Second, steady(145))
	if a.tier != abrStartTier {
		t.Errorf("tier %d, want %d", a.tier, abrStartTier)
	}
}

// 5G stalls for a moment every few seconds: that is no reason to send fewer pictures.
func TestABRSitsOutShortStalls(t *testing.T) {
	a := newAdaptiveController(true)
	_, in := abrRun(a, time.Now(), time.Minute, func(at time.Duration, _ int) float64 {
		if x := at % (8 * time.Second); at > 8*time.Second && x < 700*time.Millisecond {
			return 48 + float64((700*time.Millisecond - x).Milliseconds())
		}
		return 48
	})
	if in[abrStartTier] < 59*time.Second {
		t.Errorf("60 fps for only %v of a minute (by tier: %v)", in[abrStartTier], in)
	}
}

// A network that carries tier 1 and no more: down to it within seconds, and tier 2 is tried less
// and less often. With room again, 60 fps comes back.
func TestABRSettlesOnWhatTheNetworkCarries(t *testing.T) {
	a := newAdaptiveController(true)
	queue := 0.0
	narrow := func(_ time.Duration, tier int) float64 {
		if tier > 1 {
			queue = min(1500, queue+15)
		} else {
			queue = max(0, queue-30)
		}
		return 48 + queue
	}
	now, _ := abrRun(a, time.Now(), 6*time.Second, narrow)
	if a.tier > 1 {
		t.Errorf("after 6 s of a queue growing: tier %d", a.tier)
	}
	now, in := abrRun(a, now, 2*time.Minute, narrow)
	if low := in[0] + in[1]; low < 90*time.Second {
		t.Errorf("what the network carries for only %v of 2 minutes (by tier: %v)", low, in)
	}
	now, _ = abrRun(a, now, abrMaxUpWait+10*time.Second, steady(48))
	if a.tier != abrStartTier {
		t.Errorf("with room again: tier %d, want %d", a.tier, abrStartTier)
	}
}
