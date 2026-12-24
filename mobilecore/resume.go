package mobilecore

import (
	"time"

	"anyremote/internal/tailnet"
)

// The apps stop looking for computers when they go to the background and start again on coming back
// (StopDiscovery, StartDiscovery): that is where the core learns that it may have been suspended.

const (
	// awayMin is how long the app is in the background before its sockets are taken to be gone. The
	// refresh button also stops and starts the search, at once.
	awayMin = 3 * time.Second
	// aliveWait is how long the computer has to answer once the app is back, before the connection
	// counts as lost and is made again (it took up to 8 seconds to notice otherwise).
	aliveWait = 3 * time.Second
)

// wasAway reports whether the app was in the background from left until now, by the clock on the
// wall: the other one may stand still while the phone sleeps.
func wasAway(left, now time.Time) bool {
	return !left.IsZero() && now.Round(0).Sub(left.Round(0)) >= awayMin
}

func (c *Core) resumed() {
	tailnet.Resume()
	if cli := c.client(); cli != nil {
		cli.RestartDirect()
		go func() {
			cli.CheckAlive(aliveWait)
			cli.MeasureRTT()
		}()
	}
}
