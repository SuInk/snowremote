package clientconn

import (
	"testing"
	"time"

	"anyremote/internal/transport"
)

// A direct path that never comes up is tried again with growing waits (up to 30s);
// one that was up and dropped is tried again a few seconds after the drop.
func TestRTCRetryBacksOff(t *testing.T) {
	c := &Client{rtcKick: make(chan struct{}, 1)}
	now := time.Unix(1_000_000, 0)

	if !c.rtcDue(now) {
		t.Fatal("first offer not due at once")
	}
	peer, _, err := transport.NewOfferPeer(nil, transport.PeerCallbacks{})
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	c.rtc, c.rtcAt = peer, now // offered, never connects

	waits := []time.Duration{}
	at := now
	for i := 0; i < 6; i++ {
		step := at
		for !c.rtcDue(step) {
			step = step.Add(time.Second)
			if step.Sub(at) > 10*time.Minute {
				t.Fatal("never due again")
			}
		}
		waits = append(waits, step.Sub(at))
		at = step
		c.rtcAt = at // the new offer
	}
	want := []time.Duration{12 * time.Second, 16 * time.Second, 30 * time.Second, 30 * time.Second, 30 * time.Second, 30 * time.Second}
	for i := range want {
		if waits[i] != want[i] {
			t.Fatalf("waits %v, want %v", waits, want)
		}
	}

	// It connected, then dropped: the grace counts from the drop, not from the backed-off wait.
	c.rtcUp = true
	drop := at.Add(time.Hour)
	c.rtcAt = drop
	if c.rtcDue(drop.Add(rtcDropGrace - time.Second)) {
		t.Fatal("due before the drop grace")
	}
	if !c.rtcDue(drop.Add(rtcDropGrace)) || c.rtcRetry != rtcFirstRetry {
		t.Fatal("retry after the drop grace should restart the schedule")
	}
}

func TestRTCSupervisorStopsWithClient(t *testing.T) {
	c := &Client{rtcKick: make(chan struct{}, 1), closed: make(chan struct{})}
	c.forceTCP.Store(true) // never offers: nothing to send on
	done := make(chan struct{})
	go func() { c.rtcSupervisor(); close(done) }()
	c.kickRTC()
	close(c.closed)
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("supervisor still running after close")
	}
}

// Back from the background, the direct path is offered anew at once, though the last one hasn't
// been given up yet; then the usual waits apply.
func TestRestartDirectIsDueAtOnce(t *testing.T) {
	c := &Client{rtcKick: make(chan struct{}, 1)}
	now := time.Unix(1_000_000, 0)
	c.rtcDue(now)
	peer, _, err := transport.NewOfferPeer(nil, transport.PeerCallbacks{})
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	c.rtc, c.rtcAt = peer, now
	c.RestartDirect()
	if !c.rtcDue(now.Add(time.Second)) {
		t.Fatal("not due at once")
	}
	if c.rtcDue(now.Add(2 * time.Second)) {
		t.Fatal("offered twice")
	}
}
