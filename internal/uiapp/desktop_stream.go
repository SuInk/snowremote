package uiapp

import (
	"fmt"
	"math"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"anyremote/internal/protocol"
	"github.com/egoist/mygo/plugins/permissionflow"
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
	lockOpenedAt      time.Time // when the connected computer was last seen unlocking (lock_motion.go)
	pendingUnlockPwd  string    // password typed before TCP/WS handshake completed, sent right on connect
	pendingUnlockKeep bool      // remember-password flag captured alongside pendingUnlockPwd
	unlockSheetOpen   bool      // sheet to pre-save or update unlock password while remote Mac is unlocked
	vaultEditHostID   string    // inline password editor row expanded in 设置 › 凭证 › 电脑登录密码
	viewerFrameFitted bool      // viewer window has been sized to the live decoded frame's exact aspect ratio
	stagePhysW        int       // current physical pixel width of the stream stage on the local monitor
	stagePhysH        int       // current physical pixel height of the stream stage on the local monitor
	sentStagePhysW    int       // last stagePhysW pushed to the remote host
	stageResizeSeq    uint64    // debounce generation for window-resize stream resolution updates
}

// localDisplayScale returns the physical pixel backing scale (1.0 on 1x QHD monitors, 2.0 on Retina)
// of the monitor currently holding this AnyRemote window.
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
	cw, _ := a.win.ContentSize()
	if !a.viewer && !a.sideHidden && a.desktop {
		cw -= int(math.Round(float64(a.sideWidth(float32(cw)))))
	}
	if cw < 320 && win.Bounds.Width >= 320 {
		cw = int(math.Round(win.Bounds.Width))
	}
	if cw < 320 {
		return 0
	}
	pw := (int(math.Round(float64(cw)*sc)) + 1) &^ 1
	a.stagePhysW = pw
	a.sentStagePhysW = pw
	return pw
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

