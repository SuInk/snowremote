package uiapp

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/ui"

	"anyremote/internal/protocol"
)

// MARK: - Desktop sidebar
//
// Three layers, each quieter than the one above it, as macOS source lists are:
//
//  1. The computer you're on: a larger tile, its name, how it is reached. A click opens the menu that
//     switches computers (⌃1–⌃9), manages them or adds one. Other computers don't sit in the sidebar.
//  2. What that computer has: 窗口, 终端, 聊天 and 端口转发 with no heading, then its AI apps under
//     AI 编程. Only the chosen row's symbol is tinted; statuses are small text, and only 待确认 has a
//     color of its own.
//  3. This computer: 共享这台 Mac (phones connecting here), then Tailscale and 设置.

// onComputerPage is whether the main area shows something of the connected computer.
func (a *App) onComputerPage() bool {
	switch a.page {
	case navWindows, navTerminals, navChat, navFiles, navPorts:
		return true
	}
	return false
}

// connectedRoute says how the connected computer is reached and how far away it is: 附近 · 3 ms.
func (a *App) connectedRoute() string {
	if a.conn == nil {
		return ""
	}
	via := a.tailnetRouteLabel()
	if via == "" {
		for _, sc := range a.sidebarComputers() {
			if a.sideConnected(sc) && sc.via != "" {
				via = sc.via
				break
			}
		}
	}
	if via == "" {
		via = "TCP"
		if a.rtcConnected && !a.settings.ForceTCP {
			via = tr("直连")
		}
	}
	return fmt.Sprintf("%s · %d ms", via, a.rttMs)
}

// sideTint is a sidebar symbol's color: the accent on the chosen row, gray elsewhere.
func sideTint(t *ui.Theme, selected bool) ui.Color {
	if selected {
		return macAccent(t)
	}
	return t.Text.Alpha(0.55)
}

func (a *App) renderDesktopSidebar(c *ui.Context, winW float32) {
	bar := c.TitleBar()
	t := c.Theme()
	border, shadow := ui.RGBA(0, 0, 0, 0.06), ui.RGBA(0, 0, 0, 0.10)
	if t.Dark {
		border, shadow = ui.RGBA(255, 255, 255, 0.07), ui.RGBA(0, 0, 0, 0.35)
	}
	ui.Box(c).Width(a.sideWidth(winW)).Shrink(0).FillHeight().Padding(sideMargin).Children(func() {
		ui.Column(c).Fill().Radius(14).Clip().Background(sidebarBg(t)).Border(1, border).Shadow(0, 8, 30, 0, shadow).Children(func() {
			a.renderSidebarCard(c, bar.Height)
		})
	})
}

// renderSidebarCard is what the floating sidebar card holds, top to bottom.
func (a *App) renderSidebarCard(c *ui.Context, barH float32) {
	t := c.Theme()
	{
		// Room for the traffic lights, and the button that tucks the sidebar away.
		ui.Row(c).FillWidth().Height(max(float32(desktopBarH)-sideMargin, barH-sideMargin)).Shrink(0).Padding(0, sideInset, 0, 0).
			AlignItems(ui.Center).Gap(2).DragWindow().Children(func() {
			ui.Spacer(c)
			add := ui.ButtonBase(c.Key("side-add")).Size(28, 28).Radius(7).Center().Shrink(0).Label(tr("添加电脑")).Tooltip(tr("添加电脑") + " " + keyLabel("K")).FocusRing(false)
			sideFill(c, add, false)
			add.Children(func() { sf(c, "plus", svgPlus, 15).Color(t.Text.Alpha(0.75)) })
			if add.Clicked() {
				a.addOpen = true
			}
			if sideToggleButton(c, "side-hide", tr("收起侧栏")).Clicked() {
				a.sideHidden = true
			}
		})
		ui.Box(c).FillWidth().Padding(2, sideInset+2, 4, sideInset+2).Shrink(0).Children(func() {
			ui.SearchField(c.Key("side-search"), &a.deviceSearch).Placeholder(a.sideSearchHint()).FillWidth().Height(30)
		})
		ui.Scroll(c).Grow(1).Basis(0).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Padding(12, sideInset, 12, sideInset).Children(func() {
				a.renderSidebarDevices(c)
			})
		})
		a.renderSidebarAnnouncement(c)
		if !(a.page == navPreferences && a.mode != modeWindowStream) {
			a.renderSidebarAllDevicesRow(c)
		}
		// Padding, not a margin, which would push the full-width line out over the card's right edge.
		ui.Box(c).FillWidth().Shrink(0).Padding(0, sideInset+4).Children(func() {
			ui.Box(c).FillWidth().Height(0.5).Background(t.Text.Alpha(0.07))
		})
		a.renderSidebarFoot(c)
	}
}

