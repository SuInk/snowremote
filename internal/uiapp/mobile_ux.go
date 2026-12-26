package uiapp

import (
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"anyremote/internal/protocol"
)

// CycleMobilePreview rotates between Portrait Phone (420×868) and Landscape Phone (868×420) on desktop.
func (a *App) CycleMobilePreview() {
	if a.win == nil {
		return
	}
	a.mobilePreviewMode = (a.mobilePreviewMode + 1) % 2
	if a.mobilePreviewMode == 1 {
		a.win.SetContentSize(868, 420)
	} else {
		a.win.SetContentSize(420, 868)
	}
}

// SetPortraitConvertMode switches between the 4 landscape-to-portrait conversion engines live!
func (a *App) SetPortraitConvertMode(m PortraitConvertMode) {
	if a.activeWindow == nil {
		a.settings.PortraitMode = m
		a.saveSettings()
		return
	}
	win := *a.activeWindow
	a.settings.PortraitMode = m
	switch m {
	case ConvertPortraitReflow:
		a.enablePortraitReflow(win)
	case ConvertColumnSlice:
		a.disablePortraitReflowAndRestore()
		a.settings.TrackpadMode = false
	case ConvertHandheldSplit:
		a.disablePortraitReflowAndRestore()
		a.settings.TrackpadMode = true
	case ConvertRotate90:
		a.disablePortraitReflowAndRestore()
		a.settings.TrackpadMode = false
	}
	a.zoomState.Reset()
	a.saveSettings()
	a.pushStreamSettings()
}

// enablePortraitReflow resizes the remote desktop window into a clean mobile-portrait column
// (remembering its exact original desktop W×H so leaving restores the computer's window untouched!)
func (a *App) enablePortraitReflow(win protocol.WindowInfo) {
	if a.conn == nil {
		return
	}
	if !a.portraitReflowActive || a.savedWinID != win.WindowID {
		origW := win.Bounds.Width
		origH := win.Bounds.Height
		if win.OriginalBounds != nil && win.OriginalBounds.Width >= 600 {
			origW = win.OriginalBounds.Width
			origH = win.OriginalBounds.Height
		} else if origW < 300 || origH < 240 || (origW >= 420 && origW <= 560 && origH >= 720) {
			origW = 1440
			origH = 900
		}
		a.savedWinID = win.WindowID
		a.savedOrigW = origW
		a.savedOrigH = origH
	}
	a.portraitReflowActive = true
	a.settings.PortraitMode = ConvertPortraitReflow
	// Switch to direct touch + natural 1-finger swipe scroll so it feels like a native phone app!
	a.settings.TrackpadMode = false
	a.ResizeRemoteWindowTo(win.WindowID, 500, 820)
}

func (a *App) disablePortraitReflowAndRestore() {
	if a.portraitReflowActive && a.savedWinID > 0 && a.conn != nil {
		w, h := a.savedOrigW, a.savedOrigH
		wid := a.savedWinID
		a.ResizeRemoteWindowTo(wid, w, h)
		_ = a.conn.RestoreWindows(wid)
	}
	a.portraitReflowActive = false
	a.savedWinID = 0
}

