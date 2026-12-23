package tailnet

import (
	"testing"
	"time"

	"tailscale.com/health"
	"tailscale.com/tsd"
	"tailscale.com/types/logger"
	"tailscale.com/util/eventbus/eventbustest"
	"tailscale.com/wgengine"
)

func TestSessionOver(t *testing.T) {
	now := time.Now()
	for age, want := range map[time.Duration]bool{time.Second: false, 2 * time.Minute: false, 3 * time.Minute: true, time.Hour: true} {
		if got := sessionOver(now.Add(-age), now); got != want {
			t.Errorf("a handshake %v ago: over = %v", age, got)
		}
	}
	if !sessionOver(time.Time{}, now) {
		t.Error("no handshake yet: nothing to keep")
	}
}

// Fails when a new version of Tailscale keeps its WireGuard device elsewhere: see wgDevice.
func TestWGDevice(t *testing.T) {
	bus := eventbustest.NewBus(t)
	sys := tsd.NewSystemWithBus(bus)
	eng, err := wgengine.NewFakeUserspaceEngine(logger.Discard, 0, health.NewTracker(bus), sys.UserMetricsRegistry(), bus)
	if err != nil {
		t.Fatal(err)
	}
	defer eng.Close()
	if wgDevice(eng) == nil {
		t.Fatal("the engine's WireGuard device wasn't found")
	}
	if k := restartHandshakes(eng, time.Now()); k != 0 {
		t.Errorf("no peers, but %d restarted", k)
	}
}
