package mobilecore

import (
	"net"
	"net/netip"
	"strconv"
	"strings"

	"tailscale.com/net/netmon"
)

// InterfaceSource lists the device's network interfaces for the built-in Tailscale node. Android
// (from API 30) denies apps the netlink socket Go's net.Interfaces needs, so the app lists them
// from Java (java.net.NetworkInterface) instead, the way Tailscale's own Android app does.
//
// Interfaces returns one interface a line:
//
//	name index mtu up broadcast loopback pointToPoint multicast | addr/prefix addr/prefix …
//
// the five flags as "true"/"false".
type InterfaceSource interface {
	Interfaces() string
}

// SetInterfaceSource makes the built-in Tailscale node ask src for the network interfaces, every
// time it looks. Call it before TailnetStart.
func SetInterfaceSource(src InterfaceSource) {
	if src == nil {
		return
	}
	netmon.RegisterInterfaceGetter(func() ([]netmon.Interface, error) {
		return parseInterfaces(src.Interfaces()), nil
	})
}

func parseInterfaces(s string) []netmon.Interface {
	var out []netmon.Interface
	for _, line := range strings.Split(s, "\n") {
		head, addrs, _ := strings.Cut(line, "|")
		f := strings.Fields(head)
		if len(f) < 8 {
			continue
		}
		index, _ := strconv.Atoi(f[1])
		mtu, _ := strconv.Atoi(f[2])
		var flags net.Flags
		for i, fl := range []net.Flags{net.FlagUp, net.FlagBroadcast, net.FlagLoopback, net.FlagPointToPoint, net.FlagMulticast} {
			if f[3+i] == "true" {
				flags |= fl
			}
		}
		if flags&net.FlagUp != 0 {
			flags |= net.FlagRunning
		}
		ifc := netmon.Interface{
			Interface: &net.Interface{Name: f[0], Index: index, MTU: mtu, Flags: flags},
			AltAddrs:  []net.Addr{}, // non-nil: Addrs reports these, not the OS's (which Android denies)
		}
		for _, a := range strings.Fields(addrs) {
			p, err := netip.ParsePrefix(a)
			if err != nil {
				continue
			}
			ifc.AltAddrs = append(ifc.AltAddrs, &net.IPNet{
				IP:   p.Addr().Unmap().AsSlice(),
				Mask: net.CIDRMask(p.Bits(), p.Addr().Unmap().BitLen()),
			})
		}
		out = append(out, ifc)
	}
	return out
}
