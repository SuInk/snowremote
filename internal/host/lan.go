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
// this computer): not one reached over Tailscale, a VPN's point-to-point link or a router.
func onLAN(remote string) bool {
	ap, err := netip.ParseAddrPort(remote)
	if err != nil {
		return false
	}
	ip := ap.Addr().Unmap().WithZone("")
	if ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return true
	}
	if tailnetV4.Contains(ip) || tailnetV6.Contains(ip) {
		return false
	}
	ifs, _ := net.Interfaces()
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagPointToPoint != 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.Contains(ip.AsSlice()) {
				return true
			}
		}
	}
	return false
}
