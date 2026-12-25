package tailnet

import (
	"context"
	"log"
	"sync"
	"time"

	"tailscale.com/ipn/ipnlocal"
	"tailscale.com/net/netmon"
)

// resumeWait is the longest a Dial waits for Resume: should that hang, the dial goes on and fails with a
// reason instead of never ending.
const resumeWait = 5 * time.Second

func waitResumed(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, resumeWait)
	defer cancel()
	for !resuming.TryLock() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(20 * time.Millisecond):
		}
	}
	resuming.Unlock()
}

// settleTime is how long after coming back a change of network is still expected.
const settleTime = 3 * time.Second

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
		eng, ok := lb.Sys().Engine.GetOK()
		if ok {
			if k := restartHandshakes(eng, time.Now()); k > 0 {
				log.Printf("[tailnet] back from the background: %d sessions were over", k)
			}
		}
		if mon, found := lb.Sys().NetMon.GetOK(); found {
			if ok {
				// On another network the node makes its sockets anew once more, and what was sent
				// until then is lost again.
				stop := mon.RegisterChangeCallback(func(d *netmon.ChangeDelta) {
					if d.RebindLikelyRequired {
						time.Sleep(100 * time.Millisecond) // the node is told at the same time
						restartHandshakes(eng, time.Now())
					}
				})
				time.AfterFunc(settleTime, stop)
			}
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
