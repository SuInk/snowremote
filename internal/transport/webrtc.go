package transport

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/netip"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/pion/rtcp"
	"github.com/pion/rtp"
	"github.com/pion/transport/v5"
	"github.com/pion/webrtc/v4"

	"anyremote/internal/protocol"
)

const (
	chunkMagic       = "ARVC"
	chunkHeaderSize  = 12 // 4 magic + 4 frameSeq + 2 chunkIdx + 2 totalChunks
	maxChunkPayload  = 32 * 1024
	maxBufferedCands = 64
)

// noDirect (ANYREMOTE_NO_DIRECT=1) leaves WebRTC no network to work with: how it is away from home
// where only Tailscale gets through, for testing that on one machine or at home.
func noDirect() bool { return os.Getenv("ANYREMOTE_NO_DIRECT") != "" }

var (
	cgnatPrefix = netip.MustParsePrefix("100.64.0.0/10")
	proxyPrefix = netip.MustParsePrefix("198.18.0.0/15")
)

// isPhysicalICEInterface skips virtual VPN/tunnel, container, VM, and Apple-internal interfaces
// so ICE gathers only real routable interfaces and never double-tunnels over Tailscale/WireGuard/Clash.
func isPhysicalICEInterface(name string) bool {
	if noDirect() {
		return false
	}
	low := strings.ToLower(strings.TrimSpace(name))
	if low == "" {
		return false
	}
	for _, prefix := range []string{
		"utun", "tun", "tap", "tailscale", "wg", "wireguard", "wintun", "clash", "meta",
		"docker", "veth", "br-", "virbr", "vmnet", "vboxnet",
		"awdl", "llw", "anpi", "gif", "stf", "xhc",
	} {
		if strings.HasPrefix(low, prefix) {
			return false
		}
	}
	return true
}

// isLocalICEIP keeps physical LAN IPv4, carrier CGNAT IPv4 (needed locally on 4G/5G interfaces to
// bind UDPv4 sockets for STUN srflx gathering), public IPv4, and global unicast IPv6 (2000::/3),
// while rejecting proxy fake-IPs (198.18.0.0/15), link-local, and IPv6 ULA (including Tailscale fd7a::/48).
func isLocalICEIP(ip net.IP) bool {
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	addr = addr.Unmap()
	if addr.IsLoopback() {
		return true
	}
	if !addr.IsValid() || addr.IsUnspecified() || addr.IsMulticast() ||
		addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() {
		return false
	}
	if addr.Is4() {
		return !proxyPrefix.Contains(addr)
	}
	// IPv6: keep global unicast (e.g. 2408/2409/240e native carrier/broadband IPv6), skip ULA fc00::/7.
	return !addr.IsPrivate()
}

// isRemoteICEIP additionally rejects remote 100.64.0.0/10 host candidates so WebRTC never dials a
// Tailscale virtual IP or another carrier's internal CGNAT address directly (STUN srflx/prflx uses public IPs).
func isRemoteICEIP(ip net.IP) bool {
	if !isLocalICEIP(ip) {
		return false
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	addr = addr.Unmap()
	if addr.Is4() && cgnatPrefix.Contains(addr) {
		return false
	}
	return true
}

// OverNet, if set before the first connection, is put over the network ICE works with: for tests, to
// make it slow.
var OverNet func(transport.Net) transport.Net

// newAPI makes the WebRTC of one peer, on n.
func newAPI(n transport.Net) *webrtc.API {
	var se webrtc.SettingEngine
	if OverNet != nil {
		n = OverNet(n)
	}
	se.SetNet(n)
	// Dual-stack UDPv4 + native IPv6 UDP hole-punching; skip slow TCP candidate gathering.
	se.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeUDP4, webrtc.NetworkTypeUDP6})
	se.SetInterfaceFilter(isPhysicalICEInterface)
	se.SetIPFilter(isLocalICEIP)
	se.SetRemoteIPFilter(isRemoteICEIP)
	// Fast candidate nomination: 0ms for LAN/native-IPv6 host pairs, 40-60ms for STUN/prflx NAT punch.
	se.SetHostAcceptanceMinWait(0)
	se.SetSrflxAcceptanceMinWait(40 * time.Millisecond)
	se.SetPrflxAcceptanceMinWait(60 * time.Millisecond)
	se.SetRelayAcceptanceMinWait(250 * time.Millisecond)
	se.SetSTUNGatherTimeout(1500 * time.Millisecond)
	// 1.5s keepalive preserves strict mobile carrier NAT UDP pinholes; 4s disconnect flips fast to WS.
	se.SetICETimeouts(4*time.Second, 10*time.Second, 1500*time.Millisecond)
	return newWebRTCAPI(se)
}

