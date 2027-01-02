package host

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"log"
	"maps"
	"math"
	"net"
	"net/http"
	"net/netip"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"

	"anyremote/internal/auth"
	"anyremote/internal/catalog"
	"anyremote/internal/clipimage"
	"anyremote/internal/devname"
	"anyremote/internal/discovery"
	"anyremote/internal/platform"
	"anyremote/internal/portfwd"
	"anyremote/internal/protocol"
	"anyremote/internal/ptymgr"
	"anyremote/internal/securechan"
	"anyremote/internal/tailnet"
	"anyremote/internal/transport"
	"anyremote/internal/wgnet"
)

const (
	wsReadTimeout      = 28 * time.Second
	wsWriteTimeout     = 20 * time.Second
	maxWSInFlightFrame = 2
	maxWSInFlightH264  = 30 // H.264 pictures are small; more may be on their way at once
)

type Config struct {
	ListenAddr     string
	Port           int
	ConfigDir      string
	FixedPIN       string
	ICEServers     []string
	Advertise      bool
	Platform       platform.Provider
	OnInputBlocked func() // local reminder after an authenticated control attempt
	AppVersion     string // the program's own version, for the devices' numbers
}

// Server runs the snowremoted host service (native semantic AI sessions + per-app GUI streaming + persistent PTY).
type Server struct {
	images           clipimage.Receiver
	blockedInput     chan struct{}
	lastBlockedInput atomic.Int64
	typing           typing // the keys and text devices sent (typing.go)

	cfg     Config
	auth    *auth.Store
	catalog *catalog.Registry
	pty     *ptymgr.Manager
	plat    platform.Provider
	httpSrv *http.Server
	// listenUDP opens the sockets for pictures on the tailnet: tailnet.ListenUDP, except in tests.
	listenUDP func(local netip.AddrPort) (net.PacketConn, error)
	privacy   privacyState // 隐私屏保: setPrivacy
	// clipOff: the computer's clipboard isn't shared with devices (SetClipboardSharing).
	clipOff atomic.Bool
	// routerPorts are ports of the router for direct connections (routerport.go).
	routerPorts routerPorts
	// stopTailnet stops serving on the in-process Tailscale node (internal/tailnet), if any.
	stopTailnet func()

	bonjourMu   sync.Mutex
	bonjourStop func()
	holdMu      sync.Mutex // windows whose size is changing, for arranging.go
	holds       map[uint32]time.Time
	holdWake    chan struct{} // closed and replaced whenever holds changes
	arrangeFrom time.Time     // since when the screen's windows have been put in place without a break

	stats systemStats

	appsMu sync.Mutex // the installed apps, for switcher.go
	apps   []platform.InstalledApp
	appsAt time.Time

	iconMu   sync.Mutex
	icons    map[string][]byte // app icons as PNG by "path@size"; nil entries mean none
	ln       net.Listener
	upgrader websocket.Upgrader

	accountReady   atomic.Bool            // verified account supplied by the current session
	chainAgent     chainAgent             // keeps the account chain fresh from the account service (chain_agent.go)
	groupRestoring bool                   // initial migration has no verified result yet, under pairMu
	groupKeys      map[string]string      // group member Ed25519 keys by device ID, under pairMu
	groupLegacy    map[string]bool        // members imported from legacy accounts (need inheritedAccess), under pairMu
	inherited      map[string]legacyGrant // prior local grants bound to the original enrollments, under pairMu

	clientsMu    sync.Mutex
	clients      map[*clientConn]struct{}
	authedWake   chan struct{}        // closed and replaced when a client authenticates (under clientsMu)
	disconnected map[string]time.Time // under clientsMu: require a fresh manual connection from these devices
	connLog      *connLog

	// Equal remote writes are redundant only while the system clipboard hasn't changed.
	clipWriteMu     sync.Mutex
	clipWriteHash   [32]byte
	clipWriteChange int64
	clipWriteImage  bool

	receivedMu sync.Mutex
	onReceived func(ReceivedFile) // OnFileReceived
	onText     func(deviceID, deviceName, text string, chat bool)
	onOnline   func(deviceID, deviceName string)
	sentTexts  map[string]sentText // by device (texts.go)

	mic       microphoneStream
	skydiveMu sync.Mutex // one composer shared by all clients
	aiMu      sync.Mutex
	aiStatus  map[uint32]protocol.AIStatus // what each AI app window is doing, by window ID
	unlockMu  sync.Mutex

	winRestoreMu sync.Mutex
	origWindows  map[uint32]savedWindowBounds

	pairMu   sync.Mutex
	approver PairingApprover
	// Who may come in (SetAccess); the zero values let everyone ask, as a computer always did.
	accountOff bool // disable account, device group and tailnet access
	pairingOff bool // no pairing code and no asking: only devices already trusted
	// accountOnly lets in only devices on this computer's account: no pairing code, no asking, and
	// devices paired by code before are not let in either (SetAccountOnly).
	accountOnly bool
	// lanAsking lets devices on the local network ask the person here even so, and lets in the ones
	// allowed that way (SetLANAsking).
	lanAsking     bool
	pairAsking    bool                 // one request on screen at a time
	pairAskID     string               // device ID currently being asked about
	pairAskCancel func()               // cancels the active prompt as gone when the same device retries
	pairAskDone   chan struct{}        // closed when the active askPairing clears pairAsking
	pairDenied    map[string]time.Time // devices refused lately, which aren't asked about again for a while
	approvalWait  time.Duration        // how long a question waits for its answer
	lanCheck      func(string) bool    // onLAN
	lanLastDenied time.Time            // the last refusal: then no unknown device may ask for a while
	// tailnetPeers are devices let in for being on this computer's Tailscale account (by device ID,
	// their public key). They remain subject to the saved approval policy.
	tailnetPeers map[string]string
	tailnetOwner func(ctx context.Context, remoteAddr string) (tailnet.Owned, bool) // tailnet.Owner
}

func (s *Server) noteTailnetPeer(deviceID, pub string) {
	s.pairMu.Lock()
	defer s.pairMu.Unlock()
	if s.tailnetPeers == nil {
		s.tailnetPeers = map[string]string{}
	}
	s.tailnetPeers[deviceID] = pub
}

func (s *Server) isTailnetPeer(deviceID, pub string) bool {
	s.pairMu.Lock()
	defer s.pairMu.Unlock()
	return pub != "" && s.tailnetPeers[deviceID] == pub
}

// PairingRequest is a device asking the person at this computer to let it in (no pairing code).
type PairingRequest struct {
	DeviceID   string
	DeviceName string
	// Code is the six digits the device shows too: the same on both screens means nobody in between.
	Code string
	// SameAccount: it is on this computer's Tailscale account, and hasn't been allowed here yet.
	SameAccount bool
}

// PairingApprover asks the person at this computer whether to let a device in, and answers when they
// do. It gives up (false) when ctx ends.
type PairingApprover func(ctx context.Context, req PairingRequest) bool

// pairingDeniedCooldown keeps a refused device from asking again right away.
const pairingDeniedCooldown = 30 * time.Second

// SetPairingApprover lets devices ask to be let in without a code; nil (the default, e.g. a computer
// with nobody at a screen) wants the code.
func (s *Server) SetPairingApprover(fn PairingApprover) {
	s.pairMu.Lock()
	s.approver = fn
	s.pairMu.Unlock()
}

// SetAccess says who may connect: devices on this computer's account (account), and other devices with
// the pairing code or by asking the person here (pairing). Devices paired before stay trusted either
// way. Connections no longer allowed are dropped.
func (s *Server) SetAccess(account, pairing bool) {
	s.pairMu.Lock()
	s.accountOff, s.pairingOff = !account, !pairing
	s.pairMu.Unlock()
	s.clientsMu.Lock()
	var drop []*clientConn
	for c := range s.clients {
		if c.authed && !s.mayStay(c.deviceID, c.devicePub) {
			drop = append(drop, c)
		}
	}
	s.clientsMu.Unlock()
	for _, c := range drop {
		c.close()
	}
}

// SetAccountOnly lets in only the devices on this computer's account, as the app's computer does:
// nobody gets in with a pairing code or by asking here, and devices paired that way before are
// dropped. Connections no longer allowed are closed.
func (s *Server) SetAccountOnly(on bool) {
	s.pairMu.Lock()
	s.accountOnly = on
	account, pairing := !s.accountOff, !s.pairingOff
	s.pairMu.Unlock()
	s.SetAccess(account, pairing)
}

// SetLANAsking lets devices on this computer's local network that aren't on its account ask the person
// here to let them in (SetPairingApprover), also when only account devices may come in otherwise. Off
// (the default), nobody asks, and the devices let in that way are dropped until it is on again.
func (s *Server) SetLANAsking(on bool) {
	s.pairMu.Lock()
	s.lanAsking = on
	account, pairing := !s.accountOff, !s.pairingOff
	s.pairMu.Unlock()
	s.SetAccess(account, pairing)
}

func (s *Server) isLANAsking() bool {
	s.pairMu.Lock()
	defer s.pairMu.Unlock()
	return s.lanAsking
}

func (s *Server) access() (account, pairing bool) {
	s.pairMu.Lock()
	defer s.pairMu.Unlock()
	return !s.accountOff, !s.pairingOff && !s.accountOnly
}

func (s *Server) isAccountOnly() bool {
	s.pairMu.Lock()
	defer s.pairMu.Unlock()
	return s.accountOnly
}

// trustedNow is IsTrusted as SetAccess and SetAccountOnly have it: with the account off, only devices
// paired themselves; account-only, devices on the same account or paired into the device group.
func (s *Server) trustedNow(deviceID, pub string) bool {
	account, _ := s.access()
	if s.pairedInGroup(deviceID, pub) || s.inheritedAccess(deviceID, pub) || s.isLANAsking() && s.auth.IsAllowedPeer(deviceID, pub) {
		return true
	}
	if account && s.accountAvailable() && (s.auth.IsAccountPeer(deviceID, pub) || s.auth.IsChainPeer(deviceID, pub)) {
		return true
	}
	// Imported memberships use inheritedAccess above. Independent local
	// pairings still follow the current account-only policy.
	return s.auth.IsPairedPeer(deviceID, pub) && (!s.isAccountOnly() ||
		account && (s.inGroup(deviceID, pub) || s.isTailnetPeer(deviceID, pub)))
}

// A combined host may have account files left by a pre-migration build.
// Only its signed-in app can reactivate account access. A standalone account
// host still owns its cached approvals across restarts.
func (s *Server) accountAvailable() bool {
	if s.accountReady.Load() {
		return true
	}
	s.pairMu.Lock()
	standalone := s.groupKeys == nil
	s.pairMu.Unlock()
	if standalone {
		s.auth.KeepAccess()
	}
	return standalone
}

// mayStay reports whether a connected device is still let in.
func (s *Server) mayStay(deviceID, pub string) bool {
	return s.trustedNow(deviceID, pub)
}

// canAskPairing reports whether a device's request, from the address remote, may go to the person at
// this computer; wait is true when it may, but not so soon after a refusal.
func (s *Server) canAskPairing(deviceID, remote string) (ok, wait bool) {
	s.pairMu.Lock()
	defer s.pairMu.Unlock()
	if s.approver == nil || s.auth.PairingLocked() {
		return false, false
	}
	if !s.pairingOff && !s.accountOnly {
		return time.Since(s.pairDenied[deviceID]) > pairingDeniedCooldown, false // the code is left to it
	}
	if !s.lanAsking || !s.lanCheck(remote) {
		return false, false
	}
	// Refusing one device quiets them all: a new device ID costs nothing to make up.
	wait = time.Since(s.lanLastDenied) <= pairingDeniedCooldown
	return !wait, wait
}

// mustAskFirst reports whether a device on this computer's Tailscale account needs a yes from the person
// here first. Tailscale only says which account a device is on, and whoever takes that account or
// Tailscale over can add devices to it under any name: so it earns a question, never a way in. What
// lets a device in by itself is its key, allowed here before.
//
// A device that came in unasked by the Tailscale built into SnowRemote with a version up to 0.2.10 keeps
// coming in by the key kept then, until that trust is removed. Nobody is
// locked out by the update.
func (s *Server) mustAskFirst(peer tailnet.Owned, deviceID, pub string) bool {
	account, _ := s.access()
	known := peer.BuiltIn && account && s.auth.IsPairedPeer(deviceID, pub)
	return !known && !s.auth.IsAllowedPeer(deviceID, pub)
}

func (s *Server) canAsk() bool {
	s.pairMu.Lock()
	defer s.pairMu.Unlock()
	return s.approver != nil
}

// deniedLately reports whether the person here refused this device a moment ago.
func (s *Server) deniedLately(deviceID string) bool {
	s.pairMu.Lock()
	defer s.pairMu.Unlock()
	return time.Since(s.pairDenied[deviceID]) <= pairingDeniedCooldown
}

// approvalPingEvery is how often a device waiting to be allowed is checked to still be there.
const approvalPingEvery = 250 * time.Millisecond

// askPairing shows one request at a time and waits for the answer. alive reports whether the device is
// still waiting; the question goes away when it isn't. If the same device cancels and immediately
// reconnects before the old connection finishes closing, the stale prompt is dismissed and replaced.
func (s *Server) askPairing(req PairingRequest, alive func() bool) (bool, string, string) {
	var (
		fn     PairingApprover
		ctx    context.Context
		cancel context.CancelFunc
		gone   atomic.Bool
		done   chan struct{}
	)
	for {
		s.pairMu.Lock()
		fn = s.approver
		if fn == nil {
			s.pairMu.Unlock()
			return false, protocol.DenyReasonApprovalRequired, "这台电脑当前无法弹出授权确认，请在电脑上打开 SnowRemote 并允许连接后重试"
		}
		if s.pairAsking {
			if req.DeviceID != "" && s.pairAskID == req.DeviceID && s.pairAskCancel != nil {
				cancelPrev := s.pairAskCancel
				donePrev := s.pairAskDone
				s.pairMu.Unlock()
				cancelPrev()
				select {
				case <-donePrev:
				case <-time.After(2 * time.Second):
					return false, protocol.DenyReasonBusy, "电脑正在确认另一台设备的连接请求，请稍后再试"
				}
				continue
			}
			s.pairMu.Unlock()
			return false, protocol.DenyReasonBusy, "电脑正在确认另一台设备的连接请求，请稍后再试"
		}
		ctx, cancel = context.WithTimeout(context.Background(), s.approvalWait)
		done = make(chan struct{})
		s.pairAsking = true
		s.pairAskID = req.DeviceID
		s.pairAskCancel = func() {
			gone.Store(true)
			cancel()
		}
		s.pairAskDone = done
		s.pairMu.Unlock()
		break
	}

	go func() {
		t := time.NewTicker(approvalPingEvery)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if !alive() {
					gone.Store(true)
					cancel()
					return
				}
			}
		}
	}()
	ok := fn(ctx, req)
	timedOut := ctx.Err() != nil
	cancel()
	if gone.Load() {
		ok = false
	}

	s.pairMu.Lock()
	s.pairAsking = false
	s.pairAskID = ""
	s.pairAskCancel = nil
	s.pairAskDone = nil
	if !ok && !gone.Load() {
		s.lanLastDenied = time.Now()
		if s.pairDenied == nil {
			s.pairDenied = map[string]time.Time{}
		}
		for id, at := range s.pairDenied {
			if time.Since(at) > pairingDeniedCooldown {
				delete(s.pairDenied, id)
			}
		}
		s.pairDenied[req.DeviceID] = time.Now()
	}
	close(done)
	s.pairMu.Unlock()
	if ok {
		return true, "", ""
	}
	if timedOut {
		return false, protocol.DenyReasonTimeout, "等待电脑端确认超时"
	}
	return false, protocol.DenyReasonRejected, "电脑端拒绝了此设备的连接请求"
}

