// Package mobilecore is SnowRemote's connection core for the native iOS app, bound to Swift with
// gomobile (scripts/build-ios-native.sh). It wraps the same packages the desktop app uses —
// clientconn (the end-to-end encrypted session), auth (this device's identity), discovery and the
// app's Tailscale node and device group behind an API of strings, numbers and JSON, which is what
// gomobile can bind.
//
// Everything the core reports reaches Swift through Listener.OnEvent, on a goroutine of its own:
// the Swift side hops to the main thread.
package mobilecore

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"anyremote/internal/accountsession"
	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/conntrail"
	"anyremote/internal/devicechain"
	"anyremote/internal/devicegroup"

	"anyremote/internal/discovery"
	"anyremote/internal/protocol"
	"anyremote/internal/remotedesk"
	"anyremote/internal/securechan"
	"anyremote/internal/sshconn"
	"anyremote/internal/tailnet"
	"anyremote/internal/transport"
	"anyremote/internal/wgnet"
)

// Event kinds, the first argument of Listener.OnEvent; the second is JSON.
const (
	EventState        = "state"         // StateEvent
	EventSnapshot     = "snapshot"      // protocol.StateSnapshot
	EventRTT          = "rtt"           // {"ms": n}
	EventMagicDNS     = "magic_dns"     // a verified node name for a saved computer
	EventNearby       = "nearby"        // []NearbyHost, when the list changes
	EventAppIcon      = "app_icon"      // {"app_id", "path"}: an app's icon, saved as PNG at path
	EventAppList      = "app_list"      // protocol.AppList: the computer's installed apps (RequestAppList)
	EventWindowGone   = "window_gone"   // protocol.WindowGone: the window watched was closed, or is back
	EventArranging    = "arranging"     // protocol.Arranging: the computer moves windows into place, and takes no input meanwhile
	EventNotice       = "notice"        // {"code","message"}: the computer could not start a stream, switch desktop or open an app
	EventThumbnail    = "thumbnail"     // {"window_id", "path"}: a window's still, saved as JPEG at path
	EventTermExit     = "term_exit"     // protocol.TermExitNotice: a terminal's program ended
	EventUnlock       = "unlock"        // UnlockEvent: unlocking the computer's screen started, worked or failed
	EventTextFocus    = "text_focus"    // protocol.TextFocus: a click landed in a text box, or didn't
	EventPointerShape = "pointer_shape" // protocol.PointerShape: what the computer's pointer looks like; no png: not known
	EventStreamStats  = "stream_stats"  // protocol.StreamStats: how the picture is doing, once a second
	EventFileProgress = "file_progress" // {"upload_id","sent","total"}: a file on its way to the computer
	EventClipboard    = "clipboard"     // text, host-scoped image_png, or image_received acknowledgement
	EventFileOffer    = "file_offer"    // protocol.FileOffer: the computer sends a file, for TakeOffer to take
)

// Listener hears the core's events.
type Listener interface {
	OnEvent(kind, payload string)
}

// Phases of the connection, StateEvent.Phase.
const (
	PhaseIdle       = "idle"
	PhaseConnecting = "connecting"
	PhaseConnected  = "connected"
	PhaseFailed     = "failed"
)

// Error codes of a failed connection, StateEvent.ErrorCode.
const (
	ErrCodeSelf             = "self"              // the endpoint is this device's own host
	ErrCodeNotOnAccount     = "not_on_account"    // stable error code for clients that need pairing guidance
	ErrCodeNotOnTailnet     = ErrCodeNotOnAccount // the older name
	ErrCodeDenied           = "denied"            // the person at the computer said no, or nobody answered
	ErrCodeWrongHost        = "wrong_host"        // another computer answered than the one picked
	ErrCodeUpgradeRequired  = "upgrade_required"
	ErrCodeNetwork          = "network"                        // anything else
	ErrCodeLost             = "lost"                           // a connection that was up dropped
	ErrCodeHostDisconnected = protocol.ErrCodeHostDisconnected // the host ended it; wait for a tap
)

// Structured sub-codes for StateEvent.ErrorDetail.
const (
	ErrDetailApprovalRequired = protocol.DenyReasonApprovalRequired
	ErrDetailApprovalTimeout  = protocol.DenyReasonTimeout
	ErrDetailRejected         = protocol.DenyReasonRejected
	ErrDetailCooldown         = protocol.DenyReasonCooldown
	ErrDetailBusy             = protocol.DenyReasonBusy
	ErrDetailVerifyFailed     = protocol.DenyReasonVerifyFailed
	ErrDetailAppNotRunning    = clientconn.DialErrAppNotRunning
	ErrDetailAppRestarting    = clientconn.DialErrAppRestarting
	ErrDetailUnreachable      = clientconn.DialErrUnreachable
)

// UpdateTarget values for ErrCodeUpgradeRequired.
const (
	UpdateTargetHost   = "host"
	UpdateTargetClient = "client"
)

// StateEvent is the connection's state.
type StateEvent struct {
	Phase        string            `json:"phase"`
	Endpoint     string            `json:"endpoint,omitempty"`
	Host         protocol.HostInfo `json:"host"`
	P2P          bool              `json:"p2p"`
	ErrorCode    string            `json:"error_code,omitempty"`
	ErrorDetail  string            `json:"error_detail,omitempty"`
	ErrorMessage string            `json:"error_message,omitempty"`
	// UpdateTarget distinguishes an incompatible computer from an outdated controller.
	UpdateTarget string `json:"update_target,omitempty"`
	// Checking, while connected: the app is back from the background and the computer hasn't
	// answered yet, so the connection may be gone.
	Checking bool `json:"checking,omitempty"`
	// ApprovalCode, while connecting: the computer is asking its person to let this device in and shows
	// these same six digits.
	ApprovalCode string `json:"approval_code,omitempty"`
	// Note, while connecting: what is being tried now, when the first way didn't work.
	Note string `json:"note,omitempty"`
	// Route is "tailnet" when the connection goes through this app's own Tailscale node; then
	// TailnetPath says how WireGuard carries it: "direct" (device to device, at TailnetAddr) or
	// "derp" (through Tailscale's relay in region TailnetAddr), "" until it knows.
	Route       string `json:"route,omitempty"`
	TailnetPath string `json:"tailnet_path,omitempty"`
	TailnetAddr string `json:"tailnet_addr,omitempty"`
	// Only from a connected session. This is a discovery hint, not proof of reachability.
	TailnetEndpoint string `json:"tailnet_endpoint,omitempty"`
}

// UnlockEvent reports unlocking the computer's screen.
type UnlockEvent struct {
	Phase     string `json:"phase"` // "working", "done" or "failed"
	Automatic bool   `json:"auto"`  // the saved password was sent on its own
	Message   string `json:"message,omitempty"`
	// WrongPassword: the saved password no longer works, so auto-unlock was turned off.
	WrongPassword bool `json:"wrong_password,omitempty"`
}

// UnlockSettings is what this phone keeps for unlocking the connected computer.
type UnlockSettings struct {
	CanUnlock  bool   `json:"can_unlock"` // the computer supports it (a Mac host)
	Saved      bool   `json:"saved"`      // its login password is saved here, encrypted
	AutoUnlock bool   `json:"auto"`       // and is sent as soon as the computer locks
	LoginUser  string `json:"login_user,omitempty"`
}

// NearbyHost is a computer found on the LAN or Tailscale.
type NearbyHost struct {
	UpgradeForPairing bool   `json:"upgrade_for_pairing,omitempty"`
	HostID            string `json:"host_id"`
	Name              string `json:"name"`
	Endpoint          string `json:"endpoint"`
	Source            string `json:"source"` // "lan" or "tailscale"
	HasGUI            bool   `json:"has_gui"`
}

var stunServers = protocol.DefaultSTUN()

// TermSink takes what the open terminal prints, on a goroutine of the core's own, and hears when
// it closes.
type TermSink interface {
	OnOutput(data []byte)
	OnClosed()
}

// FrameSink takes a window's pictures as they arrive, on a goroutine of the core's own: codec 4
// (HEVC) or 2 (H.264) every picture in order, Annex-B; codec 1 (JPEG) only the newest.
type FrameSink interface {
	OnFrame(windowID int64, codec, width, height int, seq int64, data []byte)
}

// AudioSink takes the computer's sound (SetAudio), on a goroutine of the core's own: one raw
// AAC-LC access unit a call (1024 samples a channel, no ADTS header).
type AudioSink interface {
	OnAudio(sampleRate, channels int, data []byte)
}

