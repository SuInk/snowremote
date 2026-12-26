package host

import (
	"testing"
	"time"

	"anyremote/internal/platform"
)

func acks(b *streamBoost, now *time.Time, d time.Duration, ms float64) (changes int) {
	for end := now.Add(d); now.Before(end); *now = now.Add(16 * time.Millisecond) {
		if b.observe(*now, ms) {
			changes++
		}
	}
	return
}

func TestBoostComesAndGoes(t *testing.T) {
	now := time.Now()
	var far streamBoost
	far.allow(false, now)
	if acks(&far, &now, 20*time.Second, 3); far.active() {
		t.Fatal("boost on a metered network")
	}

	var b streamBoost
	b.allow(true, now)
	if acks(&b, &now, 3*time.Second, 5); b.active() {
		t.Fatal("boost before the network was seen to keep up")
	}
	if n := acks(&b, &now, 2*time.Second, 5); !b.active() || n != 1 {
		t.Fatalf("no boost on a quick network (%d changes)", n)
	}
	// One late picture is no reason to stop; a full network is, within a second or so.
	b.observe(now, 300)
	if !b.active() {
		t.Fatal("a single late picture ended the boost")
	}
	if n := acks(&b, &now, 1500*time.Millisecond, 200); b.active() || n != 1 {
		t.Fatalf("still boosted on a full network (%d changes)", n)
	}
	// It didn't hold: the next try takes three times as long.
	if acks(&b, &now, 11*time.Second, 5); b.active() {
		t.Fatal("tried again too soon")
	}
	if acks(&b, &now, 4*time.Second, 5); !b.active() {
		t.Fatal("never tried again")
	}
	if !b.trouble(now) || b.active() {
		t.Fatal("a picture that couldn't be sent should end the boost")
	}
}

func TestTuneLimitsFPS(t *testing.T) {
	c := &clientConn{}
	at := func(boost bool, want, asked int) platform.StreamOptions {
		c.boost.on = boost
		c.wantFPS.Store(int32(want))
		return c.tune(platform.StreamOptions{MaxFPS: asked})
	}
	for _, x := range []struct {
		boost            bool
		want, asked, fps int
	}{
		{false, 120, 120, 60}, {true, 120, 120, 120}, {true, 120, 60, 120}, // the ladder's top tiers say 60
		{true, 120, 30, 30}, {true, 60, 60, 60}, {true, 240, 240, 144}, {false, 15, 15, 15},
	} {
		if o := at(x.boost, x.want, x.asked); o.MaxFPS != x.fps || o.Boost != x.boost {
			t.Errorf("boost %v, screen %d, asked %d: got %d fps, boost %v; want %d", x.boost, x.want, x.asked, o.MaxFPS, o.Boost, x.fps)
		}
	}
}

// A computer far away gets it too: its pictures take long, but none of it is a queue.
func TestBoostFarAway(t *testing.T) {
	now := time.Now()
	var b streamBoost
	b.allow(true, now)
	if acks(&b, &now, 6*time.Second, 180); !b.active() {
		t.Fatal("no boost far away on a network with room")
	}
	if acks(&b, &now, 1500*time.Millisecond, 300); b.active() {
		t.Fatal("still boosted with 120 ms of queue")
	}
	if b.allow(false, now); b.allowed() || b.active() {
		t.Fatal("still boosted on a metered network")
	}
}
