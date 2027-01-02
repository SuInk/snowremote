package uiapp

import (
	"fmt"
	"math"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"anyremote/internal/clientconn"
	"anyremote/internal/permissionflow"
	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

// MARK: - One window, on the desktop
//
// On the desktop a remote window opens in the main area, beside the sidebar, shown as it is (no
// phone layouts). The mouse and keyboard go straight to it: the pointer's place over the picture is
// sent as 0–1 coordinates of the window, as every client does; buttons, double clicks, drags and the
// wheel as they come; special keys and shortcuts as keys; typed text (input methods included, so
// Chinese composes here and arrives whole) as text.

// desktopStreamState lives on App.
type desktopStreamState struct {
	deskZoomState
	dsPinch           pinchSteps
	dsFocus           bool    // give the picture the keyboard on the next frame
	dsButton          int     // the mouse button held over the picture, plus one; 0 when none
	dsClicks          int     // the click count of that press
	dsLastRX          float64 // the last place sent, so a still pointer sends nothing
	dsLastRY          float64
	dsKeysDown        map[string]bool // keys sent down and not yet up
	dsCompose         string          // the input method's composition, shown over the picture
	wantDesktop       bool            // 查看屏幕 / 进入桌面 was pressed before the computer was connected or unlocked
	wantStayOnDevice  bool            // keep navDevices after connecting from the desktop device dashboard
	selectedDisplayID uint32          // display chosen on the device preview card (0 = main display)
	rttHistory        []int64         // recent RTT samples (ms) for the connection quality sparkline

	// Silky password & unlock flow state
	unlockShowPwd     bool      // reveal password characters while typing
	unlockErrAt       time.Time // timestamp of last wrong-password failure (drives macOS horizontal shake)
	blockedClosed     string    // whose notice was closed (input_blocked_ui.go)
	lockOpenedAt      time.Time // when the connected computer was last seen unlocking (lock_motion.go)
	pendingUnlockPwd  string    // password typed before TCP/WS handshake completed, sent right on connect
	pendingUnlockKeep bool      // remember-password flag captured alongside pendingUnlockPwd
	unlockSheetOpen   bool      // sheet to pre-save or update unlock password while remote Mac is unlocked
	vaultEditHostID   string    // inline password editor row expanded in 设置 › 凭证 › 电脑登录密码
	viewerFrameFitted bool      // viewer window has been sized to the live decoded frame's exact aspect ratio
	stagePhysW        int       // current physical pixel width of the stream stage on the local monitor
	stagePhysH        int       // current physical pixel height of the stream stage on the local monitor
	stageLogicalW     int       // current logical point width of the stream stage
	stageLogicalH     int       // current logical point height of the stream stage
	sentPictureW      int       // picture width used for the last stream size request
	lastFitW          int       // last display fit width sent to host (0 = remote native)
	lastFitH          int       // last display fit height sent to host
	stageResizeSeq    uint64    // debounce generation for window-resize stream resolution updates

	// Custom resolution dialog state (屏幕 › 自定义分辨率…)
	customResOpen    bool
	customResW       string
	customResH       string
	customResErr     string
	customResFocused bool

	// Auto-hidden stream bar state (fullscreen, or windowed when AutoHideStreamBar is enabled)
	fsTest             bool    // simulates win.IsFullScreen() in headless UI tests
	wasStreamBarHidden bool    // previous frame's isStreamBarAutoHidden() state
	winButtonsHidden   bool    // cached macOS traffic-light visibility state
	fsBarShown         bool    // whether the overlay bar is revealed at the top edge
	fsPointerY         float32 // latest pointer Y in window/stage DIPs while streaming
	fsFrameSeq         uint64  // incremented each overlay frame
	fsMenuSeq          uint64  // set to fsFrameSeq whenever a bar popover menu is open
}

func (a *App) setAutoHideStreamBar(on bool) {
	if a.settings.AutoHideStreamBar == on {
		return
	}
	a.settings.AutoHideStreamBar = on
	a.saveSettings()
	// Also sync any open beside viewer windows and snap their height to remove/add the 34pt bar.
	for _, v := range openViewers() {
		v.settings.AutoHideStreamBar = on
		if v.streamBitmap != nil {
			fw, fh := v.streamBitmap.Size()
			v.fitViewerWindow(float64(fw), float64(fh), false)
		}
	}
	if a.viewer && a.streamBitmap != nil {
		fw, fh := a.streamBitmap.Size()
		a.fitViewerWindow(float64(fw), float64(fh), false)
	}
}

const (
	desktopFitRemote = "remote"
	desktopFitLocal  = "local"
	desktopFitCustom = "custom"
)

// fitLocalScreenPoints converts a local stage's logical point size into a host virtual screen
// resolution within [560..1920] while preserving the exact aspect ratio (e.g. 2560×1440 → 1920×1080).
func fitLocalScreenPoints(w, h int) (int, int) {
	if w <= 0 || h <= 0 {
		return 0, 0
	}
	const maxSide = 1920.0
	fw, fh := float64(w), float64(h)
	if m := max(fw, fh); m > maxSide {
		scale := maxSide / m
		fw *= scale
		fh *= scale
	}
	return platform.ExactScreenSize(int(math.Round(fw)), int(math.Round(fh)))
}

func (a *App) desktopFitMode() string {
	switch a.settings.DesktopFitMode {
	case desktopFitLocal, desktopFitCustom:
		return a.settings.DesktopFitMode
	default:
		return desktopFitRemote
	}
}

func (a *App) desktopCustomSize() (int, int) {
	w, h := a.settings.DesktopCustomW, a.settings.DesktopCustomH
	if w <= 0 || h <= 0 {
		w, h = 1920, 1080
	}
	return platform.ExactScreenSize(w, h)
}

func (a *App) desiredDesktopFit() (int, int) {
	switch a.desktopFitMode() {
	case desktopFitLocal:
		w, h := a.stageLogicalW, a.stageLogicalH
		if (w < 320 || h < 200) && a.win != nil {
			cw, ch := a.win.ContentSize()
			if !a.viewer && a.sideShown() {
				cw -= int(math.Round(float64(a.sideWidth(float32(cw)))))
			}
			if !a.isStreamBarAutoHidden() {
				barH := 44
				if a.viewer {
					barH = ViewerBarHeight
				}
				ch -= barH
			}
			w, h = cw, ch
		}
		if w < 320 || h < 200 {
			return 0, 0
		}
		return fitLocalScreenPoints(w, h)
	case desktopFitCustom:
		return a.desktopCustomSize()
	default:
		return 0, 0
	}
}

// syncDesktopDisplayFit applies the active desktop screen mode (remote / local / custom) to cli.
// It reports needsRestart when switching between native remote display (0) and virtual screen (>0),
// because the host creates or tears down its virtual display on MsgStartWindowStream.
func (a *App) syncDesktopDisplayFit(cli *clientconn.Client) (needsRestart bool) {
	if cli == nil {
		return false
	}
	w, h := 0, 0
	if a.activeWindow != nil && protocol.IsDisplayStream(a.activeWindow.WindowID) {
		w, h = a.desiredDesktopFit()
	}
	cli.SetDisplaySize(w, h)
	wasZero := a.lastFitW == 0 || a.lastFitH == 0
	nowZero := w == 0 || h == 0
	needsRestart = wasZero != nowZero
	a.lastFitW, a.lastFitH = w, h
	return needsRestart
}

func (a *App) applyDesktopFit() {
	mode := a.desktopFitMode()
	a.settings.AutoFitRemoteWin = mode == desktopFitLocal
	a.lastAutoFitW, a.lastAutoFitH = 0, 0
	if a.conn == nil || a.activeWindow == nil {
		return
	}
	if protocol.IsDisplayStream(a.activeWindow.WindowID) {
		a.viewerFrameFitted = false
		a.pushStreamSettings()
		return
	}
	if mode == desktopFitCustom {
		cw, ch := a.desktopCustomSize()
		_ = a.conn.ResizeWindow(a.activeWindow.WindowID, float64(cw), float64(ch))
	}
}

func (a *App) setDesktopFitMode(mode string) {
	switch mode {
	case desktopFitLocal, desktopFitCustom:
	default:
		mode = desktopFitRemote
	}
	a.settings.DesktopFitMode = mode
	a.settings.AutoFitRemoteWin = mode == desktopFitLocal
	a.saveSettings()
	for _, v := range openViewers() {
		v.settings.DesktopFitMode = mode
		v.applyDesktopFit()
	}
	a.applyDesktopFit()
}

func (a *App) setDesktopCustomResolution(w, h int) {
	cw, ch := platform.ExactScreenSize(w, h)
	if cw <= 0 || ch <= 0 {
		return
	}
	a.settings.DesktopCustomW = cw
	a.settings.DesktopCustomH = ch
	a.settings.DesktopFitMode = desktopFitCustom
	a.settings.AutoFitRemoteWin = false
	a.saveSettings()
	for _, v := range openViewers() {
		v.settings.DesktopCustomW = cw
		v.settings.DesktopCustomH = ch
		v.settings.DesktopFitMode = desktopFitCustom
		v.applyDesktopFit()
	}
	a.applyDesktopFit()
}

func (a *App) openCustomResDialog() {
	cw, ch := a.desktopCustomSize()
	a.customResW = strconv.Itoa(cw)
	a.customResH = strconv.Itoa(ch)
	a.customResErr = ""
	a.customResFocused = false
	a.customResOpen = true
}

func (a *App) renderCustomResDialog(c *ui.Context) {
	apply := func() {
		w, errW := strconv.Atoi(strings.TrimSpace(a.customResW))
		h, errH := strconv.Atoi(strings.TrimSpace(a.customResH))
		if errW != nil || errH != nil || w < 560 || w > 1920 || h < 560 || h > 1920 {
			a.customResErr = tr("请输入 560–1920 之间的逻辑分辨率。")
			return
		}
		a.customResOpen = false
		a.customResErr = ""
		a.setDesktopCustomResolution(w, h)
	}
	macDialog(c, &a.customResOpen, tr("自定义分辨率"),
		tr("设置远端虚拟屏或窗口的逻辑分辨率（560–1920，Retina 屏自动 2× 输出）。"), func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				wField := macField(c, ui.TextInput(c.Key("custom-res-w"), &a.customResW).
					Label(tr("宽度")).Autocorrect(false)).Grow(1).Basis(0)
				if !a.customResFocused {
					wField.Focus().SetTextSelection(0, len(a.customResW))
					a.customResFocused = true
				}
				ui.Text(c, "×").FontSize(14).TextColor(c.Theme().TextMuted)
				hField := macField(c, ui.TextInput(c.Key("custom-res-h"), &a.customResH).
					Label(tr("高度")).Autocorrect(false)).Grow(1).Basis(0)
				if wField.Submitted() || hField.Submitted() {
					apply()
				}
			})
			if a.customResErr != "" {
				ui.Text(c, a.customResErr).FontSize(12).TextColor(c.Theme().Danger)
			}
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Spacer(c)
				if macButton(c.Key("custom-res-cancel"), tr("取消"), false).Clicked() {
					a.customResOpen = false
				}
				if macButton(c.Key("custom-res-apply"), tr("应用"), true).Clicked() {
					apply()
				}
			})
		})
}

