package host

import (
	"net"
	"net/netip"
)

var (
	tailnetV4 = netip.MustParsePrefix("100.64.0.0/10")
	tailnetV6 = netip.MustParsePrefix("fd7a:115c:a1e0::/48")
)

// onLAN reports whether a connection's remote address is on a network this computer is itself on (or
// this computer): its local network, or one that an app such as ZeroTier, EasyTier or NetBird makes
// between a person's devices. Not one reached over Tailscale, which has its own way in, or a router.
func onLAN(remote string) bool {
	ap, err := netip.ParseAddrPort(remote)
	if err != nil {
		return false
	}
	ip := ap.Addr().Unmap().WithZone("")
	if ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return true
	}
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && sharedWith(n, i.Flags&net.FlagPointToPoint != 0, ip) {
				return true
			}
		}
	}
	return false
}

// sharedWith reports whether ip is on the network n of one of this computer's interfaces. tunnel is a
// VPN's: those that join devices give the interface the whole network's mask. Tailscale and a VPN that
// only leads out give it a single address, and nobody else is on that.
func sharedWith(n *net.IPNet, tunnel bool, ip netip.Addr) bool {
	if !n.Contains(ip.AsSlice()) {
		return false
	}
	if tailnetV6.Contains(ip) {
		return false
	}
	if !tunnel {
		return !tailnetV4.Contains(ip)
	}
	ones, bits := n.Mask.Size()
	return bits-ones >= 2 && (ip.IsPrivate() || tailnetV4.Contains(ip)) // NetBird's are of Tailscale's range
}
