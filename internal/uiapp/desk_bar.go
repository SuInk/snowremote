package uiapp

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
)

// MARK: - A page's bar
//
// Every page of a computer has the same bar: the computer and how it is on the left, its pages in the
// middle, always in the same place, and what the page can do as icons on the right. 全部设备 has the
// same bar with its name. Search is an icon that opens into a field where it stands; 排序 is the
// icon beside it.

const (
	pageBarH    = 60
	barTabsMinW = 760 // narrower, the tabs go under the name
)

// deskPageState lives on App.
type deskPageState struct {
	searchOpen   map[string]bool // by the search icon's key
	devicesQuery string
	chatQuery    string
	filesQuery   string

	clearRecordsAsk clearAsk
	wakeWant        wakeWish
	awayTerm        string // the saved terminal shown of a computer that is away
	awayScrollOf    string
	awayScroll      ui.ScrollState
}

// barIcon is an icon in a page's bar.
func barIcon(c *ui.Context, key, sym string, ic *ui.SVG, label string, on bool) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).Size(30, 30).Radius(8).Shrink(0).Center().Label(label).Tooltip(label).FocusRing(false)
	switch {
	case on:
		b.Background(t.Text.Alpha(0.14))
	case b.Hovered():
		b.Background(t.Text.Alpha(0.07))
	}
	b.Children(func() { sf(c, sym, ic, 15).Color(t.Text.Alpha(0.85)) })
	return b
}

// barSearch is the magnifier, or the field it opened into; closing it empties it.
func (a *App) barSearch(c *ui.Context, key string, q *string, label string) {
	if a.searchOpen == nil {
		a.searchOpen = map[string]bool{}
	}
	if !a.searchOpen[key] && *q == "" {
		if barIcon(c, key, "magnifyingglass", svgSearch, label, false).Clicked() {
			a.searchOpen[key] = true
		}
		return
	}
	in := ui.SearchField(c.Key(key+"-field"), q).Placeholder(label).Label(label).Width(200).Height(30).Shrink(1).MinWidth(90)
	in.AutoFocus()
	in.OnShortcut(0, ui.KeyEscape, func() {
		*q = ""
		a.searchOpen[key] = false
	})
	if barIcon(c, key+"-close", "xmark", svgClose, tr("关闭搜索"), false).Clicked() {
		*q = ""
		a.searchOpen[key] = false
	}
}

func queryOf(q string) string { return strings.ToLower(strings.TrimSpace(q)) }

type sortChoice struct{ id, label string }

// pageSort is how a page's list is ordered: as chosen, else its first choice.
func (a *App) pageSort(page string, choices []sortChoice) string {
	for _, ch := range choices {
		if ch.id == a.settings.PageSort[page] {
			return ch.id
		}
	}
	return choices[0].id
}

// barSort is 排序: the choices, the one in use ticked, and what else the page puts there.
func (a *App) barSort(c *ui.Context, page string, choices []sortChoice, more func(m *ui.Menu)) {
	cur := a.pageSort(page, choices)
	barMenu(barIcon(c, page+"-sort", "arrow.up.arrow.down", svgSort, tr("排序"), false), 200, func(m *ui.Menu) {
		for _, ch := range choices {
			if m.Item(ch.label).Checked(ch.id == cur).Chosen() {
				if a.settings.PageSort == nil {
					a.settings.PageSort = map[string]string{}
				}
				a.settings.PageSort[page] = ch.id
				a.saveSettings()
			}
		}
		if more != nil {
			m.Separator()
			more(m)
		}
	})
}

// barMenu opens a menu under a button at the bar's right.
func barMenu(b ui.Element, w float32, build func(m *ui.Menu)) {
	b.PopoverMenuButton(build, ui.PopoverMenuButtonOptions{
		At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd,
		Panel: func(p ui.Element) { p.MinWidth(w).Radius(10) },
		Item:  func(it ui.Element) { it.Radius(6) },
	})
}

