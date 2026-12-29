package uiapp

import (
	"fmt"
	"net/url"
	"runtime"
	"sort"
	"strings"
	"time"

	"anyremote/internal/devname"
	"anyremote/internal/protocol"
	"anyremote/internal/tailnet"

	"github.com/egoist/mygo/ui"
)

// MARK: - Desktop layout
//
// The sidebar is drawn in mac_sidebar.go. The main area has the page's name on the left of its bar
// and what can be done to it on the right.

// onAllDevices is whether the main area shows 全部设备: chosen, or no computer is open.
func (a *App) onAllDevices() bool {
	if a.page == navDevices {
		return true
	}
	return a.onComputerPage() && a.conn == nil && !a.reconnecting && !a.connecting
}

// computerBadge is a computer's small tile: a white symbol on blue, gray while it can't be reached.
func computerBadge(c *ui.Context, server, reachable bool, size float32) {
	t := c.Theme()
	bg := macAccent(t)
	if !reachable {
		bg = t.Text.Alpha(0.28)
	}
	sym, ic := "laptopcomputer", svgLaptop
	if server {
		sym, ic = "terminal", svgTerminal
	}
	ui.Box(c).Size(size, size).Radius(size * 0.26).Shrink(0).Center().Background(bg).Children(func() {
		sf(c, sym, ic, size*0.6).Color(ui.RGB(255, 255, 255))
	})
}

// computerStatus says how a computer is now, and in what color.
func (a *App) computerStatus(c *ui.Context, sc sideComputer, reachable bool) (string, ui.Color) {
	t := c.Theme()
	failed := a.failureAt(sc.ep)
	switch {
	case a.connecting && sc.ep != "" && a.desiredEndpoint == sc.ep:
		return tr("正在连接…"), t.TextMuted
	case a.sideConnected(sc):
		return tr("已连接"), t.Success
	case failed != "":
		return failed, t.Danger
	case !reachable:
		return tr("离线"), t.TextMuted
	case sc.via == "":
		return tr("在线"), t.TextMuted
	}
	return tr("在线 · ") + sc.via, t.TextMuted
}

// openComputer connects to a computer, or shows it when it is the connected one.
func (a *App) openComputer(sc sideComputer, reachable bool) {
	a.deviceSel = pcKey(sc)
	switch {
	case a.sideConnected(sc):
		if !a.onComputerPage() {
			a.page = navDevices
		}
		a.leaveStreamIfOpen()
	case reachable && !(a.connecting && a.desiredEndpoint == sc.ep):
		a.selectedHostID = sc.ep
		a.endpointInput = sc.ep
		a.wantStayOnDevice = a.page != navTerminals
		if len(sc.eps) > 1 {
			a.connectToEndpoints(sc.eps)
		} else {
			a.connectToEndpoint(sc.ep)
		}
		if a.page != navTerminals {
			a.page = navDevices
		}
		a.leaveStreamIfOpen()
	}
}

// renderMacSubpageNav draws a compact back button and quick subpage switcher on connected subpages
// (窗口 / 终端 / 聊天 / 端口转发) now that the sidebar focuses purely on devices and active sessions.
func (a *App) renderMacSubpageNav(c *ui.Context) {
	t := c.Theme()
	back := ui.ButtonBase(c.Key("top-back-dev")).Height(28).Padding(0, 9, 0, 7).Radius(7).Gap(4).Shrink(0).
		AlignItems(ui.Center).Label(tr("返回我的设备")).Tooltip(tr("返回我的设备")).FocusRing(false)
	if back.Hovered() {
		back.Background(t.Text.Alpha(0.07))
	}
	back.Children(func() {
		sf(c, "chevron.left", svgBack, 13).Color(t.Text.Alpha(0.85))
		ui.Text(c, a.hostDisplayName()).FontSize(12.5).FontWeight(500).TextColor(t.Text.Alpha(0.85)).SingleLine()
	})
	if back.Clicked() {
		if a.conn != nil && a.snapshot.Host.HostID != "" {
			a.deviceSel = "pc:" + a.snapshot.Host.HostID
		}
		a.page = navDevices
		return
	}
	ui.Box(c).Width(0.5).Height(16).Shrink(0).Background(t.Text.Alpha(0.12))
	a.renderComputerTabs(c, "top-sub", true, func(pg navPage) { a.page = pg })
}