type savedWindowBounds struct {
	WindowID uint32
	PID      int
	AppName  string
	X, Y     float64
	HasPos   bool // X, Y are where the window was: a resize may move it up to fit the new height
	Width    float64
	Height   float64
	Owner    *clientConn
}

// windowMover is a platform that can also move windows (macOS), so a restore puts them back
// where they were as well as at their size.
type windowMover interface {
	MoveWindow(windowID uint32, x, y float64) error
}

// restoreWindow gives a window back the size, and position, it had before the phone resized it.
func (s *Server) restoreWindow(t savedWindowBounds) {
	if r, ok := s.plat.(platform.WindowRestorer); ok && r.RestoreWindow(t.WindowID) {
		return
	}
	_ = s.plat.ResizeWindow(t.WindowID, t.Width, t.Height)
	if m, ok := s.plat.(windowMover); ok && t.HasPos {
		_ = m.MoveWindow(t.WindowID, t.X, t.Y)
	}
}

func NewServer(cfg Config) (*Server, error) {
	if cfg.Port == 0 {
		cfg.Port = protocol.DefaultPort
	}
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = fmt.Sprintf(":%d", cfg.Port)
	}
	store, err := auth.LoadOrCreateStore(cfg.ConfigDir, cfg.FixedPIN)
	if err != nil {
		return nil, err
	}
	plat := cfg.Platform
	if plat == nil {
		plat, err = platform.NewProvider()
		if err != nil {
			return nil, err
		}
	}
	// One that was killed while a phone spoke left the Mac with the phone as its microphone.
	if m, ok := plat.(platform.MicrophoneOutput); ok {
		m.CloseMicrophone()
	}

	cat := catalog.NewRegistry()
	s := &Server{
		blockedInput: make(chan struct{}, 1),
		approvalWait: protocol.PairingApprovalTimeout,
		lanCheck:     onLAN,
		tailnetOwner: tailnet.Owner,
		cfg:          cfg,
		auth:         store,
		catalog:      cat,
		plat:         plat,
		listenUDP:    tailnet.ListenUDP,
		upgrader: websocket.Upgrader{
			CheckOrigin:       func(r *http.Request) bool { return true },
			EnableCompression: false, // every post-challenge frame is AEAD-encrypted (incompressible)
		},
		clients:     make(map[*clientConn]struct{}),
		authedWake:  make(chan struct{}),
		holdWake:    make(chan struct{}),
		connLog:     newConnLog(cfg.ConfigDir),
		origWindows: make(map[uint32]savedWindowBounds),
	}
	s.pty = ptymgr.NewManager(func(sessionID string, exitCode int) {
		s.broadcastEnvelope(protocol.MsgTermExit, protocol.TermExitNotice{
			SessionID: sessionID,
			ExitCode:  exitCode,
		})
	})
	warmWakeTargets()
	s.recoverPendingWindowLedger()
	return s, nil
}

// SetClipboardSharing turns the sharing of this computer's clipboard with devices on (the default) or off.
func (s *Server) SetClipboardSharing(on bool) { s.clipOff.Store(!on) }

// ClipboardSharing reports whether this computer's clipboard is shared with devices.
func (s *Server) ClipboardSharing() bool { return !s.clipOff.Load() }

func (s *Server) PIN() string {
	return s.auth.PIN()
}

// PINExpiresAt reports when the current pairing code expires; zero for a fixed code.
func (s *Server) PINExpiresAt() time.Time {
	return s.auth.PINExpiresAt()
}

func (s *Server) RotatePIN() string {
	return s.auth.RotatePIN()
}

func (s *Server) TrustedPeers() []auth.TrustedPeer {
	peers := s.auth.TrustedPeers()
	s.pairMu.Lock()
	defer s.pairMu.Unlock()
	if len(s.inherited) == 0 {
		return peers
	}
	// Include migrated grants in the existing local removal controls.
	seen := make(map[string]bool, len(peers))
	for _, p := range peers {
		seen[p.DeviceID] = true
	}
	start := len(peers)
	for id, g := range s.inherited {
		if !seen[id] && s.groupKeys[id] == g.Key {
			peers = append(peers, auth.TrustedPeer{DeviceID: id, DeviceName: g.Name, PublicKey: g.Key})
		}
	}
	sort.Slice(peers[start:], func(i, j int) bool { return peers[start+i].DeviceID < peers[start+j].DeviceID })
	return peers
}

func (s *Server) RemoveTrustedPeer(deviceID string) {
	s.pairMu.Lock()
	delete(s.tailnetPeers, deviceID) // or it would still come in from the local network
	s.forgetInheritedLocked(deviceID)
	s.pairMu.Unlock()
	s.auth.RemoveTrustedPeer(deviceID)
}

func (s *Server) Permissions() platform.PermissionStatus {
	return s.plat.Permissions()
}

func (s *Server) RequestPermissions() {
	s.plat.RequestPermissions()
}

// HostID is HostInfo's HostID alone, without asking the system about permissions and the lock: cheap
// enough for every frame of a UI.
func (s *Server) HostID() string { return s.auth.Identity().DeviceID }

// inputBlockedBy is the window that keeps input from reaching any (platform.InputBlocker).
func (s *Server) inputBlockedBy() string {
	if b, ok := s.plat.(platform.InputBlocker); ok {
		return b.InputBlockedBy()
	}
	return ""
}

func (s *Server) HostInfo() protocol.HostInfo {
	perms := s.plat.Permissions()
	lock := s.plat.LockStatus()
	hostname := devname.Get()
	if hostname == "" {
		hostname = s.auth.Identity().DeviceName
	}
	s.winRestoreMu.Lock()
	resizedCount := len(s.origWindows)
	s.winRestoreMu.Unlock()

	wake, wakeReady := wakeTargets()
	_, spaces := s.plat.(platform.SpaceSwitcher)
	_, appList := s.plat.(platform.AppLister)
	_, closes := s.plat.(platform.WindowCloser)
	sky, hasSky := s.plat.(platform.SkydiveController)
	_, mic := s.plat.(platform.MicrophoneOutput)
	curtain, interactive := s.plat.(platform.InteractiveCurtain)
	return protocol.HostInfo{
		Spaces:                 spaces && !lock.Secure && !lock.ScreenLocked && !lock.SessionDisconnected,
		AppList:                appList,
		SystemStats:            true,
		CloseWindow:            closes,
		FrontWindow:            perms.HasGUI,
		HostID:                 s.auth.Identity().DeviceID,
		Hostname:               hostname,
		OS:                     runtime.GOOS,
		Arch:                   runtime.GOARCH,
		Version:                protocol.ProtocolVersion,
		DeviceGroup:            true,
		HasGUI:                 perms.HasGUI,
		ScreenRecordingGranted: perms.ScreenRecording,
		AccessibilityGranted:   perms.Accessibility,
		ScreenLocked:           lock.ScreenLocked,
		SessionDisconnected:    lock.SessionDisconnected,
		CanUnlock:              lock.CanUnlock,
		LoginUser:              lock.LoginUser,
		UnlockPublicKey:        s.auth.UnlockPublicKeyBase64(),

		UnlockEscrow:   true,
		ResizedWindows: resizedCount,
		Addresses:      discovery.LocalIPv4Addresses(),
		Port:           s.cfg.Port,
		Power:          s.powerActions(),
		WindowVoice:    true,
		Microphone:     mic && platform.OfferMicrophone,
		PrivacyCurtain: interactive && curtain.PrivacyAvailable(),
		Skydive:        hasSky && sky.HasSkydive(),
		InputAck:       true,
		GameInput:      runtime.GOOS == "windows",
		Wake:           wake,
		WakeReady:      wakeReady,
	}
}

func (s *Server) Snapshot() protocol.StateSnapshot {
	wins, _ := s.plat.ListWindows()
	s.winRestoreMu.Lock()
	for i := range wins {
		if orig, ok := s.origWindows[wins[i].WindowID]; ok {
			wins[i].OriginalBounds = &protocol.Rect{Width: orig.Width, Height: orig.Height}
		}
	}
	s.winRestoreMu.Unlock()
	s.aiMu.Lock()
	for i := range wins {
		wins[i].AIStatus = s.aiStatus[wins[i].WindowID]
	}
	s.aiMu.Unlock()
	snap := protocol.StateSnapshot{
		Host:     s.HostInfo(),
		Apps:     s.catalog.Snapshot(wins),
		Sessions: s.pty.List(),
	}
	if sw, ok := s.plat.(platform.SpaceSwitcher); ok && snap.Host.Spaces {
		snap.Host.SpaceCount = sw.SpaceCount()
		snap.Host.Spaces = snap.Host.SpaceCount > 0
		if si, ok := s.plat.(platform.SpaceIndexer); ok && snap.Host.Spaces {
			snap.Host.CurrentSpace = si.CurrentSpace()
		}
		if sn, ok := s.plat.(platform.SpaceNamer); ok && snap.Host.Spaces {
			snap.Host.SpaceNames = sn.SpaceNames()
		}
	}
	snap.Host.InputBlockedBy = s.inputBlockedBy() // not in HostInfo, which strangers get too
	if dl, ok := s.plat.(platform.DisplayLister); ok {
		snap.Displays, _ = dl.ListDisplays()
	}
	return snap
}

func isSelfSnowRemoteWindow(w protocol.WindowInfo) bool {
	return w.BundleID == "com.snowremote.app" || w.BundleID == "dev.anyremote.app" || strings.EqualFold(w.AppName, "SnowRemote") || strings.EqualFold(w.AppName, "AnyRemote")
}

func isMobilePortraitShrunkBounds(w, h float64) bool {
	return w >= 360 && w <= 640 && h >= 500 && h <= 1400
}

func (s *Server) recordOriginalBoundsBeforeResize(windowID uint32, targetW, targetH float64, owner *clientConn) {
	if windowID == 0 || targetW <= 0 || targetH <= 0 {
		return
	}
	wins, _ := s.plat.ListWindows()
	var curX, curY, curW, curH float64
	var curPID int
	var curApp string
	found := false
	for _, w := range wins {
		if w.WindowID == windowID {
			curX, curY, curW, curH = w.Bounds.X, w.Bounds.Y, w.Bounds.Width, w.Bounds.Height
			curPID, curApp = w.PID, w.AppName
			found = true
			break
		}
	}

	s.winRestoreMu.Lock()
	changed := false
	if existing, ok := s.origWindows[windowID]; ok {
		if math.Abs(existing.Width-targetW) <= 6 && math.Abs(existing.Height-targetH) <= 6 {
			delete(s.origWindows, windowID)
			changed = true
		} else {
			existing.Owner = owner
			if existing.PID == 0 {
				existing.PID = curPID
			}
			if existing.AppName == "" {
				existing.AppName = curApp
			}
			s.origWindows[windowID] = existing
			changed = true
		}
	} else {
		if !found || curW < 300 || curH < 240 || isMobilePortraitShrunkBounds(curW, curH) {
			curW, curH = 1440, 900
		}
		if math.Abs(curW-targetW) > 6 || math.Abs(curH-targetH) > 6 {
			s.origWindows[windowID] = savedWindowBounds{
				WindowID: windowID,
				PID:      curPID,
				AppName:  curApp,
				X:        curX,
				Y:        curY,
				HasPos:   found,
				Width:    curW,
				Height:   curH,
				Owner:    owner,
			}
			changed = true
		}
	}
	var ledger windowRestoreLedger
	if changed {
		ledger = s.snapshotWindowLedgerLocked()
	}
	s.winRestoreMu.Unlock()
	if changed {
		s.writeWindowLedger(ledger)
	}
}

func (s *Server) restoreWindowsOwnedBy(owner *clientConn) int {
	return s.restoreWindowsMatching(func(item savedWindowBounds) bool {
		return item.Owner == owner
	})
}

func (s *Server) restoreWindowOwnedBy(owner *clientConn, windowID uint32) int {
	if windowID == 0 {
		return s.restoreWindowsOwnedBy(owner)
	}
	return s.restoreWindowsMatching(func(item savedWindowBounds) bool {
		return item.Owner == owner && item.WindowID == windowID
	})
}

func (s *Server) restoreOtherWindowsOwnedBy(owner *clientConn, keepWindowID uint32) int {
	return s.restoreWindowsMatching(func(item savedWindowBounds) bool {
		return item.Owner == owner && item.WindowID != keepWindowID
	})
}

func (s *Server) restoreWindowsMatching(match func(savedWindowBounds) bool) int {
	s.winRestoreMu.Lock()
	var targets []savedWindowBounds
	for wid, item := range s.origWindows {
		if match(item) {
			targets = append(targets, item)
			delete(s.origWindows, wid)
		}
	}
	var ledger windowRestoreLedger
	if len(targets) > 0 {
		ledger = s.snapshotWindowLedgerLocked()
	}
	s.winRestoreMu.Unlock()

	if len(targets) > 0 {
		s.writeWindowLedger(ledger)
	}
	for _, t := range targets {
		s.restoreWindow(t)
	}
	if len(targets) > 0 {
		go func() {
			time.Sleep(100 * time.Millisecond)
			s.broadcastEnvelope(protocol.MsgStateSnapshot, s.Snapshot())
		}()
	}
	return len(targets)
}

// RestoreWindows restores a specific window (windowID > 0) or all mobile-resized windows (windowID == 0).
func (s *Server) RestoreWindows(windowID uint32) int {
	var targets []savedWindowBounds
	s.winRestoreMu.Lock()
	if windowID > 0 {
		if item, ok := s.origWindows[windowID]; ok {
			targets = append(targets, item)
			delete(s.origWindows, windowID)
		}
	} else {
		for wid, item := range s.origWindows {
			targets = append(targets, item)
			delete(s.origWindows, wid)
		}
	}
	var ledger windowRestoreLedger
	if len(targets) > 0 {
		ledger = s.snapshotWindowLedgerLocked()
	}
	s.winRestoreMu.Unlock()
	if len(targets) > 0 {
		s.writeWindowLedger(ledger)
	}

	restoredSet := map[uint32]bool{}
	for _, t := range targets {
		restoredSet[t.WindowID] = true
		s.restoreWindow(t)
	}

	// Catch any desktop window still stuck at mobile 500×820 portrait dimensions from an earlier run
	if windowID == 0 || len(restoredSet) == 0 {
		wins, _ := s.plat.ListWindows()
		for _, w := range wins {
			if isSelfSnowRemoteWindow(w) {
				continue
			}
			if windowID > 0 && w.WindowID != windowID {
				continue
			}
			if !restoredSet[w.WindowID] && isMobilePortraitShrunkBounds(w.Bounds.Width, w.Bounds.Height) {
				restoredSet[w.WindowID] = true
				_ = s.plat.ResizeWindow(w.WindowID, 1440, 900)
			}
		}
	}

	if len(restoredSet) > 0 {
		go func() {
			time.Sleep(100 * time.Millisecond)
			s.broadcastEnvelope(protocol.MsgStateSnapshot, s.Snapshot())
		}()
	}
	return len(restoredSet)
}

