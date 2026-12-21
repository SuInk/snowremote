package tailnet

import (
	"sync"

	"tailscale.com/ipn/ipnlocal"
)

// resuming is held while Resume works; Dial waits for it.
var resuming sync.Mutex

// Resume brings the node back after the app was suspended. A phone's system takes a suspended app's
// sockets away, and Tailscale doesn't notice there (it looks for a sleep on neither iOS nor
// Android): the node went on sending into dead sockets, over paths that may be gone too. It returns
// at once; a Dial after it waits until the node has new sockets.
func Resume() {
	n.mu.Lock()
	dir, running := n.cfg.Dir, n.srv != nil
	n.mu.Unlock()
	if !running {
		return
	}
	v, ok := backends.Load(dir)
	if !ok || !resuming.TryLock() {
		return
	}
	lb := v.(*ipnlocal.LocalBackend)
	n.forgetPaths()
	go func() {
		defer resuming.Unlock()
		if conn, ok := lb.Sys().MagicSock.GetOK(); ok {
			conn.Rebind()
			conn.ReSTUN("app-resumed")
		}
		if mon, ok := lb.Sys().NetMon.GetOK(); ok {
			mon.InjectEvent() // the phone may be on another network now
		}
	}()
}

// forgetPaths drops how each peer was reached, so that the next Dial looks for the way afresh
// (findPath) rather than trusting one from before.
func (n *node) forgetPaths() {
	n.mu.Lock()
	defer n.mu.Unlock()
	peers := append([]Peer(nil), n.status.Peers...)
	for i := range peers {
		peers[i].Path, peers[i].PathAddr = "", ""
	}
	n.status.Peers = peers
}
