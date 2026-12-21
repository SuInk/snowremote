package uiapp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"math"
	"net"
	"os/exec"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/permissionflow"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/discovery"
	"anyremote/internal/host"
	"anyremote/internal/platform"
	"anyremote/internal/protocol"
	"anyremote/internal/sshconn"
	"anyremote/internal/tailnet"
	"anyremote/internal/wgnet"
)

const (
	TitleBarHeight = 46
	// ViewerBarHeight is a viewer's bar (viewer.go): as slim as the traffic lights allow.
	ViewerBarHeight = 34
)

type activeMode int

const (
	modeBrowser activeMode = iota
	modeWindowStream
)

type navPage int

const (
	navWindows navPage = iota
	navTerminals
	navHostSharing
	navPreferences
	navDevices
	navSSH      // a server's SSH terminal (ssh_ui.go)
	navChat     // texts, pictures, files and clipboards to and from the computer (mac_chat.go)
	navPorts    // the computer's ports carried to this one (mac_ports.go)
	navSSHCreds // the keys and passwords SSH signs in with (ssh_creds_ui.go)
	navAccount  // the AnyRemote account and its devices (account_ui.go)
)

// App holds the pure mobile-first UI state of AnyRemote:
// - Split Handheld Console (edge-to-edge top video + ergonomic bottom thumbpad & scroll strip)
// - 1-Tap Portrait Full-Screen Reflow (auto-resizes remote AI/IDE windows to phone screen & restores on exit)
// - Native iOS 4-Tab Navigation (窗口 · 终端 · 设备 · 设置)
type App struct {
	tn                   tailnetUI                    // tailnet_ui.go: the app's own Tailscale node
	wg                   wireguardUI                  // wireguard_ui.go: the app's own WireGuard network
	aiLast               map[string]protocol.AIStatus // what each AI window/terminal was doing at the last snapshot
	aiUnseen             map[string]bool              // finished while not open here: shown as 待回复
	showOfflineComputers bool
	sideFolded           map[string]bool // sidebar sections folded away, by key
	sideHidden           bool            // the Mac sidebar is collapsed (⌘\)
	sideDragging         bool            // its edge is being dragged (mac_side_resize.go)
	sideDragTo           float32         // where the pointer has dragged it
	sideDragFrom         float32         // the width kept before the drag
	deviceSel            string          // the Mac sidebar's chosen device: self, pc:<id>, ph:<id> (mac_devices.go)
	deviceSearch         string          // the Mac sidebar's search field
	updatesWatched       bool
	menuFollowsLanguage  bool
	addOpen              bool                // the Mac 添加电脑 dialog
	sshSt                *sshconn.Store      // ssh_ui.go
	sshTerms             map[string]*sshTerm // by server ID
	sshActive            string              // the server navSSH shows
	sshForm              sshForm
	sshPassword          string
	sshRemember          bool       // the password prompt's 记住密码
	sshKeyF              sshKeyForm // the 凭证 page's 添加密钥 form
	hostAddrOpen         bool       // 本机地址 opened out on the Mac host page
	signInOpen           bool       // the Mac 登录 dialog
	signInMore           bool       // the dialog is past its home page, on the password form
	oauth                oauthState // a sign-in with Apple, GitHub, Google, Discord or Vercel
	prefsTab             int        // the Mac settings tab: 0 这台 Mac, 1 账号
	profileState                    // 昵称和头像 (account_profile.go)
	emailState                      // 邮箱注册和登录 (email_ui.go)
	accountState                    // sign-in form and the account's devices (account_ui.go)

	configDir string // where ui_settings.json lives; "" for the default config directory
	desktop   bool   // this frame uses the sidebar layout (see desktop_ui.go)

	win            *mygo.Window
	pendingUI      chan func()
	simulateMobile bool
	// prefsSub is the 设置 page open one level down: "", "account", "creds" or "general".
	prefsSub  string
	services  ui.Services
	hasSvc    bool
	authStore *auth.Store
	scanner   *discovery.Scanner
	scanCtx   context.Context
	scanStop  context.CancelFunc
	settings  UserSettings

	// Navigation & Mobile Layout State
	mobilePreviewMode    int
	mobileSheetOpen      bool
	portraitReflowActive bool
	savedWinID           uint32
	savedOrigW           float64
	savedOrigH           float64
	selectedHostID       string
	page                 navPage
	searchQuery          string
	mode                 activeMode
	connectModalOpen     bool
	iconCache            map[string]*ui.Bitmap
	iconLoading          map[string]bool

	// Embedded Local Host Service & Permissions
	localHost           *host.Server
	localHostCtx        context.Context
	localHostCancel     context.CancelFunc
	localHostOn         bool
	localHostErr        string
	hostKeep            bool      // start the host again when it isn't running (security_ui.go)
	awakeCmd            *exec.Cmd // caffeinate, while 保持唤醒
	loginItem           *bool     // 开机时打开, once asked
	perms               permState
	permScreenOK        bool
	permAccessOK        bool
	awaitingScreenGrant bool
	autoOpenWinID       uint32
	viewer              bool          // this process is a viewer (viewer.go)
	removeAsk           deviceRemoval // 我的设备: what the 移除 question is about
	removeAskOpen       bool
	hostOffAsk          bool // 设置: the 关闭控制 question is open
	viewerShown         bool // its picture has been opened
	viewerQuitting      bool
	viewerAppID         string          // the app whose icon it wears
	termAwait           map[string]bool // the sessions there were when a new terminal was asked for
	termAwaitAt         time.Time

	// Remote Connection & Seamless Auto-Reconnect State
	discovered       []discovery.DiscoveredHost
	endpointInput    string
	desiredEndpoint  string
	desiredEndpoints []string
	dialCancel       context.CancelFunc
	reconnecting     bool
	reconnectAttempt int
	reconnectSeq     uint64
	pendingToast     string          // shown on the next frame, for work that ends off the UI thread
	winRefresh       ui.RefreshState // pull to refresh on the phone windows page
	winRefreshAt     time.Time
	connecting       bool
	connectingSince  time.Time // when connecting began: the full-page wait shows only past a moment
	errorBanner      string
	failedEP         string // the address the last try failed at, so its computer's row says why
	failedMsg        string
	failShown        bool // a row showed failedMsg this frame
	conn             *clientconn.Client
	audioConn        *clientconn.Client // the connection sound was last asked of (远程声音)
	localSoundOK     bool               // tests: play sound from this Mac's own host too
	rtcConnected     bool
	rttMs            int64
	snapshot         protocol.StateSnapshot

	// Active Window Remote Session, Handheld Console & Touch Gestures
	activeWindow      *protocol.WindowInfo
	popupCandidate    *protocol.WindowInfo
	streamBitmap      *ui.Bitmap
	streamPermBlocked bool
	frameSlot         chan protocol.VideoFrame
	videoQ            chan protocol.VideoFrame // HEVC/H.264 pictures: every one, in order
	activeStreamCodec string                   // codec currently requested on conn ("hevc444", "hevc", "")
	cantFullColor     bool                     // host or local hardware failed HEVC 4:4:4; fall back to 4:2:0
	useRGBADecode     atomic.Bool              // decode HEVC 4:4:4 directly to 32-bit RGBA to preserve colored UI text
	lastKeyReq        time.Time
	audioPlaying      atomic.Bool // the other computer's sound is being played (远程声音)
	frameCount        uint64
	lastFPS           int
	fpsCounter        int
	bytesCounter      int
	bitrateKBps       int
	lastFrameW        int
	lastFrameH        int
	fpsTick           time.Time
	lastAutoFitW      int
	lastAutoFitH      int
	lastAutoFitSent   time.Time
	showTouchDock     bool
	dragLocked        bool
	tpMoved           bool
	scrollStripMoved  bool
	directTouchMoved  bool
	colPan            float32 // 0.0 = 左栏, 0.5 = 中栏, 1.0 = 右栏 in ConvertColumnSlice mode
	cursorRX          float64
	cursorRY          float64
	lastMoveSent      time.Time
	zoomState         mobile.ZoomState
	imeDraft          string
	termDraft         string
	composePreview    string
	vpBounds          ui.Rect
	kbdFocusTarget    string
	kbdFocusSeq       int

	// Terminal Session State
	activeTermID    string
	activeTermName  string
	termWidget      *terminal.Terminal
	termConn        *clientconn.RemoteTermConn
	termFallbackLog string
	autoSpawnedTerm bool

	thumbState // window thumbnails on the windows page (thumbnails_ui.go)

	peekState          // the other computers' windows on the desktop 窗口 page (remote_apps.go)
	desktopStreamState // a window open on the desktop, taking the mouse and keys (desktop_stream.go)
	macChatState       // 聊天 (mac_chat.go)
	macPortsState      // 端口转发 (mac_ports.go)

	hostPageVisible atomic.Bool // read by the timer goroutine

	// Remote Mac Auto-Unlock & Encrypted Password Vault State
	unlockPasswordDraft   string
	unlockSaveChecked     bool
	unlockEditorOpen      bool
	unlockInProgress      bool
	unlockFailedThisLock  bool
	unlockLastAutoAttempt time.Time
	unlockBannerMsg       string
	unlockBannerIsErr     bool
}

type Options struct {
	AutoStartLocalHost bool
	SimulateMobile     bool
	ConfigDir          string
	InitialEndpoint    string
	AutoOpenWindowID   uint32
	// Viewer starts the app as one remote window's own window (viewer.go): no sidebar, its own
	// Dock icon, gone when closed.
	Viewer bool
}

func New(opts Options) (*App, error) {
	store, err := auth.LoadOrCreateStore(opts.ConfigDir, "")
	if err != nil {
		return nil, err
	}
	scanCtx, scanStop := context.WithCancel(context.Background())
	scanner := discovery.NewScanner()
	scanner.Start(scanCtx, protocol.DefaultPort)

	// The app never connects to its own embedded host: a device does not control itself.
	ep := opts.InitialEndpoint
	isRemoteOnly := opts.SimulateMobile || runtime.GOOS == "ios" || runtime.GOOS == "android"

	cfg := loadUserSettings(opts.ConfigDir)
	// Default to Handheld Trackpad Console for comfortable 1-thumb mobile control
	cfg.TrackpadMode = true

	// The app opens on the list of computers (我的设备); a computer's windows are one click away.
	initPage := navDevices

	a := &App{
		pendingUI:         make(chan func(), 256),
		simulateMobile:    opts.SimulateMobile,
		authStore:         store,
		scanner:           scanner,
		scanCtx:           scanCtx,
		scanStop:          scanStop,
		settings:          cfg,
		configDir:         opts.ConfigDir,
		selectedHostID:    ep,
		page:              initPage,
		iconCache:         make(map[string]*ui.Bitmap),
		iconLoading:       make(map[string]bool),
		endpointInput:     ep,
		autoOpenWinID:     opts.AutoOpenWindowID,
		viewer:            opts.Viewer,
		sideHidden:        opts.Viewer,
		frameSlot:         make(chan protocol.VideoFrame, 1),
		videoQ:            make(chan protocol.VideoFrame, 48),
		cursorRX:          0.5,
		cursorRY:          0.5,
		fpsTick:           time.Now(),
		unlockSaveChecked: true,
	}

	a.setupAccount()
	if a.settings.TailnetOn && tailnetAutoStart && (!opts.Viewer || viewerNeedsTailnet(ep)) {
		a.startTailnet()
	}
	if a.settings.WireGuardOn && tailnetAutoStart {
		a.startWireGuard()
	}

	if opts.AutoStartLocalHost && !isRemoteOnly && !a.settings.HostOff {
		a.startEmbeddedHost()
		a.keepHostUp()
		a.applyKeepAwake()
	}

	go a.frameDecodeWorker()
	go a.videoDecodeWorker()
	return a, nil
}

func (a *App) saveSettings() {
	saveUserSettings(a.configDir, a.settings)
}

func (a *App) isDesktopClient() bool {
	return !a.simulateMobile && runtime.GOOS != "ios" && runtime.GOOS != "android"
}

func (a *App) wantFullColorVideo() bool {
	if !a.isDesktopClient() || a.cantFullColor || !platform.CanDecodeVideoRGBA() {
		return false
	}
	switch a.settings.Preset {
	case qualityTurbo60, qualityDataSaver:
		return false
	case qualityHD60, qualityRetina:
		return true
	case qualityCustom:
		return a.settings.CustomQuality >= 85
	default: // qualityAuto: full 4:4:4 chroma on LAN / low-latency links (<85ms)
		return a.rttMs <= 85
	}
}

func (a *App) desiredStreamCodec() string {
	if !platform.CanDecodeVideo() {
		return ""
	}
	if a.wantFullColorVideo() {
		return "hevc444"
	}
	return "hevc"
}

