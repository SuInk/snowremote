package uiapp

import (
	"fmt"
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"anyremote/internal/permissionflow"
	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

// MARK: - Toolbar menus: shortcuts and the network

func (a *App) buildShortcutsMenu(m *ui.Menu, winInfo protocol.WindowInfo) {
	combos := []struct {
		lbl  string // %s: the shortcut
		key  string
		mods []string
	}{
		{tr("发送 %s（AI 对话 / 命令面板）"), "k", []string{"cmd"}},
		{tr("发送 %s（快速跳转文件）"), "p", []string{"cmd"}},
		{tr("发送 %s（提交 / 执行）"), "enter", []string{"cmd"}},
		{tr("发送 %s（停止生成 / 关闭弹窗）"), "escape", nil},
		{"---", "", nil},
		{tr("发送 %s（聚焦 / 搜索）"), "space", []string{"cmd"}},
		{tr("发送 %s（切换远端前台应用）"), "tab", []string{"cmd"}},
		{tr("发送 %s（中断运行任务）"), "c", []string{"ctrl"}},
		{"---", "", nil},
		{tr("发送 %s（保存当前文件）"), "s", []string{"cmd"}},
		{tr("发送 %s（撤销上一步）"), "z", []string{"cmd"}},
		{tr("发送 %s（重做）"), "z", []string{"cmd", "shift"}},
		{tr("发送 %s（刷新 / 重新运行）"), "r", []string{"cmd"}},
		{tr("发送 %s（关闭远端当前标签页）"), "w", []string{"cmd"}},
	}
	for _, cb := range combos {
		cb := cb
		if cb.lbl == "---" {
			m.Separator()
			continue
		}
		if _, _, ok := remoteCombo(a.snapshot.Host.OS, cb.key, cb.mods); !ok {
			continue
		}
		if m.Item(fmt.Sprintf(cb.lbl, comboLabel(a.snapshot.Host.OS, cb.key, cb.mods...))).Disabled(a.settings.ViewOnly).Chosen() {
			a.SendRemoteShortcut(winInfo.WindowID, cb.key, cb.mods...)
		}
	}

	m.Separator()

	if m.Item(tr("强制置顶并聚焦此远端窗口")).Chosen() && a.conn != nil {
		_ = a.conn.FocusWindow(winInfo.WindowID)
	}

	// Switch between sibling windows of the same app
	for _, app := range a.snapshot.Apps {
		if app.ID == winInfo.AppID && len(app.Windows) > 1 {
			app := app
			m.Submenu(fmt.Sprintf(tr("切换「%s」其他窗口 (%d)"), app.Name, len(app.Windows)), func(sub *ui.Menu) {
				for _, sib := range app.Windows {
					sib := sib
					if sub.Item(sib.Title).Radio(sib.WindowID == winInfo.WindowID).Chosen() && sib.WindowID != winInfo.WindowID {
						a.openWindowStream(sib)
					}
				}
			})
			break
		}
	}
}

func (a *App) buildNetworkMenu(m *ui.Menu) {
	chName := tr("WebSocket TCP（可靠回退通道）")
	if a.rtcConnected && !a.settings.ForceTCP {
		chName = tr("WebRTC P2P UDP（超低延迟直连）")
	}
	resText := tr("等待首帧…")
	if a.lastFrameW > 0 && a.lastFrameH > 0 {
		resText = fmt.Sprintf("%d × %d px", a.lastFrameW, a.lastFrameH)
	}
	rateText := fmt.Sprintf("%d KB/s  ·  %d FPS  ·  RTT %d ms", a.bitrateKBps, a.lastFPS, a.rttMs)
	sub := resText
	if codec := codecText(a.streamStats.Codec); codec != "" {
		sub += "  ·  " + codec
	}
	sub += "  ·  " + rateText

	m.Item(tr("当前通道：") + chName).Subtitle(sub).Disabled(true)

	m.Separator()

	if m.Item(tr("自动优先 WebRTC P2P（低延迟 UDP 直连）")).
		Subtitle(tr("弱网支持 2 次快速重传，不通时 0ms 回退 TCP")).
		Radio(!a.settings.ForceTCP).Chosen() {
		a.SetForceTCP(false)
	}
	if m.Item(tr("强制 WebSocket TCP 兼容模式")).
		Subtitle(tr("适用于严格企业内网或封锁 UDP 的防火墙环境")).
		Radio(a.settings.ForceTCP).Chosen() {
		a.SetForceTCP(true)
	}

	m.Separator()

	if m.Item(tr("显示画面统计")).Checked(a.settings.ShowStatsHUD).Chosen() {
		a.settings.ShowStatsHUD = !a.settings.ShowStatsHUD
		a.saveSettings()
	}

	if m.Item(tr("立即重新握手连接")).Chosen() && a.desiredEndpoint != "" {
		a.connectToEndpoint(a.desiredEndpoint)
	}
}

// buildWindowActionMenu populates the context / "⋯" menu for any window card in the workspace.
func (a *App) buildWindowActionMenu(m *ui.Menu, app protocol.AppEntry, win protocol.WindowInfo) {
	if m.Item(tr("打开")).Chosen() {
		a.settings.ViewOnly = false
		a.saveSettings()
		a.openWindowStream(win)
	}
	if m.Item(tr("以「仅观看模式」打开（防误触）")).Chosen() {
		a.settings.ViewOnly = true
		a.saveSettings()
		a.openWindowStream(win)
	}

	m.Separator()

	if m.Item(tr("将远端窗口置顶聚焦")).Chosen() && a.conn != nil {
		_ = a.conn.FocusWindow(win.WindowID)
	}
	if m.Item(tr("一键还原原始宽屏尺寸")).Chosen() && a.conn != nil {
		_ = a.conn.RestoreWindows(win.WindowID)
	}

	m.Submenu(tr("重设远端窗口尺寸"), func(sub *ui.Menu) {
		for _, sz := range [][2]float64{{1280, 800}, {1440, 900}, {1680, 1050}, {1920, 1080}} {
			w, h := sz[0], sz[1]
			if sub.Item(fmt.Sprintf("%.0f × %.0f", w, h)).Chosen() {
				a.ResizeRemoteWindowTo(win.WindowID, w, h)
			}
		}
	})

	if app.InstalledCLI {
		if m.Item(tr("打开关联持久终端 (") + app.Name + ")").Chosen() {
			a.createAndOpenTerm(app.ID, app.Name)
		}
	}

	m.Separator()

	if m.Item(tr("复制窗口标题与分辨率")).Chosen() && a.hasSvc {
		a.services.WriteClipboard(fmt.Sprintf("%s — %s (%.0f×%.0f)", app.Name, win.Title, win.Bounds.Width, win.Bounds.Height))
	}
}

// renderPermStatusRow is one macOS permission: granted, or with the one button that grants it. The
// restart macOS needs for 屏幕录制 joins it once that button was used; the rarely needed rest is in ⋯.
func (a *App) renderPermStatusRow(c *ui.Context, title, desc string, ok bool, p permissionflow.Permission, showRestart bool) {
	t := c.Theme()
	col := t.Warning
	if ok {
		col = t.Success
	}
	ui.Row(c.Key("perm-row-"+title)).FillWidth().Padding(12, 16).Gap(10).AlignItems(ui.Center).Children(func() {
		statusDot(c, col)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, title).FontSize(13).SingleLine()
			ui.Text(c, desc).FontSize(11.5).TextColor(t.TextMuted)
		})
		if ok {
			ui.Text(c, tr("已授权")).FontSize(11.5).TextColor(col).Shrink(0).SingleLine()
			return
		}
		if showRestart && a.permAsked(p) && macButton(c.Key("rel-"+title), tr("重启生效"), false).
			Tooltip(tr("打开屏幕录制后，要重新启动 SnowRemote 才生效")).Clicked() {
			a.relaunchSelf(0)
		}
		if macButton(c.Key("open-"+title), tr("去开启…"), true).Clicked() {
			a.triggerPermissionGuide(p)
		}
		more := ui.ButtonBase(c.Key("more-"+title)).Size(24, 26).Radius(6).Center().Shrink(0).Label(tr("更多")).FocusRing(false)
		if more.Hovered() {
			more.Background(t.Text.Alpha(0.07))
		}
		more.Children(func() { sf(c, "ellipsis", svgMore, 14).Color(t.Text.Alpha(0.8)) })
		more.PopoverMenuButton(func(m *ui.Menu) {
			if showRestart && m.Item(tr("重新启动 SnowRemote")).Chosen() {
				a.relaunchSelf(0)
			}
			if m.Item(tr("开关已打开仍无效：重置授权")).Chosen() {
				a.askPermissionReset(p)
			}
		})
	})
}