// pageDevice is the computer the main area is about: the connected one on its pages, else the chosen.
func (a *App) pageDevice() sideDevice {
	if d, ok := a.awayDevice(); ok {
		return d
	}
	if a.conn != nil && a.onComputerPage() {
		for _, sc := range a.sidebarComputers() {
			if a.sideConnected(sc) {
				return sideDevice{key: pcKey(sc), kind: devPC, name: a.hostDisplayName(), pc: sc}
			}
		}
		sc := sideComputer{id: a.snapshot.Host.HostID, name: a.hostDisplayName(), ep: a.conn.Endpoint()}
		return sideDevice{key: pcKey(sc), kind: devPC, name: sc.name, pc: sc}
	}
	return a.chosenDevice()
}

// barPage is the page the bar's tabs show as chosen.
func (a *App) barPage(d sideDevice) navPage {
	switch {
	case a.page == navDevices:
		return navDevices
	case d.kind == devOffline, a.conn != nil, a.reconnecting, a.connecting:
		return a.page
	}
	return navDevices // its home shows while it isn't connected
}

// computerLine is the line under the computer's name, and its dot.
func (a *App) computerLine(c *ui.Context, d sideDevice) (string, ui.Color) {
	t := c.Theme()
	if d.kind == devPhone {
		return a.deviceRowMeta(c, d)
	}
	if d.kind == devOffline {
		if ago := offlineAgoText(d.offline.LastSeen); ago != "" {
			return fmt.Sprintf(tr("%s在线"), ago), t.TextMuted
		}
		return tr("离线"), t.TextMuted
	}
	connected := a.sideConnected(d.pc) && a.conn != nil
	switch {
	case a.reconnecting && (connected || a.desiredEndpoint == d.pc.ep):
		return tr("正在重新连接…"), t.Warning
	case a.connecting && a.desiredEndpoint == d.pc.ep:
		return tr("正在连接…"), t.Warning
	case connected:
		line, col := tr("已连接"), t.Success
		if a.isDeviceLocked(d) {
			line, col = line+" · "+tr("已锁屏"), t.Warning
		}
		line += " · " + a.computerRouteSummary(d, true)
		if a.rttMs > 0 {
			line += fmt.Sprintf(" · %d ms", a.rttMs)
		} else if len(a.rttHistory) > 0 {
			line += " · < 1 ms"
		}
		return line, col
	case a.isDeviceLocked(d):
		return tr("在线 · ") + tr("已锁屏"), t.Warning
	case d.pc.via != "":
		return tr("在线 · ") + d.pc.via, t.Success
	}
	return tr("在线"), t.Success
}

// renderPageBar is the frame of a bar: left and right share what the middle leaves.
func (a *App) renderPageBar(c *ui.Context, rightInset float32, left, middle, right func()) {
	t := c.Theme()
	bar := ui.Column(c.Key("page-bar")).FillWidth().Shrink(0).DragWindow()
	mainW, _ := c.Size()
	if !a.sideHidden {
		mainW -= a.sideWidth(mainW)
	}
	below := middle != nil && mainW-rightInset < barTabsMinW
	bar.Children(func() {
		ui.Row(c).FillWidth().Height(pageBarH).Padding(0, rightInset+20, 0, 20).Gap(16).AlignItems(ui.Center).Children(func() {
			if a.sideHidden {
				a.renderSideShowButton(c)
			}
			ui.Row(c).Grow(1).Basis(0).MinWidth(0).Children(left)
			if middle != nil && !below {
				ui.Box(c).Shrink(0).Children(middle)
			}
			end := ui.Row(c).Gap(4).AlignItems(ui.Center).Justify(ui.End)
			if below {
				end.Shrink(0)
			} else {
				end.Grow(1).Basis(0).MinWidth(0)
			}
			end.Children(right)
		})
		if below {
			ui.Row(c).FillWidth().Padding(0, 20, 10, 20).Children(middle)
		}
		if a.page != navTerminals && a.page != navDevices || a.showingAllDevices() { // a computer's 主页 and 终端 are one with their bar
			ui.Box(c).FillWidth().Height(0.5).Background(t.Text.Alpha(0.1))
		}
	})
}