// Core is one device's connection to a computer, with its identity.
type Core struct {
	images     clientconn.ClipboardImages
	sessions   *clientconn.Sessions
	splitDone  chan struct{}
	splitOnce  sync.Once
	mic        *Microphone
	expectHost string // the computer the next Connect is for (SetExpectedHost)
	// askToConnect is SetAskToConnect's.
	askToConnect atomic.Bool

	store      *auth.Store
	typingTo   string // the computer keys and text go to, while its connection is made again too
	iconDir    string // where app icons are saved, a folder per computer
	mediaMu    sync.Mutex
	mediaHash  map[string][32]byte // sha256 of last persisted icon/thumbnail per path
	listener   Listener
	deviceName string

	mu          sync.Mutex
	cli         *clientconn.Client
	seq         uint64 // bumped by every Connect and Disconnect; stale dials drop their result
	dialCancel  context.CancelFunc
	state       StateEvent
	watching    bool
	pictureVia  string // last nonempty frame report while watching
	scanner     *discovery.Scanner
	savedRoutes map[string]savedRoute
	scanStop    context.CancelFunc
	clipPullSeq uint64
	clipPullAt  time.Time
	scanLeft    time.Time // when StopDiscovery was last called (resume.go)

	unlockMu         sync.Mutex
	unlockBusy       bool      // a password was sent and its answer hasn't come
	unlockFailedLock bool      // auto-unlock failed during this lock: don't retry until it unlocks
	unlockLastAuto   time.Time // auto-unlock tries at most every few seconds
	unlockAuto       bool      // the attempt in flight was automatic

	termMu sync.Mutex
	term   *clientconn.RemoteTermConn // the open terminal, which follows the connection across reconnects

	sinkMu sync.Mutex
	sink   FrameSink                // pictures of a window without a sink of its own
	sinks  map[uint32]FrameSink     // each window's own, when several show at once
	frames chan protocol.VideoFrame // holds the newest picture for the sink
	video  chan protocol.VideoFrame // H.264 pictures, every one in order

	acctOnce  sync.Once
	acctSess  *accountsession.Session // account.go
	oauth     oauthPending            // oauth.go
	group     *devicegroup.Client
	audioMu   sync.Mutex
	audioOn   bool // the computer's sound is wanted, on this connection and the next ones
	audioSink AudioSink
	audio     chan protocol.VideoFrame

	fwd forwards // ports on this phone carried to ports on a computer (portforward.go)

	videoMu  sync.Mutex
	videoWin map[uint32]*videoState // each window's video, for spotting a lost picture
	codec    string                 // what window streams are asked for: "hevc444", "hevc" or "h264"
	noBoost  bool                   // on a metered network or a relay (SetBoost)
	lockRes  bool                   // keep resolution fixed, drop FPS first when slow (SetLockResolution)
	privacy  bool                   // cover the computer's screens while watching its desktop (SetPrivacy)
	fitExact bool                   // fitW × fitH is the very size (SetDisplaySize)
	fitW     int                    // the screen whole displays are shaped like (SetDisplayFit), points
	fitH     int

	tailnets     *tailnet.Accounts // tailnet.go
	tailnetWatch sync.Once
	wgUnwatch    func()
	sshDir       string // ssh.go
	sshMu        sync.Mutex
	sshSt        *sshconn.Store
	sshS         *sshconn.Link
	sshGen       uint64 // bumped by OpenSSH and CloseSSH: a dial that comes back after either is dropped
	sshPaste     bool   // remote TUI in SSH enabled bracketed paste (\x1b[?2004h)
	sshModeTail  []byte // trailing bytes across SSH reads for mode escape matching

	trail conntrail.Trail // how the last connection went, for ConnectReport

	deskMu       sync.Mutex // desktop.go
	desk         remotedesk.Session
	deskGen      uint64
	deskDisplay  *desktopDisplay
	deskAddr     string // the active VNC/RDP target, for checking the route on resume
	deskPassword string // the password that opened the active desktop, for one-tap unlock/re-auth fill
}

// NewCore opens (or makes) this device's identity in configDir. deviceName is how the device is
// named to the computers and the account it joins, such as "iPhone".
func NewCore(configDir, deviceName string, listener Listener) (*Core, error) {
	store, err := auth.LoadOrCreateStore(configDir, "")
	if err != nil {
		return nil, err
	}
	store.SetDeviceName(deviceName)
	c := &Core{store: store, iconDir: filepath.Join(configDir, "icons"), listener: listener, deviceName: deviceName,
		sshDir: filepath.Join(configDir, "ssh"), tailnets: tailnet.OpenAccounts(filepath.Join(configDir, "tailnet"), tailnet.Hostname(deviceName, store.Identity().DeviceID)),
		state: StateEvent{Phase: PhaseIdle}, frames: make(chan protocol.VideoFrame, 1), video: make(chan protocol.VideoFrame, 120),
		audio: make(chan protocol.VideoFrame, 32)}
	c.initGroup()
	c.sessions = &clientconn.Sessions{}
	c.sessions.Changed = func() { c.emit(EventSessions, c.sessions.List()) }
	go c.pumpAudio()
	go c.pumpFrames(c.frames)
	go c.pumpFrames(c.video)
	return c, nil
}

// DeviceID is this device's ID, the fingerprint of its key.
func (c *Core) DeviceID() string { return c.store.Identity().DeviceID }

func (c *Core) emit(kind string, v any) {
	if c.listener == nil {
		return
	}
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	c.listener.OnEvent(kind, string(b))
}

func (c *Core) setState(s StateEvent) {
	c.mu.Lock()
	c.state = s
	c.mu.Unlock()
	c.emit(EventState, s)
}

// A host ending the session also ends input replay. Network drops keep it for the next dial.
func (c *Core) failConnection(seq uint64, s StateEvent) {
	c.mu.Lock()
	if c.seq != seq {
		c.mu.Unlock()
		return
	}
	c.cli = nil
	if s.ErrorCode == ErrCodeHostDisconnected {
		clientconn.ForgetTyped(c.typingTo)
		c.typingTo = ""
	}
	c.state = s
	c.mu.Unlock()
	c.emit(EventState, s)
}

// StateJSON is the connection's state now, a StateEvent.
func (c *Core) StateJSON() string {
	c.mu.Lock()
	s := c.state
	c.mu.Unlock()
	b, _ := json.Marshal(s)
	return string(b)
}

// Connect connects to a computer on this device's account: endpoints is one endpoint, or several
// separated by commas that race (the first to answer wins). It answers at once; the outcome comes as
// state events. A computer not on the account refuses (ErrCodeNotOnAccount).
func (c *Core) Connect(endpoints string) {
	c.ConnectPreferred(endpoints, "")
}

// ConnectPreferred uses a direct route hint only for a known computer and
// only if the address is already a candidate. The expected host still has
// to authenticate, including when an old address has changed hands.
func (c *Core) ConnectPreferred(endpoints, preferred string) {
	cands := clientconn.DedupeEndpoints(splitList(endpoints))
	c.mu.Lock()
	expect := c.expectHost
	c.mu.Unlock()
	if !c.askToConnect.Load() {
		cands = clientconn.ResumeEndpoints(cands, expect, c.group)
	} else if c.group != nil && securechan.IsHostID(expect) {
		cands = c.group.WithRelay(cands, expect)
	}
	if len(cands) == 0 {
		ep := c.sessions.Endpoint(expect)
		if ep == "" {
			c.setState(StateEvent{Phase: PhaseFailed, ErrorCode: ErrCodeNetwork, ErrorMessage: "没有可用的地址"})
			return
		}
		cands = []string{ep}
	}
	seq, ctx := c.begin()
	if expect != "" {
		c.trail.Begin(expect)
	} else {
		c.trail.Begin(strings.Join(cands, ","))
	}
	c.setState(StateEvent{Phase: PhaseConnecting, Endpoint: cands[0]})
	if expect == "" || !slices.Contains(cands, preferred) {
		preferred = ""
	}
	if c.sessions.Has(expect) {
		go c.dial(ctx, seq, cands[0], cands, expect, "", nil)
		return
	}
	c.mu.Lock()
	route := c.savedRoutes[expect]
	c.mu.Unlock()
	cands, resolve := route.candidates(cands, tailnet.ResolveMagicDNS)
	go c.race(ctx, seq, cands, expect, preferred, resolve)
}

func warmCandidate(cands []string, preferred string) string {
	first := ""
	for _, ep := range cands {
		addr, ok := clientconn.DialAddr(ep)
		if !ok || wgnet.Usable(addr) {
			continue
		}
		host, _, _ := net.SplitHostPort(addr)
		if !tailnet.IsTailnetHost(host) {
			continue
		}
		if ep == preferred {
			return addr
		}
		if first == "" {
			first = addr
		}
	}
	return first
}

// race hands the first ready transport to the only application handshake.
func (c *Core) race(ctx context.Context, seq uint64, cands []string, expect, preferred string, resolve func(context.Context) string) {
	began := time.Now()
	// Foreground auto-connect also comes through here. Warm one tailnet
	// address in parallel with LAN even if the last session only used DERP.
	if expect != "" {
		if addr := warmCandidate(cands, preferred); addr != "" {
			go tailnet.WarmDirect(ctx, addr)
		}
	}
	ep, preConn := clientconn.RaceTransport(ctx, cands, clientconn.RaceOptions{
		Preferred: preferred, ExpectedHostID: expect, Store: c.store, Resolve: resolve,
	})
	if !c.current(seq) {
		if preConn != nil {
			preConn.Close()
		}
		return
	}
	log.Printf("[mobilecore] connect %v: trying %s, after %d ms (reached: %v)", cands, ep, time.Since(began).Milliseconds(), preConn != nil)
	if preConn == nil {
		c.trail.NoAnswer(cands, time.Since(began))
	}
	c.dial(ctx, seq, ep, cands, expect, "", preConn)
}

// ConnectReport returns the latest connection history for optional feedback logs, or "" before any attempt.
func (c *Core) ConnectReport() string {
	return c.trail.Report(func(s string) string { return s }, tailnet.Current().State == tailnet.StateRunning)
}

// Disconnect closes the connection, or stops one being made.
func (c *Core) Disconnect() {
	c.images.Outgoing.Cancel()
	c.mu.Lock()
	c.seq++
	cancel := c.dialCancel
	c.dialCancel = nil
	cli := c.cli
	mic := c.mic
	c.mic = nil
	c.cli = nil
	left := c.typingTo
	c.typingTo = ""
	c.mu.Unlock()
	if mic != nil {
		mic.Close()
	}
	c.CloseTerminal()
	clientconn.ForgetTyped(left)
	if cancel != nil {
		cancel()
	}
	if cli != nil {
		cli.Disconnect()
	}
	c.setState(StateEvent{Phase: PhaseIdle})
}

