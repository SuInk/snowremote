package clientconn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"net/url"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"anyremote/internal/auth"
	"anyremote/internal/clipimage"
	"anyremote/internal/portfwd"
	"anyremote/internal/protocol"
	"anyremote/internal/securechan"
	"anyremote/internal/tailnet"
	"anyremote/internal/transport"

	"anyremote/internal/devicechain"
	"anyremote/internal/devicegroup"
	"anyremote/internal/wgnet"
)

var ErrPINRequired = errors.New("pairing PIN required by host")

// ErrSelfConnect means the endpoint is this device's own host: a device cannot connect to and control itself.
var ErrSelfConnect = errors.New("不能连接并控制本机自己")

// ErrHostDisconnected ends automatic retries, including when the host refused a resume.
var ErrHostDisconnected = errors.New("对方电脑已断开连接")

const (
	clientHandshakeTimeout = 15 * time.Second
	clientReadTimeout      = 8 * time.Second
	clientWriteTimeout     = 8 * time.Second
	clientPingInterval     = 2500 * time.Millisecond
	// quietWordEvery is, with RTTOnAsk, every how many pings a word goes with one: the computer goes by
	// what it reads and ends a connection silent for 28 seconds (wsReadTimeout in internal/host).
	quietWordEvery = 4
)

type Callbacks struct {
	OnSnapshot       func(protocol.StateSnapshot)
	OnVideoFrame     func(protocol.VideoFrame)
	OnAudio          func(protocol.VideoFrame) // the computer's sound: CodecAAC packets (StartAudio)
	OnPopup          func(protocol.WindowPopupNotice)
	OnThumbnail      func(protocol.WindowThumbnail)
	OnAppIcon        func(protocol.AppIcon)
	OnAppList        func(protocol.AppList)
	OnSystemStats    func(protocol.SystemStats)
	OnTextFocus      func(protocol.TextFocus)
	OnPointerShape   func(protocol.PointerShape) // set: streams ask for the pointer's looks
	OnArranging      func(protocol.Arranging)
	OnWindowGone     func(protocol.WindowGone)
	OnStreamStats    func(protocol.StreamStats)
	OnFileProgress   func(uploadID string, sent, total int64)
	OnClipboard      func(text string, chat bool)
	OnClipboardImage func(pngData []byte)
	OnFileOffer      func(protocol.FileOffer) // the computer sends a file: DownloadFile its Path, then AnswerOffer
	OnRTT            func(rttMs int64)
	OnBeat           func() // every 2.5 seconds while connected
	OnTermExit       func(protocol.TermExitNotice)
	OnUnlockResult   func(protocol.UnlockHostResult)
	OnError          func(code, message string)
	OnRTCState       func(connected bool)
	OnDirect         func(transport.DirectReport) // how the direct way goes, and the networks at both ends
	OnDisconnect     func(err error)
}

// Client manages a weak-network-hardened session to a remote snowremoted Host:
// - Automatic WebRTC P2P upgrade + instant 0ms fallback to WebSocket if UDP stalls
// - FrameAck pacing feedback for zero TCP bufferbloat & Host Adaptive Bitrate (ABR)
// - Priority input delivery with high-RTT mouse/scroll coalescing
type Client struct {
	images   *ClipboardImages
	wire     *heardConn
	heard    atomic.Int64 // when the computer last sent something, by the clock on the wall (CheckAlive)
	answered atomic.Int64 // when the newest ping it has answered was sent, in milliseconds

	endpoint       string
	ws             *websocket.Conn
	writeMu        sync.Mutex
	streamControls chan protocol.Envelope
	sec            *securechan.Channel // device-to-device TLS, including the hello
	closed         chan struct{}
	closeOnce      sync.Once
	owner          atomic.Pointer[Callbacks]
	peerID         string
	latest         atomic.Pointer[protocol.StateSnapshot]
	iceServers     []protocol.ICEServer // the host's gateway's first (with TURN credentials), then ours
	rttMs          atomic.Int64
	latency        latencyStats
	rttOnAsk       bool         // ConnectOptions.RTTOnAsk
	pictureAt      atomic.Int64 // when the computer last told the numbers of a picture being watched
	measuring      atomic.Bool

	unlockKeyMu      sync.RWMutex
	hostUnlockKeyB64 string
	// Unlock escrow (auth/unlock_escrow.go): the computer keeps the password, this device the key.
	store       *auth.Store
	host        protocol.HostInfo // ID, name and whether it keeps passwords (UnlockEscrow)
	keepPending *keepRequest      // a password sent with Keep, until its result comes back

	rtcChecking atomic.Bool // coalesce foreground and network-change checks

	rtcMu     sync.Mutex
	rtc       *transport.Peer
	rtcAt     time.Time     // when the current peer was offered
	rtcUp     bool          // it has connected at some point
	rtcRetry  time.Duration // how long a peer that hasn't connected gets before the next try
	rtcAnew   bool          // make a new one whatever the current one says (RestartDirect)
	rtcKick   chan struct{} // wakes the supervisor: the direct path just dropped
	ports     *portfwd.Mux  // TCP connections carried to ports on the computer
	fileMu    sync.Mutex
	fileWait  map[string]chan protocol.FileResult // uploads waiting for the computer's answer
	reqWait   map[string]chan protocol.Envelope   // requests (files.go) waiting for their answer, by RequestID
	reqSeq    atomic.Uint64
	powerWait map[string]chan protocol.PowerResult      // power requests waiting, by action
	voiceWait map[string]chan protocol.AgentVoiceResult // things said to agents waiting for their answer, by ID

	forceTCP atomic.Bool
	lanInput bool // Keep gestures on the same control connection while WebRTC changes paths.
	// viaTailnet: the signaling WebSocket went through the in-process Tailscale/WireGuard node.
	// WebRTC still upgrades media to direct physical OS UDP (excluding tunnel/CGNAT virtual IPs) so
	// native IPv6 / domestic STUN can bypass DERP relays and user-space TCP head-of-line blocking.
	viaTailnet  bool
	offeredFrom atomic.Pointer[[]string] // FileOffer.Tailnet of the last offer
	hostKey     string                   // the key the computer proved to have
	ownTailnet  atomic.Bool              // SameAccount found it on this device's Tailscale account
	dialUDP     func(ctx context.Context, addr netip.AddrPort, viaNode bool) (net.Conn, error)
	udpMu       sync.Mutex
	udp         *transport.UDPReceiver // pictures over UDP on the tailnet or the local network (pictures.go)
	recv        received               // the pictures that came, for the numbers
	shownMu     sync.Mutex
	shownUs     map[uint32]uint64 // when the newest video picture of each window was sent
	streamCodec    atomic.Value      // string: "h264" or ""
	noBoost        atomic.Bool       // the computer shouldn't send more than usual (SetBoost)
	lockResolution atomic.Bool       // keep resolution fixed and drop FPS first on congestion (SetLockResolution)
	privacy        atomic.Bool       // whole displays: cover the computer's screens (SetPrivacy)
	fitExact    atomic.Bool       // displayFit is the very size, not a shape (SetDisplaySize)
	displayFit  atomic.Uint64     // the screen whole displays are shaped to: width<<32 | height, points

	interactivePrivacy atomic.Bool // handles local dismissal notices

	// Smart Input Coalescer State
	inputMu       sync.Mutex
	inputWake     chan struct{}
	urgentInputs  []protocol.InputEvent
	typist        *typist // numbers keys and text; nil when the computer doesn't answer for them
	pendingMove   *protocol.InputEvent
	pendingScroll *protocol.InputEvent

	termMu    sync.RWMutex
	termSinks map[string]func([]byte)
}

// ClipboardImages belongs to the controller, across authenticated reconnects.
type ClipboardImages struct {
	Incoming clipimage.Receiver
	Outgoing clipimage.Sender
}

type ConnectOptions struct {
	ClipboardImages *ClipboardImages
	RetainedOnly    bool
	Sessions        *Sessions
	Endpoint        string
	PIN             string
	Store           *auth.Store
	ICEServers      []string
	ForceTCP        bool
	Platform        string // optional override for HelloRequest.Platform; defaults to runtime.GOOS
	Callbacks       Callbacks
	// ExpectedHostID, when set, is the host this connection must reach; the handshake fails if the
	// other end proves a different identity.
	ExpectedHostID string
	// AskApproval (with no PIN) asks a computer that doesn't trust this device yet to have its person
	// allow it instead of wanting a code. A computer that can't answers ErrPINRequired as before.
	AskApproval bool
	// UserInitiated also covers a manual dial for which approval isn't requested on this route.
	UserInitiated bool
	// OnApproval is told the six digits to show while the computer's person decides (the computer
	// shows the same ones), and which computer it is. Called from the connecting goroutine.
	OnApproval func(code string, host protocol.HostInfo)
	// Context, when set, ends the handshake as it ends, also while the computer's person decides.
	Context context.Context
	// Prepared is the single-use transport selected by RaceTransport. Connect owns it.
	Prepared *Prepared
	// PreDialedConn, when set, is an already-established TCP socket to Endpoint (e.g. from
	// RaceEndpoints), consumed once on the initial attempt to avoid a second TCP handshake RTT.
	PreDialedConn       net.Conn
	PreDialedViaTailnet bool
	// Peek: a short connection for a screen still only (protocol.Hello.Peek).
	Peek bool
	// DialUDP replaces tailnet.DialUDP, for tests with a network of their own.
	DialUDP func(ctx context.Context, addr netip.AddrPort, viaNode bool) (net.Conn, error)
	// RTTOnAsk times the way to the computer only after connecting, when asked to (MeasureRTT) and,
	// with every ping, while a picture is watched: for phones, which pay for what they send. Next to a
	// picture it costs nothing, and the picture's numbers need it. The pings that notice a lost
	// connection go on, as small as they get.
	RTTOnAsk bool
	// QueueStreamControls lets a mobile UI post one-way stream commands without
	// waiting for a slow network writer. Errors surface through OnDisconnect.
	QueueStreamControls bool
	// DialTimeout overrides clientHandshakeTimeout for the TCP/WebSocket dial when > 0.
	DialTimeout time.Duration
	// TCPTimeout, when > 0, is how long the computer may take to answer at all; what follows keeps
	// DialTimeout (Patience).
	TCPTimeout time.Duration
}

// ErrPairingDenied means the person at the computer refused this device, or didn't answer in time.
type ErrPairingDenied struct {
	Code   string
	Reason string
}