// renderComputerBar is the bar of a computer's pages, and of a phone's one.
func (a *App) renderComputerBar(c *ui.Context, d sideDevice, rightInset float32) {
	t := c.Theme()
	cur := a.barPage(d)
	tabs := func() { a.renderComputerTabs(c, d, cur) }
	if d.kind == devPhone {
		tabs = nil
	}
	leftTitle := func() {
		line, dot := a.computerLine(c, d)
		lines := func() {
			ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, d.name).FontSize(15).FontWeight(600).SingleLine().Shrink(1).MinWidth(0)
				if a.sideHidden {
					sf(c, "chevron.down", svgChevronDown, 9).Color(t.TextMuted)
				}
			})
			state := ui.Row(c.Key("bar-state")).AlignSelf(ui.Start).Gap(5).AlignItems(ui.Center)
			if tip := a.connectionDetail(d); tip != "" {
				state.Tooltip(tip)
			}
			state.Children(func() {
				statusDotSmall(c, dot)
				ui.Text(c, line).FontSize(12).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine().Shrink(1).MinWidth(0)
			})
		}
		if a.sideHidden { // the computer's name is where another is chosen: the list is out of sight
			title := ui.ButtonBase(c.Key("bar-computer")).Shrink(1).MinWidth(0).Padding(5, 9).Margin(0, 0, 0, -9).Radius(9).
				Label(tr("切换电脑，当前 ") + d.name).FocusRing(false).TextColor(t.Text)
			if title.Hovered() {
				title.Background(t.Text.Alpha(0.07))
			}
			title.Children(func() { ui.Column(c).MinWidth(0).Gap(2).Children(lines) })
			title.PopoverMenuButton(a.buildComputerSwitchMenu, computerMenuOptions())
			return
		}
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(lines)
	}

	// When the right side pane is open on 主页, split the top bar into two columns aligned exactly
	// with the left preview column and the right side pane below (Antigravity layout).
	if cur == navDevices && d.kind != devPhone {
		if sideW := a.homeSideWidth(c, d); sideW > 0 {
			connected := d.kind == devPC && a.conn != nil && a.sideConnected(d.pc)
			mainW := a.mainWidth(c)
			leftW := mainW - 2*homePad - homeGap - sideW - rightInset
			below := tabs != nil && leftW < 580
			bar := ui.Column(c.Key("page-bar")).FillWidth().Shrink(0).DragWindow()
			bar.Children(func() {
				ui.Row(c).FillWidth().Height(pageBarH).Padding(0, rightInset+homePad, 0, homePad).Gap(homeGap).AlignItems(ui.Center).Children(func() {
					// Left column header (aligned with desktop preview)
					ui.Row(c).Grow(1).Basis(0).MinWidth(0).Gap(12).AlignItems(ui.Center).Children(func() {
						if a.sideHidden {
							a.renderSideShowButton(c)
						}
						ui.Row(c).Grow(1).Basis(0).MinWidth(0).Children(leftTitle)
						if tabs != nil && !below {
							ui.Box(c).Shrink(0).Children(tabs)
						}
						ui.Row(c).Gap(4).AlignItems(ui.Center).Justify(ui.End).Shrink(0).Children(func() {
							a.renderHomeLeftActions(c, d, connected)
						})
					})
					// Right column header (exact width == sideW, aligned with right side pane below!)
					a.renderTopSideHeader(c, d, connected, sideW)
				})
				if below {
					ui.Row(c).FillWidth().Padding(0, homePad, 10, homePad).Children(tabs)
				}
			})
			return
		}
	}

	a.renderPageBar(c, rightInset, leftTitle, tabs, func() { a.renderBarActions(c, d, cur) })
}