func (s *Server) Start(ctx context.Context) error {
	lc := net.ListenConfig{KeepAlive: 15 * time.Second}
	ln, err := lc.Listen(ctx, "tcp", s.cfg.ListenAddr)
	if err != nil {
		return err
	}
	s.ln = ln
	if tcpAddr, ok := ln.Addr().(*net.TCPAddr); ok {
		s.cfg.Port = tcpAddr.Port
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/info", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		info := s.HostInfo()
		info.PublicKey = s.auth.Identity().PublicKeyBase64()
		_ = json.NewEncoder(w).Encode(info)
	})
	mux.HandleFunc("/ws", s.handleWebSocket)
	s.registerMobileStandaloneRoutes(mux)

	s.httpSrv = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 15 * time.Second,
	}

	// The same routes on the in-process Tailscale node, whenever it runs. Its network is its own, so
	// the usual port is free there even when this one isn't: devices on the tailnet look there.
	// And on the user's own WireGuard network (internal/wgnet), the same way.
	stops := []func(){tailnet.Serve(protocol.DefaultPort, mux), wgnet.Serve(protocol.DefaultPort, mux)}
	if s.cfg.Port != protocol.DefaultPort {
		stops = append(stops, tailnet.Serve(s.cfg.Port, mux), wgnet.Serve(s.cfg.Port, mux))
	}
	s.stopTailnet = func() {
		for _, stop := range stops {
			stop()
		}
	}

	if s.cfg.Advertise {
		notifyCtx, cancelNotify := context.WithCancel(ctx)
		stops = append(stops, cancelNotify)
		addr := ln.Addr().(*net.TCPAddr)
		go discovery.NotifyPhones(notifyCtx, addr.Port == protocol.DefaultPort && addr.IP.IsUnspecified(), s.skipPhoneNotice)
		if err := discovery.StartAdvertiser(ctx, s.HostInfo); err != nil {
			log.Printf("[snowremoted] UDP LAN advertiser notice: %v", err)
		}
		discovery.StartWebAdvertiser(ctx, func() protocol.HostInfo {
			hi := s.HostInfo()
			hi.Port = s.Port()
			return hi
		})
		go func() {
			if ctx.Err() == nil {
				s.startBonjour()
			}
		}()
	}

	go func() {
		<-ctx.Done()
		_ = s.Shutdown()
	}()

	go func() {
		if ctx.Err() != nil {
			return
		}
		// Windows can't be unlocked from here, but says when its input is blocked.
		if _, says := s.plat.(platform.InputBlocker); says || s.plat.LockStatus().CanUnlock {
			go s.watchLockStateLoop(ctx)
		}
		if perms := s.plat.Permissions(); perms.HasGUI && perms.Accessibility {
			s.RestoreWindows(0)
		}
	}()
	go s.watchAIStatusLoop(ctx)

	go func() {
		if err := s.httpSrv.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("[snowremoted] http serve stopped: %v", err)
		}
	}()

	return nil
}

func (s *Server) Port() int {
	return s.cfg.Port
}

// startBonjour registers the host as a Bonjour/mDNS service (_snowremote._tcp, plus _anyremote._tcp
// for older controllers), which is how iPhones and iPads find it without Apple's multicast
// entitlement. On macOS it registers with the system's mDNSResponder; on Windows, Linux and
// headless hosts without a native ServiceAdvertiser it runs SnowRemote's built-in mDNS responder.
func (s *Server) startBonjour() {
	info := s.HostInfo()
	info.Port = s.Port()
	txt := discovery.BonjourTXT(info, s.Port())
	if adv, ok := s.plat.(platform.ServiceAdvertiser); ok {
		var stops []func()
		for _, regtype := range []string{protocol.BonjourType, protocol.LegacyBonjourType} {
			stop, err := adv.AdvertiseService(info.Hostname, regtype, s.Port(), txt)
			if err != nil {
				log.Printf("[snowremoted] Bonjour notice (%s): %v", regtype, err)
				continue
			}
			stops = append(stops, stop)
		}
		if len(stops) > 0 {
			s.bonjourMu.Lock()
			s.bonjourStop = func() {
				for _, fn := range stops {
					fn()
				}
			}
			s.bonjourMu.Unlock()
			return
		}
	}
	bctx, cancel := context.WithCancel(context.Background())
	if err := discovery.AdvertiseMDNS(bctx, func() protocol.HostInfo {
		hi := s.HostInfo()
		hi.Port = s.Port()
		return hi
	}); err != nil {
		cancel()
		log.Printf("[snowremoted] mDNS advertiser notice: %v", err)
		return
	}
	s.bonjourMu.Lock()
	s.bonjourStop = cancel
	s.bonjourMu.Unlock()
}

func (s *Server) stopBonjour() {
	s.bonjourMu.Lock()
	stop := s.bonjourStop
	s.bonjourStop = nil
	s.bonjourMu.Unlock()
	if stop != nil {
		stop()
	}
}

func (s *Server) Shutdown() error {
	if s.stopTailnet != nil {
		s.stopTailnet()
	}
	s.stopBonjour()
	s.SetAccountSession(nil)
	s.clientsMu.Lock()
	conns := make([]*clientConn, 0, len(s.clients))
	for c := range s.clients {
		conns = append(conns, c)
	}
	s.clientsMu.Unlock()
	for _, c := range conns {
		c.restoreOnClose.Store(true)
		c.close()
	}
	s.SetPortMapping(false)
	defer giveBackPorts()
	s.RestoreWindows(0)
	s.pty.CloseAll()
	_ = s.plat.Close()
	if s.httpSrv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		return s.httpSrv.Shutdown(ctx)
	}
	return nil
}

// ActiveClient is a controller device connected and authenticated right now.
type ActiveClient struct {
	DeviceID    string
	DeviceName  string
	Platform    string
	ConnectedAt time.Time
	// StreamingWindowID is the window it is streaming, 0 when none.
	StreamingWindowID uint32
	// P2P is true when its media goes over a WebRTC peer connection.
	P2P bool
	// Tailnet is true when it came in over Tailscale (from a 100.x / fd7a: address).
	Tailnet bool
}

// ActiveClients lists the authenticated controllers connected now, oldest first (then by device ID).
func (s *Server) ActiveClients() []ActiveClient {
	s.clientsMu.Lock()
	conns := make([]*clientConn, 0, len(s.clients))
	var out []ActiveClient
	for c := range s.clients {
		if c.authed {
			conns = append(conns, c)
			out = append(out, ActiveClient{DeviceID: c.deviceID, DeviceName: c.deviceName, Platform: c.platform, ConnectedAt: c.connectedAt})
		}
	}
	s.clientsMu.Unlock()
	for i, c := range conns {
		if c.ws != nil {
			if host, _, err := net.SplitHostPort(c.ws.RemoteAddr().String()); err == nil {
				out[i].Tailnet = tailnet.IsTailnetHost(host)
			}
		}
		c.streamMu.Lock()
		out[i].StreamingWindowID = c.primary
		c.streamMu.Unlock()
		c.rtcMu.Lock()
		out[i].P2P = c.rtc != nil && c.rtc.IsConnected()
		c.rtcMu.Unlock()
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].ConnectedAt.Equal(out[j].ConnectedAt) {
			return out[i].ConnectedAt.Before(out[j].ConnectedAt)
		}
		return out[i].DeviceID < out[j].DeviceID
	})
	return out
}

// InUse reports whether a device watches this computer, hears it, speaks to it (说话, which goes on with
// the phone locked and no picture) or has one of its terminals open.
// One that is only connected doesn't count: two computers' home pages stay connected to each other.
func (s *Server) InUse() bool {
	if s.mic.inUse() {
		return true
	}
	s.clientsMu.Lock()
	conns := make([]*clientConn, 0, len(s.clients))
	for c := range s.clients {
		if c.authed {
			conns = append(conns, c)
		}
	}
	s.clientsMu.Unlock()
	for _, c := range conns {
		c.streamMu.Lock()
		used := len(c.streams) > 0
		c.streamMu.Unlock()
		c.termMu.Lock()
		for id := range c.termUnsub {
			// One that has ended stays on the device's screen, but nothing is lost with it.
			if sess, ok := s.pty.Get(id); ok && sess.Running() {
				used = true
			}
		}
		c.termMu.Unlock()
		c.audioMu.Lock()
		used = used || c.audioCancel != nil
		c.audioMu.Unlock()
		if used {
			return true
		}
	}
	return false
}

// DisconnectClient ends this device's sessions until the user explicitly connects again.
// Record that decision before closing any socket: a viewer can retry before the others close.
func (s *Server) DisconnectClient(deviceID string) int {
	if deviceID == "" {
		return 0
	}
	s.clientsMu.Lock()
	if s.disconnected == nil {
		s.disconnected = make(map[string]time.Time)
	}
	s.disconnected[deviceID] = time.Now()
	var list []*clientConn
	for c := range s.clients {
		if c.authed && c.deviceID == deviceID {
			c.authed = false
			list = append(list, c)
		}
	}
	s.clientsMu.Unlock()
	// A stalled viewer should not delay stopping the others.
	var done sync.WaitGroup
	for _, c := range list {
		done.Go(func() { c.closeSession(true) })
	}
	done.Wait()
	return len(list)
}

// mayResume is checked with clientsMu held, including when publishing a new
// authenticated connection. Older clients only set AskApproval on a user action.
func (s *Server) mayResume(hello protocol.HelloRequest, started time.Time) bool {
	at, stopped := s.disconnected[hello.DeviceID]
	if !stopped {
		return true
	}
	manual := hello.Intent == protocol.ConnectManual || hello.Intent == "" && hello.AskApproval
	return manual && !hello.Peek && started.After(at)
}

func (c *clientConn) refuseResume(reqID string, hello protocol.HelloRequest) {
	code := protocol.ErrCodeHostDisconnected
	if hello.Intent == "" {
		code = protocol.ErrCodePairingDenied // older clients already stop retrying on this code
	}
	c.sendSyncError(reqID, code, "对方电脑已断开连接，请手动重新连接")
}

func (s *Server) broadcastEnvelope(msgType protocol.MessageType, payload any) {
	env, err := protocol.NewEnvelope(msgType, "", payload)
	if err != nil {
		return
	}
	s.clientsMu.Lock()
	list := make([]*clientConn, 0, len(s.clients))
	for c := range s.clients {
		if c.authed {
			list = append(list, c)
		}
	}
	s.clientsMu.Unlock()
	for _, c := range list {
		_ = c.sendEnvelope(env)
	}
}

// Do not replay a rejected press or text. Wake the normal snapshot publisher
// immediately and coalesce a held key, scroll, or batch of text.
func (c *clientConn) applyInput(ev protocol.InputEvent) {
	s := c.srv
	err := s.plat.InjectInput(ev)
	if err == nil && ev.Probe != 0 {
		c.feedback.input(ev, uint64(time.Now().UnixMicro()))
	}
	if !errors.Is(err, platform.ErrInputBlocked) {
		return
	}
	now, last := time.Now().UnixMilli(), s.lastBlockedInput.Load()
	if now >= last && now-last < 500 || !s.lastBlockedInput.CompareAndSwap(last, now) {
		return
	}
	select {
	case s.blockedInput <- struct{}{}:
	default:
	}
}

func (s *Server) watchLockStateLoop(ctx context.Context) {
	lastLock, lastBlocked := s.plat.LockStatus(), s.inputBlockedBy()
	tk := time.NewTicker(1200 * time.Millisecond)
	defer tk.Stop()
	var lastReminder time.Time
	for {
		if !s.hasAuthedClient() {
			tk.Stop()
			if !s.waitAuthed(ctx) {
				return
			}
			tk.Reset(1200 * time.Millisecond)
		}
		attempt := false
		select {
		case <-ctx.Done():
			return
		case <-s.blockedInput:
			attempt = true
		case <-tk.C:
		}
		if !s.hasAuthedClient() {
			continue
		}
		lock := s.plat.LockStatus()
		curBlocked := s.inputBlockedBy()
		// UAC can stop the picture and input altogether. Only remind on a
		// secure desktop transition during a stream, never for an idle peer.
		blocked := attempt && curBlocked != ""
		if lock.Secure && lock.ScreenLocked && !lastLock.ScreenLocked && !lock.SessionDisconnected {
			for _, c := range s.ActiveClients() {
				if c.StreamingWindowID != 0 {
					blocked = true
					break
				}
			}
		}
		remind := blocked && time.Since(lastReminder) >= 10*time.Minute
		if remind {
			lastReminder = time.Now()
			if s.cfg.OnInputBlocked != nil {
				s.cfg.OnInputBlocked()
			}
		}
		if remind || lock.ScreenLocked != lastLock.ScreenLocked || lock.SessionDisconnected != lastLock.SessionDisconnected ||
			lock.SessionGeneration != lastLock.SessionGeneration || curBlocked != lastBlocked {
			lastLock, lastBlocked = lock, curBlocked
			s.broadcastEnvelope(protocol.MsgStateSnapshot, s.Snapshot())
		}
	}
}

func (s *Server) hasAuthedClient() bool {
	s.clientsMu.Lock()
	defer s.clientsMu.Unlock()
	for c := range s.clients {
		if c.authed {
			return true
		}
	}
	return false
}

// notifyAuthedLocked wakes background watchers sleeping while no clients were authenticated.
// Caller must hold s.clientsMu.
func (s *Server) notifyAuthedLocked() {
	if s.authedWake != nil {
		close(s.authedWake)
		s.authedWake = make(chan struct{})
	}
}

// waitAuthed blocks until at least one client is authenticated or ctx is cancelled.
func (s *Server) waitAuthed(ctx context.Context) bool {
	for {
		s.clientsMu.Lock()
		for c := range s.clients {
			if c.authed {
				s.clientsMu.Unlock()
				return true
			}
		}
		ch := s.authedWake
		s.clientsMu.Unlock()
		if ch == nil {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-ch:
		}
	}
}

// statusEvery is how often watchAIStatusLoop looks.
var statusEvery = 2 * time.Second