func (e *ErrPairingDenied) Error() string { return e.Reason }

// ErrAuthFailed means authentication or account authorization was rejected by the host.
type ErrAuthFailed struct {
	Code    string
	Message string
}

func (e *ErrAuthFailed) Error() string { return e.Message }

func errorFromPayload(e protocol.ErrorPayload) error {
	switch e.Code {
	case protocol.ErrCodeSelfConnect:
		return ErrSelfConnect
	case protocol.ErrCodeHostDisconnected:
		return ErrHostDisconnected
	case protocol.ErrCodeGroupSyncPending:
		return ErrGroupSyncPending
	case protocol.ErrCodePairingDenied:
		return &ErrPairingDenied{Code: e.Reason, Reason: e.Message}
	case protocol.ErrCodeAuthFailed:
		return &ErrAuthFailed{Code: e.Reason, Message: e.Message}
	default:
		return errors.New(e.Message)
	}
}

// ErrGroupSyncPending means the host has yet to restore its old approvals.
var ErrGroupSyncPending = errors.New("电脑正在恢复设备授权，请稍后重试")

// ErrHandshakeSealed reports failure to authenticate the pairing exchange.
var ErrHandshakeSealed = errors.New("pairing code is wrong, or the connection was tampered with")

func normalizeClientWSURL(raw string) (canonicalEP, wsURL string) {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "http://") {
		s = "ws://" + strings.TrimPrefix(s, "http://")
	} else if strings.HasPrefix(s, "https://") {
		s = "wss://" + strings.TrimPrefix(s, "https://")
	} else if !strings.HasPrefix(s, "ws://") && !strings.HasPrefix(s, "wss://") {
		s = "ws://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return raw, s
	}
	if !strings.Contains(u.Host, ":") && u.Scheme == "ws" {
		u.Host = fmt.Sprintf("%s:%d", u.Host, protocol.DefaultPort)
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = "/ws"
	}
	return strings.TrimSpace(raw), u.String()
}

// chainWanted is connect's answer when the computer asked for a code but holds an older account chain
// than this device: connecting again with the records it lacks may let this device in without one.
type chainWanted struct {
	seq  uint64
	host protocol.HostInfo
}

func (e *chainWanted) Error() string { return ErrPINRequired.Error() }

// readApprovalCode takes the computer's part of the approval code, checks it is the one it committed to
// before it knew this device's, and returns the code to show.
func readApprovalCode(sec *securechan.Channel, commit, own string) (string, error) {
	raw, err := sec.ReadHandshake()
	if err != nil {
		return "", err
	}
	var env protocol.Envelope
	if json.Unmarshal(raw, &env) != nil {
		return "", errors.New("invalid approval code message")
	}
	if env.Type == protocol.MsgError {
		var e protocol.ErrorPayload
		_ = json.Unmarshal(env.Payload, &e)
		return "", errorFromPayload(e)
	}
	var hc protocol.HelloCode
	if env.Type != protocol.MsgHelloCode || json.Unmarshal(env.Payload, &hc) != nil {
		return "", errors.New("unexpected approval code message")
	}
	if err := sec.CheckCodeCommit(commit, hc.Nonce); err != nil {
		return "", &ErrPairingDenied{Code: protocol.DenyReasonVerifyFailed, Reason: "连接安全校验未通过，请确认两端已更新到最新版本后重试"}
	}
	return sec.ApprovalCode(own, hc.Nonce)
}

func Connect(opts ConnectOptions) (*Client, protocol.StateSnapshot, error) {
	pre := opts.Prepared
	if opts.PreDialedConn != nil {
		if pre == nil {
			pre = &Prepared{endpoint: strings.TrimSpace(opts.Endpoint), tcp: opts.PreDialedConn, via: opts.PreDialedViaTailnet}
		} else {
			_ = opts.PreDialedConn.Close()
		}
	}
	defer pre.Close()
	opts.Prepared, opts.PreDialedConn = nil, nil
	if opts.Context != nil && opts.Context.Err() != nil {
		return nil, protocol.StateSnapshot{}, opts.Context.Err()
	}
	if c, s := opts.Sessions.take(opts); c != nil {
		return c, s, nil
	}
	if opts.RetainedOnly {
		return nil, protocol.StateSnapshot{}, ErrHostDisconnected
	}
	cli, snap, err := connect(opts, nil, pre)
	var cw *chainWanted
	if !errors.As(err, &cw) {
		return cli, snap, err
	}
	tail := opts.Store.AccountChainTail(cw.seq)
	if len(tail) == 0 || len(tail) > protocol.MaxChainTail {
		return nil, protocol.StateSnapshot{Host: cw.host}, ErrPINRequired
	}
	cli, snap, err = connect(opts, tail, nil)
	if errors.As(err, &cw) {
		err = ErrPINRequired
	}
	return cli, snap, err
}