// renderHomeLeftActions renders Power / Disconnect / Wake / More at the right edge of the left
// column header when the split top bar is active on 主页.
func (a *App) renderHomeLeftActions(c *ui.Context, d sideDevice, connected bool) {
	offline := d.kind == devOffline
	switch {
	case offline:
		a.renderWakeButton(c, d)
		a.deviceMenuButton(c, d, "bar-more")
	case connected:
		if a.hasPowerMenu() {
			b := barButton(c, "dev-hdr-power", "power", svgPower, tr("电源"), "")
			barMenu(b, 176, func(m *ui.Menu) { a.buildPowerMenu(c, m) })
		}
		ui.Box(c).Width(2)
		if barButton(c, "dev-hdr-disc", "", nil, tr("断开"), "danger").Clicked() {
			a.disconnectRemote()
			a.deviceSel, a.page = d.key, navDevices
		}
	case d.kind == devPC && a.connecting && a.desiredEndpoint == d.pc.ep:
		if barButton(c, "dev-hdr-disc", "", nil, tr("断开"), "danger").Clicked() {
			a.disconnectRemote()
			a.deviceSel, a.page = d.key, navDevices
		}
	case d.kind == devPC:
		if barButton(c, "dev-hdr-conn", "", nil, tr("连接"), "blue").Clicked() {
			a.openDevicePage(d, navDevices)
		}
		a.deviceMenuButton(c, d, "bar-more")
	}
}

func statusDotSmall(c *ui.Context, col ui.Color) {
	ui.Box(c).Size(6, 6).Radius(3).Shrink(0).Background(col)
}

// openTab goes to a page of the computer: at once while connected or away, else connecting first.
func (a *App) openTab(d sideDevice, pg navPage) {
	switch {
	case pg == navDevices:
		a.deviceSel, a.page = d.key, navDevices
		a.leaveStreamIfOpen()
	case d.kind == devOffline:
		a.deviceSel, a.page = d.key, pg
	case a.connecting && a.desiredEndpoint == d.pc.ep:
		a.page = pg // it opens once connected
	default:
		a.openDevicePage(d, pg)
	}
}

// renderComputerTabs is a computer's pages in one switcher. The dot is for messages not seen yet; its
// room is kept, so nothing moves when one arrives.
func (a *App) renderComputerTabs(c *ui.Context, d sideDevice, cur navPage) {
	t := c.Theme()
	type tab struct {
		pg    navPage
		label string
	}
	tabs := []tab{
		{navDevices, tr("主页")}, {navWindows, tr("窗口")}, {navTerminals, tr("终端")},
		{navChat, tr("会话")}, {navFiles, tr("文件")}, {navPorts, tr("端口转发")},
	}
	if d.kind == devPC && d.pc.server {
		tabs = slices.DeleteFunc(tabs, func(tb tab) bool { return tb.pg == navWindows })
	}
	live := d.kind == devPC && a.conn != nil && a.sideConnected(d.pc)
	ui.Row(c.Key("pc-tabs")).Height(32).Padding(3).Radius(10).Gap(2).Shrink(0).AlignItems(ui.Center).Background(t.Text.Alpha(0.065)).Children(func() {
		for _, tb := range tabs {
			active := cur == tb.pg
			b := ui.ButtonBase(c.Key(fmt.Sprintf("pc-tab-%d", tb.pg))).Height(26).Padding(0, 11).Radius(7).Gap(5).Center().
				Label(tb.label).Selected(active).FocusRing(false)
			if active {
				bg := ui.RGB(255, 255, 255)
				if t.Dark {
					bg = ui.RGBA(255, 255, 255, 0.2)
				}
				b.Background(bg)
			} else if b.Hovered() {
				b.Background(t.Text.Alpha(0.05))
			}
			b.Children(func() {
				weight, col := 400, t.Text.Alpha(0.75)
				if active {
					weight, col = 600, t.Text
				}
				ui.Text(c, tb.label).FontSize(12.5).FontWeight(weight).TextColor(col).SingleLine()
				if tb.pg == navChat && live && !active && a.chatUnread > 0 { // over the corner: the tabs keep their places
					ui.Box(c).Absolute().Right(4).Top(4).Size(6, 6).Radius(3).Background(t.Danger)
				}
			})
			if b.Clicked() && !active {
				a.openTab(d, tb.pg)
			}
		}
	})
}

