package uiapp

import (
	"anyremote/internal/account"
	"anyremote/internal/devicegroup"
	"anyremote/internal/host"
	"github.com/egoist/mygo/ui"
	"github.com/gorilla/websocket"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const defaultSupportService = devicegroup.DefaultService

type groupUI struct {
	members       []devicegroup.Device
	activityOff   bool
	group         *devicegroup.Client
	groupHostMu   sync.Mutex
	groupHost     atomic.Pointer[host.Server]
	matchInput    string
	groupRemoveID string
}

func (a *App) supportService() string {
	if s := strings.TrimSpace(a.settings.AccountService); s != "" {
		return s
	}
	return defaultSupportService
}

func devicePlatform() string {
	switch runtime.GOOS {
	case "darwin":
		return "mac"
	case "ios", "android", "windows", "linux":
		return runtime.GOOS
	}
	return runtime.GOOS
}

var activityAutoReport = true

// Viewer windows save their own copies of ui_settings.json. Keep the
// opt-out separate so a stale viewer cannot turn reporting back on.
func (a *App) activityPreferencePath() string {
	return filepath.Join(dirOrDefault(a.configDir), "activity.off")
}

func (a *App) loadActivityPreference() {
	_, err := os.Stat(a.activityPreferencePath())
	a.activityOff = !os.IsNotExist(err)
}

func (a *App) setActivityEnabled(on bool) {
	path := a.activityPreferencePath()
	if on {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			a.errorBanner = tr("无法保存统计设置")
			return
		}
	} else if err := os.WriteFile(path, nil, 0600); err != nil {
		a.errorBanner = tr("无法保存统计设置")
	}
	a.activityOff = !on
	a.reportActivity()
}

func (a *App) reportActivity() {
	if activityAutoReport && !a.viewer && !a.simulateMobile && !a.activityOff && a.win != nil {
		account.ReportActivity(a.authStore.Dir(), a.supportService(), devicePlatform(), shownVersion(), false)
	}
}

type groupDevice struct {
	DeviceID   string
	DeviceName string
	Platform   string
	LastSeen   int64
	IsSelf     bool
}

func (d groupDevice) isComputer() bool {
	switch d.Platform {
	case "ios", "android":
		return false
	case "":
		return !isPhoneName(d.DeviceName)
	}
	return true
}

// Prefer a recently discovered name when displaying a group member.
func (a *App) groupDevices() []groupDevice {
	for _, dh := range a.discovered {
		if n := strings.TrimSuffix(dh.Host.Hostname, ".local"); n != "" && dh.Host.HostID != "" {
			if a.heardNames == nil {
				a.heardNames = map[string]string{}
			}
			a.heardNames[dh.Host.HostID] = n
		}
	}
	out := a.registeredDevices()
	for i, d := range out {
		if n := a.heardNames[d.DeviceID]; n != "" && d.isComputer() {
			out[i].DeviceName = n
		}
	}
	return out
}

func (a *App) registeredDevices() []groupDevice {
	var list []groupDevice
	for _, d := range a.members {
		list = append(list, groupDevice{DeviceID: d.ID, DeviceName: d.Name, Platform: d.Platform, IsSelf: d.Self})
	}
	return list
}
func (a *App) grouped() bool { return a.group != nil && len(a.members) > 0 }
func (a *App) groupDeviceEndpoint(d groupDevice) (ep, via string) {
	for _, dh := range a.discovered {
		if dh.Host.HostID == d.DeviceID {
			if dh.Source == "group" {
				return dh.Endpoint, tr("跨网中继")
			}
			if dh.Source == "tailscale" {
				return dh.Endpoint, "Tailscale"
			}
			return dh.Endpoint, tr("局域网")
		}
	}
	return "", ""
}

// inDeviceGroup reports whether the device with this ID is one of the other group members.
func (a *App) inDeviceGroup(deviceID string) bool {
	if deviceID == "" {
		return false
	}
	for _, d := range a.groupDevices() {
		if d.DeviceID == deviceID && !d.IsSelf {
			return true
		}
	}
	return false
}

// connectedTo reports whether the current connection reaches the device with this ID.
func (a *App) connectedTo(deviceID string) bool {
	return a.conn != nil && a.snapshot.Host.HostID == deviceID
}

// groupDeviceName is the local device name. A phone's hostname says nothing
// useful (iOS reports "localhost", and the simulator the Mac's name), so phones go by what they are.
func groupDeviceName(hostname string) string {
	switch runtime.GOOS {
	case "ios":
		return "iPhone"
	case "android":
		return tr("Android 手机")
	}
	return hostname
}