// connect makes one connection; tail is the account chain records the computer asked for, if any.
func connect(opts ConnectOptions, tail []devicechain.Record, pre *Prepared) (*Client, protocol.StateSnapshot, error) {
	ep, wsURL := normalizeClientWSURL(opts.Endpoint)
	if target := devicegroup.Target(ep); target != "" {
		if opts.ExpectedHostID != "" && opts.ExpectedHostID != target {
			return nil, protocol.StateSnapshot{}, securechan.ErrHostIDMismatch
		}
		opts.ExpectedHostID = target
	}
	if pre == nil {
		pre = &Prepared{endpoint: ep}
	} else if pre.endpoint != ep {
		return nil, protocol.StateSnapshot{}, securechan.ErrHostIDMismatch
	}
	ctx := opts.Context
	if ctx == nil {
		ctx = context.Background()
	}
	if err := pre.open(ctx, opts.Store, opts.DialTimeout, opts.TCPTimeout); err != nil {
		return nil, protocol.StateSnapshot{}, err
	}
	ws, heard := pre.ws, pre.heard
	pre.ws = nil // now owned by the handshake, then by Client
	id := opts.Store.Identity()
	if opts.Context != nil {
		defer context.AfterFunc(opts.Context, func() { _ = ws.Close() })()
	}

	_ = ws.SetReadDeadline(time.Now().Add(clientHandshakeTimeout))
	sec := pre.sec
	if sec == nil {
		var err error
		sec, err = securechan.Client(ws, opts.Store, strings.TrimSpace(opts.ExpectedHostID), clientWriteTimeout)
		if err != nil {
			_ = ws.Close()
			return nil, protocol.StateSnapshot{}, err
		}
	} else if pre.store != opts.Store || sec.PeerID != opts.ExpectedHostID || !opts.Store.HostKeyMatches(sec.PeerID, sec.PeerKey) {
		_ = ws.Close()
		return nil, protocol.StateSnapshot{}, securechan.ErrHostIDMismatch
	}
	chainSeq, chainHead := opts.Store.AccountChainHead()
	intent := protocol.ConnectAuto
	if (opts.UserInitiated || opts.AskApproval) && !opts.Peek {
		intent = protocol.ConnectManual
	}
	plat := opts.Platform
	if plat == "" {
		plat = runtime.GOOS
	}
	helloEnv, _ := protocol.NewEnvelope(protocol.MsgHello, "init-1", protocol.HelloRequest{
		DeviceID:    id.DeviceID,
		DeviceName:  id.DeviceName,
		PublicKey:   id.PublicKeyBase64(),
		Version:     protocol.ProtocolVersion,
		Platform:    plat,
		ChainSeq:    chainSeq,
		ChainHead:   chainHead,
		ChainTail:   tail,
		AskApproval: opts.AskApproval && strings.TrimSpace(opts.PIN) == "",
		Intent:      intent,
		Peek:        opts.Peek,
		CodeVersion: protocol.ApprovalCodeVersion,
	})
	if err := writeJSONEnvelope(sec, helloEnv); err != nil {
		_ = ws.Close()
		return nil, protocol.StateSnapshot{}, err
	}

	_ = ws.SetReadDeadline(time.Now().Add(clientHandshakeTimeout))
	rawChal, err := sec.ReadHandshake()
	if err != nil {
		_ = ws.Close()
		return nil, protocol.StateSnapshot{}, err
	}
	var chalEnv protocol.Envelope
	if json.Unmarshal(rawChal, &chalEnv) != nil {
		_ = ws.Close()
		return nil, protocol.StateSnapshot{}, errors.New("unexpected handshake response from host")
	}
	if chalEnv.Type == protocol.MsgError {
		var epErr protocol.ErrorPayload
		_ = json.Unmarshal(chalEnv.Payload, &epErr)
		_ = ws.Close()
		if epErr.Code == protocol.ErrCodeSelfConnect || epErr.Code == protocol.ErrCodeHostDisconnected || epErr.Code == protocol.ErrCodeGroupSyncPending {
			return nil, protocol.StateSnapshot{}, errorFromPayload(epErr)
		}
		if refusedByAnother(opts.Context, wsURL, strings.TrimSpace(opts.ExpectedHostID)) {
			return nil, protocol.StateSnapshot{}, securechan.ErrHostIDMismatch
		}
		return nil, protocol.StateSnapshot{}, errorFromPayload(epErr)
	}
	if chalEnv.Type != protocol.MsgHelloChallenge {
		_ = ws.Close()
		return nil, protocol.StateSnapshot{}, errors.New("unexpected handshake response from host")
	}
	var chal protocol.HelloChallenge
	if json.Unmarshal(chalEnv.Payload, &chal) != nil {
		_ = ws.Close()
		return nil, protocol.StateSnapshot{}, errors.New("invalid challenge payload")
	}
	if chal.Host.HostID != sec.PeerID || chal.HostPublicKey != sec.PeerKey {
		_ = ws.Close()
		return nil, protocol.StateSnapshot{}, securechan.ErrHostIDMismatch
	}
	if chal.Host.HostID == id.DeviceID || chal.HostPublicKey == id.PublicKeyBase64() {
		_ = ws.Close()
		return nil, protocol.StateSnapshot{}, ErrSelfConnect
	}

	// A first-time host must prove the code the user supplied. A previously
	// pinned host can already recognize this device and skip pairing.
	if !chal.RequiresPIN && strings.TrimSpace(opts.PIN) != "" {
		if key, known := opts.Store.KnownHostKey(sec.PeerID); !known || key != sec.PeerKey {
			_ = ws.Close()
			return nil, protocol.StateSnapshot{}, ErrHandshakeSealed
		}
	}
	if chal.Approval && (chal.RequiresPIN || !opts.AskApproval || opts.Peek) {
		_ = ws.Close()
		return nil, protocol.StateSnapshot{}, securechan.ErrOpen
	}
	if chal.RequiresPIN && strings.TrimSpace(opts.PIN) == "" {
		_ = ws.Close()
		if chal.GroupSyncPending {
			return nil, protocol.StateSnapshot{Host: chal.Host}, ErrGroupSyncPending
		}
		if chal.ChainWanted && tail == nil {
			return nil, protocol.StateSnapshot{Host: chal.Host}, &chainWanted{seq: chal.ChainSeq, host: chal.Host}
		}
		return nil, protocol.StateSnapshot{Host: chal.Host}, ErrPINRequired
	}

	codeNonce := ""
	if chal.Approval {
		if chal.CodeCommit == "" {
			_ = ws.Close()
			return nil, protocol.StateSnapshot{Host: chal.Host}, &ErrPairingDenied{Code: protocol.DenyReasonHostUpgrade, Reason: "远端电脑上的 SnowRemote 版本过旧，请先更新后再重新连接"}
		}
		if codeNonce, err = securechan.NewCodeNonce(); err != nil {
			_ = ws.Close()
			return nil, protocol.StateSnapshot{}, err
		}
	}
	if chal.RequiresPIN {
		if err := sec.ProvePIN(auth.NormalizePairingCode(opts.PIN)); err != nil {
			_ = ws.Close()
			if errors.Is(err, securechan.ErrPairing) {
				err = ErrHandshakeSealed
			}
			return nil, protocol.StateSnapshot{}, err
		}
	}
	var authTail []devicechain.Record
	if chal.ChainWanted && !chal.RequiresPIN {
		if t := opts.Store.AccountChainTail(chal.ChainSeq); len(t) <= protocol.MaxChainTail {
			authTail = t
		}
	}
	authEnv, _ := protocol.NewEnvelope(protocol.MsgHelloAuth, "init-2", protocol.HelloAuth{
		ChainTail:       authTail,
		CodeNonce:       codeNonce,
		ConfirmApproval: chal.Approval,
		ClipboardChunks: opts.ClipboardImages != nil && !opts.Peek,
		TakesFiles:      opts.Callbacks.OnFileOffer != nil && !opts.Peek,
	})
	if err := writeJSONEnvelope(sec, authEnv); err != nil {
		_ = ws.Close()
		return nil, protocol.StateSnapshot{}, err
	}

	if chal.Approval {
		code, err := readApprovalCode(sec, chal.CodeCommit, codeNonce)
		if err != nil {
			_ = ws.Close()
			return nil, protocol.StateSnapshot{Host: chal.Host}, err
		}
		if opts.OnApproval != nil {
			opts.OnApproval(code, chal.Host)
		}
		_ = ws.SetReadDeadline(time.Now().Add(protocol.PairingApprovalTimeout + clientHandshakeTimeout))
	}
	rawAck, err := sec.ReadHandshake()
	if err != nil {
		_ = ws.Close()
		if errors.Is(err, securechan.ErrOpen) {
			return nil, protocol.StateSnapshot{}, ErrHandshakeSealed
		}
		return nil, protocol.StateSnapshot{}, err
	}
	var ackEnv protocol.Envelope
	if json.Unmarshal(rawAck, &ackEnv) != nil {
		_ = ws.Close()
		return nil, protocol.StateSnapshot{}, errors.New("invalid auth response")
	}
	if ackEnv.Type == protocol.MsgError {
		var epErr protocol.ErrorPayload
		_ = json.Unmarshal(ackEnv.Payload, &epErr)
		_ = ws.Close()
		if epErr.Code == protocol.ErrCodeHostDisconnected || epErr.Code == protocol.ErrCodePairingDenied || epErr.Code == protocol.ErrCodeAuthFailed {
			return nil, protocol.StateSnapshot{Host: chal.Host}, errorFromPayload(epErr)
		}
		return nil, protocol.StateSnapshot{}, errorFromPayload(epErr)
	}
	if chal.Approval && ackEnv.Type == protocol.MsgApprovalGranted {
		if opts.Context != nil && opts.Context.Err() != nil {
			_ = ws.Close()
			return nil, protocol.StateSnapshot{}, opts.Context.Err()
		}
		confirmEnv, _ := protocol.NewEnvelope(protocol.MsgApprovalAck, ackEnv.RequestID, struct{}{})
		if err := writeJSONEnvelope(sec, confirmEnv); err != nil {
			_ = ws.Close()
			return nil, protocol.StateSnapshot{}, err
		}
		_ = ws.SetReadDeadline(time.Now().Add(clientHandshakeTimeout))
		rawAck, err = sec.ReadHandshake()
		if err != nil {
			_ = ws.Close()
			if errors.Is(err, securechan.ErrOpen) {
				return nil, protocol.StateSnapshot{}, ErrHandshakeSealed
			}
			return nil, protocol.StateSnapshot{}, err
		}
		if json.Unmarshal(rawAck, &ackEnv) != nil {
			_ = ws.Close()
			return nil, protocol.StateSnapshot{}, errors.New("invalid auth response")
		}
		if ackEnv.Type == protocol.MsgError {
			var epErr protocol.ErrorPayload
			_ = json.Unmarshal(ackEnv.Payload, &epErr)
			_ = ws.Close()
			if epErr.Code == protocol.ErrCodeHostDisconnected || epErr.Code == protocol.ErrCodePairingDenied || epErr.Code == protocol.ErrCodeAuthFailed {
				return nil, protocol.StateSnapshot{Host: chal.Host}, errorFromPayload(epErr)
			}
			return nil, protocol.StateSnapshot{}, errorFromPayload(epErr)
		}
	}
	if ackEnv.Type != protocol.MsgHelloAck {
		_ = ws.Close()
		return nil, protocol.StateSnapshot{}, errors.New("unexpected handshake ack")
	}
	var ack protocol.HelloAck
	if err := json.Unmarshal(ackEnv.Payload, &ack); err != nil {
		_ = ws.Close()
		return nil, protocol.StateSnapshot{}, err
	}
	if !ack.Trusted || ack.Snapshot.Host.HostID != sec.PeerID {
		_ = ws.Close()
		return nil, protocol.StateSnapshot{}, securechan.ErrHostIDMismatch
	}
	opts.Store.PinAuthenticatedHost(sec.PeerID, sec.PeerKey, ack.Snapshot.Host.Hostname)
	opts.Store.PinPQ(sec.PeerID)

	ws.SetPongHandler(func(string) error {
		_ = ws.SetReadDeadline(time.Now().Add(clientReadTimeout))
		return nil
	})
	_ = ws.SetReadDeadline(time.Now().Add(clientReadTimeout))
	heard.live.Store(true)

	c := &Client{
		wire:             heard,
		endpoint:         ep,
		rttOnAsk:         opts.RTTOnAsk,
		ws:               ws,
		sec:              sec,
		closed:           make(chan struct{}),
		peerID:           sec.PeerID,
		iceServers:       append(protocol.SafeICEServers(ack.ICEServers), protocol.ICEServersFromURLs(opts.ICEServers)...),
		rtcKick:          make(chan struct{}, 1),
		hostUnlockKeyB64: ack.Snapshot.Host.UnlockPublicKey,
		store:            opts.Store,
		host:             ack.Snapshot.Host,
		hostKey:          chal.HostPublicKey,
		inputWake:        make(chan struct{}, 1),
		termSinks:        make(map[string]func([]byte)),
	}
	if ack.ClipboardChunks && !opts.Peek {
		c.images = opts.ClipboardImages
	}
	c.setCallbacks(opts.Callbacks)
	c.latest.Store(&ack.Snapshot)
	if c.hostUnlockKeyB64 == "" {
		c.hostUnlockKeyB64 = chal.Host.UnlockPublicKey
	}

	c.forceTCP.Store(opts.ForceTCP)
	c.viaTailnet = pre.via
	c.lanInput = localControlLink(ws.RemoteAddr(), c.viaTailnet)
	if c.dialUDP = opts.DialUDP; c.dialUDP == nil {
		c.dialUDP = tailnet.DialUDP
	}
	c.ports = portfwd.New(c.sendControl, nil)

	if ack.Snapshot.Host.InputAck && !opts.Peek {
		c.typist = typistFor(ack.Snapshot.Host.HostID)
	}
	if opts.QueueStreamControls {
		c.streamControls = make(chan protocol.Envelope, 128)
		go c.drainStreamControls()
	}
	go c.readLoop()
	go c.inputCoalesceWorker()
	go c.rtcSupervisor()
	go c.pingLoop()
	if c.typist != nil {
		c.typist.resume(c)
	}
	if !opts.ForceTCP && !opts.Peek {
		c.askPictureUDP()
	}

	return c, ack.Snapshot, nil
}

func (c *Client) SetForceTCP(force bool) {
	if c == nil {
		return
	}
	prev := c.forceTCP.Swap(force)
	if prev == force {
		return
	}
	if force {
		c.stopPictureUDP()
		c.rtcMu.Lock()
		peer := c.rtc
		c.rtc = nil
		c.rtcMu.Unlock()
		if peer != nil {
			go func() { _ = peer.Close() }()
		}
		if cb := c.callbacks(); cb.OnRTCState != nil {
			cb.OnRTCState(false)
		}
	} else {
		c.rtcMu.Lock()
		c.rtcRetry = 0
		c.rtcMu.Unlock()
		c.kickRTC()
		c.askPictureUDP()
	}
}

// OpenPort carries conn to a TCP port on the computer's loopback (port forwarding). It returns once
// the computer has connected to the port, or why it couldn't (conn is then closed); the channel
// closes when the forwarded connection ends.
func (c *Client) OpenPort(conn net.Conn, port int) (<-chan struct{}, error) {
	return c.ports.Open(conn, port)
}

// ICEServers are the STUN/TURN servers this connection's WebRTC uses: the computer's gateway's
// (from the handshake) first, then this device's own.
func (c *Client) ICEServers() []protocol.ICEServer {
	return append([]protocol.ICEServer(nil), c.iceServers...)
}

