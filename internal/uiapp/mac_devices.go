package uiapp

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/platform"
	"anyremote/internal/protocol"
	"anyremote/internal/sshconn"
	"anyremote/internal/tailnet"
)

// MARK: - Redesigned Desktop Devices Dashboard
//
// The sidebar focuses cleanly on devices (online computers with ⌘1–⌘9 badges, an in-progress
// section for live AI coding & terminal sessions, and offline account computers), while merging
// this Mac's sharing status into the account footer.
// The main area gives each remote computer a spacious true-aspect desktop preview (with inline
// encrypted unlock when locked, or multi-display & fullscreen actions when live) alongside a
// right rail of Sessions (会话), Tools (工具, with single-window mode de-emphasized), and
// Connection quality (连接).

type deviceKind int

const (
	devSelf deviceKind = iota
	devPC
	devSSH
	devPhone
	devOffline
)

// sideDevice is one row of the device list.
type sideDevice struct {
	key     string
	kind    deviceKind
	name    string
	pc      sideComputer
	ssh     sshconn.Host
	phone   myPhone
	offline acctDevice
}

func pcKey(sc sideComputer) string {
	if sc.id != "" {
		return "pc:" + sc.id
	}
	return "pc:" + sc.ep
}

// offlineSidebarComputers returns computers on the signed-in account that are not currently online.
func (a *App) offlineSidebarComputers(online []sideComputer) []acctDevice {
	onlineIDs := make(map[string]bool, len(online))
	onlineNames := make(map[string]bool, len(online))
	norm := func(s string) string { return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(s), ".local")) }
	for _, sc := range online {
		if sc.id != "" {
			onlineIDs[sc.id] = true
		}
		if sc.name != "" {
			onlineNames[norm(sc.name)] = true
		}
	}
	var out []acctDevice
	for _, d := range a.accountDevices() {
		if d.IsSelf || !d.isComputer() {
			continue
		}
		if onlineIDs[d.DeviceID] || (d.DeviceName != "" && onlineNames[norm(d.DeviceName)]) {
			continue
		}
		if ep, _ := a.accountDeviceEndpoint(d); ep != "" {
			continue
		}
		out = append(out, d)
	}
	if len(a.settings.ComputerOrder) > 0 {
		place := orderPlaces(a.settings.ComputerOrder)
		sort.SliceStable(out, func(i, j int) bool { return placeOf(place, out[i].DeviceID) < placeOf(place, out[j].DeviceID) })
	}
	return out
}

// desktopDevices is every device controllable or inspectable from the desktop sidebar.
func (a *App) desktopDevices() []sideDevice {
	online := a.sidebarComputers()
	phones := a.myPhones()
	out := make([]sideDevice, 0, 1+len(online)+len(phones))
	out = append(out, sideDevice{key: "self", kind: devSelf, name: hostDisplayName()})
	for _, sc := range online {
		out = append(out, sideDevice{key: pcKey(sc), kind: devPC, name: sc.name, pc: sc})
	}
	for _, p := range phones {
		out = append(out, sideDevice{key: "phone:" + firstNonEmpty(p.id, p.name), kind: devPhone, name: p.name, phone: p})
	}
	for _, off := range a.offlineSidebarComputers(online) {
		name := firstNonEmpty(off.DeviceName, off.DeviceID)
		out = append(out, sideDevice{key: "off:" + off.DeviceID, kind: devOffline, name: name, offline: off})
	}
	return out
}

// chosenDevice is the device the main area shows: the explicitly selected one, else the connected
// computer, else the first online remote computer, else this Mac.
func (a *App) chosenDevice() sideDevice {
	list := a.desktopDevices()
	if a.deviceSel != "" {
		for _, d := range list {
			if d.key == a.deviceSel {
				return d
			}
		}
	}
	for _, d := range list {
		if d.kind == devPC && a.sideConnected(d.pc) {
			return d
		}
	}
	for _, d := range list {
		if d.kind == devPC {
			return d
		}
	}
	return list[0]
}

// deviceConnected is whether this row is the computer the app is connected to.
func (a *App) deviceConnected(d sideDevice) bool {
	switch d.kind {
	case devPC:
		return a.sideConnected(d.pc)
	case devSelf:
		return a.conn != nil && a.isControllingLocalMac()
	}
	return false
}

func (a *App) isDeviceLocked(d sideDevice) bool {
	if d.kind != devPC || d.pc.server {
		return false
	}
	if a.sideConnected(d.pc) && a.conn != nil {
		return a.snapshot.Host.ScreenLocked
	}
	return a.peekLocked[d.pc.ep]
}

// deviceStatus is a device's line under its name, and its color.
func (a *App) deviceStatus(c *ui.Context, d sideDevice) (string, ui.Color) {
	t := c.Theme()
	switch d.kind {
	case devSelf:
		if a.deviceConnected(d) {
			return tr("已连接"), t.Success
		}
		return a.selfStatus(c)
	case devPC:
		if a.sideConnected(d.pc) && a.conn != nil {
			if a.reconnecting {
				return tr("正在重新连接…"), t.Warning
			}
			return tr("已连接 · ") + a.connectedRoute(), t.Success
		}
		return a.computerStatus(c, d.pc, true)
	case devOffline:
		if ago := offlineAgoText(d.offline.LastSeen); ago != "" {
			return tr("离线 · ") + ago, t.TextMuted
		}
		return tr("离线"), t.TextMuted
	case devSSH:
		return "SSH · " + d.ssh.Addr, t.TextMuted
	}
	return d.phone.status, d.phone.col(t)
}

// deviceRowMeta returns the sidebar row's status dot color and concise one-line subtitle.
func (a *App) deviceRowMeta(c *ui.Context, d sideDevice) (string, ui.Color) {
	t := c.Theme()
	switch d.kind {
	case devSelf:
		if a.deviceConnected(d) {
			return tr("已连接"), t.Success
		}
		return thisComputerName(), t.Success
	case devPC:
		locked := a.isDeviceLocked(d)
		if a.connecting && a.desiredEndpoint == d.pc.ep {
			return tr("正在连接…"), t.Warning
		}
		if a.sideConnected(d.pc) && a.conn != nil {
			if a.reconnecting {
				return tr("正在重新连接…"), t.Warning
			}
			route := a.connectedRoute()
			if locked {
				return tr("已锁屏") + " · " + route, t.Warning
			}
			return route, t.Success
		}
		if fail := a.failureAt(d.pc.ep); fail != "" {
			return fail, t.Danger
		}
		via := firstNonEmpty(d.pc.via, tr("附近"))
		if locked {
			return tr("已锁屏") + " · " + via, t.Warning
		}
		if d.pc.server {
			return via + " · " + tr("仅终端"), t.Success
		}
		return tr("在线 · ") + via, t.Success
	case devOffline:
		if ago := offlineAgoText(d.offline.LastSeen); ago != "" {
			return ago, t.TextMuted
		}
		return tr("离线"), t.TextMuted
	case devSSH:
		return "SSH", t.TextMuted
	}
	return firstNonEmpty(d.phone.status, tr("手机")), d.phone.col(t)
}

func offlineAgoText(ts int64) string {
	if ts <= 0 {
		return ""
	}
	d := time.Since(time.Unix(ts, 0))
	switch {
	case d < time.Minute:
		return tr("刚刚")
	case d < time.Hour:
		return fmt.Sprintf(tr("%d 分钟前"), max(1, int(d.Minutes())))
	case d < 24*time.Hour:
		return fmt.Sprintf(tr("%d 小时前"), max(1, int(d.Hours())))
	default:
		return fmt.Sprintf(tr("%d 天前"), max(1, int(d.Hours()/24)))
	}
}

func deviceSymbol(d sideDevice) (string, *ui.SVG) {
	switch {
	case d.kind == devPhone:
		return "iphone", svgPhone
	case d.kind == devSSH, d.kind == devPC && d.pc.server:
		return "server.rack", svgServer
	}
	return "laptopcomputer", svgLaptop
}

// chooseDevice shows a device in the main area.
func (a *App) chooseDevice(d sideDevice) {
	a.deviceSel = d.key
	if d.kind == devSSH {
		a.openSSH(d.ssh.ID)
		return
	}
	a.page = navDevices
	a.leaveStreamIfOpen()
}

// showingAllDevices reports whether the main area is showing the 全部设备 overview list.
func (a *App) showingAllDevices() bool {
	if a.mode == modeWindowStream {
		return false
	}
	if a.deviceSel == "all" {
		return true
	}
	return a.deviceSel == "" && len(a.sidebarComputers()) == 0
}

// renderSidebarDevices renders the redesigned device sidebar:
//  1. 我的设备 (online remote computers only — no self row here — with ⌘1–⌘9 badges)
//  2. 进行中 (manually added windows & running terminal sessions)
//  3. 离线 (offline remote computers on the account)
//
// (全部设备 sits pinned at the bottom of the sidebar above the account footer.)
func (a *App) renderSidebarDevices(c *ui.Context) {
	t := c.Theme()
	if a.page == navPreferences && a.mode != modeWindowStream {
		a.renderSidebarSettings(c)
		return
	}
	q := strings.ToLower(strings.TrimSpace(a.deviceSearch))
	allOnline := a.sidebarComputers()
	allOffline := a.offlineSidebarComputers(allOnline)
	// ⌘1–⌘9 keep going by the computers online, in or out of a group.
	shortcutOf := map[string]int{}
	for i, sc := range allOnline {
		if i < 9 && sc.id != "" {
			shortcutOf[sc.id] = i + 1
		}
	}
	// Each group's computers, the ones online first; the rest stay under 我的设备 and 离线.
	type groupRows struct {
		name string
		rows []sideDevice
	}
	var groups []groupRows
	for _, g := range a.settings.ComputerGroups {
		gr := groupRows{name: g}
		for _, sc := range allOnline {
			if a.groupOf(sc.id) == g {
				gr.rows = append(gr.rows, sideDevice{key: pcKey(sc), kind: devPC, name: sc.name, pc: sc})
			}
		}
		for _, off := range allOffline {
			if a.groupOf(off.DeviceID) == g {
				gr.rows = append(gr.rows, sideDevice{key: "off:" + off.DeviceID, kind: devOffline, name: firstNonEmpty(off.DeviceName, off.DeviceID), offline: off})
			}
		}
		groups = append(groups, gr)
	}
	var online []sideComputer
	for _, sc := range allOnline {
		if a.groupOf(sc.id) == "" {
			online = append(online, sc)
		}
	}
	var offline []acctDevice
	for _, off := range allOffline {
		if a.groupOf(off.DeviceID) == "" {
			offline = append(offline, off)
		}
	}
	// The computers as shown, for a row dragged onto another (renderDeviceRow).
	a.shownOrder = a.shownOrder[:0]
	for _, gr := range groups {
		for _, d := range gr.rows {
			a.shownOrder = append(a.shownOrder, orderID(d))
		}
	}
	for _, sc := range online {
		a.shownOrder = append(a.shownOrder, sc.id)
	}
	for _, off := range offline {
		a.shownOrder = append(a.shownOrder, off.DeviceID)
	}

	ui.Column(c).FillWidth().Gap(2).Children(func() {
		shown := 0
		for _, gr := range groups {
			var rows []sideDevice
			for _, d := range gr.rows {
				if q == "" || strings.Contains(strings.ToLower(d.name), q) {
					rows = append(rows, d)
				}
			}
			if q != "" && len(rows) == 0 {
				continue
			}
			ui.Column(c).FillWidth().Gap(2).Padding(0, 0, 10, 0).Children(func() {
				a.renderGroupHeader(c, gr.name, len(rows))
				if a.groupFolded(gr.name) && q == "" {
					return
				}
				for _, d := range rows {
					shown++
					a.renderDeviceRow(c, d, shortcutOf[orderID(d)])
				}
			})
		}

		ui.Row(c).FillWidth().Padding(0, 10, 6, 10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tr("我的设备")).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted).SingleLine()
			ui.Spacer(c)
			if len(online) > 0 {
				ui.Text(c, fmt.Sprintf(tr("在线 · %d"), len(online))).FontSize(11).FontFeatures("tnum").TextColor(t.TextMuted).SingleLine()
			}
		})

		for _, sc := range online {
			d := sideDevice{key: pcKey(sc), kind: devPC, name: sc.name, pc: sc}
			if q != "" && !strings.Contains(strings.ToLower(d.name), q) {
				continue
			}
			shown++
			a.renderDeviceRow(c, d, shortcutOf[sc.id])
		}

		a.renderSidebarInProgress(c, q)

		var offMatches []sideDevice
		for _, off := range offline {
			name := firstNonEmpty(off.DeviceName, off.DeviceID)
			if q != "" && !strings.Contains(strings.ToLower(name), q) {
				continue
			}
			offMatches = append(offMatches, sideDevice{key: "off:" + off.DeviceID, kind: devOffline, name: name, offline: off})
		}
		if len(offMatches) > 0 {
			ui.Column(c).FillWidth().Gap(2).Padding(12, 0, 0, 0).Children(func() {
				ui.Text(c, fmt.Sprintf(tr("离线 · %d"), len(offMatches))).FontSize(11).FontWeight(600).FontFeatures("tnum").
					TextColor(t.TextMuted).Padding(0, 10, 4, 10)
				for _, d := range offMatches {
					shown++
					a.renderDeviceRow(c, d, 0)
				}
			})
		}

		if shown == 0 {
			msg := tr("暂无其他在线电脑")
			if q != "" {
				msg = tr("没有符合的设备")
			}
			ui.Text(c, msg).FontSize(12).TextColor(t.TextMuted).Padding(4, 10)
		}
	})
}

