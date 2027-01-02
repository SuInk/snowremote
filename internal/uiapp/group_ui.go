package uiapp

import (
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/gorilla/websocket"

	"anyremote/internal/devicegroup"
	"anyremote/internal/host"
)

type groupUI struct {
	members       []devicegroup.Device
	group         *devicegroup.Client
	groupHostMu   sync.Mutex
	groupHost     atomic.Pointer[host.Server]
	groupCopiedAt time.Time
	groupRemoveID string
}

type groupDevice = acctDevice

func (a *App) linkedDevices() []acctDevice {
	devices := a.accountDevices()
	seen := make(map[string]bool, len(devices))
	for _, d := range devices {
		seen[d.DeviceID] = true
	}
	for _, d := range a.groupDevices() {
		if !seen[d.DeviceID] {
			devices = append(devices, d)
		}
	}
	return devices
}

func (a *App) groupDevices() []groupDevice {
	var list []groupDevice
	for _, d := range a.members {
		list = append(list, groupDevice{DeviceID: d.ID, DeviceName: d.Name, Platform: d.Platform, IsSelf: d.Self})
	}
	return a.withHeardNames(list)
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

func (a *App) setupGroup() {
	g := devicegroup.New(a.authStore, accountPlatform())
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
		})
	}
	if a.acct != nil {
		if sv := a.acct.Current(); sv != nil && sv.DeviceID == a.authStore.Identity().DeviceID {
			g.SetAccount(sv.AccountID)
		}
	}
	if !a.viewer && !a.beside {
		go g.Run(a.scanCtx)
	}
}

func groupQuietLink(c *ui.Context, key, label string, underline bool) bool {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).Padding(4, 2).Center().Label(label).FocusRing(false)
	col := t.TextMuted
	if b.Hovered() {
		col = t.Text
	}
	b.Children(func() {
		txt := ui.Text(c, label).FontSize(12.5).TextColor(col).SingleLine()
		if underline {
			txt.Underline()
		}
	})
	return b.Clicked()
}

func groupMemberPlatformComputer(platform, name string) bool {
	switch platform {
	case "ios", "android":
		return false
	case "":
		return !isPhoneName(name)
	}
	return true
}

func (a *App) renderDeviceGroup(c *ui.Context) {
	t := c.Theme()
	s := a.group.State()
	devices := make([]devicegroup.Device, len(s.Devices))
	copy(devices, s.Devices)
	hasSelf := false
	for _, d := range devices {
		if d.Self {
			hasSelf = true
			break
		}
	}
	if !hasSelf {
		devices = append([]devicegroup.Device{{
			ID:       a.authStore.Identity().DeviceID,
			Name:     thisComputerName(),
			Platform: accountPlatform(),
			Self:     true,
			Online:   true,
		}}, devices...)
	}
	for i := 0; i < len(devices); i++ {
		for j := i + 1; j < len(devices); j++ {
			rank := func(d devicegroup.Device) int {
				if d.Self {
					return 0
				}
				if d.Online {
					return 1
				}
				return 2
			}
			ri, rj := rank(devices[i]), rank(devices[j])
			if rj < ri || (rj == ri && strings.ToLower(devices[j].Name) < strings.ToLower(devices[i].Name)) {
				devices[i], devices[j] = devices[j], devices[i]
			}
		}
	}
	inGroup := len(s.Devices) > 0

	ui.Column(c).FillWidth().Gap(10).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Padding(0, 2).Children(func() {
			ui.Text(c, tr("我的设备")).FontSize(13).FontWeight(600).TextColor(t.Text.Alpha(0.88)).Grow(1).SingleLine()
		})

		var rows []func(*ui.Context)
		for _, d := range devices {
			d := d
			rows = append(rows, func(c *ui.Context) {
				name := askerName(d.Name)
				status, dot := tr("离线"), t.TextMuted
				action := tr("移除")
				if d.Self {
					status, dot = tr("本机"), macAccent(t)
					action = tr("解除互联")
				} else if d.Online {
					status, dot = tr("在线"), t.Success
				}
				sym, ic := "iphone", svgPhone
				if groupMemberPlatformComputer(d.Platform, d.Name) {
					sym, ic = "laptopcomputer", svgLaptop
				}
				ui.Row(c.Key("grp-row-"+d.ID)).FillWidth().MinHeight(52).Padding(8, 14).Gap(12).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(32, 32).Radius(9).Shrink(0).Center().Background(t.Text.Alpha(0.08)).Children(func() {
						sf(c, sym, ic, 16).Color(t.Text.Alpha(0.80))
					})
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Text(c, name).FontSize(13.5).FontWeight(500).SingleLine()
						ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
							statusDotSmall(c, dot)
							ui.Text(c, status).FontSize(12).TextColor(t.TextMuted).SingleLine()
						})
					})
					if !d.Self || inGroup {
						if a.groupRemoveID == d.ID {
							if macButton(c.Key("keep-"+d.ID), tr("取消"), false).Clicked() {
								a.groupRemoveID = ""
							}
							if dangerButton(c, "yes-"+d.ID, tr("确认")+action) {
								a.group.Remove(d.ID)
								a.groupRemoveID = ""
							}
						} else if macButton(c.Key("remove-"+d.ID), action, false).Clicked() {
							a.groupRemoveID = d.ID
						}
					}
				})
			})
		}
		prefsRows(c, rows...)

		copied := c.Now().Sub(a.groupCopiedAt) < 1500*time.Millisecond
		if copied {
			c.After(250 * time.Millisecond)
		}
		ui.Column(c).FillWidth().Padding(12, 16).Gap(5).Radius(12).Background(t.Text.Alpha(0.045)).Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				sf(c, "iphone", svgPhone, 12).Color(t.TextMuted)
				ui.Text(c, tr("iOS 版")).FontSize(11.5).TextColor(t.TextMuted)
				ui.Text(c, "|").FontSize(11.5).TextColor(t.Text.Alpha(0.22))
				ui.Text(c, tr("Android 版")).FontSize(11.5).TextColor(t.TextMuted)
				ui.Text(c, "|").FontSize(11.5).TextColor(t.Text.Alpha(0.22))
				sf(c, "laptopcomputer", svgLaptop, 12).Color(t.TextMuted)
				ui.Text(c, tr("Windows / Mac / Linux")).FontSize(11.5).TextColor(t.TextMuted)
			})
			ui.Text(c, tr("前往「SnowRemote」官网在其他设备下载客户端")).FontSize(12).TextColor(t.TextMuted)
			ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
				siteBtn := ui.ButtonBase(c.Key("group-site-open")).Padding(2, 0).Label("snowremote.com").FocusRing(false)
				col := t.Text
				if siteBtn.Hovered() {
					col = macAccent(t)
				}
				siteBtn.Children(func() {
					ui.Text(c, "snowremote.com").FontSize(13.5).FontWeight(600).TextColor(col)
				})
				if siteBtn.Clicked() {
					c.OpenURL("https://snowremote.com")
				}
				ui.Spacer(c)
				copyLabel := tr("复制网址")
				if copied {
					copyLabel = tr("已复制")
				}
				if groupQuietLink(c, "group-site-copy", copyLabel, false) {
					c.WriteClipboard("https://snowremote.com")
					a.groupCopiedAt = c.Now()
				}
			})
		})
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
		}, a.systemNetworkRow)
	})
	a.renderConnectPrefs(c)
}
func (a *App) groupMark(c *ui.Context, size float32) {
	sf(c, "network", svgNetwork, size).Color(c.Theme().Accent)
}
