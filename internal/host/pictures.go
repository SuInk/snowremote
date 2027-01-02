package host

import (
	"context"
	"log"
	"net"
	"runtime"
	"time"

	"anyremote/internal/platform"
	"anyremote/internal/protocol"
	"anyremote/internal/tailnet"
	"anyremote/internal/transport"
)

// The ways a picture can go to a device, best first as long as nothing tells otherwise (ways.go): WebRTC around any tunnel, UDP on the tailnet or
// the local network the connection itself goes over,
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
	TakeLoss() (lost, of int)
	Ask()
	Look() transport.Look
}

// picturePath is the best way for a picture now; nil with wayWebSocket.
func (c *clientConn) picturePath() (int32, picturePath) {
	c.rtcMu.Lock()
	peer, udp := c.rtc, c.udp
	c.rtcMu.Unlock()
	rtcUp, udpUp := peer != nil && peer.TakesFrames(), udp != nil && udp.Live()
	switch {
	case !c.preferRTC.Load():
	case rtcUp && !(udpUp && c.ways.second()):
		return wayWebRTC, peer
	case udpUp:
		return wayUDP, udp
	}
	return wayWebSocket, nil
}

// wayOf is the way itself while it is up, to go on with until a keyframe begins another.
func (c *clientConn) wayOf(way int32) picturePath {
	c.rtcMu.Lock()
	peer, udp := c.rtc, c.udp
	c.rtcMu.Unlock()
	switch {
	case !c.preferRTC.Load():
	case way == wayWebRTC && peer != nil && peer.TakesFrames() && peer.Look().Missed < waySilent:
		return peer
	case way == wayUDP && udp != nil && udp.Live() && udp.Look().Missed < waySilent:
		return udp
	}
	return nil
}

// compareWays times both ways as long as there are pictures, for picturePath to go by.
func (c *clientConn) compareWays(ctx context.Context) {
	from, _, _ := net.SplitHostPort(c.ws.RemoteAddr().String())
	standby := tailnet.IsTailnetHost(from)
	tick := time.NewTicker(transport.AskEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		c.rtcMu.Lock()
		peer, udp := c.rtc, c.udp
		c.rtcMu.Unlock()
		if !c.preferRTC.Load() || peer == nil || udp == nil || !peer.TakesFrames() || !udp.Live() ||
			time.Now().UnixMilli()-c.sentMs.Load() > 2000 {
			c.ways.pause()
			continue
		}
		// Both at once: what holds up both, as the Wi-Fi they share, tells nothing between them.
		peer.Ask()
		udp.Ask()
		if a, b := peer.Look(), udp.Look(); c.ways.compare(time.Now(), [2]any{peer, udp}, a, b, standby) {
			way, _ := c.picturePath()
			log.Printf("[pictures] now over %s: %s %s, %s %s", wayNames[way], wayNames[wayWebRTC], a, wayNames[wayUDP], b)
		}
	}
}

func (c *clientConn) noteSent(vf protocol.VideoFrame, way int32) {
	c.statFrames.Add(1)
	c.statBytes.Add(int64(len(vf.Data)))
	c.abr.NoteFrame(len(vf.Data))
	c.statWay.Store(int64(way))
	c.sentMs.Store(time.Now().UnixMilli())
	codec := vf.Codec
	if codec == protocol.CodecHEVC {
		if full, known := hevcFullColor(vf.Data); full || !known && uint8(c.statCodec.Load()) == protocol.CodecHEVC444 {
			codec = protocol.CodecHEVC444
		}
	}
	c.statCodec.Store(uint32(codec))
}

// hevcFullColor tells from a keyframe whether the video has full colour detail (4:4:4): its
// parameter set is of the range extensions profile, where plain video is Main. A picture without
// one, not a keyframe, says nothing.
func hevcFullColor(b []byte) (full, known bool) {
	b = b[:min(len(b), 512)] // the parameter sets come first
	for i := 0; i+6 < len(b); i++ {
		if b[i] == 0 && b[i+1] == 0 && b[i+2] == 1 && (b[i+3]>>1)&0x3f == 33 {
			return b[i+6]&0x1f == 4, true
		}
	}
	return false, false
}

