// Package mobilecore is AnyRemote's connection core for the native iOS app, bound to Swift with
// gomobile (scripts/build-ios-native.sh). It wraps the same packages the desktop app uses —
// clientconn (the end-to-end encrypted session), auth (this device's identity and the hosts it
// paired with), pairlink, discovery and the gateway's account API — behind an API of strings,
// numbers and JSON, which is what gomobile can bind.
//
// Everything the core reports reaches Swift through Listener.OnEvent, on a goroutine of its own:
// the Swift side hops to the main thread.
package mobilecore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"anyremote/internal/accountsession"
	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/devicechain"
	"anyremote/internal/discovery"
	"anyremote/internal/pairlink"
	"anyremote/internal/protocol"
	"anyremote/internal/relay"
	"anyremote/internal/sshconn"
)

// Event kinds, the first argument of Listener.OnEvent; the second is JSON.
const (
	EventState        = "state"         // StateEvent
	EventSnapshot     = "snapshot"      // protocol.StateSnapshot
	EventRTT          = "rtt"           // {"ms": n}
	EventNearby       = "nearby"        // []NearbyHost, when the list changes
	EventAppIcon      = "app_icon"      // {"app_id", "path"}: an app's icon, saved as PNG at path
	EventThumbnail    = "thumbnail"     // {"window_id", "path"}: a window's still, saved as JPEG at path
	EventTermExit     = "term_exit"     // protocol.TermExitNotice: a terminal's program ended
	EventUnlock       = "unlock"        // UnlockEvent: unlocking the computer's screen started, worked or failed
	EventTextFocus    = "text_focus"    // protocol.TextFocus: a click landed in a text box, or didn't
	EventStreamStats  = "stream_stats"  // protocol.StreamStats: how the picture is doing, once a second
	EventFileProgress = "file_progress" // {"upload_id","sent","total"}: a file on its way to the computer
	EventAgent        = "agent"         // protocol.AgentState: the agent screen changed (on, paused, what the agent did)
)

// Listener hears the core's events.
type Listener interface {
	OnEvent(kind, payload string)
}

// Phases of the connection, StateEvent.Phase.
const (
	PhaseIdle       = "idle"
	PhaseConnecting = "connecting"
	// PhaseApproval: the computer's person is being asked to allow this device; StateEvent.ApprovalCode
	// is the four digits to show (the computer shows the same). Connected or failed follows.
	PhaseApproval  = "approval"
	PhaseConnected = "connected"
	PhaseFailed    = "failed"
)

// Error codes of a failed connection, StateEvent.ErrorCode.
const (
	ErrCodeSelf        = "self"         // the endpoint is this device's own host
	ErrCodePINRequired = "pin_required" // the host doesn't know this device yet: ask for its pairing code
	ErrCodePINWrong    = "pin_wrong"    // the code was wrong, expired, or tried too often (ErrorMessage says)
	ErrCodeDenied      = "denied"       // the computer's person refused, or didn't answer: offer the code
	ErrCodeNetwork     = "network"      // anything else
	ErrCodeLost        = "lost"         // a connection that was up dropped
)

