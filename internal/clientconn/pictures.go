package clientconn

import (
	"context"
	"log"
	"net"
	"net/netip"
	"sync/atomic"
	"time"

	"anyremote/internal/protocol"
	"anyremote/internal/tailnet"
	"anyremote/internal/transport"
	"anyremote/internal/wgnet"
)

// Pictures over UDP the way the connection itself goes: asked for on every connection to a Tailscale or
// local address, and there for as long as it lasts, so that the pictures have it at once whenever
// WebRTC's way isn't there.

// picturePeer is the computer's address on the tailnet or the local network, if that is how this
// connection goes. An older computer opens nothing for the local network.
func (c *Client) picturePeer() (netip.Addr, bool) {
	if c.ws == nil {
		return netip.Addr{}, false
	}
	ta, ok := c.ws.RemoteAddr().(*net.TCPAddr)
	if !ok {
		return netip.Addr{}, false
	}
	ip := ta.AddrPort().Addr().Unmap()
	if !tailnet.PictureNet(ip) || wgnet.Usable(ta.String()) {
		return netip.Addr{}, false // the user's own WireGuard network may use such addresses too
	}
	return ip, true
}

func (c *Client) askPictureUDP() {
	if _, ok := c.picturePeer(); ok {
		_ = c.sendControl(protocol.MsgPictureUDP, protocol.PictureUDP{})
	}
}

// openPictureUDP goes to the port the computer answered with.
func (c *Client) openPictureUDP(port uint16, params []byte) {
	ip, ok := c.picturePeer()
	if !ok || c.forceTCP.Load() {
		return
	}
	conn, err := c.dialUDP(context.Background(), netip.AddrPortFrom(ip, port), c.viaTailnet)
	if err != nil {
		log.Printf("[client] no UDP for pictures to %s: %v", ip, err)
		return
	}
	udp, err := transport.NewUDPReceiver(conn, params, c.acknowledgeAndDeliverFrame)
	if err != nil {
		_ = conn.Close()
		return
	}
	c.udpMu.Lock()
	old := c.udp
	c.udp = udp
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
	if _, ok := c.picturePeer(); ok {
		_ = c.sendControl(protocol.MsgPictureUDP, protocol.PictureUDP{Off: true})
	}
}

// PictureUDPUp says whether the computer has been heard over UDP, other than WebRTC's.
func (c *Client) PictureUDPUp() bool {
	c.udpMu.Lock()
	defer c.udpMu.Unlock()
	return c.udp != nil && c.udp.Heard()
}

// With shownMu held, inTime says whether a picture is newer than the last one of its window. As the pictures change
// from one way to another, the last ones on the old way can come after the first on the new, which
// is a keyframe: shown, they would look like a gap and cost another one.
func (c *Client) inTime(vf protocol.VideoFrame) bool {
	if !protocol.IsVideo(vf.Codec) || vf.TimestampUs == 0 {
		return true
	}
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

// received counts the pictures that came; what the computer sent may not all have.
type received struct {
	frames, bytes atomic.Int64
	// Only for the goroutine that reads the connection: when it was last counted, and that count.
	at                time.Time
	was               receivedCount
	lastFPS, lastKBps float64
}

type receivedCount struct{ frames, bytes, secs float64 }

// minMeasureWindow prevents queued StreamStats reports that arrive back-to-back after a network
// stall (a few ms apart) from dividing burst frames by a tiny interval and spiking RecvFPS to
// hundreds of fps.
const minMeasureWindow = 500 * time.Millisecond

// measure adds what this end alone can tell: what came, over the last two of the computer's reports,
// and how old a picture is when it comes. The computer times a picture until it hears that it came,
// so the way of that answer, half a round trip, is taken off.
func (c *Client) measure(st *protocol.StreamStats, now time.Time) {
	r := &c.recv
	if !r.at.IsZero() && now.Sub(r.at) < minMeasureWindow {
		st.RecvFPS, st.RecvKBps = r.lastFPS, r.lastKBps
	} else {
		n := receivedCount{frames: float64(r.frames.Swap(0)), bytes: float64(r.bytes.Swap(0))}
		if !r.at.IsZero() {
			n.secs = now.Sub(r.at).Seconds()
		}
		if n.secs > 5 { // a stream begun again: that time had none
			n.secs, r.was = 1, receivedCount{}
		}
		r.at = now
		if n.secs > 0 {
			secs := n.secs + r.was.secs
			fps := (n.frames + r.was.frames) / secs
			if st.FPS > 0 && fps > st.FPS*1.15 {
				// A burst of frames queued during a stall cannot exceed what the host sent.
				fps = st.FPS
			}
			st.RecvFPS = fps
			st.RecvKBps = (n.bytes + r.was.bytes) / 1024 / secs
			r.was = n
		} else { // the first report
			st.RecvFPS, st.RecvKBps = st.FPS, st.FPS*st.KBPerFrame
		}
		r.lastFPS, r.lastKBps = st.RecvFPS, st.RecvKBps
	}
	st.ResponseMs = c.latency.response(st.InputFrames, now)
	st.InputFrames = nil
	if st.DeliveryMs > 0 {
		// FrameAck still returns over the control socket, even for direct video.
		st.FrameMs = st.HostMs + st.DeliveryMs - min(st.DeliveryMs, float64(c.latency.rtt(c.rttMs.Load(), now)))/2
	}
}

// describeRoute adds this end's view of the connection to the computer's numbers.
func (c *Client) describeRoute(st *protocol.StreamStats) {
	st.Sealed = c.sec != nil
	c.rtcMu.Lock()
	peer := c.rtc
	c.rtcMu.Unlock()
	if st.Via == "webrtc" { // no TURN servers are used: it is always the direct way
		st.Route = "direct"
		if peer != nil {
			st.HostIP = peer.RemoteIP()
			if st.MediaRTTMs <= 0 {
				st.MediaRTTMs = peer.SelectedRTTMillis()
			}
		}
		return
	}
	if ta, ok := c.ws.RemoteAddr().(*net.TCPAddr); ok {
		st.HostIP = ta.AddrPort().Addr().Unmap().WithZone("").String()
	} else if host, _, err := net.SplitHostPort(c.endpoint); err == nil {
		st.HostIP = host
	}
	switch {
	case c.Route() == "relay":
		st.Route = "relay"
		st.HostIP = ""
	case wgnet.Usable(c.endpoint):
		st.Route = "wireguard"
	case tailnet.IsTailnetHost(st.HostIP):
		st.Route = "tailnet"
		switch path, _ := tailnet.PeerPath(st.HostIP); path {
		case "direct":
			st.Route = "tailnet-direct"
		case "derp":
			st.Route = "tailnet-relay"
		}
	default:
		st.Route = "direct"
	}
}