// IsRTCSealed reports whether the WebRTC peer completed its authenticated DTLS connection.
func (c *Client) IsRTCSealed() bool {
	c.rtcMu.Lock()
	peer := c.rtc
	c.rtcMu.Unlock()
	return peer != nil && peer.DTLSConnected()
}

// ForwardedConnections is how many forwarded connections are open.
func (c *Client) ForwardedConnections() int {
	return c.ports.Count()
}

func (c *Client) Endpoint() string {
	return c.endpoint
}

// Route is the way this connection goes: "tailnet" through the in-process Tailscale node, else "".
func (c *Client) Route() string {
	if c != nil && devicegroup.Target(c.endpoint) != "" {
		return "relay"
	}
	if c != nil && c.viaTailnet {
		if wgnet.Usable(c.endpoint) {
			return "wireguard"
		}
		return "tailnet"
	}
	return ""
}

func (c *Client) IsRTCConnected() bool {
	c.rtcMu.Lock()
	peer := c.rtc
	c.rtcMu.Unlock()
	return peer != nil && peer.IsConnected()
}

func (c *Client) RefreshState() error {
	return c.sendControl(protocol.MsgListState, nil)
}

func (c *Client) LaunchApp(appID, workspacePath string) error {
	return c.sendControl(protocol.MsgLaunchApp, protocol.LaunchAppRequest{
		AppID:         appID,
		WorkspacePath: workspacePath,
	})
}

// ListApps asks for the computer's installed apps; they come on OnAppList.
func (c *Client) ListApps() error { return c.sendControl(protocol.MsgListApps, struct{}{}) }

// GetSystemStats asks how busy the computer is, where HostInfo has system_stats; it comes on
// OnSystemStats.
func (c *Client) GetSystemStats() error {
	return c.sendControl(protocol.MsgGetSystemStats, struct{}{})
}

// SwitchSpace goes to the computer's desktop on the left (-1) or right (1), or shows all windows
// (0). A failure comes on OnError as "space_failed".
func (c *Client) SwitchSpace(way int) error {
	return c.sendControl(protocol.MsgSwitchSpace, protocol.SwitchSpaceRequest{Way: way})
}

func (c *Client) SwitchSpaceTo(index int) error {
	return c.sendControl(protocol.MsgSwitchSpace, protocol.SwitchSpaceRequest{Index: index})
}

func (c *Client) FocusWindow(windowID uint32) error {
	return c.sendControl(protocol.MsgFocusWindow, protocol.FocusWindowRequest{WindowID: windowID})
}

// CloseWindow closes a window, where HostInfo has close_window. A failure comes on OnError as
// "close_failed".
func (c *Client) CloseWindow(windowID uint32) error {
	return c.sendControl(protocol.MsgCloseWindow, protocol.CloseWindowRequest{WindowID: windowID})
}

func (c *Client) ResizeWindow(windowID uint32, width, height float64) error {
	return c.sendControl(protocol.MsgResizeWindow, protocol.ResizeWindowRequest{
		WindowID: windowID,
		Width:    width,
		Height:   height,
	})
}

func (c *Client) RestoreWindows(windowID uint32) error {
	return c.sendControl(protocol.MsgRestoreWindows, protocol.RestoreWindowsRequest{
		WindowID: windowID,
	})
}

func (c *Client) StartWindowStream(windowID uint32, maxFPS, maxWidth, quality int, showCursor bool) error {
	return c.StartWindowStreamEx(windowID, maxFPS, maxWidth, quality, showCursor, false)
}

// StartWindowStreamAlongside starts a window's stream without stopping the others (split screen).
func (c *Client) StartWindowStreamAlongside(windowID uint32, maxFPS, maxWidth, quality int, adaptiveABR bool) error {
	return c.sendControl(protocol.MsgStartWindowStream, protocol.StartWindowStreamRequest{
		WindowID:       windowID,
		MaxFPS:         maxFPS,
		MaxWidth:       maxWidth,
		Quality:        quality,
		AdaptiveABR:    adaptiveABR,
		LockResolution: c.lockResolution.Load(),
		PreferRTC:      !c.forceTCP.Load(),
		Codec:          c.StreamCodec(),
		Boost:          !c.noBoost.Load(),
		PointerShape:   c.callbacks().OnPointerShape != nil,
		Add:            true,
	}.WithFit(c.DisplayFit()).WithFitExact(c.fitExact.Load()).WithPrivacy(c.privacy.Load(), c.interactivePrivacy.Load()))
}

// StopOneWindowStream stops one window's stream, leaving the others.
func (c *Client) StopOneWindowStream(windowID uint32) error {
	return c.sendControl(protocol.MsgStopWindowStream, protocol.StopWindowStreamRequest{WindowID: windowID})
}

func (c *Client) StartWindowStreamEx(windowID uint32, maxFPS, maxWidth, quality int, showCursor, adaptiveABR bool) error {
	c.latency.reset()
	return c.sendControl(protocol.MsgStartWindowStream, protocol.StartWindowStreamRequest{
		WindowID:       windowID,
		MaxFPS:         maxFPS,
		MaxWidth:       maxWidth,
		Quality:        quality,
		ShowCursor:     showCursor,
		AdaptiveABR:    adaptiveABR,
		LockResolution: c.lockResolution.Load(),
		PreferRTC:      !c.forceTCP.Load(),
		Codec:          c.StreamCodec(),
		Boost:          !c.noBoost.Load(),
		PointerShape:   c.callbacks().OnPointerShape != nil,
	}.WithFit(c.DisplayFit()).WithFitExact(c.fitExact.Load()).WithPrivacy(c.privacy.Load(), c.interactivePrivacy.Load()))
}

func (c *Client) UpdateWindowStream(windowID uint32, maxFPS, maxWidth, quality int, showCursor bool) error {
	return c.UpdateWindowStreamEx(windowID, maxFPS, maxWidth, quality, showCursor, false)
}

func (c *Client) UpdateWindowStreamEx(windowID uint32, maxFPS, maxWidth, quality int, showCursor, adaptiveABR bool) error {
	return c.sendControl(protocol.MsgUpdateWindowStream, protocol.StartWindowStreamRequest{
		WindowID:       windowID,
		MaxFPS:         maxFPS,
		MaxWidth:       maxWidth,
		Quality:        quality,
		ShowCursor:     showCursor,
		AdaptiveABR:    adaptiveABR,
		LockResolution: c.lockResolution.Load(),
		PreferRTC:      !c.forceTCP.Load(),
		Codec:          c.StreamCodec(),
		Boost:          !c.noBoost.Load(),
		PointerShape:   c.callbacks().OnPointerShape != nil,
	}.WithFit(c.DisplayFit()).WithFitExact(c.fitExact.Load()).WithPrivacy(c.privacy.Load(), c.interactivePrivacy.Load()))
}

// SetStreamCodec picks how window streams come: "h264" for video, "" for JPEG pictures.
func (c *Client) SetStreamCodec(codec string) { c.streamCodec.Store(codec) }

// SetDisplayFit asks for whole displays shaped like a screen of width × height points (the
// device's), through a virtual screen on the computer; zero shows them as they are. It goes with
// the next start or update of a display's stream.
func (c *Client) SetDisplayFit(width, height int) {
	c.fitExact.Store(false)
	c.storeFit(width, height)
}

// SetDisplaySize asks for whole displays at width × height points exactly, a resolution the user
// picked, in place of SetDisplayFit's shape.
func (c *Client) SetDisplaySize(width, height int) {
	c.fitExact.Store(true)
	c.storeFit(width, height)
}

func (c *Client) storeFit(width, height int) {
	if width <= 0 || height <= 0 {
		c.displayFit.Store(0)
		return
	}
	c.displayFit.Store(uint64(uint32(width))<<32 | uint64(uint32(height)))
}

// SetBoost says whether the computer may send far more than usual while the network has room (it
// may unless told otherwise). It goes with the next start or update of a stream.
func (c *Client) SetBoost(on bool) { c.noBoost.Store(!on) }

// SetLockResolution keeps native resolution fixed while allowing the host to drop frame rate under
// congestion so text never blurs. It goes with the next start or update of a stream.
func (c *Client) SetLockResolution(on bool) { c.lockResolution.Store(on) }

// SetInteractivePrivacy opts into curtains with local dismissal and failure notices.
func (c *Client) SetInteractivePrivacy(on bool) { c.interactivePrivacy.Store(on) }

// SetPrivacy asks the computer to cover its own screens while it streams a whole display (隐私
// 屏保). It goes with the next start or update of a display's stream.
func (c *Client) SetPrivacy(on bool) { c.privacy.Store(on) }

// DisplayFit is the screen whole displays are asked to be shaped like (SetDisplayFit).
func (c *Client) DisplayFit() (width, height int) {
	v := c.displayFit.Load()
	return int(v >> 32), int(uint32(v))
}

// StreamCodec is the codec window streams are asked for.
func (c *Client) StreamCodec() string {
	s, _ := c.streamCodec.Load().(string)
	return s
}

const fileChunkSize = 256 * 1024

// SendFile sends a file to the computer, which saves it in ~/Downloads/SnowRemote and, with paste,
// pastes it into windowID. It returns once the computer has it.
func (c *Client) SendFile(uploadID, name string, r io.Reader, size int64, windowID uint32, paste bool) (protocol.FileResult, error) {
	return c.sendFile(uploadID, name, "", r, size, windowID, paste)
}

func (c *Client) sendFile(uploadID, name, dir string, r io.Reader, size int64, windowID uint32, paste bool) (protocol.FileResult, error) {
	wait := make(chan protocol.FileResult, 1)
	c.fileMu.Lock()
	if c.fileWait == nil {
		c.fileWait = map[string]chan protocol.FileResult{}
	}
	c.fileWait[uploadID] = wait
	c.fileMu.Unlock()
	defer func() {
		c.fileMu.Lock()
		delete(c.fileWait, uploadID)
		c.fileMu.Unlock()
	}()

	buf := make([]byte, fileChunkSize)
	var off int64
	for {
		n, err := io.ReadFull(r, buf)
		if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
			return protocol.FileResult{}, err
		}
		final := off+int64(n) >= size || n < len(buf)
		chunk := protocol.FileChunk{UploadID: uploadID, Name: name, Size: size, Offset: off, Data: buf[:n], Final: final}
		if off == 0 {
			chunk.Dir = dir
		}
		if final {
			chunk.Paste, chunk.WindowID = paste, windowID
		}
		if err := c.sendControl(protocol.MsgFileChunk, chunk); err != nil {
			return protocol.FileResult{}, err
		}
		off += int64(n)
		if cb := c.callbacks(); cb.OnFileProgress != nil {
			cb.OnFileProgress(uploadID, off, size)
		}
		if final {
			break
		}
	}
	select {
	case res := <-wait:
		if !res.OK {
			return res, errors.New(res.Error)
		}
		return res, nil
	case <-c.closed:
		return protocol.FileResult{}, errors.New("连接断开了，文件没发完")
	case <-time.After(60 * time.Second):
		return protocol.FileResult{}, errors.New("电脑没有回应")
	}
}