// renderComputerHeader is the connected computer at the top of the sidebar, and the menu that
// switches to another.
func (a *App) renderComputerHeader(c *ui.Context) {
	t := c.Theme()
	name, sub := tr("未连接"), tr("选择一台电脑")
	dot := ui.Transparent
	switch {
	case a.conn != nil && a.reconnecting:
		name, sub, dot = a.hostDisplayName(), tr("正在重新连接…"), t.Warning
	case a.conn != nil:
		name, sub, dot = a.hostDisplayName(), a.connectedRoute(), t.Success
	case a.connecting:
		name, sub, dot = a.connectingName(), tr("正在连接…"), t.Warning
	}
	b := ui.ButtonBase(c.Key("side-computer")).FillWidth().Height(50).Padding(0, 10, 0, 8).Radius(10).Gap(10).
		AlignItems(ui.Center).Label(tr("切换电脑，当前 ") + name).Tooltip(tr("切换电脑")).FocusRing(false)
	sideFill(c, b, false) // a menu, never a place: only the hover shows
	b.Children(func() {
		ui.Box(c).Size(32, 32).Shrink(0).Children(func() {
			ui.Box(c).Fill().Radius(8).Center().Background(t.Text.Alpha(0.08)).Children(func() {
				sym, ic := "laptopcomputer", svgLaptop
				if a.conn != nil && !a.snapshot.Host.HasGUI && a.snapshot.Host.HostID != "" {
					sym, ic = "terminal", svgTerminal
				}
				sf(c, sym, ic, 17).Color(t.Text.Alpha(0.85))
			})
			if dot != ui.Transparent {
				ring := sidebarBg(t)
				ui.Box(c).Absolute().Right(-2).Bottom(-2).Size(10, 10).Radius(5).Background(dot).Border(2, ring)
			}
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			ui.Text(c, name).FontSize(13).FontWeight(600).SingleLine()
			ui.Text(c, sub).FontSize(11).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine()
		})
		if a.connecting && a.conn == nil {
			ui.Spinner(c).Size(12, 12)
		} else {
			sf(c, "chevron.up.chevron.down", svgChevronDown, 10).Color(t.TextMuted)
		}
	})
	b.PopoverMenuButton(func(m *ui.Menu) { a.buildComputerSwitchMenu(m) }, ui.PopoverMenuButtonOptions{
		At: ui.AnchorBottomStart, Self: ui.AnchorTopStart,
		Panel: func(p ui.Element) { p.Width(sidebarWidth + 24).Radius(12) },
		Item:  func(it ui.Element) { it.Radius(7) },
	})
}

// switchTargets are the computers ⌃1–⌃9 reach, in the menu's order: the online ones.
func (a *App) switchTargets() []sideComputer {
	return a.sidebarComputers()
}

// registerComputerShortcuts makes ⌘1–⌘9 (and ⌃1–⌃9) switch to the computer at that place in the
// sidebar. While a remote window/desktop stream is open its keys are its own, so they aren't taken then.
func (a *App) registerComputerShortcuts(c *ui.Context) {
	if a.mode == modeWindowStream {
		return
	}
	keys := []ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9}
	for i, k := range keys {
		i := i
		switchTo := func() {
			if list := a.switchTargets(); i < len(list) {
				sc := list[i]
				a.deviceSel = pcKey(sc)
				a.page = navDevices
				a.leaveStreamIfOpen()
				if !a.sideConnected(sc) {
					a.wantStayOnDevice = true
					a.openComputer(sc, true)
					a.page = navDevices
				}
			}
		}
		c.OnShortcut(ui.Ctrl, k, switchTo)
		c.OnShortcut(ui.Cmd, k, switchTo)
	}
}