// effectiveStreamMaxW caps stream capture width to the exact physical pixel width of the local
// stage in Auto / HD presets so 1x monitors (e.g. 2560×1440 @ 1x) receive 1:1 native pixels
// instead of round-tripping through 2x upscale + CPU box-halving blur. Retina preset stays uncapped.
func (a *App) effectiveStreamMaxW(presetMaxW int) int {
	if !a.isDesktopClient() || a.stagePhysW < 640 {
		return presetMaxW
	}
	switch a.settings.Preset {
	case qualityRetina, qualityCustom:
		return presetMaxW
	default:
		if a.stagePhysW < presetMaxW {
			return a.stagePhysW
		}
		return presetMaxW
	}
}
func (a *App) syncStreamCodec(cli *clientconn.Client) (codec string, changed bool) {
	codec = a.desiredStreamCodec()
	changed = codec != a.activeStreamCodec
	a.activeStreamCodec = codec
	a.useRGBADecode.Store(codec == "hevc444")
	if cli != nil {
		cli.SetStreamCodec(codec)
	}
	return codec, changed
}

func (a *App) presetParams() (fps, maxW, qual int, adaptive bool, shortLabel, detail string) {
	switch a.settings.Preset {
	case qualityTurbo60:
		return 60, 1920, 76, false, tr("流畅 60FPS"), tr("60 FPS · 1920px · Q76（低延迟高频交互）")
	case qualityHD60:
		return 60, 3840, 92, false, tr("高清"), tr("60 FPS · 4K Retina · HEVC 4:4:4 全彩")
	case qualityRetina:
		return 60, 5120, 96, false, tr("Retina 原画"), tr("60 FPS · 5K 原生像素 · HEVC 4:4:4 无损文字细节")
	case qualityDataSaver:
		return 15, 1280, 52, false, tr("省流模式"), tr("15 FPS · 1280px · Q52（移动热点极省流量）")
	case qualityCustom:
		return a.settings.CustomFPS, a.settings.CustomMaxWidth, a.settings.CustomQuality, false,
			fmt.Sprintf(tr("自定义 %dFPS"), a.settings.CustomFPS),
			fmt.Sprintf(tr("%d FPS · %dpx · Q%d（手动指定参数）"), a.settings.CustomFPS, a.settings.CustomMaxWidth, a.settings.CustomQuality)
	default:
		if a.isDesktopClient() {
			// On LAN / low-latency links (<= 55ms), disable host-side AdaptiveABR and lock full native 5K Q96
			// resolution so keyframe/scroll bursts never false-downgrade the remote host to 1440px/2048px.
			if a.rttMs <= 55 {
				return 60, 5120, 96, false, tr("自动"), tr("按网络自动调整（局域网下为 Retina 原画 + 4:4:4 全彩）")
			}
			return 60, 3840, 90, true, tr("自动"), tr("按网络自动调整（局域网下为 Retina 原画 + 4:4:4 全彩）")
		}
		return 60, 2880, 84, true, tr("自动"), tr("按网络自动调整（局域网下为 Retina 原始分辨率）")
	}
}

func (a *App) SetPreset(p qualityPreset) {
	a.settings.Preset = p
	a.saveSettings()
	a.pushStreamSettings()
}

func (a *App) SetForceTCP(force bool) {
	a.settings.ForceTCP = force
	a.saveSettings()
	if a.conn != nil {
		a.conn.SetForceTCP(force)
		a.pushStreamSettings()
	}
}

func (a *App) OpenPreferences() {
	if a.mode == modeWindowStream {
		a.leaveStreamToBrowser()
	}
	a.page = navPreferences
}

func (a *App) OpenConnectModal() {
	if a.mode == modeWindowStream {
		a.leaveStreamToBrowser()
	}
	if a.desktop {
		a.addOpen = true
		return
	}
	a.page = navDevices
}

func (a *App) RefreshCurrentHost() {
	if a.conn != nil {
		_ = a.conn.RefreshState()
	}
}

func (a *App) PushClipboardToRemote() {
	if a.conn == nil || !a.hasSvc {
		return
	}
	if clip := a.services.ReadClipboard(); clip != "" {
		_ = a.conn.SyncClipboard(clip)
	}
}

func (a *App) ResizeRemoteWindowTo(windowID uint32, w, h float64) {
	if a.conn == nil {
		return
	}
	_ = a.conn.ResizeWindow(windowID, w, h)
	go func() {
		time.Sleep(80 * time.Millisecond)
		a.pushStreamSettings()
	}()
}

func (a *App) SendRemoteShortcut(windowID uint32, key string, mods ...string) {
	if a.conn == nil || a.settings.ViewOnly {
		return
	}
	_ = a.conn.SendInput(protocol.InputEvent{
		WindowID:  windowID,
		Kind:      protocol.InputKeyShortcut,
		Key:       key,
		Modifiers: mods,
	})
}

// requestInputFocus bumps kbdFocusSeq so MyGo creates a fresh TextInputClient serial and immediately raises the iOS keyboard.
func (a *App) requestInputFocus(target string) {
	a.kbdFocusSeq++
	a.kbdFocusTarget = target
}

// dismissKeyboard moves focus to a non-editable sink so SurfaceWindow resigns first responder and slides the iOS keyboard down.
func (a *App) dismissKeyboard() {
	a.kbdFocusTarget = "__blur__"
}

func (a *App) inputKey(base string) string {
	if a.kbdFocusSeq == 0 {
		return base
	}
	return fmt.Sprintf("%s-%d", base, a.kbdFocusSeq)
}

func (a *App) consumeInputFocus(target string, el ui.Element) {
	if a.kbdFocusTarget == target {
		el.Focus()
		a.kbdFocusTarget = ""
	}
}

func (a *App) toggleStreamKeyboard(winW, winH, bottomSafe float32) {
	kbdOpen := bottomSafe > 100
	isPortrait := winH >= winW
	useHandheldSplit := isPortrait && a.settings.PortraitMode == ConvertHandheldSplit
	if useHandheldSplit {
		if kbdOpen {
			a.dismissKeyboard()
		} else {
			a.requestInputFocus("hc-ime")
		}
		return
	}
	if !a.showTouchDock {
		a.showTouchDock = true
		a.requestInputFocus("cfd-ime")
	} else if !kbdOpen {
		a.requestInputFocus("cfd-ime")
	} else {
		a.showTouchDock = false
		a.dismissKeyboard()
	}
}

func (a *App) AttachWindow(win *mygo.Window) {
	a.win = win
	if !a.viewer {
		updateBusy = a.remoteBusy
	}
	win.OnClosed(func() {
		a.cleanup()
		if a.viewer {
			mygo.App.Quit()
		}
	})
	a.discovered = a.scanner.List()
	a.refreshPermissionsUI()

	if runtime.GOOS != "ios" && runtime.GOOS != "android" && a.endpointInput != "" && a.conn == nil && !a.connecting {
		a.connectToEndpoint(a.endpointInput)
	}

	go func() {
		scanChanges, scanUnsub := a.scanner.Subscribe()
		defer scanUnsub()
		discTick := time.NewTicker(2 * time.Second)
		defer discTick.Stop()
		secTick := time.NewTicker(time.Second)
		defer secTick.Stop()
		var permCh <-chan time.Time
		if runtime.GOOS == "darwin" {
			permTick := time.NewTicker(800 * time.Millisecond)
			defer permTick.Stop()
			permCh = permTick.C
		}
		syncDiscovered := func() {
			list := a.scanner.List()
			a.runUI(func() {
				a.discovered = list
			})
		}
		for {
			select {
			case <-a.scanCtx.Done():
				return
			case <-secTick.C:
				// The pairing code's countdown on 本机被控 ticks once a second.
				if a.hostPageVisible.Load() {
					a.runUI(func() {})
				}
			case <-scanChanges:
				syncDiscovered()
			case <-discTick.C:
				syncDiscovered()
			case <-permCh:
				a.runUI(func() {
					a.refreshPermissionsUI()
				})
			}
		}
	}()
}

func (a *App) cleanup() {
	a.hostKeep = false
	a.OnAppSuspendOrExit()
	a.scanStop()
	a.stopAllPeeks()
	a.stopAllForwards()
	a.disconnectRemote()
	a.stopEmbeddedHost()
	for _, t := range a.sshTerms {
		a.closeSSHTerm(t)
	}
}

// OnAppSuspendOrExit immediately restores any mobile-resized Mac desktop windows when the iPhone app
// enters background (Home swipe / screen lock) or when AnyRemote quits.
func (a *App) OnAppSuspendOrExit() {
	if a.portraitReflowActive || a.mode == modeWindowStream {
		if runtime.GOOS == "ios" || runtime.GOOS == "android" {
			a.leaveStreamToBrowser()
		} else {
			a.disablePortraitReflowAndRestore()
		}
	}
	if a.conn != nil && a.snapshot.Host.ResizedWindows > 0 {
		_ = a.conn.RestoreWindows(0)
	}
}

// RestoreAllRemoteWindows triggers a 1-tap restore of all resized windows on both remote and local hosts.
func (a *App) RestoreAllRemoteWindows() {
	a.disablePortraitReflowAndRestore()
	if a.conn != nil {
		_ = a.conn.RestoreWindows(0)
		_ = a.conn.RefreshState()
	}
	if a.localHost != nil {
		a.localHost.RestoreWindows(0)
	}
}

func (a *App) hasAnyShrunkRemoteWindows() bool {
	if a.portraitReflowActive || a.snapshot.Host.ResizedWindows > 0 {
		return true
	}
	for _, app := range a.snapshot.Apps {
		for _, w := range app.Windows {
			if w.BundleID == "dev.anyremote.app" || strings.EqualFold(w.AppName, "AnyRemote") {
				continue
			}
			if w.OriginalBounds != nil || (w.Bounds.Width >= 460 && w.Bounds.Width <= 540 && w.Bounds.Height >= 760 && w.Bounds.Height <= 880) {
				return true
			}
		}
	}
	return false
}

func (a *App) isControllingLocalMac() bool {
	if runtime.GOOS != "darwin" || a.simulateMobile || a.conn == nil {
		return false
	}
	ep := a.conn.Endpoint()
	if strings.HasPrefix(ep, "127.0.0.1:") || strings.HasPrefix(ep, "localhost:") {
		return true
	}
	if a.localHost != nil && a.snapshot.Host.HostID == a.localHost.HostInfo().HostID {
		return true
	}
	return false
}

func (a *App) refreshPermissionsUI() {
	var hostPermFn func() (bool, bool)
	if a.localHost != nil {
		hostPermFn = func() (bool, bool) {
			p := a.localHost.Permissions()
			return p.ScreenRecording, p.Accessibility
		}
	}
	scrOK, accOK := checkLocalMacPermissions(hostPermFn)
	prevScr := a.permScreenOK
	prevAcc := a.permAccessOK
	a.permScreenOK = scrOK
	a.permAccessOK = accOK

	if !prevAcc && accOK {
		a.errorBanner = ""
	}
	if scrOK && !prevScr && a.streamPermBlocked && a.activeWindow != nil && a.conn != nil {
		a.streamPermBlocked = false
		a.awaitingScreenGrant = false
		a.errorBanner = ""
		fps, maxW, qual, adaptive, _, _ := a.presetParams()
		_ = a.conn.StartWindowStreamEx(a.activeWindow.WindowID, fps, maxW, qual, a.effectiveShowCursor(), adaptive)
	}
}

func (a *App) effectiveShowCursor() bool {
	return a.settings.ShowRemoteCursor || a.settings.TrackpadMode || a.settings.ViewOnly
}