const (
	mediaMime = "video/x-anyremote" // packets of our own, see media.go
	mediaPT   = 120
)

func newWebRTCAPI(se webrtc.SettingEngine) *webrtc.API {
	me := &webrtc.MediaEngine{}
	_ = me.RegisterCodec(webrtc.RTPCodecParameters{
		RTPCodecCapability: webrtc.RTPCodecCapability{MimeType: mediaMime, ClockRate: 90000},
		PayloadType:        mediaPT,
	}, webrtc.RTPCodecTypeVideo)
	return webrtc.NewAPI(webrtc.WithSettingEngine(se), webrtc.WithMediaEngine(me))
}

// Peer wraps a pion/webrtc PeerConnection for P2P low-latency video frames and input events.
type Peer struct {
	pc        *webrtc.PeerConnection
	mu        sync.RWMutex
	framesDC  *webrtc.DataChannel
	inputDC   *webrtc.DataChannel
	audioDC   *webrtc.DataChannel // the computer's sound: unordered, never resent (late sound is useless)
	connected atomic.Bool
	sendSeq   atomic.Uint32
	sealer    Sealer       // nil: DTLS only (a peer that doesn't seal)
	media     *mediaSender // pictures as RTP packets (nil: the other side is older)

	onFrame     func(protocol.VideoFrame)
	onInput     func(protocol.InputEvent)
	onCandidate func(protocol.WebRTCCandidatePayload)
	lastTried   atomic.Pointer[string] // what tried said last while it was still trying
	onState     func(connected bool)

	candMu          sync.Mutex
	trickleStarted  bool
	localCandQueue  []protocol.WebRTCCandidatePayload
	remoteReady     bool
	remoteCandQueue []protocol.WebRTCCandidatePayload

	punch   *punch // punch.go
	offered bool   // the offer was ours

	asmMu   sync.Mutex
	pending map[uint32]*frameAssembly
}

type frameAssembly struct {
	total     uint16
	received  uint16
	chunks    [][]byte
	createdAt time.Time
}

type PeerCallbacks struct {
	OnFrame     func(protocol.VideoFrame)
	OnInput     func(protocol.InputEvent)
	OnCandidate func(protocol.WebRTCCandidatePayload)
	OnState     func(connected bool)
	// HoldTrickle buffers gathered local ICE candidates until StartTrickle is called, so callers
	// never emit MsgWebRTCCandidate over a signaling WebSocket before MsgWebRTCOffer/Answer.
	HoldTrickle bool
	// MapPort asks the router to let everyone reach a socket of ours, when the usual ways take too
	// long; got is called with its public address, any number of times. The function it returns
	// gives it back, and is called when the peer closes. nil: the router isn't asked.
	MapPort func(local netip.AddrPort, got func(public netip.AddrPort)) (giveBack func())
	// OnReport is called when more is known about the direct way, and when it comes up or fails.
	OnReport func(DirectReport)
}

// Sealer seals data channel messages inside DTLS (securechan.Channel).
type Sealer interface {
	SealDatagram(data []byte) []byte
	OpenDatagram(sealed []byte) ([]byte, error)
}

// SetSealer makes the peer seal every message it sends and accept only sealed ones. Set it before
// the data channels open: on the offering side when the answer agrees, on the answering side at once.
func (p *Peer) SetSealer(s Sealer) {
	p.mu.Lock()
	p.sealer = s
	p.mu.Unlock()
}

// Sealed reports whether SetSealer was called.
func (p *Peer) Sealed() bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.sealer != nil
}

func (p *Peer) seal(msg []byte) []byte {
	p.mu.RLock()
	s := p.sealer
	p.mu.RUnlock()
	if s == nil {
		return msg
	}
	return s.SealDatagram(msg)
}

// open undoes seal; ok is false for a message that must be dropped.
func (p *Peer) open(msg []byte) ([]byte, bool) {
	p.mu.RLock()
	s := p.sealer
	p.mu.RUnlock()
	if s == nil {
		return msg, true
	}
	plain, err := s.OpenDatagram(msg)
	return plain, err == nil
}