// buildComputerSwitchMenu is the switcher: the computers (the connected one checked, each with how
// it is reached and its ⌃ number), the servers, then managing computers and the connected one.
func (a *App) buildComputerSwitchMenu(m *ui.Menu) {
	online := a.sidebarComputers()
	keys := []ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9}
	for i, sc := range online {
		sc := sc
		it := m.Item(sc.name).Radio(a.sideConnected(sc))
		if status, _ := a.computerStatusText(sc, true); status != "" {
			it.Trailing(status)
		}
		if i < len(keys) {
			it.Shortcut(ui.Ctrl, keys[i])
		}
		if it.Chosen() {
			a.openComputer(sc, true)
		}
	}
	if hosts := a.sshHosts(); len(hosts) > 0 {
		m.Separator()
		for _, h := range hosts {
			h := h
			if m.Item(h.Label()).Radio(a.page == navSSH && a.sshActive == h.ID).Trailing(serverKind(h)).Chosen() {
				a.openSSH(h.ID)
			}
		}
	}
	if len(online) == 0 && len(a.sshHosts()) == 0 {
		m.Item(tr("还没有电脑")).Disabled(true)
	}
	m.Separator()
	if m.Item(tr("管理电脑")).Chosen() {
		a.page = navDevices
		a.leaveStreamIfOpen()
	}
	if m.Item(tr("添加电脑…")).Shortcut(ui.Cmd, ui.KeyK).Chosen() {
		a.addOpen = true
	}
	if a.conn != nil {
		if m.Item(tr("端口转发…")).Chosen() {
			a.page = navPorts
			a.leaveStreamIfOpen()
		}
		m.Separator()
		if m.Item(tr("刷新")).Chosen() {
			_ = a.conn.RefreshState()
		}
		if m.Item(tr("断开连接")).Danger().Chosen() {
			a.disconnectRemote()
		}
	}
}

// leaveStreamIfOpen goes back from an open window to the pages, for a menu item that opens a page.
func (a *App) leaveStreamIfOpen() {
	if a.mode == modeWindowStream {
		a.leaveStreamToBrowser()
	}
}

// computerStatusText is computerStatus without a theme, for menus.
func (a *App) computerStatusText(sc sideComputer, reachable bool) (string, bool) {
	switch {
	case a.connecting && sc.ep != "" && a.desiredEndpoint == sc.ep:
		return tr("正在连接…"), false
	case a.sideConnected(sc):
		return a.connectedRoute(), true
	case a.failureAt(sc.ep) != "":
		return a.failureAt(sc.ep), false
	case !reachable:
		return tr("离线"), false
	}
	return sc.via, false
}

// sidePlace is one of the connected computer's places: a symbol, a name and something at its end.
func (a *App) sidePlace(c *ui.Context, key, sym string, ic *ui.SVG, label string, selected bool, trailing func()) bool {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).FillWidth().Height(30).Padding(0, 10).Radius(7).Gap(9).
		AlignItems(ui.Center).Label(label).Selected(selected).FocusRing(false)
	sideFill(c, b, selected)
	b.Children(func() {
		ui.Box(c).Size(18, 18).Shrink(0).Center().Children(func() {
			sf(c, sym, ic, 14.5).Color(sideTint(t, selected))
		})
		ui.Text(c, label).FontSize(13).TextColor(t.Text.Alpha(0.92)).Grow(1).MinWidth(0).SingleLine()
		if trailing != nil {
			trailing()
		}
	})
	return b.Clicked()
}

// renderSidebarPlaces is the connected computer's places, or 全部设备 while none is connected.
func (a *App) renderSidebarPlaces(c *ui.Context) {
	t := c.Theme()
	onPage := func(pg navPage) bool { return a.page == pg && a.mode != modeWindowStream }
	ui.Column(c).FillWidth().Gap(1).Children(func() {
		if a.conn == nil && !a.reconnecting {
			if a.sidePlace(c, "side-all", "square.grid.2x2", svgGrid, tr("我的设备"), a.onAllDevices() && a.mode != modeWindowStream, nil) {
				a.page = navDevices
			}
			return
		}
		if len(a.snapshot.Displays) > 0 {
			onDesk := a.mode == modeWindowStream && a.activeWindow != nil && protocol.IsDisplayStream(a.activeWindow.WindowID)
			if a.sidePlace(c, "side-desktop", "display", svgDisplay, tr("整个桌面"), onDesk, nil) && !onDesk {
				a.openDesktop()
			}
		}
		if a.sidePlace(c, "side-windows", "macwindow.on.rectangle", svgWindow, tr("窗口"), onPage(navWindows), nil) {
			a.page = navWindows
			a.leaveStreamIfOpen()
		}
		if a.sidePlace(c, "side-terms", "apple.terminal", svgTerminal, tr("终端"), onPage(navTerminals), nil) {
			a.page = navTerminals
			a.leaveStreamIfOpen()
		}
		unread := a.chatUnread
		if a.sidePlace(c, "side-chat", "bubble.left.and.text.bubble.right", svgChat, tr("聊天"), onPage(navChat), func() {
			if unread > 0 {
				ui.Box(c).Size(6, 6).Radius(3).Shrink(0).Background(macAccent(t))
			}
		}) {
			a.page = navChat
			a.leaveStreamIfOpen()
		}
		if a.sidePlace(c, "side-files", "folder", svgFolder, tr("文件"), onPage(navFiles), nil) {
			a.page = navFiles
			a.leaveStreamIfOpen()
		}
		n := a.forwardCount()
		if a.sidePlace(c, "side-ports", "arrow.left.arrow.right", svgArrows, tr("端口转发"), onPage(navPorts), func() {
			if n > 0 {
				ui.Text(c, fmt.Sprint(n)).FontSize(11).TextColor(t.TextMuted).FontFeatures("tnum")
			}
		}) {
			a.page = navPorts
			a.leaveStreamIfOpen()
		}
	})
}

