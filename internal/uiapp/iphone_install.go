package uiapp

import (
	"fmt"
	"net"
	"sort"
	"strings"

	"anyremote/internal/protocol"
)

// localAddresses are this computer's addresses for other devices, same-network ones first.
func (a *App) localAddresses() []string {
	if a.localHost == nil {
		return nil
	}
	var out []string
	for _, ip := range a.localHost.HostInfo().Addresses {
		if ip == "" || strings.HasPrefix(ip, "127.") || strings.Contains(ip, ":") {
			continue
		}
		out = append(out, fmt.Sprintf("%s:%d", ip, protocol.DefaultPort))
	}
	sort.SliceStable(out, func(i, j int) bool { return !isTailscaleEndpoint(out[i]) && isTailscaleEndpoint(out[j]) })
	return out
}

// isTailscaleEndpoint reports whether host:port is in Tailscale's CGNAT range, 100.64.0.0/10.
func isTailscaleEndpoint(ep string) bool {
	h, _, err := net.SplitHostPort(ep)
	if err != nil {
		h = ep
	}
	ip := net.ParseIP(h).To4()
	return ip != nil && ip[0] == 100 && ip[1]&0xC0 == 64
}