func newPeerConfig(iceServers []protocol.ICEServer) webrtc.Configuration {
	cfg := webrtc.Configuration{}
	had := map[string]bool{} // the computer's and our own are mostly the same; each would be asked twice
	for _, s := range iceServers {
		var urls []string
		for _, u := range s.URLs {
			if !had[u] {
				had[u] = true
				urls = append(urls, u)
			}
		}
		if len(urls) == 0 {
			continue
		}
		srv := webrtc.ICEServer{URLs: urls}
		if s.Username != "" || s.Credential != "" {
			srv.Username = s.Username
			srv.Credential = s.Credential
		}
		cfg.ICEServers = append(cfg.ICEServers, srv)
	}
	return cfg
}

func newConnection(env peerEnv, iceServers []protocol.ICEServer, cb PeerCallbacks) (*webrtc.PeerConnection, *punch, error) {
	n, err := env.net()
	if err != nil {
		return nil, nil, err
	}
	pu := newPunch(env, n, iceServers, cb)
	pc, err := newAPI(pu.net).NewPeerConnection(newPeerConfig(iceServers))
	if err != nil {
		pu.cancel()
	}
	return pc, pu, err
}

// NewOfferPeer creates the client-side WebRTC PeerConnection, opens frames + input DataChannels, and creates an SDP offer.
func NewOfferPeer(iceServers []protocol.ICEServer, cb PeerCallbacks) (*Peer, protocol.WebRTCSDPPayload, error) {
	return newOfferPeer(realEnv, iceServers, cb)
}

func newOfferPeer(env peerEnv, iceServers []protocol.ICEServer, cb PeerCallbacks) (*Peer, protocol.WebRTCSDPPayload, error) {
	pc, pu, err := newConnection(env, iceServers, cb)
	if err != nil {
		return nil, protocol.WebRTCSDPPayload{}, err
	}
	p := &Peer{
		pc:             pc,
		punch:          pu,
		offered:        true,
		onFrame:        cb.OnFrame,
		onInput:        cb.OnInput,
		onCandidate:    cb.OnCandidate,
		onState:        cb.OnState,
		trickleStarted: !cb.HoldTrickle,
		pending:        make(map[uint32]*frameAssembly),
	}
	p.bindPeerEvents()
	p.receiveMedia()

	// The pictures' way to and from versions without media.go, and until media is up.
	// Ordered, reliable SCTP delivery for video frames: HEVC/H.264 P-frames depend strictly on the
	// preceding frame in order. Unordered or partially-reliable delivery reassembles 1-chunk P-frames
	// ahead of multi-chunk P-frames (or drops single chunks), corrupting reference frames and causing
	// periodic 400ms keyframe recovery freezes. Sender-side BufferedAmount backpressure bounds latency.
	framesDC, err := pc.CreateDataChannel("frames", nil)
	if err != nil {
		_ = pc.Close()
		return nil, protocol.WebRTCSDPPayload{}, err
	}
	p.attachFramesDC(framesDC)

	inputDC, err := pc.CreateDataChannel("input", nil)
	if err != nil {
		_ = pc.Close()
		return nil, protocol.WebRTCSDPPayload{}, err
	}
	p.attachInputDC(inputDC)

	orderedFalse := false
	noRetransmits := uint16(0)
	audioDC, err := pc.CreateDataChannel("audio", &webrtc.DataChannelInit{
		Ordered:        &orderedFalse,
		MaxRetransmits: &noRetransmits,
	})
	if err != nil {
		_ = pc.Close()
		return nil, protocol.WebRTCSDPPayload{}, err
	}
	p.attachAudioDC(audioDC)

	offer, err := pc.CreateOffer(nil)
	if err != nil {
		_ = pc.Close()
		return nil, protocol.WebRTCSDPPayload{}, err
	}
	if err := pc.SetLocalDescription(offer); err != nil {
		_ = pc.Close()
		return nil, protocol.WebRTCSDPPayload{}, err
	}

	if !cb.HoldTrickle {
		p.startPunch()
	}
	return p, protocol.WebRTCSDPPayload{
		SDP:  offer.SDP,
		Type: offer.Type.String(),
	}, nil
}