func (a *App) syncWindowButtonsHidden() {
	want := a.mode == modeWindowStream &&
		!a.isStreamFullScreen() &&
		a.settings.AutoHideStreamBar &&
		!a.fsBarShown &&
		a.streamBitmap != nil
	if want == a.winButtonsHidden {
		return
	}
	a.winButtonsHidden = want
	if a.win != nil {
		platform.SetWindowButtonsHidden(a.win.NativeHandle(), want)
	}
}

func (a *App) isStreamFullScreen() bool {
	return a.mode == modeWindowStream && (a.fsTest || a.win != nil && a.win.IsFullScreen())
}

func (a *App) isStreamBarAutoHidden() bool {
	return a.mode == modeWindowStream && (a.isStreamFullScreen() || a.settings.AutoHideStreamBar)
}

func (a *App) toggleStreamFullScreen() {
	if a.win != nil {
		a.win.ToggleFullScreen()
		return
	}
	a.fsTest = !a.fsTest
}

func (a *App) syncStreamBarOverlayState() {
	hidden := a.isStreamBarAutoHidden()
	if hidden && !a.wasStreamBarHidden {
		a.fsBarShown = false
		a.fsPointerY = 9999
	} else if !hidden && a.wasStreamBarHidden {
		a.fsBarShown = false
	}
	a.wasStreamBarHidden = hidden
}

// localDisplayScale returns the physical pixel backing scale (1.0 on 1x QHD monitors, 2.0 on Retina)
// of the monitor currently holding this SnowRemote window.
func (a *App) localDisplayScale() float64 {
	if a.win == nil {
		return 2.0
	}
	sc := mygo.Screen.DisplayMatching(a.win.Bounds()).ScaleFactor
	if sc < 1.0 {
		return 1.0
	}
	return sc
}

// computeInitialStagePhysW estimates the exact physical pixel width of the stream stage right when
// a window/desktop stream opens, avoiding a 1x -> 2x -> 1x round-trip blur on 1x monitors.
func (a *App) computeInitialStagePhysW(win protocol.WindowInfo) int {
	if a.win == nil {
		return 0
	}
	sc := a.localDisplayScale()
	cw, ch := a.win.ContentSize()
	if a.zooming {
		cw, ch = a.zoomTo.Width, a.zoomTo.Height
	}
	if !a.viewer && a.sideShown() {
		cw -= int(math.Round(float64(a.sideWidth(float32(cw)))))
	}
	if cw < 320 && win.Bounds.Width >= 320 {
		cw = int(math.Round(win.Bounds.Width))
	}
	if cw < 320 {
		return 0
	}
	a.stagePhysW = int(math.Round(float64(cw) * sc))
	a.stagePhysH = 0
	if a.isStreamBarAutoHidden() && ch >= 200 {
		a.stagePhysH = int(math.Round(float64(ch) * sc))
	} else if ch >= ViewerBarHeight+200 {
		a.stagePhysH = int(math.Round(float64(ch-ViewerBarHeight) * sc))
	}
	a.sentPictureW = a.stagePictureWidth()
	return a.sentPictureW
}

func (a *App) displayStream() bool {
	return a.activeWindow != nil && protocol.IsDisplayStream(a.activeWindow.WindowID)
}