// begin retains an authenticated computer when the user switches targets.
// A reconnect to the same computer keeps its terminal binding.
func (c *Core) begin() (uint64, context.Context) {
	ctx, cancel := context.WithCancel(context.Background())
	c.mu.Lock()
	c.seq++
	seq := c.seq
	oldCancel := c.dialCancel
	c.dialCancel = cancel
	cli := c.cli
	c.cli = nil
	mic := c.mic
	c.mic = nil
	switching := c.typingTo != "" && c.typingTo != c.expectHost
	if switching {
		c.typingTo = ""
	}
	c.mu.Unlock()
	if oldCancel != nil {
		oldCancel()
	}
	if mic != nil {
		mic.Close()
	}
	if switching {
		c.images.Outgoing.Cancel()
		c.CloseTerminal()
		c.SetAudio(false)
		c.sinkMu.Lock()
		c.sinks = nil
		c.sink = nil
		c.sinkMu.Unlock()
	}
	if cli != nil {
		c.sessions.Keep(cli)
	}
	return seq, ctx
}

func (c *Core) current(seq uint64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.seq == seq
}

// tailnetFallback is a Tailscale address among cands to try when ep, on the local network, refuses
// the phone: a computer knows whose device it is only over Tailscale, and trusts it on the local
// network too after that first time.
func tailnetFallback(cands []string, ep string) string {
	if overlay(ep) {
		return ""
	}
	for _, c := range cands {
		if c != ep && devicegroup.Target(c) == "" && overlay(c) {
			return c
		}
	}
	return ""
}

// SetAskToConnect says whether connections made from now on may have a computer that doesn't know this
// device ask its person to let it in. On only for one the user picked: never for one the app makes by
// itself, which would put a question on a screen nobody here is thinking of.
func (c *Core) SetAskToConnect(on bool) { c.askToConnect.Store(on) }

// SetExpectedHost says which computer the next Connect is for, by its ID: any other that answers at
// its address is refused, whatever it calls itself, for only the computer has the key the ID is made
// from. "" (an address typed in), or a list entry's ID that isn't a computer's, expects none.
func (c *Core) SetExpectedHost(hostID string) {
	if !securechan.IsHostID(hostID) {
		hostID = ""
	}
	c.mu.Lock()
	c.expectHost = hostID
	c.mu.Unlock()
}

// refusedWait is how long Tailscale is tried after the computer answered on the local network and refused:
// it is right there, so asking its person beats waiting for a far relay.
const refusedWait = 8 * time.Second

// dial connects to endpoint. refusedAt is the computer's address on the local network when it refused the
// device there, and endpoint is the try over Tailscale that follows.
func (c *Core) dial(ctx context.Context, seq uint64, endpoint string, cands []string, expect, refusedAt string, preConn *clientconn.Prepared) {
	var cli *clientconn.Client
	fallback := tailnetFallback(cands, endpoint)
	picked := c.askToConnect.Load()
	began := time.Now()
	dialTimeout, tcpTimeout := clientconn.Patience(endpoint, len(clientconn.DedupeEndpoints(cands)) > 1, preConn != nil)
	if refusedAt != "" {
		dialTimeout = refusedWait
	}
	// The reader starts before Connect returns. Publish the initial state before
	// processing even an immediate disconnect from the host.
	ready := make(chan struct{})
	defer close(ready)
	cli, snap, err := clientconn.Connect(clientconn.ConnectOptions{
		ClipboardImages: &c.images,
		Sessions:        c.sessions,
		RetainedOnly:    c.splitDone != nil,
		Context:         ctx,
		DialTimeout:     dialTimeout,
		TCPTimeout:      tcpTimeout,
		AskApproval:     picked,
		UserInitiated:   picked,
		ExpectedHostID:  expect,
		OnApproval: func(code string, h protocol.HostInfo) {
			if c.current(seq) {
				c.setState(StateEvent{Phase: PhaseConnecting, Endpoint: endpoint, Host: h, ApprovalCode: code})
			}
		},
		Endpoint:            endpoint,
		Store:               c.store,
		ICEServers:          stunServers,
		Prepared:            preConn,
		RTTOnAsk:            true,
		QueueStreamControls: true,
		Callbacks: clientconn.Callbacks{
			OnSnapshot: func(s protocol.StateSnapshot) {
				if c.current(seq) {
					c.noteHost(s.Host)
					c.emit(EventSnapshot, s)
					if c.splitDone == nil {
						c.maybeAutoUnlock(s.Host)
					}
				}
			},
			OnUnlockResult: func(r protocol.UnlockHostResult) {
				if c.current(seq) {
					c.unlockResult(r)
				}
			},
			OnVideoFrame: func(vf protocol.VideoFrame) {
				if c.current(seq) {
					c.offerFrame(vf)
				}
			},
			OnAudio: func(vf protocol.VideoFrame) {
				if c.current(seq) {
					c.offerAudio(vf)
				}
			},
			OnTermExit: func(n protocol.TermExitNotice) {
				if c.current(seq) {
					c.emit(EventTermExit, n)
				}
			},
			OnFileProgress: func(id string, sent, total int64) {
				if c.current(seq) {
					c.emit(EventFileProgress, map[string]any{"upload_id": id, "sent": sent, "total": total})
				}
			},
			OnStreamStats: func(st protocol.StreamStats) {
				if c.current(seq) {
					if st.FPS > 0 && st.Via != "" {
						c.syncP2P(seq, st.Via)
					}
					c.trail.Saw(expect, st.AppVersion)
					c.emit(EventStreamStats, st)
				}
			},
			OnArranging: func(a protocol.Arranging) {
				if c.current(seq) {
					c.emit(EventArranging, a)
				}
			},
			OnWindowGone: func(g protocol.WindowGone) {
				if c.current(seq) {
					c.emit(EventWindowGone, g)
				}
			},
			OnTextFocus: func(t protocol.TextFocus) {
				if c.current(seq) {
					c.emit(EventTextFocus, t)
				}
			},
			OnPointerShape: func(p protocol.PointerShape) {
				if c.current(seq) {
					c.emit(EventPointerShape, p)
				}
			},
			OnClipboardImage: func(data []byte) {
				c.mu.Lock()
				id, ok := c.state.Host.HostID, c.seq == seq && c.state.Phase == PhaseConnected
				c.mu.Unlock()
				if ok && id != "" {
					c.emit(EventClipboard, map[string]any{"host_id": id, "image_png": data})
				}
			},
			OnClipboard: func(text string, chat bool) {
				if c.current(seq) {
					c.emit(EventClipboard, protocol.ClipboardPayload{Text: text, Chat: chat})
				}
			},
			OnFileOffer: func(o protocol.FileOffer) {
				if c.current(seq) {
					c.emit(EventFileOffer, o)
				}
			},
			OnAppList: func(l protocol.AppList) {
				if c.current(seq) {
					c.emit(EventAppList, l)
				}
			},
			OnError: func(code, message string) {
				if c.current(seq) && (code == "privacy_failed" || code == "space_failed" || code == "launch_failed" || code == "stream_start_failed") {
					c.emit(EventNotice, map[string]string{"code": code, "message": message})
				}
			},
			OnAppIcon: func(ic protocol.AppIcon) {
				if c.current(seq) {
					c.saveIcon(ic)
				}
			},
			OnThumbnail: func(th protocol.WindowThumbnail) {
				if c.current(seq) {
					c.saveThumbnail(th)
				}
			},
			OnRTT: func(ms int64) {
				if c.current(seq) {
					c.emit(EventRTT, map[string]int64{"ms": ms})
				}
			},
			OnBeat: func() {
				if c.current(seq) {
					c.refreshRoute()
				}
			},
			OnDirect: func(r transport.DirectReport) {
				if c.current(seq) {
					c.trail.Direct(r)
				}
			},
			OnRTCState: func(bool) {
				c.syncP2P(seq, "")
			},
			OnDisconnect: func(err error) {
				<-ready
				if !c.current(seq) {
					return
				}
				s := StateEvent{Phase: PhaseFailed, Endpoint: endpoint, Host: c.host()}
				if errors.Is(err, clientconn.ErrHostDisconnected) {
					s.ErrorCode, s.ErrorDetail, s.ErrorMessage, s.UpdateTarget = classify(err)
				} else {
					if err != nil {
						log.Printf("[mobilecore] connection to %s lost: %v", endpoint, err) // no words for the user
					}
					c.trail.Lost(s.Host.HostID, endpoint, err)
					s.ErrorCode, s.ErrorMessage = ErrCodeLost, "连接已断开"
				}
				c.failConnection(seq, s)
			},
		},
	})
	if cli != nil {
		endpoint = cli.Endpoint()
	}
	if !c.current(seq) {
		if cli != nil {
			_ = cli.Close()
		}
		return
	}
	if err != nil {
		log.Printf("[mobilecore] connect %s: %v", endpoint, err)
		c.trail.Tried(endpoint, time.Since(began), err)
		code, detail, msg, updateTarget := classify(err)
		// Another computer has this address now (or pretends to): the one picked may be at the others.
		if rest := without(cands, endpoint); code == ErrCodeWrongHost && len(rest) > 0 {
			c.race(ctx, seq, rest, expect, "", nil)
			return
		}
		// Refused by the computer (the phone is on none of its accounts), or not reached at all
		// (the phone is away from that network): Tailscale is tried next.
		if (code == ErrCodeNotOnAccount || code == ErrCodeDenied || code == ErrCodeNetwork) && fallback != "" && c.current(seq) {
			log.Printf("[mobilecore] trying %s over Tailscale", fallback)
			refused := ""
			if code != ErrCodeNetwork {
				refused = endpoint
				c.setState(StateEvent{Phase: PhaseConnecting, Endpoint: fallback, Host: snap.Host})
			}
			c.dial(ctx, seq, fallback, nil, expect, refused, nil)
			return
		}
		// Refused at an address that isn't its local one (the Tailscale app on both, say): there a
		// computer asks nobody. On the local network its person can say yes.
		if at := lanAddress(refusedAt, cands, endpoint); at != "" && code == ErrCodeNotOnAccount && c.askToConnect.Load() {
			log.Printf("[mobilecore] refused at %s; asking at %s", endpoint, at)
			c.setState(StateEvent{Phase: PhaseConnecting, Endpoint: at})
			c.dial(ctx, seq, at, nil, expect, "", nil)
			return
		}
		// The computer is there on the local network and only Tailscale doesn't get through: that is no
		// network failure, which would be tried again and again without a word. Its person can say yes.
		if refusedAt != "" && code == ErrCodeNetwork {
			if c.askToConnect.Load() {
				log.Printf("[mobilecore] Tailscale doesn't get through; asking at %s", refusedAt)
				c.setState(StateEvent{Phase: PhaseConnecting, Endpoint: refusedAt})
				c.dial(ctx, seq, refusedAt, nil, expect, "", nil)
				return
			}
			endpoint, code, detail, msg = refusedAt, ErrCodeDenied, ErrDetailApprovalRequired, "Tailscale 无法连通；局域网连接尚未获电脑授权"
		}
		c.failConnection(seq, StateEvent{Phase: PhaseFailed, Endpoint: endpoint, Host: snap.Host, ErrorCode: code, ErrorDetail: detail, ErrorMessage: msg, UpdateTarget: updateTarget})
		return
	}
	log.Printf("[mobilecore] signed in to %s after %d ms", endpoint, time.Since(began).Milliseconds())
	c.trail.Connected(endpoint, snap.Host.HostID, "", time.Since(began))
	c.mu.Lock()
	if c.seq != seq {
		c.mu.Unlock()
		_ = cli.Close()
		return
	}
	c.cli = cli
	c.watching, c.pictureVia = false, ""
	c.typingTo = snap.Host.HostID
	c.mu.Unlock()
	c.termMu.Lock()
	if c.term != nil {
		_ = c.term.Rebind(cli) // the open terminal carries on over the new connection
	}
	c.termMu.Unlock()
	c.audioMu.Lock()
	if c.audioOn {
		_ = cli.StartAudio() // sound was on: it carries on over the new connection
	}
	c.audioMu.Unlock()
	c.unlockMu.Lock()
	c.unlockBusy, c.unlockFailedLock = false, false
	c.unlockMu.Unlock()
	st := StateEvent{Phase: PhaseConnected, Endpoint: endpoint, Host: snap.Host, P2P: cli.IsRTCConnected()}
	st.TailnetEndpoint = systemTailnetEndpoint(snap.Host)
	if nodeEndpoint(endpoint) && cli.Route() != "wireguard" {
		st.TailnetEndpoint = endpoint
	}
	withRoute(&st, cli)
	c.emit(EventPointerShape, protocol.PointerShape{}) // the last computer's; an older one never sends its own
	c.setState(st)
	cli.ResumeClipboardImage()
	c.syncP2P(seq, "") // WebRTC can finish while the initial state is being published.
	if st.TailnetEndpoint != "" {
		go c.learnMagicDNS(ctx, seq, snap.Host.HostID, st.TailnetEndpoint)
	}
	c.emit(EventSnapshot, snap)
	if c.splitDone == nil {
		c.maybeAutoUnlock(snap.Host)
	}
}