// StateEvent is the connection's state.
type StateEvent struct {
	Phase        string            `json:"phase"`
	Endpoint     string            `json:"endpoint,omitempty"`
	Host         protocol.HostInfo `json:"host"`
	P2P          bool              `json:"p2p"`
	ErrorCode    string            `json:"error_code,omitempty"`
	ErrorMessage string            `json:"error_message,omitempty"`
	ApprovalCode string            `json:"approval_code,omitempty"` // PhaseApproval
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
	HostID   string `json:"host_id"`
	Name     string `json:"name"`
	Endpoint string `json:"endpoint"`
	Source   string `json:"source"` // "lan", "tailscale", or "relay" (passed on by another computer)
	HasGUI   bool   `json:"has_gui"`
	Via      string `json:"via,omitempty"` // for "relay": the computer that passes the connection on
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

// Core is one device's connection to a computer, with its identity.
type Core struct {
	store      *auth.Store
	iconDir    string // where app icons are saved, a folder per computer
	listener   Listener
	deviceName string

	mu       sync.Mutex
	cli      *clientconn.Client
	seq      uint64 // bumped by every Connect and Disconnect; stale dials drop their result
	state    StateEvent
	scanner  *discovery.Scanner
	scanStop context.CancelFunc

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

	acctOnce sync.Once
	acctSess *accountsession.Session // account.go
	oauth    oauthPending            // oauth.go
	fwd      forwards                // ports on this phone carried to ports on a computer (portforward.go)

	videoMu  sync.Mutex
	videoWin map[uint32]*videoState // each window's video, for spotting a lost picture
	codec    string                 // what window streams are asked for: "hevc444", "hevc" or "h264"
	fitW     int                    // the screen whole displays are shaped like (SetDisplayFit), points
	fitH     int

	sshDir string // ssh.go
	sshMu  sync.Mutex
	sshSt  *sshconn.Store
	sshS   *sshconn.Session
	sshGen uint64 // bumped by OpenSSH and CloseSSH: a dial that comes back after either is dropped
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
		sshDir: filepath.Join(configDir, "ssh"),
		state:  StateEvent{Phase: PhaseIdle}, frames: make(chan protocol.VideoFrame, 1), video: make(chan protocol.VideoFrame, 120)}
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

// StateJSON is the connection's state now, a StateEvent.
func (c *Core) StateJSON() string {
	c.mu.Lock()
	s := c.state
	c.mu.Unlock()
	b, _ := json.Marshal(s)
	return string(b)
}

// Connect connects to a computer: endpoints is one endpoint, or several separated by commas that
// race (the first to answer wins), and pin its pairing code, "" when this device paired before.
// It answers at once; the outcome comes as state events.
func (c *Core) Connect(endpoints, pin string) {
	cands := splitList(endpoints)
	if len(cands) == 0 {
		c.setState(StateEvent{Phase: PhaseFailed, ErrorCode: ErrCodeNetwork, ErrorMessage: "没有可用的地址"})
		return
	}
	seq := c.begin()
	c.setState(StateEvent{Phase: PhaseConnecting, Endpoint: cands[0]})
	go func() {
		ep := cands[0]
		if len(cands) > 1 {
			ep = race(cands, "")
		}
		c.dial(seq, ep, pin)
	}()
}

// ConnectLink connects with a pairing link, from a QR code: the first LAN address that answers,
// else the gateway. It reports false when link is not a pairing link.
func (c *Core) ConnectLink(link string) bool {
	l, ok := pairlink.Parse(link)
	if !ok {
		return false
	}
	relayEP := ""
	if l.Relay != "" && l.ID != "" {
		relayEP = clientconn.FormatRelayEndpoint(l.Relay, l.ID)
	}
	seq := c.begin()
	first := relayEP
	if len(l.LAN) > 0 {
		first = l.LAN[0]
	}
	c.setState(StateEvent{Phase: PhaseConnecting, Endpoint: first, Host: protocol.HostInfo{HostID: l.ID, Hostname: l.Name}})
	go func() {
		ep := relayEP
		if len(l.LAN) > 0 {
			ep = race(l.LAN, relayEP)
		}
		c.dial(seq, ep, l.Code)
	}()
	return true
}

// IsPairingLink reports whether text is an AnyRemote pairing link.
func IsPairingLink(text string) bool {
	_, ok := pairlink.Parse(text)
	return ok
}

// LinkEndpoints is a pairing link's endpoints, comma-separated: its LAN addresses, then its
// gateway's, for remembering where a computer is. "" when link is not one.
func LinkEndpoints(link string) string {
	l, ok := pairlink.Parse(link)
	if !ok {
		return ""
	}
	eps := append([]string(nil), l.LAN...)
	if l.Relay != "" && l.ID != "" {
		eps = append(eps, clientconn.FormatRelayEndpoint(l.Relay, l.ID))
	}
	return strings.Join(eps, ",")
}

// RelayEndpoint is the endpoint of a computer reached through a gateway.
func RelayEndpoint(gateway, hostID string) string {
	return clientconn.FormatRelayEndpoint(gateway, hostID)
}

// Disconnect closes the connection, or stops one being made.
func (c *Core) Disconnect() {
	c.mu.Lock()
	c.seq++
	cli := c.cli
	c.cli = nil
	c.mu.Unlock()
	if cli != nil {
		_ = cli.Close()
	}
	c.setState(StateEvent{Phase: PhaseIdle})
}

// begin starts a new connection attempt, closing the one before.
func (c *Core) begin() uint64 {
	c.mu.Lock()
	c.seq++
	seq := c.seq
	cli := c.cli
	c.cli = nil
	c.mu.Unlock()
	if cli != nil {
		_ = cli.Close()
	}
	return seq
}

func (c *Core) current(seq uint64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.seq == seq
}

func (c *Core) dial(seq uint64, endpoint, pin string) {
	var cli *clientconn.Client
	cli, snap, err := clientconn.Connect(clientconn.ConnectOptions{
		Endpoint: endpoint,
		PIN:      pin,
		// A computer that doesn't know this device yet asks its person instead of wanting the code.
		AskApproval: pin == "",
		OnApproval: func(code string, host protocol.HostInfo) {
			if c.current(seq) {
				c.setState(StateEvent{Phase: PhaseApproval, Endpoint: endpoint, Host: host, ApprovalCode: code})
			}
		},
		Store:      c.store,
		ICEServers: stunServers,
		Callbacks: clientconn.Callbacks{
			OnSnapshot: func(s protocol.StateSnapshot) {
				if c.current(seq) {
					c.noteHost(s.Host)
					c.emit(EventSnapshot, s)
					c.maybeAutoUnlock(s.Host)
				}
			},
			OnAgentState: func(st protocol.AgentState) {
				if c.current(seq) {
					c.emit(EventAgent, st)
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
					c.emit(EventStreamStats, st)
				}
			},
			OnTextFocus: func(t protocol.TextFocus) {
				if c.current(seq) {
					c.emit(EventTextFocus, t)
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
			OnRTCState: func(connected bool) {
				if !c.current(seq) {
					return
				}
				c.mu.Lock()
				s := c.state
				c.mu.Unlock()
				if s.Phase == PhaseConnected {
					s.P2P = connected
					c.setState(s)
				}
			},
			OnDisconnect: func(err error) {
				if !c.current(seq) {
					return
				}
				c.mu.Lock()
				s := c.state
				c.cli = nil
				c.mu.Unlock()
				msg := "连接已断开"
				if err != nil {
					msg = err.Error()
				}
				c.setState(StateEvent{Phase: PhaseFailed, Endpoint: endpoint, Host: s.Host, ErrorCode: ErrCodeLost, ErrorMessage: msg})
			},
		},
	})
	if !c.current(seq) {
		if cli != nil {
			_ = cli.Close()
		}
		return
	}
	if err != nil {
		code, msg := classify(err)
		c.setState(StateEvent{Phase: PhaseFailed, Endpoint: endpoint, Host: snap.Host, ErrorCode: code, ErrorMessage: msg})
		return
	}
	c.mu.Lock()
	c.cli = cli
	c.mu.Unlock()
	c.termMu.Lock()
	if c.term != nil {
		_ = c.term.Rebind(cli) // the open terminal carries on over the new connection
	}
	c.termMu.Unlock()
	c.unlockMu.Lock()
	c.unlockBusy, c.unlockFailedLock = false, false
	c.unlockMu.Unlock()
	c.setState(StateEvent{Phase: PhaseConnected, Endpoint: endpoint, Host: snap.Host, P2P: cli.IsRTCConnected()})
	c.emit(EventSnapshot, snap)
	c.maybeAutoUnlock(snap.Host)
}

// classify turns a failed dial into an error code and words for the user.
func classify(err error) (code, message string) {
	var denied *clientconn.ErrPairingDenied
	switch {
	case errors.As(err, &denied):
		return ErrCodeDenied, denied.Reason
	case errors.Is(err, clientconn.ErrSelfConnect):
		return ErrCodeSelf, "这是本机自己，不能连接并控制本机"
	case errors.Is(err, clientconn.ErrPINRequired):
		return ErrCodePINRequired, "第一次连接这台电脑，需要输入它上面显示的配对码"
	case errors.Is(err, clientconn.ErrHandshakeSealed):
		return ErrCodePINWrong, "配对码不对或已过期，请看电脑上现在显示的配对码"
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "too many wrong pairing codes"):
		return ErrCodePINWrong, "输错次数太多，配对已暂停 30 秒，电脑上换了新的配对码"
	case strings.Contains(msg, "invalid pairing PIN"):
		return ErrCodePINWrong, "配对码不对或已过期，请看电脑上现在显示的配对码"
	}
	if plain := clientconn.DescribeDialError(err); plain != "" {
		return ErrCodeNetwork, plain
	}
	return ErrCodeNetwork, "无法连接电脑：" + msg
}

// race dials each candidate and returns the first that answers; fallback (or the first
// candidate) when none does.
func race(cands []string, fallback string) string {
	won := make(chan string, len(cands))
	for _, ep := range cands {
		go func(ep string) {
			addr := ep
			if strings.HasPrefix(ep, "127.0.0.1:") {
				// A UU Remote tunnel on this device: it answers at once, so it waits its turn,
				// after direct ways and other computers, before a gateway.
				time.Sleep(1000 * time.Millisecond)
			} else if via := clientconn.ForwardVia(ep); via != "" {
				// Through another computer: only when nothing direct answers first.
				time.Sleep(700 * time.Millisecond)
				addr = via
			} else if strings.Contains(ep, "://") {
				// A gateway: the farthest way round, so last.
				time.Sleep(1200 * time.Millisecond)
				addr = ""
				if u, err := url.Parse(ep); err == nil && u.Host != "" {
					addr = u.Host
					if u.Port() == "" {
						addr = net.JoinHostPort(u.Hostname(), map[bool]string{true: "443", false: "80"}[u.Scheme == "wss" || u.Scheme == "https"])
					}
				}
			}
			if addr == "" {
				won <- ""
				return
			}
			conn, err := net.DialTimeout("tcp", addr, 1500*time.Millisecond)
			if err != nil {
				won <- ""
				return
			}
			_ = conn.Close()
			won <- ep
		}(ep)
	}
	for range cands {
		if ep := <-won; ep != "" {
			return ep
		}
	}
	if fallback != "" {
		return fallback
	}
	return cands[0]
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
		if strings.Contains(r.Message, "密码不正确") {
			ev.WrongPassword = true
			if h := c.host(); h.HostID != "" {
				_ = c.store.SetAutoUnlock(h.HostID, false) // don't keep sending a wrong password
			}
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
func (c *Core) SetDisplayFit(width, height int) {
	if width <= 0 || height <= 0 {
		width, height = 0, 0
	}
	c.videoMu.Lock()
	c.fitW, c.fitH = width, height
	c.videoMu.Unlock()
}

// displayFit hands the shape asked for to the connection, before a stream request.
func (c *Core) displayFit(cli *clientconn.Client) {
	c.videoMu.Lock()
	w, h := c.fitW, c.fitH
	c.videoMu.Unlock()
	cli.SetDisplayFit(w, h)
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
	for vf := range frames {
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
	v.seq, v.wait = 0, true // the new stream starts with a keyframe
	codec := c.codec
	c.videoMu.Unlock()
	if cli := c.client(); cli != nil {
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
	if cli := c.client(); cli != nil {
		_ = cli.StopWindowStream()
	}
}

// SendInput sends a click, scroll, key or text to the computer: a protocol.InputEvent as JSON,
// with coordinates relative to the window (0–1).
func (c *Core) SendInput(eventJSON string) {
	cli := c.client()
	if cli == nil {
		return
	}
	var ev protocol.InputEvent
	if json.Unmarshal([]byte(eventJSON), &ev) == nil {
		_ = cli.SendInput(ev)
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
	if _, err := os.Stat(p); err != nil {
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

func (c *Core) iconFile(appID string) string {
	c.mu.Lock()
	host := c.state.Host.HostID
	c.mu.Unlock()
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

func (c *Core) saveIcon(ic protocol.AppIcon) {
	p := c.iconFile(ic.AppID)
	if p == "" || len(ic.PNG) == 0 {
		return
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return
	}
	if err := os.WriteFile(p, ic.PNG, 0o644); err != nil {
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

func (c *Core) saveThumbnail(th protocol.WindowThumbnail) {
	p := c.thumbFile(th.WindowID)
	if p == "" || len(th.JPEG) == 0 {
		return
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return
	}
	// Written aside and moved in, so a reader never sees half a picture.
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, th.JPEG, 0o644); err != nil {
		return
	}
	if err := os.Rename(tmp, p); err != nil {
		return
	}
	c.emit(EventThumbnail, map[string]any{"window_id": th.WindowID, "path": p})
}

// LaunchApp starts an app on the computer.
func (c *Core) LaunchApp(appID string) {
	if cli := c.client(); cli != nil {
		_ = cli.LaunchApp(appID, "")
	}
}

// AgentControl turns the computer's agent screen on or off ("start", "stop"), or pauses or
// resumes its agent ("pause", "resume"). The answer comes as an EventAgent.
func (c *Core) AgentControl(action string) {
	if cli := c.client(); cli != nil {
		_ = cli.AgentControl(action)
	}
}

func (c *Core) client() *clientconn.Client {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cli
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
	if c.scanner == nil {
		c.scanner = discovery.NewScanner()
	}
	sc := c.scanner
	c.mu.Unlock()
	sc.Start(ctx, protocol.DefaultPort)
	self := c.DeviceID()
	relays := &relayBook{seen: map[string]relayEntry{}}
	go c.askForRelays(ctx, sc, relays)
	go func() {
		last := ""
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			var list []NearbyHost
			for _, h := range sc.List() {
				if h.Host.HostID == "" || h.Host.HostID == self || time.Since(h.LastSeen) > 15*time.Second {
					continue
				}
				list = append(list, NearbyHost{HostID: h.Host.HostID, Name: h.Host.Hostname, Endpoint: h.Endpoint, Source: h.Source, HasGUI: h.Host.HasGUI})
			}
			// Computers this phone doesn't reach itself, but one it does reach passes it on to.
			direct := map[string]bool{}
			for _, h := range list {
				direct[h.HostID] = true
			}
			for _, h := range relays.list() {
				if !direct[h.HostID] && h.HostID != self {
					direct[h.HostID] = true
					list = append(list, h)
				}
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
	c.mu.Unlock()
	if stop != nil {
		stop()
	}
}

// SignIn signs in to (or, with signUp, signs up for) an account on a gateway, binding this
// device's key to it. A bare host (gw.example.com) is resolved to the gateway's full address first. It
// answers relay.SignInResponse as JSON, with "gateway" set to the address to keep using.
func (c *Core) SignIn(gateway, username, password string, signUp bool) (string, error) {
	id := c.store.Identity()
	proof := relay.SignDeviceProof(id.DeviceID, c.deviceName, id.PrivateKey, time.Now())
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	gateway, err := relay.ResolveGateway(ctx, gateway)
	if err != nil {
		return "", err
	}
	var resp relay.SignInResponse
	if signUp {
		resp, err = relay.SignUp(ctx, gateway, strings.TrimSpace(username), password, proof)
	} else {
		resp, err = relay.SignIn(ctx, gateway, strings.TrimSpace(username), password, proof)
	}
	if err != nil {
		return "", err
	}
	b, _ := json.Marshal(struct {
		relay.SignInResponse
		Gateway string `json:"gateway"`
	}{resp, gateway})
	return string(b), nil
}

// ErrNotSignedIn is the message of FetchAccount's error when the token no longer works.
const ErrNotSignedIn = "not_signed_in"

// FetchAccount answers the account and its devices, relay.AccountInfo as JSON.
func (c *Core) FetchAccount(gateway, token string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	info, err := relay.FetchAccount(ctx, gateway, token)
	if errors.Is(err, relay.ErrNotSignedIn) {
		return "", errors.New(ErrNotSignedIn)
	}
	if err != nil {
		return "", err
	}
	b, _ := json.Marshal(info)
	return string(b), nil
}

// SignOut signs this device out of the account, forgetting the token on the gateway.
func (c *Core) SignOut(gateway, token string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = relay.SignOut(ctx, gateway, token)
}

// RemoveAccountDevice takes a device off the account.
func (c *Core) RemoveAccountDevice(gateway, token, deviceID string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return relay.RemoveAccountDevice(ctx, gateway, token, deviceID)
}

// Relays: every AnyRemote computer can pass a trusted device on to the computers it reaches. The
// phone asks the ones it reaches directly which those are.

type relayEntry struct {
	host NearbyHost
	seen time.Time
}

type relayBook struct {
	mu   sync.Mutex
	seen map[string]relayEntry // by host ID
}

func (b *relayBook) put(h NearbyHost) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if old, ok := b.seen[h.HostID]; ok && old.host.Source == "relay" && time.Since(old.seen) < 20*time.Second && old.host.Via < h.Via {
		return // keep one steady route rather than flip between computers
	}
	b.seen[h.HostID] = relayEntry{host: h, seen: time.Now()}
}

func (b *relayBook) list() []NearbyHost {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []NearbyHost
	for id, e := range b.seen {
		if time.Since(e.seen) > 30*time.Second {
			delete(b.seen, id)
			continue
		}
		out = append(out, e.host)
	}
	return out
}

// askForRelays asks, every few seconds, each computer the phone reaches directly (found nearby, or
// the one it's connected to) which other computers it can pass the phone on to.
func (c *Core) askForRelays(ctx context.Context, sc *discovery.Scanner, book *relayBook) {
	id := c.store.Identity()
	t := time.NewTicker(6 * time.Second)
	defer t.Stop()
	for {
		sources := map[string]string{} // endpoint -> name
		for _, h := range sc.List() {
			if h.Host.HostID != id.DeviceID && time.Since(h.LastSeen) < 15*time.Second && !strings.HasPrefix(h.Endpoint, "127.") {
				sources[h.Endpoint] = h.Host.Hostname
			}
		}
		c.mu.Lock()
		st := c.state
		c.mu.Unlock()
		if st.Phase == PhaseConnected && !strings.Contains(st.Endpoint, "://") && st.Endpoint != "" {
			sources[st.Endpoint] = st.Host.Hostname
		}
		for ep, name := range sources {
			go func(ep, name string) {
				cctx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
				defer cancel()
				peers, err := clientconn.FetchPeers(cctx, ep, id)
				if err != nil {
					return
				}
				for _, p := range peers {
					if p.HostID == id.DeviceID {
						continue
					}
					book.put(NearbyHost{HostID: p.HostID, Name: p.Hostname, HasGUI: p.HasGUI, Source: "relay", Via: name,
						Endpoint: clientconn.FormatForwardEndpoint(ep, p.HostID)})
				}
			}(ep, name)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// SendFile sends the file at path to the computer under name (its own name when empty), which
// saves it in ~/Downloads/AnyRemote and, with paste, pastes it into windowID (a picture lands in a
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

// ---- Account device chain: connecting without a pairing code ----
//
// Devices on the same account connect to each other without a pairing code. Each keeps its account's
// device chain (the signed list of the account's devices, devicechain) and checks it itself:
//
//  1. Once the account service lets this phone in (its device_status is "active"), fetch the chain
//     (GET /v1/chain answers {"records": [...]}) and hand it to SetAccountChain. Do it again whenever
//     the chain may have changed (a device was added or removed), e.g. after approving a device.
//  2. Connect as usual. A computer on the same account that has this phone on its chain lets it in
//     with no code. If the computer's chain is older, the core sends it the missing records on its own.
//  3. On signing out, call ClearAccountChain.
//
// A computer that doesn't know the phone (another account, or none) still asks for a pairing code
// (ErrorCode "pin_required"), exactly as before.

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
