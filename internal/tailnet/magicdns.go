package tailnet

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strings"
	"time"
)

// Keep automatic lookups inside Tailscale. In particular, never send a
// remembered device name to the DNS server of a hotel or mobile carrier.
var systemDNS = &net.Resolver{PreferGo: true, Dial: dialMagicDNS}

func dialMagicDNS(ctx context.Context, network, _ string) (net.Conn, error) {
	d := net.Dialer{Timeout: time.Second}
	conn, err := d.DialContext(ctx, network, "100.100.100.100:53")
	if err != nil {
		return nil, err
	}
	local, err := netip.ParseAddrPort(conn.LocalAddr().String())
	if err != nil || !IsNodeIPv4(local.Addr().Unmap()) {
		conn.Close()
		return nil, errors.New("no system Tailscale route")
	}
	return conn, nil
}

// MagicName accepts a full node name, never a display name or a DNS search suffix.
func MagicName(raw string) string {
	name := strings.ToLower(strings.TrimSuffix(raw, "."))
	if len(name) > 253 || !strings.HasSuffix(name, ".ts.net") || strings.Count(name, ".") < 3 {
		return ""
	}
	for _, label := range strings.Split(name, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' ||
			strings.Trim(label, "abcdefghijklmnopqrstuvwxyz0123456789-") != "" {
			return ""
		}
	}
	return name
}

type magicResolver interface {
	LookupAddr(context.Context, string) ([]string, error)
	LookupNetIP(context.Context, string, string) ([]netip.Addr, error)
}

// MagicDNSFor learns the node's real name after a successful connection.
// Confirm a reverse lookup with a forward lookup before remembering it.
func MagicDNSFor(ctx context.Context, ip netip.Addr) string {
	return magicDNSFor(ctx, ip, Current(), systemDNS)
}

func magicDNSFor(ctx context.Context, ip netip.Addr, st Status, dns magicResolver) string {
	if !IsNodeIPv4(ip) {
		return ""
	}
	if st.State == StateRunning {
		for _, p := range st.Peers {
			for _, addr := range p.IPs {
				if addr == ip.String() {
					return MagicName(p.DNSName)
				}
			}
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer cancel()
	names, err := dns.LookupAddr(ctx, ip.String())
	if err != nil || len(names) != 1 {
		return ""
	}
	name := MagicName(names[0])
	if name == "" || lookupMagicIP(ctx, name, Status{}, dns) != ip {
		return ""
	}
	return name
}

// ResolveMagicDNS returns only a numeric Tailscale node, keeping the original
// service port. The connection must still authenticate the expected device.
func ResolveMagicDNS(ctx context.Context, name, endpoint string) string {
	addr, err := netip.ParseAddrPort(endpoint)
	if err != nil || !IsNodeIPv4(addr.Addr()) || addr.Port() == 0 {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 750*time.Millisecond)
	defer cancel()
	ip := lookupMagicIP(ctx, name, Current(), systemDNS)
	if !ip.IsValid() {
		return ""
	}
	return netip.AddrPortFrom(ip, addr.Port()).String()
}

func lookupMagicIP(ctx context.Context, name string, st Status, dns magicResolver) netip.Addr {
	name = MagicName(name)
	if name == "" {
		return netip.Addr{}
	}
	if st.State == StateRunning {
		if ip := resumePeer(st, name+":0"); IsNodeIPv4(ip) {
			return ip
		}
	}
	ips, err := dns.LookupNetIP(ctx, "ip4", name+".")
	if err != nil || len(ips) != 1 || !IsNodeIPv4(ips[0].Unmap()) {
		return netip.Addr{}
	}
	return ips[0].Unmap()
}