func (a *App) startEmbeddedHost() {
	if a.localHost != nil {
		return
	}
	srv, err := host.NewServer(host.Config{
		Port:       protocol.DefaultPort,
		ConfigDir:  a.configDir, // the app's own identity: client and host are one device
		ICEServers: protocol.DefaultSTUN(),
		Advertise:  true,
	})
	if err != nil {
		a.localHostErr = err.Error()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := srv.Start(ctx); err != nil {
		cancel()
		a.localHostErr = fmt.Sprintf(tr("端口 %d 已被占用"), protocol.DefaultPort)
		return
	}
	// Devices on this computer's AnyRemote account, or on its Tailscale account: no pairing code, no asking.
	srv.SetAccess(!a.settings.AccountControlOff, false)
	srv.SetAccountOnly(true)
	srv.SetClipboardSharing(!a.settings.ClipboardShareOff)
	srv.OnDeviceConnected(a.noteDeviceConnected)
	a.localHost = srv
	a.localHostCtx = ctx
	a.localHostCancel = cancel
	a.localHostOn = true
	a.localHostErr = ""
}

func (a *App) stopEmbeddedHost() {
	if a.localHostCancel != nil {
		a.localHostCancel()
		a.localHostCancel = nil
	}
	if a.localHost != nil {
		_ = a.localHost.Shutdown()
		a.localHost = nil
	}
	a.localHostOn = false
}

func (a *App) appIcon(appPath string) *ui.Bitmap {
	if appPath == "" {
		return nil
	}
	if bmp, ok := a.iconCache[appPath]; ok {
		return bmp
	}
	if a.win == nil || a.iconLoading[appPath] {
		return nil
	}
	a.iconLoading[appPath] = true
	go func(p string) {
		var bmp *ui.Bitmap
		if raw, err := mygo.Shell.FileIcon(p, 128); err == nil && len(raw) > 0 {
			bmp, _ = ui.DecodeBitmap(raw)
		}
		a.runUI(func() {
			a.iconCache[p] = bmp
		})
	}(appPath)
	return nil
}

func (a *App) totalOpenWindows() int {
	n := 0
	for _, app := range a.snapshot.Apps {
		n += len(app.Windows)
	}
	return n
}

// MARK: - Pure Mobile-First Root Shell (iOS Top Bar + Content + Bottom 4-Tab Bar)

func (a *App) View(c *ui.Context) {
	for {
		select {
		case fn := <-a.pendingUI:
			if fn != nil {
				fn()
			}
		default:
			goto drained
		}
	}
drained:
	a.viewerFrame()
	a.syncAudio()

	t := appleMobileTheme(c.Theme())
	c.SetTheme(t)
	a.hostPageVisible.Store(a.page == navHostSharing && a.mode != modeWindowStream)
	if !a.hasSvc {
		a.services = c.Services()
		a.hasSvc = true
	}

	// While a window is open on the desktop its keys go to it (desktop_stream.go): ⌘K and the like
	// mean something there, so only ⌘, stays the app's.
	if !(a.desktop && a.mode == modeWindowStream) {
		c.OnShortcut(ui.Cmd, ui.KeyK, func() {
			a.OpenConnectModal()
		})
		c.OnShortcut(ui.Cmd, ui.KeyBackslash, func() {
			a.sideHidden = !a.sideHidden
		})
		c.OnShortcut(ui.Cmd|ui.Shift, ui.KeyM, func() {
			a.CycleMobilePreview()
		})
	}
	c.OnShortcut(ui.Cmd, ui.KeyComma, func() {
		a.OpenPreferences()
	})

	a.reapPeeks()

	winW, winH := c.Size()
	_, rightSafe, bottomSafe, leftSafe := c.SafeArea()
	kbdOpen := bottomSafe > 100
	bar := c.TitleBar()
	// On a desktop window with the sidebar material, the sidebar is left clear for it to show.
	clear := c.Vibrancy() && a.desktopLayout(winW)
	if clear {
		c.Root().Background(ui.Transparent)
	} else {
		c.Root().Background(t.Background)
	}

	leftPad := max(float32(14), leftSafe+12)
	if bar.Left > 0 {
		leftPad = bar.Left + 10
	}
	rightInset := max(bar.Right, rightSafe)

	rootBg := t.Background
	if clear {
		rootBg = ui.Transparent
	}
	ui.Column(c).Fill().Background(rootBg).Children(func() {
		blurSink := ui.Box(c.Key("__blur_sink__")).Absolute().Left(0).Top(0).Size(0, 0).Focusable().FocusRing(false)
		if a.kbdFocusTarget == "__blur__" {
			blurSink.Focus()
			a.kbdFocusTarget = ""
		}

		desk := a.desktopLayout(winW)
		a.desktop = desk // a window open shows beside the sidebar too (desktop_stream.go)
		macStyle = a.desktop
		if a.desktop {
			a.renderDesktopShell(c, winW, winH, rightInset, bottomSafe)
			return
		}

		// The phone's windows page has a large title of its own instead of the bar.
		if a.mode == modeWindowStream || a.page != navWindows {
			a.renderMobileTopBar(c, winW, winH, leftPad, rightInset, bottomSafe)
			ui.Divider(c)
		}
		a.renderBanners(c)

		if a.mode == modeWindowStream {
			a.renderStreamStudio(c, winW, winH, bottomSafe)
			if a.activeWindow != nil {
				a.renderMobileStreamSheet(c, *a.activeWindow)
			}
			return
		}

		// Pages scroll under the floating glass tab bar; a terminal, with its own bottom bar, ends above it.
		ownsBottom := a.page == navTerminals
		reserve := float32(0)
		if ownsBottom && !kbdOpen {
			reserve = a.tabBarReserve(bottomSafe) - bottomSafe
		}
		ui.Box(c).Grow(1).Basis(0).FillWidth().Children(func() {
			ui.Column(c).Fill().Padding(0, 0, reserve, 0).Children(func() {
				a.renderPage(c)
			})
			if !kbdOpen {
				a.renderGlassTabBar(c, bottomSafe)
			}
		})
		if a.pendingToast != "" {
			c.Toast(a.pendingToast)
			a.pendingToast = ""
		}
	})
}

// renderBanners shows the unlock, error and new-popup strips under the top bar.
func (a *App) renderBanners(c *ui.Context) {
	t := c.Theme()
	a.renderHostPermAlert(c)
	a.renderTopUnlockBanners(c)

	if a.errorBanner != "" {
		ui.Row(c).FillWidth().Padding(8, 14).Gap(8).AlignItems(ui.Center).
			Background(t.Surface).Children(func() {
			ui.Text(c, a.errorBanner).FontSize(12).TextColor(t.Danger).Grow(1)
			if toolbarIconButton(c.Key("close-err"), "xmark", svgClose, tr("关闭"), false).Clicked() {
				a.errorBanner = ""
			}
		})
		ui.Divider(c)
	}

	if a.popupCandidate != nil {
		pop := *a.popupCandidate
		ui.Row(c).FillWidth().Padding(8, 14).Gap(8).AlignItems(ui.Center).
			Background(t.Surface).Children(func() {
			sf(c, "macwindow.on.rectangle", svgWindow, 14).Color(t.Accent)
			ui.Textf(c, tr("新弹窗：%s"), pop.Title).FontSize(12).Grow(1).SingleLine()
			if ui.PrimaryButton(c, tr("切换")).Clicked() {
				a.popupCandidate = nil
				a.openWindowStream(pop, false)
			}
			if toolbarIconButton(c.Key("close-pop"), "xmark", svgClose, tr("忽略"), false).Clicked() {
				a.popupCandidate = nil
			}
		})
		ui.Divider(c)
	}

}

// renderPage renders the current page's content.
func (a *App) renderPage(c *ui.Context) {
	if a.desktop {
		switch {
		case a.page == navSSH:
			a.renderSSHPage(c)
			return
		case a.page == navSSHCreds:
			a.renderSSHCredsPage(c)
			return
		case a.onComputerPage() && a.conn == nil && !a.reconnecting && a.connecting:
			a.renderMacConnecting(c)
			return
		case a.page == navDevices,
			a.onComputerPage() && a.conn == nil && !a.reconnecting:
			a.renderMacAllDevices(c)
			return
		case a.page == navChat:
			a.renderMacChat(c)
			return
		case a.page == navPorts:
			a.renderMacPorts(c)
			return
		}
	}
	switch a.page {
	case navDevices:
		a.renderMobileDevicesPage(c)
	case navHostSharing:
		a.renderHostSharingPage(c)
	case navTerminals:
		a.renderTerminalView(c)
	case navPreferences:
		a.renderPreferencesPage(c)
	case navAccount:
		a.renderAccountPage(c)
	default:
		a.renderMobileWindowsHome(c)
	}
}

func (a *App) renderMobileTopBar(c *ui.Context, winW, winH, leftPad, rightInset, bottomSafe float32) {
	t := c.Theme()
	kbdOpen := bottomSafe > 100
	barH := float32(TitleBarHeight)
	if a.desktop {
		barH = desktopBarH // level with the traffic lights in the sidebar
	} else if winW > winH && winH < 480 {
		barH = 40
	}

	ui.Row(c).Height(barH).Shrink(0).FillWidth().
		Padding(0, rightInset+12, 0, leftPad).Gap(6).AlignItems(ui.Center).
		DragWindow().Children(func() {

		// Active Remote Window Session Top Bar
		if a.mode == modeWindowStream && a.activeWindow != nil && (a.conn != nil || a.reconnecting) {
			winInfo := *a.activeWindow
			backLbl := tr("返回")
			if a.portraitReflowActive || a.snapshot.Host.ResizedWindows > 0 {
				backLbl = tr("返回并还原")
			}
			if toolbarBackButton(c, backLbl) {
				wasReflow := a.portraitReflowActive || a.snapshot.Host.ResizedWindows > 0
				a.leaveStreamToBrowser()
				if wasReflow {
					c.Toast(tr("已自动还原电脑窗口尺寸"))
				}
			}

			ui.Row(c).Gap(5).AlignItems(ui.Center).Grow(1).Basis(0).MinWidth(0).Clip().Children(func() {
				ui.Text(c, winInfo.AppName).FontSize(13.5).Bold().Shrink(1).MinWidth(0).SingleLine()
				if a.settings.ViewOnly {
					ui.Box(c).Padding(2, 5).Radius(4).Shrink(0).Background(t.Warning.Alpha(0.16)).Children(func() {
						ui.Text(c, tr("仅观看")).FontSize(10).Bold().TextColor(t.Warning).SingleLine()
					})
				}
			})

			if !a.settings.ViewOnly {
				if toolbarIconButton(c.Key("tb-mkbd"), "keyboard", svgKeyboard, tr("弹起/收起手机键盘"), kbdOpen || a.showTouchDock).Clicked() {
					a.toggleStreamKeyboard(winW, winH, bottomSafe)
				}
			}

			protoTag := "TCP"
			if a.rtcConnected && !a.settings.ForceTCP {
				protoTag = "P2P"
			}
			if a.conn != nil && a.conn.Route() == "tailnet" {
				protoTag = "Tailscale"
			}
			toolbarMenuButton(c.Key("tb-mnet"), "wifi", svgNetwork, fmt.Sprintf("%s %dms", protoTag, a.rttMs), false, func(m *ui.Menu) {
				a.buildNetworkMenu(m)
			})

			if toolbarIconButton(c.Key("tb-msheet"), "slider.horizontal.3", svgSliders, tr("控制面板"), a.mobileSheetOpen).Clicked() {
				a.mobileSheetOpen = !a.mobileSheetOpen
			}
			return
		}

		// Standard Mobile Top Bar: Connected Host Pill on Left + Contextual Action on Right
		switch a.page {
		case navTerminals:
			ui.Text(c, tr("持久终端")).FontSize(16).Bold()
			ui.Spacer(c)
			if a.conn != nil {
				if toolbarIconButton(c.Key("m-term-kbd"), "keyboard", svgKeyboard, tr("弹起/收起键盘"), kbdOpen).Clicked() {
					if kbdOpen {
						a.dismissKeyboard()
					} else {
						a.requestInputFocus("mterm")
					}
				}
				ui.PopoverMenuButton(c.Key("m-newterm"), tr("新建"), func(m *ui.Menu) {
					if m.Item(tr("系统默认 Shell")).Chosen() {
						a.createAndOpenTerm("shell", tr("终端"))
					}
					for _, app := range a.snapshot.Apps {
						if !app.InstalledCLI || app.Category == protocol.CategoryTerminal {
							continue
						}
						app := app
						if m.Item(app.Name + " CLI").Chosen() {
							a.createAndOpenTerm(app.ID, app.Name)
						}
					}
				})
			}

		case navDevices:
			if a.conn != nil && !a.desktop {
				if toolbarBackIcon(c) {
					a.page = navWindows
				}
			}
			ui.Text(c, tr("电脑")).FontSize(15).Bold()
			ui.Spacer(c)
			if !a.desktop && toolbarIconButton(c.Key("m-prefs-dev"), "gearshape", svgGear, tr("偏好设置"), false).Clicked() {
				a.page = navPreferences
			}

		case navHostSharing:
			if !a.desktop && toolbarBackIcon(c) {
				a.page = navDevices
			}
			ui.Text(c, tr("本机被控")).FontSize(15).Bold()
			ui.Spacer(c)

		case navPreferences:
			if !a.desktop && toolbarBackIcon(c) {
				a.page = navDevices
			}
			ui.Text(c, tr("偏好设置")).FontSize(15).Bold()
			ui.Spacer(c)

		case navAccount:
			if !a.desktop && toolbarBackIcon(c) {
				a.page = navPreferences
			}
			ui.Text(c, tr("账号")).FontSize(15).Bold()
			ui.Spacer(c)

		default:
			// Tappable Host Switcher Pill at top-left!
			hostName := tr("点击连接电脑")
			dotCol := t.TextMuted
			if a.conn != nil {
				dotCol = t.Success
				if a.isControllingLocalMac() {
					hostName = tr("此 Mac")
				} else if a.snapshot.Host.Hostname != "" {
					hostName = a.snapshot.Host.Hostname
				} else {
					hostName = a.conn.Endpoint()
				}
			} else if a.reconnecting {
				dotCol = t.Warning
				hostName = tr("重连中…")
			}

			if a.desktop {
				// The sidebar shows the computer; the bar names the page.
				title := map[navPage]string{navWindows: tr("窗口")}[a.page] // the new conversation needs no title
				ui.Text(c, title).FontSize(15).Bold()
				hostName = ""
			}
			hostBtn := ui.ButtonBase(c.Key("top-host-pill")).Height(30).Padding(0, 10).Radius(15).
				Background(t.Surface).Border(1, t.Border).AlignItems(ui.Center)
			if a.desktop {
				hostBtn.Hidden(true)
			}
			hostBtn.Children(func() {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					statusDot(c, dotCol)
					ui.Text(c, hostName).FontSize(13).Bold().SingleLine()
					sf(c, "chevron.down", svgChevronDown, 9.5).Color(t.TextMuted)
				})
			})
			if hostBtn.Clicked() {
				a.page = navDevices
			}

			ui.Spacer(c)

			if a.localHost != nil && !a.desktop {
				if toolbarIconButton(c.Key("m-host-page"), "iphone.and.arrow.forward", svgPhone, tr("让手机连到这台电脑"), false).Clicked() {
					a.page = navHostSharing
				}
			}
			if a.conn != nil && (!a.desktop || a.page == navWindows) {
				if toolbarIconButton(c.Key("m-ref"), "arrow.clockwise", svgRefresh, tr("刷新"), false).Clicked() {
					_ = a.conn.RefreshState()
				}
			}
			if !a.desktop && toolbarIconButton(c.Key("m-prefs"), "gearshape", svgGear, tr("偏好设置"), false).Clicked() {
				a.page = navPreferences
			}
		}
	})
}