// NewAnswerPeer creates the host-side WebRTC PeerConnection from a client's SDP offer and returns an SDP answer.
func NewAnswerPeer(offerSDP protocol.WebRTCSDPPayload, iceServers []protocol.ICEServer, cb PeerCallbacks) (*Peer, protocol.WebRTCSDPPayload, error) {
	return newAnswerPeer(realEnv, offerSDP, iceServers, cb)
}

func newAnswerPeer(env peerEnv, offerSDP protocol.WebRTCSDPPayload, iceServers []protocol.ICEServer, cb PeerCallbacks) (*Peer, protocol.WebRTCSDPPayload, error) {
	pc, pu, err := newConnection(env, iceServers, cb)
	if err != nil {
		return nil, protocol.WebRTCSDPPayload{}, err
	}
	p := &Peer{
		pc:             pc,
		punch:          pu,
		onFrame:        cb.OnFrame,
		onInput:        cb.OnInput,
		onCandidate:    cb.OnCandidate,
		onState:        cb.OnState,
		trickleStarted: !cb.HoldTrickle,
		remoteReady:    true,
		pending:        make(map[uint32]*frameAssembly),
	}
	p.bindPeerEvents()

	pc.OnDataChannel(func(dc *webrtc.DataChannel) {
		switch dc.Label() {
		case "frames":
			p.attachFramesDC(dc)
		case "input":
			p.attachInputDC(dc)
		case "audio":
			p.attachAudioDC(dc)
		}
	})

	remoteDesc := webrtc.SessionDescription{
		Type: webrtc.SDPTypeOffer,
		SDP:  offerSDP.SDP,
	}
	if err := pc.SetRemoteDescription(remoteDesc); err != nil {
		_ = pc.Close()
		return nil, protocol.WebRTCSDPPayload{}, err
	}
	p.offerMedia()
	answer, err := pc.CreateAnswer(nil)
	if err != nil {
		_ = pc.Close()
		return nil, protocol.WebRTCSDPPayload{}, err
	}
	if err := pc.SetLocalDescription(answer); err != nil {
		_ = pc.Close()
		return nil, protocol.WebRTCSDPPayload{}, err
	}

	if !cb.HoldTrickle {
		p.startPunch()
	}
	return p, protocol.WebRTCSDPPayload{
		SDP:  answer.SDP,
		Type: answer.Type.String(),
	}, nil
}

// StartTrickle flushes any local ICE candidates gathered during SetLocalDescription and forwards
// subsequent candidates immediately. Call right after sending the SDP offer or answer.
func (p *Peer) StartTrickle() {
	p.candMu.Lock()
	if p.trickleStarted {
		p.candMu.Unlock()
		return
	}
	p.trickleStarted = true
	queued := p.localCandQueue
	p.localCandQueue = nil
	p.candMu.Unlock()

	if p.onCandidate != nil {
		for _, c := range queued {
			p.onCandidate(c)
		}
	}
	p.startPunch()
}

func (p *Peer) ApplyAnswer(ans protocol.WebRTCSDPPayload) error {
	if err := p.pc.SetRemoteDescription(webrtc.SessionDescription{
		Type: webrtc.SDPTypeAnswer,
		SDP:  ans.SDP,
	}); err != nil {
		return err
	}
	p.candMu.Lock()
	p.remoteReady = true
	queued := p.remoteCandQueue
	p.remoteCandQueue = nil
	p.candMu.Unlock()

	for _, cand := range queued {
		_ = p.pc.AddICECandidate(webrtc.ICECandidateInit{
			Candidate:     cand.Candidate,
			SDPMid:        cand.SDPMid,
			SDPMLineIndex: cand.SDPMLineIndex,
		})
	}
	return nil
}

func (p *Peer) AddCandidate(cand protocol.WebRTCCandidatePayload) error {
	if cand.Candidate == "" {
		p.help(cand)
		return nil
	}
	p.punch.noteRemote(cand.Candidate)
	p.candMu.Lock()
	if !p.remoteReady {
		if len(p.remoteCandQueue) < maxBufferedCands {
			p.remoteCandQueue = append(p.remoteCandQueue, cand)
		}
		p.candMu.Unlock()
		return nil
	}
	p.candMu.Unlock()

	return p.pc.AddICECandidate(webrtc.ICECandidateInit{
		Candidate:     cand.Candidate,
		SDPMid:        cand.SDPMid,
		SDPMLineIndex: cand.SDPMLineIndex,
	})
}

