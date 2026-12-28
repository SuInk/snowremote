package uiapp

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/protocol"
)

// How a locked computer moves, the same in all three apps (LockMotion.swift, LockMotion.kt): the lock
// is still while locked, breathes while unlocking, shakes when that fails, and once unlocked opens,
// stays a moment and fades as the picture clears.
const (
	lockBreath    = 700 * time.Millisecond // out, and again back in
	lockBreathDim = 0.55                   // how much of it goes
	lockShakeTime = 440 * time.Millisecond
	lockOpenHold  = 450 * time.Millisecond
	lockFade      = 260 * time.Millisecond
)

var lockOpenColor = ui.Hex("#30D158")

// lockShake is how far to the side a failure's shake is, dt after it: nothing once it is over.
func lockShake(dt time.Duration) float32 {
	if dt < 0 || dt >= lockShakeTime {
		return 0
	}
	s := dt.Seconds()
	return float32(math.Sin(s*44) * math.Exp(-s*6.5) * 12)
}

// noteUnlocked starts the lock opening when the connected computer, locked in was, no longer is.
func (a *App) noteUnlocked(was protocol.HostInfo) {
	now := a.snapshot.Host
	if now.ScreenLocked {
		a.lockOpenedAt = time.Time{}
	} else if was.ScreenLocked && !was.SessionDisconnected && was.HostID == now.HostID {
		a.lockOpenedAt = time.Now()
	}
}

// lockOpening reports whether the connected computer's lock has just opened and still shows.
func (a *App) lockOpening(c *ui.Context) bool {
	if a.conn == nil || a.lockOpenedAt.IsZero() || a.snapshot.Host.ScreenLocked {
		return false
	}
	left := lockOpenHold - time.Since(a.lockOpenedAt)
	if left <= 0 {
		return false
	}
	c.After(left)
	return true
}

// lockGlyph is the lock itself: breathing while busy, open and green once opened.
func lockGlyph(c *ui.Context, key string, size float32, col ui.Color, busy, opened bool) {
	pose, how := ui.Pose{}, ui.Animation{Duration: 200 * time.Millisecond}
	sym, ic := "lock.fill", svgLock
	switch {
	case opened:
		sym, ic, col = "lock.open.fill", svgUnlock, lockOpenColor
		pose.Scale, how = 1.15, ui.Bouncy
	case busy:
		// Half a breath at a time: the pose moves without building the page again.
		at := time.Duration(time.Now().UnixNano())
		if at/lockBreath%2 == 0 {
			pose.Fade = lockBreathDim
		}
		how = ui.Animation{Duration: lockBreath, Ease: ui.EaseInOut}
		c.After(lockBreath - at%lockBreath)
	}
	ui.Box(c.Key(key)).Center().AnimatePose(pose, how).Children(func() {
		sf(c, sym, ic, size).Color(col)
	})
}

// lockVeil darkens the picture under the lock, v from 0, clear, to 1.
func lockVeil(c *ui.Context, v float32) {
	ui.Box(c.Key("lock-veil")).Absolute().Left(0).Right(0).Top(0).Bottom(0).Background(ui.RGBA(10, 14, 24, 0.56*v))
}

// lockLayer holds what the lock screen shows; once no longer built it fades, over the picture.
func lockLayer(c *ui.Context, key string, content func()) {
	ui.Box(c.Key(key)).Absolute().Left(0).Right(0).Top(0).Bottom(0).ZIndex(1).
		Transition(ui.ElementTransition{Duration: lockFade, Colors: true, Exit: &ui.Motion{}}).Children(content)
}
