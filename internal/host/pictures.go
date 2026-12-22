package host

import (
	"log"
	"net"

	"anyremote/internal/protocol"
	"anyremote/internal/tailnet"
	"anyremote/internal/transport"
)

// The ways a picture can go to a device, best first: WebRTC around any tunnel, UDP on the tailnet,
// and the WebSocket, which always works but holds everything behind a lost packet.
const (
	wayNone int32 = iota
	wayWebSocket
	wayUDP
	wayWebRTC
)

var wayNames = map[int32]string{wayWebSocket: "websocket", wayUDP: "tailnet-udp", wayWebRTC: "webrtc"}

// picturePath is a way other than the WebSocket.
type picturePath interface {
	TrySendVideoFrame(protocol.VideoFrame) error
	BufferedFramesBytes() uint64
}

// picturePath is the best way for a picture now; nil with wayWebSocket.
func (c *clientConn) picturePath() (int32, picturePath) {
	c.rtcMu.Lock()
	peer, udp := c.rtc, c.udp
	c.rtcMu.Unlock()
	switch {
	case !c.preferRTC.Load():
	case peer != nil && peer.TakesFrames():
		return wayWebRTC, peer
	case udp != nil && udp.Live():
		return wayUDP, udp
	}
	return wayWebSocket, nil
}

func (c *clientConn) noteSent(vf protocol.VideoFrame, way int32) {
	c.statFrames.Add(1)
	c.statBytes.Add(int64(len(vf.Data)))
	c.abr.NoteFrame(len(vf.Data))
	c.statWay.Store(int64(way))
}

// handlePictureUDP opens a socket for the pictures of a device that is on this connection over the
// tailnet, on the very address it came to: nothing opens on any other network.
func (c *clientConn) handlePictureUDP(req protocol.PictureUDP, reqID string) {
	var udp *transport.UDPSender
	answer := protocol.PictureUDP{}
	if !req.Off {
		if pc, from := c.listenPictures(); pc != nil {
			udp = transport.NewUDPSender(pc, from.AddrPort().Addr(), c.sec)
			answer.Port = pc.LocalAddr().(*net.UDPAddr).AddrPort().Port()
		}
	}
	c.rtcMu.Lock()
	old := c.udp
	c.udp = udp
	c.rtcMu.Unlock()
	if old != nil {
		old.Close()
	}
	if c.isClosed() && udp != nil { // it left meanwhile
		udp.Close()
		return
	}
	if !req.Off {
		env, _ := protocol.NewEnvelope(protocol.MsgPictureUDP, reqID, answer)
		_ = c.sendEnvelope(env)
	}
}

func (c *clientConn) listenPictures() (net.PacketConn, *net.TCPAddr) {
	local, ok1 := c.ws.LocalAddr().(*net.TCPAddr)
	from, ok2 := c.ws.RemoteAddr().(*net.TCPAddr)
	if c.sec == nil || !ok1 || !ok2 || !tailnet.IsTailnetHost(from.AddrPort().Addr().Unmap().String()) {
		return nil, nil
	}
	pc, err := c.srv.listenUDP(local.AddrPort())
	if err != nil {
		log.Printf("[anyremoted] no UDP for pictures on %s: %v", local.IP, err)
		return nil, nil
	}
	if _, ok := pc.LocalAddr().(*net.UDPAddr); !ok {
		_ = pc.Close()
		return nil, nil
	}
	return pc, from
}
