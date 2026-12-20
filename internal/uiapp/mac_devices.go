package uiapp

import (
	"fmt"
	"slices"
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
	return out
}

// desktopDevices is every device controllable or inspectable from the desktop sidebar.
func (a *App) desktopDevices() []sideDevice {
	online := a.sidebarComputers()
	out := make([]sideDevice, 0, 1+len(online))
	out = append(out, sideDevice{key: "self", kind: devSelf, name: hostDisplayName()})
	for _, sc := range online {
		out = append(out, sideDevice{key: pcKey(sc), kind: devPC, name: sc.name, pc: sc})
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
		return tr("这台 Mac"), t.Success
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

// renderSidebarDevices renders the redesigned device-only sidebar:
//  1. 我的设备 (online computers with subtle outline selection and ⌘1–⌘9 badges)
//  2. 进行中 (active AI coding windows & running terminal sessions)
//  3. 离线 (offline computers on the account)
func (a *App) renderSidebarDevices(c *ui.Context) {
	t := c.Theme()
	if a.page == navPreferences && a.mode != modeWindowStream {
		a.renderSidebarSettings(c)
		return
	}
	q := strings.ToLower(strings.TrimSpace(a.deviceSearch))
	online := a.sidebarComputers()
	offline := a.offlineSidebarComputers(online)

	ui.Column(c).FillWidth().Gap(2).Children(func() {
		ui.Row(c).FillWidth().Padding(0, 10, 6, 10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tr("我的设备")).FontSize(11.5).FontWeight(600).TextColor(t.TextMuted).SingleLine()
			ui.Spacer(c)
			if len(online) > 0 {
				ui.Text(c, fmt.Sprintf(tr("在线 · %d"), len(online))).FontSize(11).FontFeatures("tnum").TextColor(t.TextMuted).SingleLine()
			}
		})

		shown := 0
		if len(online) == 0 {
			selfDev := sideDevice{key: "self", kind: devSelf, name: hostDisplayName()}
			if q == "" || strings.Contains(strings.ToLower(selfDev.name), q) {
				shown++
				a.renderDeviceRow(c, selfDev, 0)
			}
		} else {
			for i, sc := range online {
				d := sideDevice{key: pcKey(sc), kind: devPC, name: sc.name, pc: sc}
				if q != "" && !strings.Contains(strings.ToLower(d.name), q) {
					continue
				}
				shown++
				shortcut := 0
				if i < 9 {
					shortcut = i + 1
				}
				a.renderDeviceRow(c, d, shortcut)
			}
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
			ui.Text(c, tr("没有符合的设备")).FontSize(12.5).TextColor(t.TextMuted).Padding(6, 10)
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
	default:
		selected = (a.page == navDevices || a.onComputerPage()) && a.chosenDevice().key == d.key
	}
	sub, dotCol := a.deviceRowMeta(c, d)
	dimmed := d.kind == devOffline || (d.kind == devPhone && !d.phone.on)

	b := ui.ButtonBase(c.Key("dev-" + d.key)).FillWidth().Height(50).Padding(0, 9, 0, 8).Radius(10).Gap(9).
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

	if d.kind == devPC || d.kind == devSelf {
		dd := d
		b.ContextMenu(func(m *ui.Menu) { a.buildDeviceMenu(m, dd) })
	}
	b.Children(func() {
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
				ui.Text(c, fmt.Sprintf("⌘%d", shortcut)).FontSize(10).FontWeight(500).FontFeatures("tnum").TextColor(subCol).SingleLine()
			})
		}
	})
	if b.Clicked() {
		a.chooseDevice(d)
	}
}