func isPhoneName(name string) bool {
	return strings.HasPrefix(name, "iPhone") || strings.HasPrefix(name, "iPad") || strings.HasPrefix(name, "Android")
}

func deviceIcon(d groupDevice) (string, *ui.SVG) {
	if d.isComputer() {
		return "laptopcomputer", svgLaptop
	}
	return "iphone", svgPhone
}

// card is the page's rounded panel: a System Settings group on a Mac, a large rounded panel on a phone.
func card(c *ui.Context, fn func()) {
	t := c.Theme()
	if macStyle {
		ui.Column(c).FillWidth().Padding(14).Gap(10).Radius(12).Background(macGroupFill(t)).Children(fn)
		return
	}
	ui.Column(c).FillWidth().Padding(16).Gap(12).Radius(22).Background(t.Surface).Children(fn)
}

// styledField sizes a text input for where it shows: a macOS text field, or a phone's tall one.
func styledField(c *ui.Context, in ui.Element) ui.Element {
	if macStyle {
		return macField(c, in).Height(28)
	}
	return in.Height(46).Radius(14).Background(c.Theme().Background)
}

// prefsLinkRow is a row that opens a page; all of it is the button.
func prefsLinkRow(c *ui.Context, key, title, sub string) bool {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).FillWidth().MinHeight(44).Padding(8, 16).Gap(12).
		AlignItems(ui.Center).Label(title).FocusRing(false)
	if b.Hovered() {
		b.Background(t.Text.Alpha(0.04))
	}
	b.Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, title).FontSize(13)
			if sub != "" {
				ui.Text(c, sub).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
			}
		})
		sf(c, "chevron.right", svgChevronRight, 11).Color(t.TextMuted)
	})
	return b.Clicked()
}