// renderHandheldConsole renders the signature Lower-Half Mobile Ergonomic Thumb Console:
// 1) Quick AI / Zoom / Reflow Pill Bar
// 2) Large Frosted Thumb Trackpad (left 80%) + Dedicated Vertical Scroll Strip (right 20%)
// 3) Tactile Mouse Micro-Switch Buttons (Left / Drag-Lock / Double / Right)
// 4) iOS Capsule Voice & Prompt Input Bar
func (a *App) renderHandheldConsole(c *ui.Context, winInfo protocol.WindowInfo, bottomSafe float32) {
	t := c.Theme()
	windowID := winInfo.WindowID
	kbdOpen := bottomSafe > 100
	bleed := float32(0)
	if !kbdOpen {
		bleed = min(bottomSafe, 40)
	}

	outer := ui.Column(c).FillWidth().
		Padding(10, 12, 10+bleed, 12).Margin(0, 0, -bleed, 0).Gap(10).
		Background(t.Surface)
	if kbdOpen {
		outer.Shrink(0)
	} else {
		outer.Grow(1).Basis(0)
	}
	outer.Children(func() {

		// Row 1: Action Capsules (1-Tap Keyboard + 2x Zoom + High-Frequency AI Shortcuts)
		ui.ScrollHorizontal(c).FillWidth().Gap(6).Shrink(0).Children(func() {
			kbdLbl := tr("弹起键盘")
			if kbdOpen {
				kbdLbl = tr("收起键盘")
			}
			if pillActionBtn(c.Key("hc-kbd"), kbdLbl, kbdOpen) {
				if kbdOpen {
					a.dismissKeyboard()
				} else {
					a.requestInputFocus("hc-ime")
				}
			}

			// 1-tap 2x Zoom around crosshair
			zoomActive := a.zoomState.Scale > 1.05
			zLbl := tr("2× 放大")
			if zoomActive {
				zLbl = fmt.Sprintf(tr("%.1f× 还原"), a.zoomState.Scale)
			}
			if pillActionBtn(c.Key("hc-zoom"), zLbl, zoomActive) {
				if zoomActive {
					a.zoomState.Reset()
				} else {
					a.zoomState.Scale = 2.1
				}
			}

			sendCombo := func(key string, mods ...string) {
				lbl := a.remoteLabel(false, key, mods...)
				if pillActionBtn(c.Key("hc-k-"+lbl), lbl, false) {
					a.SendRemoteShortcut(windowID, key, mods...)
				}
			}
			sendCombo("enter", "cmd")
			sendCombo("k", "cmd")
			sendCombo("escape")
			if pillActionBtn(c.Key("hc-paste"), fmt.Sprintf(tr("%s 粘贴"), a.remoteLabel(false, "v", "cmd")), false) && !a.settings.ViewOnly && a.conn != nil {
				if a.settings.AutoClipboardSync {
					if clip := c.ReadClipboard(); clip != "" {
						_ = a.conn.SyncClipboard(clip)
					}
				}
				a.SendRemoteShortcut(windowID, "v", "cmd")
			}
			sendCombo("z", "cmd")
			sendCombo("c", "ctrl")
		})

		// Collapse large trackpad & mouse switches while iOS software keyboard is open so the video & input bar stay 100% visible!
		if !kbdOpen {
			// Row 2 (Grow 1): Apple Magic-Trackpad-Inspired Precision Surface + Right Scroll Strip!
			ui.Row(c).Grow(1).Basis(0).MinHeight(120).FillWidth().Gap(8).AlignItems(ui.Stretch).Children(func() {

				// Left 82%: Ergonomic Thumb Trackpad (clean open center — zero icon colliding with live cursor dot!)
				tpad := ui.Box(c.Key("hc-thumb-pad")).Grow(1).Basis(0).FillHeight().Radius(16).Clip().
					Background(t.Background).Border(1, t.Border).Label(tr("触控板"))
				padBounds := tpad.Bounds()

				tpad.Children(func() {
					hint := tr("触控板 · 滑动移鼠 · 轻点左键")
					if a.dragLocked {
						hint = tr("拖拽锁定中 · 滑动框选或移动窗口")
					}
					ui.Row(c).Absolute().Left(12).Bottom(10).Gap(5).AlignItems(ui.Center).IgnoreInput(true).Children(func() {
						ui.Text(c, hint).FontSize(10.5).TextColor(t.TextMuted.Alpha(0.55)).SingleLine()
					})
					if padBounds.W > 24 && padBounds.H > 24 {
						dotX := float32(a.cursorRX) * (padBounds.W - 18)
						dotY := float32(a.cursorRY) * (padBounds.H - 18)
						dotCol := t.Accent
						if a.dragLocked {
							dotCol = t.Success
						}
						ui.Box(c).Absolute().Left(dotX+1).Top(dotY+1).Size(16, 16).Radius(8).
							Background(dotCol.Alpha(0.18)).Center().IgnoreInput(true).Children(func() {
							ui.Box(c).Size(7, 7).Radius(3.5).Background(dotCol)
						})
					}
				})

				if !a.settings.ViewOnly && a.conn != nil {
					dx, dy, dragging := tpad.Dragged()
					if dragging && padBounds.W > 0 && padBounds.H > 0 {
						if math.Hypot(float64(dx), float64(dy)) > 0.4 {
							a.tpMoved = true
							accel := 1.25 + math.Min(1.6, math.Hypot(float64(dx), float64(dy))*0.04)
							a.cursorRX = clamp01(a.cursorRX + float64(dx)/float64(padBounds.W)*accel)
							a.cursorRY = clamp01(a.cursorRY + float64(dy)/float64(padBounds.H)*accel)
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
					clicked := tpad.Clicked()
					rightClicked := tpad.RightClicked()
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
				}

				// Right 56pt: Dedicated One-Thumb Vertical Scroll Strip!
				strip := ui.Column(c.Key("hc-scroll-strip")).Width(56).Shrink(0).FillHeight().Radius(16).
					Background(t.Background).Border(1, t.Border).AlignItems(ui.Center).Justify(ui.SpaceBetween).
					Padding(12, 4).Label(tr("滚轮滑槽"))
				strip.Children(func() {
					sf(c, "chevron.up", svgChevronUp, 11).Color(t.TextMuted.Alpha(0.55)).IgnoreInput(true)
					ui.Column(c).Center().Gap(4).IgnoreInput(true).Children(func() {
						for i := 0; i < 2; i++ {
							ui.Box(c).Width(14).Height(1.5).Radius(1).Background(t.TextMuted.Alpha(0.22))
						}
						ui.Text(c, tr("滚轮")).FontSize(10).Bold().TextColor(t.TextMuted.Alpha(0.75))
						for i := 0; i < 2; i++ {
							ui.Box(c).Width(14).Height(1.5).Radius(1).Background(t.TextMuted.Alpha(0.22))
						}
					})
					sf(c, "chevron.down", svgChevronDown, 11).Color(t.TextMuted.Alpha(0.55)).IgnoreInput(true)
				})

				if !a.settings.ViewOnly && a.conn != nil {
					_, sdy, sDragging := strip.Dragged()
					if sDragging && math.Abs(float64(sdy)) > 0.4 {
						a.scrollStripMoved = true
						sign := -1.0
						if a.settings.InvertScroll {
							sign = 1.0
						}
						delta := sign * float64(sdy) * 3.2 * a.settings.ScrollSpeed
						_ = a.conn.SendInput(protocol.InputEvent{
							WindowID: windowID,
							Kind:     protocol.InputMouseScroll,
							RX:       a.cursorRX,
							RY:       a.cursorRY,
							DeltaY:   delta,
						})
					}
					sClicked := strip.Clicked()
					sWasMoved := a.scrollStripMoved
					if !sDragging {
						a.scrollStripMoved = false
					}
					if sClicked && !sWasMoved {
						_, py, _ := strip.PointerPosition()
						sb := strip.Bounds()
						step := -160.0
						if py < sb.H*0.5 {
							step = 160.0
						}
						_ = a.conn.SendInput(protocol.InputEvent{
							WindowID: windowID,
							Kind:     protocol.InputMouseScroll,
							RX:       a.cursorRX,
							RY:       a.cursorRY,
							DeltaY:   step,
						})
					}
				}
			})

			// Row 3: Four Tactile Micro-Switch Mouse Buttons (40pt tall, easy blind thumb press!)
			if !a.settings.ViewOnly {
				ui.Row(c).FillWidth().Height(40).Shrink(0).Gap(7).Children(func() {
					if tactileMouseBtn(c.Key("vm-left"), tr("左键单击"), false, 1.0) && a.conn != nil {
						if a.dragLocked {
							a.dragLocked = false
							_ = a.conn.SendInput(protocol.InputEvent{WindowID: windowID, Kind: protocol.InputMouseUp, RX: a.cursorRX, RY: a.cursorRY, Button: 0, ClickCount: 1})
						} else {
							_ = a.conn.SendInput(protocol.InputEvent{WindowID: windowID, Kind: protocol.InputMouseDown, RX: a.cursorRX, RY: a.cursorRY, Button: 0, ClickCount: 1})
							_ = a.conn.SendInput(protocol.InputEvent{WindowID: windowID, Kind: protocol.InputMouseUp, RX: a.cursorRX, RY: a.cursorRY, Button: 0, ClickCount: 1})
						}
					}

					dragLbl := tr("按住拖拽")
					if a.dragLocked {
						dragLbl = tr("拖拽中 ●")
					}
					if tactileMouseBtn(c.Key("vm-draglock"), dragLbl, a.dragLocked, 1.15) && a.conn != nil {
						a.dragLocked = !a.dragLocked
						if a.dragLocked {
							_ = a.conn.SendInput(protocol.InputEvent{WindowID: windowID, Kind: protocol.InputMouseDown, RX: a.cursorRX, RY: a.cursorRY, Button: 0, ClickCount: 1})
						} else {
							_ = a.conn.SendInput(protocol.InputEvent{WindowID: windowID, Kind: protocol.InputMouseUp, RX: a.cursorRX, RY: a.cursorRY, Button: 0, ClickCount: 1})
						}
					}

					if tactileMouseBtn(c.Key("vm-dbl"), tr("双击"), false, 0.72) && a.conn != nil {
						for i := 1; i <= 2; i++ {
							_ = a.conn.SendInput(protocol.InputEvent{WindowID: windowID, Kind: protocol.InputMouseDown, RX: a.cursorRX, RY: a.cursorRY, Button: 0, ClickCount: i})
							_ = a.conn.SendInput(protocol.InputEvent{WindowID: windowID, Kind: protocol.InputMouseUp, RX: a.cursorRX, RY: a.cursorRY, Button: 0, ClickCount: i})
						}
					}

					if tactileMouseBtn(c.Key("vm-right"), tr("右键菜单"), false, 0.9) && a.conn != nil {
						_ = a.conn.SendInput(protocol.InputEvent{WindowID: windowID, Kind: protocol.InputMouseDown, RX: a.cursorRX, RY: a.cursorRY, Button: 1, ClickCount: 1})
						_ = a.conn.SendInput(protocol.InputEvent{WindowID: windowID, Kind: protocol.InputMouseUp, RX: a.cursorRX, RY: a.cursorRY, Button: 1, ClickCount: 1})
					}
				})
			}
		}

		// Row 4: iOS Capsule Voice Dictation & Prompt Input Bar
		ui.Row(c).FillWidth().Shrink(0).Gap(8).AlignItems(ui.Center).Children(func() {
			in := ui.TextInput(c.Key(a.inputKey("hc-ime-in")), &a.imeDraft).
				Radius(18).
				Placeholder(tr("点此弹起键盘，语音或打字至电脑光标…")).ReturnKey(ui.ReturnSend).Grow(1).
				OnTextKey(func(k ui.TextKey) bool {
					if k.Key == ui.KeyBackspace && k.Mods == 0 && k.Text() == "" {
						a.SendRemoteShortcut(windowID, "backspace")
						return true
					}
					return false
				})
			a.consumeInputFocus("hc-ime", in)
			send := func(sub protocol.SubmitAction) {
				if a.conn == nil || a.settings.ViewOnly {
					return
				}
				if a.imeDraft == "" {
					if sub == protocol.SubmitCmdEnter {
						a.SendRemoteShortcut(windowID, "enter", "cmd")
					} else if sub == protocol.SubmitEnter {
						a.SendRemoteShortcut(windowID, "enter")
					}
					return
				}
				_ = a.conn.SendInput(protocol.InputEvent{
					WindowID: windowID,
					Kind:     protocol.InputIMEText,
					Text:     a.imeDraft,
					Submit:   sub,
				})
				a.imeDraft = ""
			}
			if in.Submitted() {
				send(protocol.SubmitCmdEnter)
			}
			sendBtn := ui.ButtonBase(c.Key("hc-ime-send")).Height(34).Padding(0, 14).Radius(17).Shrink(0).Center().Background(t.Accent)
			if sendBtn.Hovered() {
				sendBtn.Background(t.AccentHover)
			}
			sendBtn.Children(func() {
				ui.Text(c, fmt.Sprintf(tr("发送 %s"), a.remoteLabel(false, "enter", "cmd"))).FontSize(12.5).Bold().TextColor(t.AccentText).SingleLine()
			})
			if sendBtn.Clicked() {
				send(protocol.SubmitCmdEnter)
			}
			if kbdOpen {
				if ui.Button(c.Key("hc-ime-hide"), tr("收起")).Shrink(0).Clicked() {
					a.dismissKeyboard()
				}
			}
		})
	})
}

// renderCompactFullScreenDock renders the sleek minimal bottom dock when in Portrait Full-Screen Reflow
// or Landscape Immersive mode so 90% of the phone screen shows the remote app!
func (a *App) renderCompactFullScreenDock(c *ui.Context, winInfo protocol.WindowInfo, bottomSafe float32) {
	t := c.Theme()
	windowID := winInfo.WindowID
	kbdOpen := bottomSafe > 100
	bleed := float32(0)
	if !kbdOpen {
		bleed = min(bottomSafe, 40)
	}
	ui.Divider(c)
	ui.Column(c).FillWidth().Padding(6, 10, 6+bleed, 10).Margin(0, 0, -bleed, 0).Gap(6).
		Background(t.Surface).Shrink(0).Children(func() {

		ui.ScrollHorizontal(c).FillWidth().Gap(6).Children(func() {
			kbdLbl := tr("弹起键盘")
			if a.showTouchDock && kbdOpen {
				kbdLbl = tr("收起键盘")
			}
			if pillActionBtn(c.Key("cfd-kbd"), kbdLbl, a.showTouchDock && kbdOpen) {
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

			if a.portraitReflowActive {
				if pillActionBtn(c.Key("cfd-exit-reflow"), tr("还原宽屏窗口"), true) {
					a.disablePortraitReflowAndRestore()
					a.settings.TrackpadMode = true
				}
			} else {
				if pillActionBtn(c.Key("cfd-enter-reflow"), tr("竖屏满屏"), false) {
					a.enablePortraitReflow(winInfo)
				}
			}

			tpLbl := tr("切触控板")
			if a.settings.TrackpadMode {
				tpLbl = tr("切直触滑屏")
			}
			if pillActionBtn(c.Key("cfd-tpmode"), tpLbl, a.settings.TrackpadMode) {
				a.settings.TrackpadMode = !a.settings.TrackpadMode
				a.saveSettings()
				a.pushStreamSettings()
			}

			sendCombo := func(key string, mods ...string) {
				lbl := a.remoteLabel(false, key, mods...)
				if pillActionBtn(c.Key("cfd-k-"+lbl), lbl, false) {
					a.SendRemoteShortcut(windowID, key, mods...)
				}
			}
			sendCombo("enter", "cmd")
			sendCombo("k", "cmd")
			sendCombo("escape")
			if pillActionBtn(c.Key("cfd-paste"), a.remoteLabel(false, "v", "cmd"), false) && !a.settings.ViewOnly && a.conn != nil {
				if clip := c.ReadClipboard(); clip != "" {
					_ = a.conn.SyncClipboard(clip)
				}
				a.SendRemoteShortcut(windowID, "v", "cmd")
			}
		})

		if a.showTouchDock {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				in := ui.TextInput(c.Key(a.inputKey("cfd-ime")), &a.imeDraft).
					Radius(18).
					Placeholder(tr("输入或听写内容发送至电脑…")).ReturnKey(ui.ReturnSend).Grow(1).
					OnTextKey(func(k ui.TextKey) bool {
						if k.Key == ui.KeyBackspace && k.Mods == 0 && k.Text() == "" {
							a.SendRemoteShortcut(windowID, "backspace")
							return true
						}
						return false
					})
				a.consumeInputFocus("cfd-ime", in)
				send := func(sub protocol.SubmitAction) {
					if a.conn == nil || a.settings.ViewOnly {
						return
					}
					if a.imeDraft == "" {
						if sub == protocol.SubmitCmdEnter {
							a.SendRemoteShortcut(windowID, "enter", "cmd")
						} else {
							a.SendRemoteShortcut(windowID, "enter")
						}
						return
					}
					_ = a.conn.SendInput(protocol.InputEvent{
						WindowID: windowID,
						Kind:     protocol.InputIMEText,
						Text:     a.imeDraft,
						Submit:   sub,
					})
					a.imeDraft = ""
				}
				if in.Submitted() {
					send(protocol.SubmitCmdEnter)
				}
				sendBtn := ui.ButtonBase(c.Key("cfd-send")).Height(34).Padding(0, 14).Radius(17).Shrink(0).Center().Background(t.Accent)
				if sendBtn.Hovered() {
					sendBtn.Background(t.AccentHover)
				}
				sendBtn.Children(func() {
					ui.Text(c, fmt.Sprintf(tr("发送 %s"), a.remoteLabel(false, "enter", "cmd"))).FontSize(12.5).Bold().TextColor(t.AccentText).SingleLine()
				})
				if sendBtn.Clicked() {
					send(protocol.SubmitCmdEnter)
				}
			})
		}
	})
}

func pillActionBtn(c *ui.Context, label string, active bool) bool {
	t := c.Theme()
	b := ui.ButtonBase(c).Height(29).Padding(0, 11.5).Radius(14.5).Shrink(0).Center()
	if active {
		b.Background(t.Accent.Alpha(0.16)).Border(1, t.Accent.Alpha(0.38))
	} else if b.Hovered() {
		b.Background(t.SurfaceHover)
	} else {
		b.Background(secondaryFill(t))
	}
	fg := t.Text
	if active {
		fg = t.Accent
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(12).Bold().TextColor(fg).SingleLine()
	})
	return b.Clicked()
}