// MARK: - Mobile Windows Home (iOS App Cards with Dual [掌机触控] + [竖屏满屏] Entry!)

type appWinItem struct {
	app  protocol.AppEntry
	win  *protocol.WindowInfo
	idle bool
}

func (a *App) renderMobileWindowsHome(c *ui.Context) {
	t := c.Theme()
	if a.desktop {
		a.maybeRequestThumbnails()
	}
	list := ui.Scroll(c).Grow(1).Basis(0).FillWidth()
	if !a.desktop && a.conn != nil {
		if list.PullToRefresh(&a.winRefresh) {
			_ = a.conn.RefreshState()
			a.winRefreshAt = time.Now()
		}
		if a.winRefresh.Refreshing && time.Since(a.winRefreshAt) > 700*time.Millisecond {
			a.winRefresh.Refreshing = false
		} else if a.winRefresh.Refreshing {
			c.AnimationFrame()
		}
	}
	list.Children(func() {
		ui.Column(c).FillWidth().Padding(14, 16, 28, 16).Gap(16).Children(func() {
			if !a.desktop {
				a.renderWindowsLargeTitle(c)
			}

			if a.conn == nil {
				// No computer picked: the computers, one click from their windows.
				if a.connecting {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Spinner(c).Size(14, 14)
						ui.Text(c, tr("正在连接…")).FontSize(13).TextColor(t.TextMuted)
					})
				}
				a.renderComputersSection(c)
				return
			}

			// Search: always on desktop; on a phone only once the list is long or a search is on.
			// (On desktop it sits in the toolbar.)
			if !a.desktop && (a.totalOpenWindows() > 8 || a.searchQuery != "") {
				ui.SearchField(c, &a.searchQuery).Placeholder(tr("搜索电脑上的应用或窗口…")).FillWidth()
			}

			// 1-Tap Restore All Resized Windows Banner (whenever any Mac window is in mobile portrait dimensions)
			if a.desktop && a.hasAnyShrunkRemoteWindows() {
				a.renderMacRestoreBanner(c)
			} else if a.hasAnyShrunkRemoteWindows() {
				ui.Row(c.Key("winhome-restore-all")).FillWidth().Padding(11, 14).Gap(10).Radius(12).AlignItems(ui.Center).
					Background(t.Accent.Alpha(0.12)).Border(1, t.Accent.Alpha(0.38)).Children(func() {
					sf(c, "arrow.up.left.and.arrow.down.right", svgFit, 16).Color(t.Accent)
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Text(c, tr("检测到电脑窗口处于手机竖屏尺寸")).FontSize(13).Bold().SingleLine()
						ui.Text(c, tr("一键恢复为电脑端原始宽屏窗口大小")).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
					})
					if ui.PrimaryButton(c.Key("btn-restore-all-wins"), tr("一键还原")).Shrink(0).Clicked() {
						a.RestoreAllRemoteWindows()
						c.Toast(tr("已还原全部电脑窗口尺寸"))
					}
				})
			}

			// Remote Mac Screen Lock Prompt / One-Tap & Auto Unlock Card
			if a.snapshot.Host.ScreenLocked {
				a.renderRemoteLockCard(c, "winhome-ulk")
			}

			// Permission Prompt Card (only if local Mac needs Screen Recording)
			if runtime.GOOS == "darwin" && a.isControllingLocalMac() && (!a.permScreenOK || !a.permAccessOK) {
				groupedCard(c, func() {
					if !a.permScreenOK {
						a.renderPermStatusRow(c, screenRecordingTitle(), tr("点下方窗口将直接弹系统授权框"), a.permScreenOK, permissionflow.ScreenRecording, true)
					}
					if !a.permScreenOK && !a.permAccessOK {
						ui.Divider(c)
					}
					if !a.permAccessOK {
						a.renderPermStatusRow(c, accessibilityTitle(), tr("开启后允许触控点击与打字"), a.permAccessOK, permissionflow.Accessibility, false)
					}
				})
			}

			q := strings.ToLower(strings.TrimSpace(a.searchQuery))

			// Collect Priority AI Apps + Other Open Windows
			var featured []appWinItem
			var others []appWinItem
			for _, app := range a.snapshot.Apps {
				if app.Category == protocol.CategoryAICoding {
					if q != "" && !appMatchesQuery(app, q) {
						continue
					}
					if len(app.Windows) == 0 {
						featured = append(featured, appWinItem{app: app, idle: true})
						continue
					}
					for _, w := range app.Windows {
						if q != "" && !windowMatchesQuery(app, w, q) {
							continue
						}
						cp := w
						featured = append(featured, appWinItem{app: app, win: &cp})
					}
				} else if app.Category == protocol.CategoryGeneral {
					for _, w := range app.Windows {
						if q != "" && !windowMatchesQuery(app, w, q) {
							continue
						}
						cp := w
						others = append(others, appWinItem{app: app, win: &cp})
					}
				}
			}

			// Apps the computer doesn't have aren't worth a row.
			var kept []appWinItem
			for _, it := range featured {
				if !it.idle || it.app.InstalledGUI || it.app.InstalledCLI {
					kept = append(kept, it)
				}
			}

			if a.desktop {
				// A section per computer, with the apps on the page; the rest under 其他窗口.
				a.renderDesktopWindowsHome(c, q)
				return
			}
			a.renderWindowSection(c, tr("AI 编程"), kept)
			a.renderWindowSection(c, tr("其他窗口"), others)
			if len(kept) == 0 && len(others) == 0 {
				msg := tr("电脑上没有打开的窗口")
				if q != "" {
					msg = tr("没有匹配的应用或窗口")
				}
				ui.Text(c, msg).FontSize(13).TextColor(t.TextMuted).Padding(8, 16)
			}
		})
	})
}

// hostDisplayName names the computer this app is connected to, for the top of the windows page.
func (a *App) hostDisplayName() string {
	switch {
	case a.conn == nil:
		return tr("未连接电脑")
	case a.isControllingLocalMac():
		return tr("此 Mac")
	case a.snapshot.Host.Hostname != "":
		return a.snapshot.Host.Hostname
	}
	return a.conn.Endpoint()
}

// renderWindowsLargeTitle is the phone windows page's iOS-style large title: the page name, then the
// computer and its state, which taps through to the computers page to switch.
func (a *App) renderWindowsLargeTitle(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(6).Padding(4, 4, 0, 4).Children(func() {
		ui.Text(c, tr("窗口")).FontSize(32).Bold()
		state, dot := tr("未连接"), t.TextMuted
		switch {
		case a.conn != nil:
			state, dot = tr("已连接"), t.Success
		case a.reconnecting:
			state, dot = tr("重连中…"), t.Warning
		case a.connecting:
			state, dot = tr("连接中…"), t.Warning
		}
		ui.Row(c).FillWidth().Children(func() {
			host := ui.ButtonBase(c.Key("win-host")).AlignItems(ui.Center).Shrink(1).MinWidth(0).Label(tr("切换电脑"))
			host.Children(func() {
				ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
					sf(c, "laptopcomputer", svgLaptop, 15).Color(t.Accent)
					ui.Text(c, a.hostDisplayName()).FontSize(14).Bold().SingleLine().Shrink(1).MinWidth(0)
					ui.Text(c, "·").FontSize(14).TextColor(t.TextMuted)
					statusDot(c, dot)
					ui.Text(c, state).FontSize(14).TextColor(t.TextMuted).SingleLine()
					sf(c, "chevron.down", svgChevronDown, 9.5).Color(t.TextMuted)
				})
			})
			if host.Clicked() {
				a.page = navDevices
			}
			ui.Spacer(c)
		})
	})
}

// renderWindowSection is one grouped list of window rows on the phone.
func (a *App) renderWindowSection(c *ui.Context, title string, items []appWinItem) {
	if len(items) == 0 {
		return
	}
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		sectionHeader(c, title, "")
		groupedCard(c, func() {
			for i, it := range items {
				if i > 0 {
					ui.Divider(c).Margin(0, 0, 0, 70)
				}
				a.renderWindowRow(c, it)
			}
		})
	})
}

// renderWindowRow is one window (or a not-yet-open AI app) as a list row: the app's name, the window's
// title beneath, and a tap opens it in the way the phone last showed a window.
func (a *App) renderWindowRow(c *ui.Context, item appWinItem) {
	t := c.Theme()
	key := "wrow-idle-" + item.app.ID
	if item.win != nil {
		key = fmt.Sprintf("wrow-%d", item.win.WindowID)
	}
	row := ui.ButtonBase(c.Key(key)).FillWidth().Padding(12, 16).Gap(14).AlignItems(ui.Center)
	if row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	sub := ""
	if item.idle {
		sub = tr("点按进入 CLI 终端")
		if item.app.InstalledGUI {
			sub = tr("未打开 · 点按在电脑上启动")
		}
		row.ContextMenu(func(m *ui.Menu) {
			if item.app.InstalledGUI && m.Item(tr("在电脑上启动")).Chosen() && a.conn != nil {
				_ = a.conn.LaunchApp(item.app.ID, "")
			}
			if item.app.InstalledCLI && m.Item(tr("进入 CLI 终端")).Chosen() {
				a.createAndOpenTerm(item.app.ID, item.app.Name)
			}
		})
	} else {
		win := *item.win
		sub = win.Title
		if sub == item.app.Name {
			sub = ""
		}
		if sub == "" && len(item.app.Windows) > 1 {
			// Untitled (the host may lack Screen Recording): number them so they can be told apart.
			for i, w := range item.app.Windows {
				if w.WindowID == win.WindowID {
					sub = fmt.Sprintf(tr("窗口 %d"), i+1)
				}
			}
		}
		tag := ""
		if win.Minimized {
			tag = tr("已最小化")
		} else if win.Focused {
			tag = tr("前台")
		}
		switch {
		case tag == "":
		case sub == "":
			sub = tag
		case win.Minimized:
			sub = tag + " · " + sub
		default:
			sub += " · " + tag
		}
		row.ContextMenu(func(m *ui.Menu) {
			a.buildWindowActionMenu(m, item.app, win)
		})
	}
	row.Children(func() {
		a.renderAppIcon(c, item.app, 40)
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			ui.Text(c, item.app.Name).FontSize(16).Bold().SingleLine()
			if sub != "" {
				ui.Text(c, sub).FontSize(13).TextColor(t.TextMuted).SingleLine()
			}
		})
		sf(c, "chevron.right", svgChevronRight, 13).Color(t.TextMuted)
	})
	if !row.Clicked() {
		return
	}
	switch {
	case item.win != nil:
		a.openWindowStreamWithMode(*item.win, a.settings.PortraitMode)
	case item.app.InstalledGUI && a.conn != nil:
		_ = a.conn.LaunchApp(item.app.ID, "")
		c.Toast(tr("正在电脑上启动 ") + item.app.Name)
	case item.app.InstalledCLI:
		a.createAndOpenTerm(item.app.ID, item.app.Name)
	}
}

func (a *App) renderAppIcon(c *ui.Context, app protocol.AppEntry, size float32) {
	if bmp := a.appIcon(app.AppPath); bmp != nil {
		ui.Image(c, bmp).Size(size, size).Shrink(0)
		return
	}
	bg, fg, mono := neutralAppMonogram(app.Name)
	ui.Box(c).Size(size, size).Radius(size * 0.25).Shrink(0).Center().
		Background(bg).Children(func() {
		ui.Text(c, mono).FontSize(size * 0.41).Bold().TextColor(fg)
	})
}

// MARK: - Mobile Stream Studio: 4 Dedicated Landscape-to-Portrait Engines!