// classify turns a failed dial into structured error codes and words for the user.
func classify(err error) (code, detail, message, updateTarget string) {
	var denied *clientconn.ErrPairingDenied
	var authErr *clientconn.ErrAuthFailed
	switch {
	case errors.Is(err, clientconn.ErrGroupSyncPending):
		return ErrCodeNetwork, "", err.Error(), ""
	case errors.Is(err, clientconn.ErrHostDisconnected):
		return ErrCodeHostDisconnected, "", clientconn.ErrHostDisconnected.Error(), ""
	case errors.Is(err, clientconn.ErrSelfConnect):
		return ErrCodeSelf, "", "无法连接并控制本机自身", ""
	case errors.Is(err, securechan.ErrLegacy):
		return ErrCodeUpgradeRequired, "", "请在远端电脑上从官网下载并安装最新版 SnowRemote，再重新连接。", UpdateTargetHost
	case errors.Is(err, clientconn.ErrHandshakeSealed):
		return ErrCodeDenied, ErrDetailVerifyFailed, "连接安全校验未通过，请检查电脑和手机上的 SnowRemote 是否已更新。", ""
	case errors.Is(err, securechan.ErrHostIDMismatch):
		return ErrCodeWrongHost, "", "该地址响应的设备与目标电脑身份不符，已中止连接", ""
	case errors.As(err, &denied):
		switch denied.Code {
		case protocol.DenyReasonHostUpgrade:
			return ErrCodeUpgradeRequired, "", denied.Reason, UpdateTargetHost
		case protocol.DenyReasonClientUpgrade:
			return ErrCodeUpgradeRequired, "", denied.Reason, UpdateTargetClient
		case protocol.DenyReasonVerifyFailed:
			msg := denied.Reason
			if msg == "" {
				msg = "连接安全校验未通过，请检查电脑和手机上的 SnowRemote 是否已更新。"
			}
			return ErrCodeDenied, ErrDetailVerifyFailed, msg, ""
		case protocol.DenyReasonApprovalRequired:
			msg := denied.Reason
			if msg == "" {
				msg = "电脑未授权连接。请确认两端登录同一账号，或更新电脑端后在同一局域网内重新连接。"
			}
			return ErrCodeDenied, ErrDetailApprovalRequired, msg, ""
		default:
			return ErrCodeDenied, denied.Code, denied.Reason, ""
		}
	case errors.Is(err, clientconn.ErrPINRequired), errors.As(err, &authErr):
		d := ErrDetailApprovalRequired
		if authErr != nil && authErr.Code != "" {
			d = authErr.Code
		}
		return ErrCodeNotOnAccount, d, "请登录同一账号，或在同一局域网内重新连接并在电脑上点「允许」。若没有弹窗，请更新电脑端。", ""
	}
	if dialKind := clientconn.ClassifyDialError(err); dialKind != "" {
		return ErrCodeNetwork, dialKind, clientconn.DialErrorMessage(dialKind), ""
	}
	return ErrCodeNetwork, "", "无法连接电脑：" + err.Error(), ""
}

// overlay: ep is reached through one of this app's own networks (Tailscale or WireGuard), where a
// computer knows the phone is the user's own.
func overlay(ep string) bool {
	return devicegroup.Target(ep) != "" || tailnet.Usable(ep) || wgnet.Usable(ep)
}

// lanAddress is the computer's address on the local network to ask at when endpoint, which isn't on it,
// refused the phone: refusedAt, where it was before Tailscale was tried, or one of cands. "" when
// there is none.
func lanAddress(refusedAt string, cands []string, endpoint string) string {
	if onLocal(endpoint) {
		return ""
	}
	for _, c := range append([]string{refusedAt}, cands...) {
		if c != endpoint && onLocal(c) {
			return c
		}
	}
	return ""
}