// Match the contained display picture, excluding any letterbox/pillarbox bars, so the remote host
// scales the desktop once and the viewer draws it 1:1 without resampling text strokes twice.
func (a *App) stagePictureWidth() int {
	w, h := a.stagePhysW, a.stagePhysH
	if a.displayStream() && h >= 2 {
		b := a.activeWindow.Bounds
		for _, d := range a.snapshot.Displays {
			if d.DisplayID == a.activeWindow.WindowID {
				b = d.Bounds
				break
			}
		}
		if b.Width > 0 && b.Height > 0 {
			// Fit the aspect ratio into the even sides H.264/HEVC needs.
			fit := float64(h&^1) * b.Width / b.Height
			return min(w&^1, max(2, 2*int(math.Round(fit/2))))
		}
	}
	return (w + 1) &^ 1
}

// If rounding the video dimensions left only a pixel or two, center the decoded
// frame at native size. Stretching even one pixel blends neighboring text strokes.
// The same box positions the picture, pointer events and input method.
func nativeFrameBox(w, h, fw, fh int, scale float64) (ui.Rect, bool) {
	dx, dy := w-fw, h-fh
	if scale <= 0 || fw <= 0 || fh <= 0 || dx < 0 || dy < 0 || min(dx, dy) > 2 {
		return ui.Rect{}, false
	}
	points := func(px int) float32 { return float32(float64(px) / scale) }
	return ui.Rect{X: points(dx / 2), Y: points(dy / 2), W: points(fw), H: points(fh)}, true
}

// chosenDisplay returns the display selected on the device card, falling back to the main display.
func (a *App) chosenDisplay() (protocol.DisplayInfo, bool) {
	ds := a.snapshot.Displays
	if len(ds) == 0 {
		return protocol.DisplayInfo{}, false
	}
	if a.selectedDisplayID != 0 {
		for _, x := range ds {
			if x.DisplayID == a.selectedDisplayID {
				return x, true
			}
		}
	}
	for _, x := range ds {
		if x.Main {
			return x, true
		}
	}
	return ds[0], true
}

// openChosenDesktop opens the chosen display with an explicit view-only preference.
func (a *App) openChosenDesktop(viewOnly bool) {
	a.wantDesktop = false
	if a.settings.ViewOnly != viewOnly {
		a.settings.ViewOnly = viewOnly
		a.saveSettings()
	}
	d, ok := a.chosenDisplay()
	if a.conn == nil || !ok {
		return
	}
	a.openDisplay(d)
}

// openDisplay shows one of the computer's screens whole.
func (a *App) openDisplay(d protocol.DisplayInfo) {
	if a.viewerSpawns() {
		a.spawnViewer(protocol.WindowInfo{WindowID: d.DisplayID})
		return
	}
	still := a.stillForDesktop()
	a.leaveStreamIfOpen()
	if still != nil && !a.viewer {
		a.viewerStills = map[uint32]*ui.Bitmap{d.DisplayID: still}
	}
	a.openWindowStream(displayWindow(d))
}

// displayWindow is a screen as a window to stream.
func displayWindow(d protocol.DisplayInfo) protocol.WindowInfo {
	return protocol.WindowInfo{
		WindowID: d.DisplayID,
		AppID:    "desktop",
		AppName:  tr("整个桌面"),
		Title:    d.Name,
		Bounds:   d.Bounds,
	}
}

// renderDesktopStreamBar is the main area's bar while a window is open: back and the tabs on the left,
// then how it is doing (the delay and frame rate; click it for the rest), 快捷键, 传文件, 全屏 and ⋯.
// When floating is true (in fullscreen), it overlays the top of the screen without pushing the stage down.
func (a *App) renderDesktopStreamBar(c *ui.Context, rightInset float32, floating bool) ui.Element {
	t := c.Theme()
	if !a.viewer { // a viewer does it itself, once its window is up
		a.syncViewerTabs()
	}
	barH := float32(44)
	if a.viewer || floating {
		barH = ViewerBarHeight // a window of its own or fullscreen overlay: a slim bar
	}
	bar := ui.Box(c.Key("ds-bar")).FillWidth().Height(barH).Shrink(0)
	if floating {
		bar.Radius(10).Background(ui.RGBA(24, 24, 28, 0.92)).
			Border(1, ui.RGBA(255, 255, 255, 0.14)).
			Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, 0.38))
	} else {
		bar.DragWindow()
	}
	w := bar.Bounds().W // 0 before the first layout
	compact := w > 0 && w-rightInset < 520
	bar.Children(func() {
		ui.Row(c).FillWidth().FillHeight().Padding(0, rightInset+10, 0, 12).Gap(6).AlignItems(ui.Center).Children(func() {
			taken := float32(362) // what the rest of the bar takes, at most
			if compact {
				taken = 312
			}
			if !floating {
				switch {
				case a.viewer:
					ui.Box(c).Width(60).Shrink(0) // the traffic lights
					taken += 60
				case a.narrow:
					ui.Box(c).Width(56).Shrink(0) // the traffic lights; no room for the sidebar
					taken += 60
				case a.sideHidden:
					ui.Box(c).Width(56).Shrink(0)
					if sideToggleButton(c, "side-show", tr("展开侧栏")).Clicked() {
						a.sideHidden = false
					}
					taken += 90
				}
			}
			if !a.viewer { // a viewer is closed, not left
				if barIcon(c, "ds-back", "chevron.left", svgBack, tr("返回电脑"), false).Clicked() {
					if a.isStreamFullScreen() {
						a.toggleStreamFullScreen()
					}
					a.leaveStreamToBrowser()
					return
				}
				taken += 36
				if (a.sideHidden || floating) && !a.narrow {
					// The sidebar's switcher is out of sight: the same menu, from the bar.
					a.computerCapsule(c)
					taken += 150
				}
			}
			if a.settings.ViewOnly {
				taken += 56
			}
			a.renderViewerTabs(c, w-rightInset-taken)
			if a.settings.ViewOnly {
				ui.Box(c).Padding(2, 6).Radius(5).Shrink(0).Background(t.Warning.Alpha(0.16)).Children(func() {
					ui.Text(c, tr("仅观看")).FontSize(10.5).Bold().TextColor(t.Warning).SingleLine()
				})
			}
			ui.Spacer(c)
			label := a.connectedRoute()
			shown := "—"
			if ms, known := a.streamRTT(); known {
				shown = fmt.Sprintf("%d ms", ms)
			}
			if a.streamBitmap != nil {
				if codec := codecText(a.streamStats.Codec); codec != "" {
					label += " · " + codec
					if !compact {
						shown += " · " + codec
					}
				}
				label += " · " + a.frameRateText()
				if !compact {
					shown += " · " + a.frameRateText()
				}
			}
			hudOn := a.settings.ShowStatsHUD
			pill := ui.ButtonBase(c.Key("ds-hud")).Height(26).Padding(0, 10).Radius(13).Gap(6).Shrink(0).
				AlignItems(ui.Center).Label(label).Tooltip(label + "\n" + tr("点击显示/隐藏网络、编码等统计")).FocusRing(false)
			switch {
			case hudOn:
				pill.Background(t.Text.Alpha(0.17))
			case pill.Hovered():
				pill.Background(t.Text.Alpha(0.11))
			default:
				pill.Background(t.Text.Alpha(0.07))
			}
			pill.Children(func() {
				dot := t.Success
				if a.reconnecting {
					dot = t.Warning
				}
				statusDotSmall(c, dot)
				ui.Text(c, shown).FontSize(12).TextColor(t.Text.Alpha(0.9)).FontFeatures("tnum").SingleLine()
			})
			if pill.Clicked() {
				a.settings.ShowStatsHUD = !a.settings.ShowStatsHUD
				a.saveSettings()
			}
			win := *a.activeWindow // maybe the tab just chosen
			fs := a.isStreamFullScreen()
			fsLabel, fsSym, fsSVG := tr("进入全屏"), "arrow.up.left.and.arrow.down.right", svgExpand
			if fs {
				fsLabel, fsSym, fsSVG = tr("退出全屏"), "arrow.down.right.and.arrow.up.left", svgShrink
			}
			ui.Row(c).Gap(2).Shrink(0).AlignItems(ui.Center).Children(func() {
				barMenu(barIcon(c, "ds-keys", "keyboard", svgKeyboard, tr("快捷键"), false), 200, func(m *ui.Menu) {
					a.fsMenuSeq = a.fsFrameSeq
					v := a.focusedPane()
					if v.activeWindow != nil {
						v.buildShortcutsMenu(m, *v.activeWindow)
					}
				})
				if !a.rightFocused && barIcon(c, "ds-send", "square.and.arrow.up", svgUpload, tr("传文件"), false).Clicked() {
					a.pickAndSendFiles(a.computerChat())
				}
				if barIcon(c, "ds-fs", fsSym, fsSVG, fsLabel, fs).Clicked() {
					a.toggleStreamFullScreen()
				}
				more := barIcon(c, "ds-more", "ellipsis", svgMore, tr("更多"), false)
				if more.Clicked() && !a.rightFocused && protocol.IsDisplayStream(win.WindowID) && a.snapshot.Host.Spaces {
					a.RefreshCurrentHost()
				}
				barMenu(more, 260, func(m *ui.Menu) {
					a.fsMenuSeq = a.fsFrameSeq
					a.buildDesktopStreamMenu(c, m, win)
				})
			})
		})
	})
	return bar
}