// renderDeviceRow draws one computer in the sidebar with a soft translucent outline when selected
// (replacing the heavy solid-blue block) and an inline status dot + optional ⌘N shortcut badge.
func (a *App) renderDeviceRow(c *ui.Context, d sideDevice, shortcut int) {
	t := c.Theme()
	selected := false
	switch {
	case a.mode == modeWindowStream:
	case d.kind == devSSH:
		selected = a.page == navSSH && a.sshActive == d.ssh.ID
	case a.showingAllDevices():
		selected = false
	default:
		selected = (a.page == navDevices || a.onComputerPage()) && a.chosenDevice().key == d.key
	}
	sub, dotCol := a.deviceRowMeta(c, d)
	dimmed := d.kind == devOffline || (d.kind == devPhone && !d.phone.on)

	b := ui.ButtonBase(c.Key("dev-"+d.key)).FillWidth().Height(50).Padding(0, 9, 0, 8).Radius(10).Gap(9).
		AlignItems(ui.Center).Label(d.name).Selected(selected).FocusRing(false)

	accent := macAccent(t)
	tileBg := t.Text.Alpha(0.06)
	glyphCol := t.Text.Alpha(0.72)
	nameCol := t.Text
	subCol := t.TextMuted
	if dimmed && !selected {
		nameCol = t.Text.Alpha(0.58)
		subCol = t.TextMuted.Alpha(0.72)
		glyphCol = t.Text.Alpha(0.38)
		tileBg = t.Text.Alpha(0.035)
	}
	switch {
	case selected:
		fillAlpha, borderAlpha := float32(0.11), float32(0.36)
		if t.Dark {
			fillAlpha, borderAlpha = 0.16, 0.44
		}
		b.Background(accent.Alpha(fillAlpha)).Border(1, accent.Alpha(borderAlpha))
		tileBg = accent.Alpha(0.20)
		glyphCol = accent
		if t.Dark {
			glyphCol = ui.Hex("#6CB4FF")
		}
	case b.Hovered():
		b.Background(t.Text.Alpha(0.045))
	}

	// Dragged onto another computer, a computer goes just before it.
	dropHere := false
	if id := orderID(d); id != "" {
		b.Drag(computerDrag{id: id})
		if over, ok := ui.DragOver[computerDrag](b); ok && over.id != id {
			dropHere = true
		}
		if got, ok := ui.Drop[computerDrag](b); ok {
			a.moveToGroup(got.id, a.groupOf(id))
			a.moveComputer(got.id, id, slices.Clone(a.shownOrder))
		}
	}

	if d.kind != devSSH {
		b.ContextMenu(func(m *ui.Menu) { a.buildDeviceMenu(c, m, d) })
	}
	b.Children(func() {
		if dropHere {
			// Where it goes: a line along this row's top.
			ui.Box(c).Absolute().Left(4).Right(4).Top(0).Height(2).Radius(1).Background(accent)
		}
		ui.Box(c).Size(34, 34).Radius(8).Shrink(0).Center().Background(tileBg).Children(func() {
			sym, ic := deviceSymbol(d)
			sf(c, sym, ic, 17).Color(glyphCol)
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, d.name).FontSize(13).FontWeight(600).TextColor(nameCol).SingleLine()
			ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
				if d.kind != devOffline {
					ui.Box(c).Size(6, 6).Radius(3).Shrink(0).Background(dotCol)
				}
				ui.Text(c, sub).FontSize(11).TextColor(subCol).FontFeatures("tnum").SingleLine().Shrink(1).MinWidth(0)
			})
		})
		switch {
		case d.kind == devPC && a.connecting && a.desiredEndpoint == d.pc.ep:
			ui.Spinner(c).Size(12, 12)
		case shortcut > 0:
			badgeBg := t.Text.Alpha(0.06)
			if selected {
				badgeBg = accent.Alpha(0.18)
			}
			ui.Box(c).Height(19).Padding(0, 5.5).Radius(5).Shrink(0).Center().Background(badgeBg).Children(func() {
				ui.Text(c, keyLabel(fmt.Sprint(shortcut))).FontSize(10).FontWeight(500).FontFeatures("tnum").TextColor(subCol).SingleLine()
			})
		}
	})
	if b.Clicked() {
		a.chooseDevice(d)
	}
}

// deviceAction is a soft capsule action button on non-PC hero views (such as 这台 Mac).
func deviceAction(c *ui.Context, key, sym string, ic *ui.SVG, label string, busy bool) bool {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).Height(38).Padding(0, 20, 0, 16).Radius(999).Gap(8).Center().Shrink(0).Label(label).FocusRing(false)
	bg := t.Text.Alpha(0.07)
	if b.Hovered() {
		bg = t.Text.Alpha(0.11)
	}
	b.Background(bg)
	b.Children(func() {
		if busy {
			ui.Spinner(c).Size(14, 14)
		} else {
			sf(c, sym, ic, 16).Color(t.Text.Alpha(0.85))
		}
		ui.Text(c, label).FontSize(14).FontWeight(500).SingleLine()
	})
	return b.Clicked() && !busy
}

// renderMacDeviceDetail renders the chosen device (or the 全部设备 overview) in the main area.
func (a *App) renderMacDeviceDetail(c *ui.Context) {
	a.connectWoken()
	if a.showingAllDevices() {
		a.renderAllDevicesOverview(c)
		return
	}
	d := a.chosenDevice()
	if d.kind == devPC {
		screen := a.screenPeekFor(d.pc.ep)
		connected := a.sideConnected(d.pc) && a.conn != nil
		w, h, _ := a.previewSize(c, d, connected, screen)
		px := a.peekPixels(w, h, a.remoteScreenAspect(d.pc.ep, connected, screen))
		if a.sideConnected(d.pc) {
			a.maybeRequestScreenPeek(px)
		} else if !(a.connecting && a.desiredEndpoint == d.pc.ep) {
			a.maybeRemotePeek(d.pc, px)
		}
		if a.sideConnected(d.pc) && a.selectedDisplayID != 0 {
			if bmp := a.thumbs[a.selectedDisplayID]; bmp != nil {
				screen = bmp
			}
		}
		a.renderMacComputerDashboard(c, d, screen)
		return
	}

	status, col := a.deviceStatus(c, d)
	ui.Scroll(c).Grow(1).Basis(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().MinHeight(620).AlignItems(ui.Center).Justify(ui.Center).Padding(0, 32, 40, 32).Gap(0).Children(func() {
			if d.kind == devSelf {
				a.renderSelfDeviceHero(c, d, status, col)
				return
			}
			if d.kind == devPhone {
				t := c.Theme()
				ui.Box(c).Size(84, 84).Radius(22).Center().Background(t.Text.Alpha(0.05)).Border(0.5, t.Text.Alpha(0.09)).Children(func() {
					sf(c, "iphone", svgPhone, 36).Color(col)
				})
				ui.Box(c).Height(18)
				ui.Text(c, d.name).FontSize(22).FontWeight(600).SingleLine()
				ui.Box(c).Height(6)
				ui.Text(c, firstNonEmpty(status, tr("手机"))).FontSize(13.5).TextColor(col).SingleLine()
				a.renderRemoveDeviceAction(c, d)
				return
			}
			if d.kind == devOffline {
				a.renderOfflineDeviceHero(c, d, status)
				return
			}
		})
	})
}

func (a *App) renderOfflineDeviceHero(c *ui.Context, d sideDevice, status string) {
	t := c.Theme()
	ui.Box(c).Size(84, 84).Radius(22).Center().Background(t.Text.Alpha(0.05)).Border(0.5, t.Text.Alpha(0.09)).Children(func() {
		sf(c, "laptopcomputer", svgLaptop, 36).Color(t.Text.Alpha(0.32))
	})
	ui.Box(c).Height(18)
	ui.Text(c, d.name).FontSize(22).FontWeight(600).SingleLine()
	ui.Box(c).Height(6)
	ui.Text(c, status).FontSize(13.5).TextColor(t.TextMuted).SingleLine()
	ui.Box(c).Height(8)
	ui.Text(c, tr("在那台电脑上打开 AnyRemote 并保持在线后，即可从这里直接进入桌面或终端。")).
		FontSize(12.5).TextColor(t.TextMuted).MaxWidth(420).TextAlign(ui.Center).LineHeight(1.45)
	a.renderWakeAction(c, d)
	a.renderRemoveDeviceAction(c, d)
}

// renderAllDevicesOverview renders the 全部设备 list in the main area: this Mac, every online and
// offline computer, and every phone (account, Tailscale, paired, or connected).
func (a *App) renderAllDevicesOverview(c *ui.Context) {
	t := c.Theme()
	accent := macAccent(t)
	q := strings.ToLower(strings.TrimSpace(a.deviceSearch))
	online := a.sidebarComputers()
	offline := a.offlineSidebarComputers(online)
	phones := a.myPhones()

	ui.Scroll(c).Grow(1).Basis(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(0, 28, 36, 28).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(640).Gap(18).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).DragWindow().Children(func() {
					ui.Text(c, tr("全部设备")).FontSize(22).FontWeight(650).SingleLine()
					ui.Spacer(c)
					addBtn := ui.ButtonBase(c.Key("all-add-pc")).Height(30).Padding(0, 12).Radius(8).Gap(6).
						AlignItems(ui.Center).Label(tr("添加电脑")).FocusRing(false)
					bg := t.Text.Alpha(0.06)
					if addBtn.Hovered() {
						bg = t.Text.Alpha(0.10)
					}
					addBtn.Background(bg)
					addBtn.Children(func() {
						sf(c, "plus", svgPlus, 12).Color(t.Text.Alpha(0.82))
						ui.Text(c, tr("添加电脑")).FontSize(12.5).FontWeight(500).SingleLine()
					})
					if addBtn.Clicked() {
						a.addOpen = true
					}
				})

				// 1. Computers (this Mac + online + offline)
				ui.Column(c).FillWidth().Gap(8).Children(func() {
					sectionHeader(c, tr("电脑"), strconv.Itoa(1+len(online)+len(offline)))
					groupedCard(c, func() {
						rowIdx := 0
						// This Mac
						selfName := hostDisplayName()
						if q == "" || strings.Contains(strings.ToLower(selfName+" "+thisComputerName()), q) {
							selfStatus, selfCol := a.selfStatus(c)
							b := ui.ButtonBase(c.Key("all-dev-self")).FillWidth().MinHeight(54).Padding(8, 14).Gap(12).
								AlignItems(ui.Center).Label(selfName).FocusRing(false)
							if b.Hovered() {
								b.Background(t.Text.Alpha(0.04))
							}
							b.Children(func() {
								ui.Box(c).Size(34, 34).Radius(9).Shrink(0).Center().Background(accent.Alpha(0.14)).Children(func() {
									sf(c, "laptopcomputer", svgLaptop, 17).Color(accent)
								})
								ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
									ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
										ui.Text(c, selfName).FontSize(13.5).FontWeight(600).SingleLine().Shrink(1).MinWidth(0)
										ui.Box(c).Padding(1, 6).Radius(5).Shrink(0).Background(accent.Alpha(0.14)).Children(func() {
											ui.Text(c, thisComputerName()).FontSize(10.5).FontWeight(600).TextColor(accent).SingleLine()
										})
									})
									ui.Text(c, selfStatus).FontSize(11.5).TextColor(selfCol).SingleLine()
								})
								sf(c, "chevron.right", svgChevronRight, 11).Color(t.TextMuted)
							})
							self := sideDevice{key: "self", kind: devSelf, name: selfName}
							b.ContextMenu(func(m *ui.Menu) { a.buildDeviceMenu(c, m, self) })
							if b.Clicked() {
								a.page, a.prefsSub = navPreferences, "host"
							}
							rowIdx++
						}

						// Online remote computers
						for _, sc := range online {
							sc := sc
							if q != "" && !strings.Contains(strings.ToLower(sc.name), q) {
								continue
							}
							if rowIdx > 0 {
								macRowDivider(c)
							}
							rowIdx++
							d := sideDevice{key: pcKey(sc), kind: devPC, name: sc.name, pc: sc}
							sub, dotCol := a.deviceRowMeta(c, d)
							sym, ic := deviceSymbol(d)
							b := ui.ButtonBase(c.Key("all-dev-"+d.key)).FillWidth().MinHeight(54).Padding(8, 14).Gap(12).
								AlignItems(ui.Center).Label(sc.name).FocusRing(false)
							if b.Hovered() {
								b.Background(t.Text.Alpha(0.04))
							}
							b.ContextMenu(func(m *ui.Menu) { a.buildDeviceMenu(c, m, d) })
							b.Children(func() {
								ui.Box(c).Size(34, 34).Radius(9).Shrink(0).Center().Background(t.Text.Alpha(0.06)).Children(func() {
									sf(c, sym, ic, 17).Color(t.Text.Alpha(0.8))
								})
								ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
									ui.Text(c, sc.name).FontSize(13.5).FontWeight(600).SingleLine()
									ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
										ui.Box(c).Size(6, 6).Radius(3).Shrink(0).Background(dotCol)
										ui.Text(c, sub).FontSize(11.5).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine()
									})
								})
								sf(c, "chevron.right", svgChevronRight, 11).Color(t.TextMuted)
							})
							if b.Clicked() {
								a.chooseDevice(d)
							}
						}

						// Offline computers
						for _, off := range offline {
							off := off
							name := firstNonEmpty(off.DeviceName, off.DeviceID)
							if q != "" && !strings.Contains(strings.ToLower(name), q) {
								continue
							}
							if rowIdx > 0 {
								macRowDivider(c)
							}
							rowIdx++
							d := sideDevice{key: "off:" + off.DeviceID, kind: devOffline, name: name, offline: off}
							sub, _ := a.deviceStatus(c, d)
							b := ui.ButtonBase(c.Key("all-dev-"+d.key)).FillWidth().MinHeight(54).Padding(8, 14).Gap(12).
								AlignItems(ui.Center).Label(name).FocusRing(false)
							if b.Hovered() {
								b.Background(t.Text.Alpha(0.04))
							}
							b.ContextMenu(func(m *ui.Menu) { a.buildDeviceMenu(c, m, d) })
							b.Children(func() {
								ui.Box(c).Size(34, 34).Radius(9).Shrink(0).Center().Background(t.Text.Alpha(0.04)).Children(func() {
									sf(c, "laptopcomputer", svgLaptop, 17).Color(t.Text.Alpha(0.38))
								})
								ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
									ui.Text(c, name).FontSize(13.5).FontWeight(500).TextColor(t.Text.Alpha(0.62)).SingleLine()
									ui.Text(c, sub).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
								})
							})
							if b.Clicked() {
								a.chooseDevice(d)
							}
						}
					})
				})

				// 2. Phones & tablets (account, Tailscale, paired, or currently connected)
				var phoneList []myPhone
				for _, p := range phones {
					if q != "" && !strings.Contains(strings.ToLower(p.name), q) {
						continue
					}
					phoneList = append(phoneList, p)
				}
				if len(phoneList) > 0 {
					ui.Column(c).FillWidth().Gap(8).Children(func() {
						sectionHeader(c, tr("手机"), strconv.Itoa(len(phoneList)))
						groupedCard(c, func() {
							for i, p := range phoneList {
								p := p
								if i > 0 {
									macRowDivider(c)
								}
								d := sideDevice{key: "phone:" + firstNonEmpty(p.id, p.name), kind: devPhone, name: p.name, phone: p}
								row := ui.ButtonBase(c.Key("all-"+d.key)).FillWidth().MinHeight(52).Padding(8, 14).Gap(12).
									AlignItems(ui.Center).Label(p.name).FocusRing(false)
								if row.Hovered() {
									row.Background(t.Text.Alpha(0.04))
								}
								row.ContextMenu(func(m *ui.Menu) { a.buildDeviceMenu(c, m, d) })
								if row.Clicked() {
									a.chooseDevice(d)
								}
								row.Children(func() {
									glyphCol := t.Text.Alpha(0.72)
									if p.on {
										glyphCol = accent
									}
									ui.Box(c).Size(34, 34).Radius(9).Shrink(0).Center().Background(t.Text.Alpha(0.06)).Children(func() {
										sf(c, "iphone", svgPhone, 17).Color(glyphCol)
									})
									ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
										ui.Text(c, p.name).FontSize(13.5).FontWeight(600).SingleLine()
										ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
											if p.on {
												ui.Box(c).Size(6, 6).Radius(3).Shrink(0).Background(t.Success)
											}
											ui.Text(c, firstNonEmpty(p.status, tr("手机"))).FontSize(11.5).TextColor(p.col(t)).SingleLine()
										})
									})
									sf(c, "chevron.right", svgChevronRight, 11).Color(t.TextMuted)
								})
							}
						})
					})
				}

				a.renderTailnetLoginCard(c)
			})
		})
	})
}