// onLocal reports whether ep is an address of a home or office network.
func onLocal(ep string) bool {
	host, _, err := net.SplitHostPort(ep)
	if err != nil {
		return false
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	ip = ip.Unmap()
	return (ip.IsPrivate() || ip.IsLinkLocalUnicast()) && !tailnet.IsTailnetHost(ip.String())
}

// untried is the address to dial when no candidate answered a quick probe: one on this app's own
// network (Tailscale or WireGuard) first. Away from home the computer's local address can't answer,
// while over a phone network Tailscale's first packets may go through a relay far away and only
// make it with the longer wait of a real connection.
func untried(cands []string, onOverlay func(string) bool) string {
	for _, c := range cands {
		if onOverlay(c) {
			return c
		}
	}
	return cands[0]
}

func without(cands []string, ep string) []string {
	var out []string
	for _, c := range cands {
		if c != ep {
			out = append(out, c)
		}
	}
	return out
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// RefreshState asks the computer for its windows and terminals again.
func (c *Core) RefreshState() {
	if cli := c.client(); cli != nil {
		_ = cli.RefreshState()
	}
}

// MeasureLatency times the way to the computer once; EventRTT brings the result. It also happens on
// connecting, on coming back to the app, when the way there changes and, every few seconds, while a
// picture is watched, and not otherwise.
func (c *Core) MeasureLatency() {
	if cli := c.client(); cli != nil {
		go cli.MeasureRTT()
	}
}

// noteHost keeps the computer's latest description in the state (a snapshot's host changes, such
// as locking, don't come as state events).
func (c *Core) noteHost(h protocol.HostInfo) {
	c.mu.Lock()
	if c.state.Phase == PhaseConnected && h.HostID != "" {
		c.state.Host = h
	}
	c.mu.Unlock()
	if !h.ScreenLocked {
		c.unlockMu.Lock()
		c.unlockFailedLock = false // a new lock gets a fresh try
		c.unlockMu.Unlock()
	}
}

func (c *Core) host() protocol.HostInfo {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state.Host
}

// UnlockSettingsJSON is UnlockSettings for the connected computer.
func (c *Core) UnlockSettingsJSON() string {
	h := c.host()
	auto, saved := false, false
	if h.HostID != "" {
		auto, saved = c.store.GetUnlockMeta(h.HostID)
	}
	b, _ := json.Marshal(UnlockSettings{CanUnlock: h.CanUnlock, Saved: saved, AutoUnlock: auto && saved, LoginUser: h.LoginUser})
	return string(b)
}

// Unlock sends the computer's login password, encrypted for it alone, to wake and unlock its
// screen; with save the computer keeps the password sealed and this phone only the key to it, and
// with auto that key is sent on its own whenever the computer locks (autoUnlock). When the screen
// isn't locked, it only checks the password.
func (c *Core) Unlock(password string, save, autoUnlock bool) error {
	cli := c.client()
	if cli == nil {
		return errors.New("没有连接电脑")
	}
	if password == "" {
		return errors.New("请输入电脑的登录密码")
	}
	h := c.host()
	return c.sendUnlock(func() error { return cli.UnlockHost(password, !h.ScreenLocked, save && h.HostID != "", autoUnlock) }, !h.ScreenLocked, false)
}

// UnlockWithSaved unlocks with the password saved for the connected computer. It reports false
// when none is saved.
func (c *Core) UnlockWithSaved() bool {
	cli := c.client()
	h := c.host()
	if cli == nil || h.HostID == "" {
		return false
	}
	if _, saved := c.store.GetUnlockMeta(h.HostID); !saved {
		return false
	}
	c.unlockMu.Lock()
	c.unlockFailedLock = false
	c.unlockMu.Unlock()
	_ = c.sendUnlock(func() error { _, err := cli.UnlockSaved(false); return err }, false, false)
	return true
}

// SetAutoUnlock turns sending the saved password on its own on or off.
func (c *Core) SetAutoUnlock(on bool) {
	if h := c.host(); h.HostID != "" {
		_ = c.store.SetAutoUnlock(h.HostID, on)
		if on {
			c.maybeAutoUnlock(h)
		}
	}
}

// ForgetUnlock deletes the password saved for the connected computer.
func (c *Core) ForgetUnlock() {
	if h := c.host(); h.HostID != "" {
		_ = c.store.DeleteUnlockCredential(h.HostID)
	}
}

func (c *Core) sendUnlock(send func() error, verifyOnly, automatic bool) error {
	c.unlockMu.Lock()
	c.unlockBusy, c.unlockAuto = true, automatic
	c.unlockMu.Unlock()
	msg := "正在唤醒屏幕并解锁电脑…"
	if verifyOnly {
		msg = "正在核对电脑的登录密码…"
	}
	c.emit(EventUnlock, UnlockEvent{Phase: "working", Automatic: automatic, Message: msg})
	if err := send(); err != nil {
		c.unlockMu.Lock()
		c.unlockBusy = false
		c.unlockMu.Unlock()
		c.emit(EventUnlock, UnlockEvent{Phase: "failed", Automatic: automatic, Message: err.Error()})
		return err
	}
	return nil
}

// maybeAutoUnlock sends the saved password when the computer is locked and auto-unlock is on, at
// most every few seconds and not again during a lock it already failed on.
func (c *Core) maybeAutoUnlock(h protocol.HostInfo) {
	if !h.ScreenLocked || !h.CanUnlock || h.HostID == "" {
		return
	}
	c.unlockMu.Lock()
	if c.unlockBusy || c.unlockFailedLock || time.Since(c.unlockLastAuto) < 8*time.Second {
		c.unlockMu.Unlock()
		return
	}
	auto, saved := c.store.GetUnlockMeta(h.HostID)
	if !saved || !auto {
		c.unlockMu.Unlock()
		return
	}
	c.unlockLastAuto = time.Now()
	c.unlockMu.Unlock()
	if cli := c.client(); cli != nil {
		_ = c.sendUnlock(func() error { _, err := cli.UnlockSaved(false); return err }, false, true)
	}
}

func (c *Core) unlockResult(r protocol.UnlockHostResult) {
	c.unlockMu.Lock()
	automatic := c.unlockAuto
	c.unlockBusy = false
	c.unlockFailedLock = !r.Success // a success clears an earlier failure: the next lock gets a try
	c.unlockMu.Unlock()
	ev := UnlockEvent{Phase: "done", Automatic: automatic, Message: r.Message}
	if !r.Success {
		ev.Phase = "failed"
		if strings.Contains(r.Message, "密码不正确") || strings.Contains(r.Message, "密码错误") {
			ev.Message = "密码错误，请重试"
			ev.WrongPassword = true
			if h := c.host(); h.HostID != "" {
				_ = c.store.SetAutoUnlock(h.HostID, false) // don't keep sending a wrong password
			}
		} else if strings.Contains(r.Message, "仍处于锁屏状态") {
			ev.Message = "未能解锁，请重试"
		}
	}
	c.emit(EventUnlock, ev)
	if r.Success {
		c.RefreshState()
	}
}

// CreateTerminal starts a terminal session on the computer: presetID is "shell" or an AI CLI's app
// ID. It shows up in the next snapshot's sessions.
func (c *Core) CreateTerminal(presetID, title string, cols, rows int) {
	if cli := c.client(); cli != nil {
		_ = cli.CreateTerm(protocol.TermCreateRequest{PresetID: presetID, Title: title, Cols: uint16(cols), Rows: uint16(rows)})
	}
}

// KillTerminal ends a terminal session on the computer.
func (c *Core) KillTerminal(sessionID string) {
	if cli := c.client(); cli != nil {
		_ = cli.KillTerm(sessionID)
	}
}

// OpenTerminal attaches to a terminal session, closing the one open before: what it prints goes to
// sink, starting with what it printed recently.
func (c *Core) OpenTerminal(sessionID string, cols, rows int, sink TermSink) error {
	cli := c.client()
	if cli == nil {
		return errors.New("没有连接电脑")
	}
	c.CloseTerminal()
	rc, err := cli.OpenTermConn(sessionID, uint16(cols), uint16(rows))
	if err != nil {
		return err
	}
	c.termMu.Lock()
	c.term = rc
	c.termMu.Unlock()
	go func() {
		buf := make([]byte, 32*1024)
		for {
			n, err := rc.Read(buf)
			if n > 0 && sink != nil {
				sink.OnOutput(append([]byte(nil), buf[:n]...))
			}
			if err != nil {
				if sink != nil {
					sink.OnClosed()
				}
				return
			}
		}
	}()
	return nil
}

// TerminalWrite types into the open terminal.
func (c *Core) TerminalWrite(data []byte) {
	c.termMu.Lock()
	rc := c.term
	c.termMu.Unlock()
	if rc != nil {
		_, _ = rc.Write(data)
	}
}

// SendVoice says a recording (the file at path, m4a) to the agent in a terminal, and says whether
// the agent took it: false means it can't hear and wants SendVoiceText.
func (c *Core) SendVoice(sessionID, path string) (bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	return c.sendVoice(protocol.AgentVoice{SessionID: sessionID, Audio: data, Format: "m4a"})
}

// SendVoiceText sends what was said, as text, to the agent in a terminal.
func (c *Core) SendVoiceText(sessionID, text string) error {
	_, err := c.sendVoice(protocol.AgentVoice{SessionID: sessionID, Text: text})
	return err
}

// SendVoiceToWindow types what was said into the text box with the focus in a window or display, and
// presses Enter when submit is set. It returns "sent" (Enter pressed), "typed", or "unsure": the
// computer can't tell whether a text box has the focus and typed nothing; force types anyway.
func (c *Core) SendVoiceToWindow(windowID int64, text string, submit, force bool) (string, error) {
	res, err := c.voice(protocol.AgentVoice{WindowID: uint32(windowID), Text: text, Submit: submit, Force: force})
	switch {
	case err != nil:
		return "", err
	case res.Unsure:
		return "unsure", nil
	case res.Submitted:
		return "sent", nil
	}
	return "typed", nil
}

// Skydive controls the Mac's composer without sending keystrokes to the desktop.
func (c *Core) Skydive(action, text string) error {
	_, err := c.voice(protocol.AgentVoice{Skydive: action, Text: text})
	return err
}

func (c *Core) sendVoice(v protocol.AgentVoice) (bool, error) {
	res, err := c.voice(v)
	return res.OK, err
}

func (c *Core) voice(v protocol.AgentVoice) (protocol.AgentVoiceResult, error) {
	cli := c.client()
	if cli == nil {
		return protocol.AgentVoiceResult{}, errors.New("还没有连接电脑")
	}
	v.ID = rand.Text()
	return cli.SendAgentVoice(v)
}

// TerminalResize tells the open terminal its size in characters.
func (c *Core) TerminalResize(cols, rows int) {
	c.termMu.Lock()
	rc := c.term
	c.termMu.Unlock()
	if rc != nil && cols > 0 && rows > 0 {
		_ = rc.Resize(cols, rows)
	}
}

// CloseTerminal detaches from the open terminal; its session keeps running on the computer.
func (c *Core) CloseTerminal() {
	c.termMu.Lock()
	rc := c.term
	c.term = nil
	c.termMu.Unlock()
	if rc != nil {
		_ = rc.Close()
	}
}

// SetFrameSink sets (or, with nil, clears) where windows' pictures go.
func (c *Core) SetFrameSink(s FrameSink) {
	c.sinkMu.Lock()
	c.sink = s
	c.sinkMu.Unlock()
}

// SetWindowSink sets (or, with nil, clears) where one window's pictures go, for showing several
// windows at once.
func (c *Core) SetWindowSink(windowID int64, s FrameSink) {
	c.sinkMu.Lock()
	if c.sinks == nil {
		c.sinks = map[uint32]FrameSink{}
	}
	if s == nil {
		delete(c.sinks, uint32(windowID))
	} else {
		c.sinks[uint32(windowID)] = s
	}
	c.sinkMu.Unlock()
}

type videoState struct {
	seq      uint32 // the last picture passed on
	wait     bool   // a picture was lost: pass nothing on until a keyframe
	keyAsked time.Time
}

// videoOf is the window's video state (videoMu held).
func (c *Core) videoOf(windowID uint32) *videoState {
	if c.videoWin == nil {
		c.videoWin = map[uint32]*videoState{}
	}
	v := c.videoWin[windowID]
	if v == nil {
		v = &videoState{wait: true}
		c.videoWin[windowID] = v
	}
	return v
}

// offerFrame keeps only the newest picture: a phone that can't keep up skips pictures rather
// than falling behind.
func (c *Core) offerFrame(vf protocol.VideoFrame) {
	data := append([]byte(nil), vf.Data...) // the connection reuses its buffers
	vf.Data = data
	if protocol.IsVideo(vf.Codec) {
		c.offerVideo(vf)
		return
	}
	select {
	case c.frames <- vf:
		return
	default:
	}
	select {
	case <-c.frames:
	default:
	}
	select {
	case c.frames <- vf:
	default:
	}
}

// offerVideo passes H.264 pictures on in order. Each builds on the one before, so after a gap
// (lost on the way, or the phone falling behind) nothing more can be decoded until a keyframe:
// ask for one and wait for it.
func (c *Core) offerVideo(vf protocol.VideoFrame) {
	key := protocol.VideoIsKeyframe(vf.Codec, vf.Data)
	c.videoMu.Lock()
	v := c.videoOf(vf.WindowID)
	gap := v.seq != 0 && vf.FrameSeq != v.seq+1
	v.seq = vf.FrameSeq
	if gap && !key {
		v.wait = true
	}
	if v.wait && !key {
		c.videoMu.Unlock()
		c.RequestWindowKeyframe(int64(vf.WindowID))
		return
	}
	v.wait = false
	select {
	case c.video <- vf:
		c.videoMu.Unlock()
	default:
		v.wait = true // the decoder is far behind: start again from a keyframe
		c.videoMu.Unlock()
		c.RequestWindowKeyframe(int64(vf.WindowID))
	}
}

// SetStreamCodec picks the video for the next StartStream: "hevc444" (full colour detail, sharper
// coloured text), "hevc" (the default) or "h264". Computers without it send what they have.
func (c *Core) SetStreamCodec(codec string) {
	c.videoMu.Lock()
	c.codec = codec
	c.videoMu.Unlock()
}

// SetDisplayFit asks for whole displays shaped like a screen of width × height points (the
// phone's picture area): the computer shows the display through a virtual screen of that shape.
// Zero shows displays as they are. It goes with the next StartStream or UpdateStream.
func (c *Core) SetDisplayFit(width, height int) { c.setFit(width, height, false) }

// SetDisplaySize asks for whole displays at a resolution the user picked, width × height points,
// in place of SetDisplayFit's shape. It goes with the next StartStream or UpdateStream.
func (c *Core) SetDisplaySize(width, height int) { c.setFit(width, height, true) }

func (c *Core) setFit(width, height int, exact bool) {
	if width <= 0 || height <= 0 {
		width, height = 0, 0
	}
	c.videoMu.Lock()
	c.fitW, c.fitH, c.fitExact = width, height, exact
	c.videoMu.Unlock()
}

// SetBoost says whether the computer may send far more than usual (sharper, up to 120 pictures a
// second) while the network has room: not on a metered network or through a relay. It goes with the
// next start or update of a stream.
func (c *Core) SetBoost(on bool) {
	c.videoMu.Lock()
	c.noBoost = !on
	c.videoMu.Unlock()
}

// SetLockResolution keeps native resolution fixed on slow connections and drops frame rate first so
// text never blurs (原画). It goes with the next start or update of a stream.
func (c *Core) SetLockResolution(on bool) {
	c.videoMu.Lock()
	c.lockRes = on
	c.videoMu.Unlock()
}

// SetPrivacy asks the computer to cover its own screens while the phone watches its whole
// desktop (隐私屏保). It goes with the next StartStream or UpdateStream.
func (c *Core) SetPrivacy(on bool) {
	c.videoMu.Lock()
	c.privacy = on
	c.videoMu.Unlock()
}

// displayFit hands the shape asked for to the connection, before a stream request.
func (c *Core) displayFit(cli *clientconn.Client) {
	c.videoMu.Lock()
	w, h, exact, priv, boost, lockRes := c.fitW, c.fitH, c.fitExact, c.privacy, !c.noBoost, c.lockRes
	c.videoMu.Unlock()
	if exact {
		cli.SetDisplaySize(w, h)
	} else {
		cli.SetDisplayFit(w, h)
	}
	cli.SetInteractivePrivacy(runtime.GOOS == "android" && priv)
	cli.SetPrivacy(priv)
	cli.SetBoost(boost)
	cli.SetLockResolution(lockRes)
}

// RequestKeyframe asks the computer for a keyframe of every window shown, after the phone failed
// to decode a picture.
func (c *Core) RequestKeyframe() { c.RequestWindowKeyframe(0) }

// RequestWindowKeyframe asks for a keyframe of one window (0: all), at most a few times a second.
func (c *Core) RequestWindowKeyframe(windowID int64) {
	c.videoMu.Lock()
	v := c.videoOf(uint32(windowID))
	if time.Since(v.keyAsked) < 300*time.Millisecond {
		c.videoMu.Unlock()
		return // one is on its way
	}
	v.keyAsked = time.Now()
	c.videoMu.Unlock()
	if cli := c.client(); cli != nil {
		_ = cli.RequestKeyframe(uint32(windowID))
	}
}

func (c *Core) pumpFrames(frames chan protocol.VideoFrame) {
	for {
		var vf protocol.VideoFrame
		select {
		case <-c.splitDone:
			return
		case f, ok := <-frames:
			if !ok {
				return
			}
			vf = f
		}
		c.sinkMu.Lock()
		s := c.sinks[vf.WindowID]
		if s == nil {
			s = c.sink
		}
		c.sinkMu.Unlock()
		if s != nil {
			s.OnFrame(int64(vf.WindowID), int(vf.Codec), int(vf.Width), int(vf.Height), int64(vf.FrameSeq), vf.Data)
		}
	}
}

// While streaming, show the path carrying pictures. A connected WebRTC
// peer may be idle during fallback. Ignore late reports after StopStream.
func (c *Core) syncP2P(seq uint64, via string) {
	c.mu.Lock()
	if c.seq != seq || c.state.Phase != PhaseConnected || c.cli == nil {
		c.mu.Unlock()
		return
	}
	if c.watching && via != "" {
		c.pictureVia = via
	}
	up := c.cli.IsRTCConnected() && (c.pictureVia == "" || c.pictureVia == "webrtc")
	if c.state.P2P == up {
		c.mu.Unlock()
		return
	}
	c.state.P2P = up
	s := c.state
	c.mu.Unlock()
	c.emit(EventState, s)
}

func (c *Core) watchPictures(on bool) *clientconn.Client {
	c.mu.Lock()
	cli, seq := c.cli, c.seq
	c.watching = on
	if !on {
		c.pictureVia = ""
	}
	c.mu.Unlock()
	if !on {
		c.syncP2P(seq, "")
	}
	return cli
}

// StartStream starts sending a window's pictures as H.264 video (JPEG from older computers): at
// most fps a second and maxWidth pixels wide, quality 1–100, adapting to the network when
// adaptive is set. FrameSink gets codec 4 (HEVC) or 2 (H.264), Annex-B, or 1 (JPEG).
func (c *Core) StartStream(windowID int64, fps, maxWidth, quality int, adaptive bool) {
	c.startStream(windowID, fps, maxWidth, quality, adaptive, false)
}

// StartStreamAlongside starts a window's stream and keeps the others going: several windows shown
// at once (split screen). Give each its own sink with SetWindowSink.
func (c *Core) StartStreamAlongside(windowID int64, fps, maxWidth, quality int, adaptive bool) {
	c.startStream(windowID, fps, maxWidth, quality, adaptive, true)
}

func (c *Core) startStream(windowID int64, fps, maxWidth, quality int, adaptive, alongside bool) {
	c.videoMu.Lock()
	if !alongside {
		c.videoWin = nil
	}
	v := c.videoOf(uint32(windowID))
	v.seq, v.wait, v.keyAsked = 0, true, time.Time{} // the new stream starts with a keyframe
	codec := c.codec
	c.videoMu.Unlock()
	if cli := c.watchPictures(true); cli != nil {
		if codec == "" {
			codec = "hevc"
		}
		cli.SetStreamCodec(codec)
		c.displayFit(cli)
		if alongside {
			_ = cli.StartWindowStreamAlongside(uint32(windowID), fps, maxWidth, quality, adaptive)
		} else {
			_ = cli.StartWindowStreamEx(uint32(windowID), fps, maxWidth, quality, false, adaptive)
		}
	}
}

// StopWindowStream stops one window's stream, leaving the others.
func (c *Core) StopWindowStream(windowID int64) {
	if cli := c.client(); cli != nil {
		_ = cli.StopOneWindowStream(uint32(windowID))
	}
}

// UpdateStream changes the running stream's settings.
func (c *Core) UpdateStream(windowID int64, fps, maxWidth, quality int, adaptive bool) {
	if cli := c.client(); cli != nil {
		c.displayFit(cli)
		_ = cli.UpdateWindowStreamEx(uint32(windowID), fps, maxWidth, quality, false, adaptive)
	}
}

// StopStream stops sending pictures.
func (c *Core) StopStream() {
	if cli := c.watchPictures(false); cli != nil {
		_ = cli.StopWindowStream()
	}
}

// StopStreamAway stops the picture in the background while keeping the fitted display for a 5-minute grace period.
func (c *Core) StopStreamAway() {
	if cli := c.watchPictures(false); cli != nil {
		_ = cli.StopStreamsAway()
	}
}

// SendInput sends a click, scroll, key or text to the computer: a protocol.InputEvent as JSON,
// with coordinates relative to the window (0–1).
func (c *Core) SendInput(eventJSON string) { c.SendHostInput("", eventJSON) }

// SendHostInput drops a delayed gesture or keystroke if its pane no longer
// owns the connection, even if the next computer uses the same window ID.
func (c *Core) SendHostInput(hostID, eventJSON string) {
	var ev protocol.InputEvent
	if json.Unmarshal([]byte(eventJSON), &ev) != nil {
		return
	}
	c.mu.Lock()
	cli, host := c.cli, c.typingTo
	c.mu.Unlock()
	if hostID != "" && hostID != host {
		return
	}
	if cli != nil {
		_ = cli.SendInput(ev)
	} else if host != "" {
		clientconn.TypeLater(host, ev) // the connection is being made again
	}
}

// FocusWindow brings a window to the front on the computer.
func (c *Core) FocusWindow(windowID int64) {
	if cli := c.client(); cli != nil {
		_ = cli.FocusWindow(uint32(windowID))
	}
}

// RestoreWindow puts a window the phone resized back to its size before.
func (c *Core) RestoreWindow(windowID int64) {
	if cli := c.client(); cli != nil {
		_ = cli.RestoreWindows(uint32(windowID))
	}
}

// ResizeWindow sets a window's size on the computer, in points.
func (c *Core) ResizeWindow(windowID int64, width, height float64) {
	if cli := c.client(); cli != nil {
		_ = cli.ResizeWindow(uint32(windowID), width, height)
	}
}

// IconPath is where the icon of an app on the connected computer is saved, "" when it isn't yet.
func (c *Core) IconPath(appID string) string {
	p := c.iconFile(appID)
	if p == "" {
		return ""
	}
	if fi, err := os.Stat(p); err != nil || fi.Size() == 0 {
		return ""
	}
	return p
}

// RequestAppIcons asks the computer for the icons of apps (IDs separated by commas) it hasn't
// sent before; each arrives as an app_icon event.
func (c *Core) RequestAppIcons(appIDs string) {
	cli := c.client()
	if cli == nil {
		return
	}
	var want []string
	for _, id := range splitList(appIDs) {
		if c.IconPath(id) == "" {
			want = append(want, id)
		}
	}
	if len(want) > 0 {
		_ = cli.GetAppIcons(want, 120)
	}
}

// SavedIconPath is IconPath for a computer connected to before, by its ID.
func (c *Core) SavedIconPath(hostID, appID string) string {
	p := c.iconFileOf(hostID, appID)
	if p == "" {
		return ""
	}
	if fi, err := os.Stat(p); err != nil || fi.Size() == 0 {
		return ""
	}
	return p
}

func (c *Core) iconFile(appID string) string {
	c.mu.Lock()
	host := c.state.Host.HostID
	c.mu.Unlock()
	return c.iconFileOf(host, appID)
}

func (c *Core) iconFileOf(host, appID string) string {
	if host == "" || appID == "" {
		return ""
	}
	name := strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == ':' || r < ' ' {
			return '_'
		}
		return r
	}, appID)
	return filepath.Join(c.iconDir, host, name+".png")
}

