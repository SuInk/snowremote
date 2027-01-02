package mobilecore

import (
	"time"

	"anyremote/internal/clientconn"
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
	// quietFor is how long it may take before the apps say that the connection is being looked at
	// (StateEvent.Checking): the picture is an old one until then, and touches do nothing.
	quietFor = 300 * time.Millisecond
)

// wasAway reports whether the app was in the background from left until now, by the clock on the
// wall: the other one may stand still while the phone sleeps.
func wasAway(left, now time.Time) bool {
	return !left.IsZero() && now.Round(0).Sub(left.Round(0)) >= awayMin
}

// resumed looks after the connection on coming back. away: long enough for the sockets to be gone.
// Even after a moment the computer is asked: the network may have changed meanwhile, and nothing
// else would notice for 8 seconds.
func (c *Core) resumed(away bool) {
	cli := c.client()
	if away {
		tailnet.Resume(c.activePeer(cli))
	}
	if cli != nil {
		if away {
			go cli.ResumeDirect()
		}
		go c.checkControl(cli)
	}
}

// A route change can silently strand the control socket even when video
// recovers. Let the usual lost-connection handler redial only if it stops answering.
func (c *Core) checkControl(cli *clientconn.Client) {
	if cli.CheckAlive(aliveWait, quietFor, func() { c.setChecking(cli, true) }) {
		c.setChecking(cli, false)
		cli.MeasureRTT()
	}
}

func (c *Core) activePeer(cli *clientconn.Client) string {
	c.deskMu.Lock()
	addr := c.deskAddr
	c.deskMu.Unlock()
	if cli != nil && cli.Route() == "tailnet" && !tailnet.Usable(addr) {
		addr, _ = clientconn.DialAddr(cli.Endpoint())
	}
	return addr
}

// NetworkChanged checks the active routes without restarting the desktop,
// its control connection, or a healthy WebRTC peer.
func (c *Core) NetworkChanged() {
	cli := c.client()
	go tailnet.NetworkChanged(c.activePeer(cli))
	if cli != nil {
		go cli.ResumeDirect()
		go c.checkControl(cli)
	}
}

// setChecking tells the apps that cli's computer hasn't answered yet, or that it has. A connection
// that turns out to be lost is news of its own.
func (c *Core) setChecking(cli *clientconn.Client, on bool) {
	c.mu.Lock()
	if c.cli != cli || c.state.Phase != PhaseConnected || c.state.Checking == on {
		c.mu.Unlock()
		return
	}
	c.state.Checking = on
	s := c.state
	c.mu.Unlock()
	c.emit(EventState, s)
}