func tactileMouseBtn(c *ui.Context, label string, active bool, grow float32) bool {
	t := c.Theme()
	b := ui.ButtonBase(c).Grow(grow).Basis(0).FillHeight().Radius(11).Center()
	if active {
		b.Background(t.Accent)
	} else if b.Pressed() || b.Hovered() {
		b.Background(t.SurfaceHover)
	} else {
		b.Background(secondaryFill(t))
	}
	fg := t.Text
	if active {
		fg = t.AccentText
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(12.5).Bold().TextColor(fg).SingleLine()
	})
	return b.Clicked()
}

// renderMobileStreamSheet renders the iOS half-screen control sheet during remote window sessions.
func (a *App) renderMobileStreamSheet(c *ui.Context, winInfo protocol.WindowInfo) {
	t := c.Theme()
	mobile.Sheet(c, &a.mobileSheetOpen, mobile.SheetOptions{
		Detents: []float32{0.66, 0.92},
		Label:   tr("控制面板"),
	}, func() {
		ui.Scroll(c).Grow(1).Basis(0).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Padding(10, 16, 26, 16).Gap(16).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
					ui.Text(c, tr("远程控制面板")).FontSize(16).Bold().Grow(1)
					if a.portraitReflowActive || a.snapshot.Host.ResizedWindows > 0 {
						if ui.PrimaryButton(c.Key("ms-restore-exit"), tr("还原窗口并退出")).Clicked() {
							a.mobileSheetOpen = false
							a.RestoreAllRemoteWindows()
							a.leaveStreamToBrowser()
							c.Toast(tr("已还原电脑窗口并退出"))
						}
					}
					if ui.Button(c, tr("完成")).Clicked() {
						a.mobileSheetOpen = false
					}
				})

				// 1. Mobile Landscape-to-Portrait Mode Switcher
				ui.Column(c).FillWidth().Gap(6).Children(func() {
					ui.Text(c, tr("电脑横屏转手机竖屏方案")).FontSize(12).Bold().TextColor(t.TextMuted)
					modeIdx := int(a.settings.PortraitMode)
					if modeIdx < 0 || modeIdx > 3 {
						modeIdx = 1
					}
					if i := macSelect(c, "ms-layout", []string{tr("跟随手机"), tr("等高分栏"), tr("掌机触控"), tr("90°满屏")}, modeIdx, 0); i >= 0 {
						a.SetPortraitConvertMode(PortraitConvertMode(i))
					}
				})

				// 2. Stream Quality Preset
				ui.Column(c).FillWidth().Gap(6).Children(func() {
					ui.Text(c, tr("画质与弱网档位")).FontSize(12).Bold().TextColor(t.TextMuted)
					qIdx := int(a.settings.Preset)
					if qIdx > 4 {
						qIdx = 0
					}
					if i := macSelect(c, "ms-qpreset", []string{tr("自动"), tr("流畅"), tr("均衡"), tr("原画"), tr("省流")}, qIdx, 0); i >= 0 {
						a.SetPreset(qualityPreset(i))
					}
				})

				// 3. Common Desktop Shortcuts Grid (4x2 thumb buttons)
				ui.Column(c).FillWidth().Gap(6).Children(func() {
					ui.Text(c, tr("发送电脑快捷键")).FontSize(12).Bold().TextColor(t.TextMuted)
					shortcuts := [][4]struct {
						key  string
						mods []string
					}{
						{
							{"k", []string{"cmd"}},
							{"p", []string{"cmd"}},
							{"enter", []string{"cmd"}},
							{"escape", nil},
						},
						{
							{"space", []string{"cmd"}},
							{"tab", []string{"cmd"}},
							{"z", []string{"cmd"}},
							{"c", []string{"ctrl"}},
						},
					}
					for rIdx, row := range shortcuts {
						ui.Row(c.Key(fmt.Sprintf("ms-sc-r%d", rIdx))).FillWidth().Gap(8).Children(func() {
							for _, sc := range row {
								sc := sc
								if _, _, ok := remoteCombo(a.snapshot.Host.OS, sc.key, sc.mods); !ok {
									continue
								}
								lbl := a.remoteLabel(true, sc.key, sc.mods...)
								b := ui.ButtonBase(c.Key("ms-sc-"+lbl)).Grow(1).Basis(0).Height(40).Radius(10).Center().
									Background(t.Surface).Border(1, t.Border)
								b.Children(func() {
									ui.Text(c, lbl).FontSize(12).Bold().SingleLine()
								})
								if b.Clicked() {
									a.SendRemoteShortcut(winInfo.WindowID, sc.key, sc.mods...)
									a.mobileSheetOpen = false
								}
							}
						})
					}
				})

				// 4. Quick Toggles
				if a.snapshot.Host.CanUnlock {
					groupedCard(c, func() {
						ui.Row(c).FillWidth().Padding(11, 14).Gap(10).AlignItems(ui.Center).Children(func() {
							sf(c, "lock.open", svgUnlock, 16).Color(t.Accent)
							ui.Column(c).Grow(1).Gap(2).Children(func() {
								lbl := tr("唤醒远端电脑屏幕")
								if a.snapshot.Host.ScreenLocked {
									lbl = tr("唤醒并自动解锁远端电脑")
								}
								ui.Text(c, lbl).FontSize(13).Bold()
								ui.Text(c, tr("使用本机加密保存的密码点亮并解锁电脑")).FontSize(11).TextColor(t.TextMuted)
							})
							if ui.PrimaryButton(c.Key("ms-ulk-btn"), tr("解锁")).Clicked() {
								a.mobileSheetOpen = false
								a.TriggerSavedUnlockNow()
							}
						})
					})
				}
				groupedCard(c, func() {
					a.prefSwitchRow(c, "ms-viewonly", tr("仅观看防误触模式"), tr("锁定触屏输入，仅实时监看远端任务进度"), &a.settings.ViewOnly, true)
					ui.Divider(c)
					a.prefSwitchRow(c, "ms-rcursor", tr("显示远端系统光标"), tr("在视频画面内合成显示电脑端真实鼠标指针"), &a.settings.ShowRemoteCursor, true)
					ui.Divider(c)
					a.prefSwitchRow(c, "ms-hud", tr("显示左上角实时网络 HUD"), tr("查看 WebRTC/TCP 通道、FPS、延迟与实时码率"), &a.settings.ShowStatsHUD, false)
					ui.Divider(c)
					ui.Row(c).FillWidth().Padding(11, 14).Gap(10).AlignItems(ui.Center).Children(func() {
						ui.Column(c).Grow(1).Gap(2).Children(func() {
							ui.Text(c, tr("强制 WebSocket TCP 穿透")).FontSize(13).Bold()
							ui.Text(c, tr("移动网络或热点 UDP 受限时开启")).FontSize(11).TextColor(t.TextMuted)
						})
						ft := a.settings.ForceTCP
						if macSwitch(c.Key("ms-ftcp"), &ft).Changed() {
							a.SetForceTCP(ft)
						}
					})
				})
			})
		})
	})
}