// openDesktop shows the computer's chosen (or main) screen whole, beside the sidebar.
func (a *App) openDesktop() {
	a.openChosenDesktop(a.settings.ViewOnly)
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
	a.leaveStreamIfOpen()
	a.openWindowStreamWithMode(displayWindow(d), ConvertColumnSlice)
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

// renderDesktopStreamBar is the main area's bar while a window is open. What is being looked at is on
// the left (back, the window or a viewer's tabs, 仅观看). On the right is how it is doing (the route,
// delay and frame rate), then what can be done to it, the most used first, ⋯ last. Beside the sidebar
// in a narrow window the buttons lose their words.
func (a *App) renderDesktopStreamBar(c *ui.Context, rightInset float32) {
	t := c.Theme()
	win := *a.activeWindow
	barH := float32(desktopBarH)
	if a.viewer {
		barH = ViewerBarHeight // a window of its own: a slim bar, the picture gets the rest
	}
	bar := ui.Box(c.Key("ds-bar")).FillWidth().Height(barH).Shrink(0).DragWindow()
	// Beside the sidebar the words may not fit, nor beside a viewer's tabs. The width is 0 before the
	// first layout.
	w := bar.Bounds().W
	full := float32(760)
	if a.viewer {
		full = 420 + 130*float32(len(a.viewerTabs))
	}
	compact := w > 0 && w-rightInset < full
	bar.Children(func() {
		ui.Row(c).FillWidth().FillHeight().Padding(0, rightInset+12, 0, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			if a.viewer {
				ui.Box(c).Width(60).Shrink(0) // the traffic lights
			} else if a.sideHidden {
				ui.Box(c).Width(56).Shrink(0) // the traffic lights
				if sideToggleButton(c, "side-show", tr("展开侧栏")).Clicked() {
					a.sideHidden = false
				}
			}
			if !a.viewer { // a viewer is closed, not left
				back := ui.ButtonBase(c.Key("ds-back")).Size(28, 28).Radius(6).Center().Label(tr("返回窗口列表")).Tooltip(tr("返回窗口列表")).FocusRing(false)
				if back.Hovered() {
					back.Background(t.Text.Alpha(0.07))
				}
				back.Children(func() { sf(c, "chevron.left", svgBack, 14).Color(t.Text) })
				if back.Clicked() {
					a.leaveStreamToBrowser()
					return
				}
			}
			if a.sideHidden && !a.viewer {
				// The sidebar's switcher is out of sight: the same menu, from the bar.
				a.computerCapsule(c)
				ui.Box(c).Width(0.5).Height(18).Shrink(0).Background(t.Text.Alpha(0.12))
			}
			if a.viewer {
				// What the lights, the + and the rest of the bar take, at most.
				taken := float32(580)
				if compact {
					taken = 430
				}
				a.renderViewerTabs(c, w-rightInset-taken)
				win = *a.activeWindow // the tab just chosen
			} else {
				if app, ok := a.appOf(win); ok {
					a.renderAppIcon(c, app, 20)
				}
				name := win.AppName
				ui.Text(c, name).FontSize(14).FontWeight(600).SingleLine().Shrink(0)
				if win.Title != "" && win.Title != name {
					ui.Text(c, win.Title).FontSize(12.5).TextColor(t.TextMuted).SingleLine().Shrink(1).MinWidth(0)
				}
			}
			if a.settings.ViewOnly {
				ui.Box(c).Padding(2, 6).Radius(5).Shrink(0).Background(t.Warning.Alpha(0.16)).Children(func() {
					ui.Text(c, tr("仅观看")).FontSize(10.5).Bold().TextColor(t.Warning).SingleLine()
				})
			}
			ui.Spacer(c)
			label := a.connectedRoute()
			if !a.sideHidden && !a.viewer {
				label = a.hostDisplayName() + " · " + label
			}
			shown := label
			if compact && a.conn != nil {
				shown = fmt.Sprintf("%d ms", a.rttMs)
			}
			if a.streamBitmap != nil {
				label += " · " + a.frameRateText()
				if !compact || w-rightInset >= 520 {
					shown += " · " + a.frameRateText()
				}
			}
			// Clickable live route & latency pill.
			hudOn := a.settings.ShowStatsHUD
			hudPill := ui.ButtonBase(c.Key("ds-hud")).Height(24).Padding(0, 9).Radius(999).Gap(5).Shrink(0).
				AlignItems(ui.Center).Label(label).Tooltip(tr("点击显示/隐藏画面右下角的分辨率与码率详情")).FocusRing(false)
			hudBg := t.Text.Alpha(0.05)
			if hudOn {
				hudBg = macAccent(t).Alpha(0.16)
			} else if hudPill.Hovered() {
				hudBg = t.Text.Alpha(0.09)
			}
			hudPill.Background(hudBg)
			hudPill.Children(func() {
				dotCol := t.Success
				if a.reconnecting {
					dotCol = t.Warning
				}
				ui.Box(c).Size(6, 6).Radius(3).Shrink(0).Background(dotCol)
				txtCol := t.TextMuted
				if hudOn {
					txtCol = t.Text
				}
				ui.Text(c, shown).FontSize(11.5).FontWeight(map[bool]int{true: 600, false: 400}[hudOn]).
					TextColor(txtCol).FontFeatures("tnum").SingleLine()
			})
			if hudPill.Clicked() {
				a.settings.ShowStatsHUD = !a.settings.ShowStatsHUD
				a.saveSettings()
			}

			barPill := func(key, sym string, ic *ui.SVG, text string, active, menu bool) ui.Element {
				b := ui.ButtonBase(c.Key(key)).Height(24).Padding(0, 9).Radius(6).Gap(5).Shrink(0).
					AlignItems(ui.Center).Label(text).FocusRing(false)
				if compact {
					b.Tooltip(text)
				}
				bg := t.Text.Alpha(0.06)
				if active {
					bg = macAccent(t).Alpha(0.16)
				} else if b.Hovered() {
					bg = t.Text.Alpha(0.10)
				}
				b.Background(bg).Border(0.5, t.Text.Alpha(0.10))
				b.Children(func() {
					sf(c, sym, ic, 12).Color(t.Text.Alpha(0.82))
					if !compact {
						ui.Text(c, text).FontSize(12).FontWeight(500).TextColor(t.Text.Alpha(0.9)).SingleLine()
					}
					if menu {
						sf(c, "chevron.down", svgChevronDown, 9).Color(t.TextMuted)
					}
				})
				return b
			}

			if !a.viewer {
				barPill("ds-switch", "macwindow.on.rectangle", svgWindow, tr("切换窗口"), false, true).Menu(func(m *ui.Menu) {
					a.buildDesktopSwitchMenu(m, win)
				})
			}
			barPill("ds-keys", "keyboard", svgKeyboard, tr("快捷键"), false, true).Menu(func(m *ui.Menu) {
				a.buildShortcutsMenu(m, win)
			})
			if barPill("ds-send", "square.and.arrow.up", svgUpload, tr("传文件"), false, false).Clicked() {
				a.pickAndSendFiles()
			}
			if !a.viewer && barPill("ds-chat", "bubble.left.and.text.bubble.right", svgChat, tr("聊天"), a.chatUnread > 0, false).Clicked() {
				a.leaveStreamToBrowser()
				a.page = navChat
				return
			}
			more := ui.ButtonBase(c.Key("ds-more")).Size(26, 24).Radius(6).Center().Label(tr("更多")).FocusRing(false)
			if more.Hovered() {
				more.Background(t.Text.Alpha(0.07))
			}
			more.Children(func() { sf(c, "ellipsis", svgMore, 14).Color(t.Text.Alpha(0.8)) })
			more.Menu(func(m *ui.Menu) { a.buildDesktopStreamMenu(m, win) })
		})
	})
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

// buildDesktopSwitchMenu lists the connected computer's other windows, those on the page first.
func (a *App) buildDesktopSwitchMenu(m *ui.Menu, cur protocol.WindowInfo) {
	hc := homeComputer{main: true, snap: a.snapshot}
	home := homeWindows(hc, "", a.onHome)
	rest := homeWindows(hc, "", func(app protocol.AppEntry) bool { return !a.onHome(app) })
	item := func(it appWinItem) {
		label := it.app.Name
		if it.win.Title != "" && it.win.Title != it.app.Name {
			label += " — " + it.win.Title
		}
		w := *it.win
		if m.Item(label).Radio(w.WindowID == cur.WindowID).Chosen() && w.WindowID != cur.WindowID {
			a.openWindowStreamWithMode(w, ConvertColumnSlice)
		}
	}
	for _, it := range home {
		item(it)
	}
	if len(rest) > 0 {
		if len(home) > 0 {
			m.Separator()
		}
		m.Submenu(tr("其他窗口"), func(sub *ui.Menu) {
			for _, it := range rest {
				label := it.app.Name
				if it.win.Title != "" && it.win.Title != it.app.Name {
					label += " — " + it.win.Title
				}
				w := *it.win
				if sub.Item(label).Chosen() {
					a.openWindowStreamWithMode(w, ConvertColumnSlice)
				}
			}
		})
	}
	if len(home)+len(rest) == 0 {
		m.Item(tr("没有打开的窗口")).Disabled(true)
	}
}

// buildDesktopStreamMenu is the window's ⋯ menu: the picture, then control, the clipboard, and the connection.
func (a *App) buildDesktopStreamMenu(m *ui.Menu, win protocol.WindowInfo) {
	m.Submenu(tr("画质"), func(sub *ui.Menu) {
		presets := []struct {
			p   qualityPreset
			lbl string
		}{
			{qualityAuto, tr("自动")},
			{qualityTurbo60, tr("流畅 60FPS")},
			{qualityHD60, tr("高清")},
			{qualityRetina, tr("Retina 原画")},
			{qualityDataSaver, tr("省流量")},
		}
		for _, p := range presets {
			if sub.Item(p.lbl).Radio(a.settings.Preset == p.p).Chosen() {
				a.settings.Preset = p.p
				a.saveSettings()
				a.pushStreamSettings()
			}
		}
	})
	if a.viewer && a.win != nil && a.streamBitmap != nil {
		if win.Bounds.Width > 0 && win.Bounds.Height > 0 {
			if m.Item(tr("1:1 原始大小（最清晰）")).Chosen() {
				a.fitViewerWindow(win.Bounds.Width, win.Bounds.Height, true)
			}
		}
		if m.Item(tr("贴合画面比例（消除黑边）")).Chosen() {
			fw, fh := a.streamBitmap.Size()
			a.fitViewerWindow(float64(fw), float64(fh), false)
		}
	}
	if m.Item(tr("显示帧率、分辨率、延迟")).Checked(a.settings.ShowStatsHUD).Chosen() {
		a.settings.ShowStatsHUD = !a.settings.ShowStatsHUD
		a.saveSettings()
	}
	if m.Item(tr("刷新画面")).Chosen() && a.conn != nil {
		_ = a.conn.RequestKeyframe(win.WindowID)
	}
	if a.streamBitmap != nil {
		fw, fh := a.streamBitmap.Size()
		if fw > 0 && fh > 0 && a.stagePhysW > 0 && a.stagePhysH > 0 {
			m.Item(fmt.Sprintf(tr("画面像素：%d×%d → 窗口 %d×%d"), fw, fh, a.stagePhysW, a.stagePhysH)).Disabled(true)
		}
	}
	m.Separator()
	if m.Item(tr("仅观看（不操作）")).Checked(a.settings.ViewOnly).Chosen() {
		a.settings.ViewOnly = !a.settings.ViewOnly
		a.saveSettings()
	}
	if protocol.IsDisplayStream(win.WindowID) && a.snapshot.Host.OS == "darwin" {
		if m.Item(tr("隐私屏保（那边的屏幕变黑）")).Checked(a.settings.PrivacyCurtain).Chosen() {
			a.settings.PrivacyCurtain = !a.settings.PrivacyCurtain
			a.saveSettings()
			if a.conn != nil {
				a.conn.SetPrivacy(a.settings.PrivacyCurtain)
			}
			a.pushStreamSettings()
		}
	}
	if m.Item(tr("显示远端鼠标指针")).Checked(a.settings.ShowRemoteCursor).Chosen() {
		a.settings.ShowRemoteCursor = !a.settings.ShowRemoteCursor
		a.saveSettings()
		a.pushStreamSettings()
	}
	if m.Item(tr("播放电脑的声音")).Checked(!a.settings.SoundOff).Chosen() {
		a.settings.SoundOff = !a.settings.SoundOff
		a.saveSettings()
	}
	if m.Item(tr("在电脑上置于最前")).Chosen() && a.conn != nil {
		_ = a.conn.FocusWindow(win.WindowID)
	}
	m.Separator()
	if m.Item(tr("粘贴时同步剪贴板")).Checked(a.settings.AutoClipboardSync).Chosen() {
		a.settings.AutoClipboardSync = !a.settings.AutoClipboardSync
		a.saveSettings()
	}
	if m.Item(tr("把电脑剪贴板换成本机的")).Disabled(a.conn == nil).Chosen() {
		a.PushClipboardToRemote()
	}
	m.Separator()
	m.Submenu(tr("网络"), func(sub *ui.Menu) { a.buildNetworkMenu(sub) })
	if m.Item(tr("断开连接")).Chosen() {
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
	if files := stage.DroppedFiles(); len(files) > 0 {
		a.sendFilesToWindow(c, files, win.WindowID)
	}
	if a.dsFocus {
		stage.Focus()
		a.dsFocus = false
	}
	b := stage.Bounds()
	if a.win != nil && b.W >= 320 && b.H >= 200 {
		sc := a.localDisplayScale()
		pw := (int(math.Round(float64(b.W)*sc)) + 1) &^ 1
		ph := (int(math.Round(float64(b.H)*sc)) + 1) &^ 1
		a.stagePhysW, a.stagePhysH = pw, ph
		if diff := pw - a.sentStagePhysW; (diff >= 6 || diff <= -6) && a.conn != nil {
			a.sentStagePhysW = pw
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
	if bmp := a.streamBitmap; bmp != nil && !a.settings.ViewOnly && a.conn != nil {
		fw, fh := bmp.Size()
		// The input method's candidates show by the pointer's last place.
		rx, ry := a.dsLastRX, a.dsLastRY
		if rx < 0 {
			rx, ry = 0.5, 0.5
		}
		cx, cy := unmapContainedCoords(rx, ry, b.W, b.H, fw, fh)
		stage.TextCaret(ui.Rect{X: cx, Y: cy, W: 1, H: 18})
		stage.HandleInput(func(ev ui.InputEvent) bool {
			return a.desktopStreamInput(ev, win.WindowID, b.W, b.H, fw, fh)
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
				ui.Row(c).Absolute().Right(12).Top(12).Padding(6, 10).Radius(8).Gap(6).AlignItems(ui.Center).
					Background(ui.RGBA(18, 18, 20, 0.88)).Border(1, ui.RGBA(255, 255, 255, 0.16)).Children(func() {
					ui.Spinner(c)
					ui.Text(c, tr("正在更新画面…")).FontSize(11.5).TextColor(ui.RGB(240, 240, 245))
				})
			default:
				ui.Column(c).Fill().Center().Gap(10).Children(func() {
					ui.Spinner(c)
					ui.Text(c, tr("正在接收电脑窗口画面…")).FontSize(12.5).TextColor(ui.RGB(180, 180, 185))
				})
			}
			return
		}
		img := ui.Image(c.Key("ds-picture"), a.streamBitmap).Fit(ui.Contain).Fill()
		if veil > 0.01 {
			img.Blur(16 * veil)
			lockVeil(c, veil)
		}
		if locked || opening {
			a.renderStreamLockedOverlay(c, opening)
			return
		}
		if a.settings.ShowStatsHUD {
			a.renderStreamStats(c, b.W, b.H)
		}
		if a.dsCompose != "" {
			ui.Row(c).Absolute().Left(16).Bottom(16).Padding(6, 10).Radius(8).
				Background(ui.RGBA(18, 18, 20, 0.88)).Border(1, ui.RGBA(255, 255, 255, 0.16)).Children(func() {
				ui.Text(c, a.dsCompose).FontSize(14).TextColor(ui.RGB(240, 240, 245)).SingleLine()
			})
		}
		if a.reconnecting {
			ui.Row(c).Absolute().Right(12).Top(12).Padding(6, 10).Radius(8).Gap(6).AlignItems(ui.Center).
				Background(t.Surface).Border(1, t.Border).Children(func() {
				ui.Spinner(c)
				ui.Text(c, tr("重连中…")).FontSize(11.5)
			})
		}
	})
}

// renderStreamStats is the picture's numbers over its top left corner: the way it comes, the frame's
// size and how big it shows here, frames a second, the delay and the data rate.
func (a *App) renderStreamStats(c *ui.Context, w, h float32) {
	ch := "TCP"
	if a.rtcConnected && !a.settings.ForceTCP {
		ch = "P2P"
	}
	// Drawn contained in w×h points: on a Retina screen a point is two pixels, so a frame twice as
	// wide as shown is sharp.
	shown := 0
	if a.lastFrameW > 0 && a.lastFrameH > 0 {
		k := min(w/float32(a.lastFrameW), h/float32(a.lastFrameH))
		shown = int(float32(a.lastFrameW) * k)
	}
	// One small line in the bottom right corner, where remote apps rarely put anything.
	ui.Row(c).Absolute().Right(8).Bottom(8).Padding(2, 7).Radius(5).
		Background(ui.RGBA(18, 18, 20, 0.6)).Children(func() {
		ui.Textf(c, tr("%s %dfps %dms · %d×%d→%dpt · %.1fMbps"), ch, a.lastFPS, a.rttMs,
			a.lastFrameW, a.lastFrameH, shown, float64(a.bitrateKBps)*8/1024).
			Font("monospace").FontSize(9.5).TextColor(ui.RGBA(235, 235, 240, 0.9)).SingleLine()
	})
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
		a.dsFocus = true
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
	case ui.InputScroll:
		rx, ry, inside := mapContainedCoords(ev.X, ev.Y, w, h, fw, fh)
		if !inside {
			return false
		}
		dx, dy := remoteScroll(ev.DX, ev.DY, a.settings.ScrollSpeed, a.settings.InvertScroll)
		send(protocol.InputEvent{Kind: protocol.InputMouseScroll, RX: rx, RY: ry, DeltaX: dx, DeltaY: dy, Modifiers: a.remoteMods(ev.Mods)})
		return true
	case ui.InputKeyDown:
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
	a.dsButton, a.dsClicks, a.dsKeysDown, a.dsCompose = 0, 0, nil, ""
}

// localOS is the system this app runs on; tests replace it.
var localOS = runtime.GOOS

// remoteMods names the modifiers held, as the connected computer reads them; 交换 Ctrl/⌘ swaps those
// two. A Windows or Linux keyboard on a Mac has them swapped always: Ctrl+C there means ⌘C.
func (a *App) remoteMods(m ui.Modifiers) []string {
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