func (a *App) renderStreamStudio(c *ui.Context, winW, winH, bottomSafe float32) {
	t := c.Theme()
	if (a.conn == nil && !a.reconnecting) || a.activeWindow == nil {
		a.mode = modeBrowser
		return
	}
	winInfo := *a.activeWindow
	isPortrait := winH >= winW
	pmode := a.settings.PortraitMode
	useHandheldSplit := isPortrait && pmode == ConvertHandheldSplit

	ui.Column(c).Grow(1).Basis(0).FillWidth().Children(func() {

		// Always-visible 1-Tap Full-Width Landscape-to-Portrait Mode Switcher Bar (when phone is in Portrait)!
		if isPortrait {
			ui.Row(c).FillWidth().Padding(6, 12).Background(t.Surface).Shrink(0).Children(func() {
				ui.Row(c.Key("top-pconv-seg")).FillWidth().Padding(3).Gap(3).Radius(10).
					Background(secondaryFill(t)).Children(func() {
					modes := []struct {
						lbl string
						m   PortraitConvertMode
					}{
						{tr("竖屏重排"), ConvertPortraitReflow},
						{tr("等高分栏"), ConvertColumnSlice},
						{tr("掌机半屏"), ConvertHandheldSplit},
						{tr("90°满屏"), ConvertRotate90},
					}
					for _, item := range modes {
						item := item
						active := pmode == item.m
						segBtn := ui.ButtonBase(c.Key("pseg-" + item.lbl)).Grow(1).Basis(0).Height(28).Radius(7.5).Center()
						if active {
							segBtn.Background(t.SurfaceHover).Border(1, t.Border)
						}
						segBtn.Children(func() {
							col := t.TextMuted
							if active {
								col = t.Text
							}
							ui.Text(c, item.lbl).FontSize(12).Bold().TextColor(col).SingleLine()
						})
						if segBtn.Clicked() {
							a.SetPortraitConvertMode(item.m)
						}
					}
				})
			})
			ui.Divider(c)
		}

		stage := ui.Box(c).FillWidth().Clip().Background(ui.Hex("#111113"))
		// Files dropped on the picture go to the computer and are pasted into this window.
		if files := stage.DroppedFiles(); len(files) > 0 && a.activeWindow != nil {
			a.sendFilesToWindow(c, files, a.activeWindow.WindowID)
		}
		kbdOpen := bottomSafe > 100
		if useHandheldSplit && !kbdOpen && a.streamBitmap != nil {
			// Exact edge-to-edge aspect height for desktop window: ZERO ugly top/bottom black bars!
			fw, fh := a.streamBitmap.Size()
			aspectH := winW * float32(fh) / float32(max(fw, 1))
			minH := float32(195)
			maxH := winH * 0.41
			if maxH < minH {
				maxH = minH
			}
			stage.Height(min(max(aspectH, minH), maxH)).Shrink(0)
		} else {
			stage.Grow(1).Basis(0)
		}

		stage.Children(func() {
			if a.streamBitmap == nil {
				if a.isControllingLocalMac() && a.streamPermBlocked {
					ui.Column(c).Fill().Center().Padding(20).Children(func() {
						ui.Column(c).FillWidth().Padding(20).Gap(12).Radius(14).Center().
							Background(t.Surface).Border(1, t.Border).Children(func() {
							sf(c, "exclamationmark.shield", svgShield, 26).Color(t.Warning)
							ui.Textf(c, tr("需要「%s」权限"), screenRecordingTitle()).FontSize(14.5).Bold()
							ui.Text(c, tr("请在系统设置中开启 AnyRemote 开关后点「重启进入」。")).
								FontSize(12.5).TextColor(t.TextMuted).TextAlign(ui.Center)
							ui.Row(c).Gap(8).Children(func() {
								if ui.Button(c, tr("系统设置…")).Clicked() {
									a.triggerPermissionGuide(permissionflow.ScreenRecording)
								}
								if ui.PrimaryButton(c, tr("重启进入")).Clicked() {
									a.relaunchSelf(winInfo.WindowID)
								}
							})
						})
					})
				} else if a.snapshot.Host.ScreenLocked {
					ui.Column(c).Fill().Center().Padding(20).Children(func() {
						ui.Column(c).FillWidth().MaxWidth(420).Children(func() {
							a.renderRemoteLockCard(c, "stream-ulk")
						})
					})
				} else {
					ui.Column(c).Fill().Center().Gap(10).Children(func() {
						ui.Spinner(c)
						ui.Text(c, tr("正在接收电脑窗口画面…")).FontSize(12.5).TextColor(ui.RGB(180, 180, 185))
					})
				}
			} else if isPortrait && pmode == ConvertColumnSlice {
				a.renderColumnSliceViewport(c, winInfo.WindowID)
			} else if isPortrait && pmode == ConvertRotate90 {
				a.renderRotated90Viewport(c, winInfo.WindowID)
			} else if useHandheldSplit || a.settings.TrackpadMode {
				a.renderTrackpadViewport(c, winInfo.WindowID)
			} else {
				a.renderDirectTouchMobileViewport(c, winInfo.WindowID)
			}

			// Optional Live Telemetry HUD
			if a.streamBitmap != nil && a.settings.ShowStatsHUD {
				ch := "TCP"
				if a.rtcConnected && !a.settings.ForceTCP {
					ch = "P2P"
				}
				ui.Row(c).Absolute().Left(10).Top(10).Padding(5, 9).Radius(6).Gap(8).AlignItems(ui.Center).
					Background(ui.RGBA(18, 18, 20, 0.84)).Border(1, ui.RGBA(255, 255, 255, 0.14)).Children(func() {
					statusDot(c, t.Success)
					ui.Textf(c, "%s · %d×%d · %dfps · %dms · %dKB/s",
						ch, a.lastFrameW, a.lastFrameH, a.lastFPS, a.rttMs, a.bitrateKBps).
						Font("monospace").FontSize(10.5).TextColor(ui.RGB(235, 235, 240)).SingleLine()
				})
			}

			if a.reconnecting {
				ui.Row(c).Absolute().Right(10).Top(10).Padding(6, 10).Radius(8).Gap(6).AlignItems(ui.Center).
					Background(t.Surface).Border(1, t.Border).Children(func() {
					ui.Spinner(c)
					ui.Text(c, tr("重连中…")).FontSize(11.5)
				})
			}
		})

		if useHandheldSplit {
			ui.Divider(c)
			a.renderHandheldConsole(c, winInfo, bottomSafe)
		} else {
			a.renderCompactFullScreenDock(c, winInfo, bottomSafe)
		}
	})
}

// renderColumnSliceViewport scales a wide landscape IDE/desktop window to 100% of the portrait screen height
// (zero black bars, huge crisp text!) and lets the user slice smoothly across [左栏 | 中栏 | 右栏] or drag to pan!
func (a *App) renderColumnSliceViewport(c *ui.Context, windowID uint32) {
	t := c.Theme()
	outer := ui.Box(c.Key("col-slice-canvas")).Fill().Clip().Background(ui.Hex("#111113"))
	b := outer.Bounds()
	fw, fh := a.streamBitmap.Size()

	drawnW := b.W
	drawnH := b.H
	maxPan := float32(0)
	if b.W > 0 && b.H > 0 && fw > 0 && fh > 0 {
		scale := b.H / float32(fh)
		drawnW = float32(fw) * scale
		drawnH = b.H
		if drawnW > b.W {
			maxPan = drawnW - b.W
		}
	}
	panAnim := outer.Animate("colpan", a.colPan, 180*time.Millisecond)
	offX := -panAnim * maxPan
	if drawnW < b.W {
		offX = (b.W - drawnW) * 0.5
	}

	outer.Children(func() {
		if drawnW > 0 && drawnH > 0 {
			ui.Image(c, a.streamBitmap).Fit(ui.FillBox).
				Absolute().Left(offX).Top(0).Size(drawnW, drawnH)
		}

		// Floating 3-Column Quick Switcher Pill at bottom-center (左栏 · 中栏 · 右栏) when window is wider than phone!
		if maxPan > 20 {
			ui.Row(c).Absolute().Left(max(8, (b.W-216)/2)).Bottom(12).Padding(3, 5).Radius(16).Gap(4).
				Background(ui.RGBA(20, 20, 24, 0.84)).Border(1, ui.RGBA(255, 255, 255, 0.18)).Children(func() {
				cols := []struct {
					lbl string
					pos float32
				}{
					{tr("◀ 左栏"), 0.0},
					{tr("中栏"), 0.5},
					{tr("右栏 ▶"), 1.0},
				}
				for _, col := range cols {
					col := col
					active := math.Abs(float64(a.colPan-col.pos)) < 0.18
					cb := ui.ButtonBase(c.Key("colp-"+col.lbl)).Height(24).Padding(0, 10).Radius(12).Center()
					if active {
						cb.Background(t.Accent)
					}
					cb.Children(func() {
						fg := ui.RGB(210, 210, 218)
						if active {
							fg = t.AccentText
						}
						ui.Text(c, col.lbl).FontSize(11).Bold().TextColor(fg).SingleLine()
					})
					if cb.Clicked() {
						a.colPan = col.pos
					}
				}
			})
		}
	})

	if a.settings.ViewOnly || a.conn == nil || b.W <= 0 || b.H <= 0 || drawnW <= 0 {
		return
	}

	dx, dy, dragging := outer.Dragged()
	if dragging && math.Hypot(float64(dx), float64(dy)) > 0.6 {
		a.directTouchMoved = true
		if math.Abs(float64(dx)) > math.Abs(float64(dy))*1.1 && maxPan > 0 {
			// Horizontal finger swipe -> smoothly pan across desktop columns!
			a.colPan = float32(clamp01(float64(a.colPan - dx/maxPan)))
		} else {
			// Vertical finger swipe -> natural page scroll on the remote window!
			px, py, _ := outer.PointerPosition()
			rx := clamp01(float64(px-offX) / float64(drawnW))
			ry := clamp01(float64(py) / float64(drawnH))
			_ = a.conn.SendInput(protocol.InputEvent{
				WindowID: windowID,
				Kind:     protocol.InputMouseScroll,
				RX:       rx,
				RY:       ry,
				DeltaY:   float64(dy) * 2.2 * a.settings.ScrollSpeed,
			})
		}
	}

	clicked := outer.Clicked()
	wasMoved := a.directTouchMoved
	if !dragging {
		a.directTouchMoved = false
	}
	if clicked && !wasMoved {
		px, py, _ := outer.PointerPosition()
		// Ignore clicks in the floating column switcher pill zone
		if maxPan > 20 && py >= b.H-46 && math.Abs(float64(px-b.W*0.5)) < 115 {
			return
		}
		rx := clamp01(float64(px-offX) / float64(drawnW))
		ry := clamp01(float64(py) / float64(drawnH))
		a.cursorRX, a.cursorRY = rx, ry
		_ = a.conn.SendInput(protocol.InputEvent{WindowID: windowID, Kind: protocol.InputMouseDown, RX: rx, RY: ry, Button: 0, ClickCount: 1})
		_ = a.conn.SendInput(protocol.InputEvent{WindowID: windowID, Kind: protocol.InputMouseUp, RX: rx, RY: ry, Button: 0, ClickCount: 1})
	}
}

// renderRotated90Viewport rotates a 16:9 desktop window +90° inside a portrait phone screen
// (filling ~98% of the display without unlocking iOS Portrait Orientation Lock!) with exact 90° inverse touch mapping!
func (a *App) renderRotated90Viewport(c *ui.Context, windowID uint32) {
	outer := ui.Box(c.Key("rot90-canvas")).Fill().Clip().Background(ui.Hex("#111113"))
	b := outer.Bounds()
	fw, fh := a.streamBitmap.Size()

	outer.Children(func() {
		if b.W > 0 && b.H > 0 {
			// Inner landscape box of size (W' = b.H, H' = b.W) centered inside outer (b.W × b.H) and rotated +90°
			ui.Box(c).Absolute().
				Left((b.W-b.H)*0.5).
				Top((b.H-b.W)*0.5).
				Size(b.H, b.W).
				Rotate(90).
				Children(func() {
					ui.Image(c, a.streamBitmap).Fit(ui.Contain).Fill()
				})
		}
	})

	if a.settings.ViewOnly || a.conn == nil || b.W <= 0 || b.H <= 0 {
		return
	}

	// Exact +90° inverse coordinate mapping: outer (px, py) in [0..b.W]×[0..b.H] -> inner (u = py, v = b.W - px) in [0..b.H]×[0..b.W]
	mapRot90 := func(px, py float32) (float64, float64, bool) {
		u := py
		v := b.W - px
		return mapContainedCoords(u, v, b.H, b.W, fw, fh)
	}

	dx, dy, dragging := outer.Dragged()
	if dragging && math.Hypot(float64(dx), float64(dy)) > 0.6 {
		a.directTouchMoved = true
		px, py, _ := outer.PointerPosition()
		rx, ry, _ := mapRot90(px, py)
		// In +90° rotated view, vertical swipe along the rotated window's Y axis corresponds to -dx on the outer portrait box!
		_ = a.conn.SendInput(protocol.InputEvent{
			WindowID: windowID,
			Kind:     protocol.InputMouseScroll,
			RX:       rx,
			RY:       ry,
			DeltaX:   float64(dy) * 1.8,
			DeltaY:   float64(-dx) * 2.2 * a.settings.ScrollSpeed,
		})
	}

	clicked := outer.Clicked()
	wasMoved := a.directTouchMoved
	if !dragging {
		a.directTouchMoved = false
	}
	if clicked && !wasMoved {
		px, py, _ := outer.PointerPosition()
		rx, ry, inside := mapRot90(px, py)
		if inside {
			a.cursorRX, a.cursorRY = rx, ry
			_ = a.conn.SendInput(protocol.InputEvent{WindowID: windowID, Kind: protocol.InputMouseDown, RX: rx, RY: ry, Button: 0, ClickCount: 1})
			_ = a.conn.SendInput(protocol.InputEvent{WindowID: windowID, Kind: protocol.InputMouseUp, RX: rx, RY: ry, Button: 0, ClickCount: 1})
		}
	}
}

