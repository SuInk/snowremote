package tailnet

import (
	"context"
	"errors"
	"net"
	"runtime"
)

var errNotOwn = errors.New("not a device on this Tailscale account")

// DialOwn connects to addr (ip:port) on the tailnet only when the device there is on this machine's own
// Tailscale account, and only through the Tailscale that says so: what answers is that device. Dial may
// fall back to the system's network, where anyone could answer at such an address.
func DialOwn(ctx context.Context, addr string) (net.Conn, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil || !IsTailnetHost(host) {
		return nil, errNotOwn
	}
	n.mu.Lock()
	srv := n.srv
	n.mu.Unlock()
	if srv != nil && Running() {
		if lc, err := srv.LocalClient(); err == nil {
			if p, ok := ownerVia(ctx, lc, addr); ok && p.Same {
				return srv.Dial(ctx, "tcp", addr)
			}
		}
	}
	if runtime.GOOS == "ios" || runtime.GOOS == "android" {
		return nil, errNotOwn
	}
	if p, ok := ownerVia(ctx, systemClient, addr); !ok || !p.Same {
		return nil, errNotOwn
	}
	var d net.Dialer
	return d.DialContext(ctx, "tcp", addr)
}
