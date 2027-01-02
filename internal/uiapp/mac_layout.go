package uiapp

import (
	"fmt"
	"net/url"
	"runtime"
	"sort"
	"strings"
	"time"

	"anyremote/internal/devname"
	"anyremote/internal/tailnet"

	"github.com/egoist/mygo/ui"
)

// MARK: - Desktop layout
//
// The sidebar is drawn in mac_sidebar.go. The main area has the page's name on the left of its bar
// and what can be done to it on the right.

// computerStatus says how a computer is now, and in what color.
func (a *App) computerStatus(c *ui.Context, sc sideComputer, reachable bool) (string, ui.Color) {
	t := c.Theme()
	failed := a.failureAt(sc.ep)
	switch {
	case a.connecting && sc.ep != "" && a.desiredEndpoint == sc.ep:
		return tr("正在连接…"), t.TextMuted
	case a.sideConnected(sc) || a.otherConnected(sc):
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
		a.connectToHost(append([]string{sc.ep}, sc.eps...), sc.id)
		if a.page != navTerminals {
			a.page = navDevices
		}
		a.leaveStreamIfOpen()
	}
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
		ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(20, side, bottom, side).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(680).Gap(22).Children(body)
		})
	})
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
	case !a.tailnetSignedIn() && !a.grouped() && !a.signedIn():
		return tr("可在同一局域网内请求连接"), t.TextMuted
	}
	if n := len(a.localHost.ActiveClients()); n > 0 {
		return fmt.Sprintf(tr("%d 台设备正在连接"), n), t.Success
	}
	return tr("其他设备可以连接"), t.Success
}

// myPhone is a phone in 我的设备: paired with this computer, or connected here.
type myPhone struct {
	id, name, status string
	tailnetIP        string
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
	return a.phonesWithPeers(tailnet.Current().Peers)
}

func (a *App) phonesWithPeers(peers []tailnet.Peer) []myPhone {
	active := map[string]bool{}
	if a.localHost != nil {
		for _, cl := range a.localHost.ActiveClients() {
			active[cl.DeviceID] = true
		}
	}
	// One row a device: the computers listed above aren't again here (a Mac connected to this one as
	// a client), and group members can have identical display names.
	norm := func(n string) string { return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(n), ".local")) }
	seen, seenName := map[string]bool{}, map[string]bool{norm(hostDisplayName()): true}
	for _, sc := range a.sidebarComputers() {
		seen[sc.id] = true
		seenName[norm(sc.name)] = true
	}
	linked := a.knownSidebarDevices()
	for _, d := range linked {
		if d.IsSelf || d.isComputer() {
			seen[d.DeviceID] = true
			if d.DeviceName != "" {
				seenName[norm(d.DeviceName)] = true
			}
		}
	}
	var out []myPhone
	add := func(id, name, idle string, paired bool) {
		if seen[id] {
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
	for _, d := range linked {
		if !d.IsSelf && !d.isComputer() {
			sub := tr("手机")
			if ago := offlineAgoText(d.LastSeen); ago != "" {
				sub += " · " + ago
			}
			add(d.DeviceID, firstNonEmpty(d.DeviceName, tr("手机")), sub, false)
		}
	}
	isDesktopPlatform := func(p string) bool {
		switch strings.ToLower(strings.TrimSpace(p)) {
		case "darwin", "windows", "linux":
			return true
		}
		return false
	}
	if a.localHost != nil {
		for _, p := range a.localHost.TrustedPeers() {
			if isDesktopPlatform(p.Platform) {
				continue
			}
			add(p.DeviceID, p.DeviceName, tr("已配对"), true)
		}
		for _, cl := range a.localHost.ActiveClients() {
			if isDesktopPlatform(cl.Platform) {
				continue
			}
			add(cl.DeviceID, cl.DeviceName, "", false)
		}
	}
	// Prefer an authenticated, named row over a duplicate network listing.
	// A peer's self-reported tag never grants trust or selects a chat target.
	if len(peers) > 0 {
		known := make(map[string]bool, len(seen))
		for id := range seen {
			if id != "" {
				known[tailnet.DeviceTag(id)] = true
			}
		}
		byTag := map[string]int{}
		for _, peer := range peers {
			osLow := strings.ToLower(strings.TrimSpace(peer.OS))
			if osLow != "ios" && osLow != "ipados" && osLow != "android" && !isPhoneName(peer.Name) {
				continue
			}
			tag := tailnet.HostnameTag(peer.Name)
			if known[tag] || (tag == "" && peer.NodeID == "" && seenName[norm(peer.Name)]) {
				continue
			}
			ip := ""
			if len(peer.IPs) > 0 {
				ip = peer.IPs[0]
			}
			id := "ts:" + firstNonEmpty(peer.NodeID, ip, peer.Name)
			if seen[id] {
				continue
			}
			seen[id] = true
			p := myPhone{id: id, name: firstNonEmpty(peer.Name, tr("未命名设备")), tailnetIP: ip, on: peer.Online, status: tr("离线") + " · Tailscale"}
			if peer.Online {
				p.status = tr("在线") + " · Tailscale"
			}
			if tag != "" {
				if idx, ok := byTag[tag]; ok {
					if p.on && !out[idx].on {
						out[idx] = p
					}
					continue
				}
				byTag[tag] = len(out)
			}
			out = append(out, p)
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
		if !a.stuckConnecting() {
			ui.Text(c, tr("第一次连接可能要几秒")).FontSize(12).TextColor(t.TextMuted)
			return
		}
		ui.Text(c, tr("连接耗时较长，正在重试…")).FontSize(12).TextColor(t.TextMuted)
		ui.Row(c).Children(func() { a.connectionFeedbackLink(c, "fb-stuck") })
	})
}

// shrunkWindowCount is how many of the computer's windows are still at a phone's size.
func (a *App) shrunkWindowCount() int {
	n := 0
	for _, app := range a.snapshot.Apps {
		for _, w := range app.Windows {
			if w.BundleID == "com.snowremote.app" || w.BundleID == "dev.anyremote.app" || strings.EqualFold(w.AppName, "SnowRemote") || strings.EqualFold(w.AppName, "AnyRemote") {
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
	msg := tr("检测到上次使用手机「跟随手机」调整的窗口仍保持窄屏尺寸。")
	if n := a.shrunkWindowCount(); n > 0 {
		msg = fmt.Sprintf(tr("检测到 %d 个窗口仍保持手机「跟随手机」窄屏尺寸。"), n)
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