// MARK: - Complete Apple System-Settings-Style "偏好设置" Page

// renderPreferencesPage keeps only what people actually change. Everything else has a good default,
// and the per-window controls (仅观看, 修饰键, 传输通道) live in the window's own menus where they apply.
func (a *App) renderPreferencesPage(c *ui.Context) {
	if !macStyle {
		a.renderPreferencesBody(c)
		return
	}
	// A Mac's settings: one page, 这台 Mac.
	ui.Column(c).Grow(1).Basis(0).FillWidth().FillHeight().Children(func() {
		a.renderPreferencesBody(c)
	})
}

func (a *App) renderPreferencesBody(c *ui.Context) {
	_, _, bottomSafe, _ := c.SafeArea()
	ui.Scroll(c).Grow(1).Basis(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(16, 16, a.tabBarReserve(bottomSafe), 16).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(560).Gap(24).Children(func() {
				// 清晰度 and the clipboard are in a remote window's ⋯ menu.
				a.renderMacThisMacPrefs(c)
			})
		})
	})
}

// MARK: - Native macOS Screen Top Menu Bar (mygo.App.SetMenu)

func (a *App) InstallAppMenuBar() {
	if runtime.GOOS == "ios" || runtime.GOOS == "android" {
		return
	}
	if !a.menuFollowsLanguage {
		// The menu's own labels are set once: say them again in the new language.
		a.menuFollowsLanguage = true
		mygo.App.OnLocaleChanged(func(string) { a.InstallAppMenuBar() })
	}
	menuBar.app = a
	menu := mygo.NewMenu([]*mygo.MenuItem{
		{
			Label: "SnowRemote",
			Submenu: []*mygo.MenuItem{
				{Role: mygo.RoleAbout},
				updateMenuItem(),
				{Type: mygo.MenuItemSeparator},
				{
					Label:       tr("偏好设置…"),
					Accelerator: "CmdOrCtrl+,",
					Click: func(_ *mygo.MenuItem, w *mygo.Window) {
						a := a.shownIn(w)
						a.runUI(func() { a.OpenPreferences() })
					},
				},
				{Type: mygo.MenuItemSeparator},
				{Role: mygo.RoleServices},
				{Type: mygo.MenuItemSeparator},
				{Role: mygo.RoleHide},
				{Role: mygo.RoleHideOthers},
				{Role: mygo.RoleUnhide},
				{Type: mygo.MenuItemSeparator},
				{Role: mygo.RoleQuit},
			},
		},
		{
			Label: tr("连接"),
			Submenu: []*mygo.MenuItem{
				{
					Label:       tr("连接到远端主机…"),
					Accelerator: "CmdOrCtrl+K",
					Click: func(_ *mygo.MenuItem, w *mygo.Window) {
						a := a.shownIn(w)
						a.runUI(func() { a.OpenConnectModal() })
					},
				},
				{
					Label:       tr("新建远端持久终端"),
					Accelerator: "CmdOrCtrl+T",
					Click: func(_ *mygo.MenuItem, w *mygo.Window) {
						a := a.shownIn(w)
						a.runUI(func() { a.createAndOpenTerm("shell", tr("终端")) })
					},
				},
				{
					Label:       tr("刷新窗口与会话列表"),
					Accelerator: "CmdOrCtrl+R",
					Click: func(_ *mygo.MenuItem, w *mygo.Window) {
						a := a.shownIn(w)
						a.runUI(func() { a.RefreshCurrentHost() })
					},
				},
				{Type: mygo.MenuItemSeparator},
				{
					Label: tr("返回主工作台"),
					Click: func(_ *mygo.MenuItem, w *mygo.Window) {
						a := a.shownIn(w)
						a.runUI(func() { a.leaveStreamToBrowser() })
					},
				},
				{
					Label: tr("断开当前主机连接"),
					Click: func(_ *mygo.MenuItem, w *mygo.Window) {
						a := a.shownIn(w)
						a.runUI(func() { a.disconnectRemote() })
					},
				},
			},
		},
		{Role: mygo.RoleEditMenu},
		{
			Label: tr("显示"),
			Submenu: []*mygo.MenuItem{
				{
					Label: tr("画质：自动"),
					Click: func(_ *mygo.MenuItem, w *mygo.Window) {
						a := a.shownIn(w)
						a.runUI(func() { a.SetPreset(qualityAuto) })
					},
				},
				{
					Label: tr("画质：原画"),
					Click: func(_ *mygo.MenuItem, w *mygo.Window) {
						a := a.shownIn(w)
						a.runUI(func() { a.SetPreset(qualityRetina) })
					},
				},
				{
					Label: tr("画质：流畅"),
					Click: func(_ *mygo.MenuItem, w *mygo.Window) {
						a := a.shownIn(w)
						a.runUI(func() { a.SetPreset(qualityTurbo60) })
					},
				},
				{
					Label: tr("画质：省流量"),
					Click: func(_ *mygo.MenuItem, w *mygo.Window) {
						a := a.shownIn(w)
						a.runUI(func() { a.SetPreset(qualityDataSaver) })
					},
				},
				{
					Label: tr("编码方式"),
					Submenu: func() []*mygo.MenuItem {
						items := []*mygo.MenuItem{
							{
								Label: tr("自动"),
								Click: func(_ *mygo.MenuItem, w *mygo.Window) {
									a := a.shownIn(w)
									a.runUI(func() { a.SetStreamCodecPref("") })
								},
							},
						}
						if platform.CanDecodeVideoRGBA() {
							items = append(items, &mygo.MenuItem{
								Label: "HEVC 4:4:4",
								Click: func(_ *mygo.MenuItem, w *mygo.Window) {
									a := a.shownIn(w)
									a.runUI(func() { a.SetStreamCodecPref("hevc444") })
								},
							})
						}
						if platform.CanDecodeHEVC() {
							items = append(items, &mygo.MenuItem{
								Label: "HEVC (H.265)",
								Click: func(_ *mygo.MenuItem, w *mygo.Window) {
									a := a.shownIn(w)
									a.runUI(func() { a.SetStreamCodecPref("hevc") })
								},
							})
						}
						items = append(items, &mygo.MenuItem{
							Label: "H.264",
							Click: func(_ *mygo.MenuItem, w *mygo.Window) {
								a := a.shownIn(w)
								a.runUI(func() { a.SetStreamCodecPref("h264") })
							},
						})
						return items
					}(),
				},
				{
					Label: tr("帧率上限"),
					Submenu: []*mygo.MenuItem{
						{
							Label: tr("自动"),
							Click: func(_ *mygo.MenuItem, w *mygo.Window) {
								a := a.shownIn(w)
								a.runUI(func() { a.SetStreamFPSPref(0) })
							},
						},
						{
							Label: tr("30 帧"),
							Click: func(_ *mygo.MenuItem, w *mygo.Window) {
								a := a.shownIn(w)
								a.runUI(func() { a.SetStreamFPSPref(30) })
							},
						},
						{
							Label: tr("60 帧"),
							Click: func(_ *mygo.MenuItem, w *mygo.Window) {
								a := a.shownIn(w)
								a.runUI(func() { a.SetStreamFPSPref(60) })
							},
						},
						{
							Label: tr("120 帧"),
							Click: func(_ *mygo.MenuItem, w *mygo.Window) {
								a := a.shownIn(w)
								a.runUI(func() { a.SetStreamFPSPref(120) })
							},
						},
					},
				},
				{Type: mygo.MenuItemSeparator},
				{
					Label: tr("切换自动调整远端窗口尺寸"),
					Click: func(_ *mygo.MenuItem, w *mygo.Window) {
						a := a.shownIn(w)
						a.runUI(func() {
							a.settings.AutoFitRemoteWin = !a.settings.AutoFitRemoteWin
							a.lastAutoFitW, a.lastAutoFitH = 0, 0
							a.saveSettings()
						})
					},
				},
				{
					Label:       tr("切换左上角实时性能 HUD"),
					Accelerator: "CmdOrCtrl+Shift+I",
					Click: func(_ *mygo.MenuItem, w *mygo.Window) {
						a := a.shownIn(w)
						a.runUI(func() {
							a.settings.ShowStatsHUD = !a.settings.ShowStatsHUD
							a.saveSettings()
						})
					},
				},
				{
					Label:       tr("切换手机端尺寸预览（竖屏 / 横屏 / 桌面）"),
					Accelerator: "CmdOrCtrl+Shift+M",
					Click: func(_ *mygo.MenuItem, w *mygo.Window) {
						a := a.shownIn(w)
						a.runUI(func() {
							a.CycleMobilePreview()
						})
					},
				},
				{Type: mygo.MenuItemSeparator},
				{
					Label: tr("屏幕：跟随被控"),
					Click: func(_ *mygo.MenuItem, w *mygo.Window) {
						a := a.shownIn(w)
						a.runUI(func() { a.setDesktopFitMode(desktopFitRemote) })
					},
				},
				{
					Label: tr("屏幕：跟随本机"),
					Click: func(_ *mygo.MenuItem, w *mygo.Window) {
						a := a.shownIn(w)
						a.runUI(func() { a.setDesktopFitMode(desktopFitLocal) })
					},
				},
				{
					Label: tr("屏幕：自定义分辨率…"),
					Click: func(_ *mygo.MenuItem, w *mygo.Window) {
						a := a.shownIn(w)
						a.runUI(func() { a.openCustomResDialog() })
					},
				},
				{Type: mygo.MenuItemSeparator},
				{
					Label: tr("切换窗口模式自动隐藏顶栏"),
					Click: func(_ *mygo.MenuItem, w *mygo.Window) {
						a := a.shownIn(w)
						a.runUI(func() {
							a.setAutoHideStreamBar(!a.settings.AutoHideStreamBar)
						})
					},
				},
				{Type: mygo.MenuItemSeparator},
				{Role: mygo.RoleToggleFullScreen},
			},
		},
		{
			Label: tr("控制"),
			Submenu: []*mygo.MenuItem{
				{
					Label: tr("切换「仅观看 / 完全控制」"),
					Click: func(_ *mygo.MenuItem, w *mygo.Window) {
						a := a.shownIn(w)
						a.runUI(func() {
							a.settings.ViewOnly = !a.settings.ViewOnly
							a.saveSettings()
						})
					},
				},
				{
					Label: tr("切换「显示远端系统光标」"),
					Click: func(_ *mygo.MenuItem, w *mygo.Window) {
						a := a.shownIn(w)
						a.runUI(func() {
							a.settings.ShowRemoteCursor = !a.settings.ShowRemoteCursor
							a.saveSettings()
							a.pushStreamSettings()
						})
					},
				},
				{
					Label: tr("切换「交换 Control ⌃ 与 Command ⌘」"),
					Click: func(_ *mygo.MenuItem, w *mygo.Window) {
						a := a.shownIn(w)
						a.runUI(func() {
							a.settings.SwapCtrlCmd = !a.settings.SwapCtrlCmd
							a.saveSettings()
						})
					},
				},
				{
					Label: tr("切换「强制 WebSocket TCP 传输」"),
					Click: func(_ *mygo.MenuItem, w *mygo.Window) {
						a := a.shownIn(w)
						a.runUI(func() {
							a.SetForceTCP(!a.settings.ForceTCP)
						})
					},
				},
				{Type: mygo.MenuItemSeparator},
				{
					Label: tr("立即发送本机剪贴板到远端"),
					Click: func(_ *mygo.MenuItem, w *mygo.Window) {
						a := a.shownIn(w)
						a.runUI(func() { a.PushClipboardToRemote() })
					},
				},
				{
					Label: tr("唤醒并解锁远端电脑"),
					Click: func(_ *mygo.MenuItem, w *mygo.Window) {
						a := a.shownIn(w)
						a.runUI(func() { a.TriggerSavedUnlockNow() })
					},
				},
			},
		},
		{
			Label:   tr("远端快捷键"),
			Submenu: a.menuBarShortcuts(menuBar.os),
		},
		{Role: mygo.RoleWindowMenu},
	})
	mygo.App.SetMenu(menu)
}

// menuBarShortcuts are 远端快捷键 in the menu bar, for a computer with this system.
func (a *App) menuBarShortcuts(os string) []*mygo.MenuItem {
	var items []*mygo.MenuItem
	add := func(label, key string, mods ...string) {
		if _, _, ok := remoteCombo(os, key, mods); !ok {
			return
		}
		items = append(items, &mygo.MenuItem{
			Label: fmt.Sprintf(label, comboLabel(os, key, mods...)),
			Click: func(_ *mygo.MenuItem, w *mygo.Window) {
				a := a.shownIn(w)
				a.runUI(func() {
					if a.activeWindow != nil {
						a.SendRemoteShortcut(a.activeWindow.WindowID, key, mods...)
					}
				})
			},
		})
	}
	add(tr("发送 %s（AI / 命令面板）"), "k", "cmd")
	add(tr("发送 %s（提交指令）"), "enter", "cmd")
	add(tr("发送 %s（取消 / 中断）"), "escape")
	add(tr("发送 %s（聚焦搜索）"), "space", "cmd")
	add(tr("发送 %s（中断进程）"), "c", "ctrl")
	return items
}
