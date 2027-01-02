package uiapp

import (
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/auth"
	"anyremote/internal/platform"
	"anyremote/internal/protocol"
	"anyremote/internal/sshconn"
)

// MARK: - Redesigned Desktop Devices Dashboard
//
// The sidebar focuses cleanly on devices (online computers with ⌘1–⌘9 badges, an in-progress
// section for live AI coding & terminal sessions, and offline account computers), while merging
// this Mac's sharing status into the account footer.
// The main area gives each remote computer a spacious true-aspect desktop preview (with inline
// encrypted unlock when locked, or multi-display & fullscreen actions when live) alongside a
// right rail with the connection's quality (连接). A new terminal and a window kept in the sidebar are
// in the menu of the sidebar's + (mac_sidebar.go).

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
	offline groupDevice
}

func pcKey(sc sideComputer) string {
	if sc.id != "" {
		return "pc:" + sc.id
	}
	return "pc:" + sc.ep
}

// knownSidebarDevices merges the directory with local evidence of computers.
// An outgoing connection or advertised host capability outweighs a name guess.
// This list is for display only and never grants access.
func (a *App) knownSidebarDevices() []groupDevice {
	hosts := a.authStore.PinnedHosts()
	for _, d := range a.members {
		if d.Host {
			hosts[d.ID] = firstNonEmpty(d.Name, hosts[d.ID])
		}
	}
	for _, h := range a.authStore.ListSavedUnlockHosts() {
		hosts[h.HostID] = firstNonEmpty(hosts[h.HostID], h.Hostname)
	}
	for id := range a.settings.WakeTargets {
		if a.canWake(id) {
			hosts[id] = firstNonEmpty(hosts[id], a.heardNames[id])
		}
	}

	// Incoming controllers can supply a name, but pairing alone does not
	// establish that they run a host service.
	var peers []auth.TrustedPeer
	if a.localHost != nil {
		peers = a.localHost.TrustedPeers()
	} else {
		peers = a.authStore.TrustedPeers()
	}
	// Keep paired desktop controllers visible and removable even when discovery
	// has no endpoint. Never infer a reverse connection from their platform.
	pairedOnly := make(map[string]bool)
	for _, p := range peers {
		if _, known := hosts[p.DeviceID]; known {
			hosts[p.DeviceID] = firstNonEmpty(hosts[p.DeviceID], p.DeviceName)
		} else if isDesktopPlatform(p.Platform) {
			hosts[p.DeviceID] = p.DeviceName
			pairedOnly[p.DeviceID] = true
		}
	}
	devices := a.linkedDevices()
	for i, d := range devices {
		if name, ok := hosts[d.DeviceID]; ok {
			devices[i].pairedDesktop = pairedOnly[d.DeviceID]
			devices[i].Host = !devices[i].pairedDesktop
			if d.DeviceName == "" || d.DeviceName == d.DeviceID {
				devices[i].DeviceName = name
			}
			if d.LastSeen == 0 {
				devices[i].LastSeen = a.settings.LastUsed[d.DeviceID]
			}
			delete(hosts, d.DeviceID)
		}
	}
	delete(hosts, "")
	delete(hosts, a.authStore.Identity().DeviceID)
	if a.localHost != nil {
		delete(hosts, a.localHost.HostID())
	}
	for _, id := range slices.Sorted(maps.Keys(hosts)) {
		devices = append(devices, groupDevice{
			DeviceID: id, DeviceName: hosts[id], LastSeen: a.settings.LastUsed[id],
			Host: !pairedOnly[id], pairedDesktop: pairedOnly[id],
		})
	}
	return devices
}