func (a *App) currentImageFit() ui.Fit {
	switch a.settings.ScaleMode {
	case scaleFill:
		return ui.FillBox
	case scaleScaleDown:
		return ui.ScaleDown
	default:
		return ui.Contain
	}
}

func (a *App) renderTrackpadViewport(c *ui.Context, windowID uint32) {
	t := c.Theme()
	fit := a.currentImageFit()
	mobile.Zoomable(c, &a.zoomState, mobile.ZoomOptions{Min: 1, Max: 4, DoubleTap: 2.2}, func() {
		pad := ui.Box(c.Key("remote-trackpad-canvas")).Fill().Background(ui.Hex("#111113"))
		var imgEl ui.Element
		pad.Children(func() {
			imgEl = ui.Image(c, a.streamBitmap).Fit(fit).Fill()
			b := imgEl.Bounds()
			if b.W > 0 && b.H > 0 {
				fw, fh := a.streamBitmap.Size()
				cx, cy := unmapContainedCoords(a.cursorRX, a.cursorRY, b.W, b.H, fw, fh)
				ringCol := t.Accent
				if a.dragLocked {
					ringCol = t.Success
				}
				// Crisp minimal precision cursor ring + center dot (never obscures underlying code)
				ui.Box(c).Absolute().Left(cx-7).Top(cy-7).Size(14, 14).Radius(7).
					Background(ringCol.Alpha(0.18)).Border(1.5, ui.RGBA(255, 255, 255, 0.92)).IgnoreInput(true).
					Children(func() {
						ui.Box(c).Fill().Center().Children(func() {
							ui.Box(c).Size(4, 4).Radius(2).Background(ringCol)
						})
					})
			}
		})

		if a.settings.ViewOnly || a.conn == nil {
			return
		}

		b := pad.Bounds()
		dx, dy, dragging := pad.Dragged()
		if dragging && b.W > 0 && b.H > 0 {
			if math.Hypot(float64(dx), float64(dy)) > 0.5 {
				a.tpMoved = true
				accel := 1.15 + math.Min(1.5, math.Hypot(float64(dx), float64(dy))*0.035)
				a.cursorRX = clamp01(a.cursorRX + float64(dx)/float64(b.W)*accel)
				a.cursorRY = clamp01(a.cursorRY + float64(dy)/float64(b.H)*accel)
				if time.Since(a.lastMoveSent) >= 10*time.Millisecond {
					a.lastMoveSent = time.Now()
					kind := protocol.InputMouseMove
					if a.dragLocked {
						kind = protocol.InputMouseDrag
					}
					_ = a.conn.SendInput(protocol.InputEvent{
						WindowID: windowID,
						Kind:     kind,
						RX:       a.cursorRX,
						RY:       a.cursorRY,
						Button:   0,
					})
				}
			}
		}

		clicked := pad.Clicked()
		rightClicked := pad.RightClicked()
		wasMoved := a.tpMoved
		if !dragging {
			a.tpMoved = false
		}

		if clicked && !wasMoved && !a.dragLocked {
			_ = a.conn.SendInput(protocol.InputEvent{WindowID: windowID, Kind: protocol.InputMouseDown, RX: a.cursorRX, RY: a.cursorRY, Button: 0, ClickCount: 1})
			_ = a.conn.SendInput(protocol.InputEvent{WindowID: windowID, Kind: protocol.InputMouseUp, RX: a.cursorRX, RY: a.cursorRY, Button: 0, ClickCount: 1})
		}
		if rightClicked && !wasMoved {
			_ = a.conn.SendInput(protocol.InputEvent{WindowID: windowID, Kind: protocol.InputMouseDown, RX: a.cursorRX, RY: a.cursorRY, Button: 1, ClickCount: 1})
			_ = a.conn.SendInput(protocol.InputEvent{WindowID: windowID, Kind: protocol.InputMouseUp, RX: a.cursorRX, RY: a.cursorRY, Button: 1, ClickCount: 1})
		}
	}).Fill()
}

// renderDirectTouchMobileViewport implements natural phone touch when in Portrait Full-Screen Reflow:
// - Tap in place -> Direct click at finger coordinates (rx, ry)
// - Single-finger vertical/horizontal swipe -> Natural iOS-style page scrolling right under finger!
func (a *App) renderDirectTouchMobileViewport(c *ui.Context, windowID uint32) {
	fit := a.currentImageFit()
	mobile.Zoomable(c, &a.zoomState, mobile.ZoomOptions{Min: 1, Max: 4, DoubleTap: 2.0}, func() {
		canvas := ui.Box(c.Key("remote-direct-canvas")).Fill().Background(ui.Hex("#111113"))

		var imgEl ui.Element
		canvas.Children(func() {
			imgEl = ui.Image(c, a.streamBitmap).Fit(fit).Fill()
		})
		b := imgEl.Bounds()
		a.vpBounds = b

		if a.settings.ViewOnly || a.conn == nil || a.streamBitmap == nil {
			return
		}
		fw, fh := a.streamBitmap.Size()

		// 1-finger swipe = natural phone scroll!
		dx, dy, dragging := canvas.Dragged()
		if dragging && b.W > 0 && b.H > 0 {
			if math.Hypot(float64(dx), float64(dy)) > 0.6 {
				a.directTouchMoved = true
				px, py, _ := canvas.PointerPosition()
				rx, ry, _ := mapContainedCoords(px, py, b.W, b.H, fw, fh)
				a.cursorRX, a.cursorRY = rx, ry
				_ = a.conn.SendInput(protocol.InputEvent{
					WindowID: windowID,
					Kind:     protocol.InputMouseScroll,
					RX:       rx,
					RY:       ry,
					DeltaX:   float64(dx) * 1.8,
					DeltaY:   float64(dy) * 2.2 * a.settings.ScrollSpeed,
				})
			}
		}

		clicked := canvas.Clicked()
		wasMoved := a.directTouchMoved
		if !dragging {
			a.directTouchMoved = false
		}

		if clicked && !wasMoved && b.W > 0 && b.H > 0 {
			px, py, _ := canvas.PointerPosition()
			rx, ry, inside := mapContainedCoords(px, py, b.W, b.H, fw, fh)
			if inside {
				a.cursorRX, a.cursorRY = rx, ry
				_ = a.conn.SendInput(protocol.InputEvent{WindowID: windowID, Kind: protocol.InputMouseDown, RX: rx, RY: ry, Button: 0, ClickCount: 1})
				_ = a.conn.SendInput(protocol.InputEvent{WindowID: windowID, Kind: protocol.InputMouseUp, RX: rx, RY: ry, Button: 0, ClickCount: 1})
			}
		}
	}).Fill()
}

// MARK: - Persistent Terminal View

func (a *App) ensureDefaultTerminal() {
	if a.conn == nil || a.termWidget != nil || a.termConn != nil {
		return
	}
	if a.termAwait != nil {
		// A terminal was just asked for: open it once the computer lists it, not an older one.
		for _, s := range a.snapshot.Sessions {
			if !a.termAwait[s.SessionID] {
				a.termAwait = nil
				a.attachRemoteTerm(s.SessionID, s.Title)
				return
			}
		}
		if time.Since(a.termAwaitAt) < 5*time.Second {
			return
		}
		a.termAwait = nil
	}
	if len(a.snapshot.Sessions) > 0 {
		s := a.snapshot.Sessions[len(a.snapshot.Sessions)-1]
		a.attachRemoteTerm(s.SessionID, s.Title)
		return
	}
	if !a.autoSpawnedTerm {
		a.autoSpawnedTerm = true
		a.createAndOpenTerm("shell", tr("终端"))
	}
}

func (a *App) renderTerminalView(c *ui.Context) {
	t := c.Theme()
	_, _, bottomSafe, _ := c.SafeArea()
	if a.conn == nil && !a.reconnecting {
		// No computer picked: the computers, one click from their terminals.
		ui.Scroll(c).Grow(1).Basis(0).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Padding(14, 16, 28, 16).Gap(16).Children(func() {
				if a.connecting {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Spinner(c).Size(14, 14)
						ui.Text(c, tr("正在连接…")).FontSize(13).TextColor(t.TextMuted)
					})
				}
				a.renderComputersSection(c)
			})
		})
		return
	}
	if a.conn != nil {
		a.ensureDefaultTerminal()
	}

	ui.Column(c).Grow(1).Basis(0).FillWidth().Children(func() {
		if len(a.snapshot.Sessions) > 0 {
			ui.Row(c).FillWidth().Padding(6, 12).Gap(6).Background(t.Surface).AlignItems(ui.Center).Children(func() {
				ui.ScrollHorizontal(c).Grow(1).Gap(6).Children(func() {
					for _, s := range a.snapshot.Sessions {
						s := s
						selected := s.SessionID == a.activeTermID
						tb := ui.ButtonBase(c.Key("ttab-"+s.SessionID)).Padding(5, 11).Radius(8).Shrink(0)
						if selected {
							tb.Background(t.Background).Border(1, t.Border)
						} else if tb.Hovered() {
							tb.Background(t.SurfaceHover)
						}
						tb.Children(func() {
							ui.Text(c, s.Title).FontSize(12).Bold().SingleLine()
						})
						if tb.Clicked() && !selected {
							a.attachRemoteTerm(s.SessionID, s.Title)
						}
					}
				})
				if a.activeTermID != "" && a.conn != nil {
					if toolbarIconButton(c.Key("kill-cur-term"), "xmark", svgClose, tr("关闭当前终端会话"), false).Clicked() {
						id := a.activeTermID
						a.closeActiveTermWidget()
						_ = a.conn.KillTerm(id)
					}
				}
			})
			ui.Divider(c)
		}

		if a.termWidget != nil {
			ui.Box(c).Grow(1).Basis(0).FillWidth().Background(ui.Hex("#111113")).Children(func() {
				terminal.View(c, a.termWidget).Fill()
			})
			a.renderMobileTerminalBar(c, bottomSafe)
		} else if a.termConn != nil {
			// Pure-Go Native iOS Terminal Scrollback (when libghostty-vt desktop dylib is unavailable on iOS)
			ui.Scroll(c.Key("ios-term-scroll")).Grow(1).Basis(0).FillWidth().Background(ui.Hex("#111113")).Children(func() {
				tapArea := ui.Box(c.Key("ios-term-tap")).FillWidth().MinHeight(220).Padding(12)
				tapArea.Children(func() {
					out := a.termFallbackLog
					if out == "" {
						out = tr("$ (已连接远端持久终端，轻触屏幕或下方输入框弹起键盘)\n")
					}
					ui.Text(c, out).FontSize(12).TextColor(ui.RGB(228, 232, 240)).Selectable()
				})
				if tapArea.Clicked() {
					a.requestInputFocus("mterm")
				}
			})
			a.renderMobileTerminalBar(c, bottomSafe)
		} else {
			ui.Column(c).Grow(1).Basis(0).FillWidth().Center().Children(func() {
				ui.Spinner(c)
			})
		}
	})
}

// MARK: - Connection & Session Actions

func (a *App) connectToEndpoint(endpoint string) {
	a.connectToEndpoints(strings.Split(endpoint, ","))
}

func (a *App) connectToEndpoints(rawCands []string) {
	cands := clientconn.DedupeEndpoints(rawCands)
	if len(cands) == 0 {
		return
	}
	endpoint := cands[0]
	if a.isOwnEndpoint(endpoint) {
		a.errorBanner = tr("这是本机自己，不能连接并控制本机")
		a.page = navDevices
		return
	}
	a.disconnectRemote()
	a.desiredEndpoint = endpoint
	a.desiredEndpoints = cands
	a.connecting = true
	a.connectingSince = time.Now()
	if a.win != nil {
		time.AfterFunc(connectQuiet, func() { a.runUI(func() {}) }) // a frame to show the wait
	}
	a.errorBanner = ""
	a.failedEP, a.failedMsg = "", ""
	a.autoSpawnedTerm = false
	a.reconnectSeq++
	seq := a.reconnectSeq
	a.dialEndpointAsync(endpoint, false, seq)
}

// isOwnEndpoint reports whether an endpoint is this device's own host: a loopback address. The host
// refuses such a connection too; this skips the round trip.
func (a *App) isOwnEndpoint(endpoint string) bool {
	ep := strings.TrimSpace(endpoint)
	if ep == "" {
		return false
	}
	hostPart := ep
	if i := strings.Index(hostPart, "://"); i >= 0 {
		hostPart = hostPart[i+3:]
	}
	hostPart = strings.SplitN(hostPart, "/", 2)[0]
	if h, _, err := net.SplitHostPort(hostPart); err == nil {
		hostPart = h
	}
	hostPart = strings.Trim(hostPart, "[]")
	if strings.EqualFold(hostPart, "localhost") {
		return a.localHost != nil
	}
	if ip := net.ParseIP(hostPart); ip != nil && ip.IsLoopback() {
		return a.localHost != nil
	}
	return false
}

func overlayFallback(cands []string, tried string) string {
	isOv := func(ep string) bool {
		addr, ok := clientconn.DialAddr(ep)
		return ok && (tailnet.Usable(addr) || wgnet.Usable(addr))
	}
	if isOv(tried) {
		return ""
	}
	for _, c := range cands {
		if c != tried && isOv(c) {
			return c
		}
	}
	return ""
}

