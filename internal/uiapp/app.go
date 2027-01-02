package uiapp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"log"
	"math"
	"net"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"anyremote/internal/permissionflow"
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/conntrail"
	"anyremote/internal/discovery"
	"anyremote/internal/host"
	"anyremote/internal/platform"
	"anyremote/internal/protocol"
	"anyremote/internal/securechan"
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
	navFiles    // the computer's folders (mac_files.go)
	navAccount
	navDeviceGroup // paired devices (group_ui.go)
	navMessages
)

// App holds the pure mobile-first UI state of SnowRemote:
// - Split Handheld Console (edge-to-edge top video + ergonomic bottom thumbpad & scroll strip)
// - 1-Tap Portrait Full-Screen Reflow (auto-resizes remote AI/IDE windows to phone screen & restores on exit)
// - Native iOS 4-Tab Navigation (窗口 · 终端 · 设备 · 设置)
type App struct {
	legacyCleanup, legacyCleanupChecked bool
	multiDevice
	// shownOrder is the sidebar's computers, by host ID, as last drawn: where a dragged one goes.
	shownOrder   []string
	computerEdit computerNameEdit
	// groupAsk is the sheet asking a group's name: a new one, or a new name for one.
	groupAsk             groupAsk
	tn                   tailnetUI                    // tailnet_ui.go: the app's own Tailscale node
	wg                   wireguardUI                  // wireguard_ui.go: the app's own WireGuard network
	aiLast               map[string]protocol.AIStatus // what each AI window/terminal was doing at the last snapshot
	aiHost               string                       // the computer both are about
	aiUnseen             map[string]bool              // finished while not open here: shown as 待回复
	viewerSaid           viewerSeen                   // what this viewer last said it has in front (viewer_seen.go)
	showOfflineComputers bool
	sideFolded           map[string]bool // sidebar sections folded away, by key
	sideHidden           bool            // the Mac sidebar is collapsed (⌘\)
	sideDragging         bool            // its edge is being dragged (mac_side_resize.go)
	sideDragTo           float32         // where the pointer has dragged it
	sideDragFrom         float32         // the width kept before the drag
	chatDragging         bool            // the same for the conversation's edge on a 主页 (mac_home_side.go)
	chatDragTo           float32
	chatDragFrom         float32
	stats                homeStats            // mac_home_stats.go
	newUI                newState             // mac_home_new.go
	termEnd              termAsk              // mac_terminal.go
	termKilled           map[string]time.Time // terminals ended here a moment ago
	deviceSel            string               // the Mac sidebar's chosen device: self, pc:<id>, ph:<id> (mac_devices.go)
	deviceSearch         string               // the Mac sidebar's search field
	updatesWatched       bool
	menuFollowsLanguage  bool
	addOpen              bool                   // the Mac 添加电脑 dialog
	sshSt                *sshconn.Store         // ssh_ui.go
	sshTerms             map[string]*sshTerm    // by server ID
	sshActive            string                 // the server navSSH shows
	desks                map[string]*remoteDesk // open VNC and RDP desktops, by server ID (remote_desk_ui.go)
	sshForm              sshForm
	sshPassword          string
	sshRemember          bool       // the password prompt's 记住密码
	sshKeyF              sshKeyForm // the 凭证 page's 添加密钥 form
	micSetup             windowsMicSetup
	vddSetup             windowsVDDSetup
	hostAddrOpen         bool       // 本机地址 opened out on the Mac host page
	signInOpen           bool       // the Mac 登录 dialog
	signInMore           bool       // the dialog is past its home page, on the password form
	oauth                oauthState // a sign-in with Apple, GitHub, Google, Discord or Vercel
	prefsTab             int        // the Mac settings tab: 0 这台 Mac, 1 账号
	profileState                    // 昵称和头像 (account_profile.go)
	emailState                      // 邮箱注册和登录 (email_ui.go)
	groupUI
	accountState  // sign-in form and the account's devices (account_ui.go)
	feedbackState // 反馈 (feedback_ui.go)

	configDir string // where ui_settings.json lives; "" for the default config directory
	desktop   bool   // this frame uses the sidebar layout (see desktop_ui.go)

	win            *mygo.Window
	pendingUI      chan func()
	simulateMobile bool
	// prefsSub is the 设置 page open: a key of prefsSubTitles, or beside the sidebar one of
	// desktopPrefsPage's; "" is the first one.
	prefsSub  string
	mcpPrefs  *mcpPreferences
	services  ui.Services
	hasSvc    bool
	authStore *auth.Store
	scanner   *discovery.Scanner
	scanCtx   context.Context
	scanStop  context.CancelFunc
	settings  UserSettings

	// Navigation & Mobile Layout State
	mobilePreviewMode int
	narrow            bool // too narrow a window for the sidebar
	selectedHostID    string
	page              navPage
	searchQuery       string
	mode              activeMode
	connectModalOpen  bool
	iconCache         map[string]*ui.Bitmap
	iconLoading       map[string]bool

	// Embedded Local Host Service & Permissions
	localHost           *host.Server
	localHostCtx        context.Context
	localHostCancel     context.CancelFunc
	localHostOn         bool
	localHostErr        string
	hostKeep            bool       // start the host again when it isn't running (security_ui.go)
	awakeCmd            *exec.Cmd  // caffeinate, while 保持唤醒
	batteryWatched      bool       // watchBattery runs
	batteryLow          bool       // on battery and below awakeMinBattery: 保持唤醒 lets go
	hasBattery          bool       // a laptop
	lid                 *lidKeeper // 合盖也保持唤醒 (lid_awake.go)
	admin               adminUI
	rdp                 rdpUI
	lan                 lanUI
	lidAsking           bool // the administrator's password is being asked for
	lidErr              string
	lidSeq              int
	lidMu               sync.Mutex // guards lidSent
	lidSent             int
	loginItem           *bool // 开机时打开, once asked
	perms               permState
	permScreenOK        bool
	permAccessOK        bool
	awaitingScreenGrant bool
	autoOpenWinID       uint32
	tray                *mygo.Tray // the menu bar icon (tray.go)
	trayIcon            trayIcon
	traySig             string // its menu, to tell a change
	trayFailed          bool

	viewer         bool          // this process is a viewer (viewer.go)
	removeAsk      deviceRemoval // 我的设备: what the 移除 question is about
	removeAskOpen  bool
	askingCode     string  // the digits shown while the computer being connected to asks its person (lan_ask_ui.go)
	lanAsk         *lanAsk // a device on the local network asking to connect (lan_ask_ui.go)
	mergeAsk       bool    // the 合并 question is open (acctMerge)
	deleteAsk      bool    // the 注销账号 question is open
	signOutAsk     bool    // the 退出登录 question is open
	hostOffAsk     bool    // 设置: the 关闭控制 question is open
	viewerShown    bool    // its picture has been opened
	viewerQuitting bool
	viewerTabs     []protocol.WindowInfo // what its tabs show; the open one is activeWindow
	viewerTab      int                   // the open one's place among them
	viewerStills   map[uint32]*ui.Bitmap // the last picture of each tab left, by window ID
	streamFrame    any                   // what streamBitmap shows, in the decoder's own buffers
	viewerAppID    string                // the app whose icon it wears
	termAwait      map[string]bool       // the sessions there were when a new terminal was asked for
	termAwaitAt    time.Time

	// Remote Connection & Seamless Auto-Reconnect State
	discovered       []discovery.DiscoveredHost
	heardNames       map[string]string // what computers call themselves, by host ID (groupDevices)
	endpointInput    string
	desiredEndpoint  string
	desiredEndpoints []string
	desiredHost      string // the ID of the computer picked, "" when only its address is known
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
	wantTerm         *wantedTerm // a saved terminal to open once connected (last_terminals.go)
	termsSavedAt     time.Time
	failedEP         string // the address the last try failed at, so its computer's row says why
	failedMsg        string
	failShown        bool // a row showed failedMsg this frame
	failedPuzzling   bool // failedMsg tells nothing the person can put right: 反馈 is offered
	trail            conntrail.Trail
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
	videoQ            chan queuedVideo // HEVC/H.264 pictures: every one, in order
	videoQMu          sync.Mutex
	videoStream       atomic.Pointer[videoDecodeStream]
	videoWaitKey      map[uint32]bool // per-window: drop deltas and keep asking until a keyframe arrives
	activeStreamCodec string          // codec currently requested on conn ("hevc444", "hevc", "")
	cantFullColor     bool            // host or local hardware failed HEVC 4:4:4; fall back to 4:2:0
	cantHEVC          bool            // local HEVC decoder failed; fall back to H.264 before JPEG
	decodeMaxW        int             // widest picture the decoder takes of the window now shown; 0: not found out
	cantVideo         bool            // this computer's decoder failed: pictures come as JPEG
	useRGBADecode     atomic.Bool     // decode HEVC 4:4:4 directly to 32-bit RGBA to preserve colored UI text
	lastKeyReq        time.Time
	slowDecode        bool        // decoding over 60 pictures a second took too long here: ask for 60
	audioPlaying      atomic.Bool // the other computer's sound is being played (远程声音)
	frameCount        uint64
	lastFPS           int
	fpsCounter        int
	bytesCounter      int
	bitrateKBps       int
	streamStats       protocol.StreamStats // the computer's side of the numbers (stream_stats.go)
	decodeUs          atomic.Int64         // how long decoding a picture takes, smoothed
	lastFrameW        int
	lastFrameH        int
	fpsTick           time.Time
	lastAutoFitW      int
	lastAutoFitH      int
	lastAutoFitSent   time.Time
	termDraft         string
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

	peekState                               // the other computers' windows on the desktop 窗口 page (remote_apps.go)
	desktopStreamState                      // a window open on the desktop, taking the mouse and keys (desktop_stream.go)
	macChatState                            // 会话 (mac_chat.go)
	gotFiles           map[string]*gotFiles // files devices sent lately, by device (files_between.go)
	phoneFilesState                         // files to and from phones (phone_files.go)
	besideState                             // the pictures in windows of this app beside the main one (beside.go)
	deskPageState                           // the pages' searches (desk_bar.go)
	recordState                             // what was last seen of each computer (records.go)
	macPortsState                           // 端口转发 (mac_ports.go)
	macFilesState                           // 电脑文件 (mac_files.go)
	announceState                           // 公告 (announce_ui.go)
	waking             map[string]time.Time // computers being woken, by host ID, and since when (wake_ui.go)

	hostPageVisible atomic.Bool // read by the timer goroutine

	// Remote Mac Auto-Unlock & Encrypted Password Vault State
	unlockPasswordDraft   string
	unlockSaveChecked     bool
	unlockPreviewHost     string // lock form expanded on the device home page
	unlockEditorOpen      bool
	unlockInProgress      bool
	unlockVerifyOnly      bool // the request in flight only checks and saves the password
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
	// Beside is a viewer that is another window of the main app, not an app of its own (beside.go).
	Beside bool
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

	// The app opens on the list of computers (我的设备); a computer's windows are one click away.
	initPage := navDevices

	a := &App{
		legacyCleanup:     !opts.Viewer && !isRemoteOnly,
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
		beside:            opts.Beside,
		vdec:              platform.NewVideoDecoder(),
		sideHidden:        opts.Viewer,
		frameSlot:         make(chan protocol.VideoFrame, 1),
		videoQ:            make(chan queuedVideo, 8),
		fpsTick:           time.Now(),
		unlockSaveChecked: true,
	}

	if !isRemoteOnly && !opts.Viewer { // a viewer is the same computer again: one of them keeps the records
		a.records = newRecordStore(opts.ConfigDir)
		go a.records.cipher() // the Keychain takes a moment
	}
	a.setupAccount()
	a.setupGroup()
	// The main app's nodes serve the windows beside it too.
	if a.settings.TailnetOn && tailnetAutoStart && !opts.Beside && (!opts.Viewer || viewerNeedsTailnet(ep)) {
		a.startTailnet()
	}
	if a.settings.WireGuardOn && tailnetAutoStart && !opts.Beside {
		a.startWireGuard()
	}

	if opts.AutoStartLocalHost && !isRemoteOnly && !a.settings.HostOff {
		a.startEmbeddedHost()
		a.keepHostUp()
	}
	if opts.AutoStartLocalHost && !isRemoteOnly {
		platform.SetPhoneFitDisabled(a.settings.PhoneFitOff)
		a.applyKeepAwake()
	}

	// Restore the saved session before refresh can hold the session lock on network I/O.
	if !a.viewer && !a.beside {
		go a.keepAccountFresh()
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

func (a *App) isRelayRoute() bool {
	if a.conn == nil || a.conn.Route() != "tailnet" {
		return false
	}
	if a.rtcConnected && !a.settings.ForceTCP {
		return false
	}
	host, _, err := net.SplitHostPort(a.conn.Endpoint())
	if err != nil {
		return false
	}
	path, _ := tailnet.PeerPath(host)
	return path == "derp"
}

func (a *App) wantFullColorVideo() bool {
	if !a.isDesktopClient() || a.cantFullColor || a.cantHEVC || !platform.CanDecodeVideoRGBA() {
		return false
	}
	switch a.settings.StreamCodec {
	case "hevc444":
		return true
	case "hevc", "h264":
		return false
	}
	switch a.settings.Preset {
	case qualityTurbo60, qualityDataSaver:
		return false
	case qualityHD60, qualityRetina:
		return true
	case qualityCustom:
		return a.settings.CustomQuality >= 85
	default: // qualityAuto: full 4:4:4 chroma on direct links; 4:2:0 over DERP relays
		return !a.isRelayRoute()
	}
}

func (a *App) desiredStreamCodec() string {
	if a.cantVideo || !platform.CanDecodeVideo() {
		return ""
	}
	canHEVC := !a.cantHEVC && platform.CanDecodeHEVC()
	switch a.settings.StreamCodec {
	case "h264":
		return "h264"
	case "hevc":
		if canHEVC {
			return "hevc"
		}
		return "h264"
	case "hevc444":
		if a.wantFullColorVideo() {
			return "hevc444"
		}
		if canHEVC {
			return "hevc"
		}
		return "h264"
	}
	if a.wantFullColorVideo() {
		return "hevc444"
	}
	if !canHEVC {
		return "h264"
	}
	return "hevc"
}

// effectiveStreamMaxW applies the viewer's size and decoder limits to the selected preset.
func (a *App) effectiveStreamMaxW(presetMaxW int) int {
	maxW := a.stageStreamMaxW(presetMaxW)
	if a.activeWindow != nil {
		b := a.activeWindow.Bounds
		maxW = min(maxW, decoderMaxW(int(b.Width), int(b.Height)))
	}
	if a.decodeMaxW > 0 {
		maxW = min(maxW, a.decodeMaxW)
	}
	return maxW
}

// decoderMaxW is how wide a picture shaped w×h may be for the decoder here to take it.
func decoderMaxW(w, h int) int {
	maxW, maxH := platform.MaxVideoSize()
	return fitVideo(w, h, maxW, maxH)
}

func fitVideo(w, h, maxW, maxH int) int {
	if maxW <= 0 || maxH <= 0 {
		return math.MaxInt
	}
	if w > 0 && h > 0 {
		// Less a little: the computer rounds the height its own way.
		maxW = min(maxW, (maxH-2)*w/h)
	}
	return max(maxW&^1, 2)
}

// videoTooLarge asks for smaller pictures: one shaped w×h was more than the decoder takes.
func (a *App) videoTooLarge(w, h int) {
	if fit := decoderMaxW(w, h); a.decodeMaxW == 0 || fit < a.decodeMaxW {
		a.decodeMaxW = fit
		a.pushStreamSettings()
	}
}

func (a *App) stageStreamMaxW(presetMaxW int) int {
	if !a.isDesktopClient() || a.stagePhysW < 640 {
		return presetMaxW
	}
	switch a.settings.Preset {
	case qualityHD60, qualityRetina, qualityCustom:
		return presetMaxW
	default:
		return min(presetMaxW, a.stagePictureWidth())
	}
}

func (a *App) streamBoostAllowed() bool {
	if a.settings.StreamFPS == 30 {
		return false
	}
	if a.settings.StreamFPS >= 120 {
		return !a.isRelayRoute()
	}
	if a.settings.Preset == qualityDataSaver {
		return false
	}
	return !a.isRelayRoute()
}

func (a *App) streamLocksResolution() bool {
	return a.settings.Preset == qualityHD60 || a.settings.Preset == qualityRetina
}

func (a *App) syncStreamCodec(cli *clientconn.Client) (codec string, changed bool) {
	codec = a.desiredStreamCodec()
	changed = codec != a.activeStreamCodec
	a.activeStreamCodec = codec
	a.useRGBADecode.Store(codec == "hevc444")
	if cli != nil {
		cli.SetStreamCodec(codec)
		cli.SetBoost(a.streamBoostAllowed())
		cli.SetLockResolution(a.streamLocksResolution())
	}
	return codec, changed
}

// autoFPS is what 自动 asks for: as many pictures a second as a screen here shows, up to 144. The other
// computer sends more than 60 only while the network has room, and only if its own screen has them.
func (a *App) autoFPS() int {
	if a.slowDecode || !platform.CanDecodeVideo() {
		return 60
	}
	return fastFPS(platform.ScreenHz())
}

func (a *App) effectiveStreamFPS(presetFPS int) int {
	switch a.settings.StreamFPS {
	case 30, 60:
		return a.settings.StreamFPS
	case 120:
		if a.slowDecode || !platform.CanDecodeVideo() {
			return 60
		}
		return max(120, fastFPS(platform.ScreenHz()))
	default:
		return presetFPS
	}
}

func fastFPS(hz int) int {
	if hz < 100 {
		return 60
	}
	return min(max(hz, 120), platform.MaxStreamFPS)
}

func (a *App) presetParams() (fps, maxW, qual int, adaptive bool, shortLabel, detail string) {
	switch a.settings.Preset {
	case qualityTurbo60:
		return a.effectiveStreamFPS(60), 1920, 76, true, tr("流畅"), tr("1080p 优先高帧率与低延迟响应")
	case qualityHD60, qualityRetina:
		return a.effectiveStreamFPS(a.autoFPS()), 5120, 96, false, tr("原画"), tr("锁定原生最高分辨率，弱网优先降帧保清晰")
	case qualityDataSaver:
		return a.effectiveStreamFPS(15), 1280, 52, false, tr("省流量"), tr("720p 低码率，适合移动热点与计费网络")
	case qualityCustom:
		return a.effectiveStreamFPS(a.settings.CustomFPS), a.settings.CustomMaxWidth, a.settings.CustomQuality, false,
			fmt.Sprintf(tr("自定义 %dFPS"), a.settings.CustomFPS),
			fmt.Sprintf(tr("%d FPS · %dpx · Q%d（手动指定参数）"), a.settings.CustomFPS, a.settings.CustomMaxWidth, a.settings.CustomQuality)
	default:
		if a.isDesktopClient() {
			return a.effectiveStreamFPS(a.autoFPS()), 5120, 94, true, tr("自动"), tr("匹配窗口清晰度，随网络实时调节")
		}
		return a.effectiveStreamFPS(60), 2880, 84, true, tr("自动"), tr("匹配屏幕清晰度，随网络实时调节")
	}
}

func (a *App) SetPreset(p qualityPreset) {
	a.settings.Preset = p
	a.saveSettings()
	a.pushStreamSettings()
}

func (a *App) SetStreamCodecPref(codec string) {
	if codec == "auto" {
		codec = ""
	}
	a.settings.StreamCodec = codec
	a.cantVideo = false
	if codec != "h264" {
		a.cantHEVC = false
	}
	if codec == "hevc444" || codec == "" {
		a.cantFullColor = false
	}
	a.saveSettings()
	a.pushStreamSettings()
}

func (a *App) SetStreamFPSPref(fps int) {
	a.settings.StreamFPS = fps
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
		a.chatLast = clip
		_ = a.conn.SyncClipboard(clip)
		return
	}
	data := a.services.ReadClipboardData(transfer.PNG)
	if png, err := data.Read(transfer.PNG); err == nil && len(png) > 0 && len(png) <= protocol.MaxClipboardImage {
		a.noteOwnClipboardImage(png)
		_ = a.conn.SyncClipboardImage(png)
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

// SendRemoteShortcut presses a shortcut, written as a Mac's, on the connected computer: its own system's
// is what is pressed (remoteCombo).
func (a *App) SendRemoteShortcut(windowID uint32, key string, mods ...string) {
	if a.conn == nil || a.settings.ViewOnly {
		return
	}
	key, mods, ok := remoteCombo(a.snapshot.Host.OS, key, mods)
	if !ok {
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

func (a *App) AttachWindow(win *mygo.Window) {
	a.win = win
	if a.viewer {
		if !a.beside {
			besides.first = a
		}
		win.OnFocus(func() { a.runUI(func() { a.noteViewerSeen(true) }) })
		win.OnBlur(func() { a.runUI(func() { a.noteViewerSeen(false) }) })
	} else {
		updateBusy = a.remoteBusy
	}
	win.OnClosed(func() {
		a.cleanup()
		switch {
		case a.beside:
			a.besideClosed()
		case a.viewer:
			besides.first = nil
			if len(besides.list) > 0 {
				besides.quitAfter = true // the app's other windows stay
				return
			}
			mygo.App.Quit()
		}
	})
	win.OnFocus(func() { a.focusedPane().claimSound() })
	win.OnFocus(func() { a.runUI(a.menuBarFollows) })
	if !a.viewer {
		a.stayInMenuBar(win)
		a.runUI(a.syncTray) // there before the window can be closed
		a.watchAnnouncements()
		win.OnFocus(func() {
			a.runUI(func() {
				a.loginItem = nil
			})
		})
	}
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
				a.setDiscovered(list)
			})
		}
		for {
			select {
			case <-a.scanCtx.Done():
				return
			case <-secTick.C:
				a.watchViewerSeen()
				if a.hostPageVisible.Load() {
					a.runUI(func() {})
				}
			case <-scanChanges:
				syncDiscovered()
			case <-discTick.C:
				syncDiscovered()
				if runtime.GOOS == "windows" {
					a.runUI(a.syncTray) // the Mac's goes with its permissions, below
				}
			case <-permCh:
				a.runUI(func() {
					a.refreshPermissionsUI()
					a.syncTray()
				})
			}
		}
	}()
}

func (a *App) cleanup() {
	a.noteViewerSeen(false)
	a.hostKeep = false
	a.OnAppSuspendOrExit()
	a.scanStop()
	a.closeSplit(false)
	a.retained.Disconnect("")
	a.stopAllPeeks()
	a.stopAllForwards()
	a.disconnectRemote()
	a.letSoundGo()
	a.records.flush()
	a.stopEmbeddedHost()
	for _, t := range a.sshTerms {
		a.closeSSHTerm(t)
	}
	a.closeAllDesks()
	a.vdec.Close()
}

// OnAppSuspendOrExit immediately restores any mobile-resized Mac desktop windows when the iPhone app
// enters background (Home swipe / screen lock) or when SnowRemote quits.
func (a *App) OnAppSuspendOrExit() {
	if a.mode == modeWindowStream && (runtime.GOOS == "ios" || runtime.GOOS == "android") {
		a.leaveStreamToBrowser()
	}
	if a.conn != nil && a.snapshot.Host.ResizedWindows > 0 {
		_ = a.conn.RestoreWindows(0)
	}
}

// RestoreAllRemoteWindows triggers a 1-tap restore of all resized windows on both remote and local hosts.
func (a *App) RestoreAllRemoteWindows() {
	if a.conn != nil {
		_ = a.conn.RestoreWindows(0)
		_ = a.conn.RefreshState()
	}
	if a.localHost != nil {
		a.localHost.RestoreWindows(0)
	}
}

func (a *App) hasAnyShrunkRemoteWindows() bool {
	if a.snapshot.Host.ResizedWindows > 0 {
		return true
	}
	for _, app := range a.snapshot.Apps {
		for _, w := range app.Windows {
			if w.BundleID == "com.snowremote.app" || w.BundleID == "dev.anyremote.app" || strings.EqualFold(w.AppName, "SnowRemote") || strings.EqualFold(w.AppName, "AnyRemote") {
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
	if a.localHost != nil && a.snapshot.Host.HostID == a.localHost.HostID() {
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
	scrOK, accOK := a.perms.checkLocalMacPermissions(hostPermFn)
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
		a.syncStreamCodec(a.conn)
		a.syncDesktopDisplayFit(a.conn)
		fps, maxW, qual, adaptive, _, _ := a.presetParams()
		_ = a.conn.StartWindowStreamEx(a.activeWindow.WindowID, fps, a.effectiveStreamMaxW(maxW), qual, a.effectiveShowCursor(), adaptive)
	}
}

func (a *App) effectiveShowCursor() bool {
	return a.settings.ShowRemoteCursor || a.settings.ViewOnly
}

func (a *App) startEmbeddedHost() {
	if a.localHost != nil {
		return
	}
	srv, err := host.NewServer(host.Config{
		OnInputBlocked: a.noteBlockedInput,
		Port:           protocol.DefaultPort,
		ConfigDir:      a.configDir, // the app's own identity: client and host are one device
		ICEServers:     protocol.DefaultSTUN(),
		Advertise:      true,
		AppVersion:     shownVersion(),
	})
	if err != nil {
		a.localHostErr = err.Error()
		return
	}
	// Allow same-account devices, paired devices, and LAN click-Allow prompts.
	srv.SetAccess(!a.settings.AccountControlOff, false)
	srv.SetAccountOnly(true)
	srv.SetPairingApprover(a.askLANDevice)
	srv.SetLANAsking(!a.settings.LANAskOff)
	srv.SetChainRefresh(func() { a.runUI(a.refreshAccount) })
	srv.SetClipboardSharing(!a.settings.ClipboardShareOff)
	srv.SetPortMapping(!a.settings.PortMappingOff)
	srv.SetPrivacyLook(a.privacyLook())
	srv.OnDeviceConnected(func(r host.ConnRecord) {
		a.runUI(func() { a.noteDeviceConnected(r) })
	})
	srv.OnFileReceived(a.noteFileReceived)
	srv.OnTextReceived(a.noteTextReceived)
	srv.OnDeviceOnline(a.noteDeviceOnline)
	// Restore access rules before listening, even on an offline restart.
	srv.SetGroup(a.group.State(), nil)
	if a.acct != nil {
		if sv := a.acct.Current(); sv != nil {
			srv.RestoreAccountAccess(sv.AccountID, sv.DeviceID)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := srv.Start(ctx); err != nil {
		cancel()
		a.localHostErr = fmt.Sprintf(tr("端口 %d 已被占用"), protocol.DefaultPort)
		return
	}
	a.localHost = srv
	if a.accountActive() {
		a.pushChainToHost()
	}
	a.groupHostMu.Lock()
	a.groupHost.Store(srv)
	// Catch an update received while the listener was starting.
	srv.SetGroup(a.group.State(), nil)
	a.groupHostMu.Unlock()
	a.group.SetHostPort(srv.Port())
	a.group.SetHost(true, srv.Permissions().HasGUI)
	a.localHostCtx = ctx
	a.localHostCancel = cancel
	a.localHostOn = true
	a.localHostErr = ""
}

func (a *App) stopEmbeddedHost() {
	a.groupHost.Store(nil)
	if a.group != nil {
		a.group.SetHost(false, false)
	}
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

// MARK: - Pure Mobile-First Root Shell (iOS Top Bar + Content + Bottom 4-Tab Bar)

func (a *App) drainUI() {
	for {
		select {
		case fn := <-a.pendingUI:
			if fn != nil {
				fn()
			}
		default:
			return
		}
	}
}

func (a *App) View(c *ui.Context) {
	a.drainUI()
	if a.unlockPreviewHost != "" && (a.page != navDevices || a.mode == modeWindowStream || a.showingAllDevices() || windowHidden.Load()) {
		a.closePreviewUnlock()
	}
	if a.inboxScope != "" && a.inboxScope != a.messageScope() {
		a.refreshMessages()
	}
	if a.split != nil {
		a.split.drainUI()
	}
	if a.page != navPreferences || a.prefsSub != "feedback" {
		a.fbReport, a.fbWithReport = "", false
	}
	if a.page != navPreferences || a.prefsSub != "mcp" {
		a.mcpPrefs = nil
	}
	if windowHidden.Load() && !a.viewer {
		ui.Box(c) // put away in the menu bar: nothing to draw, nor pictures to fetch for it
		return
	}
	a.viewerFrame()
	if a.split != nil {
		if a.mode != modeWindowStream {
			a.closeSplit(true)
		} else {
			a.split.syncAudio()
		}
	}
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
		c.OnShortcut(ui.Cmd|ui.Shift, ui.KeyBackslash, func() {
			a.showHomeChat(a.settings.HomeChatHidden)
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
		a.narrow = winW < desktopMinWidth
		macStyle = a.desktop
		if a.pendingToast != "" {
			c.Toast(a.pendingToast)
			a.pendingToast = ""
		}
		if a.desktop {
			a.renderDesktopShell(c, winW, winH, rightInset, bottomSafe)
			return
		}

		a.renderPhoneBar(c, leftPad, rightInset)
		a.renderBanners(c)

		// Pages scroll under the floating glass tab bar; an open terminal has the whole height.
		ui.Box(c).Grow(1).Basis(0).FillWidth().Children(func() {
			ui.Column(c).Fill().Children(func() {
				a.renderPage(c)
			})
			if !kbdOpen && !a.phoneFullPage() {
				a.renderGlassTabBar(c, bottomSafe)
			}
		})
		a.renderMacDialogs(c)
	})
}

// renderBanners shows notices that stay under the top bar across pages.
func (a *App) renderBanners(c *ui.Context) {
	t := c.Theme()
	if !a.sideShown() {
		a.renderControlled(c)
	}
	a.renderHostPermAlert(c)
	a.renderTopUnlockBanners(c)
	a.renderAnnouncement(c)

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
				a.openWindowStream(pop)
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
	switch a.page {
	case navSSH:
		a.renderSSHPage(c)
		return
	case navSSHCreds:
		a.renderSSHCredsPage(c)
		return
	}
	if a.desktop {
		if d, ok := a.awayDevice(); ok && a.onComputerPage() {
			a.renderAwayPage(c, d)
			return
		}
		switch {
		case a.onComputerPage() && a.conn == nil && !a.reconnecting && a.connecting:
			a.renderMacConnecting(c)
			return
		case a.page == navDevices,
			a.onComputerPage() && a.conn == nil && !a.reconnecting:
			a.renderMacAllDevices(c)
			return
		case a.page == navTerminals:
			a.renderMacTerminals(c)
			return
		case a.page == navChat:
			a.renderMacChat(c)
			return
		case a.page == navPorts:
			a.renderMacPorts(c)
			return
		case a.page == navFiles:
			a.renderMacFiles(c)
			return
		}
	}
	switch a.page {
	case navDevices:
		a.renderPhoneComputers(c)
	case navHostSharing:
		a.renderHostSharingPage(c)
	case navTerminals:
		a.renderPhoneWorkspace(c)
	case navMessages:
		a.renderMessageCenter(c)
	case navPreferences:
		a.renderPreferencesPage(c)
	case navAccount:
		a.renderAccountPage(c)
	case navDeviceGroup:
		a.renderDeviceGroup(c)
	default:
		if !a.desktop || a.narrow {
			a.renderPhoneWorkspace(c)
			return
		}
		a.renderDesktopWindowsPage(c)
	}
}

// MARK: - Windows home

type appWinItem struct {
	app  protocol.AppEntry
	win  *protocol.WindowInfo
	idle bool
}

// renderDesktopWindowsPage is the sidebar layout's 窗口 page.
func (a *App) renderDesktopWindowsPage(c *ui.Context) {
	ui.Scroll(c).Grow(1).Basis(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().Padding(20).Gap(18).Children(func() {
			if a.hasAnyShrunkRemoteWindows() {
				a.renderMacRestoreBanner(c)
			}
			a.renderWindowsNotices(c)
			// A section per computer, with the apps on the page; the rest under 其他窗口.
			a.renderDesktopWindowsHome(c, strings.ToLower(strings.TrimSpace(a.searchQuery)))
		})
	})
}

// renderWindowsNotices is what stands in the way of the windows: ones left in a phone's shape, a
// locked screen, a missing permission.
func (a *App) renderWindowsNotices(c *ui.Context) {
	if a.conn == nil {
		return
	}
	t := c.Theme()
	if !a.desktop && a.hasAnyShrunkRemoteWindows() {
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

	if a.snapshot.Host.ScreenLocked {
		a.renderRemoteLockCard(c, "winhome-ulk")
	}

	a.renderPermsNeeded(c, tr("点下方窗口将直接弹系统授权框"))
}

// permsNeeded: the computer shown lacks a permission that renderPermsNeeded tells of.
func (a *App) permsNeeded() bool {
	if a.isControllingLocalMac() {
		return !a.permScreenOK || !a.permAccessOK
	}
	return remotePermsNeeded(a.snapshot.Host)
}

// renderPermsNeeded is the permissions macOS hasn't granted on the computer shown, on its 主页's
// picture and atop its windows: on this Mac with the way to grant them, on another one in words, as only someone there
// can. screenDesc is what 屏幕录制 is for there.
func (a *App) renderPermsNeeded(c *ui.Context, screenDesc string) {
	if !a.isControllingLocalMac() {
		renderRemotePermsNeeded(c, a.snapshot.Host)
		return
	}
	if !a.permsNeeded() {
		return
	}
	groupedCard(c, func() {
		if !a.permScreenOK {
			a.renderPermStatusRow(c, screenRecordingTitle(), screenDesc, false, permissionflow.ScreenRecording, true)
		}
		if !a.permScreenOK && !a.permAccessOK {
			ui.Divider(c)
		}
		if !a.permAccessOK {
			a.renderPermStatusRow(c, accessibilityTitle(), tr("开启后允许触控点击与打字"), false, permissionflow.Accessibility, false)
		}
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

// MARK: - Persistent Terminal View

func (a *App) ensureDefaultTerminal() {
	if a.conn == nil || a.termWidget != nil || a.termConn != nil || a.newUI.want == newTerm { // openWantedNew opens one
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

// renderTerminalView is the open terminal in the phone layout.
func (a *App) renderTerminalView(c *ui.Context) {
	_, _, bottomSafe, _ := c.SafeArea()
	ui.Column(c).Grow(1).Basis(0).FillWidth().Children(func() {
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
	a.connectToHost(rawCands, "")
}

func (a *App) connectToHost(rawCands []string, hostID string) {
	cands := clientconn.DedupeEndpoints(rawCands)
	if len(cands) == 0 {
		return
	}
	endpoint := cands[0]
	if a.isOwnEndpoint(endpoint) {
		a.errorBanner = tr("无法连接并控制本机自身")
		a.page = navDevices
		return
	}
	a.endRemote(true)
	a.cantVideo = false
	a.cantHEVC = false
	a.cantFullColor = false
	a.desiredEndpoint = endpoint
	a.desiredEndpoints = cands
	a.desiredHost = hostID
	if !securechan.IsHostID(a.desiredHost) {
		a.desiredHost = a.hostAt(cands)
	}
	a.connecting = true
	a.connectingSince = time.Now()
	if a.win != nil {
		time.AfterFunc(connectQuiet, func() { a.runUI(func() {}) }) // a frame to show the wait
		time.AfterFunc(connectStuck, func() { a.runUI(func() {}) }) // and one to offer 反馈
	}
	a.errorBanner = ""
	a.failedEP, a.failedMsg, a.failedPuzzling = "", "", false
	a.askingCode = ""
	a.autoSpawnedTerm = false
	a.reconnectSeq++
	seq := a.reconnectSeq
	a.dialEndpointAsync(endpoint, false, seq)
}

// hostAt is the ID of the computer listed at cands, "" when none is, or several are: whoever answers
// there must be that one (clientconn.ConnectOptions.ExpectedHostID).
func (a *App) hostAt(cands []string) string {
	found := ""
	for _, dh := range a.discovered {
		id := dh.Host.HostID
		if !securechan.IsHostID(id) || !slices.ContainsFunc(append([]string{dh.Endpoint}, dh.Others...), func(ep string) bool { return slices.Contains(cands, ep) }) {
			continue
		}
		if found != "" && found != id {
			return ""
		}
		found = id
	}
	return found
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
	takeOffers := a.noteOffer
	if a.viewer {
		takeOffers = nil
	}
	expect := a.desiredHost
	if isAutoResume {
		cands = clientconn.ResumeEndpoints(cands, expect, a.group)
	} else if a.group != nil && securechan.IsHostID(expect) {
		cands = a.group.WithRelay(cands, expect)
	}
	if expect != "" {
		a.trail.Begin(expect)
	} else {
		a.trail.Begin(strings.Join(cands, ","))
	}
	go func() {
		defer dialCancel()
		began := time.Now()
		ep := endpoint
		var preConn *clientconn.Prepared
		reuse := a.sessions().Has(expect)
		if !reuse {
			ep, preConn = clientconn.RaceTransport(dialCtx, cands, clientconn.RaceOptions{ExpectedHostID: expect, Store: a.authStore})
		}
		if dialCtx.Err() != nil {
			if preConn != nil {
				preConn.Close()
			}
			return
		}
		if !reuse && preConn == nil {
			a.trail.NoAnswer(cands, time.Since(began))
		}
		if ep == "" {
			ep = endpoint
		}
		// A queued event belongs to the pane that owned the session at receipt.
		post := func(f func()) {
			a.runUI(func() {
				if seq == a.reconnectSeq {
					f()
				}
			})
		}
		// A host may restart as soon as it sends its first snapshot. Queue
		// disconnect after the UI has been told which connection it owns.
		ready := make(chan struct{})
		defer close(ready)
		makeCallbacks := func() clientconn.Callbacks {
			return clientconn.Callbacks{
				OnSnapshot: func(s protocol.StateSnapshot) {
					post(func() {
						a.pruneThumbnails(s, a.stillJPEG)
						if a.splitParent != nil {
							wasLocked := a.snapshot.Host.ScreenLocked
							a.snapshot = s
							if wasLocked && !s.Host.ScreenLocked && a.activeWindow != nil {
								a.openWindowStream(*a.activeWindow)
							}
							return
						}
						was := a.snapshot.Host
						wasLocked := was.ScreenLocked
						a.noteAIStatus(s)
						a.settleTerms(&s)
						a.snapshot = s
						a.openStarted(s)
						a.menuBarFollows()
						a.rememberTerminals(s)
						a.keepRecords()
						a.noteUnlocked(was)
						if !wasLocked && s.Host.ScreenLocked {
							a.unlockFailedThisLock = false
						}
						if s.Host.ScreenLocked {
							a.maybeAutoUnlockRemoteHost(s.Host)
						} else if wasLocked {
							a.unlockInProgress = false
							if a.mode == modeWindowStream && a.activeWindow != nil && a.conn != nil {
								a.syncStreamCodec(a.conn)
								a.syncDesktopDisplayFit(a.conn)
								fps, maxW, qual, adaptive, _, _ := a.presetParams()
								_ = a.conn.StartWindowStreamEx(a.activeWindow.WindowID, fps, a.effectiveStreamMaxW(maxW), qual, a.effectiveShowCursor(), adaptive)
							}
						}
						// The phone layout's 终端 is a list to pick from: it opens none by itself.
						if a.desktop && a.page == navTerminals && a.termWidget == nil && len(s.Sessions) > 0 {
							a.ensureDefaultTerminal() // the one just asked for, not an older one
						}
					})
				},
				OnFileOffer: takeOffers,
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
						post(func() {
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
				OnThumbnail: func(th protocol.WindowThumbnail) { a.onThumbnail(th, post) },
				OnAppIcon: func(ic protocol.AppIcon) {
					post(func() {
						a.onViewerIcon(ic)
						a.onListIcon(a.snapshot.Host.HostID, ic)
					})
				},
				OnAppList: func(l protocol.AppList) {
					post(func() { a.onAppList(a.snapshot.Host.HostID, l) })
				},
				OnSystemStats: func(s protocol.SystemStats) {
					post(func() { a.onSystemStats(a.snapshot.Host.HostID, s) })
				},
				OnPopup: func(notice protocol.WindowPopupNotice) {
					post(func() {
						cp := notice.PopupWindow
						a.popupCandidate = &cp
					})
				},
				OnClipboard: func(text string, _ bool) {
					post(func() {
						// Sync system clipboard silently without injecting into the transfer/chat feed.
						if a.splitParent == nil && a.noteRemoteClipboard(text) && a.settings.AutoClipboardSync && a.hasSvc {
							a.services.WriteClipboard(text)
						}
					})
				},
				OnClipboardImage: func(pngData []byte) {
					post(func() {
						if a.splitParent == nil && a.noteRemoteClipboardImage(pngData) && a.settings.AutoClipboardSync && a.hasSvc {
							a.services.WriteClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, pngData))))
						}
					})
				},
				OnRTT: func(rttMs int64) {
					post(func() {
						a.rttMs = rttMs
						a.rttHistory = append(a.rttHistory, rttMs)
						if len(a.rttHistory) > 18 {
							a.rttHistory = a.rttHistory[len(a.rttHistory)-18:]
						}
					})
				},
				OnStreamStats: func(st protocol.StreamStats) {
					a.trail.Saw(expect, st.AppVersion)
					post(func() { a.noteStreamStats(st) })
				},
				OnDirect: a.trail.Direct,
				OnRTCState: func(connected bool) {
					post(func() {
						changed := a.rtcConnected != connected
						a.rtcConnected = connected
						if changed && a.mode == modeWindowStream {
							a.pushStreamSettings()
						}
					})
				},
				OnUnlockResult: func(res protocol.UnlockHostResult) {
					post(func() {
						a.handleUnlockResult(res)
					})
				},
				OnError: func(code, message string) {
					if code == "audio_unavailable" || code == "audio_start_failed" {
						log.Printf("audio: remote host %s: %s", code, message)
						return // asked for with every picture, not by the user
					}
					post(func() {
						if code == "stream_start_failed" && a.isControllingLocalMac() {
							a.streamPermBlocked = true
							a.errorBanner = ""
							return
						}
						a.errorBanner = message
					})
				},
				OnDisconnect: func(err error) {
					<-ready
					post(func() {
						if seq != a.reconnectSeq {
							return
						}
						if errors.Is(err, clientconn.ErrHostDisconnected) {
							a.hostDisconnected()
							return
						}
						if a.conn == nil {
							return
						}
						a.keepRecordsNow()
						a.clearSessionThumbnails()
						a.trail.Lost(a.snapshot.Host.HostID, a.desiredEndpoint, err)
						if a.win != nil {
							time.AfterFunc(connectStuck, func() { post(func() {}) })
						}
						a.conn = nil
						a.rtcConnected = false
						a.streamStats = protocol.StreamStats{}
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
		mayAsk := !isAutoResume && !a.viewer
		// Only a live, manual dial may show a verification prompt. post
		// discards late callbacks after cancellation or a change of device.
		onApproval := func(code string, _ protocol.HostInfo) {
			post(func() {
				if a.connecting {
					a.askingCode = code
				}
			})
		}
		began = time.Now()
		dialWait, tcpWait := clientconn.Patience(ep, len(clientconn.DedupeEndpoints(cands)) > 1, preConn != nil)
		cli, snap, err := clientconn.Connect(clientconn.ConnectOptions{
			Sessions:       a.sessions(),
			Endpoint:       ep,
			DialTimeout:    dialWait,
			TCPTimeout:     tcpWait,
			Store:          a.authStore,
			ICEServers:     protocol.DefaultSTUN(),
			ForceTCP:       forceTCP,
			Prepared:       preConn,
			ExpectedHostID: expect,
			Callbacks:      makeCallbacks(),
			Context:        dialCtx,
			UserInitiated:  mayAsk,
			AskApproval:    mayAsk,
			OnApproval:     onApproval,
		})
		if err != nil && dialCtx.Err() == nil {
			a.trail.Tried(ep, time.Since(began), err)
		}
		var denied *clientconn.ErrPairingDenied
		if err != nil && !errors.As(err, &denied) && !errors.Is(err, clientconn.ErrSelfConnect) && !errors.Is(err, clientconn.ErrHostDisconnected) && dialCtx.Err() == nil {
			fb := overlayFallback(cands, ep)
			if fb == "" && errors.Is(err, securechan.ErrHostIDMismatch) {
				// Another computer has this address now (or pretends to): the one picked may be at another.
				if i := slices.IndexFunc(cands, func(c string) bool { return c != ep }); i >= 0 {
					fb = cands[i]
				}
			}
			if fb != "" {
				post(func() { a.askingCode = "" })
				ep, began = fb, time.Now()
				dialWait, tcpWait = clientconn.Patience(fb, false, false)
				cli, snap, err = clientconn.Connect(clientconn.ConnectOptions{
					Endpoint:    fb,
					DialTimeout: dialWait,
					TCPTimeout:  tcpWait,
					Store:       a.authStore,
					ICEServers:  protocol.DefaultSTUN(),
					ForceTCP:    forceTCP,
					Callbacks:   makeCallbacks(),
					Context:     dialCtx, ExpectedHostID: expect, UserInitiated: mayAsk, AskApproval: mayAsk,
					OnApproval: onApproval,
				})
				if err != nil && dialCtx.Err() == nil {
					a.trail.Tried(fb, time.Since(began), err)
				}
			}
		}
		if err == nil && dialCtx.Err() == nil {
			ep = cli.Endpoint()
			a.trail.Connected(ep, snap.Host.HostID, "", time.Since(began))
		}

		a.runUI(func() {
			if seq != a.reconnectSeq {
				if cli != nil {
					_ = cli.Close()
				}
				return
			}
			a.connecting = false
			a.askingCode = ""
			if err != nil {
				if errors.Is(err, clientconn.ErrHostDisconnected) {
					a.hostDisconnected()
					return
				}
				if errors.Is(err, clientconn.ErrSelfConnect) {
					// Not something a retry fixes: this endpoint is this device's own host.
					a.reconnecting = false
					a.desiredEndpoint = ""
					a.desiredEndpoints = nil
					a.errorBanner = tr("无法连接并控制本机自身")
					a.page = navDevices
					return
				}
				if reason := approvalFailure(err); reason != "" {
					a.reconnecting = false
					a.desiredEndpoint = ""
					a.desiredEndpoints = nil
					a.wantTerm, a.failedEP = nil, rowEP
					a.failedMsg = reason
					a.page = navDevices
					return
				}
				if errors.Is(err, securechan.ErrHostIDMismatch) {
					a.reconnecting = false
					a.desiredEndpoint, a.desiredEndpoints = "", nil
					a.wantTerm, a.failedEP = nil, rowEP
					a.failedMsg = tr("该地址响应的设备与目标电脑身份不符，已中止连接。可能是 IP 已分配给其他设备，或存在安全风险")
					a.failedPuzzling = true
					a.page = navDevices
					return
				}
				if isAutoResume && a.desiredEndpoint != "" {
					a.reconnectAttempt++
					a.scheduleAutoReconnect(seq)
					return
				}
				// Said on the computer's own row (or under the list), not in a strip at the top.
				a.wantTerm, a.failedEP = nil, rowEP
				a.failedMsg, a.failedPuzzling = clientconn.DescribeDialError(err), true
				if a.failedMsg != "" {
					a.failedMsg = tr(a.failedMsg)
				} else {
					a.failedMsg = tr("无法连接电脑：") + err.Error()
				}
				// Away from home Tailscale is the way there; the account's relay is only a slow fallback.
				if !a.tailnetSignedIn() && !tailscaleAddr(rowEP) {
					a.failedMsg += tr("；跨网络连接建议两端登录内置 Tailscale")
				}
				return
			}

			a.syncStreamCodec(cli)
			a.forgetLockPreview(sideComputer{id: snap.Host.HostID, ep: cli.Endpoint()})
			a.clearSessionThumbnails()
			a.conn = cli
			a.rttMs, a.rttHistory = 0, nil // the last computer's
			cli.SetPrivacy(a.settings.PrivacyCurtain)
			a.snapshot = snap
			if reuse {
				// The retained connection suppresses unchanged thumbnails.
				if saved := a.lastWindows[snap.Host.HostID]; saved != nil {
					a.stillHost = snap.Host.HostID
					a.stillJPEG = make(map[uint32][]byte, len(saved.Windows))
					for _, w := range saved.Windows {
						a.stillJPEG[w.ID] = w.Still
					}
					a.pruneThumbnails(snap, a.stillJPEG)
				}
			}
			if a.splitParent != nil {
				a.reconnecting = false
				a.reconnectAttempt = 0
				if d, ok := a.chosenDisplay(); ok {
					a.openWindowStream(displayWindow(d))
					a.splitParent.focusPane()
				} else {
					a.failedMsg = tr("没有可用的显示器")
				}
				return
			}
			a.menuBarFollows()
			a.rememberWake(snap.Host)
			a.rememberTerminals(snap)
			a.noteUsed(snap.Host.HostID)
			a.desiredHost = snap.Host.HostID // reconnecting goes to this one only
			a.forgetEndedTerms(snap)
			a.sendQueued()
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
				if snap.Host.ScreenLocked && !snap.Host.SessionDisconnected && !a.settings.ViewOnly {
					// Stay on the device lock overlay until auto-unlock or password entry unlocks it.
					a.page = navDevices
					if !a.desktop {
						a.page = navWindows // the phone layout unlocks there
					}
				} else {
					a.openChosenDesktop(a.settings.ViewOnly)
				}
			}

			if isAutoResume {
				if a.mode == modeWindowStream && a.activeWindow != nil {
					resumedWin := resolveMatchingWindow(snap, *a.activeWindow)
					a.activeWindow = &resumedWin
					a.resetVideoQueue(&videoDecodeStream{windowID: resumedWin.WindowID})
					a.vdec.Reset()
					a.syncStreamCodec(cli)
					a.syncDesktopDisplayFit(cli)
					fps, maxW, qual, adaptive, _, _ := a.presetParams()
					_ = cli.StartWindowStreamEx(resumedWin.WindowID, fps, a.effectiveStreamMaxW(maxW), qual, a.effectiveShowCursor(), adaptive)
				}
				if a.termConn != nil && a.activeTermID != "" {
					if a.termWidget != nil {
						a.termWidget.ClearScreen()
					}
					_ = a.termConn.Rebind(cli)
				}
				return
			}
			a.openWantedTerm(snap)
			a.openWantedNew(snap)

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
							a.openWindowStream(w)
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

// jpegFrame owns the RGBA pixels passed to the UI. Hardware decode buffers
// are owned by the decoder and must never be reused for JPEG conversion.
type jpegFrame struct{ *image.RGBA }

func (a *App) showJPEG(img image.Image) {
	bounds := img.Bounds()
	rect := image.Rectangle{Max: bounds.Size()}
	frame, ok := a.streamFrame.(*jpegFrame)
	if !ok || frame.Rect != rect {
		frame = &jpegFrame{image.NewRGBA(rect)}
	}
	// Bitmap.Update accepts tightly packed RGBA directly. Repaint only on
	// the UI thread, at the next update, after the previous draw is done.
	draw.Draw(frame.RGBA, rect, img, bounds.Min, draw.Src)
	if a.streamBitmap == nil {
		a.streamBitmap = ui.NewBitmap(frame.RGBA)
	} else {
		a.streamBitmap.Update(frame.RGBA)
	}
	a.streamFrame = frame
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
				a.showJPEG(img)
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

// isAnnexBKeyframe reports whether an H.264/HEVC Annex-B frame contains an IDR / IRAP NAL unit.
func isAnnexBKeyframe(codec uint8, data []byte) bool {
	hevc := codec == protocol.CodecHEVC || codec == protocol.CodecHEVC444
	n := len(data)
	for i := 0; i+3 < n; {
		start := -1
		if data[i] == 0 && data[i+1] == 0 {
			if data[i+2] == 1 {
				start = i + 3
			} else if i+4 < n && data[i+2] == 0 && data[i+3] == 1 {
				start = i + 4
			}
		}
		if start >= 0 && start < n {
			b := data[start]
			if hevc {
				if t := (b >> 1) & 0x3F; t >= 16 && t <= 21 {
					return true
				}
			} else if b&0x1F == 5 {
				return true
			}
			i = start + 1
		} else {
			i++
		}
	}
	return false
}

// Each stream owns its four reusable output slots. Only the decode worker
// touches their contents. Dropping the stream releases both formats even if
// the worker waits indefinitely for the next picture.
type videoDecodeStream struct {
	windowID uint32
	pics     [4]platform.VideoPicture
	rgbas    [4]*image.RGBA
	next     int
	keyFails int
	pace     decodePace
}

type queuedVideo struct {
	protocol.VideoFrame
	stream *videoDecodeStream
}

// queueVideo keeps every video picture in order; when a keyframe arrives it preempts stale queued
// frames, and when the decoder falls behind it drops them all and keeps asking for a keyframe.
func (a *App) queueVideo(vf protocol.VideoFrame) {
	isKey := isAnnexBKeyframe(vf.Codec, vf.Data)
	a.videoQMu.Lock()
	stream := a.videoStream.Load()
	if stream == nil || stream.windowID != vf.WindowID {
		a.videoQMu.Unlock()
		return
	}
	frame := queuedVideo{vf, stream}
	if a.videoWaitKey == nil {
		a.videoWaitKey = make(map[uint32]bool)
	}
	if isKey {
		delete(a.videoWaitKey, vf.WindowID)
		for {
			select {
			case <-a.videoQ:
				continue
			default:
			}
			break
		}
		select {
		case a.videoQ <- frame:
		default:
		}
		a.videoQMu.Unlock()
		return
	}
	if a.videoWaitKey[vf.WindowID] {
		a.videoQMu.Unlock()
		a.askKeyframe(vf.WindowID)
		return
	}
	select {
	case a.videoQ <- frame:
		a.videoQMu.Unlock()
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
	a.videoWaitKey[vf.WindowID] = true
	a.videoQMu.Unlock()
	a.askKeyframe(vf.WindowID)
}

// Swap the stream and discard its compressed queue together so late frames
// cannot recreate a closed stream's buffers.
func (a *App) resetVideoQueue(stream *videoDecodeStream) {
	a.videoQMu.Lock()
	a.videoStream.Store(stream)
	clear(a.videoWaitKey)
	for {
		select {
		case <-a.videoQ:
			continue
		default:
		}
		break
	}
	a.videoQMu.Unlock()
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

// decodePace is how fast pictures come and how long decoding one takes, both smoothed.
type decodePace struct {
	last       time.Time
	gapMs, dMs float64
	slow       int
}

// note takes one decoded picture and reports whether they come faster than they can be decoded.
func (p *decodePace) note(began, done time.Time) bool {
	gap := done.Sub(p.last).Seconds() * 1000
	p.last = done
	p.dMs += (done.Sub(began).Seconds()*1000 - p.dMs) * 0.05
	if gap > 100 { // still for a while
		p.slow = 0
		return false
	}
	p.gapMs += (gap - p.gapMs) * 0.05
	enough := 7.8 // for 120 pictures a second
	if p.gapMs < 7.6 {
		enough = 6.5 // they come faster: for 144
	}
	if p.dMs < enough || p.gapMs > 14 {
		p.slow = 0
		return false
	}
	p.slow++
	return p.slow == 60
}

// noteDecode goes back to 60 pictures a second when this computer can't decode more.
func (a *App) noteDecode(stream *videoDecodeStream, began time.Time) {
	a.decodeUs.Store((a.decodeUs.Load()*4 + time.Since(began).Microseconds()) / 5)
	if !stream.pace.note(began, time.Now()) {
		return
	}
	a.postVideo(stream, func() {
		if !a.slowDecode && a.autoFPS() > 60 {
			a.slowDecode = true
			a.pushStreamSettings()
		}
	})
}

// videoFailed downgrades HEVC to H.264 first, and falls back to JPEG only if H.264 also fails.
func (a *App) videoFailed() {
	if !a.cantHEVC && (a.activeStreamCodec == "hevc" || a.activeStreamCodec == "hevc444") {
		a.cantHEVC = true
		a.cantFullColor = true
		log.Printf("video: HEVC decoder failed, falling back to H.264")
		a.pushStreamSettings()
		return
	}
	if !a.cantVideo {
		a.cantVideo = true
		log.Printf("video: the decoder does not work here, JPEG pictures instead")
		a.pushStreamSettings()
	}
}

// A previous stream can finish decoding after the same window has reopened.
func (a *App) postVideo(stream *videoDecodeStream, fn func()) {
	a.runUI(func() {
		if a.videoStream.Load() == stream {
			fn()
		}
	})
}

// videoDecodeWorker decodes video pictures with VideoToolbox:
// - Full-chroma 32-bit RGBA when HEVC 4:4:4 is active (razor-sharp colored UI text & code);
// - Zero-copy GPU NV12 when 4:2:0 video is active (流畅 / 省流 / H.264).
func (a *App) videoDecodeWorker() {
	for {
		select {
		case <-a.scanCtx.Done():
			return
		case frame := <-a.videoQ:
			stream := frame.stream
			if stream != a.videoStream.Load() {
				continue
			}
			vf := frame.VideoFrame
			n := len(vf.Data)
			began := time.Now()
			if mw, mh := platform.MaxVideoSize(); mw > 0 && (int(vf.Width) > mw || int(vf.Height) > mh) {
				a.postVideo(stream, func() { a.videoTooLarge(int(vf.Width), int(vf.Height)) })
				continue
			}
			a.vdec.FrameHint(int(vf.Width), int(vf.Height))
			if a.useRGBADecode.Load() && vf.Codec != protocol.CodecH264 {
				slot := &stream.rgbas[stream.next]
				stream.pics[stream.next] = platform.VideoPicture{}
				switch a.vdec.DecodeRGBA(vf.Data, true, slot) {
				case -1:
					if protocol.VideoIsKeyframe(vf.Codec, vf.Data) {
						stream.keyFails++
					}
					if stream.keyFails >= 2 {
						stream.keyFails = 0
						a.postVideo(stream, func() {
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
				stream.keyFails = 0
				a.noteDecode(stream, began)
				rgba := *slot
				stream.next = (stream.next + 1) % len(stream.rgbas)
				w, h := rgba.Rect.Dx(), rgba.Rect.Dy()
				a.postVideo(stream, func() {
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
					a.streamFrame = rgba
					a.noteFrame(w, h, n)
				})
				continue
			}

			pic := &stream.pics[stream.next]
			stream.rgbas[stream.next] = nil
			switch a.vdec.Decode(vf.Data, vf.Codec != protocol.CodecH264, pic) {
			case -1:
				if protocol.VideoIsKeyframe(vf.Codec, vf.Data) {
					stream.keyFails++
				}
				if stream.keyFails >= 3 {
					stream.keyFails = 0
					a.postVideo(stream, a.videoFailed)
				}
				a.askKeyframe(vf.WindowID)
				continue
			case 0:
				continue
			}
			stream.keyFails = 0
			a.noteDecode(stream, began)
			stream.next = (stream.next + 1) % len(stream.pics)
			img := &ui.YUVImage{Format: ui.NV12, Width: pic.W, Height: pic.H,
				Planes: [3][]byte{pic.Y, pic.UV}, Strides: [3]int{pic.YStride, pic.UVStride}, Matrix: ui.BT709}
			if !pic.BT709 {
				img.Matrix = ui.BT601
			}
			a.postVideo(stream, func() {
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
				a.streamFrame = img
				a.noteFrame(img.Width, img.Height, n)
			})
		}
	}
}

func (a *App) hostDisconnected() {
	a.disconnectRemote()
	clientconn.ForgetTyped(a.desiredHost)
	a.wantDesktop, a.wantStayOnDevice = false, false
	a.streamStats = protocol.StreamStats{}
	a.errorBanner = tr("对方电脑已断开连接")
	if a.onComputerPage() {
		a.page = navDevices
	}
}

func (a *App) disconnectRemote() { a.endRemote(false) }

func (a *App) endRemote(keep bool) {
	a.closeSplit(true)
	if a.dialCancel != nil {
		a.dialCancel()
		a.dialCancel = nil
	}
	a.desiredEndpoint = ""
	a.desiredEndpoints = nil
	a.reconnecting = false
	a.connecting = false // the dial just canceled reports to no one
	a.wantTerm = nil
	a.askingCode = ""
	a.reconnectSeq++
	a.keepRecordsNow()
	a.clearSessionThumbnails()
	a.closeActiveTermWidget()
	a.releaseDesktopInput()
	if a.conn != nil {
		c := a.conn
		a.conn = nil
		if keep {
			a.sessions().Keep(c)
		} else {
			c.Disconnect()
		}
	}
	a.activeWindow = nil
	a.popupCandidate = nil
	a.streamBitmap, a.streamFrame = nil, nil
	a.releaseVideoDecoder()
	a.rtcConnected = false
	a.mode = modeBrowser
	a.viewerTabs, a.viewerStills, a.viewerTab = nil, nil, 0
	a.letSoundGo()
}

func (a *App) openWindowStream(win protocol.WindowInfo) {
	if a.conn == nil {
		return
	}
	delete(a.aiUnseen, windowKey(win.WindowID))
	if a.split == nil && a.viewerSpawns() {
		a.spawnViewer(win)
		return
	}
	a.refreshPermissionsUI()
	cp := win
	a.activeWindow = &cp
	a.streamBitmap, a.streamFrame = nil, nil
	a.resetVideoQueue(&videoDecodeStream{windowID: win.WindowID})
	a.streamPermBlocked = false
	a.errorBanner = ""
	a.lastAutoFitW, a.lastAutoFitH = 0, 0
	a.openedDesktopStream()
	a.mode = modeWindowStream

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
	a.decodeMaxW = 0
	maxW = a.effectiveStreamMaxW(maxW)
	a.vdec.Reset()
	a.syncStreamCodec(a.conn)
	a.syncDesktopDisplayFit(a.conn)
	_ = a.conn.FocusWindow(win.WindowID)
	_ = a.conn.StartWindowStreamEx(win.WindowID, fps, maxW, qual, a.effectiveShowCursor(), adaptive)
	a.claimSound()
}

func (a *App) pushStreamSettings() {
	if a.conn == nil || a.activeWindow == nil {
		return
	}
	fps, maxW, qual, adaptive, _, _ := a.presetParams()
	maxW = a.effectiveStreamMaxW(maxW)
	_, codecChanged := a.syncStreamCodec(a.conn)
	fitRestart := a.syncDesktopDisplayFit(a.conn)
	if codecChanged || fitRestart {
		a.resetVideoQueue(&videoDecodeStream{windowID: a.activeWindow.WindowID})
		a.vdec.Reset()
		_ = a.conn.StartWindowStreamEx(a.activeWindow.WindowID, fps, maxW, qual, a.effectiveShowCursor(), adaptive)
		return
	}
	_ = a.conn.UpdateWindowStreamEx(a.activeWindow.WindowID, fps, maxW, qual, a.effectiveShowCursor(), adaptive)
}

func (a *App) leaveStreamToBrowser() {
	a.closeSplit(true)
	if a.mode == modeWindowStream {
		a.releaseDesktopInput()
		if a.conn != nil {
			_ = a.conn.StopWindowStream()
		}
		a.activeWindow = nil
		a.streamBitmap, a.streamFrame = nil, nil
		a.releaseVideoDecoder()
		if !a.viewer { // the next picture opened starts with its own tab
			a.viewerTabs, a.viewerTab, a.viewerStills = nil, 0, nil
		}
	}
	a.mode = modeBrowser
	a.letSoundGo()
}

// releaseVideoDecoder frees the native hardware/software video decoder and its DPB frame buffers
// when leaving a stream; the decoder recreates itself automatically on the next stream.
func (a *App) releaseVideoDecoder() {
	a.resetVideoQueue(nil)
	if a.vdec == nil {
		return
	}
	a.vdec.Reset()
	a.vdec.Close()
}

func (a *App) createAndOpenTerm(presetID, name string) {
	if a.conn == nil {
		return
	}
	a.selectConnected()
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
	opts := terminal.Options{Conn: rc, DarkTheme: terminal.DarkTheme(), OptionAsAlt: true}
	if a.desktop {
		opts.Theme, opts.DarkTheme, opts.Font = termTheme(false), termTheme(true), termFont
	}
	tWidget, err := terminal.New(opts)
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
	a.keepTermText(true)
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

// terminalInUse: another computer's terminal is open here and hasn't ended. While the connection is
// away it counts, as it may come back.
func (a *App) terminalInUse() bool {
	if a.termConn == nil || a.conn == nil {
		return a.termConn != nil
	}
	return slices.ContainsFunc(a.snapshot.Sessions, func(s protocol.TermSessionInfo) bool {
		return s.SessionID == a.activeTermID && s.Running
	})
}

// A restart also closes independent server windows and forwarded connections.
// Check them on the UI thread, even if their tab is not currently selected.
func (a *App) serverSessionInUse() bool {
	for _, term := range a.sshTerms {
		if term != nil && (term.phase == "open" || term.phase == "connecting") {
			return true
		}
	}
	for _, desk := range a.desks {
		if desk != nil && (desk.phase == "open" || desk.phase == "connecting") {
			return true
		}
	}
	a.fwdMu.Lock()
	defer a.fwdMu.Unlock()
	for _, fwd := range a.fwds {
		if fwd.conns > 0 {
			return true
		}
	}
	return false
}

// remoteBusy reports whether the app is in use for remote control: someone
// controls this Mac, it shows another computer or its terminal, or a viewer
// window is open. An automatic update waits for it to end. Being connected alone
// doesn't count: two Macs whose home pages show each other would wait forever.
func (a *App) remoteBusy() bool {
	if a.localHost != nil && a.localHost.InUse() {
		return true
	}
	busy := make(chan bool, 1)
	a.runUI(func() {
		busy <- (a.conn != nil && a.mode == modeWindowStream && a.activeWindow != nil) || a.terminalInUse() || a.serverSessionInUse()
	})
	select {
	case b := <-busy:
		if b {
			return true
		}
	case <-time.After(5 * time.Second):
		return true // the UI didn't answer: don't relaunch under it
	}
	return besides.n.Load() > 0 || viewerProcessRunning()
}
