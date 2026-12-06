package uiapp

import (
	"fmt"
	"runtime"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/account"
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
//  3. This computer: 共享这台 Mac (phones connecting here), then the account and 设置.

// onComputerPage is whether the main area shows something of the connected computer.
func (a *App) onComputerPage() bool {
	switch a.page {
	case navWindows, navTerminals, navChat, navPorts:
		return true
	}
	return false
}

// connectedRoute says how the connected computer is reached and how far away it is: 附近 · 3 ms.
func (a *App) connectedRoute() string {
	if a.conn == nil {
		return ""
	}
	via := a.relayVia()
	if via != "" {
		via = tr("经 ") + via
	} else {
		online, _ := a.sidebarComputers()
		for _, sc := range online {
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

func (a *App) renderDesktopSidebar(c *ui.Context) {
	bar := c.TitleBar()
	t := c.Theme()
	border, shadow := ui.RGBA(0, 0, 0, 0.06), ui.RGBA(0, 0, 0, 0.10)
	if t.Dark {
		border, shadow = ui.RGBA(255, 255, 255, 0.07), ui.RGBA(0, 0, 0, 0.35)
	}
	ui.Box(c).Width(sidebarWidth).Shrink(0).FillHeight().Padding(sideMargin).Children(func() {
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
			AlignItems(ui.Center).DragWindow().Children(func() {
			ui.Spacer(c)
			if sideToggleButton(c, "side-hide", tr("收起侧栏")).Clicked() {
				a.sideHidden = true
			}
		})
		ui.Box(c).FillWidth().Padding(0, sideInset).Shrink(0).Children(func() {
			a.renderComputerHeader(c)
		})
		ui.Scroll(c).Grow(1).Basis(0).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Padding(14, sideInset, 12, sideInset).Gap(20).Children(func() {
				a.renderSidebarPlaces(c)
				a.renderSidebarAI(c)
			})
		})
		a.renderSidebarLocal(c)
		ui.Box(c).FillWidth().Height(0.5).Shrink(0).Margin(0, sideInset+4).Background(t.Text.Alpha(0.07))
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
		name, sub, dot = a.desiredEndpoint, tr("正在连接…"), t.Warning
		if n := a.pinPromptHost; n != "" {
			name = n
		}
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
	online, _ := a.sidebarComputers()
	return online
}

// registerComputerShortcuts makes ⌃1–⌃9 switch to the computer at that place in the menu. While a
// window is open its keys are its own, so they aren't taken then.
func (a *App) registerComputerShortcuts(c *ui.Context) {
	if a.mode == modeWindowStream {
		return
	}
	keys := []ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9}
	for i, k := range keys {
		i := i
		c.OnShortcut(ui.Ctrl, k, func() {
			if list := a.switchTargets(); i < len(list) {
				a.openComputer(list[i], true)
			}
		})
	}
}

// buildComputerSwitchMenu is the switcher: the computers (the connected one checked, each with how
// it is reached and its ⌃ number), the servers, then managing computers and the connected one.
func (a *App) buildComputerSwitchMenu(m *ui.Menu) {
	online, offline := a.sidebarComputers()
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
	for _, sc := range offline {
		m.Item(sc.name).Trailing(tr("离线")).Disabled(true)
	}
	if hosts := a.sshHosts(); len(hosts) > 0 {
		m.Separator()
		for _, h := range hosts {
			h := h
			if m.Item(h.Label()).Radio(a.page == navSSH && a.sshActive == h.ID).Trailing("SSH").Chosen() {
				a.openSSH(h.ID)
			}
		}
	}
	if len(online)+len(offline) == 0 && len(a.sshHosts()) == 0 {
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
			if a.sidePlace(c, "side-all", "square.grid.2x2", svgGrid, tr("全部设备"), a.onAllDevices() && a.mode != modeWindowStream, nil) {
				a.page = navDevices
			}
			return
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
					col := t.TextMuted
					if st == aiApproval {
						col = t.Warning
					}
					ui.Text(c, st.text()).FontSize(11).TextColor(col).Shrink(0).SingleLine()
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

// renderSidebarLocal is this computer's own row: phones connecting to it.
func (a *App) renderSidebarLocal(c *ui.Context) {
	t := c.Theme()
	state := tr("已关闭")
	if a.localHostOn {
		state = tr("已打开")
	}
	ui.Box(c).FillWidth().Padding(4, sideInset, 6, sideInset).Shrink(0).Children(func() {
		sel := a.page == navHostSharing && a.mode != modeWindowStream
		if a.sidePlace(c, "side-share", "iphone", svgPhone, shareThisLabel(), sel, func() {
			if len(a.hostPermsMissing()) > 0 {
				sf(c, "exclamationmark.triangle.fill", svgShield, 11).Color(t.Danger)
				ui.Text(c, tr("需要授权")).FontSize(11).FontWeight(600).TextColor(t.Danger).SingleLine()
				return
			}
			ui.Text(c, state).FontSize(11).TextColor(t.TextMuted).SingleLine()
		}) {
			a.page = navHostSharing
		}
	})
}

// shareThisLabel names the row that lets phones in.
func shareThisLabel() string {
	if runtime.GOOS == "darwin" {
		return tr("共享这台 Mac")
	}
	return tr("共享这台电脑")
}

// renderSidebarFoot is the account, with its menu, and 设置.
func (a *App) renderSidebarFoot(c *ui.Context) {
	t := c.Theme()
	name, note := tr("未登录"), ""
	switch {
	case a.signedIn() && a.acctStatus.DeviceStatus == account.StatusPending:
		name, note = a.accountName(), tr("等待批准")
	case a.signedIn():
		name = a.accountName()
	}
	if name == "" {
		name = tr("账号")
	}
	ui.Row(c).FillWidth().Padding(6, sideInset, 10, sideInset).Gap(4).Shrink(0).AlignItems(ui.Center).Children(func() {
		b := ui.ButtonBase(c.Key("side-account")).Grow(1).MinWidth(0).Height(34).Padding(0, 8).Radius(8).Gap(9).
			AlignItems(ui.Center).Label(name).Tooltip("AnyRemote v" + shownVersion()).FocusRing(false)
		sideFill(c, b, false)
		b.Children(func() {
			a.accountAvatar(c, 24)
			head := name
			if note != "" {
				head += " · " + note
			}
			ui.Text(c, head).FontSize(13).FontWeight(500).TextColor(t.Text.Alpha(0.9)).SingleLine().Grow(1).MinWidth(0)
		})
		b.PopoverMenuButton(func(m *ui.Menu) {
			ic := sideMenuIcons()
			if m.Item(tr("账号与设备")).Icon(ic.user).Chosen() {
				a.page, a.prefsTab = navPreferences, 1
			}
			if m.Item(tr("网关")).Chosen() {
				a.page = navGateway
				if a.settings.RelayURL != "" && len(a.gatewayHosts) == 0 {
					a.refreshGateway()
				}
			}
			if m.Item(tr("设置")).Icon(ic.gear).Shortcut(ui.Cmd, ui.KeyComma).Chosen() {
				a.page = navPreferences
			}
			m.Separator()
			if a.signedIn() {
				if m.Item(tr("退出登录")).Icon(ic.out).Chosen() {
					a.signOutAccount()
				}
			} else if m.Item(tr("登录…")).Icon(ic.in).Chosen() {
				a.openSignIn()
			}
		}, ui.PopoverMenuButtonOptions{
			At: ui.AnchorTopStart, Self: ui.AnchorBottomStart,
			Panel: func(p ui.Element) { p.Width(sidebarWidth - 2*sideMargin - 2*sideInset).Radius(12) },
			Item:  func(it ui.Element) { it.Radius(7) },
		})
		gear := ui.ButtonBase(c.Key("side-prefs")).Size(30, 30).Radius(8).Shrink(0).Center().Label(tr("设置")).Tooltip(tr("设置") + " ⌘,").FocusRing(false)
		sideFill(c, gear, a.page == navPreferences)
		gear.Children(func() { sf(c, "gearshape", svgGear, 15).Color(t.Text.Alpha(0.6)) })
		if gear.Clicked() {
			a.page = navPreferences
		}
	})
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