func (a *App) dialEndpointAsync(endpoint string, isAutoResume bool, seq uint64) {
	forceTCP := a.settings.ForceTCP
	cands := append([]string(nil), a.desiredEndpoints...)
	if len(cands) == 0 && endpoint != "" {
		cands = []string{endpoint}
	}
	if a.dialCancel != nil {
		a.dialCancel()
	}
	dialCtx, dialCancel := context.WithCancel(a.scanCtx)
	a.dialCancel = dialCancel
	rowEP := endpoint
	go func() {
		defer dialCancel()
		ep, preConn, preVia := clientconn.RaceEndpoints(dialCtx, cands)
		if dialCtx.Err() != nil {
			if preConn != nil {
				_ = preConn.Close()
			}
			return
		}
		if ep == "" {
			ep = endpoint
		}
		makeCallbacks := func() clientconn.Callbacks {
			return clientconn.Callbacks{
				OnSnapshot: func(s protocol.StateSnapshot) {
					a.runUI(func() {
						wasLocked := a.snapshot.Host.ScreenLocked
						a.noteAIStatus(s)
						a.snapshot = s
						if !wasLocked && s.Host.ScreenLocked {
							a.unlockFailedThisLock = false
						}
						if s.Host.ScreenLocked {
							a.maybeAutoUnlockRemoteHost(s.Host)
						} else if wasLocked {
							a.unlockInProgress = false
							if a.mode == modeWindowStream && a.activeWindow != nil && a.conn != nil {
								fps, maxW, qual, adaptive, _, _ := a.presetParams()
								_ = a.conn.StartWindowStreamEx(a.activeWindow.WindowID, fps, maxW, qual, a.effectiveShowCursor(), adaptive)
							}
						}
						if a.page == navTerminals && a.termWidget == nil && len(s.Sessions) > 0 {
							last := s.Sessions[len(s.Sessions)-1]
							a.attachRemoteTerm(last.SessionID, last.Title)
						}
					})
				},
				OnAudio: func(vf protocol.VideoFrame) {
					if a.audioPlaying.Load() {
						platform.PlayAudioPacket(int(vf.Width), int(vf.Height), vf.Data)
					}
				},
				OnVideoFrame: func(vf protocol.VideoFrame) {
					if protocol.IsVideo(vf.Codec) {
						a.queueVideo(vf)
						return
					}
					if a.useRGBADecode.Load() {
						// Older host did not recognize "hevc444" and fell back to JPEG: switch to "hevc".
						a.runUI(func() {
							if !a.cantFullColor {
								a.cantFullColor = true
								a.pushStreamSettings()
							}
						})
					}
					select {
					case a.frameSlot <- vf:
					default:
						select {
						case <-a.frameSlot:
						default:
						}
						select {
						case a.frameSlot <- vf:
						default:
						}
					}
				},
				OnThumbnail: a.onThumbnail,
				OnAppIcon: func(ic protocol.AppIcon) {
					a.runUI(func() { a.onViewerIcon(ic) })
				},
				OnPopup: func(notice protocol.WindowPopupNotice) {
					a.runUI(func() {
						cp := notice.PopupWindow
						a.popupCandidate = &cp
					})
				},
				OnClipboard: func(text string) {
					a.runUI(func() {
						a.noteRemoteClipboard(text) // 聊天 shows it (mac_chat.go)
						if a.settings.AutoClipboardSync && a.hasSvc && text != "" {
							a.services.WriteClipboard(text)
						}
					})
				},
				OnRTT: func(rttMs int64) {
					a.runUI(func() {
						wasDirect := a.rttMs <= 55
						a.rttMs = rttMs
						a.rttHistory = append(a.rttHistory, rttMs)
						if len(a.rttHistory) > 18 {
							a.rttHistory = a.rttHistory[len(a.rttHistory)-18:]
						}
						// Hysteresis around 40ms / 75ms so qualityAuto smoothly toggles full-native vs ABR.
						nowDirect := rttMs <= 40 || (wasDirect && rttMs <= 75)
						if nowDirect != wasDirect && a.settings.Preset == qualityAuto && a.mode == modeWindowStream {
							a.pushStreamSettings()
						}
					})
				},
				OnRTCState: func(connected bool) {
					a.runUI(func() {
						a.rtcConnected = connected
					})
				},
				OnUnlockResult: func(res protocol.UnlockHostResult) {
					a.runUI(func() {
						a.handleUnlockResult(res)
					})
				},
				OnError: func(code, message string) {
					a.runUI(func() {
						if code == "stream_start_failed" && a.isControllingLocalMac() {
							a.streamPermBlocked = true
							a.errorBanner = ""
							return
						}
						a.errorBanner = message
					})
				},
				OnDisconnect: func(err error) {
					a.runUI(func() {
						if a.conn == nil || seq != a.reconnectSeq {
							return
						}
						a.conn = nil
						a.rtcConnected = false
						if a.desiredEndpoint != "" {
							a.reconnecting = true
							a.reconnectAttempt = 1
							a.scheduleAutoReconnect(seq)
						} else {
							a.leaveStreamToBrowser()
						}
					})
				},
			}
		}
		cli, snap, err := clientconn.Connect(clientconn.ConnectOptions{
			Endpoint:            ep,
			Store:               a.authStore,
			ICEServers:          protocol.DefaultSTUN(),
			ForceTCP:            forceTCP,
			PreDialedConn:       preConn,
			PreDialedViaTailnet: preVia,
			Callbacks:           makeCallbacks(),
		})
		if err != nil && !errors.Is(err, clientconn.ErrSelfConnect) && dialCtx.Err() == nil {
			if fb := overlayFallback(cands, ep); fb != "" {
				cli, snap, err = clientconn.Connect(clientconn.ConnectOptions{
					Endpoint:   fb,
					Store:      a.authStore,
					ICEServers: protocol.DefaultSTUN(),
					ForceTCP:   forceTCP,
					Callbacks:  makeCallbacks(),
				})
			}
		}

		a.runUI(func() {
			if seq != a.reconnectSeq {
				if cli != nil {
					_ = cli.Close()
				}
				return
			}
			a.connecting = false
			if err != nil {
				if errors.Is(err, clientconn.ErrSelfConnect) {
					// Not something a retry fixes: this endpoint is this device's own host.
					a.reconnecting = false
					a.desiredEndpoint = ""
					a.desiredEndpoints = nil
					a.errorBanner = tr("这是本机自己，不能连接并控制本机")
					a.page = navDevices
					return
				}
				var denied *clientconn.ErrPairingDenied
				if errors.Is(err, clientconn.ErrPINRequired) || errors.As(err, &denied) {
					// The computer doesn't take this device: it is on another Tailscale account, and unpaired.
					a.reconnecting = false
					a.desiredEndpoint = ""
					a.desiredEndpoints = nil
					a.failedEP = rowEP
					a.failedMsg = tr("这台电脑没有接受连接：两台设备要登录同一个 Tailscale 账号")
					a.page = navDevices
					return
				}
				if isAutoResume && a.desiredEndpoint != "" {
					a.reconnectAttempt++
					a.scheduleAutoReconnect(seq)
					return
				}
				// Said on the computer's own row (or under the list), not in a strip at the top.
				a.failedEP = rowEP
				a.failedMsg = clientconn.DescribeDialError(err)
				if a.failedMsg == "" {
					a.failedMsg = tr("无法连接电脑：") + err.Error()
				}
				return
			}

			a.syncStreamCodec(cli)
			a.conn = cli
			a.snapshot = snap
			a.reconnecting = false
			a.reconnectAttempt = 0
			a.unlockInProgress = false
			a.unlockFailedThisLock = false
			a.errorBanner = ""
			a.refreshPermissionsUI()
			if a.pendingUnlockPwd != "" {
				pwd, keep := a.pendingUnlockPwd, a.pendingUnlockKeep
				a.pendingUnlockPwd = ""
				if snap.Host.ScreenLocked && snap.Host.CanUnlock {
					a.unlockSaveChecked = keep
					a.unlockPasswordDraft = pwd
					a.SubmitUnlockWithDraft(false)
				}
			} else {
				a.maybeAutoUnlockRemoteHost(snap.Host)
			}
			stayOnDevice := a.wantStayOnDevice
			a.wantStayOnDevice = false
			if !isAutoResume && a.page == navDevices && !stayOnDevice {
				a.page = navWindows
			}
			if a.wantDesktop {
				if snap.Host.ScreenLocked && !a.settings.ViewOnly {
					// Stay on the device lock overlay until auto-unlock or password entry unlocks it.
					a.page = navDevices
				} else {
					a.openChosenDesktop(a.settings.ViewOnly)
				}
			}

			if isAutoResume {
				if a.mode == modeWindowStream && a.activeWindow != nil {
					resumedWin := resolveMatchingWindow(snap, *a.activeWindow)
					a.activeWindow = &resumedWin
					platform.ResetVideoDecoder()
					a.syncStreamCodec(cli)
					fps, maxW, qual, adaptive, _, _ := a.presetParams()
					_ = cli.StartWindowStreamEx(resumedWin.WindowID, fps, maxW, qual, a.effectiveShowCursor(), adaptive)
				}
				if a.termConn != nil && a.activeTermID != "" {
					if a.termWidget != nil {
						a.termWidget.ClearScreen()
					}
					_ = a.termConn.Rebind(cli)
				}
				return
			}

			if a.autoOpenWinID > 0 && a.viewer {
				targetID := a.autoOpenWinID
				a.autoOpenWinID = 0
				if !a.viewerOpenTarget(snap, targetID) {
					a.viewerShown = true // nothing to show: the viewer goes
				}
				return
			}
			if a.autoOpenWinID > 0 {
				targetID := a.autoOpenWinID
				a.autoOpenWinID = 0
				for _, app := range snap.Apps {
					for _, w := range app.Windows {
						if w.WindowID == targetID {
							a.openWindowForLayout(w)
							return
						}
					}
				}
			}
		})
	}()
}

func (a *App) scheduleAutoReconnect(seq uint64) {
	attempt := a.reconnectAttempt
	delay := time.Duration(400*(1<<min(attempt-1, 3))) * time.Millisecond
	if delay > 4*time.Second {
		delay = 4 * time.Second
	}
	ep := a.desiredEndpoint
	go func() {
		select {
		case <-a.scanCtx.Done():
			return
		case <-time.After(delay):
			a.runUI(func() {
				if !a.reconnecting || seq != a.reconnectSeq || ep == "" {
					return
				}
				a.dialEndpointAsync(ep, true, seq)
			})
		}
	}()
}

func resolveMatchingWindow(snap protocol.StateSnapshot, prev protocol.WindowInfo) protocol.WindowInfo {
	for _, app := range snap.Apps {
		for _, w := range app.Windows {
			if w.WindowID == prev.WindowID {
				return w
			}
		}
	}
	for _, app := range snap.Apps {
		if app.ID == prev.AppID && len(app.Windows) > 0 {
			return app.Windows[0]
		}
	}
	return prev
}

func (a *App) frameDecodeWorker() {
	for {
		select {
		case <-a.scanCtx.Done():
			return
		case vf := <-a.frameSlot:
			if vf.Codec != protocol.CodecJPEG || len(vf.Data) == 0 {
				continue
			}
			frameBytes := len(vf.Data)
			img, err := jpeg.Decode(bytes.NewReader(vf.Data))
			if err != nil {
				continue
			}
			w, h := img.Bounds().Dx(), img.Bounds().Dy()
			a.runUI(func() {
				if a.activeWindow == nil || a.activeWindow.WindowID != vf.WindowID {
					return
				}
				a.streamPermBlocked = false
				a.permScreenOK = true
				a.errorBanner = ""
				if a.streamBitmap == nil {
					a.streamBitmap = ui.NewBitmap(img)
				} else {
					a.streamBitmap.Update(img)
				}
				a.noteFrame(w, h, frameBytes)
			})
		}
	}
}

// noteFrame counts a shown picture for the numbers (fps, bitrate).
func (a *App) noteFrame(w, h, frameBytes int) {
	a.lastFrameW = w
	a.lastFrameH = h
	a.frameCount++
	a.fpsCounter++
	a.bytesCounter += frameBytes
	if elapsed := time.Since(a.fpsTick); elapsed >= time.Second {
		sec := elapsed.Seconds()
		a.lastFPS = int(math.Round(float64(a.fpsCounter) / sec))
		a.bitrateKBps = int(math.Round(float64(a.bytesCounter) / 1024.0 / sec))
		a.fpsCounter = 0
		a.bytesCounter = 0
		a.fpsTick = time.Now()
	}
}

// queueVideo keeps every video picture in order; when the decoder falls behind it drops them
// all and asks for a keyframe, rather than show pictures built on missing ones.
func (a *App) queueVideo(vf protocol.VideoFrame) {
	select {
	case a.videoQ <- vf:
		return
	default:
	}
	for {
		select {
		case <-a.videoQ:
			continue
		default:
		}
		break
	}
	a.askKeyframe(vf.WindowID)
}