// renderSelfDeviceHero renders this Mac's own device page cleanly without a giant blank screen box,
// keeping its status, quick settings action, and sign-in card balanced and fully visible.
func (a *App) renderSelfDeviceHero(c *ui.Context, d sideDevice, status string, col ui.Color) {
	t := c.Theme()
	tileBg := ui.Hex("#FFFFFF")
	ringBg := t.Background
	shadow := ui.RGBA(0, 0, 0, 0.08)
	if t.Dark {
		tileBg = ui.Hex("#242529")
		shadow = ui.RGBA(0, 0, 0, 0.38)
	}
	ui.Box(c).Size(84, 84).Children(func() {
		ui.Box(c).Fill().Radius(22).Center().Background(tileBg).
			Border(0.5, t.Text.Alpha(0.10)).Shadow(0, 8, 24, 0, shadow).Children(func() {
			sf(c, "laptopcomputer", svgLaptop, 38).Color(macAccent(t))
		})
		dot := col
		if a.settings.HostOff {
			dot = t.TextMuted
		}
		ui.Box(c).Absolute().Right(-2).Bottom(-2).Size(18, 18).Radius(9).Background(dot).Border(3, ringBg)
	})
	ui.Box(c).Height(20)
	ui.Text(c, d.name).FontSize(24).FontWeight(600).SingleLine()
	ui.Box(c).Height(6)
	ui.Text(c, status).FontSize(13.5).LineHeight(1.4).TextColor(col).FontFeatures("tnum").MaxWidth(460).TextAlign(ui.Center)
	ui.Box(c).Height(20)
	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		if deviceAction(c, "dev-act-prefs", "gearshape", svgGear, tr("共享与权限"), false) {
			a.page, a.prefsSub = navPreferences, "host"
		}
	})
	ui.Column(c).Width(480).Margin(28, 0, 0, 0).Children(func() {
		a.renderTailnetLoginCard(c)
	})
}

// MARK: - Computer Dashboard (Header + True-Aspect Preview + Right Rail)

const (
	desktopRightRailW = 234
	previewMinH       = 244 // what the lock overlay needs above the button docked at the bottom
)

// remoteScreenAspect is the shape of the preview: the screen's own, known from the peek before
// connecting too, so connecting and unlocking don't resize it (the desktop picture shown while
// locked can have another shape).
func (a *App) remoteScreenAspect(ep string, connected bool, screen *ui.Bitmap) float32 {
	if connected {
		if disp, ok := a.chosenDisplay(); ok && disp.Bounds.Width > 0 && disp.Bounds.Height > 0 {
			r := float32(disp.Bounds.Width / disp.Bounds.Height)
			if r >= 1.25 && r <= 2.4 {
				return r
			}
		}
	}
	if r := a.peekAspect[ep]; r >= 1.25 && r <= 2.4 {
		return r
	}
	if screen != nil {
		w, h := screen.Size()
		if w > 0 && h > 0 {
			r := float32(w) / float32(h)
			if r >= 1.25 && r <= 2.4 {
				return r
			}
		}
	}
	return 1.6 // standard 16:10 Mac display
}

func (a *App) computerRouteSummary(d sideDevice, connected bool) string {
	if connected && a.conn != nil {
		if ts := a.tailnetRouteLabel(); ts != "" {
			if idx := strings.Index(ts, " · "); idx > 0 {
				return ts[:idx]
			}
			return ts
		}
		if a.rtcConnected && !a.settings.ForceTCP {
			if d.pc.via == "Tailscale" {
				return tr("Tailscale 直连")
			}
			return tr("局域网直连")
		}
		if d.pc.via != "" {
			return d.pc.via
		}
		return "TCP"
	}
	return firstNonEmpty(d.pc.via, tr("附近"))
}

func (a *App) computerOSLabel(d sideDevice, connected bool) string {
	osName := ""
	if connected {
		osName = a.snapshot.Host.OS
	} else {
		for _, dh := range a.discovered {
			if (d.pc.id != "" && dh.Host.HostID == d.pc.id) || dh.Endpoint == d.pc.ep {
				osName = dh.Host.OS
				break
			}
		}
	}
	switch strings.ToLower(osName) {
	case "darwin":
		return "macOS"
	case "linux":
		return "Linux"
	case "windows":
		return "Windows"
	}
	return ""
}

func (a *App) runRemotePower(c *ui.Context, action, doneToast string) {
	cli := a.conn
	if cli == nil {
		return
	}
	go func() {
		err := cli.Power(action)
		a.runUI(func() {
			if err != nil {
				a.errorBanner = err.Error()
				return
			}
			if action == protocol.PowerLock {
				a.snapshot.Host.ScreenLocked = true
			}
			if doneToast != "" {
				_ = doneToast
			}
		})
	}()
}

// dashboardDrawerShown decides whether the right 传输与剪贴板 drawer is shown beside the overview.
func (a *App) dashboardDrawerShown(c *ui.Context) bool {
	winW, _ := c.Size()
	mainW := winW
	if !a.sideHidden {
		mainW -= a.sideWidth(winW)
	}
	if !a.chatDrawerTouched {
		a.chatDrawerOpen = mainW >= 960
	}
	return a.chatDrawerOpen && mainW-chatDrawerWidth >= 500
}

// previewSize is the size of the hero desktop preview in the overview workspace.
func (a *App) previewSize(c *ui.Context, d sideDevice, connected bool, screen *ui.Bitmap) (previewW, previewH float32, stacked bool) {
	winW, winH := c.Size()
	mainW := winW
	if !a.sideHidden {
		mainW -= a.sideWidth(winW)
	}
	if a.dashboardDrawerShown(c) {
		mainW -= chatDrawerWidth
	}
	// Reserve room below the hero preview so active terminal cards remain visible without scrolling.
	availH := max(previewMinH, min(420, winH-280))
	aspect := a.remoteScreenAspect(d.pc.ep, connected, screen)
	previewW = max(320, mainW-40)
	previewH = max(previewMinH, previewW/aspect)
	if previewH > availH {
		previewH = availH
		previewW = min(previewW, previewH*aspect)
	}
	return previewW, previewH, false
}

func (a *App) renderMacComputerDashboard(c *ui.Context, d sideDevice, screen *ui.Bitmap) {
	t := c.Theme()
	connected := a.sideConnected(d.pc) && a.conn != nil
	connecting := a.connecting && a.desiredEndpoint == d.pc.ep
	locked := a.isDeviceLocked(d)

	openSubpage := func(pg navPage) { a.openDevicePage(d, pg) }
	openDesktopMode := func(viewOnly bool) { a.enterDeviceDesktop(d, viewOnly) }

	drawerShown := a.dashboardDrawerShown(c)
	previewW, previewH, _ := a.previewSize(c, d, connected, screen)

	// 1. Unified Top Header: device identity + 5-tab switcher + drawer toggle / power / disconnect.
	ui.Column(c.Key("dev-hdr")).FillWidth().Shrink(0).Padding(6, 20, 12, 20).DragWindow().Children(func() {
		a.renderDashboardHeader(c, d, connected, connecting, locked, drawerShown, openSubpage)
	})

	// 2. Main Split Body: Left Overview Workspace + Right Collapsible 传输与剪贴板 Drawer.
	ui.Row(c).Grow(1).Basis(0).FillWidth().MinHeight(0).Children(func() {
		ui.Scroll(c).Grow(1).Basis(0).MinWidth(0).FillHeight().Children(func() {
			ui.Column(c).FillWidth().Padding(4, 20, 24, 20).Gap(18).Children(func() {
				if a.failedMsg != "" && !connected && !connecting {
					ui.Row(c).FillWidth().Padding(9, 14).Radius(10).AlignItems(ui.Center).Background(t.Danger.Alpha(0.10)).Children(func() {
						ui.Text(c, a.failedMsg).FontSize(12.5).TextColor(t.Danger).MinWidth(0)
					})
				}

				// Hero Live Desktop Preview Card
				ui.Column(c).FillWidth().AlignItems(ui.Center).Children(func() {
					if d.pc.server {
						a.renderServerPreviewCard(c, d, previewW, previewH, connected, connecting, openSubpage)
					} else {
						a.renderDesktopPreviewStage(c, d, screen, previewW, previewH, connected, connecting, locked, openDesktopMode)
					}
				})

				// Structured Overview Cards: Active Terminals + Pinned Windows
				a.renderOverviewTerminalsSection(c, d, previewW, connected, connecting, openSubpage)
				if !d.pc.server {
					a.renderOverviewWindowsSection(c, d, previewW, connected, connecting)
				}
			})
		})

		if drawerShown {
			a.renderChatDrawer(c, connected, func() { openSubpage(navChat) })
		}
	})
}

func headerChip(c *ui.Context, dot ui.Color, sym string, ic *ui.SVG, text string, textCol ui.Color) {
	t := c.Theme()
	bg := t.Text.Alpha(0.055)
	if t.Dark {
		bg = ui.RGBA(255, 255, 255, 0.065)
	}
	ui.Row(c).Height(22).Padding(0, 8.5).Radius(6).Gap(5).Shrink(0).AlignItems(ui.Center).Background(bg).Children(func() {
		if dot != ui.Transparent {
			ui.Box(c).Size(6, 6).Radius(3).Shrink(0).Background(dot)
		} else if sym != "" && ic != nil {
			sf(c, sym, ic, 10.5).Color(textCol)
		}
		ui.Text(c, text).FontSize(11.5).FontWeight(500).FontFeatures("tnum").TextColor(textCol).SingleLine()
	})
}