// RequestClipboard asks for what is copied on the computer now; it arrives through OnClipboard
// (nothing arrives when it is empty, too large, or the computer doesn't share its clipboard).
func (c *Client) RequestClipboard() error {
	return c.sendControl(protocol.MsgClipboardGet, struct{}{})
}

// SendAgentVoice says something to the agent in a terminal and waits until the computer has passed
// it on. A result with NeedText wants the text instead of the recording.
func (c *Client) SendAgentVoice(v protocol.AgentVoice) (protocol.AgentVoiceResult, error) {
	if len(v.Audio) > protocol.MaxVoiceBytes {
		return protocol.AgentVoiceResult{}, errors.New("录音太长，分几段说")
	}
	return c.voiceRequest(protocol.MsgAgentVoice, v, v.ID, 60*time.Second)
}

// SendMicrophone keeps audio and stream boundaries on the same ordered connection.
func (c *Client) SendMicrophone(p protocol.MicrophonePacket) (string, error) {
	if p.ID == "" {
		return "", c.sendControl(protocol.MsgMicrophone, p)
	}
	res, err := c.voiceRequest(protocol.MsgMicrophone, p, p.ID, 3*time.Second)
	if err == nil && !res.OK {
		return "", errors.New("电脑上的麦克风不可用")
	}
	return res.MicrophoneRoute, err
}

func (c *Client) voiceRequest(kind protocol.MessageType, payload any, id string, timeout time.Duration) (protocol.AgentVoiceResult, error) {
	wait := make(chan protocol.AgentVoiceResult, 1)
	c.fileMu.Lock()
	if c.voiceWait == nil {
		c.voiceWait = map[string]chan protocol.AgentVoiceResult{}
	}
	c.voiceWait[id] = wait
	c.fileMu.Unlock()
	defer func() {
		c.fileMu.Lock()
		delete(c.voiceWait, id)
		c.fileMu.Unlock()
	}()
	if err := c.sendControl(kind, payload); err != nil {
		return protocol.AgentVoiceResult{}, err
	}
	select {
	case res := <-wait:
		if !res.OK && !res.NeedText && !res.Unsure {
			return res, errors.New(res.Error)
		}
		return res, nil
	case <-c.closed:
		return protocol.AgentVoiceResult{}, errors.New("连接断开了")
	case <-time.After(timeout):
		return protocol.AgentVoiceResult{}, errors.New("电脑没有回应")
	}
}

// RequestKeyframe asks for a keyframe of windowID (0: every window) after a picture was lost.
// Power asks the computer to lock, sleep, restart, shut down or log out (protocol.Power*), and
// waits for its answer.
func (c *Client) Power(action string) error {
	wait := make(chan protocol.PowerResult, 1)
	c.fileMu.Lock()
	if c.powerWait == nil {
		c.powerWait = map[string]chan protocol.PowerResult{}
	}
	c.powerWait[action] = wait
	c.fileMu.Unlock()
	defer func() {
		c.fileMu.Lock()
		if c.powerWait[action] == wait {
			delete(c.powerWait, action)
		}
		c.fileMu.Unlock()
	}()
	if err := c.sendControl(protocol.MsgPower, protocol.PowerRequest{Action: action}); err != nil {
		return err
	}
	select {
	case res := <-wait:
		if !res.OK {
			return errors.New(res.Error)
		}
		return nil
	case <-c.closed:
		if action == protocol.PowerLock || action == protocol.PowerDisplaySleep {
			return errors.New("连接断开了")
		}
		return nil // the computer went before its answer did
	case <-time.After(20 * time.Second):
		return errors.New("电脑没有回应")
	}
}

// StartAudio asks the computer for its sound, which comes to Callbacks.OnAudio; StopAudio stops it.
func (c *Client) StartAudio() error { return c.sendControl(protocol.MsgAudioStart, nil) }

func (c *Client) StopAudio() error { return c.sendControl(protocol.MsgAudioStop, nil) }

func (c *Client) RequestKeyframe(windowID uint32) error {
	return c.sendControl(protocol.MsgKeyframeRequest, protocol.KeyframeRequest{WindowID: windowID})
}

func (c *Client) SyncClipboard(text string) error {
	return c.sendText(text, false)
}

// SendChatText marks an explicit send so the recipient can notify without exposing clipboard sync.
func (c *Client) SendChatText(text string) error {
	return c.sendText(text, true)
}

func (c *Client) sendText(text string, chat bool) error {
	if text == "" {
		return nil
	}
	if len(text) > protocol.MaxClipboardText {
		return errors.New("复制的内容太大")
	}
	if c.images != nil && !chat {
		c.images.Outgoing.Cancel()
	}
	return c.sendControl(protocol.MsgClipboardSync, protocol.ClipboardPayload{Text: text, Chat: chat})
}

func (c *Client) sendClipPacket(m clipimage.Packet) error {
	return c.sendControl(protocol.MsgClipboardImage, m)
}
func (c *Client) ResumeClipboardImage() {
	if c.images != nil {
		c.images.Outgoing.Resume(c.peerID, c.sendClipPacket, c.closed)
	}
}
func (c *Client) SendClipboardImage(pngData []byte, done func(bool)) error {
	if c.images == nil {
		return c.SyncClipboardImage(pngData)
	}
	if len(pngData) == 0 || len(pngData) > protocol.MaxClipboardImage {
		return errors.New("图片为空或超过 8 MiB")
	}
	c.images.Outgoing.Start(c.peerID, pngData, c.sendClipPacket, c.closed, done)
	return nil
}
func (c *Client) SyncClipboardImage(pngData []byte) error {
	if len(pngData) == 0 {
		return nil
	}
	if len(pngData) > protocol.MaxClipboardImage {
		return errors.New("复制的图片太大")
	}
	return c.sendControl(protocol.MsgClipboardSync, protocol.ClipboardPayload{ImagePNG: pngData})
}

// UnlockHost sends the computer's login password, encrypted for it alone, to wake and unlock its
// screen (or only check the password, verifyOnly). With keep, the password is saved for unlocking
// later: the computer keeps it sealed and this device only the key that opens it (auto: send it on
// its own when the computer locks); a computer too old for that gets the password kept here.
func (c *Client) UnlockHost(password string, verifyOnly, keep, auto bool) error {
	if c == nil || c.ws == nil {
		return errors.New("not connected")
	}
	c.unlockKeyMu.Lock()
	pubKey := c.hostUnlockKeyB64
	h := c.host
	escrow := keep && h.UnlockEscrow
	if escrow {
		c.keepPending = &keepRequest{auto: auto}
	}
	c.unlockKeyMu.Unlock()
	if pubKey == "" {
		return errors.New("远端主机版本暂不支持加密自动解锁")
	}
	if keep && !escrow && c.store != nil && h.HostID != "" {
		if err := c.store.SaveUnlockCredential(h.HostID, h.Hostname, password, auto); err != nil {
			return err
		}
	}
	env, err := auth.EncryptUnlockPassword(pubKey, password)
	if err != nil {
		return err
	}
	return c.sendControl(protocol.MsgUnlockHost, protocol.UnlockHostRequest{
		Encapsulation: env.Encapsulation,
		Ciphertext:    env.Ciphertext,
		VerifyOnly:    verifyOnly,
		Keep:          escrow,
	})
}

// UnlockSaved unlocks with what's saved for the connected computer: the key to the password it keeps,
// or a password an older version kept here (handed over to the computer to keep, when it can). It
// reports false when nothing is saved.
func (c *Client) UnlockSaved(verifyOnly bool) (bool, error) {
	if c == nil || c.store == nil {
		return false, nil
	}
	c.unlockKeyMu.RLock()
	h := c.host
	c.unlockKeyMu.RUnlock()
	secret, isKey, auto, ok := c.store.GetUnlockSecret(h.HostID)
	if !ok || secret == "" {
		return false, nil
	}
	if !isKey {
		return true, c.UnlockHost(secret, verifyOnly, h.UnlockEscrow, auto)
	}
	return true, c.sendControl(protocol.MsgUnlockHost, protocol.UnlockHostRequest{EscrowKey: secret, VerifyOnly: verifyOnly})
}

type keepRequest struct{ auto bool }

// noteUnlockResult keeps the key the computer answers a Keep with, and forgets a key it no longer
// honours. The key never reaches the callbacks.
func (c *Client) noteUnlockResult(res *protocol.UnlockHostResult) {
	c.unlockKeyMu.Lock()
	h := c.host
	pending := c.keepPending
	c.keepPending = nil
	c.unlockKeyMu.Unlock()
	if c.store == nil || h.HostID == "" {
		res.EscrowKey = ""
		return
	}
	switch {
	case res.EscrowKey != "":
		auto := pending != nil && pending.auto
		if pending == nil {
			_, _, auto, _ = c.store.GetUnlockSecret(h.HostID)
		}
		_ = c.store.SaveUnlockKey(h.HostID, h.Hostname, res.EscrowKey, auto)
	case res.EscrowGone:
		_ = c.store.DeleteUnlockCredential(h.HostID)
	}
	res.EscrowKey = ""
}

// GetThumbnails asks for a small still of each window; they arrive one by one on OnThumbnail.
func (c *Client) GetThumbnails(windowIDs []uint32, maxWidth int) error {
	return c.sendControl(protocol.MsgGetThumbnails, protocol.GetThumbnailsRequest{WindowIDs: windowIDs, MaxWidth: maxWidth})
}

// GetAppIcons asks for the icons of apps by ID; they arrive one by one on OnAppIcon, from hosts
// that have them.
func (c *Client) GetAppIcons(appIDs []string, size int) error {
	return c.sendControl(protocol.MsgGetAppIcons, protocol.GetAppIconsRequest{AppIDs: appIDs, Size: size})
}