// offlineSidebarComputers excludes computers already shown online.
func (a *App) offlineSidebarComputers(online []sideComputer) []groupDevice {
	onlineIDs := make(map[string]bool, len(online))
	onlineNames := make(map[string]bool, len(online))
	norm := func(s string) string { return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(s), ".local")) }
	for _, sc := range online {
		if sc.id != "" {
			onlineIDs[sc.id] = true
		}
		if sc.id == "" && sc.name != "" {
			onlineNames[norm(sc.name)] = true
		}
	}
	var out []groupDevice
	for _, d := range a.knownSidebarDevices() {
		if d.IsSelf || (!d.Host && !d.pairedDesktop) {
			continue
		}
		if onlineIDs[d.DeviceID] || (d.DeviceName != "" && onlineNames[norm(d.DeviceName)]) {
			continue
		}
		if ep, _ := a.groupDeviceEndpoint(d); ep != "" {
			continue
		}
		if name := a.computerAlias(d.DeviceID); name != "" {
			d.DeviceName = name
		} else if d.DeviceName == "" || d.DeviceName == d.DeviceID {
			d.DeviceName = tr("未命名设备")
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
		// The same computer, gone away or back since it was chosen.
		if _, id, ok := strings.Cut(a.deviceSel, ":"); ok && id != "" {
			for _, d := range list {
				if orderID(d) == id {
					return d
				}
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
	preview, ok := a.remotePeekAt[d.pc.ep]
	return ok && preview.host == d.pc.id && time.Since(preview.lockedAt) < remotePeekInterval+5*time.Second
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
		if d.offline.pairedDesktop && !d.offline.Host {
			if a.localHost != nil {
				for _, cl := range a.localHost.ActiveClients() {
					if cl.DeviceID == d.offline.DeviceID {
						return tr("正在控制这台电脑"), t.Success
					}
				}
			}
			return tr("已配对"), t.TextMuted
		}
		if ago := offlineAgoText(d.offline.LastSeen); ago != "" {
			return tr("离线 · ") + ago, t.TextMuted
		}
		return tr("离线"), t.TextMuted
	case devSSH:
		return serverKind(d.ssh) + " · " + d.ssh.Addr, t.TextMuted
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
			if a.snapshot.Host.SessionDisconnected {
				return tr("Windows 会话已断开"), t.Warning
			}
			if locked {
				return tr("已锁屏") + " · " + route, t.Warning
			}
			return route, t.Success
		}
		if a.otherConnected(d.pc) {
			return tr("已连接"), t.Success
		}
		if fail := a.failureAt(d.pc.ep); fail != "" {
			return fail, t.Danger
		}
		via := firstNonEmpty(d.pc.via, tr("局域网"))
		if locked {
			return tr("已锁屏") + " · " + via, t.Warning
		}
		if d.pc.server {
			return via + " · " + tr("仅终端"), t.Success
		}
		return tr("在线 · ") + via, t.Success
	case devOffline:
		return a.deviceStatus(c, d)
	case devSSH:
		return serverKind(d.ssh), t.TextMuted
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
	if d.kind == devPC && !d.pc.server {
		// Even a second click on the same row should request fresh lock state.
		a.forgetLockPreview(d.pc)
		if a.sideConnected(d.pc) {
			_ = a.conn.RefreshState()
		}
	}
	if d.kind == devSSH {
		a.openSSH(d.ssh.ID)
		return
	}
	a.page = navDevices
	if d.kind == devPC && a.otherConnected(d.pc) {
		a.openComputer(d.pc, true)
		return
	}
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

// renderSidebarDevices is 我的设备, by group when there are any, the servers with them, then 进行中.
// The ones away look the same as the others: only their dot is gray. 设备互联 sits at the bottom.
func (a *App) renderSidebarDevices(c *ui.Context) {
	t := c.Theme()
	if a.page == navPreferences && a.mode != modeWindowStream {
		a.renderSidebarSettings(c)
		return
	}
	// ⌘1–⌘9 go by the computers online, in or out of a group.
	shortcutOf := map[string]int{}
	for i, sc := range a.sidebarComputers() {
		if i < 9 && sc.id != "" {
			shortcutOf[sc.id] = i + 1
		}
	}
	sections := a.computerSections()
	// The computers as shown, for a row dragged onto another (renderDeviceRow).
	a.shownOrder = a.shownOrder[:0]
	for _, sec := range sections {
		for _, d := range sec.rows {
			a.shownOrder = append(a.shownOrder, orderID(d))
		}
	}
	ui.Column(c).FillWidth().Gap(2).Children(func() {
		for _, sec := range sections {
			if sec.name != "" {
				ui.Column(c).FillWidth().Gap(2).Padding(4, 0, 8, 0).Children(func() {
					a.renderGroupHeader(c, sec.name, len(sec.rows))
					if !a.groupFolded(sec.name) {
						for _, d := range sec.rows {
							a.renderDeviceRow(c, d, shortcutOf[orderID(d)])
						}
					}
				})
				continue
			}
			for _, d := range sec.rows {
				a.renderDeviceRow(c, d, shortcutOf[orderID(d)])
			}
			hosts := a.sshHosts()
			for _, h := range hosts {
				a.renderDeviceRow(c, sideDevice{key: "ssh:" + h.ID, kind: devSSH, name: h.DisplayLabel(), ssh: h}, 0)
			}
			if len(sec.rows)+len(hosts) == 0 && len(sections) == 1 {
				ui.Text(c, tr("其他电脑离线或尚未添加")).FontSize(12).TextColor(t.TextMuted).Padding(4, 8)
			}
		}
		a.renderSidebarInProgress(c)
	})
}

// renderDeviceRow is one computer or server in the sidebar: filled gray while chosen.
func (a *App) renderDeviceRow(c *ui.Context, d sideDevice, shortcut int) {
	t := c.Theme()
	selected := false
	switch {
	case a.mode == modeWindowStream:
	case d.kind == devSSH:
		selected = a.page == navSSH && a.sshActive == d.ssh.ID
	case a.showingAllDevices():
	default:
		selected = (a.page == navDevices || a.onComputerPage()) && a.pageDevice().key == d.key
	}
	sub, dotCol := a.deviceRowMeta(c, d)

	b := ui.ButtonBase(c.Key("dev-"+d.key)).FillWidth().Height(46).Padding(0, 8).Radius(10).Gap(10).
		AlignItems(ui.Center).Label(d.name).Selected(selected).FocusRing(false)
	deviceRowFill(c, b, selected)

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

	b.ContextMenu(func(m *ui.Menu) {
		if d.kind == devSSH {
			a.buildSSHMenu(m, d.ssh.ID)
			return
		}
		a.buildDeviceMenu(c, m, d)
	})
	b.Children(func() {
		if dropHere {
			// Where it goes: a line along this row's top.
			ui.Box(c).Absolute().Left(4).Right(4).Top(0).Height(2).Radius(1).Background(macAccent(t))
		}
		deviceTile(c, d, 30)
		deviceNameLines(c, d.name, sub, dotCol)
		switch {
		case d.kind == devPC && a.connecting && a.desiredEndpoint == d.pc.ep:
			ui.Spinner(c).Size(12, 12)
		case shortcut > 0:
			ui.Text(c, keyLabel(fmt.Sprint(shortcut))).FontSize(11.5).FontFeatures("tnum").TextColor(t.TextMuted).Shrink(0).SingleLine()
		}
	})
	if b.Clicked() {
		a.chooseDevice(d)
	}
}

func deviceRowFill(c *ui.Context, b ui.Element, selected bool) {
	t := c.Theme()
	b.TextColor(t.Text) // the fill is see-through: a text color picked to go on it comes out wrong
	switch {
	case selected && t.Dark:
		b.Background(t.Text.Alpha(0.15))
	case selected:
		b.Background(t.Text.Alpha(0.1))
	case b.Hovered():
		b.Background(t.Text.Alpha(0.05))
	}
}

// deviceTile is a device's symbol on a gray tile, the same whether it is connected, online or away.
func deviceTile(c *ui.Context, d sideDevice, size float32) {
	t := c.Theme()
	ui.Box(c).Size(size, size).Radius(9).Shrink(0).Center().Background(t.Text.Alpha(0.09)).Children(func() {
		sym, ic := deviceSymbol(d)
		sf(c, sym, ic, size*0.5).Color(t.Text.Alpha(0.8))
	})
}

// deviceNameLines is a device's name over how it is, with its dot.
func deviceNameLines(c *ui.Context, name, sub string, dot ui.Color) {
	t := c.Theme()
	ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
		ui.Text(c, name).FontSize(13.5).FontWeight(500).SingleLine()
		ui.Row(c).FillWidth().Gap(5).AlignItems(ui.Center).Children(func() {
			statusDotSmall(c, dot)
			ui.Text(c, sub).FontSize(12).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine().Shrink(1).MinWidth(0)
		})
	})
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
	if a.showingAllDevices() {
		a.renderAllDevicesOverview(c)
		return
	}
	d := a.chosenDevice()
	if a.unlockPreviewHost != "" && (a.unlockPreviewHost != d.key || !a.isDeviceLocked(d)) {
		a.closePreviewUnlock()
	}
	if d.kind == devPC {
		screen := a.previewOf(d.pc)
		connected := a.sideConnected(d.pc) && a.conn != nil
		w, h := a.previewSize(c, d, connected, screen)
		px := a.peekPixels(w, h, a.remoteScreenAspect(d.pc.ep, connected, screen))
		if a.sideConnected(d.pc) {
			a.maybeRequestScreenPeek(px)
		} else if !(a.connecting && a.desiredEndpoint == d.pc.ep) {
			a.maybeRemotePeek(d.pc, px)
		}
		if connected && !a.snapshot.Host.ScreenLocked && a.selectedDisplayID != 0 {
			if bmp := a.thumbs[a.selectedDisplayID]; bmp != nil {
				screen = bmp
			}
		}
		a.renderMacComputerDashboard(c, d, screen)
		return
	}

	if d.kind == devOffline {
		a.renderOfflineHome(c, d)
		return
	}
	if d.kind == devPhone {
		a.renderPhoneChat(c, d.phone)
		return
	}
	status, col := a.deviceStatus(c, d)
	ui.Scroll(c).Grow(1).Basis(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().MinHeight(620).AlignItems(ui.Center).Justify(ui.Center).Padding(0, 32, 40, 32).Gap(0).Children(func() {
			if d.kind == devSelf {
				a.renderSelfDeviceHero(c, d, status, col)
				return
			}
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
	previewMinH = 244 // what the lock overlay needs above the button docked at the bottom
)

// The frame follows the remote display across lock and unlock. Before display
// metadata arrives, use the wallpaper rather than a pre-lock desktop still.
func (a *App) homePreviewAspect(d sideDevice, connected bool, screen *ui.Bitmap) float32 {
	if a.isDeviceLocked(d) {
		screen = a.wallpaperOf(d.pc.id)
	}
	return a.remoteScreenAspect(d.pc.ep, connected, screen)
}

// remoteScreenAspect prefers the actual display over a cached thumbnail.
func (a *App) remoteScreenAspect(ep string, connected bool, screen *ui.Bitmap) float32 {
	if connected {
		if disp, ok := a.chosenDisplay(); ok && disp.Bounds.Width > 0 && disp.Bounds.Height > 0 {
			r := float32(disp.Bounds.Width / disp.Bounds.Height)
			if r >= 0.25 && r <= 5 {
				return r
			}
		}
	}
	if r := a.peekAspect[ep]; r >= 0.25 && r <= 5 {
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
			if d.pc.via == "Tailscale" || isTailscaleEndpoint(a.conn.Endpoint()) {
				return tr("Tailscale 直连")
			}
			return tr("局域网直连")
		}
		if isTailscaleEndpoint(a.conn.Endpoint()) {
			return "Tailscale"
		}
		if d.pc.via != "" {
			return d.pc.via
		}
		return "TCP"
	}
	return firstNonEmpty(d.pc.via, tr("局域网"))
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

// previewSize is the size of the preview on a computer's page.
func (a *App) previewSize(c *ui.Context, d sideDevice, connected bool, screen *ui.Bitmap) (previewW, previewH float32) {
	f := a.homeFrameOf(c, a.homePreviewAspect(d, connected, screen), true)
	return f.picW, f.picH
}

func (a *App) renderMacComputerDashboard(c *ui.Context, d sideDevice, screen *ui.Bitmap) {
	t := c.Theme()
	connected := a.sideConnected(d.pc) && a.conn != nil
	connecting := a.connecting && a.desiredEndpoint == d.pc.ep
	locked := a.isDeviceLocked(d)

	openSubpage := func(pg navPage) { a.openDevicePage(d, pg) }
	openDesktopMode := func(viewOnly bool) { a.enterDeviceDesktop(d, viewOnly) }

	aspect := a.homePreviewAspect(d, connected, screen)
	f := a.homeFrameOf(c, aspect, a.showsStats(d))
	// Only the expanded unlock form needs the minimum height on wide displays.
	if locked && a.unlockPreviewHost != d.key && !(connected && a.snapshot.Host.OS == "windows" && !a.snapshot.Host.CanUnlock) {
		f.picH = f.picW / aspect
	}
	a.renderHome(c, d, f, func() {
		if a.failedMsg != "" && !connected && !connecting {
			ui.Row(c).FillWidth().Padding(9, 14).Gap(8).Radius(10).AlignItems(ui.Center).Background(t.Danger.Alpha(0.10)).Children(func() {
				ui.Text(c, a.failedMsg).FontSize(12.5).TextColor(t.Danger).Grow(1).MinWidth(0)
				if !a.signedIn() && a.failedMsg == tr(approvalGuidance) {
					if macButton(c.Key("fail-signin"), tr("登录账号"), false).Clicked() {
						a.openSignIn()
					}
				}
				if a.failedPuzzling {
					a.connectionFeedbackLink(c, "fb-failed")
				}
			})
		}
		if a.stuckConnecting() {
			a.renderFailedFeedback(c)
		}
		if d.pc.server {
			a.renderServerPreviewCard(c, d, f.picW, f.picH, connected, connecting, openSubpage)
		} else {
			a.renderDesktopPreviewStage(c, d, screen, f.picW, f.picH, connected, connecting, locked, openDesktopMode)
		}
		if f.chatW == 0 && !a.settings.HomeChatHidden { // else it is what the conversation is for
			a.renderPreviewFootStrip(c, d, f.picW, connected)
		}
		if a.showsStats(d) {
			a.renderHomeStats(c, f.picW)
		}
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
	if locked {
		// A cached screen may predate the lock. Only the wallpaper is safe to show clearly.
		screen = a.wallpaperOf(d.pc.id)
	}
	shadow := ui.RGBA(0, 0, 0, 0.12)
	canvasBg := ui.Hex("#EEF0F5")
	if t.Dark {
		shadow = ui.RGBA(0, 0, 0, 0.3)
		canvasBg = ui.Hex("#171920")
	}

	stage := ui.Box(c.Key("dev-preview-stage")).Size(w, h).Shrink(0).Radius(homePicRadius).Clip().Background(canvasBg).
		Border(0.5, t.Text.Alpha(0.16)).Shadow(0, 6, 24, 0, shadow)
	stage.Transition(deskFlight(d.pc.id))
	a.noteHomeStill(d.pc.id, screen, stage.Bounds())
	if connected {
		if files := stage.DroppedFiles(); len(files) > 0 {
			a.sendFilesToWindow(c, files, 0)
		}
		a.renderUnlockSetupSheet(c)
	}
	lift, press := false, false
	defer func() { // the whole picture answers, being one button
		pose := ui.Pose{}
		if press {
			pose.Scale = 0.992
		} else if lift {
			pose.Y = -2
		}
		stage.AnimatePose(pose, ui.Snappy)
	}()
	stage.Children(func() {
		if connected && a.snapshot.Host.SessionDisconnected {
			sessionOverlay(c)
			return
		}
		// Locked and unlocked share one layout: the picture, and the way in at the bottom. Unlocking only clears the picture.
		opening := connected && !locked && a.lockOpening(c)
		veilTo := float32(0)
		showHelp := connected && a.snapshot.Host.OS == "windows" && !a.snapshot.Host.CanUnlock
		expanded := locked && (showHelp || (a.unlockPreviewHost != "" && a.unlockPreviewHost == d.key))
		if expanded || opening {
			veilTo = 1
		}
		veil := stage.AnimateTo("lock-veil", veilTo, ui.Animation{Duration: lockFade, NonMotion: true})
		if screen != nil {
			img := ui.Image(c.Key("dev-preview-img"), screen).Fill()
			if locked {
				img.Fit(ui.Contain).Label(tr("桌面壁纸"))
			} else {
				img.Fit(ui.Cover).Label(tr("屏幕预览"))
			}
			if veil > 0.01 {
				img.Blur(14 * veil)
			}
		} else if locked || opening {
			ui.Box(c).Fill().Gradient(ui.Hex("#18223A"), ui.Hex("#0D111E"), 160)
		}
		if veil > 0.01 {
			lockVeil(c, veil)
		}
		if locked && !expanded {
			a.renderLockedPreviewBar(c, d, connecting)
			return
		}
		if expanded || opening {
			a.renderLockedPreviewOverlay(c, d, connected, connecting, opening, openDesktopMode)
			if expanded && a.unlockPreviewHost == d.key && !connecting && !a.unlockInProgress {
				close := ui.ButtonBase(c.Key("collapse-unlock")).Absolute().Right(12).Top(12).ZIndex(2).Size(30, 30).Radius(15).Center().Background(ui.RGBA(0, 0, 0, 0.42)).Label(tr("收起"))
				close.Children(func() { sf(c, "xmark", svgClose, 13).Color(ui.RGB(255, 255, 255)) })
				if close.Clicked() {
					a.closePreviewUnlock()
				}
			}
			return
		}

		// Unlocked: clicking anywhere on the preview canvas itself enters the desktop smoothly.
		// Over the picture, not after it: in the flow, the picture leaves it no room.
		// The badge and the dock are inside it, so they don't keep clicks from it.
		backdrop := ui.ButtonBase(c.Key("dev-preview-canvas-hit")).Absolute().Left(0).Top(0).Size(w, h).FocusRing(false).Label(tr("点画面进入桌面"))
		canvasHover := backdrop.Hovered()
		backdrop.Children(func() {
			if screen == nil {
				a.renderEmptyPreview(c, d.name, w, h, connected, connecting)
			}

			dim := float32(0)
			if canvasHover && !connecting { // a click anywhere on it enters
				dim = 0.08
			}
			dim = backdrop.AnimateTo("dim", dim, ui.Animation{Duration: 140 * time.Millisecond, NonMotion: true})
			ui.Box(c).Absolute().Left(0).Top(0).Size(w, h).Background(ui.RGBA(0, 0, 0, dim))

			if screen != nil {
				ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(88).
					Gradient(ui.RGBA(0, 0, 0, 0), ui.RGBA(0, 0, 0, 0.72), 180)
			}

			bottom := float32(14)
			if connected {
				bottom = previewEnterLive
			}
			ui.Row(c).Absolute().Left(16).Right(14).Bottom(bottom).AlignItems(ui.Center).Gap(10).Children(func() {
				if w >= 420 && connected {
					if disp, ok := a.chosenDisplay(); ok && disp.Bounds.Width > 0 && disp.Bounds.Height > 0 {
						info := fmt.Sprintf("%s · %d × %d", tr("主显示器"), int(disp.Bounds.Width), int(disp.Bounds.Height))
						ui.Text(c, info).FontSize(12).FontWeight(500).FontFeatures("tnum").TextColor(ui.RGBA(255, 255, 255, 0.86)).SingleLine()
					}
				}
				ui.Spacer(c)
				label := tr("进入桌面")
				if connecting {
					label = tr("正在连接…")
				}
				if previewEnter(c, "dev-card-enter", label, connected, connecting, canvasHover).Clicked() && !connecting {
					openDesktopMode(false)
				}
			})
		})
		if backdrop.Clicked() && !connecting {
			openDesktopMode(false)
		}
		lift = !connecting && canvasHover
		press = !connecting && backdrop.Pressed()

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

		// A missing permission, over the picture so that it moves nothing on the page, and above 进入桌面.
		if connected && a.permsNeeded() {
			under := ui.RGB(255, 255, 255) // solid: the theme's surfaces let the picture through
			if t.Dark {
				under = ui.RGB(36, 36, 38)
			}
			ui.Box(c).Absolute().Left(14).Right(14).Bottom(previewEnterLive+previewActionH+14).Radius(12).Clip().Background(under).
				Shadow(0, 6, 20, 0, ui.RGBA(0, 0, 0, 0.35)).Children(func() {
				a.renderPermsNeeded(c, tr("开启后才能看到画面"))
			})
		}
	})
}

// Keep the placeholder out of the button's horizontal layout, just like the hover overlay.
func (a *App) renderEmptyPreview(c *ui.Context, name string, w, h float32, connected, connecting bool) {
	t := c.Theme()
	top, bottom := ui.Hex("#D9EAF9"), ui.Hex("#EAE6FA")
	if t.Dark {
		top, bottom = ui.Hex("#243D56"), ui.Hex("#322C49")
	}
	hint := tr("连接后可查看桌面")
	switch {
	case connecting:
		hint = tr("正在连接…")
	case connected && a.permsNeeded():
		// The permission card below includes the steps for this computer.
		hint = ""
	case connected:
		hint = tr("正在等待桌面画面…")
	}
	ui.Box(c).Absolute().Left(0).Top(0).Size(w, h).Gradient(top, bottom, 180)
	space := h
	if connected && a.permsNeeded() {
		space -= 200
	} else if h < 250 {
		space -= 74
	}
	if space < 70 {
		return
	}
	ui.Column(c).Absolute().Left(0).Top(0).Size(w, space).Center().Gap(8).Padding(0, 18).Children(func() {
		if space >= 148 {
			ui.Box(c).Size(58, 58).Radius(17).Center().Background(ui.RGBA(255, 255, 255, 0.14)).Border(1, ui.RGBA(255, 255, 255, 0.22)).Children(func() {
				sf(c, "display", svgDisplay, 27).Color(t.Text.Alpha(0.78))
			})
		}
		if name != "" {
			ui.Text(c, name).FontSize(17).FontWeight(600).SingleLine().MaxWidth(w - 36)
		}
		if hint != "" {
			ui.Text(c, hint).FontSize(13).TextColor(t.Text.Alpha(0.76)).SingleLine().MaxWidth(w - 36)
		}
	})
}

// previewEnter is the crisp high-contrast white capsule button 进入桌面 at the picture's bottom right.
func previewEnter(c *ui.Context, key, label string, live, busy, hot bool) ui.Element {
	b := ui.ButtonBase(c.Key(key)).Height(previewActionH).Padding(0, 16, 0, 18).Radius(10).Gap(8).Shrink(0).
		AlignItems(ui.Center).Label(label).FocusRing(false)
	fill, nudge := ui.RGB(255, 255, 255), float32(0)
	if (b.Hovered() || hot) && !busy {
		fill, nudge = ui.Hex("#F0F2F7"), 2
	}
	b.Background(b.AnimateColor("enter-bg", fill, ui.Animation{Duration: 120 * time.Millisecond})).
		Shadow(0, 4, 16, 0, ui.RGBA(0, 0, 0, 0.34))
	pose := ui.Pose{}
	if b.Pressed() {
		pose.Scale = 0.96
	}
	b.AnimatePose(pose, ui.Snappy)
	b.Children(func() {
		if busy {
			ui.Spinner(c).Size(14, 14).TextColor(ui.RGB(24, 26, 34))
		}
		ui.Text(c, label).FontSize(13.5).FontWeight(600).TextColor(ui.Hex("#111216")).SingleLine()
		if !busy {
			ui.Box(c.Key("enter-arrow")).Center().AnimatePose(ui.Pose{X: nudge}, ui.Snappy).Children(func() {
				sf(c, "arrow.right", svgArrowRight, 13).Color(ui.Hex("#111216"))
			})
		}
	})
	return b
}

const (
	previewActionH   = 40
	previewEnterLive = 34 // 进入桌面 from the bottom edge of a live screen
)

// previewAction is the blue capsule that unlocks the computer; hot lights it from outside.
func previewAction(c *ui.Context, key, sym string, ic *ui.SVG, label string, busy, hot bool) ui.Element {
	accent := macAccent(c.Theme())
	b := ui.ButtonBase(c.Key(key)).Height(previewActionH).Padding(0, 22).Radius(999).Gap(8).
		AlignItems(ui.Center).Label(label).FocusRing(false)
	bg := accent
	if (b.Hovered() || hot) && !busy {
		bg = ui.Hex("#2694FF")
	}
	b.Background(b.AnimateColor("enter-bg", bg, ui.Animation{Duration: 120 * time.Millisecond})).
		Shadow(0, 6, 20, 0, accent.Alpha(0.42))
	pose := ui.Pose{}
	if b.Pressed() {
		pose.Scale = 0.96
	} else if hot && !busy {
		pose.Scale = 1.02
	}
	b.AnimatePose(pose, ui.Snappy)
	b.Children(func() {
		if busy {
			ui.Spinner(c).Size(14, 14)
		} else {
			sf(c, sym, ic, 15).Color(ui.RGB(255, 255, 255))
		}
		ui.Text(c, label).FontSize(14).FontWeight(600).TextColor(ui.RGB(255, 255, 255)).SingleLine()
	})
	return b
}

// Windows cannot distinguish a locked desktop from UAC without the local
// helper. Never offer a Mac password field for either case.
func (a *App) windowsLockHelp(c *ui.Context) bool {
	h := a.snapshot.Host
	if h.OS != "windows" || h.CanUnlock || !h.ScreenLocked || h.SessionDisconnected {
		return false
	}
	ui.Column(c).Absolute().Left(0).Right(0).Top(0).Bottom(0).Padding(20).Center().Gap(10).Children(func() {
		ui.Text(c, tr("Windows 正在显示锁屏或安全提示")).FontSize(16).Bold().TextColor(ui.RGB(255, 255, 255))
		ui.Text(c, tr("请在被控电脑上处理系统提示或解锁，然后在 SnowRemote 设置中开启「控制管理员窗口和锁屏」。")).MaxWidth(440).FontSize(13).TextColor(ui.RGB(235, 235, 240))
	})
	return true
}

func (a *App) closePreviewUnlock() {
	a.unlockPreviewHost = ""
	a.unlockPasswordDraft = ""
	a.unlockShowPwd = false
}

func (a *App) renderLockedPreviewBar(c *ui.Context, d sideDevice, connecting bool) {
	ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(96).
		Gradient(ui.RGBA(0, 0, 0, 0), ui.RGBA(0, 0, 0, 0.65), 180)
	ui.Row(c).Absolute().Left(18).Right(14).Bottom(14).AlignItems(ui.Center).Gap(8).Children(func() {
		white := ui.RGB(255, 255, 255)
		lockGlyph(c, "preview-lock", 14, white, false, false)
		ui.Textf(c, tr("%s 已锁屏"), d.name).FontSize(13).FontWeight(600).TextColor(white).SingleLine().Grow(1).MinWidth(0)
		if previewEnter(c, "preview-unlock", tr("解锁"), false, connecting, false).Clicked() && !connecting {
			a.unlockPreviewHost = d.key
		}
	})
}

func (a *App) renderLockedPreviewOverlay(
	c *ui.Context,
	d sideDevice,
	connected, connecting, opened bool,
	openDesktopMode func(viewOnly bool),
) {
	if connected && !opened && a.windowsLockHelp(c) {
		return
	}
	hostID := d.pc.id
	loginUser := a.remotePeekAt[d.pc.ep].loginUser
	if connected {
		hostID = firstNonEmpty(a.snapshot.Host.HostID, hostID)
		loginUser = firstNonEmpty(a.snapshot.Host.LoginUser, loginUser)
	}
	a.renderMacLockOverlayBody(c, "dev-lock", d.name, hostID, loginUser, connecting, opened, func(pwd string) {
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
	if !opened && a.windowsLockHelp(c) {
		return
	}
	a.renderMacLockOverlayBody(c, "ds-lock", name, h.HostID, h.LoginUser, false, opened, func(pwd string) {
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
// horizontal shake animation, and one-keystroke Return unlocking, centered in the lock stage.
// opened is the moment after unlocking: the lock open, and nothing left to press.
func (a *App) renderMacLockOverlayBody(
	c *ui.Context,
	keyPrefix string,
	hostName, hostID, loginUser string,
	connecting, opened bool,
	onSubmit func(pwd string),
	onViewOnly func(),
) {
	lockLayer(c, keyPrefix+"-layer", func() {
		a.renderMacLockOverlayContent(c, keyPrefix, hostName, hostID, loginUser, connecting, opened, onSubmit, onViewOnly)
	})
}

func (a *App) renderMacLockOverlayContent(
	c *ui.Context,
	keyPrefix string,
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

	place := func(f func()) {
		ui.Box(c).Margin(4, 0, 2, 0).Children(f)
	}
	ui.Column(c).Absolute().Left(0).Right(0).Top(0).Bottom(0).Padding(16, 20).
		AlignItems(ui.Center).Justify(ui.Center).Gap(8).Children(func() {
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
				ui.Box(c).Height(previewActionH)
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
					sub = tr("正在唤醒并解锁远端电脑…")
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
					sub = tr("正在唤醒并解锁远端电脑…")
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
					if in.Changed() && a.unlockBannerIsErr {
						a.unlockBannerIsErr = false
						a.unlockBannerMsg = ""
					}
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
}

// renderUnlockErrPill renders a clean borderless subtitle message on unlock failure (matching macOS / iOS lock screens).
func (a *App) renderUnlockErrPill(c *ui.Context) {
	ui.Text(c, a.unlockBannerMsg).FontSize(12).FontWeight(500).TextColor(ui.Hex("#FF8A80")).SingleLine()
}

// renderUnlockSetupSheet lets the user pre-save or update the remote Mac's login password from
// 电源 ▾ › 设置免密解锁… even while the remote Mac is unlocked.
func (a *App) renderUnlockSetupSheet(c *ui.Context) {
	if !a.unlockSheetOpen || a.conn == nil {
		return
	}
	t := c.Theme()
	h := a.snapshot.Host
	note := tr("密码加密存储于远端电脑，本机仅保存解密密钥")
	if h.LoginUser != "" {
		note = fmt.Sprintf(tr("输入「%s」的登录密码。密码加密存储于远端电脑，本机仅保存解密密钥。"), h.LoginUser)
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

// renderPreviewFootStrip is what else can be done with the screen, under it, once connected: 进入桌面 is
// on it, and 仅观看 in the device's menu.
func (a *App) renderPreviewFootStrip(c *ui.Context, d sideDevice, w float32, connected bool) {
	t := c.Theme()
	if d.pc.server || !connected {
		return
	}
	ui.Row(c).Width(w).Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Text(c, tr("将文件拖入画面即可发送至远端电脑")).FontSize(12.5).TextColor(t.TextMuted).Grow(1).MinWidth(0).SingleLine()
		if barButton(c, "dev-foot-clip", "doc.on.clipboard", svgClipboard, tr("发送剪贴板"), "").Clicked() {
			a.PushClipboardToRemote()
			c.Toast(tr("已发送本机剪贴板至远端电脑"))
		}
	})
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

// pinnedOpenWindows returns only the currently open windows that the user added from the sidebar's +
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

// connectionDetail is what the line under a computer's name says while pointed at.
func (a *App) connectionDetail(d sideDevice) string {
	if d.kind == devPhone {
		return ""
	}
	if d.kind == devOffline {
		if conn := a.connOf(d.offline.DeviceID); conn != nil && conn.Route != "" {
			return fmt.Sprintf(tr("上次的路径：%s"), conn.Route)
		}
		return ""
	}
	connected := a.sideConnected(d.pc) && a.conn != nil
	codec := "JPEG"
	if platform.CanDecodeVideo() {
		codec = "H264"
		if platform.CanDecodeHEVC() {
			codec = "HEVC"
		}
	}
	enc := "--"
	if connected {
		enc = tr("端到端 · TLS 1.3")
		if actual := codecText(a.streamStats.Codec); actual != "" {
			codec = actual
		} else if a.snapshot.Host.OS != "" && a.snapshot.Host.OS != "darwin" && platform.CanDecodeVideo() {
			codec = "H264"
		} else if sc := a.conn.StreamCodec(); sc != "" {
			if mapped := codecText(sc); mapped != "" {
				codec = mapped
			} else {
				codec = strings.ToUpper(sc)
			}
		}
	}
	return fmt.Sprintf(tr("画质：%s"), a.presetShortLabel()+" · "+codec) + "\n" + fmt.Sprintf(tr("加密：%s"), enc)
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
	case qualityHD60, qualityRetina:
		return tr("原画")
	case qualityDataSaver:
		return tr("省流量")
	}
	return tr("自动")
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