// watchAIStatusLoop reads, every couple of seconds while a phone is connected, whether each AI
// coding app's window and each agent in a terminal is working, waiting for an approval or idle,
// and tells the phones when that changes. A desktop app reads "working" only while its stop
// button shows, which can blink off between steps, so going back to idle needs two quiet
// readings in a row; working and approval show at once. It tells them of another window in front
// too: the whole desktop's 应用 shows whose it is.
func (s *Server) watchAIStatusLoop(ctx context.Context) {
	ai, _ := s.plat.(platform.AIStatusInspector)
	quiet := map[uint32]int{} // readings in a row a working window has looked idle
	type termState struct {
		ai       protocol.AIStatus
		atPrompt bool
	}
	var lastTerms map[string]termState
	var lastFront uint32
	tk := time.NewTicker(statusEvery)
	defer tk.Stop()
	for {
		if !s.hasAuthedClient() {
			tk.Stop()
			if !s.waitAuthed(ctx) {
				return
			}
			tk.Reset(statusEvery)
		}
		select {
		case <-ctx.Done():
			return
		case <-tk.C:
		}
		if !s.hasAuthedClient() {
			continue
		}
		changed := false
		var wins []protocol.WindowInfo
		locked := s.plat.LockStatus().ScreenLocked
		if !locked {
			wins, _ = s.plat.ListWindows()
			if front := frontWindow(wins); front != lastFront {
				lastFront, changed = front, true
			}
		}
		if ai != nil && !locked {
			s.aiMu.Lock()
			prev := s.aiStatus
			s.aiMu.Unlock()
			next := map[uint32]protocol.AIStatus{}
			codex := protocol.AIStatus("")
			for _, app := range s.catalog.Snapshot(wins) {
				if app.Category != protocol.CategoryAICoding {
					continue
				}
				for _, w := range app.Windows {
					if w.Minimized {
						continue
					}
					var st protocol.AIStatus
					if app.ID == "codex" {
						// Codex's window doesn't answer accessibility queries; its task logs say.
						if codex == "" {
							codex = codexDesktopStatus(time.Now())
						}
						st = codex
					} else {
						st = ai.AIStatus(w.WindowID)
						// "Waiting for your reply" only makes sense for a chat app; an editor with
						// nothing running just shows no badge.
						if st == protocol.AIIdle && app.ID != "claude" {
							st = ""
						}
					}
					if st == "" {
						continue
					}
					if prev[w.WindowID] == protocol.AIWorking && st == protocol.AIIdle {
						quiet[w.WindowID]++
						if quiet[w.WindowID] < 2 {
							st = protocol.AIWorking
						}
					} else {
						delete(quiet, w.WindowID)
					}
					next[w.WindowID] = st
				}
			}
			s.aiMu.Lock()
			changed = changed || !maps.Equal(next, s.aiStatus)
			s.aiStatus = next
			s.aiMu.Unlock()
		}
		terms := map[string]termState{}
		for _, t := range s.pty.List() {
			terms[t.SessionID] = termState{t.AIStatus, t.AtPrompt}
		}
		if !maps.Equal(terms, lastTerms) {
			changed = true
			lastTerms = terms
		}
		if changed {
			s.broadcastEnvelope(protocol.MsgStateSnapshot, s.Snapshot())
		}
	}
}

// frontWindow is the window in front, 0 when none of them is.
func frontWindow(wins []protocol.WindowInfo) uint32 {
	for _, w := range wins {
		if w.Focused {
			return w.WindowID
		}
	}
	return 0
}

func (s *Server) syncSleepAssertion() {
	s.clientsMu.Lock()
	activeStream := false
	for c := range s.clients {
		if c.streaming() {
			activeStream = true
			break
		}
	}
	s.clientsMu.Unlock()
	_ = s.plat.SetPreventSleep(activeStream)
}

func (s *Server) UnlockWithPassword(password string, verifyOnly bool) protocol.UnlockHostResult {
	s.unlockMu.Lock()
	defer s.unlockMu.Unlock()

	verified, err := s.plat.UnlockScreen(password, verifyOnly)
	lock := s.plat.LockStatus()
	if err != nil {
		return protocol.UnlockHostResult{
			Success:      false,
			ScreenLocked: lock.ScreenLocked,
			Verified:     false,
			Message:      err.Error(),
		}
	}
	if verifyOnly {
		msg := "登录密码已加密保存"
		if verified {
			msg = "密码校验通过，已开启自动解锁"
		}
		return protocol.UnlockHostResult{
			Success:      true,
			ScreenLocked: lock.ScreenLocked,
			Verified:     verified,
			Message:      msg,
		}
	}
	msg := "已解锁"
	if lock.ScreenLocked {
		msg = "密码错误，请重试"
		if verified {
			msg = "未能解锁，请重试"
		}
	}
	return protocol.UnlockHostResult{
		Success:      !lock.ScreenLocked,
		ScreenLocked: lock.ScreenLocked,
		Verified:     verified,
		Message:      msg,
	}
}

type clientConn struct {
	imageChunks bool
	imageSender clipimage.Sender
	relayID     string
	srv         *Server
	ws          *websocket.Conn
	writeMu     sync.Mutex
	thumbMu     sync.Mutex          // one thumbnail batch at a time
	thumbSent   map[uint32][32]byte // what each window's last still sent to this phone hashed to, under thumbMu
	authed      bool
	// sec carries all messages, including hello, inside device-to-device TLS.
	sec *securechan.Channel

	// Who is on the other end, set once the handshake succeeds (read under srv.clientsMu).
	deviceID    string
	deviceName  string
	devicePub   string
	platform    string
	logRec      atomic.Pointer[ConnRecord] // its stay in the connection log
	viaAccount  bool                       // let in because the device is on this host's account, not by pairing
	connectedAt time.Time
	closed      chan struct{}
	closeOne    sync.Once

	resizeMu       sync.Mutex // held while a window is sized for the device, or given its size back
	streamOpMu     sync.Mutex // the device's stream requests waiting their turn (queueStreamOp)
	streamOps      []streamOp
	streamOpBusy   bool
	restoreOnClose atomic.Bool // a stop can be queued when the viewer closes its socket

	// Priority async writer: ctrlOut (JSON/PTY) always preempts frameOut (1-slot overwrite video)
	ctrlOut       chan []byte
	frameOut      chan protocol.VideoFrame
	frameAckWake  chan struct{}          // signaled when inFlightWS drops so a parked frame goes immediately
	h264Out       chan protocol.VideoFrame // H.264 pictures, every one in order
	audioOut      chan protocol.VideoFrame // sound packets for the WebSocket, the oldest dropped when full
	frameSeq      atomic.Uint32
	inFlightWS    atomic.Int32
	lastWSFrameAt atomic.Int64 // UnixMilli of last WS binary frame write
	lastAckedSeq  atomic.Uint32
	// What the picture did since the last StreamStats: frames and bytes sent, and how long frames
	// took to arrive (sum and count, in microseconds).
	statFrames, statBytes, statDeliveryUs, statAcks, statWay atomic.Int64
	feedback                                                 inputFeedback
	statMadeUs, statMade                                     atomic.Int64 // from taking a picture to having it encoded: sum and count
	sentMs                                                   atomic.Int64 // when a picture last went
	ways                                                     wayPicker
	lossWas                                                  [2]int // packets lost, and settled, in the second before (describeStream)
	statW, statH, statCodec                                  atomic.Uint32
	statMaker                                                atomic.Pointer[platform.PictureMaker] // the last picture's

	streamMu sync.Mutex
	streams  map[uint32]*winStream // the windows being watched, by window ID
	primary  uint32                // the one opened first or alone
	clicks   atomic.Uint32         // clicks played, to know the last one (reportTextFocus)
	pointers atomic.Uint32         // counts streams that asked for the pointer's looks: the last one's watch goes on (watchPointer)
	abr      *adaptiveController
	boost    streamBoost
	wantFPS  atomic.Int32 // pictures a second the device's screen can show
	optsMu   sync.Mutex   // held while a stream's settings change; taken before streamMu

	arrangeMu    sync.Mutex
	arrangeTold  map[uint32]bool // the windows the phone was told are being put in place
	goneMu       sync.Mutex
	goneTold     map[uint32]bool // the windows the phone was told are closed
	game         gameHolds
	droppedPress bool // the last press came while windows were put in place (takesInput)

	termMu     sync.Mutex
	termUnsub  map[string]func()
	uploads    uploads                            // files being received
	offers     offers                             // the file being sent to the device (offer.go)
	takesFiles bool                               // the device answers offers; read under srv.clientsMu
	peek       bool                               // only a device page's screen still; read under srv.clientsMu
	termSize   map[string]func(cols, rows uint16) // this device's size, for each attached terminal
	ports      *portfwd.Mux                       // TCP connections the device forwards to this computer's loopback

	audioMu     sync.Mutex
	audioCancel context.CancelFunc // the computer's sound is going to this device
	audioSeq    atomic.Uint32

	rtcMu     sync.Mutex
	rtc       *transport.Peer
	udp       *transport.UDPSender // pictures over UDP on the tailnet (pictures.go), under rtcMu
	preferRTC atomic.Bool
}

func (s *Server) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	ws, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	s.serveWSConn(ws, "")
}

func (s *Server) serveWSConn(ws *websocket.Conn, relayID string) {
	cc := &clientConn{relayID: relayID,
		srv:       s,
		ws:        ws,
		closed:    make(chan struct{}),
		ctrlOut:      make(chan []byte, 256),
		frameOut:     make(chan protocol.VideoFrame, 1),
		frameAckWake: make(chan struct{}, 1),
		h264Out:      make(chan protocol.VideoFrame, 24),
		audioOut:     make(chan protocol.VideoFrame, 24),
		abr:       newAdaptiveController(true),
		termUnsub: make(map[string]func()),
		termSize:  make(map[string]func(cols, rows uint16)),
	}
	cc.preferRTC.Store(true)
	cc.ports = portfwd.New(func(t protocol.MessageType, payload any) error {
		env, err := protocol.NewEnvelope(t, "", payload)
		if err != nil {
			return err
		}
		return cc.sendEnvelope(env)
	}, portfwd.DialLoopback)
	s.clientsMu.Lock()
	s.clients[cc] = struct{}{}
	s.clientsMu.Unlock()

	defer func() {
		cc.imageSender.Cancel()
		cc.close()
		s.clientsMu.Lock()
		delete(s.clients, cc)
		s.clientsMu.Unlock()
	}()

	if !cc.performHandshake() {
		return
	}

	ws.SetPongHandler(func(string) error {
		_ = ws.SetReadDeadline(time.Now().Add(wsReadTimeout))
		return nil
	})
	_ = ws.SetReadDeadline(time.Now().Add(wsReadTimeout))

	go cc.asyncWriterLoop()

	for {
		mt, raw, err := cc.sec.ReadMessage()
		if err != nil || cc.isClosed() {
			return
		}
		_ = ws.SetReadDeadline(time.Now().Add(wsReadTimeout))
		if mt != websocket.TextMessage {
			continue
		}
		var env protocol.Envelope
		if err := json.Unmarshal(raw, &env); err != nil {
			continue
		}
		cc.dispatch(env)
	}
}