func (c *Core) writeMediaIfChanged(p string, data []byte) bool {
	sum := sha256.Sum256(data)
	c.mediaMu.Lock()
	prev, ok := c.mediaHash[p]
	c.mediaMu.Unlock()
	if ok && prev == sum {
		if _, err := os.Stat(p); err == nil {
			return true
		}
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return false
	}
	// Written aside and moved in, so a reader never sees half a file.
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return false
	}
	if err := os.Rename(tmp, p); err != nil {
		return false
	}
	c.mediaMu.Lock()
	if c.mediaHash == nil {
		c.mediaHash = map[string][32]byte{}
	}
	c.mediaHash[p] = sum
	c.mediaMu.Unlock()
	return true
}

func (c *Core) saveIcon(ic protocol.AppIcon) {
	p := c.iconFile(ic.AppID)
	if p == "" || len(ic.PNG) == 0 {
		return
	}
	if !c.writeMediaIfChanged(p, ic.PNG) {
		return
	}
	c.emit(EventAppIcon, map[string]string{"app_id": ic.AppID, "path": p})
}

// RequestThumbnails asks the computer for a still of each window (IDs separated by commas), about
// maxWidth pixels wide; each arrives as a thumbnail event as soon as it's captured.
func (c *Core) RequestThumbnails(windowIDs string, maxWidth int) {
	cli := c.client()
	if cli == nil {
		return
	}
	var ids []uint32
	for _, s := range splitList(windowIDs) {
		if n, err := strconv.ParseUint(s, 10, 32); err == nil {
			ids = append(ids, uint32(n))
		}
	}
	if len(ids) > 0 {
		_ = cli.GetThumbnails(ids, maxWidth)
	}
}