// renderSidebarSettings is 设置's categories in the sidebar while 设置 is open, as in System
// Settings: each opens its page; 我的设备 goes back to the devices.
func (a *App) renderSidebarSettings(c *ui.Context) {
	t := c.Theme()
	q := strings.ToLower(strings.TrimSpace(a.deviceSearch))
	ui.Column(c).FillWidth().Gap(1).Children(func() {
		if a.sidePlace(c, "side-back", "chevron.left", svgChevronLeft, tr("我的设备"), false, nil) {
			a.page = navDevices
			a.prefsSub = ""
			a.deviceSearch = ""
		}
		ui.Box(c).Height(6)
		// The account first, as in Claude's settings: the picture, the name and how it signed in.
		if q == "" {
			title, sub, icon := a.accountSummary()
			b := ui.ButtonBase(c.Key("side-account")).FillWidth().Height(52).Padding(0, 10).Radius(10).Gap(10).
				AlignItems(ui.Center).Label(title).FocusRing(false)
			sideFill(c, b, false)
			b.Children(func() {
				sf(c, icon, svgUser, 30).Color(macAccent(t))
				ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
					ui.Text(c, title).FontSize(13).FontWeight(600).SingleLine()
					if sub != "" {
						ui.Text(c, sub).FontSize(11).TextColor(t.TextMuted).SingleLine()
					}
				})
			})
			if b.Clicked() {
				a.openAccount()
			}
			ui.Box(c).Height(6)
		}
		type place struct {
			sym   string
			ic    *ui.SVG
			words string // what searching finds it by, besides its name
		}
		places := map[string]place{
			"general":   {"gearshape", svgGear, tr("开机时打开 菜单栏 关闭 公告 通知 语言 更新 版本")},
			"host":      {"laptopcomputer", svgLaptop, tr("被控制 权限 保持唤醒 合盖 通知 剪贴板 局域网 本机地址") + " " + thisComputerName()},
			"connlog":   {"list.bullet", svgList, tr("安全")},
			"control":   {"display", svgDisplay, tr("远程控制 声音 SSH VNC RDP 服务器 远程桌面")},
			"creds":     {"key", svgKey, tr("密钥 密码 SSH") + " " + tr("安全")},
			"tailscale": {"network", svgNetwork, tr("远程连接 控制服务器")},
			"wireguard": {"lock.shield", svgShield, tr("远程连接 自己的网络")},
			"feedback":  {"bubble.left.and.text.bubble.right", svgChat, tr("意见 建议 问题 联系")},
		}
		shown := 0
		cur := firstNonEmpty(a.prefsSub, "general")
		for _, g := range prefsGroups() {
			titled := g.title == ""
			for _, key := range g.keys {
				it, label := places[key], prefsSubTitles()[key]
				if q != "" && !strings.Contains(strings.ToLower(g.title+" "+label+" "+it.words), q) {
					continue
				}
				if !titled {
					titled = true
					ui.Text(c, g.title).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted).Padding(14, 10, 4, 10)
				}
				shown++
				if a.sidePlace(c, "side-pref-"+key, it.sym, it.ic, label, cur == key, nil) {
					a.prefsSub = key
				}
			}
		}
		if shown == 0 {
			ui.Text(c, tr("没有符合的设置")).FontSize(12.5).TextColor(t.TextMuted).Padding(6, 10)
		}
	})
}

// sideSearchHint is the sidebar search field's placeholder: 搜索设置 while 设置 is open.
func (a *App) sideSearchHint() string {
	if a.page == navPreferences && a.mode != modeWindowStream {
		return tr("搜索设置")
	}
	return tr("搜索设备")
}