func (c *clientConn) performHandshake() bool {
	started := time.Now()
	_ = c.ws.SetReadDeadline(started.Add(20 * time.Second))
	id := c.srv.auth.Identity()
	sec, err := securechan.Server(c.ws, id, wsWriteTimeout)
	if err != nil {
		if errors.Is(err, securechan.ErrLegacy) {
			// The sole plaintext response contains no device or account information.
			out, _ := protocol.NewEnvelope(protocol.MsgError, "", protocol.ErrorPayload{Code: "client_outdated", Message: securechan.ErrLegacy.Error()})
			_ = c.ws.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
			_ = c.ws.WriteJSON(out)
		}
		return false
	}
	c.writeMu.Lock()
	c.sec = sec
	c.writeMu.Unlock()
	raw, err := sec.ReadHandshake()
	if err != nil {
		return false
	}
	var env protocol.Envelope
	if json.Unmarshal(raw, &env) != nil || env.Type != protocol.MsgHello {
		return false
	}
	var hello protocol.HelloRequest
	if json.Unmarshal(env.Payload, &hello) != nil || hello.DeviceID == "" || hello.PublicKey == "" {
		c.sendSyncError("", "invalid_hello", "missing device_id or public_key")
		return false
	}
	if hello.DeviceID != sec.PeerID || hello.PublicKey != sec.PeerKey {
		c.sendSyncError(env.RequestID, "invalid_hello", "device identity does not match TLS certificate")
		return false
	}
	c.srv.clientsMu.Lock()
	resume := c.srv.mayResume(hello, started)
	c.srv.clientsMu.Unlock()
	if !resume {
		c.refuseResume(env.RequestID, hello)
		return false
	}

	// A device does not control itself: the app's own client and its embedded host share one identity.
	if c.srv.auth.IsSelf(hello.DeviceID, hello.PublicKey) {
		c.sendSyncError(env.RequestID, protocol.ErrCodeSelfConnect, "不能连接并控制本机自己")
		return false
	}

	groupMember := c.srv.inGroup(hello.DeviceID, hello.PublicKey)
	if c.relayID != "" && (hello.DeviceID != c.relayID || !c.srv.relayAllowed(hello.DeviceID, hello.PublicKey)) {
		return false
	}
	// Records another device on the account brought along: taken only if they extend our chain.
	if n := len(hello.ChainTail); n > 0 && c.srv.accountAvailable() && n <= protocol.MaxChainTail {
		if grew, err := c.srv.auth.ExtendAccountChain(hello.ChainTail); grew {
			go c.srv.dropUntrustedAccountClients() // a device may have been removed
		} else if err != nil {
			log.Printf("account chain from %s not taken: %v", hello.DeviceID, err)
		}
	}
	trusted := c.srv.trustedNow(hello.DeviceID, hello.PublicKey)
	if !trusted && c.srv.accountAvailable() && c.srv.auth.ChainWants(hello.ChainSeq, hello.ChainHead) {
		// It may be on the account since this computer last looked, or let in by a device that is.
		c.srv.catchUpChain(hello.ChainSeq, hello.ChainHead)
		trusted = c.srv.trustedNow(hello.DeviceID, hello.PublicKey)
	}
	// Not on this computer's AnyRemote account (or trusted before): a device on this computer's own
	// Tailscale account may ask the person here, once (mustAskFirst). Whose it is, the computer's own
	// Tailscale node says, by the address the connection came from.
	viaTailnet := false
	who := "not on the tailnet"
	// A peer of this computer's WireGuard network: its configuration lists the user's own devices,
	// and only the one holding that peer's key can have made a connection that came in that way.
	if !trusted && c.relayID == "" {
		if peer, ok := wgnet.Owner(c.remoteAddr()); ok {
			who, viaTailnet, trusted = "WireGuard "+peer, true, true
			log.Printf("[snowremoted] %s is this computer's WireGuard peer %s", hello.DeviceName, peer)
		}
	}
	firstTime := false // same Tailscale account, but not allowed here yet
	if !trusted && c.relayID == "" {
		if peer, ok := c.srv.tailnetOwner(context.Background(), c.remoteAddr()); ok {
			who = peer.Login
			if peer.Same && c.srv.mustAskFirst(peer, hello.DeviceID, hello.PublicKey) {
				firstTime = true
			} else if peer.Same {
				viaTailnet, trusted = true, true
				log.Printf("[snowremoted] %s (%s) is on this computer's Tailscale account", hello.DeviceName, who)
			}
		}
	}
	// Sample before the final trust check so a concurrent migration can
	// only cause one extra retry, never a spurious pairing refusal.
	c.srv.pairMu.Lock()
	restoring := c.srv.groupRestoring && !c.srv.accountOff
	c.srv.pairMu.Unlock()
	// The device group may have synced during the network lookups.
	if !trusted && c.srv.trustedNow(hello.DeviceID, hello.PublicKey) {
		trusted, firstTime = true, false
	}
	// Anyone else only with the fixed pairing code a headless computer was started with, or by asking
	// the person at this computer (when it can ask).
	_, pairing := c.srv.access()
	behind := c.srv.accountAvailable() && len(hello.ChainTail) == 0 && c.srv.auth.ChainWants(hello.ChainSeq, hello.ChainHead)
	pending := !behind && restoring && !trusted && hello.Intent != protocol.ConnectManual && !hello.AskApproval
	if pending && !(pairing && c.srv.cfg.FixedPIN != "") {
		c.sendSyncError(env.RequestID, protocol.ErrCodeGroupSyncPending, "电脑正在恢复设备授权，请稍后重试")
		return false
	}
	askable, askLater := false, false
	if firstTime || (!trusted && c.srv.inGroup(hello.DeviceID, hello.PublicKey)) {
		askLater = c.srv.deniedLately(hello.DeviceID)
		askable = hello.AskApproval && !hello.Peek && !askLater && c.srv.canAsk()
	} else if hello.AskApproval && !hello.Peek && !trusted {
		askable, askLater = c.srv.canAskPairing(hello.DeviceID, c.remoteAddr())
	}
	if askable && hello.CodeVersion != protocol.ApprovalCodeVersion {
		c.sendSyncDenied(env.RequestID, protocol.DenyReasonClientUpgrade, "这台设备上的 SnowRemote 版本过旧，请先更新后再重新连接")
		return false
	}
	if !trusted && !behind && !askable && !(pairing && c.srv.cfg.FixedPIN != "") {
		if askLater {
			c.sendSyncDenied(env.RequestID, protocol.DenyReasonCooldown, "电脑端刚拒绝过连接请求，请等待 30 秒后再试")
			return false
		}
		// Old controllers request click-to-allow on a manual dial. They display a
		// pairing denial verbatim, but replace auth_failed with sign-in advice.
		if hello.AskApproval && !hello.Peek && (hello.Intent == "" || hello.Intent == protocol.ConnectManual) &&
			c.srv.isAccountOnly() && !c.srv.canAsk() {
			c.sendSyncDenied(env.RequestID, protocol.DenyReasonClientUpgrade, "这台设备上的 SnowRemote 版本过旧，请前往 https://snowremote.com/#download 安装最新版后重新连接。")
			return false
		}
		if firstTime { // A Tailscale identity alone cannot authorize a new device.
			log.Printf("[snowremoted] %s (%s) is on this computer's account but not allowed here yet", hello.DeviceName, who)
			reason := "请登录同一账号，或在同一局域网内请求电脑允许连接"
			if c.srv.canAsk() {
				reason = "电脑端尚未允许本次连接，请重新连接"
			}
			c.sendSyncDenied(env.RequestID, protocol.DenyReasonApprovalRequired, reason)
			return false
		}
		log.Printf("[snowremoted] refused %s from %s (%s): no matching approval or trusted network", hello.DeviceName, c.remoteAddr(), who)
		c.sendSyncErrorReason(env.RequestID, protocol.ErrCodeAuthFailed, protocol.DenyReasonApprovalRequired, "请登录同一账号，或在同一局域网内请求电脑允许连接")
		return false
	}
	// A client further along tells us what we missed: sealed in its auth when it's let in anyway,
	// else by connecting again with the records (we may be asking for a code only because we're behind).
	var chainWanted bool
	var chainSeq uint64
	if behind {
		chainWanted = true
		chainSeq, _ = c.srv.auth.AccountChainHead()
	}
	// A device asking to be allowed (no code) gets a channel without one when someone can answer here.
	approval := !trusted && askable
	codeNonce, codeCommit := "", ""
	if approval {
		if codeNonce, err = securechan.NewCodeNonce(); err != nil {
			return false
		}
		if codeCommit, err = sec.CodeCommit(codeNonce); err != nil {
			return false
		}
	}
	chalEnv, _ := protocol.NewEnvelope(protocol.MsgHelloChallenge, env.RequestID, protocol.HelloChallenge{

		GroupSyncPending: pending,
		RequiresPIN:      !trusted && !approval,
		Approval:         approval,
		CodeCommit:       codeCommit,
		Host:             c.srv.fastPublicHostInfo(),
		HostPublicKey:    id.PublicKeyBase64(),
		ChainWanted:      chainWanted,
		ChainSeq:         chainSeq,
	})
	if err := c.writeRawSync(websocket.TextMessage, mustJSON(chalEnv)); err != nil {
		return false
	}
	pairingCode := ""
	if !trusted && !approval {
		// Only the configured fixed PIN enables this path.
		if !pairing || c.srv.cfg.FixedPIN == "" {
			return false
		}
		pairingCode = c.srv.auth.CurrentPairingCode()
		if err := sec.VerifyPIN(pairingCode); err != nil {
			if errors.Is(err, securechan.ErrPairing) {
				_ = c.srv.auth.NotePairingFailure()
				_ = sec.WriteMessage(websocket.TextMessage, []byte("e=invalid-proof"))
			}
			return false
		}
	}
	rawAuth, err := sec.ReadHandshake()
	if err != nil {
		return false
	}
	var authEnv protocol.Envelope
	if json.Unmarshal(rawAuth, &authEnv) != nil || authEnv.Type != protocol.MsgHelloAuth {
		return false
	}
	var authMsg protocol.HelloAuth
	if json.Unmarshal(authEnv.Payload, &authMsg) != nil {
		return false
	}

	if n := len(authMsg.ChainTail); n > 0 && n <= protocol.MaxChainTail && trusted && !viaTailnet && c.srv.accountAvailable() {
		if grew, err := c.srv.auth.ExtendAccountChain(authMsg.ChainTail); grew {
			go c.srv.dropUntrustedAccountClients()
		} else if err != nil {
			log.Printf("account chain from %s not taken: %v", hello.DeviceID, err)
		}
		// What it brought may take the client itself (or this computer) off the account.
		if !c.srv.trustedNow(hello.DeviceID, hello.PublicKey) {
			c.sendSyncError(authEnv.RequestID, protocol.ErrCodeAuthFailed, "这台设备已不在账号里")
			return false
		}
	}
	if viaTailnet {
		if err := c.srv.auth.TrustApproved(hello.DeviceID, hello.DeviceName, hello.PublicKey); err != nil {
			c.sendSyncError(authEnv.RequestID, protocol.ErrCodeAuthFailed, err.Error())
			return false
		}
		c.srv.noteTailnetPeer(hello.DeviceID, hello.PublicKey)
	} else if approval {
		code, err := sec.ApprovalCode(authMsg.CodeNonce, codeNonce)
		if err != nil {
			c.sendSyncError(authEnv.RequestID, protocol.ErrCodeAuthFailed, err.Error())
			return false
		}
		codeEnv, _ := protocol.NewEnvelope(protocol.MsgHelloCode, authEnv.RequestID, protocol.HelloCode{Nonce: codeNonce})
		if err := c.writeRawSync(websocket.TextMessage, mustJSON(codeEnv)); err != nil {
			return false
		}
		ok, denyReason, why := c.srv.askPairing(PairingRequest{DeviceID: hello.DeviceID, DeviceName: hello.DeviceName, Code: code, SameAccount: firstTime}, func() bool {
			return c.ws.WriteControl(websocket.PingMessage, nil, time.Now().Add(time.Second)) == nil
		})
		if !ok {
			c.sendSyncDenied(authEnv.RequestID, denyReason, why)
			return false
		}
		if authMsg.ConfirmApproval {
			grantedEnv, _ := protocol.NewEnvelope(protocol.MsgApprovalGranted, authEnv.RequestID, struct{}{})
			if err := c.writeRawSync(websocket.TextMessage, mustJSON(grantedEnv)); err != nil {
				return false
			}
			_ = c.ws.SetReadDeadline(time.Now().Add(5 * time.Second))
			ackRaw, err := sec.ReadHandshake()
			if err != nil {
				return false
			}
			var confirmEnv protocol.Envelope
			if json.Unmarshal(ackRaw, &confirmEnv) != nil || confirmEnv.Type != protocol.MsgApprovalAck {
				return false
			}
		}
		if err := c.srv.allowDevice(hello, groupMember); err != nil {
			c.sendSyncError(authEnv.RequestID, protocol.ErrCodeAuthFailed, err.Error())
			return false
		}
		if firstTime {
			c.srv.noteTailnetPeer(hello.DeviceID, hello.PublicKey)
		}
	} else if trusted {
		// The original grant may have been revoked during the handshake.
		if !c.srv.trustedNow(hello.DeviceID, hello.PublicKey) {
			c.sendSyncError(authEnv.RequestID, "auth_failed", "设备授权已撤销")
			return false
		}
	} else if err := c.srv.auth.AuthenticateVerifiedDevice(hello.DeviceID, hello.DeviceName, hello.PublicKey, pairingCode); err != nil {
		c.sendSyncError(authEnv.RequestID, "auth_failed", err.Error())
		return false
	}
	c.srv.auth.PinPQ(hello.DeviceID)

	c.srv.clientsMu.Lock()
	if (c.relayID != "" && !c.srv.relayAllowed(hello.DeviceID, hello.PublicKey)) || (groupMember && !c.srv.inGroup(hello.DeviceID, hello.PublicKey)) || !c.srv.mayResume(hello, started) {
		c.srv.clientsMu.Unlock()
		c.refuseResume(authEnv.RequestID, hello)
		return false
	}
	delete(c.srv.disconnected, hello.DeviceID)
	c.deviceID = hello.DeviceID
	c.deviceName = hello.DeviceName
	c.devicePub = hello.PublicKey
	c.platform = hello.Platform
	c.srv.auth.SetPeerPlatform(hello.DeviceID, hello.Platform)
	c.viaAccount = c.srv.accountAvailable() && (c.srv.auth.IsAccountPeer(hello.DeviceID, hello.PublicKey) || c.srv.auth.IsChainPeer(hello.DeviceID, hello.PublicKey))
	if c.viaAccount {
		c.srv.auth.RememberAccountPeer(hello.DeviceID, hello.DeviceName, hello.PublicKey)
	}
	c.connectedAt = time.Now()
	c.imageChunks = authMsg.ClipboardChunks && !hello.Peek
	c.takesFiles, c.peek = authMsg.TakesFiles, hello.Peek
	c.authed = true
	c.srv.notifyAuthedLocked()
	c.srv.clientsMu.Unlock()
	if !hello.Peek { // a device page's screen still: not a visit worth logging or telling
		remote := c.ws.RemoteAddr().String()
		if c.relayID != "" {
			remote = "relay"
		}
		c.logRec.Store(c.srv.connLog.begin(hello.DeviceID, hello.DeviceName, remote))
		// The device can be disconnected even from begin's notification callback.
		if c.isClosed() {
			c.endRecord()
			return false
		}
	}
	ackEnv, _ := protocol.NewEnvelope(protocol.MsgHelloAck, authEnv.RequestID, protocol.HelloAck{
		ClipboardChunks: c.imageChunks,
		Trusted:         true,
		Snapshot:        c.srv.Snapshot(),
		ICEServers:      c.srv.iceServers(),
	})
	if c.writeRawSync(websocket.TextMessage, mustJSON(ackEnv)) != nil {
		return false
	}
	if !hello.Peek {
		c.srv.deviceOnline(c)
	}
	return true
}

// publicHostInfo keeps the fields a client needs to verify the host and ask for a pairing code; they
// travel before the end-to-end channel is up, so a relay gateway sees them.
func publicHostInfo(h protocol.HostInfo) protocol.HostInfo {
	return protocol.HostInfo{HostID: h.HostID, Hostname: h.Hostname, OS: h.OS, Version: h.Version}
}

// fastPublicHostInfo builds publicHostInfo without querying ScreenCaptureKit, lock state, or Wake-on-LAN.
func (s *Server) fastPublicHostInfo() protocol.HostInfo {
	hostname := devname.Get()
	if hostname == "" {
		hostname = s.auth.Identity().DeviceName
	}
	return protocol.HostInfo{
		HostID:   s.auth.Identity().DeviceID,
		Hostname: hostname,
		OS:       runtime.GOOS,
		Version:  protocol.ProtocolVersion,
	}
}

func (c *clientConn) wakeFrameWriter() {
	if c.frameAckWake == nil {
		return
	}
	select {
	case c.frameAckWake <- struct{}{}:
	default:
	}
}

// asyncWriterLoop ensures control/PTY messages ALWAYS jump ahead of large video frames on slow TCP links,
// and caps unacknowledged WebSocket video frames to maxWSInFlightFrame (zero TCP bufferbloat!).
// Event-driven: sleeps with zero wakeups when idle, and flushes parked frames immediately on ACK.
func (c *clientConn) asyncWriterLoop() {
	const stallWindow = 1200 * time.Millisecond
	var (
		pendingFrame *protocol.VideoFrame
		stallTimer   *time.Timer
		stallCh      <-chan time.Time
	)
	stopStall := func() {
		if stallTimer != nil {
			if !stallTimer.Stop() {
				select {
				case <-stallTimer.C:
				default:
				}
			}
			stallTimer = nil
			stallCh = nil
		}
	}
	defer stopStall()
	armStall := func() {
		if pendingFrame == nil && c.inFlightWS.Load() <= 0 {
			stopStall()
			return
		}
		if stallTimer != nil {
			return
		}
		wait := stallWindow
		if lastAt := c.lastWSFrameAt.Load(); lastAt > 0 {
			if elapsed := time.Since(time.UnixMilli(lastAt)); elapsed < stallWindow {
				wait = stallWindow - elapsed
			} else {
				wait = time.Millisecond
			}
		}
		stallTimer = time.NewTimer(wait)
		stallCh = stallTimer.C
	}
	sendWSFrame := func(vf protocol.VideoFrame) bool {
		c.inFlightWS.Add(1)
		c.lastWSFrameAt.Store(time.Now().UnixMilli())
		c.noteSent(vf, wayWebSocket)
		if c.writeRawSync(websocket.BinaryMessage, protocol.EncodeVideoFrame(vf)) != nil {
			c.close()
			return false
		}
		return true
	}

	for {
		// Priority pass: drain control messages first
		select {
		case <-c.closed:
			return
		case raw := <-c.ctrlOut:
			if c.writeRawSync(websocket.TextMessage, raw) != nil {
				c.close()
				return
			}
			continue
		default:
		}

		if pendingFrame != nil && c.canSendWSFrame() {
			vf := *pendingFrame
			pendingFrame = nil
			if !sendWSFrame(vf) {
				return
			}
			continue
		}
		armStall()

		select {
		case <-c.closed:
			return
		case raw := <-c.ctrlOut:
			if c.writeRawSync(websocket.TextMessage, raw) != nil {
				c.close()
				return
			}
		case vf := <-c.h264Out:
			ws := c.stream(vf.WindowID)
			// A direct keyframe can overtake pictures queued on the relay.
			// Old writes must not reset the new path's loss state.
			if ws == nil || ws.way.Load() != wayWebSocket || (ws.needKey.Load() && !protocol.VideoIsKeyframe(vf.Codec, vf.Data)) {
				continue
			}
			if c.inFlightWS.Load() >= maxWSInFlightH264 && !c.canSendWSFrame() {
				c.loseH264(ws)
				continue
			}
			ws.needKey.Store(false)
			if !sendWSFrame(vf) {
				return
			}
		case vf := <-c.audioOut:
			if c.writeRawSync(websocket.BinaryMessage, protocol.EncodeVideoFrame(vf)) != nil {
				c.close()
				return
			}
		case vf := <-c.frameOut:
			if !c.canSendWSFrame() {
				// Keep only the newest frame locally without re-enqueuing into frameOut (avoids busy spin).
				cp := vf
				pendingFrame = &cp
				continue
			}
			pendingFrame = nil
			if !sendWSFrame(vf) {
				return
			}
		case <-c.frameAckWake:
			if c.inFlightWS.Load() <= 0 {
				stopStall()
			}
		case <-stallCh:
			stallTimer = nil
			stallCh = nil
			// Unblock stalled inFlight counter if ACKs were lost or delayed > 1.2s on extreme loss
			lastAt := c.lastWSFrameAt.Load()
			if c.inFlightWS.Load() > 0 && lastAt > 0 && time.Now().UnixMilli()-lastAt >= 1200 {
				c.inFlightWS.Store(0)
			}
		}
	}
}