// renderStreamBarOverlay reveals the stream toolbar when the pointer moves to the top edge while
// the fixed top bar is hidden, without shrinking or shifting the remote screen canvas.
// On macOS native fullscreen, the OS slides down its own Menu Bar + traffic-light titlebar at the
// top edge, so we skip our custom floating bar to avoid flashing or double bars.
func (a *App) renderStreamBarOverlay(c *ui.Context, rightInset float32) {
	if a.activeWindow == nil {
		return
	}
	fs := a.isStreamFullScreen()
	if fs && localOS == "darwin" {
		a.fsBarShown = false
		return
	}
	a.fsFrameSeq++
	if a.dsButton == 0 && a.fsPointerY >= 0 && a.fsPointerY <= 4 {
		a.fsBarShown = true
	}
	show := a.fsBarShown || a.streamBitmap == nil
	if !show {
		return
	}
	dark := *c.Theme()
	dark.Dark = true
	dark.Text = ui.Hex("#f5f5f7")
	dark.TextMuted = ui.RGBA(235, 235, 245, 0.62)

	var hideThreshold float32
	hovered := false
	if fs {
		// Windows / Linux fullscreen: floating pill bar at the top edge.
		const topOffset = float32(8)
		wrap := ui.Themed(c, &dark).Absolute().Top(topOffset).Left(12).Right(12)
		wrap.Children(func() {
			bar := a.renderDesktopStreamBar(c, 0, true)
			hovered = bar.Hovered() || bar.FocusWithin()
		})
		hideThreshold = topOffset + ViewerBarHeight + 20
	} else {
		// Windowed auto-hide mode: full-width overlay bar at Top(0) with DragWindow and traffic-light
		// spacing preserved so the user can still drag the window or switch tabs cleanly.
		barH := float32(44)
		if a.viewer {
			barH = ViewerBarHeight
		}
		wrap := ui.Themed(c, &dark).Absolute().Top(0).Left(0).Right(0).
			Background(ui.RGBA(24, 24, 28, 0.94)).
			Shadow(0, 4, 16, 0, ui.RGBA(0, 0, 0, 0.34))
		wrap.Children(func() {
			bar := a.renderDesktopStreamBar(c, rightInset, false)
			hovered = bar.Hovered() || bar.FocusWithin()
		})
		hideThreshold = barH + 20
	}
	menuOpen := a.fsMenuSeq == a.fsFrameSeq
	if a.fsBarShown && !menuOpen && !hovered && a.fsPointerY > hideThreshold {
		a.fsBarShown = false
	}
	a.syncWindowButtonsHidden()
}

// frameRateText is the pictures shown a second. A still screen sends none, and the last count would
// stay up: it says 静止 then.
func (a *App) frameRateText() string {
	if a.lastFPS == 0 || time.Since(a.fpsTick) > 2500*time.Millisecond {
		return tr("静止")
	}
	return fmt.Sprintf(tr("%d 帧"), a.lastFPS)
}

// appOf is the app a window belongs to, on the connected computer.
func (a *App) appOf(win protocol.WindowInfo) (protocol.AppEntry, bool) {
	for _, app := range a.snapshot.Apps {
		if app.ID == win.AppID {
			return app, true
		}
		for _, w := range app.Windows {
			if w.WindowID == win.WindowID {
				return app, true
			}
		}
	}
	return protocol.AppEntry{}, false
}