// renderSidebarInProgress lists only manually added windows and running terminal sessions on the
// connected computer under 进行中 — keeping the sidebar quiet until the user chooses windows to pin.
func (a *App) renderSidebarInProgress(c *ui.Context, q string) {
	if a.conn == nil {
		return
	}
	t := c.Theme()
	hostID := a.snapshot.Host.HostID
	var pinnedItems []appWinItem
	for _, it := range a.pinnedOpenWindows(a.snapshot) {
		if q != "" && !strings.Contains(strings.ToLower(it.app.Name+" "+it.win.Title), q) {
			continue
		}
		pinnedItems = append(pinnedItems, it)
	}
	var terms []protocol.TermSessionInfo
	for _, s := range a.snapshot.Sessions {
		if !s.Running {
			continue
		}
		title := firstNonEmpty(s.Title, s.Command, "shell")
		if q != "" && !strings.Contains(strings.ToLower(title+" "+s.Cwd), q) {
			continue
		}
		terms = append(terms, s)
	}
	if len(pinnedItems) == 0 && len(terms) == 0 {
		return
	}
	ui.Column(c).FillWidth().Gap(2).Padding(12, 0, 0, 0).Children(func() {
		ui.Text(c, tr("进行中")).FontSize(11).FontWeight(600).TextColor(t.TextMuted).Padding(0, 10, 4, 10)
		for _, it := range pinnedItems {
			win, app := *it.win, it.app
			label := app.Name
			if clean := cleanWindowTitle(win.Title); clean != "" && !strings.EqualFold(clean, cleanWindowTitle(app.Name)) && countAppWindows(pinnedItems, app.ID) > 1 {
				label = app.Name + " — " + clean
			}
			selected := a.mode == modeWindowStream && a.activeWindow != nil && a.activeWindow.WindowID == win.WindowID
			b := ui.ButtonBase(c.Key(fmt.Sprintf("side-ai-%d", win.WindowID))).FillWidth().Height(32).Padding(0, 10).Radius(8).Gap(9).
				AlignItems(ui.Center).Label(label).Tooltip(windowMenuLabel(app, win)).Selected(selected).FocusRing(false)
			sideFill(c, b, selected)
			b.ContextMenu(func(m *ui.Menu) {
				a.buildWindowActionMenu(m, app, win)
				m.Separator()
				if m.Item(tr("移除快捷入口")).Danger().Chosen() {
					a.togglePinnedWindow(hostID, app, win)
				}
			})
			b.Children(func() {
				ui.Box(c).Size(18, 18).Shrink(0).Center().Children(func() { a.renderAppIcon(c, app, 17) })
				ui.Text(c, label).FontSize(12.5).FontWeight(500).TextColor(t.Text.Alpha(0.92)).Grow(1).MinWidth(0).SingleLine()
				if st := a.windowShown(win); st != aiNone && st != aiIdle {
					col := st.color(t)
					ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
						if st == aiWorking {
							ui.Box(c).Size(5, 5).Radius(2.5).Background(col)
						}
						ui.Text(c, st.text()).FontSize(11).FontWeight(500).TextColor(col).SingleLine()
					})
				}
			})
			if b.Clicked() {
				a.openWindowStreamWithMode(win, ConvertColumnSlice)
			}
		}
		for _, s := range terms {
			s := s
			title := firstNonEmpty(s.Title, s.Command, tr("终端"))
			label := title
			if cwd := shortHomePath(s.Cwd); cwd != "" && !strings.Contains(label, cwd) {
				label = title + " · " + cwd
			}
			selected := a.page == navTerminals && a.activeTermID == s.SessionID && a.mode != modeWindowStream
			b := ui.ButtonBase(c.Key("side-ip-term-"+s.SessionID)).FillWidth().Height(32).Padding(0, 10).Radius(8).Gap(9).
				AlignItems(ui.Center).Label(label).Tooltip(label).Selected(selected).FocusRing(false)
			sideFill(c, b, selected)
			b.Children(func() {
				ui.Box(c).Size(18, 18).Radius(5).Shrink(0).Center().Background(t.Text.Alpha(0.08)).Children(func() {
					sf(c, "apple.terminal", svgTerminal, 11.5).Color(t.Text.Alpha(0.8))
				})
				ui.Text(c, label).FontSize(12.5).FontWeight(500).TextColor(t.Text.Alpha(0.92)).Grow(1).MinWidth(0).SingleLine()
				st := a.termShown(s)
				switch {
				case st != aiNone && st != aiIdle:
					ui.Text(c, st.text()).FontSize(11).FontWeight(500).TextColor(st.color(t)).Shrink(0).SingleLine()
				default:
					ui.Text(c, tr("运行中")).FontSize(11).TextColor(t.TextMuted).Shrink(0).SingleLine()
				}
			})
			if b.Clicked() {
				a.leaveStreamIfOpen()
				a.page = navTerminals
				a.attachRemoteTerm(s.SessionID, title)
			}
		}
	})
}