// StopStreamsAway stops all streams as the app goes to the background, likely to be back soon.
func (c *Client) StopStreamsAway() error {
	return c.sendControl(protocol.MsgStopWindowStream, protocol.StopWindowStreamRequest{Away: true})
}

func (c *Client) StopWindowStream() error {
	return c.sendControl(protocol.MsgStopWindowStream, nil)
}

// SendInput enqueues input events onto the smart coalescer:
// - Clicks, keys, shortcuts, and IME text are lossless and flush any pending move position first;
// - High-frequency moves, drags, and scroll deltas coalesce cleanly under slow/high-RTT links!
func (c *Client) SendInput(ev protocol.InputEvent) error {
	if c == nil || c.ws == nil {
		return errors.New("not connected")
	}

	ev.QueuedAt = time.Now()
	if c.typist != nil && ev.Typed() {
		ev = c.typist.add(ev, c)
	}
	c.inputMu.Lock()
	switch ev.Kind {
	case protocol.InputMouseMove, protocol.InputMouseDrag:
		// Absolute positions replace one another. Relative motion must add up.
		if prev := c.pendingMove; prev != nil && (prev.Game || ev.Game) {
			if prev.Game && ev.Game && prev.WindowID == ev.WindowID && prev.Kind == ev.Kind {
				ev.DeltaX += prev.DeltaX
				ev.DeltaY += prev.DeltaY
			} else {
				c.urgentInputs = append(c.urgentInputs, *prev)
			}
		}
		cp := ev
		c.pendingMove = &cp
	case protocol.InputMouseScroll:
		if c.pendingScroll != nil && c.pendingScroll.WindowID == ev.WindowID {
			c.pendingScroll.DeltaX += ev.DeltaX
			c.pendingScroll.DeltaY += ev.DeltaY
			c.pendingScroll.RX = ev.RX
			c.pendingScroll.RY = ev.RY
		} else {
			cp := ev
			c.pendingScroll = &cp
		}
	default:
		// Flush latest pending cursor move right before a mouse click so the click lands at exact (RX, RY)
		if c.pendingMove != nil {
			c.urgentInputs = append(c.urgentInputs, *c.pendingMove)
			c.pendingMove = nil
		}
		c.urgentInputs = append(c.urgentInputs, ev)
	}
	c.inputMu.Unlock()

	select {
	case c.inputWake <- struct{}{}:
	default:
	}
	return nil
}

func (c *Client) inputCoalesceWorker() {
	for {
		select {
		case <-c.closed:
			return
		case <-c.inputWake:
			for {
				c.inputMu.Lock()
				var batch []protocol.InputEvent
				hasDiscrete := len(c.urgentInputs) > 0
				if hasDiscrete {
					batch = append(batch, c.urgentInputs...)
					c.urgentInputs = c.urgentInputs[:0]
				}
				if c.pendingScroll != nil {
					batch = append(batch, *c.pendingScroll)
					c.pendingScroll = nil
				}
				if c.pendingMove != nil {
					batch = append(batch, *c.pendingMove)
					c.pendingMove = nil
				}
				c.inputMu.Unlock()

				if len(batch) == 0 {
					break
				}

				for _, ev := range batch {
					c.deliverSingleInput(ev)
				}

				// Never stall discrete clicks/keys or direct WebRTC P2P control; only lightly pace
				// pure pointer-move bursts when falling back to high-RTT TCP relay links.
				if !hasDiscrete && (c.lanInput || c.forceTCP.Load() || !c.IsRTCConnected()) {
					rtt := c.rttMs.Load()
					if rtt > 180 {
						time.Sleep(16 * time.Millisecond)
					} else if rtt > 110 {
						time.Sleep(8 * time.Millisecond)
					}
				}
			}
		}
	}
}

// On a LAN the control socket is already direct. A live video stream doesn't
// guarantee the WebRTC input channel has recovered after a network change.
func localControlLink(remote net.Addr, overlay bool) bool {
	tcp, ok := remote.(*net.TCPAddr)
	if !ok || overlay {
		return false
	}
	ip := tcp.AddrPort().Addr().Unmap()
	return (ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLoopback()) && !tailnet.IsTailnetHost(ip.String())
}

func (c *Client) deliverSingleInput(ev protocol.InputEvent) {
	ev.Probe = c.latency.sample(ev, time.Now())
	if !c.lanInput && !c.forceTCP.Load() {
		c.rtcMu.Lock()
		peer := c.rtc
		c.rtcMu.Unlock()
		if peer != nil && peer.IsConnected() && peer.SendInput(ev) == nil {
			return
		}
	}
	// Include moves and drags when the peer is up but its input channel isn't.
	_ = c.sendControl(protocol.MsgInputEvent, ev)
}

func (c *Client) CreateTerm(req protocol.TermCreateRequest) error {
	return c.sendControl(protocol.MsgTermCreate, req)
}

func (c *Client) KillTerm(sessionID string) error {
	return c.sendControl(protocol.MsgTermKill, protocol.TermKillRequest{SessionID: sessionID})
}

// OpenTermConn attaches to a persistent remote PTY session (compatible with ResumableTermConn and standalone callers).
func (c *Client) OpenTermConn(sessionID string, cols, rows uint16) (*RemoteTermConn, error) {
	rtc := NewResumableTermConn(sessionID, cols, rows)
	if err := rtc.Rebind(c); err != nil {
		return nil, err
	}
	return rtc, nil
}

func (c *Client) registerTermSink(sessionID string, fn func([]byte)) {
	c.termMu.Lock()
	c.termSinks[sessionID] = fn
	c.termMu.Unlock()
}

func (c *Client) unregisterTermSink(sessionID string) {
	c.termMu.Lock()
	delete(c.termSinks, sessionID)
	c.termMu.Unlock()
}

// Disconnect sends the existing stop message before closing a user-ended session.
// Transport failures use Close so the host can retain the display for a reconnect.
func (c *Client) Disconnect() { _ = c.closeConnection(true) }

func (c *Client) Close() error { return c.closeConnection(false) }

func (c *Client) closeConnection(notify bool) error {
	if c == nil {
		return nil
	}
	c.closeOnce.Do(func() {
		if c.closed != nil {
			close(c.closed)
		}
		// Bypass the asynchronous stream queue, which is no longer drained.
		// Bound the wait for a stalled writer or broken network.
		if notify && c.ws != nil && c.sec != nil {
			cutoff := time.AfterFunc(150*time.Millisecond, func() { _ = c.ws.Close() })
			c.writeMu.Lock()
			env, _ := protocol.NewEnvelope(protocol.MsgStopWindowStream, "", nil)
			_ = writeJSONEnvelope(c.sec, env)
			c.writeMu.Unlock()
			cutoff.Stop()
		}
		if c.ws != nil {
			_ = c.ws.Close()
		}
		if c.ports != nil {
			c.ports.Close()
		}
		c.closePictureUDP()
		c.rtcMu.Lock()
		peer := c.rtc
		c.rtc = nil
		c.rtcMu.Unlock()
		if peer != nil {
			// Tear down ICE/DTLS/SCTP asynchronously so dead-network SCTP shutdown never blocks OnDisconnect or UI
			go func() {
				_ = peer.Close()
			}()
		}
	})
	return nil
}

func (c *Client) acknowledgeAndDeliverFrame(vf protocol.VideoFrame) {
	if protocol.IsAudio(vf.Codec) { // sound isn't paced by acks
		if cb := c.callbacks(); cb.OnAudio != nil {
			cb.OnAudio(vf)
		}
		return
	}
	c.recv.frames.Add(1)
	c.recv.bytes.Add(int64(len(vf.Data)))
	if cb := c.callbacks(); cb.OnVideoFrame != nil {
		// The relay and direct readers run concurrently. Keep the timestamp
		// check and delivery together so a late delta cannot follow a new key.
		// Hand the frame to the decoder before writing FrameAck over TCP so
		// control-socket write contention never stalls WebRTC/UDP frame rendering.
		c.shownMu.Lock()
		if c.inTime(vf) {
			c.latency.picture(vf, time.Now())
			cb.OnVideoFrame(vf)
		}
		c.shownMu.Unlock()
	}
	// Immediately send lightweight FrameAck so Host paces TCP in-flight window & runs ABR!
	_ = c.sendControl(protocol.MsgFrameAck, protocol.FrameAckPayload{
		WindowID:   vf.WindowID,
		FrameSeq:   vf.FrameSeq,
		SentTsUs:   vf.TimestampUs,
		ByteLength: len(vf.Data),
	})
}

// The direct (WebRTC) path is tried again and again while the connection lasts, as tailcat's
// magicsock keeps trying to leave the relay: a first try can fail on a network that later lets it
// through (the phone moves from cellular to Wi-Fi, a NAT mapping settles), and a direct path that
// drops is set up anew instead of leaving the picture on the WebSocket for the rest of the session.
const (
	// Give the initial traversal (transport.punchFor, 11s) time to finish.
	rtcFirstRetry = 12 * time.Second
	rtcMaxRetry   = 30 * time.Second
	rtcDropGrace  = 6 * time.Second // ICE may recover a dropped path by itself first
	rtcTick       = time.Second
)

// rtcSupervisor offers WebRTC at once, then again whenever the direct path is down for long enough.
func (c *Client) rtcSupervisor() {
	tk := time.NewTicker(rtcTick)
	defer tk.Stop()
	for {
		if !c.forceTCP.Load() && c.rtcDue(time.Now()) {
			c.startWebRTCUpgrade()
		}
		select {
		case <-c.closed:
			return
		case <-tk.C:
		case <-c.rtcKick:
		}
	}
}

// rtcDue reports whether it's time for a new offer, and backs off the next one.
func (c *Client) rtcDue(now time.Time) bool {
	c.rtcMu.Lock()
	defer c.rtcMu.Unlock()
	if c.rtcAnew {
		c.rtcAnew, c.rtcRetry = false, rtcFirstRetry
		return true
	}
	if c.rtc != nil && c.rtc.IsConnected() {
		c.rtcRetry = 0
		return false
	}
	if c.rtc != nil || c.rtcRetry > 0 {
		wait := c.rtcRetry
		if c.rtcUp {
			wait = rtcDropGrace // it was up: try again soon after it drops
		}
		if now.Sub(c.rtcAt) < wait {
			return false
		}
	}
	switch {
	case c.rtcRetry == 0 || c.rtcUp:
		c.rtcRetry = rtcFirstRetry
	case c.rtcRetry == rtcFirstRetry:
		c.rtcRetry = 16 * time.Second
	default:
		c.rtcRetry = rtcMaxRetry
	}
	return true
}