func headerActionBtn(c *ui.Context, key, sym string, ic *ui.SVG, label string, danger bool) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).Height(30).Padding(0, 11).Radius(8).Gap(6).Shrink(0).
		AlignItems(ui.Center).Label(label).FocusRing(false)
	bg := t.Text.Alpha(0.055)
	fg := t.Text.Alpha(0.88)
	border := t.Text.Alpha(0.10)
	if t.Dark {
		bg = ui.RGBA(255, 255, 255, 0.065)
	}
	if danger {
		fg = t.Danger
		if b.Hovered() {
			bg = t.Danger.Alpha(0.15)
			border = t.Danger.Alpha(0.32)
		}
	} else if b.Hovered() {
		bg = t.Text.Alpha(0.095)
	}
	b.Background(b.AnimateColor("hdr-bg", bg, ui.Animation{Duration: 110 * time.Millisecond})).Border(0.5, border)
	pose := ui.Pose{}
	if b.Pressed() {
		pose.Scale = 0.97
	}
	b.AnimatePose(pose, ui.Snappy)
	b.Children(func() {
		if sym != "" && ic != nil {
			sf(c, sym, ic, 12.5).Color(fg)
		}
		ui.Text(c, label).FontSize(12.5).FontWeight(500).TextColor(fg).SingleLine()
	})
	return b
}

// dashTabsMinW is how wide the main area must be for the tabs to sit in the header's own row.
const dashTabsMinW = 860

func (a *App) renderDashboardHeader(c *ui.Context, d sideDevice, connected, connecting, locked, drawerShown bool, openSubpage func(navPage)) {
	t := c.Theme()
	mainW, _ := c.Size()
	if !a.sideHidden {
		mainW -= a.sideWidth(mainW)
	}
	inRow := mainW >= dashTabsMinW
	tabs := func() {
		a.renderComputerTabs(c, "dev-tabs", connected, func(pg navPage) {
			if !connecting {
				openSubpage(pg)
			}
		})
	}
	ui.Column(c).FillWidth().Gap(10).Children(func() {
		ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
			// Left: Device Icon + Name + Compact Status Pill
			ui.Row(c).Grow(1).MinWidth(0).Gap(10).AlignItems(ui.Center).Children(func() {
				computerBadge(c, d.pc.server, true, 30)
				ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
					ui.Text(c, d.name).FontSize(16).FontWeight(600).SingleLine()
					ui.Row(c).Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
						route := a.computerRouteSummary(d, connected)
						statusText := route
						dotCol := t.Success
						textCol := t.Success
						switch {
						case connected && a.reconnecting:
							statusText = tr("正在重新连接…")
							dotCol, textCol = t.Warning, t.Warning
						case connected:
							if a.rttMs > 0 {
								statusText = fmt.Sprintf("%s · %d ms", route, a.rttMs)
							} else {
								statusText = tr("已连接") + " · " + route
							}
						case connecting:
							statusText = tr("正在连接…")
							dotCol, textCol = t.Warning, t.Warning
						default:
							statusText = tr("在线") + " · " + route
						}
						headerChip(c, dotCol, "", nil, statusText, textCol)
						if locked {
							headerChip(c, ui.Transparent, "lock.fill", svgLock, tr("已锁屏"), t.Warning)
						} else if d.pc.server {
							headerChip(c, ui.Transparent, "", nil, tr("仅终端"), t.TextMuted)
						}
					})
				})
			})

			if inRow {
				tabs()
			}

			// Right: Collapsible Drawer Toggle | Power Menu + Disconnect
			ui.Row(c).Gap(8).Shrink(0).AlignItems(ui.Center).Children(func() {
				if a.renderChatDrawerToggle(c, "dev-hdr-drawer", drawerShown) {
					if mainW-chatDrawerWidth < 500 {
						// Window is too narrow for a side-by-side drawer: open full-page chat instead.
						openSubpage(navChat)
					} else {
						a.chatDrawerOpen = !drawerShown
						a.chatDrawerTouched = true
					}
				}

				if (connected && a.hasPowerMenu()) || connected || connecting {
					ui.Box(c).Width(0.5).Height(16).Shrink(0).Background(t.Text.Alpha(0.14))
				}

				if connected && a.hasPowerMenu() {
					pBtn := ui.ButtonBase(c.Key("dev-hdr-power")).Height(30).Padding(0, 10).Radius(8).Gap(5).Shrink(0).
						AlignItems(ui.Center).Label(tr("电源")).FocusRing(false)
					pBg := t.Text.Alpha(0.055)
					if t.Dark {
						pBg = ui.RGBA(255, 255, 255, 0.065)
					}
					if pBtn.Hovered() {
						pBg = t.Text.Alpha(0.095)
					}
					pBtn.Background(pBtn.AnimateColor("pwr-bg", pBg, ui.Animation{Duration: 110 * time.Millisecond})).Border(0.5, t.Text.Alpha(0.10))
					pBtn.Children(func() {
						sf(c, "power", svgPower, 12).Color(t.Text.Alpha(0.85))
						ui.Text(c, tr("电源")).FontSize(12).FontWeight(500).TextColor(t.Text.Alpha(0.88)).SingleLine()
						sf(c, "chevron.down", svgChevronDown, 9.5).Color(t.TextMuted)
					})
					pBtn.PopoverMenuButton(func(m *ui.Menu) { a.buildPowerMenu(c, m) }, ui.PopoverMenuButtonOptions{
						At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd,
						Panel: func(p ui.Element) { p.Width(176).Radius(10) },
						Item:  func(it ui.Element) { it.Radius(6) },
					})
				}
				if connected || connecting {
					if headerActionBtn(c, "dev-hdr-disc", "", nil, tr("断开"), true).Clicked() {
						a.disconnectRemote()
						a.deviceSel = d.key
						a.page = navDevices
					}
				}
			})
		})
		if !inRow {
			ui.Row(c).FillWidth().Children(tabs)
		}
		ui.Box(c).FillWidth().Height(0.5).Background(t.Text.Alpha(0.08))
	})
}

func (a *App) renderServerPreviewCard(c *ui.Context, d sideDevice, w, h float32, connected, connecting bool, openSubpage func(navPage)) {
	t := c.Theme()
	shadow := ui.RGBA(0, 0, 0, 0.22)
	if t.Dark {
		shadow = ui.RGBA(0, 0, 0, 0.5)
	}
	ui.Box(c).Size(w, h).Radius(16).Clip().Background(ui.Hex("#121316")).
		Border(0.5, t.Text.Alpha(0.12)).Shadow(0, 14, 38, 0, shadow).Children(func() {
		ui.Column(c).Fill().Padding(22, 24).Children(func() {
			ui.Column(c).Gap(6).Children(func() {
				ui.Text(c, "$ anyremote shell "+d.name).FontSize(13.5).TextColor(ui.Hex("#7FD69B")).SingleLine()
				ui.Text(c, tr("无图形桌面 · 终端会话在远端持续保活")).FontSize(12).TextColor(ui.RGBA(235, 235, 245, 0.55)).SingleLine()
			})
			ui.Spacer(c)
			ui.Row(c).FillWidth().Justify(ui.Center).Children(func() {
				lbl := tr("打开终端")
				if connecting {
					lbl = tr("正在连接…")
				}
				btn := ui.ButtonBase(c.Key("srv-open-term")).Height(40).Padding(0, 22).Radius(999).Gap(8).
					AlignItems(ui.Center).Background(macAccent(t)).Label(lbl).FocusRing(false)
				btn.Children(func() {
					if connecting {
						ui.Spinner(c).Size(14, 14)
					} else {
						sf(c, "apple.terminal", svgTerminal, 15).Color(ui.RGB(255, 255, 255))
					}
					ui.Text(c, lbl).FontSize(14).FontWeight(600).TextColor(ui.RGB(255, 255, 255)).SingleLine()
				})
				if btn.Clicked() && !connecting {
					openSubpage(navTerminals)
				}
			})
		})
	})
}

func (a *App) renderDesktopPreviewStage(
	c *ui.Context,
	d sideDevice,
	screen *ui.Bitmap,
	w, h float32,
	connected, connecting, locked bool,
	openDesktopMode func(viewOnly bool),
) {
	t := c.Theme()
	shadow := ui.RGBA(0, 0, 0, 0.14)
	canvasBg := ui.Hex("#ECAE00")
	if t.Dark {
		shadow = ui.RGBA(0, 0, 0, 0.48)
		canvasBg = ui.Hex("#171920")
	} else {
		canvasBg = ui.Hex("#EEF0F5")
	}

	stage := ui.Box(c.Key("dev-preview-stage")).Size(w, h).Radius(16).Clip().Background(canvasBg).
		Border(0.5, t.Text.Alpha(0.12)).Shadow(0, 14, 40, 0, shadow)
	if connected {
		if files := stage.DroppedFiles(); len(files) > 0 {
			a.sendFilesToWindow(c, files, 0)
		}
		a.renderUnlockSetupSheet(c)
	}
	stage.Children(func() {
		// Locked and unlocked share one layout: the picture, and the way in at the bottom. Unlocking only clears the picture.
		opening := connected && !locked && a.lockOpening(c)
		veilTo := float32(0)
		if locked || opening {
			veilTo = 1
		}
		veil := stage.AnimateTo("lock-veil", veilTo, ui.Animation{Duration: lockFade, NonMotion: true})
		if screen != nil {
			img := ui.Image(c.Key("dev-preview-img"), screen).Fill().Fit(ui.Cover).Label(tr("屏幕预览"))
			if veil > 0.01 {
				img.Blur(14 * veil)
			}
		} else if locked || opening {
			ui.Box(c).Fill().Gradient(ui.Hex("#18223A"), ui.Hex("#0D111E"), 160)
		}
		if veil > 0.01 {
			lockVeil(c, veil)
		}
		if locked || opening {
			a.renderLockedPreviewOverlay(c, d, connected, connecting, opening, openDesktopMode)
			return
		}

		// Unlocked: clicking anywhere on the preview canvas itself enters the desktop smoothly.
		// Over the picture, not after it: in the flow, the picture leaves it no room.
		// The badge and the dock are inside it, so they don't keep clicks from it.
		backdrop := ui.ButtonBase(c.Key("dev-preview-canvas-hit")).Absolute().Left(0).Top(0).Size(w, h).FocusRing(false).Label(tr("进入桌面"))
		canvasHover := backdrop.Hovered()
		backdrop.Children(func() {
			if screen == nil {
				ui.Column(c).Fill().Center().Gap(12).Children(func() {
					tile := t.Text.Alpha(0.05)
					if t.Dark {
						tile = ui.RGBA(255, 255, 255, 0.06)
					}
					ui.Box(c).Size(64, 64).Radius(18).Center().Background(tile).Border(0.5, t.Text.Alpha(0.08)).Children(func() {
						sf(c, "display", svgDisplay, 28).Color(t.Text.Alpha(0.32))
					})
				})
			}

			// Top-left live status badge over preview.
			liveText := tr("在线预览")
			if connected {
				if a.lastFPS > 0 {
					liveText = fmt.Sprintf(tr("实时 · %d fps"), int(a.lastFPS))
				} else {
					liveText = tr("实时预览")
				}
			}
			previewBadge(c, liveText)

			// Bottom gradient overlay with display info on the left, 仅观看 + 进入桌面 on the right.
			if screen != nil {
				ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(96).
					Gradient(ui.RGBA(0, 0, 0, 0), ui.RGBA(0, 0, 0, 0.72), 180)
			}
			ui.Row(c).Absolute().Left(16).Right(16).Bottom(previewDockBottom).AlignItems(ui.Center).Gap(10).Children(func() {
				if w >= 460 {
					infoText := a.computerOSLabel(d, connected)
					if connected {
						if disp, ok := a.chosenDisplay(); ok && disp.Bounds.Width > 0 && disp.Bounds.Height > 0 {
							infoText = fmt.Sprintf("%s · %d × %d", tr("主显示器"), int(disp.Bounds.Width), int(disp.Bounds.Height))
						}
					}
					if infoText != "" {
						ui.Text(c, infoText).FontSize(12).FontWeight(500).FontFeatures("tnum").TextColor(ui.RGBA(255, 255, 255, 0.85)).SingleLine()
					}
				}
				ui.Spacer(c)
				if !connecting {
					vo := ui.ButtonBase(c.Key("dev-card-viewonly")).Height(previewActionH).Padding(0, 14).Radius(10).Shrink(0).
						Center().Label(tr("仅观看")).FocusRing(false)
					voBg := ui.RGBA(255, 255, 255, 0.14)
					if vo.Hovered() {
						voBg = ui.RGBA(255, 255, 255, 0.24)
					}
					vo.Background(voBg).Border(0.5, ui.RGBA(255, 255, 255, 0.20))
					vo.Children(func() {
						ui.Text(c, tr("仅观看")).FontSize(13).FontWeight(500).TextColor(ui.RGB(255, 255, 255)).SingleLine()
					})
					if vo.Clicked() {
						openDesktopMode(true)
					}
				}
				enterLabel := tr("进入桌面")
				if connecting {
					enterLabel = tr("正在连接…")
				}
				if previewAction(c, "dev-card-enter", "arrow.right", svgArrowRight, enterLabel, connecting, canvasHover).Clicked() && !connecting {
					openDesktopMode(false)
				}
			})
		})
		if backdrop.Clicked() && !connecting {
			openDesktopMode(false)
		}

		// Top-right multi-display segmented control when connected to a multi-monitor Mac.
		if connected && len(a.snapshot.Displays) > 1 {
			curDisp, _ := a.chosenDisplay()
			ui.Row(c).Absolute().Right(14).Top(14).Height(28).Padding(2).Radius(8).Gap(2).AlignItems(ui.Center).
				Background(ui.RGBA(18, 20, 26, 0.70)).Border(0.5, ui.RGBA(255, 255, 255, 0.14)).Children(func() {
				for idx, disp := range a.snapshot.Displays {
					disp := disp
					active := disp.DisplayID == curDisp.DisplayID
					lbl := fmt.Sprintf(tr("显示器 %d"), idx+1)
					seg := ui.ButtonBase(c.Key(fmt.Sprintf("dev-disp-%d", disp.DisplayID))).Height(24).Padding(0, 10).Radius(6).
						Center().Label(lbl).Selected(active).FocusRing(false)
					if active {
						seg.Background(ui.RGBA(255, 255, 255, 0.22))
					} else if seg.Hovered() {
						seg.Background(ui.RGBA(255, 255, 255, 0.10))
					}
					seg.Children(func() {
						col := ui.RGBA(255, 255, 255, 0.72)
						weight := 400
						if active {
							col = ui.RGB(255, 255, 255)
							weight = 600
						}
						ui.Text(c, lbl).FontSize(11.5).FontWeight(weight).FontFeatures("tnum").TextColor(col).SingleLine()
					})
					if seg.Clicked() && !active {
						a.selectedDisplayID = disp.DisplayID
						a.peekAt = time.Time{}
						a.maybeRequestScreenPeek(a.peekPixels(w, h, a.remoteScreenAspect(d.pc.ep, true, screen)))
					}
				}
			})
		}
	})
}