func (p *Peer) IsConnected() bool {
	return p.connected.Load()
}

// CheckPath asks the existing SCTP transport for traffic after a suspension.
// A one-byte message on the frames channel is shorter than any frame header,
// so even old receivers discard it. SCTP still acknowledges the packet. No
// input events or new signaling messages are needed.
func (p *Peer) CheckPath(wait time.Duration) bool {
	if !p.IsConnected() || !p.DTLSConnected() {
		return false
	}
	ice := p.pc.SCTP().Transport().ICETransport()
	p.mu.RLock()
	dc := p.framesDC
	p.mu.RUnlock()
	if ice == nil || dc == nil || dc.ReadyState() != webrtc.DataChannelStateOpen {
		return false
	}
	before, ok := ice.GetSelectedCandidatePairStats()
	if !ok || dc.Send(p.seal([]byte{0})) != nil {
		return false
	}
	end := time.NewTimer(wait)
	defer end.Stop()
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-end.C:
			return false
		case <-tick.C:
			if !p.IsConnected() {
				return false
			}
			if next, ok := ice.GetSelectedCandidatePairStats(); ok && next.PacketsReceived > before.PacketsReceived {
				return true
			}
		}
	}
}

// DTLSConnected reports the actual peer transport state, including peer
// certificate verification against the fingerprint in the authenticated SDP.
func (p *Peer) DTLSConnected() bool {
	sctp := p.pc.SCTP()
	return sctp != nil && sctp.Transport() != nil && sctp.Transport().State() == webrtc.DTLSTransportStateConnected
}

// Ask and Look measure the way the pictures take over the direct connection, see look.go.
func (p *Peer) Ask() {
	if m := p.sender(); m != nil {
		m.askNow()
	}
}

func (p *Peer) Look() Look {
	if m := p.sender(); m != nil {
		return m.look(time.Now())
	}
	return Look{}
}

func (p *Peer) sender() *mediaSender {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.media
}

// TakesFrames says whether a picture given to TrySendVideoFrame now would go.
func (p *Peer) TakesFrames() bool {
	if !p.IsConnected() {
		return false
	}
	p.mu.RLock()
	dc, media := p.framesDC, p.media
	p.mu.RUnlock()
	return media != nil && media.live() || dc != nil && dc.ReadyState() == webrtc.DataChannelStateOpen
}

func (p *Peer) BufferedFramesBytes() uint64 {
	p.mu.RLock()
	dc, media := p.framesDC, p.media
	p.mu.RUnlock()
	if media != nil && media.live() {
		return uint64(media.buffered())
	}
	if dc == nil {
		return 0
	}
	return dc.BufferedAmount()
}

// TakeLoss is how many packets were lost, of how many settled, since it was last asked; none of
// none on the data channel, which doesn't tell.
func (p *Peer) TakeLoss() (lost, of int) {
	p.mu.RLock()
	media := p.media
	p.mu.RUnlock()
	if media == nil {
		return 0, 0
	}
	return media.takeLoss()
}

// RemoteIP is the other side's address on the path in use; "" while there is none.
func (p *Peer) RemoteIP() string {
	sctp := p.pc.SCTP()
	if !p.IsConnected() || sctp == nil || sctp.Transport() == nil {
		return ""
	}
	pair, err := sctp.Transport().ICETransport().GetSelectedCandidatePair()
	if err != nil || pair == nil || pair.Remote == nil {
		return ""
	}
	pu := p.punch
	pu.mu.Lock()
	defer pu.mu.Unlock()
	if pu.relayed.IsValid() && pair.Remote.Address == pu.relayed.Addr().String() && pair.Remote.Port == pu.relayed.Port() {
		return pu.relayTo.Addr().String()
	}
	return pair.Remote.Address
}

// ErrFrameSkipped: the channel is still busy with earlier frames, so this one wasn't sent.
var ErrFrameSkipped = errors.New("frame skipped: channel busy")

func (p *Peer) SendVideoFrame(vf protocol.VideoFrame) error {
	err := p.TrySendVideoFrame(vf)
	if err == ErrFrameSkipped {
		return nil
	}
	return err
}