func (c *clientConn) canSendWSFrame() bool {
	if c.inFlightWS.Load() < maxWSInFlightFrame {
		return true
	}
	// Safety valve if an ACK was dropped over > 1.2s
	lastAt := c.lastWSFrameAt.Load()
	if lastAt > 0 && time.Now().UnixMilli()-lastAt > 1200 {
		c.inFlightWS.Store(0)
		return true
	}
	return false
}

func (c *clientConn) dispatch(env protocol.Envelope) {
	switch env.Type {
	case protocol.MsgPing:
		pong, _ := protocol.NewEnvelope(protocol.MsgPong, env.RequestID, env.Payload)
		_ = c.sendEnvelope(pong)

	case protocol.MsgFileChunk:
		var ch protocol.FileChunk
		if json.Unmarshal(env.Payload, &ch) == nil {
			c.handleFileChunk(ch)
		}

	case protocol.MsgWake:
		var req protocol.WakeRequest
		if json.Unmarshal(env.Payload, &req) == nil {
			go c.wake(req, env.RequestID)
		}

	case protocol.MsgPower:
		var req protocol.PowerRequest
		if json.Unmarshal(env.Payload, &req) == nil {
			go c.power(req, env.RequestID)
		}

	case protocol.MsgFileList:
		var req protocol.FileListRequest
		_ = json.Unmarshal(env.Payload, &req)
		go c.listFiles(req, env.RequestID)

	case protocol.MsgFileRead:
		var req protocol.FileReadRequest
		if json.Unmarshal(env.Payload, &req) == nil {
			go c.readFile(req, env.RequestID)
		}

	case protocol.MsgFileOfferResult:
		var res protocol.FileOfferResult
		if json.Unmarshal(env.Payload, &res) == nil {
			c.offers.answered(res)
		}

	case protocol.MsgMicrophone:
		var p protocol.MicrophonePacket
		if json.Unmarshal(env.Payload, &p) == nil {
			c.microphone(p)
		}

	case protocol.MsgAudioStart:
		c.startAudio(env.RequestID)

	case protocol.MsgAudioStop:
		c.stopAudio()

	case protocol.MsgKeyframeRequest:
		var req protocol.KeyframeRequest
		_ = json.Unmarshal(env.Payload, &req)
		c.streamMu.Lock()
		var list []*winStream
		for id, ws := range c.streams {
			if req.WindowID == 0 || id == req.WindowID {
				list = append(list, ws)
			}
		}
		c.streamMu.Unlock()
		for _, ws := range list {
			ws.lastKeyReq.Store(0) // the phone asked: answer now
			c.requestKeyframe(ws)
		}

	case protocol.MsgFrameAck:
		var ack protocol.FrameAckPayload
		if json.Unmarshal(env.Payload, &ack) == nil {
			if cur := c.inFlightWS.Add(-1); cur < 0 {
				c.inFlightWS.Store(0)
			}
			c.wakeFrameWriter()
			if ack.FrameSeq > c.lastAckedSeq.Load() {
				c.lastAckedSeq.Store(ack.FrameSeq)
			}
			if ack.SentTsUs > 0 {
				nowUs := uint64(time.Now().UnixMicro())
				var deliveryMs float64
				if nowUs > ack.SentTsUs {
					deliveryMs = float64(nowUs-ack.SentTsUs) / 1000.0
					c.statDeliveryUs.Add(int64(nowUs - ack.SentTsUs))
					c.statAcks.Add(1)
				}
				var rtcBuf uint64
				if _, path := c.picturePath(); path != nil {
					rtcBuf = path.BufferedFramesBytes()
				}

				if ws := c.primaryStream(); ws != nil && ws.winID == ack.WindowID {
					if nextOpts, changed := c.abr.ObserveAck(deliveryMs, rtcBuf, ws.winID, ws.showCursor.Load()); changed {
						c.setOptions(ws, nextOpts)
					}
					if c.boost.observe(time.Now(), deliveryMs) {
						c.retune()
					}
				}
			}
		}

	case protocol.MsgListState:
		snap, _ := protocol.NewEnvelope(protocol.MsgStateSnapshot, env.RequestID, c.srv.Snapshot())
		_ = c.sendEnvelope(snap)

	case protocol.MsgLaunchApp:
		var req protocol.LaunchAppRequest
		if json.Unmarshal(env.Payload, &req) != nil {
			return
		}
		if err := c.srv.launchApp(req); err != nil {
			c.sendError(env.RequestID, "launch_failed", err.Error())
			return
		}
		go func() {
			time.Sleep(900 * time.Millisecond)
			snap, _ := protocol.NewEnvelope(protocol.MsgStateSnapshot, "", c.srv.Snapshot())
			_ = c.sendEnvelope(snap)
		}()

	case protocol.MsgGetSystemStats:
		go c.sendSystemStats(env.RequestID)

	case protocol.MsgListApps:
		go c.sendAppList(env.RequestID)

	case protocol.MsgSwitchSpace:
		var req protocol.SwitchSpaceRequest
		if json.Unmarshal(env.Payload, &req) == nil {
			go c.switchSpace(req, env.RequestID)
		}

	case protocol.MsgGetAppIcons:
		var req protocol.GetAppIconsRequest
		if json.Unmarshal(env.Payload, &req) == nil {
			go c.sendAppIcons(req, env.RequestID)
		}

	case protocol.MsgGetThumbnails:
		var req protocol.GetThumbnailsRequest
		if json.Unmarshal(env.Payload, &req) == nil {
			go c.sendThumbnails(req, env.RequestID)
		}

	case protocol.MsgFocusWindow:
		var req protocol.FocusWindowRequest
		if json.Unmarshal(env.Payload, &req) == nil && !protocol.IsDisplayStream(req.WindowID) {
			_ = c.srv.plat.FocusWindow(req.WindowID)
		}

	case protocol.MsgCloseWindow:
		var req protocol.CloseWindowRequest
		if json.Unmarshal(env.Payload, &req) == nil && !protocol.IsDisplayStream(req.WindowID) {
			go c.closeWindow(req, env.RequestID)
		}

	case protocol.MsgResizeWindow:
		var req protocol.ResizeWindowRequest
		if json.Unmarshal(env.Payload, &req) == nil && !protocol.IsDisplayStream(req.WindowID) { // a display has no size to change
			c.resizeWindow(req, env.RequestID)
		}

	case protocol.MsgRestoreWindows:
		var req protocol.RestoreWindowsRequest
		_ = json.Unmarshal(env.Payload, &req)
		c.restoring(req.WindowID, func() { c.srv.RestoreWindows(req.WindowID) })

	case protocol.MsgStartWindowStream:
		var req protocol.StartWindowStreamRequest
		if json.Unmarshal(env.Payload, &req) != nil {
			return
		}
		c.restoreOnClose.Store(false)
		c.queueStreamOp(streamOp{starts: true, replaces: !req.Add, run: func() { c.startStream(req, env.RequestID) }})

	case protocol.MsgUpdateWindowStream:
		var req protocol.StartWindowStreamRequest
		if json.Unmarshal(env.Payload, &req) != nil {
			return
		}
		c.queueStreamOp(streamOp{run: func() { c.updateStream(req) }})

	case protocol.MsgStopWindowStream:
		var req protocol.StopWindowStreamRequest
		_ = json.Unmarshal(env.Payload, &req)
		if req.WindowID != 0 {
			// One pane of a split screen closed: restore its original size/position if resized.
			c.queueStreamOp(streamOp{run: func() { c.stopWindowStream(req.WindowID, platform.ErrViewerStopped) }})
			c.restoring(req.WindowID, func() { c.srv.restoreWindowOwnedBy(c, req.WindowID) })
		} else if req.Away {
			// App moved to the background: stop encoding immediately, but keep the fitted display
			// for the away grace period (or until local input) so switching back is seamless.
			c.queueStreamOp(streamOp{replaces: true, run: func() { c.stopStream(platform.ErrViewerAway) }})
			c.restoring(0, func() { c.srv.restoreWindowsOwnedBy(c) })
		} else {
			// Deliberately leaving the desktop restores the physical display immediately.
			c.restoreOnClose.Store(true)
			c.queueStreamOp(streamOp{replaces: true, run: func() { c.stopStream(platform.ErrViewerStopped) }})
			c.restoring(0, func() { c.srv.restoreWindowsOwnedBy(c) })
		}

	case protocol.MsgClipboardImage:
		if !c.imageChunks {
			return
		}
		var m clipimage.Packet
		if json.Unmarshal(env.Payload, &m) != nil {
			return
		}
		if m.Ack {
			c.imageSender.Ack(c.deviceID, m)
			return
		}
		if !c.srv.ClipboardSharing() {
			c.srv.images.Forget(c.deviceID)
			_ = c.sendClipPacket(clipimage.Packet{ID: m.ID, Ack: true, Next: -1})
			return
		}
		ack := c.srv.images.Receive(c.deviceID, m, func(png []byte) bool {
			return c.srv.ClipboardSharing() && c.srv.applyClipboard(protocol.ClipboardPayload{ImagePNG: png})
		})
		_ = c.sendClipPacket(ack)
	case protocol.MsgClipboardSync:
		var cp protocol.ClipboardPayload
		if json.Unmarshal(env.Payload, &cp) == nil && c.srv.ClipboardSharing() {
			if !cp.Chat {
				c.srv.images.Forget(c.deviceID)
			}
			if c.srv.applyClipboard(cp) && cp.Text != "" {
				c.srv.textReceived(c, cp.Text, cp.Chat)
			}
		}

	case protocol.MsgClipboardGet:
		// What is copied now, asked for as the device comes back to the front (never logged).
		out := protocol.ClipboardPayload{Off: !c.srv.ClipboardSharing()}
		if !out.Off {
			out.Text = c.srv.clipboardFor(c.deviceID)
			if out.Text == "" {
				if ic, ok := c.srv.plat.(platform.ImageClipboard); ok {
					if png, _, ok := ic.ReadClipboardImage(-1); ok && len(png) > 0 && len(png) <= protocol.MaxClipboardImage {
						if c.imageChunks {
							c.sendImage(png)
							return
						}
						out.ImagePNG = png
					}
				}
			}
		}
		c.imageSender.Cancel()
		if e, err := protocol.NewEnvelope(protocol.MsgClipboardSync, env.RequestID, out); err == nil {
			_ = c.sendEnvelope(e)
		}

	case protocol.MsgUnlockHost:
		var req protocol.UnlockHostRequest
		if json.Unmarshal(env.Payload, &req) != nil {
			return
		}
		go c.handleUnlockHost(req, env.RequestID)

	case protocol.MsgInputEvent:
		var ev protocol.InputEvent
		if json.Unmarshal(env.Payload, &ev) == nil {
			c.injectInput(ev)
		}

	case protocol.MsgTermCreate:
		var req protocol.TermCreateRequest
		if json.Unmarshal(env.Payload, &req) == nil {
			go c.createTerm(req, env.RequestID) // Codex takes a moment to start
		}

	case protocol.MsgAgentVoice:
		var req protocol.AgentVoice
		if json.Unmarshal(env.Payload, &req) == nil {
			go c.agentVoice(req)
		}

	case protocol.MsgTermAttach:
		var req protocol.TermAttachRequest
		if json.Unmarshal(env.Payload, &req) == nil {
			c.attachTerm(req.SessionID, req.Cols, req.Rows)
		}

	case protocol.MsgTermDetach:
		var req protocol.TermDetachRequest
		if json.Unmarshal(env.Payload, &req) == nil {
			c.detachTerm(req.SessionID)
		}

	case protocol.MsgTermInput:
		var req protocol.TermDataPayload
		if json.Unmarshal(env.Payload, &req) == nil {
			if sess, ok := c.srv.pty.Get(req.SessionID); ok {
				_ = sess.WriteInput(req.Data)
			}
		}

	case protocol.MsgTermResize:
		var req protocol.TermResizeRequest
		if json.Unmarshal(env.Payload, &req) == nil {
			c.termMu.Lock()
			resize := c.termSize[req.SessionID]
			c.termMu.Unlock()
			if resize != nil {
				resize(req.Cols, req.Rows) // the terminal fits the smallest device watching it
			} else if sess, ok := c.srv.pty.Get(req.SessionID); ok {
				_ = sess.Resize(req.Cols, req.Rows)
			}
		}

	case protocol.MsgTermKill:
		var req protocol.TermKillRequest
		if json.Unmarshal(env.Payload, &req) == nil {
			c.detachTerm(req.SessionID)
			_ = c.srv.pty.Kill(req.SessionID)
			snap, _ := protocol.NewEnvelope(protocol.MsgStateSnapshot, env.RequestID, c.srv.Snapshot())
			_ = c.sendEnvelope(snap)
		}

	case protocol.MsgPortOpen:
		var p protocol.PortOpen
		if json.Unmarshal(env.Payload, &p) == nil {
			c.ports.HandleOpen(p)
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

	case protocol.MsgWebRTCOffer:
		var offer protocol.WebRTCSDPPayload
		if json.Unmarshal(env.Payload, &offer) != nil {
			return
		}
		c.handleWebRTCOffer(offer, env.RequestID)

	case protocol.MsgPictureUDP:
		var req protocol.PictureUDP
		if json.Unmarshal(env.Payload, &req) == nil {
			c.handlePictureUDP(req, env.RequestID)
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

	}
}

// Thumbnail limits: a request covers at most maxThumbnails windows, each 240..800 pixels wide. A whole
// screen (or its desktop picture) fills the device page's preview, so it may be as wide as that is on a
// Retina display.
const (
	maxThumbnails       = 40
	minThumbnailWidth   = 240
	maxThumbnailWidth   = 800
	maxScreenStillWidth = 2560
)

// thumbnailWidth is how wide to capture a still the client wants maxWidth pixels wide.
func thumbnailWidth(id uint32, maxWidth int) int {
	limit := maxThumbnailWidth
	if protocol.IsDisplayStream(id) || id == protocol.WallpaperStillID {
		limit = maxScreenStillWidth
	}
	return min(max(maxWidth, minThumbnailWidth), limit)
}

// sendAppIcons sends the icon of each requested app the host has one for, from a cache of PNGs by
// app path and size.
func (c *clientConn) sendAppIcons(req protocol.GetAppIconsRequest, reqID string) {
	ip, ok := c.srv.plat.(platform.AppIconProvider)
	if !ok {
		return
	}
	size := min(max(req.Size, 32), 256)
	ids := req.AppIDs
	if len(ids) > 200 {
		ids = ids[:200]
	}
	paths := map[string]string{}
	for _, a := range c.srv.installedApps() {
		if id := c.srv.appID(a); paths[id] == "" {
			paths[id] = a.Path // the first of an ID, as in sendAppList
		}
	}
	needSnap := false
	for _, id := range ids {
		if paths[id] == "" {
			needSnap = true
			break
		}
	}
	if needSnap {
		for _, app := range c.srv.Snapshot().Apps {
			if app.AppPath != "" {
				paths[app.ID] = app.AppPath
			}
		}
	}
	for _, id := range ids {
		path := paths[id]
		if path == "" {
			continue
		}
		key := fmt.Sprintf("%s@%d", path, size)
		c.srv.iconMu.Lock()
		data, cached := c.srv.icons[key]
		c.srv.iconMu.Unlock()
		if !cached {
			var err error
			if data, err = ip.AppIcon(path, size); err != nil {
				data = nil
			}
			if len(data) > 0 {
				c.srv.iconMu.Lock()
				if c.srv.icons == nil {
					c.srv.icons = map[string][]byte{}
				}
				c.srv.icons[key] = data
				c.srv.iconMu.Unlock()
			}
		}
		if len(data) == 0 {
			continue
		}
		out, _ := protocol.NewEnvelope(protocol.MsgAppIcon, reqID, protocol.AppIcon{AppID: id, PNG: data})
		if c.sendEnvelope(out) != nil {
			return
		}
	}
}

// sendThumbnails captures the requested windows one after another and sends each still as soon as it
// is ready. Windows that cannot be captured (closed, minimized, no permission) are skipped.
func (c *clientConn) sendThumbnails(req protocol.GetThumbnailsRequest, reqID string) {
	c.thumbMu.Lock() // one batch at a time per client: a refresh waits for the previous one
	defer c.thumbMu.Unlock()
	ids := req.WindowIDs
	if len(ids) > maxThumbnails {
		ids = ids[:maxThumbnails]
	}
	for _, id := range ids {
		select {
		case <-c.closed:
			return
		default:
		}
		w := thumbnailWidth(id, req.MaxWidth)
		data, tw, th, err := c.srv.plat.WindowThumbnail(id, w)
		if err != nil {
			continue
		}
		if !c.thumbChanged(id, w, data) {
			continue // the phone already has this very still: don't send it again
		}
		out, _ := protocol.NewEnvelope(protocol.MsgWindowThumbnail, reqID, protocol.WindowThumbnail{WindowID: id, Width: tw, Height: th, JPEG: data})
		if c.sendEnvelope(out) != nil {
			return
		}
	}
}

// thumbChanged reports whether a still differs from the last one sent for that window at that
// width, and remembers it. Called under thumbMu.
func (c *clientConn) thumbChanged(id uint32, width int, data []byte) bool {
	if c.thumbSent == nil {
		c.thumbSent = make(map[uint32][32]byte)
	}
	h := sha256.Sum256(append(data, byte(width), byte(width>>8)))
	if c.thumbSent[id] == h {
		return false
	}
	c.thumbSent[id] = h
	return true
}

// updateStream gives a running stream new settings.
func (c *clientConn) updateStream(req protocol.StartWindowStreamRequest) {
	c.wantFPS.Store(int32(req.MaxFPS))
	c.boost.allow(req.Boost, time.Now())
	c.preferRTC.Store(req.PreferRTC)
	c.abr.Configure(req.AdaptiveABR, req.LockResolution, req.MaxWidth, req.Quality)
	ws := c.stream(req.WindowID)
	if ws == nil {
		ws = c.primaryStream()
	}
	var ctrl platform.StreamController
	if ws != nil {
		ctrl = c.control(ws)
		ws.showCursor.Store(req.ShowCursor)
	}
	if ws != nil && protocol.IsDisplayStream(ws.winID) {
		c.srv.setPrivacy(c, req.Privacy, req.InteractivePrivacy)
	}
	if f, ok := ctrl.(platform.DisplayFitter); ok && protocol.IsDisplayStream(ws.winID) && req.FitWidth > 0 && req.FitHeight > 0 {
		// The device turned: the virtual screen takes its new shape. That takes the computer a
		// moment, which the other messages don't wait for.
		go f.SetDisplayFit(req.FitWidth, req.FitHeight, req.FitExact)
	}
	if ctrl != nil {
		if c.abr.Active() {
			c.setOptions(ws, c.abr.CurrentOptions(req.WindowID, req.ShowCursor))
		} else {
			c.setOptions(ws, platform.StreamOptions{
				WindowID:   req.WindowID,
				MaxFPS:     req.MaxFPS,
				MaxWidth:   req.MaxWidth,
				Quality:    req.Quality,
				ShowCursor: req.ShowCursor,
			})
		}
	}
}

func (c *clientConn) startStream(req protocol.StartWindowStreamRequest, reqID string) {
	if req.Add {
		c.stopWindowStream(req.WindowID, nil) // the same window again: start it afresh
	} else {
		c.stopStream(nil)
		c.srv.restoreOtherWindowsOwnedBy(c, req.WindowID)
	}

	if c.isClosed() {
		return // disconnected while the previous capture was stopping
	}
	c.preferRTC.Store(req.PreferRTC)
	c.abr.Configure(req.AdaptiveABR, req.LockResolution, req.MaxWidth, req.Quality)
	c.wantFPS.Store(int32(req.MaxFPS))
	c.boost.allow(req.Boost, time.Now())
	if !req.Add {
		c.inFlightWS.Store(0)
		c.wakeFrameWriter()
	}

	initOpts := platform.StreamOptions{
		WindowID:   req.WindowID,
		MaxFPS:     req.MaxFPS,
		MaxWidth:   req.MaxWidth,
		Quality:    req.Quality,
		ShowCursor: req.ShowCursor,
	}
	if c.abr.Active() {
		initOpts = c.abr.CurrentOptions(req.WindowID, req.ShowCursor)
	}
	if protocol.IsDisplayStream(req.WindowID) {
		initOpts.FitWidth, initOpts.FitHeight, initOpts.FitExact = req.FitWidth, req.FitHeight, req.FitExact
		c.srv.setPrivacy(c, req.Privacy, req.InteractivePrivacy)
	}

	ctx, cancel := context.WithCancelCause(context.Background())
	ws := &winStream{winID: req.WindowID, cancel: cancel}
	ws.showCursor.Store(req.ShowCursor)
	c.streamMu.Lock()
	if c.streams == nil {
		c.streams = map[uint32]*winStream{}
	}
	c.streams[req.WindowID] = ws
	first := c.primary == 0 || !req.Add
	if first {
		c.primary = req.WindowID
	}
	c.streamMu.Unlock()

	switch req.Codec {
	case "hevc444":
		initOpts.Codec = protocol.CodecHEVC444
	case "hevc":
		initOpts.Codec = protocol.CodecHEVC
	case "h264":
		initOpts.Codec = protocol.CodecH264
	}
	if screen120() && c.boost.allowed() && req.MaxFPS > maxFPS {
		initOpts.ScreenHz = min(req.MaxFPS, maxPhoneHz)
	}
	c.optsMu.Lock()
	ws.opts = initOpts
	initOpts = c.tune(initOpts)
	ws.sent = initOpts
	c.optsMu.Unlock()
	onFrame := func(cf platform.CapturedFrame) {
		if ctx.Err() != nil {
			return // a picture from the previous capture
		}
		c.noteMade(cf)
		if protocol.IsVideo(cf.Codec) {
			c.sendH264(ws, cf)
			return
		}
		// Skip byte-identical duplicate frames once the previous frame has been acknowledged
		h := hashBytes64(cf.Data)
		prevHash := ws.lastHash.Swap(h)
		if h == prevHash && c.lastAckedSeq.Load() > 0 && c.inFlightWS.Load() == 0 {
			return
		}

		vf := protocol.VideoFrame{
			Codec:       cf.Codec,
			WindowID:    cf.WindowID,
			Width:       cf.Width,
			Height:      cf.Height,
			TimestampUs: uint64(time.Now().UnixMicro()),
			FrameSeq:    ws.seq.Add(1),
			Data:        cf.Data,
		}

		c.feedback.picture(cf.TimestampUs, vf)
		c.statW.Store(vf.Width)
		c.statH.Store(vf.Height)
		if way, path := c.picturePath(); path != nil {
			if err := path.TrySendVideoFrame(vf); err == nil || err == transport.ErrFrameSkipped {
				c.noteSent(vf, way)
				return
			}
		}

		// Enqueue onto 1-slot latest-frame WebSocket queue (overwrite stale unshipped frame!)
		select {
		case c.frameOut <- vf:
		default:
			select {
			case <-c.frameOut:
			default:
			}
			select {
			case c.frameOut <- vf:
			default:
			}
		}
	}
	go c.watchArranging(ctx, req.WindowID) // before: making a phone's screen is part of the start
	ctrl, err := c.startCapture(ctx, ws, initOpts, onFrame)
	if err != nil {
		if ch, ok := c.srv.plat.(platform.WindowChecker); ok && !protocol.IsDisplayStream(req.WindowID) && ch.WindowGone(req.WindowID) {
			c.tellGone(ctx, req.WindowID, true) // closed before it was picked
		}
		cancel(nil)
		c.streamMu.Lock()
		if c.streams[req.WindowID] == ws {
			delete(c.streams, req.WindowID)
			c.settlePrimaryLocked()
		}
		c.streamMu.Unlock()
		if protocol.IsDisplayStream(req.WindowID) {
			c.releaseUnusedCurtain()
		}
		c.sendError(reqID, "stream_start_failed", err.Error())
		return
	}

	c.streamMu.Lock()
	ws.ctrl = ctrl
	c.streamMu.Unlock()
	if ws.wantKey.Swap(false) {
		ws.lastKeyReq.Store(0)
		c.requestKeyframe(ws)
	}
	c.retune() // the boost may have begun or ended meanwhile
	c.srv.syncSleepAssertion()

	go c.watchWindowGone(ctx, req.WindowID)
	go c.watchAppPopupsAndClipboard(ctx, req.WindowID)
	if req.PointerShape {
		go c.watchPointer(c.pointers.Add(1))
	}
	if fi, ok := c.srv.plat.(platform.FocusInspector); ok {
		go fi.TextInputAt(req.WindowID, -1, -1) // nowhere: only so the app has its text boxes ready by the first click
	}
	if first {
		go c.sendStreamStats(ctx)
		go c.compareWays(ctx)
	}
}

// firstPictureWait is how long the picture of a display as it is may keep its phone-shaped screen waiting.
const firstPictureWait = 1500 * time.Millisecond

// startCapture starts the capture of a stream. Making a display's phone-shaped screen takes a Mac
// seconds, so the phone first gets one picture of the display as it is to look at. Strictly one after
// the other: while the Mac rearranges its screens no picture gets out, and with a capture of the
// display still running the display was seen to stop mirroring the phone's screen.
func (c *clientConn) startCapture(ctx context.Context, ws *winStream, opts platform.StreamOptions, onFrame func(platform.CapturedFrame)) (platform.StreamController, error) {
	r, ok := c.srv.plat.(platform.PhoneScreenReadier)
	if !ok || opts.FitWidth <= 0 || opts.FitHeight <= 0 || r.PhoneScreenReady(opts.WindowID) {
		return c.srv.plat.StartWindowStream(ctx, opts, onFrame)
	}
	var mu sync.Mutex // guards over: none of the old pictures after the new
	over := false
	shown := make(chan struct{}, 1)
	plainCtx, stopPlain := context.WithCancel(ctx)
	defer stopPlain()
	plain := opts
	plain.FitWidth, plain.FitHeight, plain.FitExact = 0, 0, false
	if _, err := c.srv.plat.StartWindowStream(plainCtx, plain, func(cf platform.CapturedFrame) {
		mu.Lock()
		defer mu.Unlock()
		if over {
			return
		}
		onFrame(cf)
		select {
		case shown <- struct{}{}:
		default:
		}
	}); err == nil {
		select {
		case <-shown:
		case <-time.After(firstPictureWait):
		case <-ctx.Done():
		}
		mu.Lock()
		over = true
		mu.Unlock()
		stopPlain()
		time.Sleep(150 * time.Millisecond) // the capture ends a moment after
	}
	if c.isClosed() || ctx.Err() != nil {
		return nil, errors.New("the stream was stopped")
	}
	ws.needKey.Store(true) // the new shape begins with a keyframe
	return c.srv.plat.StartWindowStream(ctx, opts, onFrame)
}

// sendH264 sends one video picture. None may be skipped quietly, since each builds on the last:
// when one can't go, nothing goes until a keyframe, which is asked for at once.
func (c *clientConn) sendH264(ws *winStream, cf platform.CapturedFrame) {
	way, path := c.picturePath()
	c.sendVideoVia(ws, cf, way, path)
}

func (c *clientConn) sendVideoVia(ws *winStream, cf platform.CapturedFrame, way int32, path picturePath) {
	was := ws.way.Load()
	if was != way && was != wayNone && !cf.Keyframe {
		c.requestKeyframe(ws)
		// WebSocket is still usable even though it has no picturePath.
		// Keep sending deltas on the old stream until the new keyframe.
		old := c.wayOf(was)
		if was != wayWebSocket && old == nil {
			ws.needKey.Store(true)
			return
		}
		way, path = was, old
	}
	if ws.needKey.Load() && !cf.Keyframe {
		c.requestKeyframe(ws)
		return
	}
	vf := protocol.VideoFrame{
		Codec:       cf.Codec,
		WindowID:    cf.WindowID,
		Width:       cf.Width,
		Height:      cf.Height,
		TimestampUs: uint64(time.Now().UnixMicro()),
		FrameSeq:    ws.seq.Add(1),
		Data:        cf.Data,
	}
	c.feedback.picture(cf.TimestampUs, vf)
	c.statW.Store(vf.Width)
	c.statH.Store(vf.Height)
	if path != nil {
		err := path.TrySendVideoFrame(vf)
		if err == nil {
			ws.way.Store(way)
			ws.needKey.Store(false)
			c.noteSent(vf, way)
			return
		}
		if cf.Keyframe && was != way && was != wayNone {
			// A busy new path didn't accept the switch. Send this same
			// keyframe on the previous path, falling back to WebSocket.
			if old := c.wayOf(was); old != nil && old.TrySendVideoFrame(vf) == nil {
				ws.needKey.Store(false)
				c.noteSent(vf, was)
				return
			}
		} else if err == transport.ErrFrameSkipped || !cf.Keyframe {
			c.loseH264(ws)
			return
		}
	}
	ws.way.Store(wayWebSocket)
	select {
	case c.h264Out <- vf:
	default:
		c.loseH264(ws)
	}
}

// loseH264 notes that a picture couldn't be sent: the next ones can't be decoded without it.
func (c *clientConn) loseH264(ws *winStream) {
	if c.boost.trouble(time.Now()) {
		go c.retune()
	}
	ws.needKey.Store(true)
	c.requestKeyframe(ws)
}

// requestKeyframe asks the window's encoder for a keyframe, at most a few times a second.
func (c *clientConn) requestKeyframe(ws *winStream) {
	if ws == nil {
		return
	}
	ctrl := c.control(ws)
	if ctrl == nil {
		ws.wantKey.Store(true)
		return
	}
	now := time.Now().UnixMilli()
	if now-ws.lastKeyReq.Load() < 250 {
		return
	}
	ws.lastKeyReq.Store(now)
	if kr, ok := ctrl.(platform.KeyframeRequester); ok {
		kr.RequestKeyframe()
	}
}

// sendStreamStats tells the phone once a second how the picture is doing, so slowness can be
// placed: big frames, few frames, or a slow trip.
func (c *clientConn) sendStreamStats(ctx context.Context) {
	tk := time.NewTicker(time.Second)
	defer tk.Stop()
	last := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tk.C:
			secs := now.Sub(last).Seconds()
			last = now
			frames, bytes := c.statFrames.Swap(0), c.statBytes.Swap(0)
			dUs, acks := c.statDeliveryUs.Swap(0), c.statAcks.Swap(0)
			st := protocol.StreamStats{FPS: float64(frames) / secs, Width: c.statW.Load(), Height: c.statH.Load()}
			way := int32(c.statWay.Load())
			st.Direct, st.Via = way == wayWebRTC, wayNames[way]
			if frames > 0 {
				st.KBPerFrame = float64(bytes) / float64(frames) / 1024
			}
			if acks > 0 {
				st.DeliveryMs = float64(dUs) / float64(acks) / 1000
			}
			if us, n := c.statMadeUs.Swap(0), c.statMade.Swap(0); n > 0 {
				st.HostMs = float64(us) / float64(n) / 1000
			}
			st.InputFrames = c.feedback.take()
			c.describeStream(&st, way)
			out, _ := protocol.NewEnvelope(protocol.MsgStreamStats, "", st)
			_ = c.sendEnvelope(out)
		}
	}
}

