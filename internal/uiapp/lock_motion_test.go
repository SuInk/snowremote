package uiapp

import (
	"testing"
	"time"

	"anyremote/internal/protocol"
)

func TestLockShakeSettles(t *testing.T) {
	if lockShake(0) != 0 || lockShake(lockShakeTime) != 0 || lockShake(-time.Second) != 0 {
		t.Fatal("not at rest before or after")
	}
	var most float32
	for dt := time.Duration(0); dt < lockShakeTime; dt += time.Millisecond {
		most = max(most, lockShake(dt), -lockShake(dt))
	}
	if most < 6 || most > 12 {
		t.Fatalf("goes %v to the side", most)
	}
}

// TestLockOpensForTheSameComputer: only the connected computer's own lock opening shows.
func TestLockOpensForTheSameComputer(t *testing.T) {
	a := &App{}
	locked := protocol.HostInfo{HostID: "a", ScreenLocked: true}
	a.snapshot.Host = protocol.HostInfo{HostID: "b"}
	a.noteUnlocked(locked)
	if !a.lockOpenedAt.IsZero() {
		t.Fatal("another computer's lock opened")
	}
	a.snapshot.Host.HostID = "a"
	a.noteUnlocked(locked)
	if a.lockOpenedAt.IsZero() {
		t.Fatal("the lock did not open")
	}
	a.snapshot.Host.ScreenLocked = true
	a.noteUnlocked(protocol.HostInfo{HostID: "a"})
	if !a.lockOpenedAt.IsZero() {
		t.Fatal("still open once locked again")
	}
}
