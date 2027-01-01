package tailnet

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"slices"
	"time"
)

// UDP on the tailnet or the local network, for pictures that mustn't wait for lost packets (transport/tailnet_media.go).
// Each end may be on it through this process's node or through the machine's own Tailscale.

// udpBuffer is asked of the system's sockets: a keyframe comes as hundreds of packets at once.
const udpBuffer = 1 << 20

// PictureNet says whether pictures may go over plain UDP to or from ip: a tailnet address, or one of
// a local network. Nothing opens for the internet.
func PictureNet(ip netip.Addr) bool {
	ip = ip.Unmap()
	return IsTailnetHost(ip.String()) || ip.IsPrivate()
}

// ListenUDP opens a socket on local, the address (PictureNet) a connection came in on: on the same port when it
// is free, since a tailnet's rules or a firewall may let only SnowRemote's own port in, else on any.
func ListenUDP(local netip.AddrPort) (net.PacketConn, error) {
	ip := local.Addr().Unmap()
	if !PictureNet(ip) {
		return nil, errors.New("tailnet: neither a tailnet nor a local address")
	}
	listen := net.ListenPacket
	n.mu.Lock()
	if n.srv != nil && slices.Contains(n.status.IPs, ip.String()) {
		listen = n.srv.ListenPacket
	}
	n.mu.Unlock()
	pc, err := listen("udp", netip.AddrPortFrom(ip, local.Port()).String())
	if err != nil {
		pc, err = listen("udp", net.JoinHostPort(ip.String(), "0"))
	}
	if err != nil {
		return nil, err
	}
	growBuffer(pc)
	return pc, nil
}

// DialUDP opens a socket to addr, the way Dial's connection to it went (viaNode).
func DialUDP(ctx context.Context, addr netip.AddrPort, viaNode bool) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	to := netip.AddrPortFrom(addr.Addr().Unmap(), addr.Port()).String()
	if viaNode {
		n.mu.Lock()
		srv := n.srv
		n.mu.Unlock()
		if srv == nil {
			return nil, errors.New("tailnet: the node is off")
		}
		return srv.Dial(ctx, "udp", to)
	}
	c, err := dialer.DialContext(ctx, "udp", to)
	if err != nil {
		return nil, err
	}
	growBuffer(c)
	return c, nil
}

func growBuffer(c any) {
	if b, ok := c.(interface{ SetReadBuffer(int) error }); ok {
		_ = b.SetReadBuffer(udpBuffer)
	}
	if b, ok := c.(interface{ SetWriteBuffer(int) error }); ok {
		_ = b.SetWriteBuffer(udpBuffer)
	}
}