// ThumbnailPath is where the last still of a window of the connected computer is kept, or "" when
// there is none yet: shown until a fresh one comes.
func (c *Core) ThumbnailPath(windowID int64) string {
	p := c.thumbFile(uint32(windowID))
	if p == "" {
		return ""
	}
	if _, err := os.Stat(p); err != nil {
		return ""
	}
	return p
}

func (c *Core) thumbFile(windowID uint32) string {
	c.mu.Lock()
	host := c.state.Host.HostID
	c.mu.Unlock()
	if host == "" || windowID == 0 {
		return ""
	}
	return filepath.Join(filepath.Dir(c.iconDir), "thumbs", host, strconv.FormatUint(uint64(windowID), 10)+".jpg")
}

// ScreenStillPath is the latest still of a computer's whole screen (taken while connected, kept
// after), for the computers list; "" when there is none.
func (c *Core) ScreenStillPath(hostID string) string {
	if hostID == "" || strings.ContainsAny(hostID, `/\.`) {
		return ""
	}
	dir := filepath.Join(filepath.Dir(c.iconDir), "thumbs", hostID)
	ents, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	best, bestT := "", time.Time{}
	for _, e := range ents {
		id, err := strconv.ParseUint(strings.TrimSuffix(e.Name(), ".jpg"), 10, 32)
		if err != nil || uint32(id) == protocol.WallpaperStillID || !protocol.IsDisplayStream(uint32(id)) || !strings.HasSuffix(e.Name(), ".jpg") {
			continue
		}
		if fi, err := e.Info(); err == nil && fi.ModTime().After(bestT) {
			best, bestT = filepath.Join(dir, e.Name()), fi.ModTime()
		}
	}
	return best
}

// WallpaperPath is the desktop picture of a computer kept from when it was last connected, for
// the computers list; "" when there is none.
func (c *Core) WallpaperPath(hostID string) string {
	if hostID == "" || strings.ContainsAny(hostID, `/\.`) {
		return ""
	}
	p := filepath.Join(filepath.Dir(c.iconDir), "thumbs", hostID, strconv.FormatUint(uint64(protocol.WallpaperStillID), 10)+".jpg")
	if _, err := os.Stat(p); err != nil {
		return ""
	}
	return p
}

func (c *Core) saveThumbnail(th protocol.WindowThumbnail) {
	p := c.thumbFile(th.WindowID)
	if p == "" || len(th.JPEG) == 0 {
		return
	}
	if !c.writeMediaIfChanged(p, th.JPEG) {
		return
	}
	c.emit(EventThumbnail, map[string]any{"window_id": th.WindowID, "path": p})
}

// SendChatText sends a conversation message, as distinct from a clipboard sync.
func (c *Core) SendChatText(text string) error {
	cli := c.client()
	if cli == nil {
		return errors.New("没有连接电脑")
	}
	return cli.SendChatText(text)
}

// CopyPNG sends only to the computer the person selected before the image was read.
func (c *Core) CopyPNG(hostID string, data []byte) error {
	c.mu.Lock()
	cli := c.cli
	ok := hostID != "" && cli != nil && c.state.Host.HostID == hostID && c.state.Phase == PhaseConnected
	c.mu.Unlock()
	if !ok {
		return errors.New("电脑连接已改变")
	}
	return cli.SendClipboardImage(data, func(success bool) {
		c.emit(EventClipboard, map[string]any{"host_id": hostID, "image_received": success})
	})
}

// SendClipboard puts text copied on this device on the computer's clipboard.
func (c *Core) SendClipboard(text string) error {
	cli := c.client()
	if cli == nil {
		return errors.New("没有连接电脑")
	}
	return cli.SyncClipboard(text)
}

// RequestClipboard asks for what is copied on the computer; it comes as EventClipboard.
func (c *Core) RequestClipboard() {
	// Foregrounding, connecting and opening chat can all request the same snapshot.
	c.mu.Lock()
	cli := c.cli
	if cli == nil || (c.clipPullSeq == c.seq && time.Since(c.clipPullAt) < time.Second) {
		c.mu.Unlock()
		return
	}
	c.clipPullSeq, c.clipPullAt = c.seq, time.Now()
	c.mu.Unlock()
	_ = cli.RequestClipboard()
}

// RequestAppList asks for the computer's installed apps; they come as EventAppList, from computers
// whose HostInfo has app_list.
func (c *Core) RequestAppList() {
	if cli := c.client(); cli != nil {
		_ = cli.ListApps()
	}
}

// SwitchSpace goes to the computer's desktop on the left (-1) or right (1), or shows all its
// windows (0), on computers whose HostInfo has spaces. A failure comes as EventNotice.
func (c *Core) SwitchSpace(way int) {
	if cli := c.client(); cli != nil {
		_ = cli.SwitchSpace(way)
	}
}

// SwitchSpaceTo jumps directly to a 1-based virtual desktop index on the computer.
func (c *Core) SwitchSpaceTo(index int) {
	if cli := c.client(); cli != nil {
		_ = cli.SwitchSpaceTo(index)
	}
}

func (c *Core) LaunchApp(appID string) {
	if cli := c.client(); cli != nil {
		_ = cli.LaunchApp(appID, "")
	}
}

func (c *Core) client() *clientconn.Client {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cli
}

// SetKnownComputers gives the addresses (comma-separated) of the computers this phone connected to
// before: StartDiscovery asks at them too, so one reachable only there isn't taken for offline.
func (c *Core) SetKnownComputers(endpoints string) {
	c.mu.Lock()
	if c.scanner == nil {
		c.scanner = discovery.NewScanner()
	}
	sc := c.scanner
	c.mu.Unlock()
	sc.SetKnown(discovery.KnownEndpoints(endpoints))
}