// renderComputerTabs is a computer's pages, 概览 / 窗口 / 终端 / 文件 / 端口转发, in one switcher:
// atop each of them, and atop the computer's own overview page. 聊天/剪贴板 lives in the collapsible
// right drawer instead of duplicating as a tab.
func (a *App) renderComputerTabs(c *ui.Context, key string, live bool, open func(navPage)) {
	t := c.Theme()
	type tab struct {
		pg    navPage
		label string
	}
	tabs := []tab{
		{navDevices, tr("概览")},
		{navWindows, tr("窗口")},
		{navTerminals, tr("终端")},
		{navFiles, tr("文件")},
		{navPorts, tr("端口转发")},
	}
	ui.Row(c.Key(key)).Height(28).Padding(2).Radius(8).Gap(2).Shrink(0).AlignItems(ui.Center).Background(t.Text.Alpha(0.055)).Children(func() {
		for _, tb := range tabs {
			active := a.page == tb.pg
			b := ui.ButtonBase(c.Key(fmt.Sprintf("%s-%d", key, tb.pg))).Height(24).Padding(0, 10).Radius(6).Gap(5).Center().
				Label(tb.label).Selected(active).FocusRing(false)
			if active {
				bg := ui.RGB(255, 255, 255)
				if t.Dark {
					bg = ui.RGBA(255, 255, 255, 0.14)
				}
				b.Background(bg)
			} else if b.Hovered() {
				b.Background(t.Text.Alpha(0.05))
			}
			b.Children(func() {
				weight := 400
				col := t.TextMuted
				if active {
					weight = 600
					col = t.Text
				}
				ui.Text(c, tb.label).FontSize(12).FontWeight(weight).TextColor(col).SingleLine()
				switch {
				case live && tb.pg == navTerminals && len(a.snapshot.Sessions) > 0:
					ui.Text(c, fmt.Sprint(len(a.snapshot.Sessions))).FontSize(11).FontFeatures("tnum").TextColor(t.TextMuted).SingleLine()
				case live && tb.pg == navPorts && a.forwardCount() > 0:
					ui.Text(c, fmt.Sprint(a.forwardCount())).FontSize(11).FontFeatures("tnum").TextColor(t.TextMuted).SingleLine()
				}
			})
			if b.Clicked() {
				open(tb.pg)
			}
		}
	})
}

