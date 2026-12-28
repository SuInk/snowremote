package tailnet

import (
	"context"
	"log"
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"

	"tailscale.com/ipn/ipnlocal"
	"tailscale.com/ipn/ipnstate"
	"tailscale.com/net/netmon"
	"tailscale.com/tailcfg"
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

// resumePeer resolves only the selected device, never an arbitrary online peer.
func resumePeer(status Status, addr string) netip.Addr {
	host, _, err := net.SplitHostPort(addr)
	if err != nil || status.State != StateRunning || !IsTailnetHost(host) {
		return netip.Addr{}
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip
	}
	for _, p := range status.Peers {
		if strings.EqualFold(p.DNSName, strings.TrimSuffix(host, ".")) && len(p.IPs) > 0 {
			ip, _ := netip.ParseAddr(p.IPs[0])
			return ip
		}
	}
	return netip.Addr{}
}

type pathPinger interface {
	Ping(context.Context, netip.Addr, tailcfg.PingType) (*ipnstate.PingResult, error)
}

// A DERP response can win the first ping while UDP discovery is still in
// flight. Give the selected peer a second chance without blocking the dial.
func confirmDirect(ctx context.Context, lc pathPinger, ip netip.Addr) bool {
	for i := 0; i < 2; i++ {
		if i > 0 {
			select {
			case <-ctx.Done():
				return false
			case <-time.After(100 * time.Millisecond):
			}
		}
		r, err := lc.Ping(ctx, ip, tailcfg.PingDisco)
		if err != nil || r == nil || r.Err != "" {
			return false
		}
		if r.Endpoint != "" && r.DERPRegionID == 0 && r.PeerRelay == "" {
			return true
		}
	}
	return false
}

// WarmDirect starts discovery for the selected computer alongside the LAN race.
func WarmDirect(ctx context.Context, addr string) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if !WaitRunning(ctx) {
		return
	}
	waitResumed(ctx)
	n.mu.Lock()
	srv, st := n.srv, n.status
	n.mu.Unlock()
	ip := resumePeer(st, addr)
	if srv == nil || !ip.IsValid() || ctx.Err() != nil {
		return
	}
	if path, _ := PeerPath(ip.String()); path == "direct" {
		return
	}
	if lc, err := srv.LocalClient(); err == nil {
		confirmDirect(ctx, lc, ip)
	}
}

// NetworkChanged lets the node decide whether sockets need rebinding. A path
// marked direct before an interface change still needs a fresh probe.
func NetworkChanged(addr string) {
	n.mu.Lock()
	dir, srv, st := n.cfg.Dir, n.srv, n.status
	n.mu.Unlock()
	if srv == nil {
		return
	}
	if v, ok := backends.Load(dir); ok {
		if mon, ok := v.(*ipnlocal.LocalBackend).Sys().NetMon.GetOK(); ok {
			mon.InjectEvent()
		}
	}
	if ip := resumePeer(st, addr); ip.IsValid() {
		if lc, err := srv.LocalClient(); err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			confirmDirect(ctx, lc, ip)
		}
	}
}

// Resume checks the existing path before resetting sockets. Rebind clears the
// preferred UDP endpoint for all peers, even when the app never actually slept.
func Resume(addr string) {
	n.mu.Lock()
	dir, srv, st := n.cfg.Dir, n.srv, n.status
	n.mu.Unlock()
	if srv == nil {
		return
	}
	v, ok := backends.Load(dir)
	if !ok || !resuming.TryLock() {
		return
	}
	lb := v.(*ipnlocal.LocalBackend)
	go func() {
		defer resuming.Unlock()
		// A fresh authenticated disco response over UDP shows that the sockets
		// survived. A DERP response alone says nothing about UDP.
		keep := false
		if ip := resumePeer(st, addr); ip.IsValid() {
			if lc, err := srv.LocalClient(); err == nil {
				ctx, cancel := context.WithTimeout(context.Background(), 350*time.Millisecond)
				keep = confirmDirect(ctx, lc, ip)
				cancel()
			}
		}
		n.mu.Lock()
		same := n.srv == srv
		n.mu.Unlock()
		if !same {
			return
		}
		if !keep {
			n.forgetPaths()
			if conn, ok := lb.Sys().MagicSock.GetOK(); ok {
				conn.Rebind()
				conn.ReSTUN("app-resumed")
			}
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
