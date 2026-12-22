package clientconn

import (
	"context"
	"log"
	"net"
	"net/netip"

	"anyremote/internal/protocol"
	"anyremote/internal/tailnet"
	"anyremote/internal/transport"
	"anyremote/internal/wgnet"
)

// Pictures over UDP on the tailnet: asked for on every connection to a Tailscale address, and there
// for as long as it lasts, so that the pictures have it at once whenever WebRTC's way isn't there.

// tailnetPeer is the computer's address on the tailnet, if that is how this connection goes.
func (c *Client) tailnetPeer() (netip.Addr, bool) {
	if c.ws == nil {
		return netip.Addr{}, false
	}
	ta, ok := c.ws.RemoteAddr().(*net.TCPAddr)
	if !ok {
		return netip.Addr{}, false
	}
	ip := ta.AddrPort().Addr().Unmap()
	if !tailnet.IsTailnetHost(ip.String()) || wgnet.Usable(ta.String()) {
		return netip.Addr{}, false // the user's own WireGuard network may use such addresses too
	}
	return ip, true
}

func (c *Client) askPictureUDP() {
	if _, ok := c.tailnetPeer(); ok {
		_ = c.sendControl(protocol.MsgPictureUDP, protocol.PictureUDP{})
	}
}

// openPictureUDP goes to the port the computer answered with.
func (c *Client) openPictureUDP(port uint16) {
	ip, ok := c.tailnetPeer()
	if !ok || c.forceTCP.Load() {
		return
	}
	conn, err := c.dialUDP(context.Background(), netip.AddrPortFrom(ip, port), c.viaTailnet)
	if err != nil {
		log.Printf("[client] no UDP for pictures to %s: %v", ip, err)
		return
	}
	c.udpMu.Lock()
	old := c.udp
	c.udp = transport.NewUDPReceiver(conn, c.sec, c.acknowledgeAndDeliverFrame)
	c.udpMu.Unlock()
	if old != nil {
		old.Close()
	}
	select {
	case <-c.closed:
		c.closePictureUDP()
	default:
		if c.forceTCP.Load() {
			c.closePictureUDP()
		}
	}
}

func (c *Client) closePictureUDP() {
	c.udpMu.Lock()
	udp := c.udp
	c.udp = nil
	c.udpMu.Unlock()
	if udp != nil {
		udp.Close()
	}
}

func (c *Client) stopPictureUDP() {
	c.closePictureUDP()
	if _, ok := c.tailnetPeer(); ok {
		_ = c.sendControl(protocol.MsgPictureUDP, protocol.PictureUDP{Off: true})
	}
}

// PictureUDPUp says whether the computer has been heard over UDP on the tailnet.
func (c *Client) PictureUDPUp() bool {
	c.udpMu.Lock()
	defer c.udpMu.Unlock()
	return c.udp != nil && c.udp.Heard()
}

// inTime says whether a picture is newer than the last one of its window. As the pictures change
// from one way to another, the last ones on the old way can come after the first on the new, which
// is a keyframe: shown, they would look like a gap and cost another one.
func (c *Client) inTime(vf protocol.VideoFrame) bool {
	if !protocol.IsVideo(vf.Codec) || vf.TimestampUs == 0 {
		return true
	}
	c.shownMu.Lock()
	defer c.shownMu.Unlock()
	last := c.shownUs[vf.WindowID]
	if vf.TimestampUs < last && last-vf.TimestampUs < 10e6 { // more: the computer's clock was set back
		return false
	}
	if c.shownUs == nil {
		c.shownUs = map[uint32]uint64{}
	}
	c.shownUs[vf.WindowID] = vf.TimestampUs
	return true
}