// renderMacTopBar is the strip level with the traffic lights: the page's name, with the computer and
// how it is reached under it on a computer's page; the page's actions on the right. With the sidebar
// hidden, the computer capsule switches computers from here.
func (a *App) renderMacTopBar(c *ui.Context, rightInset float32) {
	t := c.Theme()
	onComputer := a.onComputerPage()
	connected := a.conn != nil && onComputer
	// On the redesigned device dashboard (navDevices) with the sidebar visible, the dashboard draws
	// its own spacious header with chips and actions, which drags the window too; leave only a slim
	// strip at the top, taller on the pages without that header.
	if a.page == navDevices && !a.sideHidden {
		h := float32(14)
		if a.showingAllDevices() || a.chosenDevice().kind != devPC {
			h = 38
		}
		ui.Box(c).FillWidth().Height(h).Shrink(0).DragWindow()
		return
	}
	ui.Box(c).FillWidth().Height(desktopBarH).Shrink(0).DragWindow().Children(func() {
		ui.Row(c).FillWidth().FillHeight().Padding(0, rightInset+12, 0, 20).Gap(10).AlignItems(ui.Center).Children(func() {
			if a.sideHidden {
				a.renderHiddenSideControls(c)
			}
			title := func(s, sub string) {
				ui.Column(c).Shrink(1).MinWidth(0).Gap(1).Children(func() {
					ui.Text(c, s).FontSize(15).FontWeight(600).SingleLine()
					if sub != "" {
						ui.Text(c, sub).FontSize(11).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine()
					}
				})
			}
			pageName := map[navPage]string{navWindows: tr("窗口"), navTerminals: tr("终端"), navChat: tr("聊天"), navFiles: tr("文件"), navPorts: tr("端口转发")}
			who := a.hostDisplayName() + " · "
			if a.sideHidden {
				who = ""
			}
			switch {
			case connected:
				a.renderMacSubpageNav(c)
			case a.reconnecting && onComputer:
				title(pageName[a.page], who+tr("正在重新连接…"))
			case a.page == navSSH:
				a.renderSSHTopBar(c)
			case a.page == navSSHCreds:
				title(tr("凭证"), "")
			case onComputer && a.connecting:
				title(a.connectingName(), tr("正在连接…"))
			case a.page == navPreferences:
				// The page heads itself, in line with its content.
			case a.page == navAccount:
				title(tr("账号"), "")
			default:
				d := a.chosenDevice()
				if d.kind == devSelf && !a.sideHidden {
					// This Mac's own hero page already shows its name and status centered.
				} else {
					sub, _ := a.deviceStatus(c, d)
					title(d.name, sub)
				}
			}
			ui.Spacer(c)
			switch {
			case connected && a.page == navWindows:
				ui.SearchField(c.Key("top-search"), &a.searchQuery).Placeholder(tr("搜索窗口")).Width(200).Height(28).Shrink(1)
				toolbarGroup(c, func() {
					if toolbarGroupButton(c, "top-send", "square.and.arrow.up", svgUpload, tr("发送文件到电脑")).Clicked() {
						a.pickAndSendFiles()
					}
					if toolbarGroupButton(c, "top-ref", "arrow.clockwise", svgRefresh, tr("刷新")+" "+keyLabel("R")).Clicked() {
						_ = a.conn.RefreshState()
					}
				})
			case connected && a.page == navTerminals:
				ui.PopoverMenuButton(c.Key("top-newterm"), tr("新建终端"), func(m *ui.Menu) {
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
			case connected && a.page == navChat:
				a.renderChatToolbar(c)
			case connected && a.page == navFiles:
				a.renderFilesToolbar(c)
			}
		})
	})
}

// toolbarGroup is a run of toolbar buttons on one soft capsule, as macOS groups related actions.
func toolbarGroup(c *ui.Context, buttons func()) {
	t := c.Theme()
	ui.Row(c).Height(28).Radius(8).Shrink(0).Clip().Background(t.Text.Alpha(0.07)).Children(buttons)
}

// toolbarGroupButton is one button of a toolbarGroup.
func toolbarGroupButton(c *ui.Context, key, symbol string, fallback *ui.SVG, tip string) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).Size(36, 28).Shrink(0).Center().Label(tip).Tooltip(tip).FocusRing(false)
	if b.Hovered() {
		b.Background(t.Text.Alpha(0.06))
	}
	b.Children(func() { sf(c, symbol, fallback, 15).Color(t.Text.Alpha(0.8)) })
	return b
}

// statusPill is a small dark capsule with a colored dot: 已连接, 在线.
func statusPill(c *ui.Context, text string, dot ui.Color) {
	t := c.Theme()
	bg, fg := ui.Hex("#1d1d1f"), ui.RGB(255, 255, 255)
	if t.Dark {
		bg, fg = ui.RGBA(255, 255, 255, 0.12), t.Text
	}
	ui.Row(c).Height(22).Padding(0, 9, 0, 8).Gap(5).Radius(11).Shrink(0).AlignItems(ui.Center).Background(bg).Children(func() {
		ui.Box(c).Size(6, 6).Radius(3).Background(dot)
		ui.Text(c, text).FontSize(11.5).FontWeight(600).TextColor(fg).SingleLine()
	})
}

// macPage is a page's scrolling column, centered and as wide as a page reads well.
func macPage(c *ui.Context, body func()) {
	side, bottom := float32(28), float32(32)
	if !macStyle { // the phone layout: a phone's margins, clear of the tab bar
		side, bottom = 16, tabBarHeight+32
	}
	ui.Scroll(c).Grow(1).Basis(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(12, side, bottom, side).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(640).Gap(22).Children(body)
		})
	})
}

// foldHeader is a page section's heading, "∨ 电脑 5", that folds the section away.
func (a *App) foldHeader(c *ui.Context, key, title string, n int, trailing func()) bool {
	t := c.Theme()
	folded := a.sideFolded[key]
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		b := ui.ButtonBase(c.Key("fold-"+key)).Padding(2, 2).Gap(6).AlignItems(ui.Center).Label(title).FocusRing(false)
		b.Children(func() {
			chev, ic := "chevron.down", svgChevronDown
			if folded {
				chev, ic = "chevron.right", svgChevronRight
			}
			sf(c, chev, ic, 10).Color(t.TextMuted)
			ui.Text(c, title).FontSize(13).FontWeight(600)
			ui.Text(c, fmt.Sprint(n)).FontSize(12.5).TextColor(t.TextMuted)
		})
		if b.Clicked() {
			a.toggleFold(key)
		}
		ui.Spacer(c)
		if trailing != nil {
			trailing()
		}
	})
	return !folded
}