// renderSidebarAI is the connected computer's AI apps, each window with what it is doing.
func (a *App) renderSidebarAI(c *ui.Context) {
	if a.conn == nil {
		return
	}
	t := c.Theme()
	var items []appWinItem
	for _, app := range a.snapshot.Apps {
		if app.Category != protocol.CategoryAICoding {
			continue
		}
		for _, w := range app.Windows {
			cp := w
			items = append(items, appWinItem{app: app, win: &cp})
		}
	}
	if len(items) == 0 {
		return
	}
	ui.Column(c).FillWidth().Gap(1).Children(func() {
		ui.Text(c, tr("AI 编程")).FontSize(11).FontWeight(600).TextColor(t.TextMuted).Padding(0, 10, 5, 10)
		for _, it := range items {
			win, app := *it.win, it.app
			label := app.Name
			if win.Title != "" && win.Title != app.Name && countAppWindows(items, app.ID) > 1 {
				label = app.Name + " — " + win.Title
			}
			selected := a.mode == modeWindowStream && a.activeWindow != nil && a.activeWindow.WindowID == win.WindowID
			b := ui.ButtonBase(c.Key(fmt.Sprintf("side-ai-%d", win.WindowID))).FillWidth().Height(30).Padding(0, 10).Radius(7).Gap(9).
				AlignItems(ui.Center).Label(label).Tooltip(app.Name + " — " + win.Title).Selected(selected).FocusRing(false)
			sideFill(c, b, selected)
			b.ContextMenu(func(m *ui.Menu) { a.buildWindowActionMenu(m, app, win) })
			b.Children(func() {
				ui.Box(c).Size(18, 18).Shrink(0).Center().Children(func() { a.renderAppIcon(c, app, 16) })
				ui.Text(c, label).FontSize(13).TextColor(t.Text.Alpha(0.92)).Grow(1).MinWidth(0).SingleLine()
				if st := a.windowShown(win); st != aiNone && st != aiIdle {
					ui.Text(c, st.text()).FontSize(11).FontWeight(500).TextColor(st.color(t)).Shrink(0).SingleLine()
				}
			})
			if b.Clicked() {
				a.openWindowStreamWithMode(win, ConvertColumnSlice)
			}
		}
	})
}

func countAppWindows(items []appWinItem, appID string) int {
	n := 0
	for _, it := range items {
		if it.app.ID == appID {
			n++
		}
	}
	return n
}

// renderSidebarAllDevicesRow renders the bottom 全部设备 row right above the account footer divider.
func (a *App) renderSidebarAllDevicesRow(c *ui.Context) {
	t := c.Theme()
	allSelected := a.page == navDevices && a.showingAllDevices()
	total := len(a.desktopDevices())
	ui.Box(c).FillWidth().Padding(4, sideInset, 6, sideInset).Shrink(0).Children(func() {
		b := ui.ButtonBase(c.Key("side-all-devices")).FillWidth().Height(sideRowHeight).Padding(0, 10).Radius(8).Gap(9).
			AlignItems(ui.Center).Label(tr("全部设备")).Selected(allSelected).FocusRing(false)
		sideFill(c, b, allSelected)
		b.Children(func() {
			ui.Box(c).Size(18, 18).Shrink(0).Center().Children(func() {
				sf(c, "macbook.and.iphone", svgDevices, 15.5).Color(sideTint(t, allSelected))
			})
			weight := 500
			if allSelected {
				weight = 600
			}
			ui.Text(c, tr("全部设备")).FontSize(13).FontWeight(weight).TextColor(t.Text.Alpha(0.92)).Grow(1).SingleLine()
			if total > 0 {
				ui.Text(c, fmt.Sprintf("%d", total)).FontSize(11.5).FontFeatures("tnum").TextColor(t.TextMuted).Shrink(0).SingleLine()
			}
		})
		if b.Clicked() {
			a.deviceSel = "all"
			a.page = navDevices
			a.leaveStreamIfOpen()
		}
	})
}

// localMacFootStatus returns a compact one-line summary and status dot for this computer in the sidebar footer.
func (a *App) localMacFootStatus(c *ui.Context) (string, ui.Color) {
	t := c.Theme()
	prefix := thisComputerName() + " · "
	switch {
	case a.settings.HostOff:
		return prefix + tr("未开启"), t.TextMuted
	case a.localHost == nil && a.localHostErr != "":
		return prefix + tr("启动出错"), t.Danger
	case a.localHost == nil:
		return prefix + tr("启动中"), t.TextMuted
	case len(a.hostPermsMissing()) > 0:
		return prefix + tr("需授权"), t.Warning
	case !a.tailnetSignedIn() && !a.signedIn():
		return prefix + tr("仅局域网"), t.TextMuted
	}
	if n := len(a.localHost.ActiveClients()); n > 0 {
		return prefix + fmt.Sprintf(tr("%d 台已连"), n), t.Success
	}
	return prefix + tr("可被连接"), t.Success
}

