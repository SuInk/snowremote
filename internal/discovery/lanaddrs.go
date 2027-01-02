package discovery

import (
	"net"
	"net/netip"
	"slices"
	"sort"
	"strconv"
	"strings"
)

var (
	fakeIPPrefix = netip.MustParsePrefix("198.18.0.0/15")
)

// IsVirtualInterfaceName reports whether an interface name belongs to a tunnel, VPN, container
// bridge, virtual switch (WSL / Hyper-V / VMware / VirtualBox), or Apple peer-to-peer link rather
// than a physical Ethernet or Wi-Fi LAN adapter.
func IsVirtualInterfaceName(name string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	if low == "" {
		return false
	}
	for _, sub := range []string{
		"vethernet",
		"wsl",
		"hyper-v",
		"tailscale",
		"wireguard",
		"zerotier",
		"docker",
		"vmware",
		"virtualbox",
		"vboxnet",
		"vmnet",
		"clash",
		"mihomo",
		"sing-box",
		"singbox",
		"surge",
		"loopback",
	} {
		if strings.Contains(low, sub) {
			return true
		}
	}
	for _, p := range []string{
		"lo",
		"utun",
		"tun",
		"tap",
		"wintun",
		"wg",
		"zt",
		"awdl",
		"llw",
		"anpi",
		"anri",
		"gif",
		"stf",
		"p2p",
		"veth",
		"virbr",
		"br-",
	} {
		if strings.HasPrefix(low, p) {
			return true
		}
	}
	return false
}

// IsPrivateLANIPv4 reports whether ip is an RFC 1918 private IPv4 address (10/8, 172.16/12,
// 192.168/16). Overlay CGNAT (100.64/10), Fake-IP (198.18/15), loopback and link-local return false.
func IsPrivateLANIPv4(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.Is4() && ip.IsPrivate() && !tailscale4.Contains(ip) && !fakeIPPrefix.Contains(ip)
}

// IsUsableLANIPv4 reports whether ip can be reached on a local network (not loopback, link-local,
// multicast, unspecified, Tailscale CGNAT or proxy Fake-IP 198.18.0.0/15).
func IsUsableLANIPv4(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.Is4() || !ip.IsValid() || ip.IsLoopback() || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return false
	}
	b := ip.As4()
	if b[0] == 0 || b[0] >= 240 {
		return false
	}
	return !tailscale4.Contains(ip) && !fakeIPPrefix.Contains(ip)
}

func isVirtualOrTunnelInterface(iface net.Interface) bool {
	return IsVirtualInterfaceName(iface.Name) || iface.Flags&net.FlagPointToPoint != 0 || iface.Flags&net.FlagBroadcast == 0
}

// PhysicalLANInterfaces returns UP, non-loopback network interfaces excluding virtual/tunnel ones
// when at least one physical interface is up.
func PhysicalLANInterfaces() []net.Interface {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var phys, fallback []net.Interface
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		if isVirtualOrTunnelInterface(iface) {
			fallback = append(fallback, iface)
			continue
		}
		phys = append(phys, iface)
	}
	if len(phys) > 0 {
		return phys
	}
	return fallback
}

// LocalLANPrefixes returns the IPv4 subnet prefixes of local physical LAN interfaces.
func LocalLANPrefixes() []netip.Prefix {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var phys, virt []netip.Prefix
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		isVirt := isVirtualOrTunnelInterface(iface)
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip4 := ipNet.IP.To4()
			if ip4 == nil {
				continue
			}
			addr, ok := netip.AddrFromSlice(ip4)
			if !ok || !IsPrivateLANIPv4(addr) {
				continue
			}
			ones, bits := ipNet.Mask.Size()
			if bits != 32 || ones <= 0 || ones > 30 {
				ones = 24
			}
			pfx := netip.PrefixFrom(addr, ones)
			if isVirt {
				virt = append(virt, pfx)
			} else {
				phys = append(phys, pfx)
			}
		}
	}
	if len(phys) > 0 {
		return phys
	}
	return virt
}

// prefixBroadcastIPv4 returns the directed IPv4 broadcast address for pfx (e.g. 192.168.0.255 for
// 192.168.0.106/24).
func prefixBroadcastIPv4(pfx netip.Prefix) (net.IP, bool) {
	if !pfx.IsValid() || !pfx.Addr().Is4() || pfx.Bits() <= 0 || pfx.Bits() >= 31 {
		return nil, false
	}
	b := pfx.Addr().As4()
	mask := net.CIDRMask(pfx.Bits(), 32)
	out := make(net.IP, 4)
	for i := 0; i < 4; i++ {
		out[i] = b[i] | ^mask[i]
	}
	return out, true
}

// LANBroadcastIPv4s returns the subnet-directed IPv4 broadcast addresses of local physical LAN
// interfaces plus the limited broadcast address 255.255.255.255. Directed broadcasts hit the
// interface's subnet route directly and bypass TUN/VPN default-route hijacking.
func LANBroadcastIPv4s() []net.IP {
	seen := map[string]bool{}
	var out []net.IP
	add := func(ip net.IP) {
		if ip == nil {
			return
		}
		k := ip.String()
		if seen[k] {
			return
		}
		seen[k] = true
		out = append(out, ip)
	}
	for _, pfx := range LocalLANPrefixes() {
		if bcast, ok := prefixBroadcastIPv4(pfx); ok {
			add(bcast)
		}
	}
	add(net.IPv4bcast)
	return out
}