// previewBadge is the status pill in the preview's top-left corner.
func previewBadge(c *ui.Context, text string) {
	ui.Row(c).Absolute().Left(14).Top(14).Height(26).Padding(0, 10).Radius(8).Gap(6).AlignItems(ui.Center).
		Background(ui.RGBA(18, 20, 26, 0.68)).Border(0.5, ui.RGBA(255, 255, 255, 0.14)).Children(func() {
		ui.Box(c).Size(6, 6).Radius(3).Background(ui.Hex("#32D74B"))
		ui.Text(c, text).FontSize(11.5).FontWeight(500).FontFeatures("tnum").TextColor(ui.RGB(255, 255, 255)).SingleLine()
	})
}

const (
	previewDockBottom = 18 // the way in, from the preview's bottom edge
	previewActionH    = 40
)

// previewDock is where the preview's way in sits, locked (解锁并进入, the password) or not (进入桌面).
func previewDock(c *ui.Context, action func()) {
	ui.Row(c).Absolute().Left(0).Right(0).Bottom(previewDockBottom).Justify(ui.Center).AlignItems(ui.Center).Children(action)
}

// previewAction is the high-contrast white capsule that enters the computer; hot lights it from
// outside, as when the pointer is over the preview.
func previewAction(c *ui.Context, key, sym string, ic *ui.SVG, label string, busy, hot bool) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Height(previewActionH).Padding(0, 18).Radius(10).Gap(7).Shrink(0).
		AlignItems(ui.Center).Label(label).FocusRing(false)
	bg := ui.RGB(255, 255, 255)
	if (b.Hovered() || hot) && !busy {
		bg = ui.Hex("#F0F2F7")
	}
	b.Background(b.AnimateColor("enter-bg", bg, ui.Animation{Duration: 120 * time.Millisecond})).
		Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, 0.36))
	pose := ui.Pose{}
	if b.Pressed() {
		pose.Scale = 0.97
	} else if hot && !busy {
		pose.Scale = 1.015
	}
	b.AnimatePose(pose, ui.Snappy)
	b.Children(func() {
		if busy {
			ui.Spinner(c).Size(14, 14)
		}
		ui.Text(c, label).FontSize(13.5).FontWeight(600).TextColor(ui.Hex("#111216")).SingleLine()
		if !busy {
			sf(c, sym, ic, 13).Color(ui.Hex("#111216"))
		}
	})
	return b
}

func (a *App) renderLockedPreviewOverlay(
	c *ui.Context,
	d sideDevice,
	connected, connecting, opened bool,
	openDesktopMode func(viewOnly bool),
) {
	hostID := d.pc.id
	loginUser := a.peekUser[d.pc.ep]
	if connected {
		hostID = firstNonEmpty(a.snapshot.Host.HostID, hostID)
		loginUser = firstNonEmpty(a.snapshot.Host.LoginUser, loginUser)
	}
	a.renderMacLockOverlayBody(c, "dev-lock", true, d.name, hostID, loginUser, connecting, opened, func(pwd string) {
		if connected {
			a.wantDesktop = true
			if pwd != "" {
				a.unlockPasswordDraft = pwd
				a.SubmitUnlockWithDraft(false)
			} else {
				a.TriggerSavedUnlockNow()
			}
			return
		}
		// One-step connect + unlock + enter desktop: no second click or UI jump!
		if pwd != "" {
			a.pendingUnlockPwd = pwd
			a.pendingUnlockKeep = a.unlockSaveChecked
			a.unlockPasswordDraft = ""
		}
		openDesktopMode(false)
	}, func() {
		openDesktopMode(true)
	})
}

// renderStreamLockedOverlay draws the same native macOS frosted lock capsule directly over an open
// remote desktop/window stream whenever the remote Mac locks mid-session.
func (a *App) renderStreamLockedOverlay(c *ui.Context, opened bool) {
	h := a.snapshot.Host
	name := firstNonEmpty(h.Hostname, a.hostDisplayName())
	a.renderMacLockOverlayBody(c, "ds-lock", false, name, h.HostID, h.LoginUser, false, opened, func(pwd string) {
		if pwd != "" {
			a.unlockPasswordDraft = pwd
			a.SubmitUnlockWithDraft(false)
		} else {
			a.TriggerSavedUnlockNow()
		}
	}, func() {
		a.settings.ViewOnly = true
		a.saveSettings()
	})
}

// renderMacLockOverlayBody is the unified macOS Sonoma/Sequoia frosted lock screen overlay:
// auto-focused capsule input, inline circular → submit button, eye reveal toggle, wrong-password
// horizontal shake animation, and one-keystroke Return unlocking. docked puts the button or the
// password where the preview has 进入桌面; otherwise it is in the middle, under the title. opened is
// the moment after unlocking: the lock open, and nothing left to press.
func (a *App) renderMacLockOverlayBody(
	c *ui.Context,
	keyPrefix string,
	docked bool,
	hostName, hostID, loginUser string,
	connecting, opened bool,
	onSubmit func(pwd string),
	onViewOnly func(),
) {
	lockLayer(c, keyPrefix+"-layer", func() {
		a.renderMacLockOverlayContent(c, keyPrefix, docked, hostName, hostID, loginUser, connecting, opened, onSubmit, onViewOnly)
	})
}