func fileSorts() []sortChoice {
	return []sortChoice{{"name", tr("名称")}, {"time", tr("最近改过的在前")}, {"size", tr("大的在前")}}
}

func windowSorts() []sortChoice {
	return []sortChoice{{"app", tr("按应用")}, {"title", tr("按窗口标题")}}
}

func portSorts() []sortChoice {
	return []sortChoice{{"remote", tr("电脑上的端口")}, {"local", tr("本机端口")}, {"busy", tr("有连接的在前")}}
}

// renderBarActions is what the page can do.
func (a *App) renderBarActions(c *ui.Context, d sideDevice, cur navPage) {
	connected := d.kind == devPC && a.conn != nil && a.sideConnected(d.pc)
	offline := d.kind == devOffline
	if d.kind == devPhone {
		a.barSearch(c, "chat-search", &a.chatQuery, tr("搜索会话记录"))
		a.deviceMenuButton(c, d, "bar-more")
		return
	}
	if connected || offline {
		switch cur {
		case navWindows:
			a.barSearch(c, "top-search", &a.searchQuery, tr("搜索窗口"))
			a.barSort(c, "windows", windowSorts(), func(m *ui.Menu) {
				if comps := a.homeComputers(); len(comps) > 0 {
					m.Submenu(tr("首页显示的应用"), func(m *ui.Menu) { a.buildHomeAppsMenu(m, comps) })
				}
			})
			if connected && barIcon(c, "top-ref", "arrow.clockwise", svgRefresh, tr("刷新"), false).Clicked() {
				_ = a.conn.RefreshState()
			}
		case navChat:
			a.barSearch(c, "chat-search", &a.chatQuery, tr("搜索会话记录"))
			if connected {
				ui.Box(c).Width(4)
				a.renderChatToolbar(c)
			}
		case navFiles:
			if connected {
				a.renderFilesToolbar(c)
			}
		case navPorts:
			a.barSort(c, "ports", portSorts(), nil)
		}
	}
	switch {
	case offline:
		a.renderWakeButton(c, d)
		a.deviceMenuButton(c, d, "bar-more")
	case cur == navDevices && connected:
		if a.hasPowerMenu() {
			b := barButton(c, "dev-hdr-power", "power", svgPower, tr("电源"), "")
			barMenu(b, 176, func(m *ui.Menu) { a.buildPowerMenu(c, m) })
		}
		fallthrough
	case d.kind == devPC && a.connecting && a.desiredEndpoint == d.pc.ep:
		ui.Box(c).Width(2)
		if barButton(c, "dev-hdr-disc", "", nil, tr("断开"), "danger").Clicked() {
			a.disconnectRemote()
			a.deviceSel, a.page = d.key, navDevices
		}
	case cur == navDevices && d.kind == devPC:
		if barButton(c, "dev-hdr-conn", "", nil, tr("连接"), "blue").Clicked() {
			a.openDevicePage(d, navDevices)
		}
		a.deviceMenuButton(c, d, "bar-more")
	}
	if cur == navDevices || cur == navWindows || cur == navTerminals || cur == navFiles || cur == navPorts || cur == navChat {
		t := c.Theme()
		open := cur == navChat
		lbl := tr("会话")
		if cur == navDevices {
			lbl = tr("显示会话")
		}
		ui.Box(c).Width(2).Shrink(0)
		b := ui.ButtonBase(c.Key("home-chat-toggle")).Size(30, 30).Radius(8).Shrink(0).Center().
			Label(lbl).Tooltip(lbl).Selected(open).FocusRing(false)
		switch {
		case open:
			b.Background(t.Text.Alpha(0.14))
		case b.Hovered():
			b.Background(t.Text.Alpha(0.07))
		}
		b.Children(func() {
			sf(c, "sidebar.right", svgSideRight, 15).Color(t.Text.Alpha(0.85))
			if !open && connected && a.chatUnread > 0 {
				ui.Box(c).Absolute().Right(4).Top(4).Size(6, 6).Radius(3).Background(t.Danger)
			}
		})
		if b.Clicked() {
			switch {
			case cur == navDevices && a.settings.HomeChatHidden:
				a.showHomeChat(true)
			case cur == navChat:
				a.openTab(d, navDevices)
			default:
				a.openTab(d, navChat)
			}
		}
	}
}