// buildDesktopStreamMenu is the window's ⋯ menu: the picture, then control, the clipboard, and the connection.
func (a *App) buildDesktopStreamMenu(c *ui.Context, m *ui.Menu, win protocol.WindowInfo) {
	m.Submenu(tr("跨设备分屏"), a.splitMenu)
	m.Separator()
	if v := a.focusedPane(); v != a {
		if v.conn != nil && v.activeWindow != nil {
			if m.Item(tr("刷新画面")).Chosen() {
				_ = v.conn.RequestKeyframe(v.activeWindow.WindowID)
			}
			if m.Item(tr("发送剪贴板")).Chosen() {
				v.PushClipboardToRemote()
			}
			m.Separator()
		}
		if m.Item(tr("断开连接")).Danger().Chosen() {
			a.closeSplit(false)
		}
		return
	}
	m.Submenu(tr("画质"), func(sub *ui.Menu) {
		cur := a.settings.Preset
		if cur == qualityHD60 {
			cur = qualityRetina
		}
		presets := []struct {
			p    qualityPreset
			lbl  string
			desc string
		}{
			{qualityAuto, tr("自动"), tr("匹配窗口清晰度，随网络实时调节")},
			{qualityRetina, tr("原画"), tr("锁定原生最高分辨率，弱网优先降帧保清晰")},
			{qualityTurbo60, tr("流畅"), tr("1080p 优先高帧率与低延迟响应")},
			{qualityDataSaver, tr("省流量"), tr("720p 低码率，适合移动热点与计费网络")},
		}
		for _, p := range presets {
			if sub.Item(p.lbl).Subtitle(p.desc).Radio(cur == p.p).Chosen() {
				a.SetPreset(p.p)
			}
		}
		sub.Separator()
		sub.Submenu(tr("编码方式"), func(cm *ui.Menu) {
			type codecOpt struct{ id, lbl, desc string }
			opts := []codecOpt{
				{"", tr("自动"), tr("直连高清自动启用 4:4:4，其余优先 HEVC")},
			}
			if platform.CanDecodeVideoRGBA() {
				opts = append(opts, codecOpt{"hevc444", "HEVC 4:4:4", tr("原彩文字无彩边，不支持时自动回退")})
			}
			if platform.CanDecodeHEVC() {
				opts = append(opts, codecOpt{"hevc", "HEVC (H.265)", tr("同画质更省带宽")})
			}
			opts = append(opts, codecOpt{"h264", "H.264", tr("兼容性最好，老设备解码负担最低")})
			for _, o := range opts {
				if cm.Item(o.lbl).Subtitle(o.desc).Radio(a.settings.StreamCodec == o.id).Chosen() {
					a.SetStreamCodecPref(o.id)
				}
			}
		})
		sub.Submenu(tr("帧率上限"), func(fm *ui.Menu) {
			fpsOpts := []struct {
				fps  int
				lbl  string
				desc string
			}{
				{0, tr("自动"), tr("跟随画质档位与屏幕刷新率")},
				{30, tr("30 帧"), tr("省电省带宽")},
				{60, tr("60 帧"), tr("标准流畅帧率")},
				{120, tr("120 帧"), tr("高刷屏在带宽充裕时启用")},
			}
			for _, o := range fpsOpts {
				if fm.Item(o.lbl).Subtitle(o.desc).Radio(a.settings.StreamFPS == o.fps).Chosen() {
					a.SetStreamFPSPref(o.fps)
				}
			}
		})
		if a.streamBitmap != nil {
			fw, fh := a.streamBitmap.Size()
			if fw > 0 && fh > 0 {
				sub.Separator()
				var parts []string
				if codec := codecText(a.streamStats.Codec); codec != "" {
					parts = append(parts, codec)
				} else if codec := codecText(a.activeStreamCodec); codec != "" {
					parts = append(parts, codec)
				}
				if a.stagePhysW > 0 && a.stagePhysH > 0 {
					parts = append(parts, fmt.Sprintf(tr("画面像素：%d×%d → 窗口 %d×%d"), fw, fh, a.stagePhysW, a.stagePhysH))
				} else {
					parts = append(parts, fmt.Sprintf("%d×%d", fw, fh))
				}
				parts = append(parts, a.frameRateText())
				sub.Item(fmt.Sprintf(tr("当前实际：%s"), strings.Join(parts, " · "))).Disabled(true)
			}
		}
	})
	m.Submenu(tr("屏幕"), func(sub *ui.Menu) {
		mode := a.desktopFitMode()
		cw, ch := a.desktopCustomSize()
		if sub.Item(tr("跟随被控")).Subtitle(tr("保持远端原始分辨率与窗口大小")).Radio(mode == desktopFitRemote).Chosen() {
			a.setDesktopFitMode(desktopFitRemote)
		}
		if sub.Item(tr("跟随本机")).Subtitle(tr("自动匹配当前窗口或屏幕比例，消除黑边")).Radio(mode == desktopFitLocal).Chosen() {
			a.setDesktopFitMode(desktopFitLocal)
		}
		if sub.Item(fmt.Sprintf(tr("自定义（%d×%d）"), cw, ch)).Subtitle(tr("按指定逻辑分辨率显示")).Radio(mode == desktopFitCustom).Chosen() {
			a.setDesktopFitMode(desktopFitCustom)
		}
		sub.Separator()
		type resPreset struct {
			w, h int
			note string
		}
		for _, p := range []resPreset{
			{1920, 1080, "16:9"},
			{1920, 1200, "16:10"},
			{1680, 1050, "16:10"},
			{1440, 900, "16:10"},
			{1280, 800, "16:10"},
			{1280, 720, "16:9"},
		} {
			cur := mode == desktopFitCustom && cw == p.w && ch == p.h
			if sub.Item(fmt.Sprintf("%d × %d", p.w, p.h)).Subtitle(p.note).Radio(cur).Chosen() {
				a.setDesktopCustomResolution(p.w, p.h)
			}
		}
		if sub.Item(tr("自定义分辨率…")).Chosen() {
			a.openCustomResDialog()
		}
		if a.viewer && a.win != nil && a.streamBitmap != nil {
			sub.Separator()
			if win.Bounds.Width > 0 && win.Bounds.Height > 0 && sub.Item(tr("本机窗口 1:1 原始大小")).Chosen() {
				a.fitViewerWindow(win.Bounds.Width, win.Bounds.Height, true)
			}
			if sub.Item(tr("本机窗口贴合画面比例")).Chosen() {
				fw, fh := a.streamBitmap.Size()
				a.fitViewerWindow(float64(fw), float64(fh), false)
			}
		}
	})
	fsMenuLabel := tr("进入全屏")
	if a.isStreamFullScreen() {
		fsMenuLabel = tr("退出全屏")
	}
	if m.Item(fsMenuLabel).Chosen() {
		a.toggleStreamFullScreen()
	}
	if m.Item(tr("窗口模式自动隐藏顶栏")).Checked(a.settings.AutoHideStreamBar).Chosen() {
		a.setAutoHideStreamBar(!a.settings.AutoHideStreamBar)
	}
	if m.Item(tr("刷新画面")).Chosen() && a.conn != nil {
		_ = a.conn.RequestKeyframe(win.WindowID)
	}
	if h := a.snapshot.Host; h.Spaces && !a.settings.ViewOnly && a.conn != nil {
		overview := tr("所有窗口")
		if h.OS == "linux" {
			overview = tr("显示桌面")
		}
		if m.Item(overview).Chosen() {
			_ = a.conn.SwitchSpace(0)
		}
		if h.SpaceCount > 1 {
			if h.CurrentSpace > 0 {
				for i := 1; i <= h.SpaceCount; i++ {
					label := fmt.Sprintf(tr("桌面 %d"), i)
					if i-1 < len(h.SpaceNames) && h.SpaceNames[i-1] != "" {
						label += " · " + h.SpaceNames[i-1]
					}
					if m.Item(label).Checked(i == h.CurrentSpace).Chosen() {
						_ = a.conn.SwitchSpaceTo(i)
					}
				}
			} else {
				m.Submenu(fmt.Sprintf(tr("%d 个桌面"), h.SpaceCount), func(sub *ui.Menu) {
					if sub.Item(tr("上一个桌面")).Chosen() {
						_ = a.conn.SwitchSpace(-1)
					}
					if sub.Item(tr("下一个桌面")).Chosen() {
						_ = a.conn.SwitchSpace(1)
					}
				})
			}
		}
	}
	if m.Item(tr("在电脑上置于最前")).Chosen() && a.conn != nil {
		_ = a.conn.FocusWindow(win.WindowID)
	}
	if m.Item(tr("发送剪贴板")).Disabled(a.conn == nil).Chosen() {
		a.PushClipboardToRemote()
	}
	if !a.viewer && m.Item(tr("会话")).Chosen() {
		a.leaveStreamToBrowser()
		a.selectConnected()
		a.page = navChat
	}
	m.Separator()
	check := func(label string, on bool, set func()) {
		if m.Item(label).Checked(on).Chosen() {
			set()
			a.saveSettings()
		}
	}
	check(tr("播放电脑的声音"), !a.settings.SoundOff, func() { a.settings.SoundOff = !a.settings.SoundOff })
	check(tr("显示远端鼠标指针"), a.settings.ShowRemoteCursor, func() {
		a.settings.ShowRemoteCursor = !a.settings.ShowRemoteCursor
		a.pushStreamSettings()
	})
	check(tr("粘贴时同步剪贴板"), a.settings.AutoClipboardSync, func() { a.settings.AutoClipboardSync = !a.settings.AutoClipboardSync })
	check(tr("仅观看（不操作）"), a.settings.ViewOnly, func() {
		a.settings.ViewOnly = !a.settings.ViewOnly
		if a.split != nil {
			a.split.settings.ViewOnly = a.settings.ViewOnly
		}
	})
	if protocol.IsDisplayStream(win.WindowID) && a.snapshot.Host.OS == "darwin" {
		check(tr("隐私屏保（远端显示器黑屏）"), a.settings.PrivacyCurtain, func() {
			a.settings.PrivacyCurtain = !a.settings.PrivacyCurtain
			if a.conn != nil {
				a.conn.SetPrivacy(a.settings.PrivacyCurtain)
			}
			a.pushStreamSettings()
		})
	}
	m.Separator()
	m.Submenu(tr("网络"), func(sub *ui.Menu) { a.buildNetworkMenu(sub) })
	if a.conn != nil && a.hasPowerMenu() {
		m.Submenu(tr("电源"), func(sub *ui.Menu) { a.buildPowerMenu(c, sub) })
	}
	m.Separator()
	if m.Item(tr("断开连接")).Danger().Chosen() {
		a.disconnectRemote()
	}
}

