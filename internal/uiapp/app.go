package uiapp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/jpeg"
	"math"
	"net"
	"path/filepath"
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
	"anyremote/internal/protocol"
	"anyremote/internal/relay"
)

const (
	TitleBarHeight = 46
)

type activeMode int

const (
	modeBrowser activeMode = iota
	modeWindowStream
)

type navPage int

const (
	navChats navPage = iota
	navDiffs
	navWindows
	navTerminals
	navHostSharing
	navPreferences
	navDevices
	navGateway
)

// App holds the pure mobile-first UI state of AnyRemote:
// - Split Handheld Console (edge-to-edge top video + ergonomic bottom thumbpad & scroll strip)
// - 1-Tap Portrait Full-Screen Reflow (auto-resizes remote AI/IDE windows to phone screen & restores on exit)
// - Native iOS 4-Tab Navigation (窗口 · 终端 · 设备 · 设置)
type App struct {
	configDir      string // where ui_settings.json lives; "" for the default config directory
	desktop        bool   // this frame uses the sidebar layout (see desktop_ui.go)
	win            *mygo.Window
	pendingUI      chan func()
	simulateMobile bool
	services       ui.Services
	hasSvc         bool
	authStore      *auth.Store
	scanner        *discovery.Scanner
	scanCtx        context.Context
	scanStop       context.CancelFunc
	settings       UserSettings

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
	perms               permState
	permScreenOK        bool
	permAccessOK        bool
	awaitingScreenGrant bool
	autoOpenWinID       uint32

	// Remote Connection & Seamless Auto-Reconnect State
	discovered       []discovery.DiscoveredHost
	endpointInput    string
	pinInput         string
	desiredEndpoint  string
	desiredPIN       string
	reconnecting     bool
	reconnectAttempt int
	reconnectSeq     uint64
	needPINPrompt    bool
	pinPromptHost    string // hostname of the computer asking for a pairing code
	pinPromptErr     string // why the last code was refused
	manualOpen       bool   // the 输入地址 card on the 电脑 page
	scanSheetOpen    bool
	connecting       bool
	errorBanner      string
	conn             *clientconn.Client
	rtcConnected     bool
	rttMs            int64
	snapshot         protocol.StateSnapshot

	// Active Window Remote Session, Handheld Console & Touch Gestures
	activeWindow      *protocol.WindowInfo
	popupCandidate    *protocol.WindowInfo
	streamBitmap      *ui.Bitmap
	streamPermBlocked bool
	frameSlot         chan protocol.VideoFrame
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

	// Native Semantic AI Sessions & Git Diff Approval State
	agentThreads      []protocol.AgentThreadSummary
	providerFilter    string
	activeThreadID    string
	activeThread      protocol.AgentThreadSnapshotPayload
	agentDraft        string
	promptAckBanner   string
	expandedThinking  map[string]bool
	gitDiff           protocol.GitDiffSnapshotPayload
	diffWorkspace     string
	commitDraft       string
	expandedDiffFiles map[string]bool

	hostPageVisible atomic.Bool // read by the timer goroutine

	// Pairing QR code of this Mac, made once per pairing link
	qrBitmap    *ui.Bitmap
	qrBitmapURL string

	// Connect gateway, as the phone sees it
	gatewayHosts     []relay.HostStatus
	gatewayErr       string
	gatewayLoading   bool
	gatewayFetchedAt time.Time
	gatewayEditing   bool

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
	InitialPIN         string
	InitialHostID      string
	AutoOpenWindowID   uint32
}

func New(opts Options) (*App, error) {
	store, err := auth.LoadOrCreateStore(opts.ConfigDir, "")
	if err != nil {
		return nil, err
	}
	scanCtx, scanStop := context.WithCancel(context.Background())
	scanner := discovery.NewScanner()
	scanner.Start(scanCtx, protocol.DefaultPort)

	localEP := fmt.Sprintf("127.0.0.1:%d", protocol.DefaultPort)
	ep := opts.InitialEndpoint
	isRemoteOnly := opts.SimulateMobile || runtime.GOOS == "ios" || runtime.GOOS == "android"
	if ep == "" && !isRemoteOnly {
		ep = localEP
	}

	cfg := loadUserSettings(opts.ConfigDir)
	if cfg.RelayHostID == "" && opts.InitialHostID != "" {
		cfg.RelayHostID = opts.InitialHostID
	}
	// Default to Handheld Trackpad Console for comfortable 1-thumb mobile control
	cfg.TrackpadMode = true

	initPage := navChats
	if isRemoteOnly {
		initPage = navDevices
	}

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
		expandedThinking:  make(map[string]bool),
		expandedDiffFiles: make(map[string]bool),
		endpointInput:     ep,
		pinInput:          opts.InitialPIN,
		autoOpenWinID:     opts.AutoOpenWindowID,
		frameSlot:         make(chan protocol.VideoFrame, 1),
		cursorRX:          0.5,
		cursorRY:          0.5,
		fpsTick:           time.Now(),
		unlockSaveChecked: true,
	}

	if opts.AutoStartLocalHost && !isRemoteOnly {
		a.startEmbeddedHost()
		if a.localHost != nil && a.pinInput == "" {
			a.pinInput = a.localHost.PIN()
		}
	}

	go a.frameDecodeWorker()
	return a, nil
}