func (c *Client) kickRTC() {
	select {
	case c.rtcKick <- struct{}{}:
	default:
	}
}

func (c *Client) startWebRTCUpgrade() {
	var peer *transport.Peer // set under rtcMu once made; the callbacks read it under rtcMu
	made, offer, err := transport.NewOfferPeer(c.iceServers, transport.PeerCallbacks{
		HoldTrickle: true,
		OnFrame: func(vf protocol.VideoFrame) {
			c.acknowledgeAndDeliverFrame(vf)
		},
		OnCandidate: func(cand protocol.WebRTCCandidatePayload) {
			_ = c.sendControl(protocol.MsgWebRTCCandidate, cand)
		},
		OnReport: func(r transport.DirectReport) {
			c.rtcMu.Lock()
			current := c.rtc == peer && peer != nil
			c.rtcMu.Unlock()
			if cb := c.callbacks(); current && cb.OnDirect != nil {
				cb.OnDirect(r)
			}
		},
		OnState: func(connected bool) {
			c.rtcMu.Lock()
			current := c.rtc == peer && peer != nil
			if current && connected {
				c.rtcUp = true
			}
			if current && !connected && c.rtcUp {
				c.rtcAt = time.Now() // the grace counts from the drop
			}
			c.rtcMu.Unlock()
			if !current {
				return // a replaced peer going down is not news
			}
			if !connected {
				c.kickRTC()
			}
			if cb := c.callbacks(); cb.OnRTCState != nil {
				cb.OnRTCState(connected)
			}
		},
	})
	c.rtcMu.Lock()
	if err != nil {
		c.rtcAt = time.Now()
		c.rtcMu.Unlock()
		return
	}
	peer = made
	old := c.rtc
	c.rtc, c.rtcAt, c.rtcUp = peer, time.Now(), false
	c.rtcMu.Unlock()
	if old != nil {
		// A replaced peer's own disconnect callback is ignored. Clear
		// the old direct status while its replacement is negotiating.
		if cb := c.callbacks(); old.IsConnected() && cb.OnRTCState != nil {
			cb.OnRTCState(false)
		}
		go func() { _ = old.Close() }()
	}
	select {
	case <-c.closed:
		return
	default:
	}
	_ = c.sendControl(protocol.MsgWebRTCOffer, offer)
	peer.StartTrickle()
}

func (c *Client) readLoop() {
	var exitErr error
	defer func() {
		_ = c.Close()
		if cb := c.callbacks(); cb.OnDisconnect != nil {
			cb.OnDisconnect(exitErr)
		}
	}()

	for {
		mt, raw, err := c.sec.ReadMessage()
		if err != nil {
			exitErr = fmt.Errorf("%w (%d bytes received)", err, c.wire.bytes.Load())
			return
		}
		_ = c.ws.SetReadDeadline(time.Now().Add(clientReadTimeout))
		c.heard.Store(time.Now().UnixNano())

		if mt == websocket.BinaryMessage {
			if vf, err := protocol.DecodeVideoFrame(raw); err == nil {
				c.acknowledgeAndDeliverFrame(vf)
			}
			continue
		}
		var env protocol.Envelope
		if json.Unmarshal(raw, &env) != nil {
			continue
		}
		if c.deliverAnswer(env) {
			continue
		}
		cb := c.callbacks()
		switch env.Type {
		case protocol.MsgPictureUDP:
			var p protocol.PictureUDP
			if json.Unmarshal(env.Payload, &p) == nil && p.Port != 0 {
				// Consume each generation once, in TLS message order, before starting the socket.
				if params, err := c.sec.AcceptPictureKeys(p.Generation); err == nil {
					go c.openPictureUDP(p.Port, params)
				}
			}
		case protocol.MsgPong:
			var p protocol.PingPayload
			if json.Unmarshal(env.Payload, &p) == nil && p.ClientTimeMs > 0 {
				if p.ClientTimeMs > c.answered.Load() { // only the read loop writes it
					c.answered.Store(p.ClientTimeMs)
				}
				rtt := time.Now().UnixMilli() - p.ClientTimeMs
				if rtt < 0 {
					rtt = 0
				}
				c.rttMs.Store(rtt)
				if cb.OnRTT != nil && c.timesPings() {
					cb.OnRTT(c.latency.network(rtt, time.Now()))
				}
			}
		case protocol.MsgClipboardImage:
			if c.images == nil {
				continue
			}
			var m clipimage.Packet
			if json.Unmarshal(env.Payload, &m) != nil {
				continue
			}
			if m.Ack {
				c.images.Outgoing.Ack(c.peerID, m)
				continue
			}
			ack := c.images.Incoming.Receive(c.peerID, m, func(png []byte) bool {
				if cb.OnClipboardImage == nil {
					return false
				}
				cb.OnClipboardImage(png)
				return true
			})
			_ = c.sendClipPacket(ack)
		case protocol.MsgClipboardSync:
			var cp protocol.ClipboardPayload
			if json.Unmarshal(env.Payload, &cp) == nil {
				switch {
				case cp.Text != "" && len(cp.Text) <= protocol.MaxClipboardText && cb.OnClipboard != nil:
					if c.images != nil && !cp.Chat {
						c.images.Incoming.Forget(c.peerID)
					}
					cb.OnClipboard(cp.Text, cp.Chat)
				case len(cp.ImagePNG) > 0 && len(cp.ImagePNG) <= protocol.MaxClipboardImage && cb.OnClipboardImage != nil:
					cb.OnClipboardImage(cp.ImagePNG)
				}
			}
		case protocol.MsgFileOffer:
			var o protocol.FileOffer
			if json.Unmarshal(env.Payload, &o) == nil && o.ID != "" && o.Path != "" && cb.OnFileOffer != nil {
				c.offeredFrom.Store(&o.Tailnet)
				cb.OnFileOffer(o)
			}
		case protocol.MsgStateSnapshot:
			var snap protocol.StateSnapshot
			if json.Unmarshal(env.Payload, &snap) == nil {
				if snap.Host.HostID != c.peerID {
					continue
				}
				c.latest.Store(&snap)
				if snap.Host.UnlockPublicKey != "" {
					c.unlockKeyMu.Lock()
					c.host = snap.Host
					c.hostUnlockKeyB64 = snap.Host.UnlockPublicKey
					c.unlockKeyMu.Unlock()
				}
				if cb.OnSnapshot != nil {
					cb.OnSnapshot(snap)
				}
			}
		case protocol.MsgUnlockHostResult:
			var res protocol.UnlockHostResult
			if json.Unmarshal(env.Payload, &res) == nil {
				c.noteUnlockResult(&res)
				if cb.OnUnlockResult != nil {
					cb.OnUnlockResult(res)
				}
			}
		case protocol.MsgWindowPopupNotice:
			var notice protocol.WindowPopupNotice
			if json.Unmarshal(env.Payload, &notice) == nil && cb.OnPopup != nil {
				cb.OnPopup(notice)
			}
		case protocol.MsgTermOutput:
			var td protocol.TermDataPayload
			if json.Unmarshal(env.Payload, &td) == nil {
				c.termMu.RLock()
				sink := c.termSinks[td.SessionID]
				c.termMu.RUnlock()
				if sink != nil {
					sink(td.Data)
				}
			}
		case protocol.MsgTermExit:
			var notice protocol.TermExitNotice
			if json.Unmarshal(env.Payload, &notice) == nil {
				if cb.OnTermExit != nil {
					cb.OnTermExit(notice)
				}
			}
		case protocol.MsgWindowThumbnail:
			var p protocol.WindowThumbnail
			if json.Unmarshal(env.Payload, &p) == nil && cb.OnThumbnail != nil {
				cb.OnThumbnail(p)
			}
		case protocol.MsgPowerResult:
			var p protocol.PowerResult
			if json.Unmarshal(env.Payload, &p) == nil {
				c.fileMu.Lock()
				ch := c.powerWait[p.Action]
				delete(c.powerWait, p.Action)
				c.fileMu.Unlock()
				if ch != nil {
					ch <- p
				}
			}
		case protocol.MsgAgentVoiceResult:
			var p protocol.AgentVoiceResult
			if json.Unmarshal(env.Payload, &p) == nil {
				c.fileMu.Lock()
				ch := c.voiceWait[p.ID]
				delete(c.voiceWait, p.ID)
				c.fileMu.Unlock()
				if ch != nil {
					ch <- p
				}
			}
		case protocol.MsgFileResult:
			var p protocol.FileResult
			if json.Unmarshal(env.Payload, &p) == nil {
				c.fileMu.Lock()
				ch := c.fileWait[p.UploadID]
				delete(c.fileWait, p.UploadID)
				c.fileMu.Unlock()
				if ch != nil {
					ch <- p
				}
			}
		case protocol.MsgStreamStats:
			c.pictureAt.Store(time.Now().UnixNano())
			var p protocol.StreamStats
			if json.Unmarshal(env.Payload, &p) == nil && cb.OnStreamStats != nil {
				c.measure(&p, time.Now())
				c.describeRoute(&p)
				cb.OnStreamStats(p)
			}
		case protocol.MsgTextFocus:
			var p protocol.TextFocus
			if json.Unmarshal(env.Payload, &p) == nil && cb.OnTextFocus != nil {
				cb.OnTextFocus(p)
			}
		case protocol.MsgPointerShape:
			var p protocol.PointerShape
			if json.Unmarshal(env.Payload, &p) == nil && cb.OnPointerShape != nil {
				cb.OnPointerShape(p)
			}
		case protocol.MsgInputAck:
			var p protocol.InputAck
			if json.Unmarshal(env.Payload, &p) == nil && c.typist != nil {
				c.typist.acked(p)
			}
		case protocol.MsgArranging:
			var p protocol.Arranging
			if json.Unmarshal(env.Payload, &p) == nil && cb.OnArranging != nil {
				cb.OnArranging(p)
			}
		case protocol.MsgWindowGone:
			var p protocol.WindowGone
			if json.Unmarshal(env.Payload, &p) == nil && cb.OnWindowGone != nil {
				cb.OnWindowGone(p)
			}
		case protocol.MsgAppList:
			var p protocol.AppList
			if json.Unmarshal(env.Payload, &p) == nil && cb.OnAppList != nil {
				cb.OnAppList(p)
			}
		case protocol.MsgSystemStats:
			var p protocol.SystemStats
			if json.Unmarshal(env.Payload, &p) == nil && cb.OnSystemStats != nil {
				cb.OnSystemStats(p)
			}
		case protocol.MsgAppIcon:
			var p protocol.AppIcon
			if json.Unmarshal(env.Payload, &p) == nil && cb.OnAppIcon != nil {
				cb.OnAppIcon(p)
			}
		case protocol.MsgPortOpened:
			var p protocol.PortOpened
			if json.Unmarshal(env.Payload, &p) == nil {
				c.ports.HandleOpened(p)
			}
		case protocol.MsgPortData:
			var p protocol.PortData
			if json.Unmarshal(env.Payload, &p) == nil {
				c.ports.HandleData(p)
			}
		case protocol.MsgPortAck:
			var p protocol.PortAck
			if json.Unmarshal(env.Payload, &p) == nil {
				c.ports.HandleAck(p)
			}
		case protocol.MsgPortClose:
			var p protocol.PortClose
			if json.Unmarshal(env.Payload, &p) == nil {
				c.ports.HandleClose(p)
			}
		case protocol.MsgWebRTCAnswer:
			var ans protocol.WebRTCSDPPayload
			if json.Unmarshal(env.Payload, &ans) == nil {
				c.rtcMu.Lock()
				peer := c.rtc
				c.rtcMu.Unlock()
				if peer != nil {
					_ = peer.ApplyAnswer(ans)
				}
			}
		case protocol.MsgWebRTCCandidate:
			var cand protocol.WebRTCCandidatePayload
			if json.Unmarshal(env.Payload, &cand) == nil {
				c.rtcMu.Lock()
				peer := c.rtc
				c.rtcMu.Unlock()
				if peer != nil {
					_ = peer.AddCandidate(cand)
				}
			}
		case protocol.MsgError:
			var epErr protocol.ErrorPayload
			if json.Unmarshal(env.Payload, &epErr) != nil {
				continue
			}
			if epErr.Code == protocol.ErrCodeHostDisconnected {
				exitErr = ErrHostDisconnected
				return
			}
			if cb.OnError != nil {
				cb.OnError(epErr.Code, epErr.Message)
			}
		}
	}
}