func (a *App) renderMacLockOverlayContent(
	c *ui.Context,
	keyPrefix string,
	docked bool,
	hostName, hostID, loginUser string,
	connecting, opened bool,
	onSubmit func(pwd string),
	onViewOnly func(),
) {
	accent := ui.Hex("#0A84FF")

	autoUnlock, saved := false, false
	if hostID != "" && a.authStore != nil {
		autoUnlock, saved = a.authStore.GetUnlockMeta(hostID)
	}
	busy := connecting || a.unlockInProgress

	// Shakes when unlocking fails, as the macOS lock screen does.
	shakeX := float32(0)
	recentErr := false
	if !a.unlockErrAt.IsZero() {
		dt := time.Since(a.unlockErrAt)
		if dt < lockShakeTime && !c.Preferences().ReduceMotion {
			shakeX = lockShake(dt)
			c.AnimationFrame()
		}
		recentErr = dt < 3500*time.Millisecond
	}

	var action func() // the unlock button or the password capsule
	place := func(f func()) {
		if docked {
			action = f // after the column, at the bottom
			return
		}
		ui.Box(c).Margin(4, 0, 2, 0).Children(f)
	}
	padBottom := float32(24)
	if docked {
		padBottom = previewDockBottom + previewActionH + 8
	}
	ui.Column(c).Absolute().Left(0).Right(0).Top(0).Bottom(0).Padding(24, 24, padBottom, 24).
		AlignItems(ui.Center).Justify(ui.Center).Gap(10).Children(func() {
		// Frosted circular lock / user avatar badge.
		ui.Box(c).Size(56, 56).Radius(28).Center().
			Background(ui.RGBA(255, 255, 255, 0.14)).
			Border(1, ui.RGBA(255, 255, 255, 0.22)).
			Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, 0.30)).Children(func() {
			lockGlyph(c, keyPrefix+"-glyph", 22, ui.RGB(255, 255, 255), busy, opened)
		})

		title := tr("%s 已锁屏")
		if opened {
			title = tr("%s 已解锁")
		}
		ui.Text(c, fmt.Sprintf(title, hostName)).
			FontSize(18).FontWeight(600).TextColor(ui.RGB(255, 255, 255)).SingleLine()

		if opened { // as tall as what was here, so the lock stays where it is
			ui.Text(c, " ").FontSize(12).SingleLine()
			place(func() {
				if !docked {
					ui.Box(c).Height(previewActionH)
				}
			})
			ui.Box(c).Margin(2, 0, 0, 0).Padding(4, 8).Children(func() { ui.Text(c, " ").FontSize(11.5).SingleLine() })
			return
		}

		// Mode A: Password already saved — 1-click or Return to unlock & enter immediately.
		if saved && !a.unlockEditorOpen {
			sub := tr("已保存登录密码 · 按回车或点击即可解锁")
			if busy {
				if connecting {
					sub = tr("正在连接并自动解锁…")
				} else {
					sub = tr("正在唤醒并解锁远端 Mac…")
				}
			}
			if a.unlockBannerIsErr && a.unlockBannerMsg != "" && !busy {
				a.renderUnlockErrPill(c)
			} else {
				ui.Text(c, sub).FontSize(12).TextColor(ui.RGBA(255, 255, 255, 0.72)).SingleLine()
			}

			if !busy {
				c.OnShortcut(0, ui.KeyEnter, func() { onSubmit("") })
			}

			place(func() {
				label := tr("解锁并进入")
				if connecting {
					label = tr("正在连接…")
				} else if busy {
					label = tr("正在解锁…")
				}
				wrap := ui.Box(c.Key(keyPrefix + "-go-wrap"))
				if shakeX != 0 {
					wrap.AnimatePose(ui.Pose{X: shakeX}, ui.Animation{Duration: 16 * time.Millisecond})
				}
				wrap.Children(func() {
					if previewAction(c, keyPrefix+"-saved-go", "lock.open.fill", svgUnlock, label, busy, false).Clicked() && !busy {
						onSubmit("")
					}
				})
			})

			ui.Row(c).Gap(10).Margin(2, 0, 0, 0).AlignItems(ui.Center).Children(func() {
				if hostID != "" {
					au := autoUnlock
					chk := ui.ButtonBase(c.Key(keyPrefix+"-auto-chk")).Padding(4, 8).Radius(999).Gap(6).
						AlignItems(ui.Center).Label(tr("下次锁屏时自动解锁")).FocusRing(false)
					if chk.Hovered() {
						chk.Background(ui.RGBA(255, 255, 255, 0.08))
					}
					chk.Children(func() {
						boxBg := ui.RGBA(255, 255, 255, 0.16)
						if au {
							boxBg = accent
						}
						ui.Box(c).Size(14, 14).Radius(4).Center().Background(boxBg).Border(0.5, ui.RGBA(255, 255, 255, 0.32)).Children(func() {
							if au {
								sf(c, "checkmark", svgCheck, 9.5).Color(ui.RGB(255, 255, 255))
							}
						})
						ui.Text(c, tr("自动解锁")).FontSize(11.5).TextColor(ui.RGBA(255, 255, 255, 0.78)).SingleLine()
					})
					if chk.Clicked() {
						_ = a.authStore.SetAutoUnlock(hostID, !au)
					}
				}
				edit := ui.ButtonBase(c.Key(keyPrefix+"-edit")).Padding(4, 8).Radius(999).Label(tr("修改密码")).FocusRing(false)
				if edit.Hovered() {
					edit.Background(ui.RGBA(255, 255, 255, 0.08))
				}
				edit.Children(func() {
					ui.Text(c, tr("修改密码")).FontSize(11.5).TextColor(ui.RGBA(255, 255, 255, 0.78)).SingleLine()
				})
				if edit.Clicked() {
					a.unlockEditorOpen = true
					a.unlockPasswordDraft = ""
					a.unlockBannerMsg = ""
				}
				if onViewOnly != nil {
					vo := ui.ButtonBase(c.Key(keyPrefix+"-saved-vo")).Padding(4, 8).Radius(999).Label(tr("仅观看")).FocusRing(false)
					if vo.Hovered() {
						vo.Background(ui.RGBA(255, 255, 255, 0.08))
					}
					vo.Children(func() {
						ui.Text(c, tr("仅观看")).FontSize(11.5).TextColor(ui.RGBA(255, 255, 255, 0.78)).SingleLine()
					})
					if vo.Clicked() && !busy {
						onViewOnly()
					}
				}
			})
			return
		}

		// Mode B: Native macOS Lock-Screen Frosted Password Capsule (works before or after connecting!).
		if saved && a.unlockEditorOpen {
			c.OnShortcut(0, ui.KeyEscape, func() {
				a.unlockEditorOpen = false
				a.unlockPasswordDraft = ""
				a.unlockShowPwd = false
			})
		}

		if a.unlockBannerIsErr && a.unlockBannerMsg != "" {
			a.renderUnlockErrPill(c)
		} else {
			sub := tr("输入登录密码 · 按回车直接解锁进入桌面")
			if loginUser != "" {
				sub = fmt.Sprintf(tr("账户 %s · 按回车加密解锁并进入桌面"), loginUser)
			}
			if busy {
				if connecting {
					sub = tr("正在连接并发送加密解锁指令…")
				} else {
					sub = tr("正在唤醒并解锁远端 Mac…")
				}
			}
			ui.Text(c, sub).FontSize(12).TextColor(ui.RGBA(255, 255, 255, 0.72)).SingleLine()
		}

		place(func() {
			// The pill capsule itself (shakes horizontally on wrong password).
			hasText := len(a.unlockPasswordDraft) > 0
			submitted := false

			capsuleWrap := ui.Box(c.Key(keyPrefix + "-cap-wrap"))
			if shakeX != 0 {
				capsuleWrap.AnimatePose(ui.Pose{X: shakeX}, ui.Animation{Duration: 16 * time.Millisecond})
			}
			capsuleWrap.Children(func() {
				capRow := ui.Row(c.Key(keyPrefix+"-capsule")).Width(296).Height(previewActionH).Padding(0, 6, 0, 16).
					Radius(previewActionH / 2).Gap(4).AlignItems(ui.Center)
				focused := capRow.FocusWithin()
				capBg := ui.RGBA(255, 255, 255, 0.14)
				capBorder := ui.RGBA(255, 255, 255, 0.24)
				if focused {
					capBg = ui.RGBA(255, 255, 255, 0.20)
					capBorder = ui.Hex("#4DA3FF")
				}
				if recentErr && a.unlockBannerIsErr {
					capBorder = ui.Hex("#FF6961")
				}
				capRow.Background(capRow.AnimateColor("cap-bg", capBg, ui.Animation{Duration: 120 * time.Millisecond})).
					Border(1.5, capRow.AnimateColor("cap-bd", capBorder, ui.Animation{Duration: 120 * time.Millisecond})).
					Shadow(0, 8, 24, 0, ui.RGBA(0, 0, 0, 0.28))

				capRow.Children(func() {
					in := ui.TextInput(c.Key(keyPrefix+"-pwd"), &a.unlockPasswordDraft).
						Placeholder(tr("输入密码…")).
						PlaceholderColor(ui.RGBA(255, 255, 255, 0.46)).
						TextColor(ui.RGB(255, 255, 255)).
						FontSize(14).
						Autocorrect(false).
						Capitalize(ui.CapitalizeNone).
						ReturnKey(ui.ReturnDone).
						Background(ui.Transparent).
						Border(0, ui.Transparent).
						FocusRing(false).
						Grow(1).MinWidth(0).Height(36)
					if !a.unlockShowPwd {
						in.Password()
					}
					in.AutoFocus()
					if in.Submitted() && hasText && !busy {
						submitted = true
					}

					// Show / hide password eye button inside the capsule (keeps focus on the input!).
					if hasText && !busy {
						eye := ui.ButtonBase(c.Key(keyPrefix+"-eye")).Size(28, 28).Radius(14).Shrink(0).Center().
							KeepFocus().FocusRing(false).Label(tr("显示密码"))
						if eye.Hovered() {
							eye.Background(ui.RGBA(255, 255, 255, 0.12))
						}
						eye.Children(func() {
							if a.unlockShowPwd {
								sf(c, "eye.slash", svgEyeSlash, 13).Color(ui.RGBA(255, 255, 255, 0.78))
							} else {
								sf(c, "eye", svgEye, 13).Color(ui.RGBA(255, 255, 255, 0.68))
							}
						})
						if eye.Clicked() {
							a.unlockShowPwd = !a.unlockShowPwd
						}
					}

					// Inline circular → submit button (lights up blue as soon as 1+ chars are typed!).
					goBtn := ui.ButtonBase(c.Key(keyPrefix+"-go")).Size(30, 30).Radius(15).Shrink(0).Center().
						KeepFocus().FocusRing(false).Label(tr("解锁并进入 →"))
					goBg := ui.RGBA(255, 255, 255, 0.12)
					arrowCol := ui.RGBA(255, 255, 255, 0.42)
					if busy {
						goBg = accent
					} else if hasText {
						goBg = accent
						if goBtn.Hovered() {
							goBg = ui.Hex("#2997FF")
						}
						arrowCol = ui.RGB(255, 255, 255)
					}
					goBtn.Background(goBtn.AnimateColor("go-bg", goBg, ui.Animation{Duration: 120 * time.Millisecond}))
					gPose := ui.Pose{}
					if goBtn.Pressed() && hasText && !busy {
						gPose.Scale = 0.90
					}
					goBtn.AnimatePose(gPose, ui.Snappy)
					goBtn.Children(func() {
						if busy {
							ui.Spinner(c).Size(14, 14)
						} else {
							sf(c, "arrow.right", svgArrowRight, 13.5).Color(arrowCol)
						}
					})
					if goBtn.Clicked() && hasText && !busy {
						submitted = true
					}
				})
			})

			if submitted {
				pwd := a.unlockPasswordDraft
				a.unlockBannerIsErr = false
				a.unlockBannerMsg = ""
				onSubmit(pwd)
			}
		})

		// Quiet bottom option strip: 记住并自动解锁 · 仅观看 · (取消)
		ui.Row(c).Gap(10).Margin(2, 0, 0, 0).AlignItems(ui.Center).Children(func() {
			chk := ui.ButtonBase(c.Key(keyPrefix+"-save-chk")).Padding(4, 8).Radius(999).Gap(6).
				KeepFocus().AlignItems(ui.Center).Label(tr("下次锁屏时自动解锁")).FocusRing(false)
			if chk.Hovered() {
				chk.Background(ui.RGBA(255, 255, 255, 0.08))
			}
			chk.Children(func() {
				boxBg := ui.RGBA(255, 255, 255, 0.16)
				if a.unlockSaveChecked {
					boxBg = accent
				}
				ui.Box(c).Size(14, 14).Radius(4).Center().Background(boxBg).Border(0.5, ui.RGBA(255, 255, 255, 0.32)).Children(func() {
					if a.unlockSaveChecked {
						sf(c, "checkmark", svgCheck, 9.5).Color(ui.RGB(255, 255, 255))
					}
				})
				ui.Text(c, tr("下次锁屏时自动解锁")).FontSize(11.5).TextColor(ui.RGBA(255, 255, 255, 0.78)).SingleLine()
			})
			if chk.Clicked() {
				a.unlockSaveChecked = !a.unlockSaveChecked
			}

			if onViewOnly != nil {
				vo := ui.ButtonBase(c.Key(keyPrefix+"-pwd-vo")).Padding(4, 8).Radius(999).
					Label(tr("仅观看")).FocusRing(false)
				if vo.Hovered() {
					vo.Background(ui.RGBA(255, 255, 255, 0.08))
				}
				vo.Children(func() {
					ui.Text(c, tr("仅观看")).FontSize(11.5).TextColor(ui.RGBA(255, 255, 255, 0.78)).SingleLine()
				})
				if vo.Clicked() && !busy {
					onViewOnly()
				}
			}

			if saved && a.unlockEditorOpen {
				cancel := ui.ButtonBase(c.Key(keyPrefix+"-cancel")).Padding(4, 8).Radius(999).
					Label(tr("取消")).FocusRing(false)
				if cancel.Hovered() {
					cancel.Background(ui.RGBA(255, 255, 255, 0.08))
				}
				cancel.Children(func() {
					ui.Text(c, tr("取消")).FontSize(11.5).TextColor(ui.RGBA(255, 255, 255, 0.72)).SingleLine()
				})
				if cancel.Clicked() {
					a.unlockEditorOpen = false
					a.unlockPasswordDraft = ""
					a.unlockShowPwd = false
				}
			}
		})
	})
	if action != nil {
		previewDock(c, action)
	}
}

// renderUnlockErrPill says on the lock overlay why the last unlock failed.
func (a *App) renderUnlockErrPill(c *ui.Context) {
	ui.Row(c).Padding(3, 10).Radius(999).Background(ui.RGBA(255, 69, 58, 0.22)).
		Border(0.5, ui.RGBA(255, 105, 97, 0.42)).Children(func() {
		ui.Text(c, a.unlockBannerMsg).FontSize(11.5).FontWeight(500).TextColor(ui.Hex("#FF9F96")).SingleLine()
	})
}

// renderUnlockSetupSheet lets the user pre-save or update the remote Mac's login password from
// 电源 ▾ › 设置免密解锁… even while the remote Mac is unlocked.
func (a *App) renderUnlockSetupSheet(c *ui.Context) {
	if !a.unlockSheetOpen || a.conn == nil {
		return
	}
	t := c.Theme()
	h := a.snapshot.Host
	note := tr("密码经端到端加密发给那台 Mac 校验并加密封存，本机只留开启它的密钥。之后锁屏时会自动点亮并解锁。")
	if h.LoginUser != "" {
		note = fmt.Sprintf(tr("输入账户「%s」的登录密码。密码加密封存在那台 Mac 上，本机只留开启它的密钥。"), h.LoginUser)
	}
	macDialog(c, &a.unlockSheetOpen, tr("免密自动解锁"), note, func() {
		if a.unlockBannerIsErr && a.unlockBannerMsg != "" {
			ui.Text(c, a.unlockBannerMsg).FontSize(12).TextColor(t.Danger)
		}
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			in := macField(c, ui.TextInput(c.Key("sheet-ulk-pwd"), &a.unlockPasswordDraft).
				Placeholder(tr("输入登录密码…")).Autocorrect(false).Capitalize(ui.CapitalizeNone).
				ReturnKey(ui.ReturnDone)).Height(32).Grow(1)
			if !a.unlockShowPwd {
				in.Password()
			}
			in.AutoFocus()
			eye := ui.ButtonBase(c.Key("sheet-ulk-eye")).Size(30, 30).Radius(6).Center().
				KeepFocus().FocusRing(false).Label(tr("显示密码"))
			if eye.Hovered() {
				eye.Background(t.Text.Alpha(0.06))
			}
			eye.Children(func() {
				if a.unlockShowPwd {
					sf(c, "eye.slash", svgEyeSlash, 14).Color(t.TextMuted)
				} else {
					sf(c, "eye", svgEye, 14).Color(t.TextMuted)
				}
			})
			if eye.Clicked() {
				a.unlockShowPwd = !a.unlockShowPwd
			}
			if in.Submitted() && a.unlockPasswordDraft != "" && !a.unlockInProgress {
				a.unlockSaveChecked = true
				a.SubmitUnlockWithDraft(true)
			}
		})
		ui.Row(c).FillWidth().Gap(8).Margin(6, 0, 0, 0).AlignItems(ui.Center).Children(func() {
			ui.Spacer(c)
			if macButton(c.Key("sheet-ulk-cancel"), tr("取消"), false).Clicked() {
				a.unlockSheetOpen = false
				a.unlockPasswordDraft = ""
			}
			lbl := tr("验证并保存")
			if a.unlockInProgress {
				lbl = tr("正在校验…")
			}
			if macButton(c.Key("sheet-ulk-ok"), lbl, true).Disabled(a.unlockPasswordDraft == "" || a.unlockInProgress).Clicked() {
				a.unlockSaveChecked = true
				a.SubmitUnlockWithDraft(true)
			}
		})
	})
}

func (a *App) renderPreviewFootStrip(c *ui.Context, w float32, connected bool) {
	t := c.Theme()
	button := func(key, sym string, ic *ui.SVG, label string) bool {
		b := ui.ButtonBase(c.Key(key)).Padding(3, 8).Radius(6).Gap(5).Shrink(0).
			AlignItems(ui.Center).Label(label).FocusRing(false)
		if b.Hovered() {
			b.Background(t.Text.Alpha(0.06))
		}
		b.Children(func() {
			sf(c, sym, ic, 11).Color(t.TextMuted)
			ui.Text(c, label).FontSize(11.5).TextColor(t.Text.Alpha(0.78)).SingleLine()
		})
		return b.Clicked()
	}
	ui.Row(c).Width(w).Padding(4, 6).Gap(10).AlignItems(ui.Center).Children(func() {
		if connected {
			ui.Text(c, tr("将文件拖入上方画面可直接发到远端")).FontSize(11.5).TextColor(t.TextMuted).Grow(1).MinWidth(0).SingleLine()
			if button("dev-foot-clip", "doc.on.clipboard", svgClipboard, tr("发送剪贴板")) {
				a.PushClipboardToRemote()
				c.Toast(tr("已把本机剪贴板发到电脑"))
			}
		} else {
			ui.Text(c, fmt.Sprintf(tr("快捷键 %s–%s 快速切换在线电脑"), keyLabel("1"), keyLabel("9"))).FontSize(11.5).TextColor(t.TextMuted).Grow(1).MinWidth(0).SingleLine()
		}
	})
}

// MARK: - Overview Sections (活动终端 / 常用窗口)

func overviewSectionBtn(c *ui.Context, key, label string) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).Height(28).Padding(0, 10).Radius(8).Gap(5).Shrink(0).
		AlignItems(ui.Center).Label(label).FocusRing(false)
	bg := t.Text.Alpha(0.055)
	border := t.Text.Alpha(0.10)
	if t.Dark {
		bg = ui.RGBA(255, 255, 255, 0.055)
		border = ui.RGBA(255, 255, 255, 0.10)
	}
	if b.Hovered() {
		bg = t.Text.Alpha(0.10)
	}
	b.Background(bg).Border(0.5, border)
	b.Children(func() {
		sf(c, "plus", svgPlus, 11).Color(t.TextMuted)
		ui.Text(c, label).FontSize(12).FontWeight(500).TextColor(t.Text.Alpha(0.88)).SingleLine()
	})
	return b
}