func (a *App) saveSettings() {
	saveUserSettings(a.configDir, a.settings)
}

func (a *App) presetParams() (fps, maxW, qual int, adaptive bool, shortLabel, detail string) {
	switch a.settings.Preset {
	case qualityTurbo60:
		return 60, 1680, 74, false, "流畅 60FPS", "60 FPS · 1680px · Q74（低延迟高频交互）"
	case qualityHD60:
		return 60, 2300, 82, false, "均衡 2K", "60 FPS · 2300px · Q82（画质与带宽平衡）"
	case qualityRetina:
		return 60, 3200, 92, false, "Retina 原画", "60 FPS · 3200px · Q92（无损代码细节）"
	case qualityDataSaver:
		return 15, 1280, 52, false, "省流模式", "15 FPS · 1280px · Q52（移动热点极省流量）"
	case qualityCustom:
		return a.settings.CustomFPS, a.settings.CustomMaxWidth, a.settings.CustomQuality, false,
			fmt.Sprintf("自定义 %dFPS", a.settings.CustomFPS),
			fmt.Sprintf("%d FPS · %dpx · Q%d（手动指定参数）", a.settings.CustomFPS, a.settings.CustomMaxWidth, a.settings.CustomQuality)
	default:
		return 30, 1680, 70, true, "自动 ABR", "弱网动态自适应（12~60 FPS · 960~2300px 自动升降级）"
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

func (a *App) OpenHostSharing() {
	if a.mode == modeWindowStream {
		a.leaveStreamToBrowser()
	}
	a.page = navDevices
}

func (a *App) OpenConnectModal() {
	if a.mode == modeWindowStream {
		a.leaveStreamToBrowser()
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
	win.OnClosed(func() {
		a.cleanup()
	})
	a.refreshPermissionsUI()

	if a.localHostOn && a.conn == nil && !a.connecting {
		a.connectToEndpoint(a.endpointInput, a.pinInput)
	} else if runtime.GOOS == "ios" && a.endpointInput != "" && a.pinInput != "" && a.conn == nil && !a.connecting {
		a.autoConnectMobileCandidates(a.endpointInput, a.pinInput)
	}

	go func() {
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
		for {
			select {
			case <-a.scanCtx.Done():
				return
			case <-secTick.C:
				// The pairing code's countdown on 本机被控 ticks once a second.
				if a.hostPageVisible.Load() {
					a.runUI(func() {})
				}
			case <-discTick.C:
				list := a.scanner.List()
				a.runUI(func() {
					a.discovered = list
				})
			case <-permCh:
				a.runUI(func() {
					a.refreshPermissionsUI()
				})
			}
		}
	}()
}

func (a *App) cleanup() {
	a.OnAppSuspendOrExit()
	a.scanStop()
	a.disconnectRemote()
	a.stopEmbeddedHost()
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
		ICEServers: []string{"stun:stun.l.google.com:19302"},
		Advertise:  true,
		RelayURL:   a.hostRelayURL(),
		RelayToken: a.settings.RelayToken,
	})
	if err != nil {
		a.localHostErr = err.Error()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := srv.Start(ctx); err != nil {
		cancel()
		a.localHostErr = fmt.Sprintf("端口 %d 已被占用", protocol.DefaultPort)
		return
	}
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

	t := appleMobileTheme(c.Theme())
	c.SetTheme(t)
	a.hostPageVisible.Store(a.page == navHostSharing && a.mode != modeWindowStream)
	if !a.hasSvc {
		a.services = c.Services()
		a.hasSvc = true
	}

	c.OnShortcut(ui.Cmd, ui.KeyK, func() {
		a.OpenConnectModal()
	})
	c.OnShortcut(ui.Cmd, ui.KeyComma, func() {
		a.OpenPreferences()
	})
	c.OnShortcut(ui.Cmd|ui.Shift, ui.KeyM, func() {
		a.CycleMobilePreview()
	})

	winW, winH := c.Size()
	_, rightSafe, bottomSafe, leftSafe := c.SafeArea()
	kbdOpen := bottomSafe > 100
	bar := c.TitleBar()
	c.Root().Background(t.Background)

	leftPad := max(float32(14), leftSafe+12)
	if bar.Left > 0 {
		leftPad = bar.Left + 10
	}
	rightInset := max(bar.Right, rightSafe)

	ui.Column(c).Fill().Background(t.Background).Children(func() {
		blurSink := ui.Box(c.Key("__blur_sink__")).Absolute().Left(0).Top(0).Size(0, 0).Focusable().FocusRing(false)
		if a.kbdFocusTarget == "__blur__" {
			blurSink.Focus()
			a.kbdFocusTarget = ""
		}

		desk := a.desktopLayout(winW)
		a.desktop = desk && a.mode != modeWindowStream
		if a.desktop {
			a.renderDesktopShell(c, winW, winH, rightInset, bottomSafe)
			return
		}

		a.renderMobileTopBar(c, winW, winH, leftPad, rightInset, bottomSafe)
		ui.Divider(c)
		a.renderBanners(c)

		if a.mode == modeWindowStream {
			a.renderStreamStudio(c, winW, winH, bottomSafe)
			if a.activeWindow != nil {
				a.renderMobileStreamSheet(c, *a.activeWindow)
			}
			return
		}

		// Pages scroll under the floating glass tab bar; those with their own bottom bar
		// (a terminal, a conversation's composer) end above it instead.
		ownsBottom := a.page == navTerminals || (a.page == navChats && a.activeThreadID != "")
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
		a.renderScanSheet(c)
	})
}

// renderBanners shows the unlock, error and new-popup strips under the top bar.
func (a *App) renderBanners(c *ui.Context) {
	t := c.Theme()
	a.renderTopUnlockBanners(c)

	if a.errorBanner != "" {
		ui.Row(c).FillWidth().Padding(8, 14).Gap(8).AlignItems(ui.Center).
			Background(t.Surface).Children(func() {
			ui.Text(c, a.errorBanner).FontSize(12).TextColor(t.Danger).Grow(1)
			if a.needPINPrompt {
				if ui.Button(c, "去配对").Clicked() {
					a.page = navDevices
					a.errorBanner = ""
				}
			}
			if toolbarIconButton(c.Key("close-err"), "xmark", svgClose, "关闭", false).Clicked() {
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
			ui.Textf(c, "新弹窗：%s", pop.Title).FontSize(12).Grow(1).SingleLine()
			if ui.PrimaryButton(c, "切换").Clicked() {
				a.popupCandidate = nil
				a.openWindowStream(pop, false)
			}
			if toolbarIconButton(c.Key("close-pop"), "xmark", svgClose, "忽略", false).Clicked() {
				a.popupCandidate = nil
			}
		})
		ui.Divider(c)
	}

}

// renderPage renders the current page's content.
func (a *App) renderPage(c *ui.Context) {
	switch a.page {
	case navChats:
		a.renderNativeChatsTab(c)
	case navDiffs:
		a.renderNativeDiffsTab(c)
	case navDevices:
		a.renderMobileDevicesPage(c)
	case navHostSharing:
		a.renderHostSharingPage(c)
	case navGateway:
		a.renderGatewayPage(c)
	case navTerminals:
		a.renderTerminalView(c)
	case navPreferences:
		a.renderPreferencesPage(c)
	default:
		a.renderMobileWindowsHome(c)
	}
}

func (a *App) renderMobileTopBar(c *ui.Context, winW, winH, leftPad, rightInset, bottomSafe float32) {
	t := c.Theme()
	kbdOpen := bottomSafe > 100
	barH := float32(TitleBarHeight)
	if winW > winH && winH < 480 {
		barH = 40
	}

	ui.Row(c).Height(barH).Shrink(0).FillWidth().
		Padding(0, rightInset+12, 0, leftPad).Gap(6).AlignItems(ui.Center).
		DragWindow().Children(func() {

		// Active Remote Window Session Top Bar
		if a.mode == modeWindowStream && a.activeWindow != nil && (a.conn != nil || a.reconnecting) {
			winInfo := *a.activeWindow
			backLbl := "返回"
			if a.portraitReflowActive || a.snapshot.Host.ResizedWindows > 0 {
				backLbl = "返回并还原"
			}
			if toolbarBackButton(c, backLbl) {
				wasReflow := a.portraitReflowActive || a.snapshot.Host.ResizedWindows > 0
				a.leaveStreamToBrowser()
				if wasReflow {
					c.Toast("已自动还原电脑窗口尺寸")
				}
			}

			ui.Row(c).Gap(5).AlignItems(ui.Center).Grow(1).Basis(0).MinWidth(0).Clip().Children(func() {
				ui.Text(c, winInfo.AppName).FontSize(13.5).Bold().Shrink(1).MinWidth(0).SingleLine()
				if a.settings.ViewOnly {
					ui.Box(c).Padding(2, 5).Radius(4).Shrink(0).Background(t.Warning.Alpha(0.16)).Children(func() {
						ui.Text(c, "仅观看").FontSize(10).Bold().TextColor(t.Warning).SingleLine()
					})
				}
			})

			if !a.settings.ViewOnly {
				if toolbarIconButton(c.Key("tb-mkbd"), "keyboard", svgKeyboard, "弹起/收起手机键盘", kbdOpen || a.showTouchDock).Clicked() {
					a.toggleStreamKeyboard(winW, winH, bottomSafe)
				}
			}

			protoTag := "TCP"
			if a.rtcConnected && !a.settings.ForceTCP {
				protoTag = "P2P"
			}
			toolbarMenuButton(c.Key("tb-mnet"), "wifi", svgNetwork, fmt.Sprintf("%s %dms", protoTag, a.rttMs), false, func(m *ui.Menu) {
				a.buildNetworkMenu(m)
			})

			if toolbarIconButton(c.Key("tb-msheet"), "slider.horizontal.3", svgSliders, "控制面板", a.mobileSheetOpen).Clicked() {
				a.mobileSheetOpen = !a.mobileSheetOpen
			}
			return
		}

		// Native Conversation Detail Top Bar (< 会话 + 2-Line Title/Workspace + Diff Badge + Window Peek)
		if a.page == navChats && a.activeThreadID != "" {
			if !a.desktop && toolbarBackButton(c, "会话") {
				a.closeAgentThreadToInbox()
			}
			sum := a.activeThread.Summary
			title := sum.Title
			if title == "" {
				title = "AI 会话"
			}
			ui.Column(c).Grow(1).MinWidth(0).Gap(1).Padding(0, 4).Children(func() {
				ui.Text(c, title).FontSize(13.5).Bold().SingleLine()
				var metaParts []string
				if sum.Workspace != "" {
					metaParts = append(metaParts, filepath.Base(sum.Workspace))
				}
				if sum.Model != "" {
					metaParts = append(metaParts, sum.Model)
				}
				if len(metaParts) > 0 {
					ui.Text(c, strings.Join(metaParts, " · ")).FontSize(10.5).TextColor(t.TextMuted).SingleLine()
				}
			})

			if sum.Workspace != "" {
				diffCnt := sum.ChangedFiles
				if a.gitDiff.Workspace == sum.Workspace && len(a.gitDiff.Files) > 0 {
					diffCnt = len(a.gitDiff.Files)
				}
				diffBtn := ui.ButtonBase(c.Key("jump-diff")).Height(26).Padding(0, 9).Radius(13).Shrink(0).Center().
					Background(t.Accent.Alpha(0.14))
				diffBtn.Children(func() {
					lbl := "代码变更"
					if diffCnt > 0 {
						lbl = fmt.Sprintf("审批变更 (%d)", diffCnt)
					}
					ui.Text(c, lbl).FontSize(11).Bold().TextColor(t.Accent).SingleLine()
				})
				if diffBtn.Clicked() {
					a.diffWorkspace = sum.Workspace
					if a.conn != nil {
						_ = a.conn.GetGitDiff(sum.Workspace)
					}
					a.page = navDiffs
				}
			}

			// Optional 1-tap peek at the desktop window if open
			if win, ok := a.findMatchingOpenWindow(sum.Provider); ok {
				if toolbarIconButton(c.Key("tb-peek-win"), "macwindow", svgWindow, "查看电脑窗口画面", false).Clicked() {
					a.openWindowStreamWithMode(win, ConvertHandheldSplit)
				}
			}
			return
		}

		// Standard Mobile Top Bar: Connected Host Pill on Left + Contextual Action on Right
		switch a.page {
		case navDiffs:
			if toolbarBackButton(c, "会话") {
				a.page = navChats
			}
			ui.Text(c, "代码变更").FontSize(15).Bold()
			ui.Spacer(c)
			if a.conn != nil {
				if toolbarIconButton(c.Key("m-ref-diff"), "arrow.clockwise", svgRefresh, "刷新 Git 变更", false).Clicked() {
					_ = a.conn.GetGitDiff(a.diffWorkspace)
				}
			}

		case navTerminals:
			ui.Text(c, "持久终端").FontSize(16).Bold()
			ui.Spacer(c)
			if a.conn != nil {
				if toolbarIconButton(c.Key("m-term-kbd"), "keyboard", svgKeyboard, "弹起/收起键盘", kbdOpen).Clicked() {
					if kbdOpen {
						a.dismissKeyboard()
					} else {
						a.requestInputFocus("mterm")
					}
				}
				ui.PopoverMenuButton(c.Key("m-newterm"), "新建", func(m *ui.Menu) {
					if m.Item("系统默认 Shell").Chosen() {
						a.createAndOpenTerm("shell", "终端")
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
				if toolbarBackButton(c, "返回") {
					a.page = navWindows
				}
			}
			ui.Text(c, "电脑").FontSize(17).Bold()
			ui.Spacer(c)
			if !a.desktop && toolbarIconButton(c.Key("m-prefs-dev"), "gearshape", svgGear, "偏好设置", false).Clicked() {
				a.page = navPreferences
			}

		case navHostSharing:
			if !a.desktop && toolbarBackButton(c, "电脑") {
				a.page = navDevices
			}
			ui.Text(c, "本机被控").FontSize(15).Bold()
			ui.Spacer(c)

		case navGateway:
			if !a.desktop && toolbarBackButton(c, "电脑") {
				a.page = navDevices
			}
			ui.Text(c, "Connect 网关").FontSize(15).Bold()
			ui.Spacer(c)
			if a.settings.RelayURL != "" {
				if toolbarIconButton(c.Key("gw-ref"), "arrow.clockwise", svgRefresh, "刷新", a.gatewayLoading).Clicked() {
					a.refreshGateway()
				}
			}

		case navPreferences:
			if !a.desktop && toolbarBackButton(c, "返回") {
				a.page = navChats
			}
			ui.Text(c, "偏好设置").FontSize(15).Bold()
			ui.Spacer(c)

		default:
			// Tappable Host Switcher Pill at top-left!
			hostName := "点击连接电脑"
			dotCol := t.TextMuted
			if a.conn != nil {
				dotCol = t.Success
				if a.isControllingLocalMac() {
					hostName = "此 Mac"
				} else if a.snapshot.Host.Hostname != "" {
					hostName = a.snapshot.Host.Hostname
				} else {
					hostName = a.conn.Endpoint()
				}
			} else if a.reconnecting {
				dotCol = t.Warning
				hostName = "重连中…"
			}

			hostBtn := ui.ButtonBase(c.Key("top-host-pill")).Height(30).Padding(0, 10).Radius(15).
				Background(t.Surface).Border(1, t.Border).AlignItems(ui.Center)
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
				if toolbarIconButton(c.Key("m-host-page"), "iphone.and.arrow.forward", svgPhone, "让手机连到这台电脑", false).Clicked() {
					a.page = navHostSharing
				}
			}
			if a.conn != nil {
				if toolbarIconButton(c.Key("m-ref"), "arrow.clockwise", svgRefresh, "刷新", false).Clicked() {
					_ = a.conn.RefreshState()
					_ = a.conn.ListAgentThreads()
					_ = a.conn.GetGitDiff(a.diffWorkspace)
				}
			}
			if !a.desktop && toolbarIconButton(c.Key("m-prefs"), "gearshape", svgGear, "偏好设置", false).Clicked() {
				a.page = navPreferences
			}
		}
	})
}

func (a *App) findMatchingOpenWindow(provider string) (protocol.WindowInfo, bool) {
	for _, app := range a.snapshot.Apps {
		if len(app.Windows) == 0 {
			continue
		}
		if app.ID == provider || strings.Contains(strings.ToLower(app.Name), provider) {
			return app.Windows[0], true
		}
	}
	return protocol.WindowInfo{}, false
}

// MARK: - Mobile Windows Home (iOS App Cards with Dual [掌机触控] + [竖屏满屏] Entry!)

type appWinItem struct {
	app  protocol.AppEntry
	win  *protocol.WindowInfo
	idle bool
}

func (a *App) renderMobileWindowsHome(c *ui.Context) {
	t := c.Theme()
	ui.Scroll(c).Grow(1).Basis(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().Padding(14, 16, 28, 16).Gap(16).Children(func() {

			if a.conn == nil {
				ui.Column(c).FillWidth().Padding(64, 16).Center().Gap(12).Children(func() {
					sf(c, "laptopcomputer.and.iphone", svgLaptop, 36).Color(t.TextMuted)
					msg := "尚未连接电脑主机"
					if a.connecting {
						msg = "正在连接电脑主机…"
					}
					ui.Text(c, msg).FontSize(14).Bold().TextColor(t.TextMuted)
					if !a.connecting {
						if ui.PrimaryButton(c, "前往选择电脑").Clicked() {
							a.page = navDevices
						}
					}
				})
				return
			}

			// Search Bar
			ui.SearchField(c, &a.searchQuery).Placeholder("搜索电脑上的应用或窗口…").FillWidth()

			// 1-Tap Restore All Resized Windows Banner (whenever any Mac window is in mobile portrait dimensions)
			if a.hasAnyShrunkRemoteWindows() {
				ui.Row(c.Key("winhome-restore-all")).FillWidth().Padding(11, 14).Gap(10).Radius(12).AlignItems(ui.Center).
					Background(t.Accent.Alpha(0.12)).Border(1, t.Accent.Alpha(0.38)).Children(func() {
					sf(c, "arrow.up.left.and.arrow.down.right", svgFit, 16).Color(t.Accent)
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Text(c, "检测到电脑窗口处于手机竖屏尺寸").FontSize(13).Bold().SingleLine()
						ui.Text(c, "一键恢复为电脑端原始宽屏窗口大小").FontSize(11.5).TextColor(t.TextMuted).SingleLine()
					})
					if ui.PrimaryButton(c.Key("btn-restore-all-wins"), "一键还原").Shrink(0).Clicked() {
						a.RestoreAllRemoteWindows()
						c.Toast("已还原全部电脑窗口尺寸")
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
						a.renderPermStatusRow(c, screenRecordingTitle(), "点下方窗口将直接弹系统授权框", a.permScreenOK, permissionflow.ScreenRecording, true)
					}
					if !a.permScreenOK && !a.permAccessOK {
						ui.Divider(c)
					}
					if !a.permAccessOK {
						a.renderPermStatusRow(c, accessibilityTitle(), "开启后允许触控点击与打字", a.permAccessOK, permissionflow.Accessibility, false)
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

			if len(featured) > 0 {
				ui.Column(c).FillWidth().Gap(10).Children(func() {
					ui.Text(c, "主力 AI 编程工作区").FontSize(12).Bold().TextColor(t.TextMuted).Padding(0, 4)
					for _, it := range featured {
						a.renderMobileWindowCard(c, it)
					}
				})
			}

			if len(others) > 0 {
				ui.Column(c).FillWidth().Gap(10).Children(func() {
					ui.Textf(c, "其他打开的电脑窗口 (%d)", len(others)).FontSize(12).Bold().TextColor(t.TextMuted).Padding(0, 4)
					for _, it := range others {
						a.renderMobileWindowCard(c, it)
					}
				})
			}
		})
	})
}

func (a *App) renderMobileWindowCard(c *ui.Context, item appWinItem) {
	t := c.Theme()
	if item.idle {
		ui.Column(c.Key("mcard-idle-"+item.app.ID)).FillWidth().Padding(14).Gap(12).Radius(14).
			Background(t.Surface).Border(1, t.Border).Children(func() {
			ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
				a.renderAppIcon(c, item.app, 42)
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, item.app.Name).FontSize(15).Bold().SingleLine()
					st := "当前未打开桌面窗口"
					if !item.app.InstalledGUI && !item.app.InstalledCLI {
						st = "电脑未安装此应用"
					}
					ui.Text(c, st).FontSize(12).TextColor(t.TextMuted).SingleLine()
				})
			})
			if item.app.InstalledCLI || item.app.InstalledGUI {
				ui.Row(c).FillWidth().Gap(8).Children(func() {
					if item.app.InstalledCLI {
						if ui.Button(c.Key("mc-cli-"+item.app.ID), "进入 CLI 终端").Grow(1).Clicked() {
							a.createAndOpenTerm(item.app.ID, item.app.Name)
						}
					}
					if item.app.InstalledGUI {
						if ui.PrimaryButton(c.Key("mc-open-"+item.app.ID), "在电脑上启动").Grow(1).Clicked() && a.conn != nil {
							_ = a.conn.LaunchApp(item.app.ID, "")
						}
					}
				})
			}
		})
		return
	}

	win := *item.win
	card := ui.Column(c.Key(fmt.Sprintf("mcard-win-%d", win.WindowID))).FillWidth().Padding(14).Gap(12).Radius(14).
		Background(t.Surface).Border(1, t.Border)
	card.ContextMenu(func(m *ui.Menu) {
		a.buildWindowActionMenu(m, item.app, win)
	})

	card.Children(func() {
		ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
			a.renderAppIcon(c, item.app, 44)
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				title := win.Title
				if title == "" {
					title = item.app.Name
				}
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Text(c, title).FontSize(14.5).Bold().Shrink(1).MinWidth(0).SingleLine()
					if win.Focused {
						ui.Box(c).Padding(2, 6).Radius(5).Background(t.Success.Alpha(0.16)).Shrink(0).Children(func() {
							ui.Text(c, "前台").FontSize(10).Bold().TextColor(t.Success)
						})
					}
				})
				ui.Textf(c, "%s · %.0f × %.0f", item.app.Name, win.Bounds.Width, win.Bounds.Height).
					FontSize(12).TextColor(t.TextMuted).SingleLine()
			})

			moreBtn := toolbarIconButton(c.Key(fmt.Sprintf("mmore-%d", win.WindowID)), "ellipsis.circle", svgMore, "更多操作", false)
			moreBtn.Menu(func(m *ui.Menu) {
				a.buildWindowActionMenu(m, item.app, win)
			})
		})

		// Three Purpose-Built Landscape-to-Portrait Entry Buttons on Each Window Card!
		secBg := secondaryFill(t)
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			colBtn := ui.ButtonBase(c.Key(fmt.Sprintf("m-col-%d", win.WindowID))).Grow(1).Basis(0).Height(36).Radius(10).Center().
				Background(secBg)
			if colBtn.Hovered() {
				colBtn.Background(t.SurfaceHover)
			}
			colBtn.Children(func() {
				ui.Text(c, "等高分栏").FontSize(12.5).Bold().TextColor(t.Text)
			})
			if colBtn.Clicked() {
				a.openWindowStreamWithMode(win, ConvertColumnSlice)
			}

			tpBtn := ui.ButtonBase(c.Key(fmt.Sprintf("m-tp-%d", win.WindowID))).Grow(1).Basis(0).Height(36).Radius(10).Center().
				Background(secBg)
			if tpBtn.Hovered() {
				tpBtn.Background(t.SurfaceHover)
			}
			tpBtn.Children(func() {
				ui.Text(c, "掌机触控").FontSize(12.5).Bold().TextColor(t.Text)
			})
			if tpBtn.Clicked() {
				a.openWindowStreamWithMode(win, ConvertHandheldSplit)
			}

			fsBtn := ui.ButtonBase(c.Key(fmt.Sprintf("m-fs-%d", win.WindowID))).Grow(1.12).Basis(0).Height(36).Radius(10).Center().
				Background(t.Accent)
			if fsBtn.Hovered() {
				fsBtn.Background(t.AccentHover)
			}
			fsBtn.Children(func() {
				ui.Text(c, "竖屏重排").FontSize(12.5).Bold().TextColor(ui.RGB(255, 255, 255))
			})
			if fsBtn.Clicked() {
				a.openWindowStreamWithMode(win, ConvertPortraitReflow)
			}
		})
	})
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
						{"竖屏重排", ConvertPortraitReflow},
						{"等高分栏", ConvertColumnSlice},
						{"掌机半屏", ConvertHandheldSplit},
						{"90°满屏", ConvertRotate90},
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
							ui.Textf(c, "需要「%s」权限", screenRecordingTitle()).FontSize(14.5).Bold()
							ui.Text(c, "请在系统设置中开启 AnyRemote 开关后点「重启进入」。").
								FontSize(12.5).TextColor(t.TextMuted).TextAlign(ui.Center)
							ui.Row(c).Gap(8).Children(func() {
								if ui.Button(c, "系统设置…").Clicked() {
									a.triggerPermissionGuide(permissionflow.ScreenRecording)
								}
								if ui.PrimaryButton(c, "重启进入").Clicked() {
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
						ui.Text(c, "正在接收电脑窗口画面…").FontSize(12.5).TextColor(ui.RGB(180, 180, 185))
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
					ui.Text(c, "重连中…").FontSize(11.5)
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
					{"◀ 左栏", 0.0},
					{"中栏", 0.5},
					{"右栏 ▶", 1.0},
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
							fg = ui.RGB(255, 255, 255)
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
	if len(a.snapshot.Sessions) > 0 {
		s := a.snapshot.Sessions[len(a.snapshot.Sessions)-1]
		a.attachRemoteTerm(s.SessionID, s.Title)
		return
	}
	if !a.autoSpawnedTerm {
		a.autoSpawnedTerm = true
		a.createAndOpenTerm("shell", "终端")
	}
}

func (a *App) renderTerminalView(c *ui.Context) {
	t := c.Theme()
	_, _, bottomSafe, _ := c.SafeArea()
	if a.conn == nil && !a.reconnecting {
		ui.Column(c).Grow(1).Basis(0).FillWidth().Center().Gap(10).Children(func() {
			sf(c, "terminal", svgTerminal, 30).Color(t.TextMuted)
			ui.Text(c, "先在「电脑」页连上一台电脑").FontSize(13.5).TextColor(t.TextMuted)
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
					if toolbarIconButton(c.Key("kill-cur-term"), "xmark", svgClose, "关闭当前终端会话", false).Clicked() {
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
						out = "$ (已连接远端持久终端，轻触屏幕或下方输入框弹起键盘)\n"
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

func (a *App) connectToEndpoint(endpoint, pin string) {
	a.disconnectRemote()
	a.desiredEndpoint = endpoint
	a.desiredPIN = pin
	a.connecting = true
	a.errorBanner = ""
	a.autoSpawnedTerm = false
	a.reconnectSeq++
	seq := a.reconnectSeq
	a.dialEndpointAsync(endpoint, pin, false, seq)
}

// autoConnectMobileCandidates races comma-separated candidate host endpoints (Wi-Fi LAN, USB-C NCM link, Tailscale)
// so an iPhone connects immediately over whichever network route reaches the Mac first.
func (a *App) autoConnectMobileCandidates(rawEndpoints, pin string) {
	parts := strings.Split(rawEndpoints, ",")
	var cands []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			cands = append(cands, p)
		}
	}
	if len(cands) == 0 {
		return
	}
	a.endpointInput = cands[0]
	if len(cands) == 1 {
		a.connectToEndpoint(cands[0], pin)
		return
	}
	a.connecting = true
	go func() {
		winnerCh := make(chan string, len(cands))
		for _, ep := range cands {
			ep := ep
			go func() {
				conn, err := net.DialTimeout("tcp", ep, 1500*time.Millisecond)
				if err == nil {
					_ = conn.Close()
					winnerCh <- ep
				} else {
					winnerCh <- ""
				}
			}()
		}
		chosen := ""
		for range cands {
			res := <-winnerCh
			if res != "" && chosen == "" {
				chosen = res
				break
			}
		}
		if chosen == "" {
			chosen = cands[0]
		}
		a.runUI(func() {
			a.endpointInput = chosen
			a.selectedHostID = chosen
			a.connectToEndpoint(chosen, pin)
		})
	}()
}

func (a *App) dialEndpointAsync(endpoint, pin string, isAutoResume bool, seq uint64) {
	forceTCP := a.settings.ForceTCP
	go func() {
		cli, snap, err := clientconn.Connect(clientconn.ConnectOptions{
			Endpoint:   endpoint,
			PIN:        pin,
			Store:      a.authStore,
			ICEServers: []string{"stun:stun.l.google.com:19302"},
			ForceTCP:   forceTCP,
			Callbacks: clientconn.Callbacks{
				OnSnapshot: func(s protocol.StateSnapshot) {
					a.runUI(func() {
						wasLocked := a.snapshot.Host.ScreenLocked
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
				OnVideoFrame: func(vf protocol.VideoFrame) {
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
				OnPopup: func(notice protocol.WindowPopupNotice) {
					a.runUI(func() {
						cp := notice.PopupWindow
						a.popupCandidate = &cp
					})
				},
				OnClipboard: func(text string) {
					a.runUI(func() {
						if a.settings.AutoClipboardSync && a.hasSvc && text != "" {
							a.services.WriteClipboard(text)
						}
					})
				},
				OnRTT: func(rttMs int64) {
					a.runUI(func() {
						a.rttMs = rttMs
					})
				},
				OnRTCState: func(connected bool) {
					a.runUI(func() {
						a.rtcConnected = connected
					})
				},
				OnAgentThreads: func(threads []protocol.AgentThreadSummary) {
					a.runUI(func() {
						a.agentThreads = threads
						if a.diffWorkspace == "" && len(threads) > 0 && threads[0].Workspace != "" {
							a.diffWorkspace = threads[0].Workspace
							if a.conn != nil {
								_ = a.conn.GetGitDiff(a.diffWorkspace)
							}
						}
					})
				},
				OnAgentThread: func(snap protocol.AgentThreadSnapshotPayload) {
					a.runUI(func() {
						if snap.Summary.ThreadID == a.activeThreadID {
							a.activeThread = snap
						}
					})
				},
				OnAgentPromptAck: func(ack protocol.AgentPromptAckPayload) {
					a.runUI(func() {
						a.promptAckBanner = ack.Note
					})
				},
				OnGitDiff: func(diff protocol.GitDiffSnapshotPayload) {
					a.runUI(func() {
						a.gitDiff = diff
						if diff.Workspace != "" {
							a.diffWorkspace = diff.Workspace
						}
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
			},
		})

		a.runUI(func() {
			if seq != a.reconnectSeq {
				if cli != nil {
					_ = cli.Close()
				}
				return
			}
			a.connecting = false
			if err != nil {
				if errors.Is(err, clientconn.ErrPINRequired) {
					a.reconnecting = false
					a.needPINPrompt = true
					a.pinPromptHost = snap.Host.Hostname
					a.pinPromptErr = ""
					a.page = navDevices
					return
				}
				if msg := pairingErrorMessage(err); msg != "" {
					a.reconnecting = false
					a.needPINPrompt = true
					a.pinPromptErr = msg
					a.page = navDevices
					return
				}
				if isAutoResume && a.desiredEndpoint != "" {
					a.reconnectAttempt++
					a.scheduleAutoReconnect(seq)
					return
				}
				a.errorBanner = "无法连接电脑：" + err.Error()
				return
			}

			a.conn = cli
			a.snapshot = snap
			a.reconnecting = false
			a.reconnectAttempt = 0
			a.needPINPrompt = false
			a.unlockInProgress = false
			a.unlockFailedThisLock = false
			a.errorBanner = ""
			a.refreshPermissionsUI()
			a.maybeAutoUnlockRemoteHost(snap.Host)
			if !isAutoResume && a.page == navDevices {
				a.page = navChats
			}
			_ = cli.ListAgentThreads()
			if a.activeThreadID != "" {
				_ = cli.WatchAgentThread(a.activeThreadID)
			}
			_ = cli.GetGitDiff(a.diffWorkspace)

			if isAutoResume {
				if a.mode == modeWindowStream && a.activeWindow != nil {
					resumedWin := resolveMatchingWindow(snap, *a.activeWindow)
					a.activeWindow = &resumedWin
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

			if a.autoOpenWinID > 0 {
				targetID := a.autoOpenWinID
				a.autoOpenWinID = 0
				for _, app := range snap.Apps {
					for _, w := range app.Windows {
						if w.WindowID == targetID {
							a.openWindowStream(w, false)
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
	pin := a.desiredPIN
	go func() {
		select {
		case <-a.scanCtx.Done():
			return
		case <-time.After(delay):
			a.runUI(func() {
				if !a.reconnecting || seq != a.reconnectSeq || ep == "" {
					return
				}
				a.dialEndpointAsync(ep, pin, true, seq)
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
			})
		}
	}
}

func (a *App) disconnectRemote() {
	a.disablePortraitReflowAndRestore()
	a.desiredEndpoint = ""
	a.desiredPIN = ""
	a.reconnecting = false
	a.reconnectSeq++
	a.closeActiveTermWidget()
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
	fps, maxW, qual, adaptive, _, _ := a.presetParams()
	_ = a.conn.FocusWindow(win.WindowID)
	_ = a.conn.StartWindowStreamEx(win.WindowID, fps, maxW, qual, a.effectiveShowCursor(), adaptive)
}

func (a *App) pushStreamSettings() {
	if a.conn == nil || a.activeWindow == nil {
		return
	}
	fps, maxW, qual, adaptive, _, _ := a.presetParams()
	_ = a.conn.UpdateWindowStreamEx(a.activeWindow.WindowID, fps, maxW, qual, a.effectiveShowCursor(), adaptive)
}

func (a *App) leaveStreamToBrowser() {
	if a.mode == modeWindowStream {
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
	a.closeActiveTermWidget()

	rc, err := a.conn.OpenTermConn(sessionID, 80, 32)
	if err != nil {
		a.errorBanner = err.Error()
		return
	}
	tWidget, err := terminal.New(terminal.Options{
		Conn:        rc,
		DarkTheme:   terminal.DarkTheme(),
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