// SharesLANSubnet reports whether ip belongs to any of the local LAN prefixes (or shares the same
// /24 with a local LAN address).
func SharesLANSubnet(ip netip.Addr, local []netip.Prefix) bool {
	ip = ip.Unmap()
	if !ip.Is4() {
		return false
	}
	for _, p := range local {
		if p.Masked().Contains(ip) {
			return true
		}
		a := p.Addr().Unmap()
		if a.Is4() {
			ab, ib := a.As4(), ip.As4()
			if ab[0] == ib[0] && ab[1] == ib[1] && ab[2] == ib[2] {
				return true
			}
		}
	}
	return false
}

func lanIPv4Rank(ip netip.Addr, local []netip.Prefix) int {
	ip = ip.Unmap()
	if !IsUsableLANIPv4(ip) {
		return 9
	}
	if SharesLANSubnet(ip, local) {
		return 0
	}
	b := ip.As4()
	switch {
	case b[0] == 192 && b[1] == 168:
		return 1
	case b[0] == 10:
		return 2
	case ip.IsPrivate(): // 172.16.0.0/12 (often WSL/Docker/Hyper-V when not same subnet)
		return 3
	default:
		return 4
	}
}

// LANIPv4Addresses returns this machine's physical LAN private IPv4 addresses, ranked with common
// home/office ranges (192.168.x.x, 10.x.x.x) ahead of 172.16-31.x.x, excluding virtual/tunnel
// interfaces whenever a physical LAN interface has a private IPv4 address.
func LANIPv4Addresses() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var phys, virt []netip.Addr
	seenPhys := map[netip.Addr]bool{}
	seenVirt := map[netip.Addr]bool{}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		isVirt := IsVirtualInterfaceName(iface.Name)
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			var raw net.IP
			switch v := a.(type) {
			case *net.IPNet:
				raw = v.IP
			case *net.IPAddr:
				raw = v.IP
			}
			ip4 := raw.To4()
			if ip4 == nil {
				continue
			}
			addr, ok := netip.AddrFromSlice(ip4)
			if !ok || !IsPrivateLANIPv4(addr) {
				continue
			}
			if isVirt {
				if !seenVirt[addr] {
					seenVirt[addr] = true
					virt = append(virt, addr)
				}
			} else {
				if !seenPhys[addr] {
					seenPhys[addr] = true
					phys = append(phys, addr)
				}
			}
		}
	}
	chosen := phys
	if len(chosen) == 0 {
		chosen = virt
	}
	sort.Slice(chosen, func(i, j int) bool {
		ri, rj := lanIPv4Rank(chosen[i], nil), lanIPv4Rank(chosen[j], nil)
		if ri != rj {
			return ri < rj
		}
		return chosen[i].Less(chosen[j])
	})
	out := make([]string, 0, len(chosen))
	for _, ip := range chosen {
		out = append(out, ip.String())
	}
	return out
}

// LANEndpoints formats LANIPv4Addresses() with port as host:port strings.
func LANEndpoints(port int) []string {
	if port <= 0 || port > 65535 {
		return nil
	}
	p := strconv.Itoa(port)
	ips := LANIPv4Addresses()
	out := make([]string, 0, len(ips))
	for _, ip := range ips {
		out = append(out, net.JoinHostPort(ip, p))
	}
	return out
}

// PrioritizeLANIPv4s filters unusable LAN addresses and orders same-subnet physical LAN IPv4s first.
func PrioritizeLANIPv4s(addrs []string, local []netip.Prefix) []string {
	type item struct {
		raw  string
		rank int
	}
	var items []item
	seen := map[string]bool{}
	for _, raw := range addrs {
		s := strings.TrimSpace(raw)
		if s == "" || seen[s] {
			continue
		}
		ip, err := netip.ParseAddr(s)
		if err != nil {
			continue
		}
		ip = ip.Unmap()
		if ip.Is4() {
			if !IsUsableLANIPv4(ip) {
				continue
			}
			seen[ip.String()] = true
			items = append(items, item{raw: ip.String(), rank: lanIPv4Rank(ip, local)})
		} else if ip.Is6() && !ip.IsLoopback() && !ip.IsUnspecified() && !ip.IsLinkLocalUnicast() && !tailscale6.Contains(ip) {
			seen[ip.String()] = true
			items = append(items, item{raw: ip.String(), rank: 5})
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].rank != items[j].rank {
			return items[i].rank < items[j].rank
		}
		return items[i].raw < items[j].raw
	})
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, it.raw)
	}
	return out
}

// PrioritizeLANEndpoints orders host:port endpoints so same-subnet private LAN IPv4s come first,
// dropping unusable Fake-IP / loopback / link-local addresses.
func PrioritizeLANEndpoints(endpoints []string, local []netip.Prefix) []string {
	type item struct {
		ep   string
		rank int
	}
	var items []item
	for _, ep := range endpoints {
		ep = strings.TrimSpace(ep)
		host, port, err := net.SplitHostPort(ep)
		if err != nil || port == "" {
			continue
		}
		p, err := strconv.Atoi(port)
		if err != nil || p <= 0 || p > 65535 {
			continue
		}
		ip, err := netip.ParseAddr(host)
		if err != nil {
			continue
		}
		ip = ip.Unmap()
		if !IsPrivateLANIPv4(ip) {
			continue
		}
		norm := net.JoinHostPort(ip.String(), strconv.Itoa(p))
		if slices.ContainsFunc(items, func(it item) bool { return it.ep == norm }) {
			continue
		}
		items = append(items, item{ep: norm, rank: lanIPv4Rank(ip, local)})
	}
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].rank != items[j].rank {
			return items[i].rank < items[j].rank
		}
		return items[i].ep < items[j].ep
	})
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, it.ep)
	}
	return out
}