// TrySendVideoFrame sends a frame, or returns ErrFrameSkipped when the channel is still busy.
func (p *Peer) TrySendVideoFrame(vf protocol.VideoFrame) error {
	p.mu.RLock()
	dc, media := p.framesDC, p.media
	p.mu.RUnlock()
	if media != nil && media.live() {
		return media.send(vf.WindowID, protocol.EncodeVideoFrame(vf), mediaIsKey(vf))
	}
	if dc == nil || dc.ReadyState() != webrtc.DataChannelStateOpen {
		return errors.New("webrtc frames channel not open")
	}
	// Skip a frame while the last one is still queued so video bursts never build a deep SCTP
	// backlog ahead of interactive mouse/keyboard messages sharing the PeerConnection.
	limit := uint64(160 * 1024)
	if protocol.IsVideo(vf.Codec) {
		limit = 512 * 1024
	}
	if dc.BufferedAmount() > limit {
		return ErrFrameSkipped
	}

	raw := protocol.EncodeVideoFrame(vf)
	seq := p.sendSeq.Add(1)
	total := (len(raw) + maxChunkPayload - 1) / maxChunkPayload
	if total == 0 {
		total = 1
	}

	for i := 0; i < total; i++ {
		start := i * maxChunkPayload
		end := start + maxChunkPayload
		if end > len(raw) {
			end = len(raw)
		}
		part := raw[start:end]
		pkt := make([]byte, chunkHeaderSize+len(part))
		copy(pkt[0:4], chunkMagic)
		binary.BigEndian.PutUint32(pkt[4:8], seq)
		binary.BigEndian.PutUint16(pkt[8:10], uint16(i))
		binary.BigEndian.PutUint16(pkt[10:12], uint16(total))
		copy(pkt[chunkHeaderSize:], part)
		if err := dc.Send(p.seal(pkt)); err != nil {
			return err
		}
	}
	return nil
}

// ErrNoAudioChannel: the peer is older and opened no audio channel; send the sound another way.
var ErrNoAudioChannel = errors.New("webrtc audio channel not open")

// SendAudio sends one sound packet (a CodecAAC frame) on the audio channel. A packet is dropped
// rather than queued behind others: sound that arrives late is only a delay.
func (p *Peer) SendAudio(vf protocol.VideoFrame) error {
	p.mu.RLock()
	dc := p.audioDC
	p.mu.RUnlock()
	if dc == nil || dc.ReadyState() != webrtc.DataChannelStateOpen {
		return ErrNoAudioChannel
	}
	if dc.BufferedAmount() > 32*1024 {
		return nil // ~0.5 s of sound already waiting: skip this packet
	}
	return dc.Send(p.seal(protocol.EncodeVideoFrame(vf)))
}

// HasAudioChannel says whether the audio channel is open.
func (p *Peer) HasAudioChannel() bool {
	p.mu.RLock()
	dc := p.audioDC
	p.mu.RUnlock()
	return dc != nil && dc.ReadyState() == webrtc.DataChannelStateOpen
}

func (p *Peer) attachAudioDC(dc *webrtc.DataChannel) {
	dc.OnOpen(func() {
		p.mu.Lock()
		p.audioDC = dc
		p.mu.Unlock()
	})
	dc.OnMessage(func(msg webrtc.DataChannelMessage) {
		if p.onFrame == nil {
			return
		}
		data, ok := p.open(msg.Data)
		if !ok {
			return
		}
		if vf, err := protocol.DecodeVideoFrame(data); err == nil && protocol.IsAudio(vf.Codec) {
			p.onFrame(vf)
		}
	})
}

func (p *Peer) SendInput(ev protocol.InputEvent) error {
	p.mu.RLock()
	dc := p.inputDC
	p.mu.RUnlock()
	if dc == nil || dc.ReadyState() != webrtc.DataChannelStateOpen {
		return errors.New("webrtc input channel not open")
	}
	raw, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	return dc.Send(p.seal(raw))
}

func (p *Peer) Close() error {
	p.connected.Store(false)
	p.punch.close()
	p.mu.RLock()
	media := p.media
	p.mu.RUnlock()
	if media != nil {
		media.close()
	}
	if p.pc != nil {
		return p.pc.Close()
	}
	return nil
}