// renderDesktopStream is the window's picture filling the main area, taking the mouse and keys.
func (a *App) renderDesktopStream(c *ui.Context) {
	t := c.Theme()
	if a.activeWindow == nil { // closed by the bar in this frame
		ui.Box(c).Grow(1).Basis(0).FillWidth()
		c.AnimationFrame()
		return
	}
	win := *a.activeWindow
	stage := ui.Box(c.Key("ds-stage")).Grow(1).Basis(0).FillWidth().Clip().Background(ui.Hex("#111113")).
		Focusable().FocusRing(false).Label(tr("远端窗口画面"))
	if !a.viewer && a.split == nil && protocol.IsDisplayStream(win.WindowID) {
		stage.Transition(deskFlight(a.snapshot.Host.HostID))
	}
	if files := stage.DroppedFiles(); len(files) > 0 {
		a.sendFilesToWindow(c, files, win.WindowID)
	}
	if a.dsFocus {
		stage.Focus()
		a.dsFocus = false
	}
	b := stage.Bounds()
	var native ui.Rect
	var snap bool
	if a.win != nil && b.W >= 320 && b.H >= 200 && !a.zooming && !stage.Transitioning() {
		sc := a.localDisplayScale()
		a.stagePhysW = int(math.Round(float64(b.W) * sc))
		a.stagePhysH = int(math.Round(float64(b.H) * sc))
		newLogW, newLogH := int(math.Round(float64(b.W))), int(math.Round(float64(b.H)))
		fitChanged := false
		if a.desktopFitMode() == desktopFitLocal && a.displayStream() {
			wantW, wantH := fitLocalScreenPoints(newLogW, newLogH)
			if dw, dh := wantW-a.lastFitW, wantH-a.lastFitH; dw >= 4 || dw <= -4 || dh >= 4 || dh <= -4 {
				fitChanged = true
			}
		}
		a.stageLogicalW, a.stageLogicalH = newLogW, newLogH
		pw := a.stagePictureWidth()
		threshold := 6
		if a.displayStream() {
			threshold = 2
			if a.streamBitmap != nil {
				fw, fh := a.streamBitmap.Size()
				native, snap = nativeFrameBox(a.stagePhysW, a.stagePhysH, fw, fh, sc)
			}
		}
		if diff := pw - a.sentPictureW; (diff >= threshold || diff <= -threshold || fitChanged) && a.conn != nil {
			a.sentPictureW = pw
			a.stageResizeSeq++
			seq := a.stageResizeSeq
			go func() {
				time.Sleep(180 * time.Millisecond)
				a.runUI(func() {
					if a.stageResizeSeq == seq && a.mode == modeWindowStream && a.conn != nil {
						a.pushStreamSettings()
					}
				})
			}()
		}
	}
	if a.snapshot.Host.SessionDisconnected {
		stage.Children(func() { sessionOverlay(c) })
		return
	}
	if bmp := a.streamBitmap; bmp != nil && !a.settings.ViewOnly && a.conn != nil {
		fw, fh := bmp.Size()
		// The input method's candidates show by the pointer's last place.
		rx, ry := a.dsLastRX, a.dsLastRY
		if rx < 0 {
			rx, ry = 0.5, 0.5
		}
		box := ui.Rect{W: b.W, H: b.H}
		if snap {
			box = native
		}
		cx, cy := unmapContainedCoords(rx, ry, box.W, box.H, fw, fh)
		stage.TextCaret(ui.Rect{X: box.X + cx, Y: box.Y + cy, W: 1, H: 18})
		stage.HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputPointerMove || ev.Kind == ui.InputPointerDown {
				a.fsPointerY = ev.Y
			}
			ev.X, ev.Y = ev.X-box.X, ev.Y-box.Y
			return a.desktopStreamInput(ev, win.WindowID, box.W, box.H, fw, fh)
		})
	} else if a.isStreamBarAutoHidden() {
		stage.HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputPointerMove || ev.Kind == ui.InputPointerDown {
				a.fsPointerY = ev.Y
			}
			return false
		})
	}
	locked := a.snapshot.Host.ScreenLocked && !a.settings.ViewOnly
	opening := !a.settings.ViewOnly && a.lockOpening(c)
	stage.Children(func() {
		veilTo := float32(0)
		if locked || opening {
			veilTo = 1
		}
		veil := stage.AnimateTo("ds-veil", veilTo, ui.Animation{Duration: lockFade, NonMotion: true})
		if a.streamBitmap == nil {
			switch {
			case a.isControllingLocalMac() && a.streamPermBlocked:
				ui.Column(c).Fill().Center().Gap(10).Children(func() {
					sf(c, "exclamationmark.shield", svgShield, 26).Color(t.Warning)
					ui.Textf(c, tr("需要「%s」权限"), screenRecordingTitle()).FontSize(14).Bold().TextColor(ui.RGB(235, 235, 240))
					if macButton(c.Key("ds-perm"), tr("系统设置…"), true).Clicked() {
						a.triggerPermissionGuide(permissionflow.ScreenRecording)
					}
				})
			case locked || opening:
				lockVeil(c, 1)
				a.renderStreamLockedOverlay(c, opening)
			case a.viewerStills[win.WindowID] != nil:
				// A tab chosen again: its last picture, to look at only, until the new one comes.
				ui.Image(c, a.viewerStills[win.WindowID]).Fit(ui.Contain).Fill()
				waitingPill(c, tr("正在更新画面…"))
			default:
				ui.Column(c).Fill().Center().Gap(10).Children(func() {
					ui.Spinner(c)
					ui.Text(c, tr("正在接收电脑窗口画面…")).FontSize(12.5).TextColor(ui.RGB(180, 180, 185))
				})
			}
			return
		}
		img := ui.Image(c.Key("ds-picture"), a.streamBitmap)
		if snap {
			img.Absolute().Left(native.X).Top(native.Y).Size(native.W, native.H).Fit(ui.FillBox)
		} else {
			img.Fit(ui.Contain).Fill()
		}
		if veil > 0.01 {
			img.Blur(16 * veil)
			lockVeil(c, veil)
		}
		if locked || opening {
			a.renderStreamLockedOverlay(c, opening)
			return
		}
		if a.settings.ShowStatsHUD {
			a.renderStreamStats(c)
		}
		if a.dsCompose != "" {
			ui.Row(c).Absolute().Left(16).Bottom(16).Padding(6, 10).Radius(8).
				Background(ui.RGBA(18, 18, 20, 0.88)).Border(1, ui.RGBA(255, 255, 255, 0.16)).Children(func() {
				ui.Text(c, a.dsCompose).FontSize(14).TextColor(ui.RGB(240, 240, 245)).SingleLine()
			})
		}
		if a.reconnecting {
			ui.Row(c).Absolute().Left(12).Top(12).Padding(6, 10).Radius(8).Gap(6).AlignItems(ui.Center).
				Background(t.Surface).Border(1, t.Border).Children(func() {
				ui.Spinner(c)
				ui.Text(c, tr("重连中…")).FontSize(11.5)
				if a.stuckConnecting() {
					a.connectionFeedbackLink(c, "fb-stuck")
				}
			})
		}
	})
}