// renderMobileTerminalBar provides Esc, Tab, Ctrl+C, Arrow keys, and a reliable line-input bar for mobile SSH/PTY.
func (a *App) renderMobileTerminalBar(c *ui.Context, bottomSafe float32) {
	t := c.Theme()
	if a.termConn == nil {
		return
	}
	kbdOpen := bottomSafe > 100
	ui.Divider(c)
	ui.Column(c).FillWidth().Padding(8, 10, 8, 10).Gap(8).Background(t.Surface).Shrink(0).Children(func() {
		ui.ScrollHorizontal(c).FillWidth().Gap(6).Children(func() {
			kbdLbl := tr("弹起键盘")
			if kbdOpen {
				kbdLbl = tr("收起键盘")
			}
			if pillActionBtn(c.Key("mtk-kbd"), kbdLbl, kbdOpen) {
				if kbdOpen {
					a.dismissKeyboard()
				} else {
					a.requestInputFocus("mterm")
				}
			}

			sendRaw := func(lbl string, seq []byte) {
				if pillActionBtn(c.Key("mtk-"+lbl), lbl, false) && a.termConn != nil {
					_, _ = a.termConn.Write(seq)
				}
			}
			sendRaw("Esc", []byte{0x1b})
			sendRaw("Tab", []byte{'\t'})
			sendRaw("Ctrl+C", []byte{0x03})
			sendRaw("Ctrl+D", []byte{0x04})
			sendRaw("Ctrl+L", []byte{0x0c})
			sendRaw("↑", []byte{0x1b, '[', 'A'})
			sendRaw("↓", []byte{0x1b, '[', 'B'})
			sendRaw("←", []byte{0x1b, '[', 'D'})
			sendRaw("→", []byte{0x1b, '[', 'C'})
		})

		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			in := ui.TextInput(c.Key(a.inputKey("mterm-in")), &a.termDraft).
				Radius(18).
				Autocorrect(false).Capitalize(ui.CapitalizeNone).
				Placeholder(tr("输入终端命令或听写后执行…")).ReturnKey(ui.ReturnSend).Grow(1).
				OnTextKey(func(k ui.TextKey) bool {
					if k.Key == ui.KeyBackspace && k.Mods == 0 && k.Text() == "" && a.termConn != nil {
						_, _ = a.termConn.Write([]byte{0x7f})
						return true
					}
					return false
				})
			a.consumeInputFocus("mterm", in)
			execCmd := func() {
				if a.termConn == nil {
					return
				}
				// The Enter key is \r: a Unix terminal takes \n as well, but PowerShell only starts a new line.
				_, _ = a.termConn.Write([]byte(a.termDraft + "\r"))
				a.termDraft = ""
			}
			if in.Submitted() {
				execCmd()
			}
			runBtn := ui.ButtonBase(c.Key("mterm-run")).Height(34).Padding(0, 15).Radius(17).Shrink(0).Center().Background(t.Accent)
			if runBtn.Hovered() {
				runBtn.Background(t.AccentHover)
			}
			runBtn.Children(func() {
				ui.Text(c, tr("执行")).FontSize(12.5).Bold().TextColor(t.AccentText).SingleLine()
			})
			if runBtn.Clicked() {
				execCmd()
			}
		})
	})
}