// barButton is a small button with a word: 28 high, gray, blue or red.
func barButton(c *ui.Context, key, sym string, ic *ui.SVG, label, kind string) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).Height(28).Padding(0, 12).Radius(8).Gap(6).Center().Shrink(0).Label(label).FocusRing(false)
	fg, bg := t.Text, macButtonFill(t, b.Hovered())
	switch kind {
	case "blue":
		fg, bg = ui.RGB(255, 255, 255), macBlue
		if b.Hovered() {
			bg = ui.Hex("#0862C7")
		}
	case "primary": // black on light, white on dark, as the phones' sign-in button
		fg, bg = t.Background, t.Text
		if b.Hovered() {
			bg = t.Text.Alpha(0.85)
		}
	case "danger":
		fg, bg = t.Danger, t.Danger.Alpha(map[bool]float32{true: 0.24, false: 0.15}[b.Hovered()])
	}
	b.Background(bg)
	b.Children(func() {
		if ic != nil {
			sf(c, sym, ic, 12.5).Color(fg)
		}
		ui.Text(c, label).FontSize(12.5).FontWeight(500).TextColor(fg).SingleLine()
	})
	return b
}

// renderWakeButton is 唤醒 for a computer that is away and can be woken.
func (a *App) renderWakeButton(c *ui.Context, d sideDevice) {
	id := d.offline.DeviceID
	if !a.canWake(id) {
		return
	}
	label := tr("唤醒")
	if a.isWaking(id) {
		label = tr("正在唤醒…")
	}
	if barButton(c, "wake-"+id, "", nil, label, "").Clicked() {
		a.wakeAndOpen(d, a.page)
	}
}

// deviceMenuButton is ⋯: what a right click on the device offers.
func (a *App) deviceMenuButton(c *ui.Context, d sideDevice, key string) {
	barMenu(barIcon(c, key, "ellipsis", svgMore, tr("更多"), false), 188, func(m *ui.Menu) { a.buildDeviceMenu(c, m, d) })
}

// renderMacTopBar is the strip level with the traffic lights: a computer's bar, 全部设备's, or the
// page's name.
func (a *App) renderMacTopBar(c *ui.Context, rightInset float32) {
	if a.page == navDevices || a.onComputerPage() {
		if _, away := a.awayDevice(); !away && a.showingAllDevices() && !(a.onComputerPage() && (a.conn != nil || a.reconnecting || a.connecting)) {
			a.renderAllDevicesBar(c, rightInset)
			return
		}
		d := a.pageDevice()
		if d.kind != devSelf && d.kind != devSSH {
			a.renderComputerBar(c, d, rightInset)
			return
		}
	}
	title := ""
	switch a.page {
	case navSSH:
	case navSSHCreds:
		title = tr("凭证")
	case navAccount:
		title = tr("账号")
	case navPreferences: // the page heads itself, in line with its content
	default:
		if d := a.chosenDevice(); d.kind != devSelf || a.sideHidden {
			title = d.name
		}
	}
	ui.Box(c).FillWidth().Height(desktopBarH).Shrink(0).DragWindow().Children(func() {
		ui.Row(c).FillWidth().FillHeight().Padding(0, rightInset+12, 0, 20).Gap(10).AlignItems(ui.Center).Children(func() {
			if a.sideHidden {
				a.renderHiddenSideControls(c)
			}
			if a.page == navSSH {
				a.renderSSHTopBar(c)
			} else if title != "" {
				ui.Text(c, title).FontSize(15).FontWeight(600).SingleLine()
			}
			ui.Spacer(c)
		})
	})
}

// byText orders by what key says, whatever its case, and leaves equals where they were.
func byText[T any](list []T, key func(T) string) {
	slices.SortStableFunc(list, func(x, y T) int { return cmp.Compare(strings.ToLower(key(x)), strings.ToLower(key(y))) })
}