// noteMade counts how long a picture took from the screen to here. A video picture's time is when
// its encoding began.
func (c *clientConn) noteMade(cf platform.CapturedFrame) {
	if was := c.statMaker.Load(); was == nil || *was != cf.Made {
		made := cf.Made
		c.statMaker.Store(&made)
	}
	if !protocol.IsVideo(cf.Codec) || cf.TimestampUs == 0 {
		return
	}
	if us := time.Now().UnixMicro() - int64(cf.TimestampUs); us >= 0 && us < 2e6 { // else the clock was set
		c.statMadeUs.Add(us)
		c.statMade.Add(1)
	}
}

var codecNames = map[uint8]string{protocol.CodecJPEG: "jpeg", protocol.CodecH264: "h264", protocol.CodecHEVC: "hevc", protocol.CodecHEVC444: "hevc444"}

// describeStream adds how the pictures are made and what they go through to the numbers.
func (c *clientConn) describeStream(st *protocol.StreamStats, way int32) {
	codec := uint8(c.statCodec.Load())
	st.Codec = codecNames[codec]
	var made platform.PictureMaker
	if m := c.statMaker.Load(); m != nil {
		made = *m
	}
	switch {
	case protocol.IsVideo(codec) || codec == protocol.CodecHEVC444:
		st.Encoder, st.EncoderIs = "hardware", made.Encoder // a Mac's is the chip's
		switch {
		case runtime.GOOS == "darwin":
			st.EncoderIs = "VideoToolbox"
		case runtime.GOOS == "windows" && !made.OnCard:
			st.Encoder = "software"
		case runtime.GOOS == "linux" && made.Encoder != "" && !made.OnCard:
			// An unnamed encoder supplies no hardware hint. Keep its existing default.
			st.Encoder = "software"
		}
	case st.Codec != "":
		st.Encoder = "software"
	}
	if st.Capture = made.Capture; st.Capture == "" {
		if n, ok := c.srv.plat.(platform.CaptureNamer); ok {
			st.Capture = n.CaptureName()
		}
	}
	st.AppVersion, st.System = c.srv.cfg.AppVersion, platform.SystemName()

	c.rtcMu.Lock()
	peer, udp := c.rtc, c.udp
	c.rtcMu.Unlock()
	var path picturePath
	switch {
	case way == wayWebRTC && peer != nil:
		path, st.ClientIP = peer, peer.RemoteIP()
	case way == wayUDP && udp != nil:
		path = udp
	}
	if path != nil {
		if rtt := path.Look().MediaRTT; rtt > 0 {
			st.MediaRTTMs = max(1, rtt.Round(time.Millisecond).Milliseconds())
		}
		// Over two seconds: one alone has too few packets to tell a share steadily.
		lost, of := path.TakeLoss()
		was := c.lossWas
		c.lossWas = [2]int{lost, of}
		if lost, of = lost+was[0], of+was[1]; of > 0 {
			pct := 100 * float64(lost) / float64(of)
			st.LossPct = &pct
		}
	}
	if st.ClientIP == "" {
		if ta, ok := c.ws.RemoteAddr().(*net.TCPAddr); ok {
			st.ClientIP = ta.AddrPort().Addr().Unmap().WithZone("").String()
		}
	}
}

// handlePictureUDP opens a socket for the pictures of a device that is on this connection over the
// tailnet or the local network, on the very address it came to: nothing opens on any other network.
func (c *clientConn) handlePictureUDP(req protocol.PictureUDP, reqID string) {
	var udp *transport.UDPSender
	answer := protocol.PictureUDP{}
	if !req.Off {
		if pc, from := c.listenPictures(); pc != nil {
			gen, params, err := c.sec.NewPictureKeys()
			if err == nil {
				udp, err = transport.NewUDPSender(pc, from.AddrPort().Addr(), params)
			}
			answer.Generation = gen
			if err != nil {
				_ = pc.Close()
				return
			}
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
	if c.sec == nil || !ok1 || !ok2 || !tailnet.PictureNet(from.AddrPort().Addr()) {
		return nil, nil
	}
	pc, err := c.srv.listenUDP(local.AddrPort())
	if err != nil {
		log.Printf("[snowremoted] no UDP for pictures on %s: %v", local.IP, err)
		return nil, nil
	}
	if _, ok := pc.LocalAddr().(*net.UDPAddr); !ok {
		_ = pc.Close()
		return nil, nil
	}
	return pc, from
}