func overviewSectionHeader(c *ui.Context, title string, count int, action func()) {
	t := c.Theme()
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
		ui.Text(c, title).FontSize(13.5).FontWeight(600).SingleLine()
		if count > 0 {
			ui.Box(c).Height(19).Padding(0, 6).Radius(5).Center().Background(t.Text.Alpha(0.065)).Children(func() {
				ui.Text(c, strconv.Itoa(count)).FontSize(11).FontFeatures("tnum").TextColor(t.TextMuted).SingleLine()
			})
		}
		ui.Spacer(c)
		if action != nil {
			action()
		}
	})
}

func (a *App) renderOverviewTerminalsSection(c *ui.Context, d sideDevice, width float32, connected, connecting bool, openSubpage func(navPage)) {
	t := c.Theme()
	var running []protocol.TermSessionInfo
	if connected {
		for _, s := range a.snapshot.Sessions {
			if s.Running {
				running = append(running, s)
			}
		}
	}
	ui.Column(c).FillWidth().AlignItems(ui.Center).Children(func() {
		ui.Column(c).Width(width).Gap(10).Children(func() {
			overviewSectionHeader(c, tr("活动终端"), len(running), func() {
				if overviewSectionBtn(c, "ov-new-term", tr("新建终端")).Clicked() && !connecting {
					if connected {
						a.page = navTerminals
						a.createAndOpenTerm("shell", tr("终端"))
					} else {
						openSubpage(navTerminals)
					}
				}
			})

			if len(running) == 0 {
				bg := ui.Hex("#FFFFFF")
				border := ui.RGBA(0, 0, 0, 0.08)
				if t.Dark {
					bg = ui.RGBA(255, 255, 255, 0.035)
					border = ui.RGBA(255, 255, 255, 0.08)
				}
				hint := tr("连上后可在这里查看或新建远程终端")
				if connected {
					hint = tr("暂无活动终端，点击右上角「新建终端」快速开启")
				}
				ui.Row(c).FillWidth().Padding(12, 14).Radius(12).Gap(10).AlignItems(ui.Center).
					Background(bg).Border(0.5, border).Children(func() {
					sf(c, "apple.terminal", svgTerminal, 14).Color(t.TextMuted)
					ui.Text(c, hint).FontSize(12).TextColor(t.TextMuted).Grow(1).MinWidth(0).SingleLine()
				})
				return
			}

			cols := 2
			if width < 480 {
				cols = 1
			}
			shown := running
			if len(shown) > 4 {
				shown = shown[:4]
			}
			for i := 0; i < len(shown); i += cols {
				ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Stretch).Children(func() {
					for j := 0; j < cols; j++ {
						if i+j < len(shown) {
							a.renderTerminalOverviewCard(c, shown[i+j])
						} else {
							ui.Box(c).Grow(1).Basis(0)
						}
					}
				})
			}
		})
	})
}

func (a *App) renderTerminalOverviewCard(c *ui.Context, s protocol.TermSessionInfo) {
	t := c.Theme()
	title := firstNonEmpty(s.Title, s.Command, tr("终端"))
	cwd := shortHomePath(s.Cwd)

	bg := ui.Hex("#FFFFFF")
	border := ui.RGBA(0, 0, 0, 0.08)
	if t.Dark {
		bg = ui.RGBA(255, 255, 255, 0.04)
		border = ui.RGBA(255, 255, 255, 0.09)
	}
	card := ui.ButtonBase(c.Key("ov-term-"+s.SessionID)).Grow(1).Basis(0).MinWidth(0).Radius(12).Clip().
		Label(title).Tooltip(title).FocusRing(false)
	if card.Hovered() {
		border = macAccent(t).Alpha(0.5)
	}
	card.Background(bg).Border(0.5, border)
	card.Children(func() {
		ui.Column(c).FillWidth().Children(func() {
			// Card Header
			ui.Row(c).FillWidth().Height(34).Padding(0, 12).Gap(7).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(6.5, 6.5).Radius(3.25).Shrink(0).Background(t.Success)
				ui.Text(c, title).FontSize(12).FontWeight(600).Grow(1).MinWidth(0).SingleLine()
				if st := a.termShown(s); st != aiNone && st != aiIdle {
					col := st.color(t)
					ui.Box(c).Padding(1, 6).Radius(5).Shrink(0).Background(col.Alpha(0.14)).Children(func() {
						ui.Text(c, st.text()).FontSize(10).FontWeight(600).TextColor(col).SingleLine()
					})
				} else if cwd != "" {
					ui.Text(c, cwd).FontSize(11).Font("monospace").TextColor(t.TextMuted).Shrink(1).SingleLine().TruncateMiddle()
				}
			})
			ui.Box(c).FillWidth().Height(0.5).Background(t.Text.Alpha(0.08))
			// Compact Dark Terminal Preview Body
			ui.Column(c).FillWidth().Height(66).Padding(9, 12).Gap(4).Background(ui.Hex("#111318")).Children(func() {
				prompt := "$ " + firstNonEmpty(s.Command, "shell")
				if cwd != "" {
					prompt = cwd + " > " + firstNonEmpty(s.Command, "")
				}
				ui.Text(c, prompt).FontSize(11).Font("monospace").TextColor(ui.RGBA(215, 222, 236, 0.72)).SingleLine()
				sub := tr("运行中 · 点击进入终端")
				if s.Clients > 0 {
					sub = fmt.Sprintf(tr("运行中 · %d 个连接"), s.Clients)
				}
				ui.Text(c, sub).FontSize(11).Font("monospace").TextColor(ui.Hex("#7FD69B")).SingleLine()
			})
		})
	})
	if card.Clicked() {
		a.page = navTerminals
		a.attachRemoteTerm(s.SessionID, title)
	}
}

func (a *App) renderOverviewWindowsSection(c *ui.Context, d sideDevice, width float32, connected, connecting bool) {
	t := c.Theme()
	var pinnedWins []appWinItem
	if connected {
		pinnedWins = a.pinnedOpenWindows(a.snapshot)
	}
	ui.Column(c).FillWidth().AlignItems(ui.Center).Children(func() {
		ui.Column(c).Width(width).Gap(10).Children(func() {
			overviewSectionHeader(c, tr("常用窗口"), len(pinnedWins), func() {
				addBtn := overviewSectionBtn(c, "ov-add-win", tr("添加窗口"))
				if connected {
					addBtn.Menu(func(m *ui.Menu) { a.buildAddWindowMenu(m) })
				} else if addBtn.Clicked() && !connecting {
					a.wantStayOnDevice = true
					a.openComputer(d.pc, true)
					a.page = navDevices
				}
			})

			if len(pinnedWins) == 0 {
				bg := ui.Hex("#FFFFFF")
				border := ui.RGBA(0, 0, 0, 0.08)
				if t.Dark {
					bg = ui.RGBA(255, 255, 255, 0.035)
					border = ui.RGBA(255, 255, 255, 0.08)
				}
				ui.Row(c).FillWidth().Padding(12, 14).Radius(12).Gap(10).AlignItems(ui.Center).
					Background(bg).Border(0.5, border).Children(func() {
					sf(c, "macwindow", svgWindow, 14).Color(t.TextMuted)
					ui.Text(c, tr("将常用电脑窗口固定在这里，一键独立打开")).FontSize(12).TextColor(t.TextMuted).Grow(1).MinWidth(0).SingleLine()
				})
				return
			}

			hostID := a.snapshot.Host.HostID
			cols := 2
			if width < 480 {
				cols = 1
			}
			for i := 0; i < len(pinnedWins); i += cols {
				ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Stretch).Children(func() {
					for j := 0; j < cols; j++ {
						if i+j < len(pinnedWins) {
							a.renderWindowOverviewCard(c, hostID, pinnedWins[i+j], pinnedWins)
						} else {
							ui.Box(c).Grow(1).Basis(0)
						}
					}
				})
			}
		})
	})
}

func (a *App) renderWindowOverviewCard(c *ui.Context, hostID string, it appWinItem, all []appWinItem) {
	t := c.Theme()
	win, app := *it.win, it.app
	subtitle := cleanWindowTitle(win.Title)
	if strings.EqualFold(subtitle, cleanWindowTitle(app.Name)) {
		subtitle = ""
	}
	bg := ui.Hex("#FFFFFF")
	border := ui.RGBA(0, 0, 0, 0.08)
	if t.Dark {
		bg = ui.RGBA(255, 255, 255, 0.04)
		border = ui.RGBA(255, 255, 255, 0.09)
	}
	card := ui.ButtonBase(c.Key(fmt.Sprintf("ov-win-%d", win.WindowID))).Grow(1).Basis(0).MinWidth(0).
		Height(52).Padding(0, 12).Radius(12).Gap(10).AlignItems(ui.Center).
		Label(app.Name).Tooltip(windowMenuLabel(app, win)).FocusRing(false)
	if card.Hovered() {
		border = macAccent(t).Alpha(0.5)
	}
	card.Background(bg).Border(0.5, border)
	card.ContextMenu(func(m *ui.Menu) {
		if m.Item(tr("打开窗口")).Chosen() {
			a.openWindowStreamWithMode(win, ConvertColumnSlice)
		}
		m.Separator()
		if m.Item(tr("移除快捷入口")).Danger().Chosen() {
			a.togglePinnedWindow(hostID, app, win)
		}
	})
	card.Children(func() {
		ui.Box(c).Size(28, 28).Radius(7).Shrink(0).Center().Background(t.Text.Alpha(0.06)).Children(func() {
			a.renderAppIcon(c, app, 20)
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			ui.Text(c, app.Name).FontSize(12.5).FontWeight(500).SingleLine()
			if subtitle != "" {
				ui.Text(c, subtitle).FontSize(11).TextColor(t.TextMuted).SingleLine()
			}
		})
		if st := a.windowShown(win); st != aiNone && st != aiIdle {
			col := st.color(t)
			ui.Box(c).Padding(1.5, 6).Radius(6).Shrink(0).Background(col.Alpha(0.14)).Children(func() {
				ui.Text(c, st.text()).FontSize(10.5).FontWeight(600).TextColor(col).SingleLine()
			})
		} else {
			ui.Text(c, tr("进入 →")).FontSize(11.5).TextColor(t.TextMuted).Shrink(0).SingleLine()
		}
	})
	if card.Clicked() {
		a.openWindowStreamWithMode(win, ConvertColumnSlice)
	}
}

// MARK: - Right Rail Cards (会话 / 工具 / 连接)

func railCard(c *ui.Context, children func()) {
	t := c.Theme()
	bg := ui.Hex("#FFFFFF")
	border := ui.RGBA(0, 0, 0, 0.08)
	if t.Dark {
		bg = ui.RGBA(255, 255, 255, 0.042)
		border = ui.RGBA(255, 255, 255, 0.08)
	}
	ui.Column(c).FillWidth().Padding(8, 9).Radius(12).Background(bg).Border(0.5, border).Gap(2).Children(children)
}

func pinnedWindowMatches(pw PinnedWindow, hostID string, app protocol.AppEntry, win protocol.WindowInfo) bool {
	if pw.HostID != "" && hostID != "" && pw.HostID != hostID {
		return false
	}
	if pw.WindowID != 0 && pw.WindowID == win.WindowID {
		return true
	}
	if pw.AppID == "" || pw.AppID != app.ID {
		return false
	}
	t := cleanWindowTitle(win.Title)
	return pw.Title == "" || pw.Title == t || len(app.Windows) == 1
}

func (a *App) isWindowPinned(hostID string, app protocol.AppEntry, win protocol.WindowInfo) bool {
	for _, pw := range a.settings.PinnedWindows {
		if pinnedWindowMatches(pw, hostID, app, win) {
			return true
		}
	}
	return false
}

func (a *App) togglePinnedWindow(hostID string, app protocol.AppEntry, win protocol.WindowInfo) {
	kept := make([]PinnedWindow, 0, len(a.settings.PinnedWindows))
	removed := false
	for _, pw := range a.settings.PinnedWindows {
		if pinnedWindowMatches(pw, hostID, app, win) {
			removed = true
			continue
		}
		kept = append(kept, pw)
	}
	if !removed {
		kept = append(kept, PinnedWindow{
			HostID:   hostID,
			WindowID: win.WindowID,
			AppID:    app.ID,
			AppName:  app.Name,
			Title:    cleanWindowTitle(win.Title),
		})
	}
	a.settings.PinnedWindows = kept
	a.saveSettings()
}

// pinnedOpenWindows returns only the currently open windows that the user manually added via + 添加窗口…
func (a *App) pinnedOpenWindows(snap protocol.StateSnapshot) []appWinItem {
	if len(a.settings.PinnedWindows) == 0 {
		return nil
	}
	hostID := snap.Host.HostID
	var out []appWinItem
	for _, app := range snap.Apps {
		if app.Category == protocol.CategoryTerminal {
			continue
		}
		for _, w := range app.Windows {
			if a.isWindowPinned(hostID, app, w) {
				cp := w
				out = append(out, appWinItem{app: app, win: &cp})
			}
		}
	}
	return out
}

func windowMenuLabel(app protocol.AppEntry, win protocol.WindowInfo) string {
	clean := cleanWindowTitle(win.Title)
	if clean != "" && !strings.EqualFold(clean, cleanWindowTitle(app.Name)) {
		return app.Name + " — " + clean
	}
	return app.Name
}