// AppKit sends incremental scale factors. Accumulate in log space so
// spreading and pinching by reciprocal factors produce equal step counts.
type pinchSteps struct {
	last      time.Time
	remainder float64
}

func (p *pinchSteps) take(ev ui.InputEvent) int {
	const step = 0.14 // about 15% per shortcut
	if ev.Scale <= 0 || ev.Scale == 1 {
		return 0
	}
	delta := math.Log(float64(ev.Scale))
	if ev.Time.Sub(p.last) > 300*time.Millisecond || delta*p.remainder < 0 {
		p.remainder = 0
	}
	p.last = ev.Time
	p.remainder += delta
	n := int(p.remainder / step)
	p.remainder -= float64(n) * step
	return min(4, max(-4, n)) // cap bursts from a single event
}

// macOS page swipes arrive as Back and Forward, separate from horizontal scrolling.
func pageShortcut(key ui.Key, pc bool) protocol.InputEvent {
	k, mod := "bracketleft", "cmd"
	if pc {
		k, mod = "left", "alt"
	}
	if key == ui.KeyForward {
		if pc {
			k = "right"
		} else {
			k = "bracketright"
		}
	}
	return protocol.InputEvent{Kind: protocol.InputKeyShortcut, Key: k, Modifiers: []string{mod}}
}

// desktopStreamInput sends the picture's input to the window; it reports whether it took ev.
// w×h is the picture's box, fw×fh the frame drawn in it (contained).
func (a *App) desktopStreamInput(ev ui.InputEvent, winID uint32, w, h float32, fw, fh int) bool {
	if a.conn == nil {
		return false
	}
	send := func(ie protocol.InputEvent) {
		ie.WindowID = winID
		_ = a.conn.SendInput(ie)
	}
	switch ev.Kind {
	case ui.InputPointerDown:
		a.focusPane()
		rx, ry, inside := mapContainedCoords(ev.X, ev.Y, w, h, fw, fh)
		if !inside {
			return true
		}
		a.dsButton, a.dsClicks = ev.Button+1, max(ev.Clicks, 1)
		a.dsLastRX, a.dsLastRY = rx, ry
		send(protocol.InputEvent{Kind: protocol.InputMouseDown, RX: rx, RY: ry, Button: ev.Button, ClickCount: a.dsClicks, Modifiers: a.remoteMods(ev.Mods)})
		return true
	case ui.InputPointerMove:
		rx, ry, inside := mapContainedCoords(ev.X, ev.Y, w, h, fw, fh)
		if a.dsButton == 0 && !inside {
			return false
		}
		if rx == a.dsLastRX && ry == a.dsLastRY {
			return true
		}
		a.dsLastRX, a.dsLastRY = rx, ry
		if a.dsButton > 0 {
			send(protocol.InputEvent{Kind: protocol.InputMouseDrag, RX: rx, RY: ry, Button: a.dsButton - 1, Modifiers: a.remoteMods(ev.Mods)})
		} else {
			send(protocol.InputEvent{Kind: protocol.InputMouseMove, RX: rx, RY: ry})
		}
		return true
	case ui.InputPointerUp:
		if a.dsButton == 0 {
			return false
		}
		rx, ry, _ := mapContainedCoords(ev.X, ev.Y, w, h, fw, fh)
		a.dsLastRX, a.dsLastRY = rx, ry
		send(protocol.InputEvent{Kind: protocol.InputMouseUp, RX: rx, RY: ry, Button: a.dsButton - 1, ClickCount: a.dsClicks, Modifiers: a.remoteMods(ev.Mods)})
		a.dsButton, a.dsClicks = 0, 0
		return true
	case ui.InputZoom:
		if _, _, inside := mapContainedCoords(ev.X, ev.Y, w, h, fw, fh); !inside || a.dsButton != 0 {
			return false
		}
		n := a.dsPinch.take(ev)
		key := "equal"
		if n < 0 {
			key, n = "minus", -n
		}
		for range n {
			send(protocol.InputEvent{Kind: protocol.InputKeyShortcut, Key: key, Modifiers: []string{"cmd"}})
		}
		return true
	case ui.InputScroll:
		rx, ry, inside := mapContainedCoords(ev.X, ev.Y, w, h, fw, fh)
		if !inside {
			return false
		}
		dx, dy := remoteScroll(ev.DX, ev.DY, a.settings.ScrollSpeed, a.settings.InvertScroll)
		send(protocol.InputEvent{Kind: protocol.InputMouseScroll, RX: rx, RY: ry, DeltaX: dx, DeltaY: dy, Modifiers: a.remoteMods(ev.Mods)})
		return true
	case ui.InputKeyDown:
		if localOS == "darwin" && (ev.Key == ui.KeyBack || ev.Key == ui.KeyForward) {
			send(pageShortcut(ev.Key, pcKeys(a.snapshot.Host.OS)))
			return true
		}
		mods := a.remoteMods(ev.Mods)
		if name, ok := specialKeyName(ev.Key); ok {
			if a.dsKeysDown == nil {
				a.dsKeysDown = map[string]bool{}
			}
			a.dsKeysDown[name] = true
			send(protocol.InputEvent{Kind: protocol.InputKeyDown, Key: name, Modifiers: mods, Repeat: ev.Repeat})
			return true
		}
		if ev.Mods&(ui.Super|ui.Ctrl) == 0 {
			return false // it types: the text comes as InputText
		}
		name, ok := charKeyName(ev.Key)
		if !ok {
			return false
		}
		if name == "v" && ev.Mods&ui.Cmd != 0 && a.settings.AutoClipboardSync {
			a.PushClipboardToRemote() // paste what is copied here
		}
		send(protocol.InputEvent{Kind: protocol.InputKeyShortcut, Key: name, Modifiers: mods})
		return true
	case ui.InputKeyUp:
		name, ok := specialKeyName(ev.Key)
		if !ok || !a.dsKeysDown[name] {
			return false
		}
		delete(a.dsKeysDown, name)
		send(protocol.InputEvent{Kind: protocol.InputKeyUp, Key: name, Modifiers: a.remoteMods(ev.Mods)})
		return true
	case ui.InputText:
		a.dsCompose = ""
		if ev.Text == "" {
			return true
		}
		send(protocol.InputEvent{Kind: protocol.InputIMEText, Text: ev.Text})
		return true
	case ui.InputCompose:
		a.dsCompose = ev.Text
		return true // keep composing here; the text comes whole as InputText
	case ui.InputCommand:
		key, mods, ok := commandShortcut(ev.Text)
		if !ok {
			return false
		}
		key, mods, _ = remoteCombo(a.snapshot.Host.OS, key, mods)
		if key == "v" && a.settings.AutoClipboardSync {
			a.PushClipboardToRemote()
		}
		send(protocol.InputEvent{Kind: protocol.InputKeyShortcut, Key: key, Modifiers: mods})
		return true
	}
	return false
}