// renderMacAllDevices is 我的设备: the device chosen in the sidebar, large (mac_devices.go).
func (a *App) renderMacAllDevices(c *ui.Context) {
	a.renderMacDeviceDetail(c)
}

// selfStatus is this computer's line in 我的设备.
func (a *App) selfStatus(c *ui.Context) (string, ui.Color) {
	t := c.Theme()
	switch {
	case a.localHost == nil && a.localHostErr != "":
		return a.localHostErr, t.Danger
	case a.localHost == nil:
		return tr("正在启动…"), t.TextMuted
	case len(a.hostPermsMissing()) > 0:
		return tr("需要授权，其他设备才能看到和操作这台电脑"), t.Danger
	case !a.signedIn() && !a.tailnetSignedIn():
		return tr("登录同一 AnyRemote 账号或同一 Tailscale 账号的设备，不用配对就能互相连接。"), t.TextMuted
	}
	if n := len(a.localHost.ActiveClients()); n > 0 {
		return fmt.Sprintf(tr("%d 台设备正在连接"), n), t.Success
	}
	return tr("其他设备可以连接"), t.Success
}

// myPhone is a phone in 我的设备: paired with this computer, or connected here.
type myPhone struct {
	id, name, status string
	on               bool
	paired           bool // remembered by this computer's host: it can be forgotten
}

func (p myPhone) col(t *ui.Theme) ui.Color {
	if p.on {
		return t.Success
	}
	return t.TextMuted
}

// myPhones are the devices paired with this computer, then the others connected here; connected first.
func (a *App) myPhones() []myPhone {
	active := map[string]bool{}
	if a.localHost != nil {
		for _, cl := range a.localHost.ActiveClients() {
			active[cl.DeviceID] = true
		}
	}
	// One row a device: the computers listed above aren't again here (a Mac connected to this one as
	// a client), and one name is one row (a phone set up again after a reinstall has a new ID).
	norm := func(n string) string { return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(n), ".local")) }
	seen, seenName := map[string]bool{}, map[string]bool{norm(hostDisplayName()): true}
	for _, sc := range a.sidebarComputers() {
		seen[sc.id] = true
		seenName[norm(sc.name)] = true
	}
	for _, d := range a.accountDevices() {
		if d.IsSelf || d.isComputer() {
			seen[d.DeviceID] = true
			if d.DeviceName != "" {
				seenName[norm(d.DeviceName)] = true
			}
		}
	}
	var out []myPhone
	add := func(id, name, idle string, paired bool) {
		if seen[id] || (name != "" && seenName[norm(name)]) {
			return
		}
		seen[id] = true
		if name != "" {
			seenName[norm(name)] = true
		}
		if name == "" {
			name = tr("未命名设备")
		}
		p := myPhone{id: id, name: name, status: idle, paired: paired}
		if active[id] {
			p.status, p.on = tr("正在控制这台电脑"), true
		}
		out = append(out, p)
	}
	for _, d := range a.accountDevices() {
		if !d.IsSelf && !d.isComputer() {
			sub := tr("手机")
			if ago := offlineAgoText(d.LastSeen); ago != "" {
				sub += " · " + ago
			}
			add(d.DeviceID, firstNonEmpty(d.DeviceName, tr("手机")), sub, false)
		}
	}
	if st := tailnet.Current(); len(st.Peers) > 0 {
		for _, p := range st.Peers {
			osLow := strings.ToLower(strings.TrimSpace(p.OS))
			if osLow != "ios" && osLow != "ipados" && osLow != "android" && !isPhoneName(p.Name) {
				continue
			}
			id := "ts:" + p.Name
			if len(p.IPs) > 0 {
				id = "ts:" + p.IPs[0]
			}
			sub := tr("离线") + " · Tailscale"
			if p.Online {
				sub = tr("在线") + " · Tailscale"
			}
			add(id, p.Name, sub, false)
			if p.Online && len(out) > 0 && out[len(out)-1].id == id {
				out[len(out)-1].on = true
			}
		}
	}
	if a.localHost != nil {
		for _, p := range a.localHost.TrustedPeers() {
			add(p.DeviceID, p.DeviceName, tr("已配对"), true)
		}
		for _, cl := range a.localHost.ActiveClients() {
			add(cl.DeviceID, cl.DeviceName, "", false)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].on && !out[j].on })
	return out
}