func (a *App) setupGroup() {
	a.loadActivityPreference()
	g := devicegroup.New(a.authStore, devicePlatform())
	a.group = g
	a.members = g.State().Devices
	g.Accept = func(ws *websocket.Conn, id string) {
		if h := a.groupHost.Load(); h != nil {
			h.AcceptGroup(ws, id)
		} else {
			ws.Close()
		}
	}
	g.Changed = func(s devicegroup.State, removed []string) {
		keys := map[string]string{}
		for _, d := range s.Devices {
			if !d.Self {
				keys[d.ID] = d.Key
			}
		}
		a.authStore.SetGroupHosts(keys)
		a.groupHostMu.Lock()
		if h := a.groupHost.Load(); h != nil {
			h.SetGroup(g.State(), removed)
		}
		a.groupHostMu.Unlock()
		a.scanner.SetGroup(s)
		a.runUI(func() {
			a.members = s.Devices
			for _, id := range removed {
				a.disconnectOther(id)
				if a.connectedTo(id) {
					a.disconnectRemote()
				}
			}
			if s.Request != "" && !a.pairDialogOpen {
				a.openPairDialog()
				a.bringForward()
			}
		})
	}
	if !a.viewer && !a.beside {
		go g.Run(a.scanCtx)
	}
}
func (a *App) openPairDialog() { a.addOpen = false; a.pairDialogOpen = true; a.matchInput = "" }
func (a *App) renderPairDialog(c *ui.Context) {
	macDialog(c, &a.pairDialogOpen, tr("关联设备"), "", func() {
		a.pairControls(c)
		phase := a.group.State().Phase
		closeText := tr("完成")
		switch phase {
		case "code", "request", "waiting", "starting":
			closeText = tr("取消匹配")
		}
		if macButton(c.Key("group-done"), closeText, phase == "paired").Clicked() {
			a.pairDialogOpen = false
		}
	})
	if !a.pairDialogOpen {
		a.group.Command("dismiss", "")
	}
}
func (a *App) pairControls(c *ui.Context) {
	s := a.group.State()
	hint := func(text string) { ui.Text(c, tr(text)).FontSize(13).LineHeight(1.45).TextColor(c.Theme().TextMuted) }
	switch s.Phase {
	case "paired":
		ui.Text(c, tr("已关联")).FontSize(18).FontWeight(600).TextColor(c.Theme().Success)
		hint("设备已加入「我的设备」。在控制端点选电脑，两边显示的连接码一致时，在被控电脑上点「允许」。")
		return
	case "waiting":
		ui.Text(c, tr("等待对方确认")).FontSize(16).FontWeight(600)
		hint("回到显示匹配码的设备，核对本机名称后点「允许关联」。")
		return
	case "starting":
		hint("正在连接…")
		return
	}
	if s.Request != "" {
		hint("请核对设备名称和编号。只允许你正在操作的设备加入。")
		ui.Text(c, tr("允许加入设备组？")+" "+askerName(s.Name)+" · "+s.Request).FontSize(14)
		ui.Row(c).Gap(10).Children(func() {
			if macButton(c.Key("group-deny"), tr("拒绝"), false).Clicked() {
				a.group.Command("deny", s.Request)
			}
			if macButton(c.Key("group-approve"), tr("允许关联"), true).Clicked() {
				a.group.Command("approve", s.Request)
			}
		})
	} else {
		if len(s.Code) == 6 {
			hint("在另一台设备打开「关联设备」，输入下方匹配码，然后回到这里确认。")
			ui.Text(c, s.Code[:3]+" "+s.Code[3:]).FontSize(32).FontWeight(600)
			hint("匹配码 5 分钟内有效，仅可使用一次")
			ui.Text(c, tr("有效至")+" "+time.Unix(s.Expires, 0).Format("15:04:05")).FontSize(12).TextColor(c.Theme().TextMuted)
			if macLink(c, "another-code", tr("重新生成")) {
				a.group.Command("create", "")
			}
			return
		}
		hint("两台设备都打开 SnowRemote。生成匹配码后，在另一台设备的「关联设备」里输入。")

		if macButton(c.Key("group-code"), tr("生成匹配码"), false).Clicked() {
			a.group.Command("create", "")
		}
		hint("另一台设备已经显示匹配码？在这里输入。")
		ui.Row(c).FillWidth().Gap(10).Children(func() {
			input := styledField(c, ui.TextInput(c.Key("group-input"), &a.matchInput).Autocorrect(false).Placeholder(tr("输入对方的 6 位匹配码"))).Grow(1)
			if macButton(c.Key("group-join"), tr("关联"), true).Clicked() || input.Submitted() {
				a.group.Command("join", a.matchInput)
				a.matchInput = ""
			}
		})
	}
	if s.Message != "" {
		ui.Text(c, tr(s.Message)).FontSize(13).TextColor(c.Theme().TextMuted)
	}
}
func (a *App) renderDeviceGroup(c *ui.Context) {
	card(c, func() {
		ui.Text(c, tr("我的设备组")).FontSize(15).FontWeight(600)
		if macButton(c.Key("group-add"), tr("关联设备"), true).Clicked() {
			a.openPairDialog()
		}
		s := a.group.State()
		if s.Message != "" {
			ui.Text(c, tr(s.Message)).FontSize(12).TextColor(c.Theme().TextMuted)
		}
		for _, d := range s.Devices {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				title, action := askerName(d.Name), tr("移除")
				if d.Self {
					title += " · " + tr("本机")
					action = tr("退出设备组")
				} else if d.Online {
					title += " · " + tr("在线")
				} else {
					title += " · " + tr("离线")
				}
				ui.Text(c, title).FontSize(13).SingleLine().Grow(1)
				if a.groupRemoveID == d.ID {
					if macButton(c.Key("keep-"+d.ID), tr("取消"), false).Clicked() {
						a.groupRemoveID = ""
					}
					if dangerButton(c, "yes-"+d.ID, tr("确认")+action) {
						a.group.Command("remove", d.ID)
						a.groupRemoveID = ""
					}
				} else if macButton(c.Key("remove-"+d.ID), action, false).Clicked() {
					a.groupRemoveID = d.ID
				}
			})
		}
	})
}
func (a *App) renderGroupPrefs(c *ui.Context) {
	a.renderDeviceGroup(c)
	a.renderTailnetSummary(c)
	prefsSection(c, tr("其他网络"), func() {
		prefsRows(c, func(c *ui.Context) {
			if prefsLinkRow(c, "prefs-wireguard", "WireGuard", a.wireguardSummary()) {
				a.prefsSub = "wireguard"
			}
		})
	})
}
func (a *App) groupMark(c *ui.Context, size float32) {
	sf(c, "network", svgNetwork, size).Color(c.Theme().Accent)
}
func (a *App) HandleOpenURL(raw string) {
	if raw == "snowremote://pair" || raw == "anyremote://pair" {
		a.runUI(a.openPairDialog)
	}
}