// receiveMedia offers to take the pictures as RTP packets, and reports on those that come.
func (p *Peer) receiveMedia() {
	if _, err := p.pc.AddTransceiverFromKind(webrtc.RTPCodecTypeVideo, webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly}); err != nil {
		return
	}
	p.pc.OnTrack(func(t *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		frames := showFrames(p.onFrame)
		defer close(frames)
		ssrc := uint32(t.SSRC())
		in := newMediaReceiver(func(r []byte) {
			sealed := p.seal(r)
			data := binary.BigEndian.AppendUint16(make([]byte, 0, len(sealed)+5), uint16(len(sealed)))
			data = append(data, sealed...)
			for len(data)%4 != 0 {
				data = append(data, 0)
			}
			_ = p.pc.WriteRTCP([]rtcp.Packet{&rtcp.ApplicationDefined{SSRC: ssrc, Name: "ARVR", Data: data}})
		}, func(raw []byte) { frames <- raw })
		for {
			pkt, _, err := t.ReadRTP()
			if err != nil {
				return
			}
			if b, ok := p.open(pkt.Payload); ok {
				in.onPacket(b)
			}
		}
	})
}

// showFrames gives pictures to onFrame on a goroutine of its own, until the channel is closed:
// showing one mustn't keep packets waiting.
func showFrames(onFrame func(protocol.VideoFrame)) chan<- []byte {
	frames := make(chan []byte, 256)
	go func() {
		for raw := range frames {
			if vf, err := protocol.DecodeVideoFrame(raw); err == nil && onFrame != nil {
				onFrame(vf)
			}
		}
	}()
	return frames
}

// offerMedia sends the pictures as RTP packets if the other side offered to take them. The data
// channel carries them until it answers a probe.
func (p *Peer) offerMedia() {
	var tr *webrtc.RTPTransceiver
	for _, t := range p.pc.GetTransceivers() {
		if t.Kind() == webrtc.RTPCodecTypeVideo {
			tr = t
		}
	}
	if tr == nil {
		return
	}
	track, err := webrtc.NewTrackLocalStaticRTP(webrtc.RTPCodecCapability{MimeType: mediaMime, ClockRate: 90000}, "picture", "anyremote")
	if err != nil {
		return
	}
	sender, err := p.pc.AddTrack(track)
	if err != nil {
		return
	}
	var seq uint16 // only the media sender's goroutine writes
	media := newMediaSender(func(plain []byte) {
		seq++
		_ = track.WriteRTP(&rtp.Packet{Header: rtp.Header{Version: 2, SequenceNumber: seq}, Payload: p.seal(plain)})
	})
	p.mu.Lock()
	p.media = media
	p.mu.Unlock()
	go func() {
		for {
			pkts, _, err := sender.ReadRTCP()
			if err != nil {
				return
			}
			for _, pkt := range pkts {
				app, ok := pkt.(*rtcp.ApplicationDefined)
				if !ok || app.Name != "ARVR" || len(app.Data) < 2 {
					continue
				}
				n := int(binary.BigEndian.Uint16(app.Data))
				if len(app.Data) < 2+n {
					continue
				}
				if r, ok := p.open(app.Data[2 : 2+n]); ok {
					media.onReport(r)
				}
			}
		}
	}()
}

// emit gives the other end a candidate, or keeps it until StartTrickle.
func (p *Peer) emit(payload protocol.WebRTCCandidatePayload) {
	if p.onCandidate == nil {
		return
	}
	p.candMu.Lock()
	if !p.trickleStarted {
		if len(p.localCandQueue) < maxBufferedCands {
			p.localCandQueue = append(p.localCandQueue, payload)
		}
		p.candMu.Unlock()
		return
	}
	p.candMu.Unlock()
	p.onCandidate(payload)
}

func (p *Peer) bindPeerEvents() {
	p.pc.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c == nil {
			return
		}
		p.punch.noteLocal(c)
		init := c.ToJSON()
		p.emit(protocol.WebRTCCandidatePayload{
			Candidate:     init.Candidate,
			SDPMid:        init.SDPMid,
			SDPMLineIndex: init.SDPMLineIndex,
		})
	})

	p.pc.OnConnectionStateChange(func(st webrtc.PeerConnectionState) {
		isConn := st == webrtc.PeerConnectionStateConnected
		prev := p.connected.Swap(isConn)
		if prev != isConn && p.onState != nil {
			p.onState(isConn)
		}
		if prev != isConn {
			p.report()
		}
		switch st {
		case webrtc.PeerConnectionStateConnecting:
			// Looked at while it tries: ICE forgets the addresses as it gives up.
			time.AfterFunc(triedAfter, func() {
				if t := p.tried(); !p.connected.Load() {
					p.lastTried.Store(&t)
				}
			})
		case webrtc.PeerConnectionStateFailed:
			t := p.lastTried.Load()
			if t == nil {
				now := p.tried()
				t = &now
			}
			log.Printf("[webrtc] no direct way: %s; %s", *t, p.punch.networks())
			p.reportNow(true)
		}
	})
}

