package mobilecore

import (
	"net"
	"net/netip"
	"strconv"
	"strings"

	"anyremote/internal/protocol"
	"anyremote/internal/tailnet"
)

// A phone can't enumerate peers in the system Tailscale app. After an authenticated
// connection, remember one numeric tailnet address for discovery on the next network.
// Never turn arbitrary DNS names, LAN addresses or a list of ports into probe targets.
func systemTailnetEndpoint(h protocol.HostInfo) string {
	if h.HostID == "" || h.Port < 1 || h.Port > 65535 {
		return ""
	}
	for _, addr := range h.Addresses {
		ip, err := netip.ParseAddr(addr)
		if err == nil && tailnet.IsNodeIPv4(ip) {
			return net.JoinHostPort(addr, strconv.Itoa(h.Port))
		}
	}
	return ""
}

// AddressEndpoint is where to connect for a computer's address as a person types it: an IP address or
// a name, with the port if it isn't the usual one. "" when it can't be one.
func AddressEndpoint(typed string) string {
	s := strings.TrimSpace(typed)
	// As typed on a Chinese keyboard.
	s = strings.NewReplacer("。", ".", "：", ":", "．", ".", " ", "").Replace(s)
	if _, rest, ok := strings.Cut(s, "://"); ok {
		s = rest
	}
	s, _, _ = strings.Cut(s, "/")
	host, port := s, strconv.Itoa(protocol.DefaultPort)
	if ip, err := netip.ParseAddr(strings.Trim(s, "[]")); err == nil {
		return net.JoinHostPort(ip.String(), port) // an IPv6 address has colons of its own
	}
	if h, p, err := net.SplitHostPort(s); err == nil {
		host, port = h, p
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		return ""
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return net.JoinHostPort(ip.String(), port)
	}
	if !hostName(host) {
		return ""
	}
	return net.JoinHostPort(host, port)
}

func hostName(s string) bool {
	if s == "" || len(s) > 253 || strings.Trim(s, "0123456789.") == "" { // an IP address with a part missing
		return false
	}
	for _, label := range strings.Split(s, ".") {
		if label == "" || strings.Trim(strings.ToLower(label), "abcdefghijklmnopqrstuvwxyz0123456789-_") != "" {
			return false
		}
	}
	return true
}

// CleanControlURL is a Headscale server's address as typed, with its scheme and no slash at the end.
func CleanControlURL(typed string) string { return tailnet.CleanControlURL(typed) }