// releaseDesktopInput lets go of what the picture holds down on the window, as when it closes.
func (a *App) releaseDesktopInput() {
	if a.conn != nil && a.activeWindow != nil {
		id := a.activeWindow.WindowID
		if a.dsButton > 0 {
			_ = a.conn.SendInput(protocol.InputEvent{WindowID: id, Kind: protocol.InputMouseUp, RX: a.dsLastRX, RY: a.dsLastRY, Button: a.dsButton - 1, ClickCount: 1})
		}
		for k := range a.dsKeysDown {
			_ = a.conn.SendInput(protocol.InputEvent{WindowID: id, Kind: protocol.InputKeyUp, Key: k})
		}
	}
	a.dsPinch = pinchSteps{}
	a.dsButton, a.dsClicks, a.dsKeysDown, a.dsCompose = 0, 0, nil, ""
}

// localOS is the system this app runs on; tests replace it.
var localOS = runtime.GOOS

// remoteMods names the modifiers held, as the connected computer reads them; 交换 Ctrl/⌘ swaps those
// two. A Windows or Linux keyboard on a Mac has them swapped always: Ctrl+C there means ⌘C. Between two
// PCs each key is the same one there, the Windows key too ("cmd" would be Ctrl).
func (a *App) remoteMods(m ui.Modifiers) []string {
	if localOS != "darwin" && pcKeys(a.snapshot.Host.OS) {
		mods := modNames(m, false)
		if i := slices.Index(mods, "cmd"); i >= 0 {
			mods[i] = "win"
		}
		return mods
	}
	pcOnMac := localOS != "darwin" && a.snapshot.Host.OS == "darwin"
	return modNames(m, a.settings.SwapCtrlCmd || pcOnMac)
}

func modNames(m ui.Modifiers, swapCtrlCmd bool) []string {
	var out []string
	cmd, ctrl := m&ui.Super != 0, m&ui.Ctrl != 0
	if swapCtrlCmd {
		cmd, ctrl = ctrl, cmd
	}
	if cmd {
		out = append(out, "cmd")
	}
	if ctrl {
		out = append(out, "ctrl")
	}
	if m&ui.Alt != 0 {
		out = append(out, "alt")
	}
	if m&ui.Shift != 0 {
		out = append(out, "shift")
	}
	return out
}

// remoteScroll turns a scroll here (DIPs; positive dy moves the view down the content) into the
// computer's wheel deltas (pixels; positive scrolls up, as a wheel turned away).
func remoteScroll(dx, dy float32, speed float64, invert bool) (float64, float64) {
	if speed <= 0 {
		speed = 1
	}
	x, y := -float64(dx)*speed, -float64(dy)*speed
	if invert {
		x, y = -x, -y
	}
	return x, y
}

// specialKeyName names a key that types no text, as the computer reads it.
func specialKeyName(k ui.Key) (string, bool) {
	switch k {
	case ui.KeyEnter:
		return "enter", true
	case ui.KeyEscape:
		return "escape", true
	case ui.KeyBackspace:
		return "backspace", true
	case ui.KeyTab:
		return "tab", true
	case ui.KeyDelete:
		return "delete", true
	case ui.KeyHome:
		return "home", true
	case ui.KeyEnd:
		return "end", true
	case ui.KeyPageUp:
		return "pageup", true
	case ui.KeyPageDown:
		return "pagedown", true
	case ui.KeyLeft:
		return "left", true
	case ui.KeyRight:
		return "right", true
	case ui.KeyUp:
		return "up", true
	case ui.KeyDown:
		return "down", true
	}
	if k >= ui.KeyF1 && k <= ui.KeyF12 {
		return fmt.Sprintf("f%d", int(k-ui.KeyF1)+1), true
	}
	return "", false
}

// charKeyName names a key that types a character, for a shortcut such as ⌘K.
func charKeyName(k ui.Key) (string, bool) {
	switch {
	case k >= ui.KeyA && k <= ui.KeyZ:
		return string(rune('a' + int(k-ui.KeyA))), true
	case k >= ui.Key0 && k <= ui.Key9:
		return string(rune('0' + int(k-ui.Key0))), true
	}
	switch k {
	case ui.KeySpace:
		return "space", true
	case ui.KeyMinus:
		return "minus", true
	case ui.KeyEqual:
		return "equal", true
	case ui.KeyComma:
		return "comma", true
	case ui.KeyPeriod:
		return "period", true
	case ui.KeySlash:
		return "slash", true
	case ui.KeySemicolon:
		return "semicolon", true
	case ui.KeyQuote:
		return "quote", true
	case ui.KeyBracketLeft:
		return "bracketleft", true
	case ui.KeyBracketRight:
		return "bracketright", true
	case ui.KeyBackslash:
		return "backslash", true
	case ui.KeyBackquote:
		return "backquote", true
	}
	return "", false
}

// commandShortcut is the shortcut an edit command of the menus stands for (⌘C for Copy).
func commandShortcut(cmd string) (key string, mods []string, ok bool) {
	switch cmd {
	case "copy":
		return "c", []string{"cmd"}, true
	case "cut":
		return "x", []string{"cmd"}, true
	case "paste", "pasteAndMatchStyle":
		return "v", []string{"cmd"}, true
	case "selectAll":
		return "a", []string{"cmd"}, true
	case "undo":
		return "z", []string{"cmd"}, true
	case "redo":
		return "z", []string{"cmd", "shift"}, true
	case "delete":
		return "delete", nil, true
	}
	return "", nil, false
}

// openedDesktopStream readies the picture for a window just opened on the desktop.
func (a *App) openedDesktopStream() {
	a.releaseDesktopInput()
	a.dsFocus = true
	a.dsLastRX, a.dsLastRY = -1, -1 // nowhere yet: the first move is sent
}