const triedAfter = 5 * time.Second // ICE gives up after 14, see SetICETimeouts

// tried counts the ways that were tried, by the kinds of address at both ends: no addresses.
func (p *Peer) tried() string {
	type kinds struct{ local, remote string }
	cands, pairs, answered := map[string]string{}, map[kinds]int{}, 0
	stats := p.pc.GetStats()
	kind := func(c webrtc.ICECandidateStats) string {
		if strings.Contains(c.IP, ":") {
			return c.CandidateType.String() + "6"
		}
		return c.CandidateType.String() + "4"
	}
	for _, s := range stats {
		if c, ok := s.(webrtc.ICECandidateStats); ok {
			cands[c.ID] = kind(c)
		}
	}
	for _, s := range stats {
		if c, ok := s.(webrtc.ICECandidatePairStats); ok {
			pairs[kinds{cands[c.LocalCandidateID], cands[c.RemoteCandidateID]}]++
			if c.ResponsesReceived > 0 || c.RequestsReceived > 0 {
				answered++
			}
		}
	}
	return fmt.Sprintf("%d addresses, pairs %v, %d heard", len(cands), pairs, answered)
}

func (p *Peer) attachFramesDC(dc *webrtc.DataChannel) {
	dc.OnOpen(func() {
		p.mu.Lock()
		p.framesDC = dc
		p.mu.Unlock()
	})
	dc.OnMessage(func(msg webrtc.DataChannelMessage) {
		data, ok := p.open(msg.Data)
		if !ok {
			return
		}
		msg.Data = data
		if p.onFrame == nil || len(msg.Data) < chunkHeaderSize || string(msg.Data[0:4]) != chunkMagic {
			return
		}
		seq := binary.BigEndian.Uint32(msg.Data[4:8])
		idx := binary.BigEndian.Uint16(msg.Data[8:10])
		total := binary.BigEndian.Uint16(msg.Data[10:12])
		if total == 0 || idx >= total {
			return
		}
		payload := msg.Data[chunkHeaderSize:]

		if total == 1 {
			if vf, err := protocol.DecodeVideoFrame(payload); err == nil {
				p.onFrame(vf)
			}
			return
		}

		var complete []byte
		now := time.Now()

		p.asmMu.Lock()
		// Allow up to 1.8s chunk assembly window for high-RTT / 4G / intercontinental links (bounded to 8 pending frames)
		for k, v := range p.pending {
			if now.Sub(v.createdAt) > 1800*time.Millisecond || (seq > k && seq-k > 8) {
				delete(p.pending, k)
			}
		}
		asm, ok := p.pending[seq]
		if !ok {
			asm = &frameAssembly{
				total:     total,
				chunks:    make([][]byte, int(total)),
				createdAt: now,
			}
			p.pending[seq] = asm
		}
		if asm.total == total && asm.chunks[idx] == nil {
			cp := make([]byte, len(payload))
			copy(cp, payload)
			asm.chunks[idx] = cp
			asm.received++
			if asm.received == asm.total {
				var sz int
				for _, c := range asm.chunks {
					sz += len(c)
				}
				complete = make([]byte, 0, sz)
				for _, c := range asm.chunks {
					complete = append(complete, c...)
				}
				delete(p.pending, seq)
			}
		}
		p.asmMu.Unlock()

		if complete != nil {
			if vf, err := protocol.DecodeVideoFrame(complete); err == nil {
				p.onFrame(vf)
			}
		}
	})
}

func (p *Peer) attachInputDC(dc *webrtc.DataChannel) {
	dc.OnOpen(func() {
		p.mu.Lock()
		p.inputDC = dc
		p.mu.Unlock()
	})
	dc.OnMessage(func(msg webrtc.DataChannelMessage) {
		if p.onInput == nil {
			return
		}
		data, ok := p.open(msg.Data)
		if !ok {
			return
		}
		var ev protocol.InputEvent
		if json.Unmarshal(data, &ev) == nil {
			p.onInput(ev)
		}
	})
}