// StartDiscovery looks for computers on the LAN and Tailscale, reporting nearby events as the
// list changes, until StopDiscovery.
func (c *Core) StartDiscovery() {
	c.mu.Lock()
	if c.scanStop != nil {
		c.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.scanStop = cancel
	left := c.scanLeft
	if c.scanner == nil {
		c.scanner = discovery.NewScanner()
	}
	sc := c.scanner
	c.mu.Unlock()
	if !left.IsZero() {
		c.resumed(wasAway(left, time.Now()))
	}
	sc.Start(ctx, protocol.DefaultPort)
	c.groupChanged(c.group.State(), nil)
	go c.group.Run(ctx)
	self := c.DeviceID()
	go func() {
		changes, unsub := sc.Subscribe()
		defer unsub()
		last := ""
		t := time.NewTicker(time.Second) // also prunes stale entries every second
		defer t.Stop()
		for {
			var list []NearbyHost
			for _, h := range sc.MobileList() {
				if h.Host.HostID == "" || h.Host.HostID == self {
					continue
				}
				list = append(list, NearbyHost{HostID: h.Host.HostID, Name: h.Host.Hostname, Endpoint: strings.Join(append([]string{h.Endpoint}, h.Others...), ","), Source: h.Source, HasGUI: h.Host.HasGUI, UpgradeForPairing: upgradeForPairing(h.Host, h.Source)})
			}
			sort.Slice(list, func(i, j int) bool { return list[i].Name < list[j].Name })
			if list == nil {
				list = []NearbyHost{}
			}
			b, _ := json.Marshal(list)
			if s := string(b); s != last {
				last = s
				if c.listener != nil {
					c.listener.OnEvent(EventNearby, s)
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-changes:
			case <-t.C:
			}
		}
	}()
}

// StopDiscovery stops looking for computers.
func (c *Core) StopDiscovery() {
	c.mu.Lock()
	stop := c.scanStop
	c.scanStop = nil
	c.scanLeft = time.Now()
	c.mu.Unlock()
	if stop != nil {
		stop()
	}
}

// SendFile sends the file at path to the computer under name (its own name when empty), which
// saves it in ~/Downloads/SnowRemote and, with paste, pastes it into windowID (a picture lands in a
// chat box). It blocks until the computer has it and returns protocol.FileResult as JSON; progress
// comes as EventFileProgress for uploadID.
func (c *Core) SendFile(uploadID, path, name string, windowID int64, paste bool) (string, error) {
	cli := c.client()
	if cli == nil {
		return "", errors.New("还没有连接电脑")
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", err
	}
	if name == "" {
		name = filepath.Base(path)
	}
	res, err := cli.SendFile(uploadID, name, f, st.Size(), uint32(windowID), paste)
	if err != nil {
		return "", err
	}
	b, _ := json.Marshal(res)
	return string(b), nil
}

// SetAudioSink sets (or, with nil, clears) where the computer's sound goes.
func (c *Core) SetAudioSink(s AudioSink) {
	c.audioMu.Lock()
	c.audioSink = s
	c.audioMu.Unlock()
}

// SetAudio turns the computer's sound (远程声音) on or off. It stays as set across reconnects.
func (c *Core) SetAudio(on bool) {
	c.audioMu.Lock()
	c.audioOn = on
	c.audioMu.Unlock()
	cli := c.client()
	if cli == nil {
		return
	}
	if on {
		_ = cli.StartAudio()
	} else {
		_ = cli.StopAudio()
	}
}

// AudioOn says whether the computer's sound is asked for.
func (c *Core) AudioOn() bool {
	c.audioMu.Lock()
	defer c.audioMu.Unlock()
	return c.audioOn
}

// offerAudio queues a sound packet for the sink, dropping the oldest when the sink is behind.
func (c *Core) offerAudio(vf protocol.VideoFrame) {
	vf.Data = append([]byte(nil), vf.Data...)
	select {
	case c.audio <- vf:
		return
	default:
	}
	select {
	case <-c.audio:
	default:
	}
	select {
	case c.audio <- vf:
	default:
	}
}

func (c *Core) pumpAudio() {
	for vf := range c.audio {
		c.audioMu.Lock()
		s, on := c.audioSink, c.audioOn
		c.audioMu.Unlock()
		if s != nil && on {
			s.OnAudio(int(vf.Width), int(vf.Height), vf.Data)
		}
	}
}

// ---- Account device chain: connecting without a pairing code ----
//
// Devices on the same account need no pairing code, only a yes at each computer once. Each keeps its account's
// device chain (the signed list of the account's devices, devicechain) and checks it itself:
//
//  1. Once the account service lets this phone in (its device_status is "active"), fetch the chain
//     (GET /v1/chain answers {"records": [...]}) and hand it to SetAccountChain. Do it again whenever
//     the chain may have changed (a device was added or removed), e.g. after approving a device.
//  2. Connect as usual. A computer on the same account that has this phone on its chain asks the
//     person there the first time (SetAskToConnect), and lets it in from then on. If the computer's chain is older, the core sends it the missing records on its own.
//  3. On signing out, call ClearAccountChain.
//
// A computer that doesn't know the phone (another account, or none) refuses it (ErrorCode
// "not_on_account").

// AccountChainInfo is what AccountChainJSON reports.
type AccountChainInfo struct {
	AccountID string               `json:"account_id"`
	Seq       uint64               `json:"seq"`
	Devices   []AccountChainDevice `json:"devices"`
}

// AccountChainDevice is a device on the account's chain.
type AccountChainDevice struct {
	DeviceID   string `json:"device_id"`
	DeviceName string `json:"device_name"`
	Platform   string `json:"platform"`
	IsSelf     bool   `json:"is_self"`
}

// SetAccountChain keeps the account's device chain. chainJSON is the account service's GET /v1/chain
// answer ({"records": [...]}) or the bare records array. It fails when the chain doesn't check out,
// doesn't have this phone on it (not let in yet), or is behind or forked from the chain kept before.
func (c *Core) SetAccountChain(accountID, chainJSON string) error {
	var recs []devicechain.Record
	if err := json.Unmarshal([]byte(chainJSON), &recs); err != nil {
		var wrapped struct {
			Records []devicechain.Record `json:"records"`
		}
		if err2 := json.Unmarshal([]byte(chainJSON), &wrapped); err2 != nil {
			return fmt.Errorf("account chain: %w", err)
		}
		recs = wrapped.Records
	}
	return c.store.SetAccountChain(accountID, recs)
}

// ClearAccountChain forgets the account chain (signed out).
func (c *Core) ClearAccountChain() { c.store.ClearAccountChain() }

// AccountChainJSON is the chain kept now as AccountChainInfo, "" when none.
func (c *Core) AccountChainJSON() string {
	acct, recs := c.store.AccountChain()
	if acct == "" {
		return ""
	}
	st, err := devicechain.Verify(acct, recs)
	if err != nil {
		return ""
	}
	info := AccountChainInfo{AccountID: acct, Seq: st.Seq, Devices: []AccountChainDevice{}}
	self := c.store.Identity().DeviceID
	for _, d := range st.Active {
		info.Devices = append(info.Devices, AccountChainDevice{DeviceID: d.ID, DeviceName: d.Name, Platform: d.Platform, IsSelf: d.ID == self})
	}
	sort.Slice(info.Devices, func(i, j int) bool { return info.Devices[i].DeviceID < info.Devices[j].DeviceID })
	raw, _ := json.Marshal(info)
	return string(raw)
}

// ---- Unlock passwords of every computer, for the 凭证 page ----
//
// The computer keeps each unlock password sealed and this phone only the key to it, so a password is
// saved (or changed) only while connected to that computer (Unlock with save). Taking one away, or
// turning sending it on its own on or off, needs no connection.

// SavedUnlock is one computer's saved unlock password, as UnlockPasswordsJSON lists it.
type SavedUnlock struct {
	HostID     string `json:"host_id"`
	Hostname   string `json:"hostname"`
	AutoUnlock bool   `json:"auto"`
	UpdatedAt  int64  `json:"updated_at"`
}

// UnlockPasswordsJSON lists the computers with an unlock password saved, newest first ([]SavedUnlock).
func (c *Core) UnlockPasswordsJSON() string {
	out := []SavedUnlock{}
	for _, m := range c.store.ListSavedUnlockHosts() {
		out = append(out, SavedUnlock{HostID: m.HostID, Hostname: m.Hostname, AutoUnlock: m.AutoUnlock, UpdatedAt: m.UpdatedAt})
	}
	b, _ := json.Marshal(out)
	return string(b)
}

// ForgetUnlockFor deletes the unlock password saved for the computer with this ID.
func (c *Core) ForgetUnlockFor(hostID string) {
	if hostID != "" {
		_ = c.store.DeleteUnlockCredential(hostID)
	}
}

// SetAutoUnlockFor turns sending the saved password on its own on or off for the computer with this ID.
func (c *Core) SetAutoUnlockFor(hostID string, on bool) {
	if hostID == "" {
		return
	}
	_ = c.store.SetAutoUnlock(hostID, on)
	if h := c.host(); on && h.HostID == hostID {
		c.maybeAutoUnlock(h)
	}
}

// ConnectedHostID is the ID of the computer connected now, "" when none.
func (c *Core) ConnectedHostID() string { return c.host().HostID }

// Power asks the connected computer to "lock", "display_sleep", "sleep", "restart", "shutdown"
// or "logout"; the actions it can do are in its HostInfo's power list.
func (c *Core) Power(action string) error {
	cli := c.client()
	if cli == nil {
		return errors.New("还没有连接电脑")
	}
	return cli.Power(action)
}