// timesPings says whether every ping times the way to the computer now.
func (c *Client) timesPings() bool {
	// The numbers come every second while there is a picture.
	return !c.rttOnAsk || time.Since(time.Unix(0, c.pictureAt.Load())) < 4*time.Second
}

func (c *Client) pingLoop() {
	beat := 0
	send := func() bool {
		if c.timesPings() || beat%quietWordEvery == 0 {
			if err := c.sendControl(protocol.MsgPing, protocol.PingPayload{ClientTimeMs: time.Now().UnixMilli()}); err != nil {
				_ = c.Close()
				return false
			}
		}
		beat++
		c.writeMu.Lock()
		var err error
		if c.ws != nil {
			err = c.ws.WriteControl(websocket.PingMessage, nil, time.Now().Add(3*time.Second))
		}
		c.writeMu.Unlock()
		if err != nil {
			_ = c.Close()
			return false
		}
		return true
	}
	if !send() {
		return
	}
	if c.rttOnAsk {
		go c.MeasureRTT()
	}
	ticker := time.NewTicker(clientPingInterval)
	defer ticker.Stop()
	for {
		select {
		case <-c.closed:
			return
		case <-ticker.C:
			if !send() {
				return
			}
			if cb := c.callbacks(); cb.OnBeat != nil {
				cb.OnBeat()
			}
		}
	}
}

func (c *Client) sendControl(msgType protocol.MessageType, payload any) error {
	if c == nil || c.ws == nil {
		return errors.New("not connected")
	}
	if c.closed != nil {
		select {
		case <-c.closed:
			return errors.New("connection closed")
		default:
		}
	}
	env, err := protocol.NewEnvelope(msgType, "", payload)
	if err != nil {
		return err
	}
	if c.streamControls != nil {
		switch msgType {
		case protocol.MsgStartWindowStream, protocol.MsgUpdateWindowStream, protocol.MsgStopWindowStream,
			protocol.MsgKeyframeRequest, protocol.MsgAudioStart, protocol.MsgAudioStop,
			protocol.MsgFocusWindow, protocol.MsgResizeWindow, protocol.MsgRestoreWindows,
			protocol.MsgListState, protocol.MsgGetThumbnails, protocol.MsgGetAppIcons,
			protocol.MsgListApps, protocol.MsgSwitchSpace:
			select {
			case c.streamControls <- env:
				return nil
			case <-c.closed:
				return errors.New("connection closed")
			default:
				// Don't silently lose a stop/restore or replay a backlog on a new connection.
				go c.Close()
				return errors.New("stream control queue full")
			}
		}
	}
	return c.writeControl(env)
}

// One writer per connection preserves start/stop order across rapidly reopened screens.
func (c *Client) drainStreamControls() {
	for {
		select {
		case <-c.closed:
			return
		case env := <-c.streamControls:
			if err := c.writeControl(env); err != nil {
				_ = c.Close()
				return
			}
		}
	}
}

func (c *Client) writeControl(env protocol.Envelope) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.closed != nil {
		select {
		case <-c.closed:
			return errors.New("connection closed")
		default:
		}
	}
	return writeJSONEnvelope(c.sec, env)
}

func writeJSONEnvelope(sec *securechan.Channel, env protocol.Envelope) error {
	raw, err := json.Marshal(env)
	if err != nil {
		return err
	}
	return sec.WriteMessage(websocket.TextMessage, raw)
}

// RemoteTermConn is a hot-rebindable, non-blocking io.ReadWriteCloser for MyGo's Ghostty terminal.
// Across transient Wi-Fi <-> 5G network drops, calling Rebind(newClient) seamlessly
// re-attaches the live terminal widget without closing the local emulator, and incoming PTY bursts
// buffer asynchronously (up to 2 MiB) so Client.readLoop() can never stall when the terminal tab is unfocused.
type RemoteTermConn struct {
	mu        sync.Mutex
	cond      *sync.Cond
	client    *Client
	sessionID string
	cols      uint16
	rows      uint16
	outBuf    []byte
	closed    atomic.Bool
}

func NewResumableTermConn(sessionID string, cols, rows uint16) *RemoteTermConn {
	if cols == 0 {
		cols = 120
	}
	if rows == 0 {
		rows = 36
	}
	r := &RemoteTermConn{
		sessionID: sessionID,
		cols:      cols,
		rows:      rows,
	}
	r.cond = sync.NewCond(&r.mu)
	return r
}

func (r *RemoteTermConn) SessionID() string {
	return r.sessionID
}

func (r *RemoteTermConn) enqueueOutput(chunk []byte) {
	if len(chunk) == 0 || r.closed.Load() {
		return
	}
	const maxClientTermBuffer = 2 * 1024 * 1024
	r.mu.Lock()
	r.outBuf = append(r.outBuf, chunk...)
	if len(r.outBuf) > maxClientTermBuffer {
		excess := len(r.outBuf) - maxClientTermBuffer
		copy(r.outBuf, r.outBuf[excess:])
		r.outBuf = r.outBuf[:maxClientTermBuffer]
	}
	r.cond.Signal()
	r.mu.Unlock()
}

// Rebind attaches or re-attaches this terminal stream to a freshly reconnected Client.
func (r *RemoteTermConn) Rebind(newClient *Client) error {
	if r.closed.Load() {
		return io.ErrClosedPipe
	}
	r.mu.Lock()
	old := r.client
	r.client = newClient
	cols, rows := r.cols, r.rows
	r.mu.Unlock()

	if old != nil && old != newClient {
		old.unregisterTermSink(r.sessionID)
	}
	newClient.registerTermSink(r.sessionID, r.enqueueOutput)
	return newClient.sendControl(protocol.MsgTermAttach, protocol.TermAttachRequest{
		SessionID: r.sessionID,
		Cols:      cols,
		Rows:      rows,
	})
}

func (r *RemoteTermConn) Read(p []byte) (int, error) {
	r.mu.Lock()
	for len(r.outBuf) == 0 && !r.closed.Load() {
		r.cond.Wait()
	}
	if len(r.outBuf) == 0 && r.closed.Load() {
		r.mu.Unlock()
		return 0, io.EOF
	}
	n := copy(p, r.outBuf)
	if n == len(r.outBuf) {
		r.outBuf = r.outBuf[:0]
	} else {
		copy(r.outBuf, r.outBuf[n:])
		r.outBuf = r.outBuf[:len(r.outBuf)-n]
	}
	r.mu.Unlock()
	return n, nil
}

func (r *RemoteTermConn) Write(p []byte) (int, error) {
	if r.closed.Load() {
		return 0, io.ErrClosedPipe
	}
	r.mu.Lock()
	cli := r.client
	r.mu.Unlock()
	if cli == nil {
		// Drop/hold gracefully during brief reconnect window instead of returning EOF that kills Ghostty!
		return len(p), nil
	}
	cp := make([]byte, len(p))
	copy(cp, p)
	_ = cli.sendControl(protocol.MsgTermInput, protocol.TermDataPayload{
		SessionID: r.sessionID,
		Data:      cp,
	})
	return len(p), nil
}

func (r *RemoteTermConn) Resize(cols, rows int) error {
	if r.closed.Load() || cols <= 0 || rows <= 0 {
		return nil
	}
	r.mu.Lock()
	r.cols = uint16(cols)
	r.rows = uint16(rows)
	cli := r.client
	r.mu.Unlock()
	if cli == nil {
		return nil
	}
	return cli.sendControl(protocol.MsgTermResize, protocol.TermResizeRequest{
		SessionID: r.sessionID,
		Cols:      uint16(cols),
		Rows:      uint16(rows),
	})
}

func (r *RemoteTermConn) Close() error {
	if r.closed.Swap(true) {
		return nil
	}
	r.mu.Lock()
	cli := r.client
	r.client = nil
	r.cond.Broadcast()
	r.mu.Unlock()
	if cli != nil {
		cli.unregisterTermSink(r.sessionID)
		_ = cli.sendControl(protocol.MsgTermDetach, protocol.TermDetachRequest{SessionID: r.sessionID})
	}
	return nil
}

var _ context.Context