// renderSidebarFoot merges the signed-in account and this Mac's sharing status at the bottom of the
// sidebar, with 设置 alongside it, so 这台 Mac no longer takes a separate row in the computer list.
func (a *App) renderSidebarFoot(c *ui.Context) {
	t := c.Theme()
	if a.page == navPreferences && a.mode != modeWindowStream {
		ui.Row(c).FillWidth().Padding(6, sideInset+6, 10, sideInset+8).Gap(4).Shrink(0).AlignItems(ui.Center).Children(func() {
			ui.Text(c, "AnyRemote "+shownVersion()).FontSize(11.5).TextColor(t.TextMuted).SingleLine().Grow(1).MinWidth(0)
			gear := ui.ButtonBase(c.Key("side-prefs")).Size(30, 30).Radius(8).Shrink(0).Center().Label(tr("设置")).Tooltip(tr("返回我的设备")).FocusRing(false)
			sideFill(c, gear, true)
			gear.Children(func() { sf(c, "gearshape", svgGear, 15).Color(macAccent(t)) })
			if gear.Clicked() {
				a.page = navDevices
				a.prefsSub = ""
				a.deviceSearch = ""
			}
		})
		return
	}
	running := a.tailnetSignedIn()
	signed := a.signedIn() || running
	name := tr("登录")
	switch {
	case a.signedIn():
		name = firstNonEmpty(a.accountName(), a.settings.AccountUser, "AnyRemote")
	case running:
		name = firstNonEmpty(a.tailnetName(), "Tailscale")
	}
	sub, dot := a.localMacFootStatus(c)
	selfSelected := a.page == navDevices && a.mode != modeWindowStream && !a.showingAllDevices() && a.chosenDevice().kind == devSelf
	ui.Row(c).FillWidth().Padding(6, sideInset, 10, sideInset).Gap(4).Shrink(0).AlignItems(ui.Center).Children(func() {
		b := ui.ButtonBase(c.Key("side-tailnet")).Grow(1).MinWidth(0).Height(44).Padding(0, 8).Radius(9).Gap(9).
			AlignItems(ui.Center).Label(name + " " + sub).Tooltip("AnyRemote v" + shownVersion()).FocusRing(false)
		sideFill(c, b, selfSelected)
		b.Children(func() {
			if signed {
				initial := "A"
				for _, r := range strings.TrimSpace(name) {
					initial = strings.ToUpper(string(r))
					break
				}
				ui.Box(c).Size(28, 28).Radius(14).Shrink(0).Center().
					Gradient(ui.Hex("#5E5CE6"), ui.Hex("#0A84FF"), 135).Children(func() {
					ui.Text(c, initial).FontSize(12.5).FontWeight(700).TextColor(ui.RGB(255, 255, 255)).SingleLine()
				})
			} else {
				ui.Box(c).Size(28, 28).Radius(14).Shrink(0).Center().Background(t.Text.Alpha(0.07)).Children(func() {
					sf(c, "person.crop.circle", svgUser, 16).Color(t.Text.Alpha(0.72))
				})
			}
			ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
				ui.Text(c, name).FontSize(12.5).FontWeight(600).TextColor(t.Text.Alpha(0.94)).SingleLine()
				ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(6, 6).Radius(3).Shrink(0).Background(dot)
					ui.Text(c, sub).FontSize(11).TextColor(t.TextMuted).SingleLine().Shrink(1).MinWidth(0)
				})
			})
		})
		b.PopoverMenuButton(func(m *ui.Menu) { a.buildAccountMenu(m, name) }, ui.PopoverMenuButtonOptions{
			At: ui.AnchorTopStart, Self: ui.AnchorBottomStart,
			Panel: func(p ui.Element) { p.MinWidth(232).Radius(12) },
			Item:  func(it ui.Element) { it.Radius(7) },
		})
		gear := ui.ButtonBase(c.Key("side-prefs")).Size(30, 30).Radius(8).Shrink(0).Center().Label(tr("设置")).Tooltip(tr("设置") + " " + keyLabel(",")).FocusRing(false)
		sideFill(c, gear, a.page == navPreferences)
		gear.Children(func() { sf(c, "gearshape", svgGear, 15).Color(t.Text.Alpha(0.6)) })
		if gear.Clicked() {
			a.page = navPreferences
		}
	})
}