func (c *clientConn) handleUnlockHost(req protocol.UnlockHostRequest, reqID string) {
	c.srv.clientsMu.Lock()
	deviceID := c.deviceID
	c.srv.clientsMu.Unlock()
	if req.EscrowKey != "" {
		// The password this computer keeps for the device, opened with the key the device holds.
		password, err := c.srv.auth.OpenEscrowedPassword(deviceID, req.EscrowKey)
		if err != nil {
			lock := c.srv.plat.LockStatus()
			out, _ := protocol.NewEnvelope(protocol.MsgUnlockHostResult, reqID, protocol.UnlockHostResult{
				ScreenLocked: lock.ScreenLocked,
				EscrowGone:   true,
				Message:      "这台电脑上没有保存这部手机的密码了，请重新输入一次",
			})
			_ = c.sendEnvelope(out)
			return
		}
		res := c.srv.UnlockWithPassword(password, req.VerifyOnly)
		if strings.Contains(res.Message, "密码不正确") || strings.Contains(res.Message, "密码错误") {
			// The login password changed since: the kept one is no use.
			c.srv.auth.DropEscrowedPassword(deviceID)
			res.EscrowGone = true
		}
		out, _ := protocol.NewEnvelope(protocol.MsgUnlockHostResult, reqID, res)
		_ = c.sendEnvelope(out)
		if !req.VerifyOnly {
			time.Sleep(180 * time.Millisecond)
			c.srv.broadcastEnvelope(protocol.MsgStateSnapshot, c.srv.Snapshot())
		}
		return
	}

	password, err := c.srv.auth.DecryptUnlockPassword(auth.UnlockEnvelope{
		Encapsulation: req.Encapsulation,
		Ciphertext:    req.Ciphertext,
	})
	if err != nil {
		lock := c.srv.plat.LockStatus()
		out, _ := protocol.NewEnvelope(protocol.MsgUnlockHostResult, reqID, protocol.UnlockHostResult{
			Success:      false,
			ScreenLocked: lock.ScreenLocked,
			Message:      "解锁口令解密失败：" + err.Error(),
		})
		_ = c.sendEnvelope(out)
		return
	}

	res := c.srv.UnlockWithPassword(password, req.VerifyOnly)
	if req.Keep && deviceID != "" && (res.Success || res.Verified) {
		if key, err := c.srv.auth.EscrowUnlockPassword(deviceID, password); err == nil {
			res.EscrowKey = key
		}
	}
	out, _ := protocol.NewEnvelope(protocol.MsgUnlockHostResult, reqID, res)
	_ = c.sendEnvelope(out)

	if !req.VerifyOnly {
		time.Sleep(180 * time.Millisecond)
		c.srv.broadcastEnvelope(protocol.MsgStateSnapshot, c.srv.Snapshot())
	}
}