// hostDisplayName is this computer's name as others see it.
func hostDisplayName() string {
	if n := devname.Get(); n != "" {
		return n
	}
	if runtime.GOOS == "darwin" {
		return tr("这台 Mac")
	}
	return tr("这台电脑")
}

// connectQuiet is how long a connection may take before the page says it is connecting: most are
// quicker, and a wait page flashed for a moment reads as flicker.
const connectQuiet = 400 * time.Millisecond

// connectingName names the computer being connected to: its name where the app knows it, else the
// address's host.
func (a *App) connectingName() string {
	ep := a.desiredEndpoint
	for _, sc := range a.sidebarComputers() {
		if sc.ep != "" && sc.ep == ep {
			return sc.name
		}
	}
	if u, err := url.Parse(ep); err == nil && u.Host != "" {
		return u.Hostname()
	}
	return ep
}

// renderMacConnecting is the main area while a computer is being connected to: the device list for a
// moment, then the computer's name and a spinner.
func (a *App) renderMacConnecting(c *ui.Context) {
	t := c.Theme()
	if time.Since(a.connectingSince) < connectQuiet {
		// The list stays a moment, its row spinning: a quick connection goes straight to the computer.
		a.renderMacAllDevices(c)
		return
	}
	ui.Column(c).Grow(1).Basis(0).FillWidth().AlignItems(ui.Center).Justify(ui.Center).Padding(0, 40, 64, 40).Gap(10).Children(func() {
		ui.Spinner(c).Size(18, 18)
		ui.Box(c).Height(2)
		ui.Text(c, fmt.Sprintf(tr("正在连接 %s"), a.connectingName())).FontSize(14).FontWeight(500).SingleLine()
		ui.Text(c, tr("第一次连接可能要几秒")).FontSize(12).TextColor(t.TextMuted)
		ui.Box(c).Height(4)
		if macButton(c.Key("conn-cancel"), tr("取消"), false).Clicked() {
			a.disconnectRemote()
			a.page = navDevices
		}
	})
}

// shrunkWindowCount is how many of the computer's windows are still at a phone's size.
func (a *App) shrunkWindowCount() int {
	n := 0
	for _, app := range a.snapshot.Apps {
		for _, w := range app.Windows {
			if w.BundleID == "dev.anyremote.app" || strings.EqualFold(w.AppName, "AnyRemote") {
				continue
			}
			if w.OriginalBounds != nil || (w.Bounds.Width >= 460 && w.Bounds.Width <= 540 && w.Bounds.Height >= 760 && w.Bounds.Height <= 880) {
				n++
			}
		}
	}
	return max(n, a.snapshot.Host.ResizedWindows)
}

// renderMacRestoreBanner is the orange note above the windows when some are still at a phone's
// size from 跟随手机, with the button that puts them back.
func (a *App) renderMacRestoreBanner(c *ui.Context) {
	t := c.Theme()
	orange := ui.Hex("#FF9F0A")
	text := ui.Hex("#B25E00")
	if t.Dark {
		text = ui.Hex("#FFD9A0")
	}
	msg := tr("有窗口还停在手机尺寸，是上次在手机上「跟随手机」留下的。")
	if n := a.shrunkWindowCount(); n > 0 {
		msg = fmt.Sprintf(tr("有 %d 个窗口还停在手机尺寸，是上次在手机上「跟随手机」留下的。"), n)
	}
	ui.Row(c.Key("winhome-restore-all")).FillWidth().Padding(9, 12).Gap(10).Radius(10).AlignItems(ui.Center).
		Background(orange.Alpha(0.12)).Border(1, orange.Alpha(0.25)).Children(func() {
		sf(c, "rectangle.on.rectangle", svgWindow, 15).Color(orange)
		ui.Text(c, msg).FontSize(13).TextColor(text).Grow(1).MinWidth(0)
		b := ui.ButtonBase(c.Key("btn-restore-all-wins")).Height(24).Padding(0, 12).Radius(6).Shrink(0).Center().Label(tr("还原尺寸")).FocusRing(false)
		b.Background(t.Text.Alpha(map[bool]float32{true: 0.16, false: 0.1}[b.Hovered()]))
		b.Children(func() { ui.Text(c, tr("还原尺寸")).FontSize(12) })
		if b.Clicked() {
			a.RestoreAllRemoteWindows()
			c.Toast(tr("已还原全部电脑窗口尺寸"))
		}
	})
}