// buildDeviceMenu is a computer row's right click.
func (a *App) buildDeviceMenu(m *ui.Menu, d sideDevice) {
	if d.kind == devPC {
		if a.sideConnected(d.pc) {
			if len(a.snapshot.Displays) > 0 && m.Item(tr("进入桌面")).Chosen() {
				a.openChosenDesktop(false, false)
			}
			if m.Item(tr("打开终端")).Chosen() {
				a.page = navTerminals
			}
			if m.Item(tr("单个窗口")).Chosen() {
				a.page = navWindows
			}
			m.Separator()
			if m.Item(tr("断开连接")).Danger().Chosen() {
				a.disconnectRemote()
				a.deviceSel = d.key
				a.page = navDevices
			}
			return
		}
		if m.Item(tr("连接")).Chosen() {
			a.deviceSel = d.key
			a.wantStayOnDevice = true
			a.openComputer(d.pc, true)
			a.page = navDevices
		}
		return
	}
	if m.Item(tr("设置")).Chosen() {
		a.page = navPreferences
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

// renderMacDeviceDetail renders the chosen device in the main area.
func (a *App) renderMacDeviceDetail(c *ui.Context) {
	d := a.chosenDevice()
	if d.kind == devPC {
		if a.sideConnected(d.pc) {
			a.maybeRequestScreenPeek()
		} else if !(a.connecting && a.desiredEndpoint == d.pc.ep) {
			a.maybeRemotePeek(d.pc)
		}
		screen := a.screenPeekFor(d.pc.ep)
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
		ui.Column(c).FillWidth().MinHeight(620).AlignItems(ui.Center).Justify(ui.Center).Padding(24, 32, 40, 32).Gap(0).Children(func() {
			if d.kind == devSelf {
				a.renderSelfDeviceHero(c, d, status, col)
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
			a.page = navPreferences
		}
	})
	ui.Column(c).Width(480).Margin(28, 0, 0, 0).Children(func() {
		a.renderTailnetLoginCard(c)
	})
}

// MARK: - Computer Dashboard (Header + True-Aspect Preview + Right Rail)

const desktopRightRailW = 234

func (a *App) remoteScreenAspect(connected bool, screen *ui.Bitmap) float32 {
	if connected {
		if disp, ok := a.chosenDisplay(); ok && disp.Bounds.Width > 0 && disp.Bounds.Height > 0 {
			r := float32(disp.Bounds.Width / disp.Bounds.Height)
			if r >= 1.25 && r <= 2.4 {
				return r
			}
		}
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

func (a *App) renderMacComputerDashboard(c *ui.Context, d sideDevice, screen *ui.Bitmap) {
	t := c.Theme()
	connected := a.sideConnected(d.pc) && a.conn != nil
	connecting := a.connecting && a.desiredEndpoint == d.pc.ep
	locked := a.isDeviceLocked(d)

	openSubpage := func(pg navPage) {
		a.deviceSel = d.key
		if connected {
			a.page = pg
			return
		}
		a.openComputer(d.pc, true)
		a.page = pg
		a.wantDesktop = false
	}

	openDesktopMode := func(viewOnly, fullscreen bool) {
		a.deviceSel = d.key
		if connected {
			a.openChosenDesktop(viewOnly, fullscreen)
			return
		}
		if a.settings.ViewOnly != viewOnly {
			a.settings.ViewOnly = viewOnly
			a.saveSettings()
		}
		a.wantDesktop = true
		a.wantFullscreen = fullscreen
		a.wantStayOnDevice = true
		a.openComputer(d.pc, true)
		a.page = navDevices
	}

	winW, winH := c.Size()
	mainW := winW
	if !a.sideHidden {
		mainW -= sidebarWidth
	}
	availLeftW := max(360, mainW-40-desktopRightRailW-16)
	availH := max(260, winH-148)
	aspect := a.remoteScreenAspect(connected, screen)
	previewW := availLeftW
	previewH := previewW / aspect
	if previewH > availH {
		previewH = availH
		previewW = previewH * aspect
	}

	ui.Scroll(c).Grow(1).Basis(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().Padding(6, 20, 20, 20).Gap(14).Children(func() {
			// 1. Header: Device title + status chips on the left; Send File / Power / text Disconnect on the right.
			a.renderDashboardHeader(c, d, connected, connecting, locked, openSubpage)

			if a.failedMsg != "" && !connected && !connecting {
				ui.Row(c).FillWidth().Padding(9, 14).Radius(10).AlignItems(ui.Center).Background(t.Danger.Alpha(0.10)).Children(func() {
					ui.Text(c, a.failedMsg).FontSize(12.5).TextColor(t.Danger).MinWidth(0)
				})
			}
			if a.unlockBannerMsg != "" && !a.unlockInProgress && connected {
				col := t.Success
				if a.unlockBannerIsErr {
					col = t.Danger
				}
				ui.Row(c).FillWidth().Padding(8, 12).Radius(9).Gap(8).AlignItems(ui.Center).Background(col.Alpha(0.10)).Children(func() {
					ui.Text(c, a.unlockBannerMsg).FontSize(12).TextColor(col).Grow(1).MinWidth(0)
					closeBtn := ui.ButtonBase(c.Key("dev-ulk-banner-x")).Size(22, 22).Radius(6).Center().Label(tr("关闭提示")).FocusRing(false)
					closeBtn.Children(func() { sf(c, "xmark", svgClose, 11).Color(col) })
					if closeBtn.Clicked() {
						a.unlockBannerMsg = ""
					}
				})
			}

			// 2. Two-column workspace: True-aspect Desktop Preview on the left, 3 compact cards on the right.
			ui.Row(c).FillWidth().Gap(16).AlignItems(ui.Start).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(10).AlignItems(ui.Center).Children(func() {
					if d.pc.server {
						a.renderServerPreviewCard(c, d, previewW, previewH, connected, connecting, openSubpage)
					} else {
						a.renderDesktopPreviewStage(c, d, screen, previewW, previewH, connected, connecting, locked, openDesktopMode)
					}
					a.renderPreviewFootStrip(c, previewW, connected)
				})
				ui.Column(c).Width(desktopRightRailW).Shrink(0).Gap(10).Children(func() {
					a.renderSessionsRailCard(c, d, connected, connecting, openSubpage)
					a.renderToolsRailCard(c, connected, connecting, openSubpage)
					a.renderConnectionRailCard(c, d, connected)
				})
			})
		})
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
	b.Background(bg).Border(0.5, border)
	b.Children(func() {
		if sym != "" && ic != nil {
			sf(c, sym, ic, 12.5).Color(fg)
		}
		ui.Text(c, label).FontSize(12.5).FontWeight(500).TextColor(fg).SingleLine()
	})
	return b
}

func (a *App) renderDashboardHeader(c *ui.Context, d sideDevice, connected, connecting, locked bool, openSubpage func(navPage)) {
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(10).Children(func() {
		ui.Row(c).FillWidth().Gap(16).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
			ui.Text(c, d.name).FontSize(20).FontWeight(600).SingleLine()
			ui.Row(c).Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
				switch {
				case connected && a.reconnecting:
					headerChip(c, t.Warning, "", nil, tr("正在重新连接…"), t.Warning)
				case connected:
					headerChip(c, t.Success, "", nil, tr("已连接"), t.Success)
				case connecting:
					headerChip(c, t.Warning, "", nil, tr("正在连接…"), t.Warning)
				default:
					headerChip(c, t.Success, "", nil, tr("在线"), t.Success)
				}
				headerChip(c, ui.Transparent, "", nil, a.computerRouteSummary(d, connected), t.TextMuted)
				if connected && a.rttMs > 0 {
					headerChip(c, ui.Transparent, "", nil, fmt.Sprintf("%d ms", a.rttMs), t.TextMuted)
				}
				if osLbl := a.computerOSLabel(d, connected); osLbl != "" {
					headerChip(c, ui.Transparent, "", nil, osLbl, t.TextMuted)
				}
				switch {
				case d.pc.server:
					headerChip(c, ui.Transparent, "", nil, tr("仅终端"), t.TextMuted)
				case locked:
					headerChip(c, ui.Transparent, "lock.fill", svgLock, tr("已锁屏"), t.Warning)
				case connected && len(a.snapshot.Displays) > 1:
					headerChip(c, ui.Transparent, "", nil, fmt.Sprintf(tr("%d 台显示器"), len(a.snapshot.Displays)), t.TextMuted)
				}
			})
		})

		// Top-right action buttons: Send File, Power menu, and text Disconnect.
		ui.Row(c).Gap(8).Shrink(0).AlignItems(ui.Center).Children(func() {
			if headerActionBtn(c, "dev-hdr-send", "square.and.arrow.up", svgUpload, tr("发送文件"), false).Clicked() && !connecting {
				if connected {
					a.pickAndSendFiles()
				} else {
					openSubpage(navChat)
				}
			}
			if connected && len(a.snapshot.Host.Power) > 0 {
				pBtn := ui.ButtonBase(c.Key("dev-hdr-power")).Height(30).Padding(0, 10).Radius(8).Gap(5).Shrink(0).
					AlignItems(ui.Center).Label(tr("电源")).FocusRing(false)
				pBg := t.Text.Alpha(0.055)
				if t.Dark {
					pBg = ui.RGBA(255, 255, 255, 0.065)
				}
				if pBtn.Hovered() {
					pBg = t.Text.Alpha(0.095)
				}
				pBtn.Background(pBg).Border(0.5, t.Text.Alpha(0.10))
				pBtn.Children(func() {
					sf(c, "power", svgPower, 12).Color(t.Text.Alpha(0.85))
					ui.Text(c, tr("电源")).FontSize(12.5).FontWeight(500).TextColor(t.Text.Alpha(0.88)).SingleLine()
					sf(c, "chevron.down", svgChevronDown, 9.5).Color(t.TextMuted)
				})
				pBtn.PopoverMenuButton(func(m *ui.Menu) {
					acts := a.snapshot.Host.Power
					has := func(act string) bool { return slices.Contains(acts, act) }
					if has(protocol.PowerLock) && m.Item(tr("锁定屏幕")).Chosen() {
						a.runRemotePower(c, protocol.PowerLock, tr("已锁定远端屏幕"))
					}
					if has(protocol.PowerDisplaySleep) && m.Item(tr("关闭显示器")).Chosen() {
						a.runRemotePower(c, protocol.PowerDisplaySleep, "")
					}
					if has(protocol.PowerSleep) && m.Item(tr("睡眠")).Chosen() {
						a.runRemotePower(c, protocol.PowerSleep, "")
					}
					if has(protocol.PowerRestart) || has(protocol.PowerShutdown) {
						m.Separator()
					}
					if has(protocol.PowerRestart) && m.Item(tr("重启…")).Chosen() {
						a.runRemotePower(c, protocol.PowerRestart, "")
					}
					if has(protocol.PowerShutdown) && m.Item(tr("关机…")).Danger().Chosen() {
						a.runRemotePower(c, protocol.PowerShutdown, "")
					}
				}, ui.PopoverMenuButtonOptions{
					At: ui.AnchorBottomEnd, Self: ui.AnchorTopEnd,
					Panel: func(p ui.Element) { p.Width(164).Radius(10) },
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
	openDesktopMode func(viewOnly, fullscreen bool),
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
	}
	stage.Children(func() {
		if screen != nil {
			ui.Image(c, screen).Fill().Fit(ui.Cover).Label(tr("屏幕预览"))
		} else if !locked {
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

		if locked {
			a.renderLockedPreviewOverlay(c, d, connected, connecting, openDesktopMode)
			return
		}

		// Top-left live status badge over preview.
		liveText := tr("在线预览")
		if connected {
			if a.lastFPS > 0 {
				liveText = fmt.Sprintf(tr("实时 · %d fps"), int(a.lastFPS))
			} else {
				liveText = tr("已连接 · 实时预览")
			}
		}
		ui.Row(c).Absolute().Left(14).Top(14).Height(26).Padding(0, 10).Radius(8).Gap(6).AlignItems(ui.Center).
			Background(ui.RGBA(18, 20, 26, 0.68)).Border(0.5, ui.RGBA(255, 255, 255, 0.14)).Children(func() {
			ui.Box(c).Size(6, 6).Radius(3).Background(ui.Hex("#32D74B"))
			ui.Text(c, liveText).FontSize(11.5).FontWeight(500).FontFeatures("tnum").TextColor(ui.RGB(255, 255, 255)).SingleLine()
		})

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
						a.maybeRequestScreenPeek()
					}
				}
			})
		}

		// Bottom gradient action bar: 进入桌面 | 仅观看 | 全屏
		if screen != nil {
			ui.Box(c).Absolute().Left(0).Right(0).Bottom(0).Height(96).
				Gradient(ui.RGBA(0, 0, 0, 0), ui.RGBA(0, 0, 0, 0.62), 180)
		}
		ui.Row(c).Absolute().Left(0).Right(0).Bottom(18).Gap(10).Justify(ui.Center).AlignItems(ui.Center).Children(func() {
			enterLabel := tr("进入桌面")
			if connecting {
				enterLabel = tr("正在连接…")
			}
			primary := ui.ButtonBase(c.Key("dev-card-enter")).Height(40).Padding(0, 22).Radius(999).Gap(8).
				AlignItems(ui.Center).Label(enterLabel).FocusRing(false)
			pBg := macAccent(t)
			if primary.Hovered() && !connecting {
				pBg = ui.Hex("#2190FF")
			}
			primary.Background(pBg).Shadow(0, 6, 20, 0, macAccent(t).Alpha(0.42))
			primary.Children(func() {
				if connecting {
					ui.Spinner(c).Size(14, 14)
				} else {
					sf(c, "play.display", svgDisplay, 15).Color(ui.RGB(255, 255, 255))
				}
				ui.Text(c, enterLabel).FontSize(14).FontWeight(600).TextColor(ui.RGB(255, 255, 255)).SingleLine()
			})
			if primary.Clicked() && !connecting {
				openDesktopMode(false, false)
			}

			secondaryPill := func(key, sym string, ic *ui.SVG, label string, onClick func()) {
				sec := ui.ButtonBase(c.Key(key)).Height(40).Padding(0, 16).Radius(999).Gap(6).
					AlignItems(ui.Center).Label(label).FocusRing(false)
				bg := ui.RGBA(24, 26, 32, 0.76)
				fg := ui.RGB(255, 255, 255)
				border := ui.RGBA(255, 255, 255, 0.18)
				if screen == nil && !t.Dark {
					bg = ui.RGBA(255, 255, 255, 0.92)
					fg = t.Text
					border = t.Text.Alpha(0.14)
				}
				if sec.Hovered() {
					if screen == nil && !t.Dark {
						bg = ui.RGB(255, 255, 255)
					} else {
						bg = ui.RGBA(38, 42, 52, 0.88)
					}
				}
				sec.Background(bg).Border(0.5, border)
				sec.Children(func() {
					if sym != "" && ic != nil {
						sf(c, sym, ic, 13.5).Color(fg.Alpha(0.9))
					}
					ui.Text(c, label).FontSize(13).FontWeight(500).TextColor(fg).SingleLine()
				})
				if sec.Clicked() && !connecting {
					onClick()
				}
			}

			secondaryPill("dev-card-viewonly", "eye", svgEye, tr("仅观看"), func() {
				openDesktopMode(true, false)
			})
			secondaryPill("dev-card-fullscreen", "arrow.up.left.and.arrow.down.right", svgFullScreen, tr("全屏"), func() {
				openDesktopMode(false, true)
			})
		})
	})
}

func (a *App) renderLockedPreviewOverlay(
	c *ui.Context,
	d sideDevice,
	connected, connecting bool,
	openDesktopMode func(viewOnly, fullscreen bool),
) {
	t := c.Theme()
	ui.Box(c).Absolute().Left(0).Right(0).Top(0).Bottom(0).Background(ui.RGBA(12, 15, 24, 0.74))

	ui.Column(c).Absolute().Left(0).Right(0).Top(0).Bottom(0).Padding(24).AlignItems(ui.Center).Justify(ui.Center).Gap(10).Children(func() {
		ui.Box(c).Size(54, 54).Radius(27).Center().
			Background(ui.RGBA(255, 255, 255, 0.12)).Border(1, ui.RGBA(255, 255, 255, 0.18)).Children(func() {
			sf(c, "lock.fill", svgLock, 22).Color(ui.RGB(255, 255, 255))
		})
		ui.Text(c, fmt.Sprintf(tr("%s 已锁屏"), d.name)).FontSize(17.5).FontWeight(600).TextColor(ui.RGB(255, 255, 255)).SingleLine()

		if !connected {
			ui.Text(c, tr("端到端加密传输登录密码 · 解锁后直接进入桌面")).FontSize(12).TextColor(ui.RGBA(255, 255, 255, 0.70)).SingleLine()
			ui.Row(c).Gap(10).Margin(4, 0, 0, 0).AlignItems(ui.Center).Children(func() {
				lbl := tr("解锁并进入 →")
				if connecting {
					lbl = tr("正在连接…")
				}
				btn := ui.ButtonBase(c.Key("dev-lock-conn")).Height(40).Padding(0, 22).Radius(999).Gap(8).
					AlignItems(ui.Center).Background(macAccent(t)).Shadow(0, 6, 20, 0, macAccent(t).Alpha(0.42)).
					Label(lbl).FocusRing(false)
				btn.Children(func() {
					if connecting {
						ui.Spinner(c).Size(14, 14)
					}
					ui.Text(c, lbl).FontSize(14).FontWeight(600).TextColor(ui.RGB(255, 255, 255)).SingleLine()
				})
				if btn.Clicked() && !connecting {
					openDesktopMode(false, false)
				}
				vo := ui.ButtonBase(c.Key("dev-lock-vo-pre")).Height(40).Padding(0, 18).Radius(999).Center().
					Background(ui.RGBA(255, 255, 255, 0.14)).Border(0.5, ui.RGBA(255, 255, 255, 0.20)).
					Label(tr("仅观看")).FocusRing(false)
				vo.Children(func() {
					ui.Text(c, tr("仅观看")).FontSize(13).FontWeight(500).TextColor(ui.RGB(255, 255, 255)).SingleLine()
				})
				if vo.Clicked() && !connecting {
					openDesktopMode(true, false)
				}
			})
			return
		}

		h := a.snapshot.Host
		autoUnlock, saved := a.authStore.GetUnlockMeta(h.HostID)

		if a.unlockInProgress {
			ui.Row(c).Gap(8).Padding(8, 0).AlignItems(ui.Center).Children(func() {
				ui.Spinner(c).Size(15, 15)
				ui.Text(c, tr("正在唤醒并解锁远端 Mac…")).FontSize(13).TextColor(ui.RGBA(255, 255, 255, 0.85)).SingleLine()
			})
			return
		}

		if saved && !a.unlockEditorOpen {
			ui.Text(c, tr("已保存登录密码 · 端到端加密发送")).FontSize(12).TextColor(ui.RGBA(255, 255, 255, 0.72)).SingleLine()
			ui.Row(c).Gap(10).Margin(4, 0, 0, 0).AlignItems(ui.Center).Children(func() {
				ulk := ui.ButtonBase(c.Key("dev-lock-saved-go")).Height(40).Padding(0, 24).Radius(999).Gap(8).
					AlignItems(ui.Center).Background(macAccent(t)).Shadow(0, 6, 20, 0, macAccent(t).Alpha(0.45)).
					Label(tr("解锁并进入 →")).FocusRing(false)
				ulk.Children(func() {
					ui.Text(c, tr("解锁并进入 →")).FontSize(14).FontWeight(600).TextColor(ui.RGB(255, 255, 255)).SingleLine()
				})
				if ulk.Clicked() {
					a.wantDesktop = true
					a.wantFullscreen = false
					a.TriggerSavedUnlockNow()
				}
				vo := ui.ButtonBase(c.Key("dev-lock-saved-vo")).Height(40).Padding(0, 18).Radius(999).Center().
					Background(ui.RGBA(255, 255, 255, 0.14)).Border(0.5, ui.RGBA(255, 255, 255, 0.20)).
					Label(tr("仅观看")).FocusRing(false)
				vo.Children(func() {
					ui.Text(c, tr("仅观看")).FontSize(13).FontWeight(500).TextColor(ui.RGB(255, 255, 255)).SingleLine()
				})
				if vo.Clicked() {
					openDesktopMode(true, false)
				}
			})
			ui.Row(c).Gap(12).Margin(4, 0, 0, 0).AlignItems(ui.Center).Children(func() {
				au := autoUnlock
				chk := ui.ButtonBase(c.Key("dev-lock-auto-chk")).Padding(3, 6).Radius(6).Gap(6).AlignItems(ui.Center).
					Label(tr("下次锁屏时自动解锁")).FocusRing(false)
				chk.Children(func() {
					boxBg := ui.RGBA(255, 255, 255, 0.14)
					if au {
						boxBg = macAccent(t)
					}
					ui.Box(c).Size(15, 15).Radius(4).Center().Background(boxBg).Border(0.5, ui.RGBA(255, 255, 255, 0.3)).Children(func() {
						if au {
							sf(c, "checkmark", svgCheck, 10).Color(ui.RGB(255, 255, 255))
						}
					})
					ui.Text(c, tr("下次锁屏时自动解锁")).FontSize(11.5).TextColor(ui.RGBA(255, 255, 255, 0.75)).SingleLine()
				})
				if chk.Clicked() {
					_ = a.authStore.SetAutoUnlock(h.HostID, !au)
				}
				edit := ui.ButtonBase(c.Key("dev-lock-edit")).Padding(3, 6).Radius(6).Label(tr("修改密码")).FocusRing(false)
				edit.Children(func() {
					ui.Text(c, tr("修改密码")).FontSize(11.5).TextColor(ui.Hex("#6CB4FF")).SingleLine()
				})
				if edit.Clicked() {
					a.unlockEditorOpen = true
				}
			})
			return
		}

		// Inline password entry when no password is saved yet (or editing).
		sub := tr("输入远端系统登录密码 · 端到端加密发送")
		if h.LoginUser != "" {
			sub = fmt.Sprintf(tr("输入「%s」的登录密码 · 端到端加密发送"), h.LoginUser)
		}
		ui.Text(c, sub).FontSize(12).TextColor(ui.RGBA(255, 255, 255, 0.72)).SingleLine()
		if a.unlockBannerIsErr && a.unlockBannerMsg != "" {
			ui.Text(c, a.unlockBannerMsg).FontSize(12).TextColor(ui.Hex("#FF8A80")).MaxWidth(360).TextAlign(ui.Center)
		}
		ui.Column(c).Width(280).Gap(8).Margin(4, 0, 0, 0).Children(func() {
			in := ui.TextInput(c.Key("dev-lock-pwd"), &a.unlockPasswordDraft).
				Password().Placeholder(tr("输入密码…")).ReturnKey(ui.ReturnDone).FillWidth().Height(34).Radius(8).
				Background(ui.RGBA(255, 255, 255, 0.14)).TextColor(ui.RGB(255, 255, 255))
			if in.Submitted() && a.unlockPasswordDraft != "" {
				a.wantDesktop = true
				a.SubmitUnlockWithDraft(false)
			}
		})
		ui.Row(c).Gap(10).Margin(2, 0, 0, 0).AlignItems(ui.Center).Children(func() {
			ulk := ui.ButtonBase(c.Key("dev-lock-submit")).Height(38).Padding(0, 20).Radius(999).Center().
				Background(macAccent(t)).Label(tr("解锁并进入 →")).FocusRing(false)
			ulk.Children(func() {
				ui.Text(c, tr("解锁并进入 →")).FontSize(13.5).FontWeight(600).TextColor(ui.RGB(255, 255, 255)).SingleLine()
			})
			if ulk.Clicked() && a.unlockPasswordDraft != "" {
				a.wantDesktop = true
				a.SubmitUnlockWithDraft(false)
			}
			vo := ui.ButtonBase(c.Key("dev-lock-pwd-vo")).Height(38).Padding(0, 16).Radius(999).Center().
				Background(ui.RGBA(255, 255, 255, 0.14)).Border(0.5, ui.RGBA(255, 255, 255, 0.20)).
				Label(tr("仅观看")).FocusRing(false)
			vo.Children(func() {
				ui.Text(c, tr("仅观看")).FontSize(13).FontWeight(500).TextColor(ui.RGB(255, 255, 255)).SingleLine()
			})
			if vo.Clicked() {
				openDesktopMode(true, false)
			}
			if saved && a.unlockEditorOpen {
				cancel := ui.ButtonBase(c.Key("dev-lock-cancel")).Height(38).Padding(0, 12).Radius(999).Center().
					Label(tr("取消")).FocusRing(false)
				cancel.Children(func() {
					ui.Text(c, tr("取消")).FontSize(12.5).TextColor(ui.RGBA(255, 255, 255, 0.72)).SingleLine()
				})
				if cancel.Clicked() {
					a.unlockEditorOpen = false
					a.unlockPasswordDraft = ""
				}
			}
		})
		chk := ui.ButtonBase(c.Key("dev-lock-save-chk")).Padding(3, 6).Radius(6).Gap(6).Margin(2, 0, 0, 0).
			AlignItems(ui.Center).Label(tr("下次锁屏时自动解锁")).FocusRing(false)
		chk.Children(func() {
			boxBg := ui.RGBA(255, 255, 255, 0.14)
			if a.unlockSaveChecked {
				boxBg = macAccent(t)
			}
			ui.Box(c).Size(15, 15).Radius(4).Center().Background(boxBg).Border(0.5, ui.RGBA(255, 255, 255, 0.3)).Children(func() {
				if a.unlockSaveChecked {
					sf(c, "checkmark", svgCheck, 10).Color(ui.RGB(255, 255, 255))
				}
			})
			ui.Text(c, tr("下次锁屏时自动解锁")).FontSize(11.5).TextColor(ui.RGBA(255, 255, 255, 0.75)).SingleLine()
		})
		if chk.Clicked() {
			a.unlockSaveChecked = !a.unlockSaveChecked
		}
	})
}

func (a *App) renderPreviewFootStrip(c *ui.Context, w float32, connected bool) {
	t := c.Theme()
	ui.Row(c).Width(w).Padding(4, 6).Gap(10).AlignItems(ui.Center).Children(func() {
		if connected {
			sf(c, "square.and.arrow.up", svgUpload, 11.5).Color(t.TextMuted)
			ui.Text(c, tr("将文件拖入上方画面可直接发到远端")).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
			ui.Spacer(c)
			clipBtn := ui.ButtonBase(c.Key("dev-foot-clip")).Padding(3, 8).Radius(6).Gap(5).
				AlignItems(ui.Center).Label(tr("发送剪贴板")).FocusRing(false)
			if clipBtn.Hovered() {
				clipBtn.Background(t.Text.Alpha(0.06))
			}
			clipBtn.Children(func() {
				sf(c, "doc.on.clipboard", svgClipboard, 11).Color(t.TextMuted)
				ui.Text(c, tr("发送剪贴板")).FontSize(11.5).TextColor(t.Text.Alpha(0.78)).SingleLine()
			})
			if clipBtn.Clicked() {
				a.PushClipboardToRemote()
				c.Toast(tr("已把本机剪贴板发到电脑"))
			}
		} else {
			ui.Text(c, tr("快捷键 ⌘1–⌘9 快速切换在线电脑")).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
		}
	})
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

func (a *App) renderSessionsRailCard(c *ui.Context, d sideDevice, connected, connecting bool, openSubpage func(navPage)) {
	t := c.Theme()
	railCard(c, func() {
		ui.Text(c, tr("会话")).FontSize(12).FontWeight(600).TextColor(t.TextMuted).Padding(2, 6, 4, 6)

		count := 0
		if connected {
			for _, app := range a.snapshot.Apps {
				if app.Category != protocol.CategoryAICoding {
					continue
				}
				for _, w := range app.Windows {
					if count >= 3 {
						break
					}
					count++
					win, app := w, app
					label := app.Name
					row := ui.ButtonBase(c.Key(fmt.Sprintf("rail-ai-%d", win.WindowID))).FillWidth().Height(34).Padding(0, 6).Radius(8).Gap(8).
						AlignItems(ui.Center).Label(label).Tooltip(app.Name + " — " + win.Title).FocusRing(false)
					if row.Hovered() {
						row.Background(t.Text.Alpha(0.05))
					}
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
			}
			for _, s := range a.snapshot.Sessions {
				if !s.Running || count >= 4 {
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
			hint := tr("连上后显示 AI 与终端会话")
			if connected {
				hint = tr("暂无活跃 AI 或终端会话")
			}
			ui.Text(c, hint).FontSize(11.5).TextColor(t.TextMuted).Padding(4, 6)
		}

		ui.Box(c).FillWidth().Height(0.5).Margin(2, 6).Background(t.Text.Alpha(0.07))
		newBtn := ui.ButtonBase(c.Key("rail-new-term")).FillWidth().Height(32).Padding(0, 6).Radius(8).Gap(7).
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
	})
}

func (a *App) countRemoteWindows() int {
	n := 0
	for _, app := range a.snapshot.Apps {
		if app.Category == protocol.CategoryTerminal {
			continue
		}
		n += len(app.Windows)
	}
	return n
}

func (a *App) renderToolsRailCard(c *ui.Context, connected, connecting bool, openSubpage func(navPage)) {
	t := c.Theme()
	railCard(c, func() {
		ui.Text(c, tr("工具")).FontSize(12).FontWeight(600).TextColor(t.TextMuted).Padding(2, 6, 4, 6)

		toolRow := func(key, sym string, ic *ui.SVG, label string, pg navPage, dimmed bool, trailing func()) {
			b := ui.ButtonBase(c.Key("rail-tool-" + key)).FillWidth().Height(33).Padding(0, 6).Radius(8).Gap(8).
				AlignItems(ui.Center).Label(label).FocusRing(false)
			if b.Hovered() {
				b.Background(t.Text.Alpha(0.05))
			}
			iconCol := t.Text.Alpha(0.75)
			txtCol := t.Text.Alpha(0.92)
			if dimmed {
				iconCol = t.Text.Alpha(0.42)
				txtCol = t.TextMuted
			}
			b.Children(func() {
				ui.Box(c).Size(18, 18).Shrink(0).Center().Children(func() {
					sf(c, sym, ic, 13.5).Color(iconCol)
				})
				ui.Text(c, label).FontSize(12.5).FontWeight(map[bool]int{true: 400, false: 500}[dimmed]).TextColor(txtCol).Grow(1).MinWidth(0).SingleLine()
				if trailing != nil {
					trailing()
				}
				sf(c, "chevron.right", svgChevronRight, 10).Color(t.TextMuted.Alpha(map[bool]float32{true: 0.6, false: 1}[dimmed]))
			})
			if b.Clicked() && !connecting {
				openSubpage(pg)
			}
		}

		toolRow("chat", "bubble.left.and.text.bubble.right", svgChat, tr("聊天"), navChat, false, func() {
			if connected && a.chatUnread > 0 {
				ui.Box(c).Size(7, 7).Radius(3.5).Shrink(0).Background(t.Danger)
			}
		})
		toolRow("ports", "arrow.left.arrow.right", svgArrows, tr("端口转发"), navPorts, false, func() {
			if connected && a.forwardCount() > 0 {
				ui.Text(c, strconv.Itoa(a.forwardCount())).FontSize(11.5).FontFeatures("tnum").TextColor(t.TextMuted).SingleLine()
			}
		})
		ui.Box(c).FillWidth().Height(0.5).Margin(2, 6).Background(t.Text.Alpha(0.06))
		// De-emphasized single-window mode at the bottom of Tools.
		toolRow("wins", "macwindow", svgWindow, tr("单个窗口"), navWindows, true, func() {
			if connected {
				if n := a.countRemoteWindows(); n > 0 {
					ui.Text(c, strconv.Itoa(n)).FontSize(11.5).FontFeatures("tnum").TextColor(t.TextMuted).SingleLine()
				}
			}
		})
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