// injectInput plays a click, key or text on the computer, from the control channel or the direct
// (WebRTC) one, and after a click tells the phone whether it landed in a text box.
func (c *clientConn) injectInput(ev protocol.InputEvent) {
	if ev.Game {
		c.game.input(c, ev)
		return
	}
	if c.isClosed() || !c.takesInput(ev) {
		return
	}
	if ev.Seq > 0 && ev.Typist != "" && ev.Typed() {
		c.typeInput(ev)
		return
	}
	c.applyInput(ev)
	if ev.Kind == protocol.InputMouseUp && ev.Button == 0 && ev.WindowID != 0 {
		go c.reportTextFocus(ev.WindowID, ev.RX, ev.RY)
	}
}

// How long after a click to look for the focus in a text box: some apps take a moment to move it, and
// one just asked for its accessibility tree takes seconds to build it (the answer is then unknown).
var (
	textFocusFirst   = 80 * time.Millisecond // the window comes to the front with the click
	textFocusEvery   = 150 * time.Millisecond
	textFocusFor     = 600 * time.Millisecond
	textFocusUnknown = 5 * time.Second
)

// reportTextFocus tells the phone whether a click put the focus in a text box. A later click ends it.
func (c *clientConn) reportTextFocus(windowID uint32, rx, ry float64) {
	fi, ok := c.srv.plat.(platform.FocusInspector)
	if !ok {
		return
	}
	click := c.clicks.Add(1)
	start := time.Now()
	time.Sleep(textFocusFirst)
	editable, known := fi.TextInputAt(windowID, rx, ry)
	for !editable {
		limit := textFocusFor
		if !known {
			limit = textFocusUnknown
		}
		if time.Since(start) >= limit {
			break
		}
		time.Sleep(textFocusEvery)
		if c.clicks.Load() != click {
			return
		}
		editable, known = fi.TextInputAt(windowID, rx, ry)
	}
	if !known || c.clicks.Load() != click {
		return
	}
	out, _ := protocol.NewEnvelope(protocol.MsgTextFocus, "", protocol.TextFocus{WindowID: windowID, Editable: editable})
	_ = c.sendEnvelope(out)
}

func (c *clientConn) watchAppPopupsAndClipboard(ctx context.Context, targetWinID uint32) {
	wins, _ := c.srv.plat.ListWindows()
	var targetPID int
	known := map[uint32]bool{}
	for _, w := range wins {
		if w.WindowID == targetWinID {
			targetPID = w.PID
		}
	}
	for _, w := range wins {
		if targetPID != 0 && w.PID == targetPID {
			known[w.WindowID] = true
		}
	}

	_, lastClipChange, _ := c.srv.plat.ReadClipboard(-1)

	ticker := time.NewTicker(650 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-c.closed:
			return
		case <-ticker.C:
			if txt, nextChange, changed := c.srv.plat.ReadClipboard(lastClipChange); changed && txt != "" {
				lastClipChange = nextChange
				if len(txt) <= protocol.MaxClipboardText && c.srv.ClipboardSharing() {
					c.imageSender.Cancel()
					cpEnv, _ := protocol.NewEnvelope(protocol.MsgClipboardSync, "", protocol.ClipboardPayload{Text: txt})
					_ = c.sendEnvelope(cpEnv)
				}
			} else if nextChange != lastClipChange {
				if ic, ok := c.srv.plat.(platform.ImageClipboard); ok && c.srv.ClipboardSharing() {
					if png, imgChange, imgChanged := ic.ReadClipboardImage(lastClipChange); imgChanged && len(png) > 0 && len(png) <= protocol.MaxClipboardImage {
						nextChange = imgChange
						c.sendImage(png)
					}
				}
				lastClipChange = nextChange
			}

			if targetPID == 0 {
				continue
			}
			cur, err := c.srv.plat.ListWindows()
			if err != nil {
				continue
			}
			for _, w := range cur {
				if w.PID == targetPID && !known[w.WindowID] {
					known[w.WindowID] = true
					notice, _ := protocol.NewEnvelope(protocol.MsgWindowPopupNotice, "", protocol.WindowPopupNotice{
						ParentWindowID: targetWinID,
						PopupWindow:    w,
					})
					_ = c.sendEnvelope(notice)
					snap, _ := protocol.NewEnvelope(protocol.MsgStateSnapshot, "", c.srv.Snapshot())
					_ = c.sendEnvelope(snap)
				}
			}
		}
	}
}

func (c *clientConn) stopOnClose() {
	var cause error
	if c.restoreOnClose.Load() {
		cause = platform.ErrViewerStopped
	}
	c.stopStream(cause)
}

func (c *clientConn) stopStream(cause error) {
	c.srv.setPrivacy(c, false, false)
	c.stopWindowStream(0, cause)
	// Pictures of the streams that ended must not reach the next one's decoder or stay pinned in queues.
	for {
		select {
		case <-c.h264Out:
			continue
		case <-c.frameOut:
			continue
		case <-c.audioOut:
			continue
		default:
		}
		break
	}
}

func (c *clientConn) attachTerm(sessionID string, cols, rows uint16) {
	sess, ok := c.srv.pty.Get(sessionID)
	if !ok {
		c.sendError("", "term_not_found", "terminal session does not exist")
		return
	}
	c.detachTerm(sessionID)

	backlog, ch, resize, unsub := sess.Subscribe(cols, rows)
	c.termMu.Lock()
	c.termUnsub[sessionID] = unsub
	c.termSize[sessionID] = resize
	c.termMu.Unlock()

	if len(backlog) > 0 {
		env, _ := protocol.NewEnvelope(protocol.MsgTermOutput, "", protocol.TermDataPayload{
			SessionID: sessionID,
			Data:      backlog,
		})
		_ = c.sendEnvelope(env)
	}

	go func() {
		for {
			select {
			case <-c.closed:
				return
			case chunk, ok := <-ch:
				if !ok {
					return
				}
				env, _ := protocol.NewEnvelope(protocol.MsgTermOutput, "", protocol.TermDataPayload{
					SessionID: sessionID,
					Data:      chunk,
				})
				if c.sendEnvelope(env) != nil {
					return
				}
			}
		}
	}()
}

func (c *clientConn) detachTerm(sessionID string) {
	c.termMu.Lock()
	unsub, ok := c.termUnsub[sessionID]
	if ok {
		delete(c.termUnsub, sessionID)
	}
	delete(c.termSize, sessionID)
	c.termMu.Unlock()
	if ok && unsub != nil {
		unsub()
	}
}

func (c *clientConn) handleWebRTCOffer(offer protocol.WebRTCSDPPayload, reqID string) {
	c.rtcMu.Lock()
	old := c.rtc
	c.rtc = nil
	c.rtcMu.Unlock()
	if old != nil {
		_ = old.Close()
	}

	peer, ans, err := transport.NewAnswerPeer(offer, c.srv.iceServers(), transport.PeerCallbacks{
		HoldTrickle: true,
		OnInput:     c.injectInput,
		MapPort:     c.srv.routerPorts.openPort,
		OnCandidate: func(cand protocol.WebRTCCandidatePayload) {
			env, _ := protocol.NewEnvelope(protocol.MsgWebRTCCandidate, "", cand)
			_ = c.sendEnvelope(env)
		},
	})
	if err != nil {
		c.sendError(reqID, "webrtc_failed", err.Error())
		return
	}
	c.rtcMu.Lock()
	c.rtc = peer
	c.rtcMu.Unlock()

	ansEnv, _ := protocol.NewEnvelope(protocol.MsgWebRTCAnswer, reqID, ans)
	_ = c.sendEnvelope(ansEnv)
	peer.StartTrickle()
}

func (c *clientConn) sendError(reqID, code, msg string) {
	env, _ := protocol.NewEnvelope(protocol.MsgError, reqID, protocol.ErrorPayload{
		Code:    code,
		Message: msg,
	})
	_ = c.sendEnvelope(env)
}

func (c *clientConn) sendSyncError(reqID, code, msg string) {
	c.sendSyncErrorReason(reqID, code, "", msg)
}

func (c *clientConn) sendSyncDenied(reqID, reason, msg string) {
	c.sendSyncErrorReason(reqID, protocol.ErrCodePairingDenied, reason, msg)
}

func (c *clientConn) sendSyncErrorReason(reqID, code, reason, msg string) {
	env, _ := protocol.NewEnvelope(protocol.MsgError, reqID, protocol.ErrorPayload{
		Code:    code,
		Reason:  reason,
		Message: msg,
	})
	_ = c.writeRawSync(websocket.TextMessage, mustJSON(env))
}

func (c *clientConn) sendEnvelope(env protocol.Envelope) error {
	raw, err := json.Marshal(env)
	if err != nil {
		return err
	}
	select {
	case <-c.closed:
		return errors.New("connection closed")
	case c.ctrlOut <- raw:
		return nil
	default:
		// Control queue full under severe network stall: block briefly before giving up
		select {
		case <-c.closed:
			return errors.New("connection closed")
		case c.ctrlOut <- raw:
			return nil
		case <-time.After(3 * time.Second):
			return errors.New("control queue saturated")
		}
	}
}

func (c *clientConn) writeRawSync(msgType int, data []byte) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if c.sec == nil {
		return securechan.ErrOpen
	}
	return c.sec.WriteMessage(msgType, data)
}

func (c *clientConn) close() {
	c.closeSession(false)
}

func (c *clientConn) endRecord() {
	if rec := c.logRec.Swap(nil); rec != nil {
		c.srv.connLog.end(rec)
	}
}

func (c *clientConn) closeSession(byHost bool) {
	c.closeOne.Do(func() {
		if byHost {
			c.restoreOnClose.Store(true)
		}
		close(c.closed)
		c.game.release(c)
		if byHost {
			// Bound the wait for a busy media writer. If the encrypted notice is
			// lost, the next handshake still refuses automatic reconnection.
			cutoff := time.AfterFunc(100*time.Millisecond, func() { _ = c.ws.Close() })
			c.sendSyncError("", protocol.ErrCodeHostDisconnected, "对方电脑已断开连接")
			cutoff.Stop()
		}
		_ = c.ws.Close()
		c.srv.mic.release(c)
		c.endRecord()
		c.stopOnClose()
		c.stopAudio()
		c.closeUploads()
		c.ports.Close()
		c.restoring(0, func() { c.srv.restoreWindowsOwnedBy(c) })
		c.termMu.Lock()
		for sid, fn := range c.termUnsub {
			delete(c.termUnsub, sid)
			fn()
		}
		c.termMu.Unlock()
		c.rtcMu.Lock()
		peer, udp := c.rtc, c.udp
		c.rtc, c.udp = nil, nil
		c.rtcMu.Unlock()
		if udp != nil {
			udp.Close()
		}
		if peer != nil {
			go func() {
				_ = peer.Close()
			}()
		}
	})
}

func mustJSON(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

func hashBytes64(b []byte) uint64 {
	h := fnv.New64a()
	_, _ = h.Write(b)
	return h.Sum64()
}

// iceServers are the STUN servers this computer offers devices for WebRTC.
func (s *Server) iceServers() []protocol.ICEServer {
	return protocol.ICEServersFromURLs(s.cfg.ICEServers)
}

// remoteAddr is the address the connection came from (ip:port).
func (c *clientConn) remoteAddr() string {
	if c.ws == nil {
		return ""
	}
	return c.ws.RemoteAddr().String()
}

func (c *clientConn) sendClipPacket(m clipimage.Packet) error {
	if !m.Ack && !c.srv.ClipboardSharing() {
		return errors.New("clipboard disabled")
	}
	e, err := protocol.NewEnvelope(protocol.MsgClipboardImage, "", m)
	if err != nil {
		return err
	}
	return c.sendEnvelope(e)
}
func (c *clientConn) sendImage(png []byte) {
	if c.imageChunks {
		c.imageSender.Start(c.deviceID, png, c.sendClipPacket, c.closed, nil)
		return
	}
	e, _ := protocol.NewEnvelope(protocol.MsgClipboardSync, "", protocol.ClipboardPayload{ImagePNG: png})
	_ = c.sendEnvelope(e)
}