// buildAccountMenu is the menu of the account at the foot of the sidebar, in groups: the account
// (or signing in) and this computer; the settings, the language and updates; signing out, last.
// Signed in with Tailscale alone there is no 登录…, and signing out is on the account's page.
func (a *App) buildAccountMenu(m *ui.Menu, name string) {
	item := func(it *ui.MenuItem, label, symbol string, svg *ui.SVG) *ui.MenuItem {
		return it.Content(func(x ui.MenuItemContent) {
			ui.Row(x.Context).Gap(9).AlignItems(ui.Center).Children(func() {
				ui.Box(x.Context).Size(16, 16).Shrink(0).Center().Children(func() {
					sf(x.Context, symbol, svg, 13).Color(x.Text.Alpha(0.75))
				})
				ui.Text(x.Context, label).TextColor(x.Text).SingleLine()
			})
		})
	}
	if a.signedIn() || a.tailnetSignedIn() {
		m.Item(name).Disabled(true)
	}
	if a.signedIn() {
		if item(m.Item(tr("账号与设备")), tr("账号与设备"), "person.crop.circle", svgUser).Chosen() {
			a.openAccountPage()
		}
	} else if a.tailnetSignedIn() {
		if item(m.Item(tr("Tailscale 账号")), tr("Tailscale 账号"), "person.crop.circle", svgUser).Chosen() {
			a.openAccount()
		}
	} else if item(m.Item(tr("登录…")), tr("登录…"), "person.crop.circle", svgUser).Chosen() {
		a.openSignIn()
	}
	if item(m.Item(thisComputerName()), thisComputerName(), "desktopcomputer", svgDevices).Chosen() {
		a.deviceSel = "self"
		a.page = navDevices
		a.leaveStreamIfOpen()
	}
	m.Separator()
	if item(m.Item(tr("设置")), tr("设置"), "gearshape", svgGear).Shortcut(ui.Cmd, ui.KeyComma).Chosen() {
		a.prefsSub = ""
		a.OpenPreferences()
	}
	item(m.Submenu(tr("语言"), func(m *ui.Menu) {
		for _, tag := range languageChoices {
			if m.Item(languageChoiceLabel(tag)).Radio(tag == chosenLanguage()).Chosen() {
				chooseLanguage(tag)
			}
		}
	}), tr("语言"), "globe", svgNetwork)
	if updatesOn.Load() && mygo.Updater.Enabled() {
		it := item(m.Item(tr("检查更新…")), tr("检查更新…"), "arrow.triangle.2.circlepath", svgRefresh)
		if v, _ := updateStatus(); v != "" {
			it.Trailing(v)
		}
		if it.Chosen() {
			updater.CheckForUpdates()
		}
	}
	if a.signedIn() {
		m.Separator()
		if item(m.Item(tr("退出登录")), tr("退出登录"), "rectangle.portrait.and.arrow.right", svgArrowRight).Chosen() {
			a.askSignOut()
		}
	}
}

// computerCapsule is the connected computer in a toolbar while the sidebar is hidden: a dot for how
// it is, its name, and the same switcher menu.
func (a *App) computerCapsule(c *ui.Context) {
	t := c.Theme()
	name, dot := tr("选择电脑"), t.TextMuted
	switch {
	case a.conn != nil && a.reconnecting:
		name, dot = a.hostDisplayName(), t.Warning
	case a.conn != nil:
		name, dot = a.hostDisplayName(), t.Success
	}
	b := ui.ButtonBase(c.Key("top-computer")).Height(28).Padding(0, 10).Radius(14).Gap(7).Shrink(0).
		AlignItems(ui.Center).Label(tr("切换电脑，当前 ") + name).Tooltip(a.connectedRoute()).FocusRing(false)
	bg := t.Text.Alpha(0.09)
	if b.Hovered() {
		bg = t.Text.Alpha(0.13)
	}
	b.Background(bg).Border(0.5, t.Text.Alpha(0.1))
	b.Children(func() {
		ui.Box(c).Size(7, 7).Radius(3.5).Background(dot)
		ui.Text(c, name).FontSize(12.5).FontWeight(500).SingleLine()
		sf(c, "chevron.down", svgChevronDown, 9).Color(t.TextMuted)
	})
	b.PopoverMenuButton(func(m *ui.Menu) { a.buildComputerSwitchMenu(m) }, ui.PopoverMenuButtonOptions{
		At: ui.AnchorBottomStart, Self: ui.AnchorTopStart,
		Panel: func(p ui.Element) { p.Width(280).Radius(12) },
		Item:  func(it ui.Element) { it.Radius(7) },
	})
}