func (a *App) buildAddWindowMenu(m *ui.Menu) {
	hostID := a.snapshot.Host.HostID
	var items []appWinItem
	for _, cat := range []protocol.AppCategory{protocol.CategoryAICoding, protocol.CategoryGeneral} {
		for _, app := range a.snapshot.Apps {
			if app.Category != cat {
				continue
			}
			for _, w := range app.Windows {
				cp := w
				items = append(items, appWinItem{app: app, win: &cp})
			}
		}
	}
	if len(items) == 0 {
		m.Item(tr("电脑上当前没有打开的窗口")).Disabled(true)
		return
	}
	lastAI := items[0].app.Category == protocol.CategoryAICoding
	for i, it := range items {
		win, app := *it.win, it.app
		isAI := app.Category == protocol.CategoryAICoding
		if i > 0 && lastAI && !isAI {
			m.Separator()
		}
		lastAI = isAI
		pinned := a.isWindowPinned(hostID, app, win)
		if m.Item(windowMenuLabel(app, win)).Checked(pinned).Chosen() {
			a.togglePinnedWindow(hostID, app, win)
		}
	}
}

func (a *App) renderSessionsRailCard(c *ui.Context, d sideDevice, connected, connecting bool, openSubpage func(navPage)) {
	t := c.Theme()
	railCard(c, func() {
		ui.Text(c, tr("会话")).FontSize(12).FontWeight(600).TextColor(t.TextMuted).Padding(2, 6, 4, 6)

		count := 0
		if connected {
			hostID := a.snapshot.Host.HostID
			pinnedWins := a.pinnedOpenWindows(a.snapshot)
			for _, it := range pinnedWins {
				count++
				win, app := *it.win, it.app
				label := app.Name
				if clean := cleanWindowTitle(win.Title); clean != "" && !strings.EqualFold(clean, cleanWindowTitle(app.Name)) && countAppWindows(pinnedWins, app.ID) > 1 {
					label = app.Name + " — " + clean
				}
				row := ui.ButtonBase(c.Key(fmt.Sprintf("rail-pin-%d", win.WindowID))).FillWidth().Height(34).Padding(0, 6).Radius(8).Gap(8).
					AlignItems(ui.Center).Label(label).Tooltip(windowMenuLabel(app, win)).FocusRing(false)
				if row.Hovered() {
					row.Background(t.Text.Alpha(0.05))
				}
				row.ContextMenu(func(m *ui.Menu) {
					if m.Item(tr("打开窗口")).Chosen() {
						a.openWindowStreamWithMode(win, ConvertColumnSlice)
					}
					m.Separator()
					if m.Item(tr("移除快捷入口")).Danger().Chosen() {
						a.togglePinnedWindow(hostID, app, win)
					}
				})
				row.Children(func() {
					ui.Box(c).Size(20, 20).Shrink(0).Center().Children(func() { a.renderAppIcon(c, app, 18) })
					ui.Text(c, label).FontSize(12.5).FontWeight(500).Grow(1).MinWidth(0).SingleLine()
					if st := a.windowShown(win); st != aiNone && st != aiIdle {
						col := st.color(t)
						ui.Box(c).Padding(1.5, 6).Radius(6).Shrink(0).Background(col.Alpha(0.14)).Children(func() {
							ui.Text(c, st.text()).FontSize(10.5).FontWeight(600).TextColor(col).SingleLine()
						})
					}
					sf(c, "chevron.right", svgChevronRight, 10).Color(t.TextMuted)
				})
				if row.Clicked() {
					a.openWindowStreamWithMode(win, ConvertColumnSlice)
				}
			}
			for _, s := range a.snapshot.Sessions {
				if !s.Running || count >= 6 {
					continue
				}
				count++
				s := s
				title := firstNonEmpty(s.Title, s.Command, tr("终端"))
				label := title
				if cwd := shortHomePath(s.Cwd); cwd != "" && !strings.Contains(label, cwd) {
					label = title + " · " + cwd
				}
				row := ui.ButtonBase(c.Key("rail-term-"+s.SessionID)).FillWidth().Height(34).Padding(0, 6).Radius(8).Gap(8).
					AlignItems(ui.Center).Label(label).Tooltip(label).FocusRing(false)
				if row.Hovered() {
					row.Background(t.Text.Alpha(0.05))
				}
				row.Children(func() {
					ui.Box(c).Size(20, 20).Radius(5).Shrink(0).Center().Background(t.Text.Alpha(0.07)).Children(func() {
						sf(c, "apple.terminal", svgTerminal, 12).Color(t.Text.Alpha(0.8))
					})
					ui.Text(c, label).FontSize(12.5).FontWeight(500).Grow(1).MinWidth(0).SingleLine()
					st := a.termShown(s)
					if st != aiNone && st != aiIdle {
						col := st.color(t)
						ui.Box(c).Padding(1.5, 6).Radius(6).Shrink(0).Background(col.Alpha(0.14)).Children(func() {
							ui.Text(c, st.text()).FontSize(10.5).FontWeight(600).TextColor(col).SingleLine()
						})
					}
					sf(c, "chevron.right", svgChevronRight, 10).Color(t.TextMuted)
				})
				if row.Clicked() {
					a.page = navTerminals
					a.attachRemoteTerm(s.SessionID, title)
				}
			}
		}

		if count == 0 {
			hint := tr("连上后可新建终端或添加窗口")
			if connected {
				hint = tr("按需新建终端或添加常用窗口")
			}
			ui.Text(c, hint).FontSize(11.5).TextColor(t.TextMuted).Padding(4, 6)
		}

		ui.Box(c).FillWidth().Height(0.5).Margin(2, 6).Background(t.Text.Alpha(0.07))
		newBtn := ui.ButtonBase(c.Key("rail-new-term")).FillWidth().Height(31).Padding(0, 6).Radius(8).Gap(7).
			AlignItems(ui.Center).Label(tr("新建终端")).FocusRing(false)
		if newBtn.Hovered() {
			newBtn.Background(t.Text.Alpha(0.05))
		}
		newBtn.Children(func() {
			sf(c, "plus", svgPlus, 12).Color(t.TextMuted)
			ui.Text(c, tr("新建终端")).FontSize(12.5).FontWeight(500).TextColor(t.Text.Alpha(0.85)).Grow(1).SingleLine()
			if connected && len(a.snapshot.Sessions) > 0 {
				ui.Text(c, strconv.Itoa(len(a.snapshot.Sessions))).FontSize(11).FontFeatures("tnum").TextColor(t.TextMuted).SingleLine()
			}
		})
		if newBtn.Clicked() && !connecting {
			if connected {
				a.page = navTerminals
				a.createAndOpenTerm("shell", tr("终端"))
			} else {
				openSubpage(navTerminals)
			}
		}

		if !d.pc.server {
			addWin := ui.ButtonBase(c.Key("rail-add-win")).FillWidth().Height(31).Padding(0, 6).Radius(8).Gap(7).
				AlignItems(ui.Center).Label(tr("添加窗口…")).FocusRing(false)
			if addWin.Hovered() {
				addWin.Background(t.Text.Alpha(0.05))
			}
			addWin.Children(func() {
				sf(c, "plus", svgPlus, 12).Color(t.TextMuted)
				ui.Text(c, tr("添加窗口…")).FontSize(12.5).FontWeight(500).TextColor(t.Text.Alpha(0.85)).Grow(1).SingleLine()
			})
			if connected {
				addWin.Menu(func(m *ui.Menu) { a.buildAddWindowMenu(m) })
			} else if addWin.Clicked() && !connecting {
				a.wantStayOnDevice = true
				a.openComputer(d.pc, true)
				a.page = navDevices
			}
		}
	})
}

// renderToolsRailCard is 工具: 发送文件 (sendFiles). 聊天, 文件 and 端口转发 are in the header's tabs.
func (a *App) renderToolsRailCard(c *ui.Context, connecting bool, sendFiles func()) {
	t := c.Theme()
	railCard(c, func() {
		ui.Text(c, tr("工具")).FontSize(12).FontWeight(600).TextColor(t.TextMuted).Padding(2, 6, 4, 6)

		label := tr("发送文件")
		b := ui.ButtonBase(c.Key("rail-tool-send")).FillWidth().Height(33).Padding(0, 6).Radius(8).Gap(8).
			AlignItems(ui.Center).Label(label).FocusRing(false)
		if b.Hovered() {
			b.Background(t.Text.Alpha(0.05))
		}
		b.Children(func() {
			ui.Box(c).Size(18, 18).Shrink(0).Center().Children(func() {
				sf(c, "square.and.arrow.up", svgUpload, 13.5).Color(t.Text.Alpha(0.75))
			})
			ui.Text(c, label).FontSize(12.5).FontWeight(500).TextColor(t.Text.Alpha(0.92)).Grow(1).MinWidth(0).SingleLine()
			sf(c, "chevron.right", svgChevronRight, 10).Color(t.TextMuted)
		})
		if b.Clicked() && !connecting {
			sendFiles()
		}
	})
}

func (a *App) renderConnectionRailCard(c *ui.Context, d sideDevice, connected bool) {
	t := c.Theme()
	railCard(c, func() {
		grade, gradeCol := tr("待连接"), t.TextMuted
		if connected {
			switch {
			case a.rttMs <= 35:
				grade, gradeCol = tr("优"), t.Success
			case a.rttMs <= 110:
				grade, gradeCol = tr("良"), macAccent(t)
			default:
				grade, gradeCol = tr("弱"), t.Warning
			}
		}
		ui.Row(c).FillWidth().Padding(2, 6, 4, 6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tr("连接")).FontSize(12).FontWeight(600).TextColor(t.TextMuted).SingleLine()
			ui.Spacer(c)
			ui.Box(c).Padding(1, 6).Radius(5).Background(gradeCol.Alpha(0.14)).Children(func() {
				ui.Text(c, grade).FontSize(10.5).FontWeight(600).TextColor(gradeCol).SingleLine()
			})
			ui.Box(c).Width(8)
			a.renderLatencySparkline(c, connected)
		})

		routeVal := a.computerRouteSummary(d, connected)
		if connected && a.rtcConnected && !a.settings.ForceTCP && !strings.Contains(routeVal, "P2P") && a.conn.Route() != "tailnet" {
			routeVal += " P2P"
		}
		rttVal := "—"
		if connected && a.rttMs > 0 {
			rttVal = fmt.Sprintf("%d ms", a.rttMs)
		} else if connected {
			rttVal = "< 1 ms"
		}
		codecLbl := "JPEG"
		if platform.CanDecodeVideo() {
			codecLbl = "HEVC"
		}
		if connected && a.conn != nil && a.conn.StreamCodec() != "" {
			codecLbl = strings.ToUpper(a.conn.StreamCodec())
		}
		qualVal := a.presetShortLabel() + " · " + codecLbl
		encVal := tr("端到端 · PQ")
		if connected && a.conn != nil && a.conn.Route() == "tailnet" {
			if host, _, err := splitHost(a.conn.Endpoint()); err == nil {
				if p, _ := tailnet.PeerPath(host); p == "direct" {
					encVal = "WireGuard · PQ"
				}
			}
		}

		kv := func(k, v string) {
			ui.Row(c).FillWidth().Padding(2.5, 6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, k).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
				ui.Spacer(c)
				ui.Text(c, v).FontSize(11.5).FontWeight(500).FontFeatures("tnum").TextColor(t.Text.Alpha(0.9)).SingleLine()
			})
		}
		kv(tr("路径"), routeVal)
		kv(tr("延迟"), rttVal)
		kv(tr("画质"), qualVal)
		kv(tr("加密"), encVal)
	})
}

func splitHost(ep string) (string, string, error) {
	for i := len(ep) - 1; i >= 0; i-- {
		if ep[i] == ':' {
			return strings.Trim(ep[:i], "[]"), ep[i+1:], nil
		}
	}
	return ep, "", nil
}

func (a *App) presetShortLabel() string {
	switch a.settings.Preset {
	case qualityTurbo60:
		return tr("流畅")
	case qualityHD60:
		return tr("高清")
	case qualityRetina:
		return "Retina"
	case qualityDataSaver:
		return tr("省流")
	}
	return tr("自动")
}

func (a *App) renderLatencySparkline(c *ui.Context, connected bool) {
	t := c.Theme()
	const bars = 12
	samples := make([]int64, bars)
	if connected {
		base := max(int64(4), a.rttMs)
		for i := range samples {
			samples[i] = base
		}
		if len(a.rttHistory) > 0 {
			start := max(0, len(a.rttHistory)-bars)
			tail := a.rttHistory[start:]
			copy(samples[bars-len(tail):], tail)
		}
	}
	ui.Row(c).Height(16).Gap(2).AlignItems(ui.End).Children(func() {
		for i, v := range samples {
			h := float32(4)
			col := t.Text.Alpha(0.16)
			if connected {
				// Vary slightly on initial flat samples so the bar meter reads naturally as a sparkline.
				jitter := float32((i*5+3)%4) * 1.1
				norm := min(float32(16), max(5, float32(v)*0.22+5+jitter))
				h = norm
				col = t.Success
				if v > 90 {
					col = t.Warning
				}
			}
			ui.Box(c).Size(2.5, h).Radius(1.2).Background(col)
		}
	})
}

// computerDrag is a sidebar computer being dragged to another place in the list.
type computerDrag struct{ id string }

// orderID is the host ID a row is kept in order by, "" for rows that are not computers.
func orderID(d sideDevice) string {
	switch d.kind {
	case devPC:
		return d.pc.id
	case devOffline:
		return d.offline.DeviceID
	}
	return ""
}