func (a *App) askKeyframe(windowID uint32) {
	if time.Since(a.lastKeyReq) < 400*time.Millisecond {
		return
	}
	a.lastKeyReq = time.Now()
	if c := a.conn; c != nil {
		go func() { _ = c.RequestKeyframe(windowID) }()
	}
}

// videoDecodeWorker decodes video pictures with VideoToolbox:
// - Full-chroma 32-bit RGBA when HEVC 4:4:4 is active (razor-sharp colored UI text & code);
// - Zero-copy GPU NV12 when 4:2:0 video is active (流畅 / 省流 / H.264).
func (a *App) videoDecodeWorker() {
	var pics [4]platform.VideoPicture
	var rgbas [4]*image.RGBA
	next := 0
	rgbaFailStreak := 0
	for {
		select {
		case <-a.scanCtx.Done():
			return
		case vf := <-a.videoQ:
			n := len(vf.Data)
			if a.useRGBADecode.Load() && vf.Codec != protocol.CodecH264 {
				slot := &rgbas[next]
				switch platform.DecodeVideoRGBA(vf.Data, true, slot) {
				case -1:
					rgbaFailStreak++
					if rgbaFailStreak >= 4 {
						rgbaFailStreak = 0
						a.runUI(func() {
							if !a.cantFullColor {
								a.cantFullColor = true
								a.pushStreamSettings()
							}
						})
					}
					a.askKeyframe(vf.WindowID)
					continue
				case 0:
					continue
				}
				rgbaFailStreak = 0
				rgba := *slot
				next = (next + 1) % len(rgbas)
				w, h := rgba.Rect.Dx(), rgba.Rect.Dy()
				a.runUI(func() {
					if a.activeWindow == nil || a.activeWindow.WindowID != vf.WindowID {
						return
					}
					a.streamPermBlocked = false
					a.permScreenOK = true
					a.errorBanner = ""
					if a.streamBitmap == nil {
						a.streamBitmap = ui.NewBitmap(rgba)
					} else {
						a.streamBitmap.Update(rgba)
					}
					a.noteFrame(w, h, n)
				})
				continue
			}

			pic := &pics[next]
			switch platform.DecodeVideo(vf.Data, vf.Codec != protocol.CodecH264, pic) {
			case -1:
				a.askKeyframe(vf.WindowID)
				continue
			case 0:
				continue
			}
			next = (next + 1) % len(pics)
			img := &ui.YUVImage{Format: ui.NV12, Width: pic.W, Height: pic.H,
				Planes: [3][]byte{pic.Y, pic.UV}, Strides: [3]int{pic.YStride, pic.UVStride}, Matrix: ui.BT709}
			if !pic.BT709 {
				img.Matrix = ui.BT601
			}
			a.runUI(func() {
				if a.activeWindow == nil || a.activeWindow.WindowID != vf.WindowID {
					return
				}
				a.streamPermBlocked = false
				a.permScreenOK = true
				a.errorBanner = ""
				if a.streamBitmap == nil {
					a.streamBitmap = ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 2, 2)))
				}
				a.streamBitmap.UpdateYUV(img)
				a.noteFrame(img.Width, img.Height, n)
			})
		}
	}
}

func (a *App) disconnectRemote() {
	if a.dialCancel != nil {
		a.dialCancel()
		a.dialCancel = nil
	}
	a.disablePortraitReflowAndRestore()
	a.desiredEndpoint = ""
	a.desiredEndpoints = nil
	a.reconnecting = false
	a.reconnectSeq++
	a.closeActiveTermWidget()
	a.releaseDesktopInput()
	if a.conn != nil {
		_ = a.conn.StopWindowStream()
		c := a.conn
		a.conn = nil
		_ = c.Close()
	}
	a.activeWindow = nil
	a.popupCandidate = nil
	a.streamBitmap = nil
	a.rtcConnected = false
	a.mode = modeBrowser
}

func (a *App) openWindowStream(win protocol.WindowInfo, startPortraitReflow bool) {
	if startPortraitReflow {
		a.openWindowStreamWithMode(win, ConvertPortraitReflow)
	} else {
		a.openWindowStreamWithMode(win, ConvertHandheldSplit)
	}
}

func (a *App) openWindowStreamWithMode(win protocol.WindowInfo, mode PortraitConvertMode) {
	if a.conn == nil {
		return
	}
	if a.viewerSpawns() {
		a.spawnViewer(win)
		return
	}
	delete(a.aiUnseen, windowKey(win.WindowID))
	a.disablePortraitReflowAndRestore()
	a.refreshPermissionsUI()
	cp := win
	a.activeWindow = &cp
	a.streamBitmap = nil
	a.streamPermBlocked = false
	a.composePreview = ""
	a.errorBanner = ""
	a.lastAutoFitW, a.lastAutoFitH = 0, 0
	a.colPan = 0.35 // Start centered on main editor column in ColumnSlice mode
	a.zoomState.Reset()
	a.openedDesktopStream()
	a.mode = modeWindowStream

	a.settings.PortraitMode = mode
	switch mode {
	case ConvertPortraitReflow:
		a.enablePortraitReflow(win)
	case ConvertHandheldSplit:
		a.settings.TrackpadMode = true
	default:
		a.settings.TrackpadMode = false
	}

	a.awaitingScreenGrant = false
	if a.snapshot.Host.ScreenLocked {
		a.maybeAutoUnlockRemoteHost(a.snapshot.Host)
	}
	if a.viewer && !a.viewerShown {
		a.viewerShown = true
		a.viewerDressed(cp)
	}
	a.computeInitialStagePhysW(cp)
	fps, maxW, qual, adaptive, _, _ := a.presetParams()
	maxW = a.effectiveStreamMaxW(maxW)
	platform.ResetVideoDecoder()
	a.syncStreamCodec(a.conn)
	_ = a.conn.FocusWindow(win.WindowID)
	_ = a.conn.StartWindowStreamEx(win.WindowID, fps, maxW, qual, a.effectiveShowCursor(), adaptive)
}

func (a *App) pushStreamSettings() {
	if a.conn == nil || a.activeWindow == nil {
		return
	}
	fps, maxW, qual, adaptive, _, _ := a.presetParams()
	maxW = a.effectiveStreamMaxW(maxW)
	if _, codecChanged := a.syncStreamCodec(a.conn); codecChanged {
		platform.ResetVideoDecoder()
		_ = a.conn.StartWindowStreamEx(a.activeWindow.WindowID, fps, maxW, qual, a.effectiveShowCursor(), adaptive)
		return
	}
	_ = a.conn.UpdateWindowStreamEx(a.activeWindow.WindowID, fps, maxW, qual, a.effectiveShowCursor(), adaptive)
}

func (a *App) leaveStreamToBrowser() {
	if a.mode == modeWindowStream {
		a.releaseDesktopInput()
		if a.conn != nil {
			if a.dragLocked && a.activeWindow != nil {
				_ = a.conn.SendInput(protocol.InputEvent{
					WindowID:   a.activeWindow.WindowID,
					Kind:       protocol.InputMouseUp,
					RX:         a.cursorRX,
					RY:         a.cursorRY,
					Button:     0,
					ClickCount: 1,
				})
			}
			a.disablePortraitReflowAndRestore()
			_ = a.conn.StopWindowStream()
		}
		a.dragLocked = false
		a.mobileSheetOpen = false
		a.showTouchDock = false
		a.zoomState.Reset()
		a.activeWindow = nil
		a.streamBitmap = nil
		a.composePreview = ""
	}
	a.mode = modeBrowser
}

func (a *App) createAndOpenTerm(presetID, name string) {
	if a.conn == nil {
		return
	}
	a.closeActiveTermWidget()
	a.page = navTerminals
	a.mode = modeBrowser
	a.termAwait = map[string]bool{}
	for _, s := range a.snapshot.Sessions {
		a.termAwait[s.SessionID] = true
	}
	a.termAwaitAt = time.Now()
	_ = a.conn.CreateTerm(protocol.TermCreateRequest{
		PresetID: presetID,
		Title:    name,
		Cols:     80,
		Rows:     32,
	})
}

func (a *App) attachRemoteTerm(sessionID, title string) {
	if a.conn == nil {
		return
	}
	delete(a.aiUnseen, termKey(sessionID))
	a.closeActiveTermWidget()

	rc, err := a.conn.OpenTermConn(sessionID, 80, 32)
	if err != nil {
		a.errorBanner = err.Error()
		return
	}
	th := terminal.DarkTheme()
	if a.desktop {
		th.Background = termCardBg // the screen sits flush on the page's dark card (mac_terminal.go)
	}
	tWidget, err := terminal.New(terminal.Options{
		Conn:        rc,
		DarkTheme:   th,
		OptionAsAlt: true,
	})
	a.activeTermID = sessionID
	a.activeTermName = title
	a.termConn = rc
	a.termFallbackLog = ""
	if err != nil {
		// On iOS native builds without libghostty-vt, stream clean scrollback into native Go UI
		go a.readFallbackTerminalLoop(rc)
		return
	}
	a.termWidget = tWidget
}

func (a *App) readFallbackTerminalLoop(rc *clientconn.RemoteTermConn) {
	buf := make([]byte, 4096)
	for {
		n, err := rc.Read(buf)
		if n > 0 {
			chunk := stripANSICodes(string(buf[:n]))
			a.runUI(func() {
				if a.termConn != rc {
					return
				}
				a.termFallbackLog += chunk
				if len(a.termFallbackLog) > 24000 {
					a.termFallbackLog = a.termFallbackLog[len(a.termFallbackLog)-24000:]
				}
			})
		}
		if err != nil {
			return
		}
	}
}

func stripANSICodes(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	inESC := false
	inCSI := false
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if inCSI {
			if ch >= 0x40 && ch <= 0x7E {
				inCSI = false
			}
			continue
		}
		if inESC {
			inESC = false
			if ch == '[' {
				inCSI = true
			}
			continue
		}
		if ch == 0x1b {
			inESC = true
			continue
		}
		if ch == '\r' {
			continue
		}
		b.WriteByte(ch)
	}
	return b.String()
}

func (a *App) closeActiveTermWidget() {
	if a.termWidget != nil {
		_ = a.termWidget.Close()
		a.termWidget = nil
	}
	if a.termConn != nil {
		_ = a.termConn.Close()
		a.termConn = nil
	}
	a.activeTermID = ""
}

func (a *App) runUI(fn func()) {
	if a.win != nil && !a.win.IsDestroyed() {
		a.win.Update(fn)
		return
	}
	if a.pendingUI != nil {
		select {
		case a.pendingUI <- fn:
		default:
		}
	}
}

// MARK: - Search & Coordinate Helpers

func appMatchesQuery(app protocol.AppEntry, q string) bool {
	if strings.Contains(strings.ToLower(app.Name), q) {
		return true
	}
	for _, w := range app.Windows {
		if strings.Contains(strings.ToLower(w.Title), q) {
			return true
		}
	}
	return false
}

func windowMatchesQuery(app protocol.AppEntry, win protocol.WindowInfo, q string) bool {
	return strings.Contains(strings.ToLower(app.Name), q) || strings.Contains(strings.ToLower(win.Title), q)
}

func mapContainedCoords(px, py, boxW, boxH float32, imgW, imgH int) (rx, ry float64, inside bool) {
	if boxW <= 0 || boxH <= 0 || imgW <= 0 || imgH <= 0 {
		return 0.5, 0.5, false
	}
	scale := float32(math.Min(float64(boxW)/float64(imgW), float64(boxH)/float64(imgH)))
	drawnW := float32(imgW) * scale
	drawnH := float32(imgH) * scale
	offX := (boxW - drawnW) * 0.5
	offY := (boxH - drawnH) * 0.5
	if px < offX || px > offX+drawnW || py < offY || py > offY+drawnH {
		return clamp01(float64(px-offX) / float64(drawnW)), clamp01(float64(py-offY) / float64(drawnH)), false
	}
	return clamp01(float64(px-offX) / float64(drawnW)), clamp01(float64(py-offY) / float64(drawnH)), true
}

func unmapContainedCoords(rx, ry float64, boxW, boxH float32, imgW, imgH int) (cx, cy float32) {
	if boxW <= 0 || boxH <= 0 || imgW <= 0 || imgH <= 0 {
		return boxW * 0.5, boxH * 0.5
	}
	scale := float32(math.Min(float64(boxW)/float64(imgW), float64(boxH)/float64(imgH)))
	drawnW := float32(imgW) * scale
	drawnH := float32(imgH) * scale
	offX := (boxW - drawnW) * 0.5
	offY := (boxH - drawnH) * 0.5
	return offX + float32(rx)*drawnW, offY + float32(ry)*drawnH
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// remoteBusy reports whether the app is in use for remote control: someone
// controls this Mac, it shows another computer or its terminal, or a viewer
// window is open. An automatic update waits for it to end.
func (a *App) remoteBusy() bool {
	if a.localHost != nil && len(a.localHost.ActiveClients()) > 0 {
		return true
	}
	busy := make(chan bool, 1)
	a.runUI(func() { busy <- a.conn != nil || a.termConn != nil })
	select {
	case b := <-busy:
		if b {
			return true
		}
	case <-time.After(5 * time.Second):
		return true // the UI didn't answer: don't relaunch under it
	}
	return viewerProcessRunning()
}
