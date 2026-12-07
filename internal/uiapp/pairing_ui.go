package uiapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/plugins/permissionflow"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/mobile"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/discovery"
	"anyremote/internal/protocol"
	"anyremote/internal/relay"
)

// MARK: - Shared pieces

// tabBarHeight is the floating glass tab bar's height; tabBarReserve is the room pages leave under
// their content so its last row can scroll clear of the bar.
const tabBarHeight = 58

func (a *App) tabBarBottom(bottomSafe float32) float32 {
	if bottomSafe > 0 {
		return max(bottomSafe-10, 10)
	}
	return 14
}

func (a *App) tabBarReserve(bottomSafe float32) float32 {
	if a.desktop {
		return 28 // no tab bar on desktop
	}
	return tabBarHeight + a.tabBarBottom(bottomSafe) + 12
}

// sectionHeader is the small muted label above a grouped card, with an optional trailing note.
func sectionHeader(c *ui.Context, title, note string) {
	t := c.Theme()
	if macStyle {
		ui.Row(c).FillWidth().Padding(0, 2).AlignItems(ui.Center).Children(func() {
			ui.Text(c, title).FontSize(13).FontWeight(600).Grow(1)
			if note != "" {
				ui.Text(c, note).FontSize(12).TextColor(t.TextMuted)
			}
		})
		return
	}
	ui.Row(c).FillWidth().Padding(0, 16).AlignItems(ui.Center).Children(func() {
		ui.Text(c, title).FontSize(13).TextColor(t.TextMuted).Grow(1)
		if note != "" {
			ui.Text(c, note).FontSize(13).TextColor(t.TextMuted)
		}
	})
}

// pillButton is the app's rounded button: primary is the solid ink capsule, otherwise a quiet fill.
func pillButton(c *ui.Context, label string, primary bool, height float32) ui.Element {
	if macStyle {
		return macButton(c, label, primary)
	}
	t := c.Theme()
	b := ui.ButtonBase(c).Height(height).Padding(0, 16).Radius(height / 2).Center().Shrink(0).Label(label)
	fg := t.Text
	if primary {
		fg = t.AccentText
		bg := t.Accent
		if b.Pressed() {
			bg = t.AccentPressed
		}
		b.Background(bg)
	} else {
		bg := secondaryFill(t)
		if b.Pressed() {
			bg = t.SurfacePressed
		}
		b.Background(bg)
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(min(15, height*0.34)).Bold().TextColor(fg).SingleLine()
	})
	return b
}

// pairingCodeField is the input for a host's pairing code ("7KQX-M29F"); letters are upper-cased as typed.
func (a *App) pairingCodeField(c *ui.Context, key string) ui.Element {
	t := c.Theme()
	return ui.TextInput(c.Key(key), &a.pinInput).
		Placeholder("XXXX-XXXX").
		Capitalize(ui.CapitalizeCharacters).Autocorrect(false).Keyboard(ui.KeyboardDefault).ReturnKey(ui.ReturnGo).
		Font("monospace").FontSize(20).LetterSpacing(2).MaxLength(16).
		Height(52).Radius(14).Background(t.Background).Label(tr("配对码"))
}

// pairingErrorMessage turns a host's refusal of a pairing code into words for the user; "" when err is not one.
func pairingErrorMessage(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, clientconn.ErrHandshakeSealed) {
		// The host's reply cannot be opened: with end-to-end encryption a wrong code derives other keys.
		return tr("配对码不对或已过期，请看电脑上现在显示的配对码")
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "too many wrong pairing codes"):
		return tr("输错次数太多，配对已暂停 30 秒，电脑上换了新的配对码")
	case strings.Contains(msg, "invalid pairing PIN"):
		return tr("配对码不对或已过期，请看电脑上现在显示的配对码")
	}
	return ""
}

func formatCountdown(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	s := int(d.Round(time.Second).Seconds())
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// MARK: - Floating glass tab bar (对话 · 终端 · 桌面)

func (a *App) renderGlassTabBar(c *ui.Context, bottomSafe float32) {
	t := c.Theme()
	tabs := []struct {
		pg    navPage
		sym   string
		svg   *ui.SVG
		label string
		badge int
	}{
		{navWindows, "macwindow", svgWindow, tr("窗口"), a.totalOpenWindows()},
		{navTerminals, "terminal", svgTerminal, tr("终端"), len(a.snapshot.Sessions)},
		{navDevices, "laptopcomputer", svgLaptop, tr("电脑"), 0},
	}
	if a.conn == nil {
		for i := range tabs {
			tabs[i].badge = 0
		}
	}
	winW, _ := c.Size()
	side := float32(16)
	if winW > 460 {
		side = (winW - 420) / 2 // a capsule, not a full-width bar, on wide windows
	}
	ui.Row(c).Absolute().Left(side).Right(side).Bottom(a.tabBarBottom(bottomSafe)).Height(tabBarHeight).
		Padding(5).Radius(tabBarHeight / 2).Material(glass.Glass{}).Children(func() {
		for _, tb := range tabs {
			tb := tb
			selected := a.page == tb.pg ||
				(tb.pg == navDevices && (a.page == navPreferences || a.page == navHostSharing || a.page == navGateway || a.page == navAccount))
			col := t.TextMuted
			if selected {
				col = t.Text
			}
			btn := ui.ButtonBase(c.Key("mtab-" + tb.label)).Grow(1).Basis(0).FillHeight().Radius(tabBarHeight/2 - 5).Center().Label(tb.label).Selected(selected)
			if selected {
				btn.Background(t.Text.Alpha(0.07))
			}
			btn.Children(func() {
				ui.Column(c).Center().Gap(2).Children(func() {
					ui.Box(c).Size(28, 22).Center().Children(func() {
						sf(c, tb.sym, tb.svg, 19).Color(col)
						if tb.badge > 0 {
							ui.Box(c).Absolute().Right(-10).Top(-3).Height(14).Padding(0, 4.5).Radius(7).Center().
								Background(t.Text).Children(func() {
								ui.Textf(c, "%d", tb.badge).FontSize(9.5).Bold().TextColor(t.Background).SingleLine()
							})
						}
					})
					ui.Text(c, tb.label).FontSize(10.5).Bold().TextColor(col).SingleLine()
				})
			})
			if btn.Clicked() {
				a.page = tb.pg
			}
		}
	})
}

// MARK: - 电脑 (devices) page

func (a *App) renderMobileDevicesPage(c *ui.Context) {
	t := c.Theme()
	_, _, bottomSafe, _ := c.SafeArea()
	isDesktop := runtime.GOOS != "ios" && runtime.GOOS != "android"
	if a.needPINPrompt {
		a.manualOpen = true
	}

	ui.Scroll(c).Grow(1).Basis(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().MaxWidth(600).AlignSelf(ui.Center).Padding(8, 16, a.tabBarReserve(bottomSafe), 16).Gap(22).Children(func() {

			// Connected computer
			if a.conn != nil {
				a.renderConnectedCard(c)
			}

			// One way in on a phone: 添加电脑 opens a sheet with 扫码连接 and 输入地址. On desktop the address
			// form below is always open instead.
			if !a.desktop {
				if pillButton(c.Key("dev-add"), tr("添加电脑"), true, 48).FillWidth().Clicked() {
					a.addSheetOpen = true
				}
			}

			if macStyle {
				// The computers first; typing an address is the fallback, and a pairing code is
				// asked for only when the computer wants one.
				if a.needPINPrompt {
					a.renderMacPINPrompt(c)
				}
				a.renderComputersSection(c)
				if !a.needPINPrompt {
					if a.manualOpen {
						a.renderManualConnectCard(c)
					} else if macLink(c, "dev-by-addr", tr("通过地址连接…")) {
						a.manualOpen = true
					}
				}
			} else {
				if a.manualOpen {
					a.renderManualConnectCard(c)
				}
				a.renderComputersSection(c)
			}

			// This Mac as a host (the sidebar has it on desktop)
			if isDesktop && !a.desktop {
				ui.Column(c).FillWidth().Gap(8).Children(func() {
					sectionHeader(c, tr("本机被控"), "")
					groupedCard(c, func() {
						sub := tr("已关闭，其他设备连不到这台电脑")
						if a.localHostOn {
							sub = tr("手机可以扫码或输入配对码连到这台电脑")
						}
						row := ui.ButtonBase(c.Key("dev-host")).FillWidth().Label(tr("本机被控"))
						row.Children(func() {
							a.deviceRowBody(c, "iphone.and.arrow.forward", svgPhone, tr("让手机连到这台电脑"), sub, func() {
								sf(c, "chevron.right", svgChevronRight, 13).Color(t.TextMuted)
							})
						})
						if row.Clicked() {
							a.page = navHostSharing
						}
					})
				})
			}
		})
	})
}

// renderComputersSection is the one list of computers to connect to: the account's computers first (each
// reached over the LAN when nearby, else through the gateway), then the other computers found nearby.
// This device itself is never listed: a device does not control itself.
func (a *App) renderComputersSection(c *ui.Context) {
	t := c.Theme()
	if a.signedIn() && (a.acctFetchedAt.IsZero() || time.Since(a.acctFetchedAt) > accountRefreshAfter) {
		a.refreshAccount()
	}
	var mine []acctDevice
	for _, d := range a.accountDevices() {
		if !d.IsSelf && d.isComputer() { // phones are on the account but are not computers
			mine = append(mine, d)
		}
	}
	localEP := fmt.Sprintf("127.0.0.1:%d", protocol.DefaultPort)
	selfID := a.authStore.Identity().DeviceID
	var nearby []discovery.DiscoveredHost
	anyNearby := false
	for _, dh := range a.allDiscovered() {
		if dh.Endpoint == localEP || dh.Host.HostID == selfID || (a.localHost != nil && dh.Host.HostID == a.localHost.HostInfo().HostID) {
			continue
		}
		anyNearby = true
		if !a.onAccount(dh.Host.HostID) { // listed once, as the account's
			nearby = append(nearby, dh)
		}
	}

	// Reached through another computer, when not reached any other way.
	direct := map[string]bool{}
	for _, d := range mine {
		if ep, _ := a.accountDeviceEndpoint(d); ep != "" {
			direct[d.DeviceID] = true
		}
	}
	for _, dh := range a.allDiscovered() {
		direct[dh.Host.HostID] = true
	}
	var relayed []relayedHost
	for _, r := range a.relayed {
		if !direct[r.HostID] && r.HostID != selfID {
			relayed = append(relayed, r)
		}
	}
	var online, offline []acctDevice
	for _, d := range mine {
		if ep, _ := a.accountDeviceEndpoint(d); ep != "" {
			online = append(online, d)
		} else {
			offline = append(offline, d)
		}
	}
	sort.Slice(offline, func(i, j int) bool { return offline[i].LastSeen > offline[j].LastSeen })

	a.failShown = false
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		if len(online)+len(nearby)+len(relayed) > 0 {
			sectionHeader(c, tr("在线"), "")
			groupedCard(c, func() {
				n := 0
				sep := func() {
					if n > 0 {
						ui.Divider(c).Margin(0, 0, 0, 52)
					}
					n++
				}
				for _, d := range online {
					sep()
					a.accountDeviceRow(c, d, false)
				}
				for _, dh := range nearby {
					sep()
					a.nearbyRow(c, dh)
				}
				for _, r := range relayed {
					sep()
					a.relayedRow(c, r)
				}
			})
		}
		if len(offline) > 0 {
			label := fmt.Sprintf(tr("离线的电脑（%d 台）"), len(offline))
			b := ui.ButtonBase(c.Key("dev-offline")).Padding(4, 4).Gap(6).AlignItems(ui.Center).Label(label)
			b.Children(func() {
				sym, ic := "chevron.right", svgChevronRight
				if a.showOfflineComputers {
					sym, ic = "chevron.down", svgChevronDown
				}
				sf(c, sym, ic, 11).Color(t.TextMuted)
				ui.Text(c, label).FontSize(12.5).TextColor(t.TextMuted)
			})
			if b.Clicked() {
				a.showOfflineComputers = !a.showOfflineComputers
			}
			if a.showOfflineComputers {
				groupedCard(c, func() {
					for i, d := range offline {
						if i > 0 {
							ui.Divider(c).Margin(0, 0, 0, 52)
						}
						a.accountDeviceRow(c, d, false)
					}
				})
			}
		}
		hint := func(key, text string, onTap func()) {
			if onTap == nil {
				ui.Text(c, text).FontSize(12.5).TextColor(t.TextMuted).Padding(0, macOr(4, 16))
				return
			}
			if macStyle {
				if macLink(c, key, text) {
					onTap()
				}
				return
			}
			b := ui.ButtonBase(c.Key(key)).Padding(2, 16).Label(text).AlignSelf(ui.Start).FocusRing(false)
			link := t.Accent
			if b.Hovered() {
				link = link.Alpha(0.75)
			}
			b.Children(func() { ui.Text(c, text).FontSize(12.5).TextColor(link) })
			if b.Clicked() {
				onTap()
			}
		}
		// A failure no row owns (an address typed in): under the list.
		if a.failedMsg != "" && !a.failShown && !a.connecting && a.conn == nil {
			ui.Text(c, a.failedMsg).FontSize(12.5).TextColor(t.Danger).Padding(0, 16)
		}
		if macStyle && len(online)+len(nearby)+len(relayed)+len(offline) == 0 {
			groupedCard(c, func() {
				ui.Column(c).FillWidth().Padding(28, 16).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Spinner(c).Size(14, 14)
						ui.Text(c, tr("正在寻找附近的电脑…")).FontSize(13)
					})
					ui.Text(c, tr("那台电脑要开着 AnyRemote，并且和这台在同一个网络里。")).FontSize(11.5).TextColor(t.TextMuted).TextAlign(ui.Center)
				})
			})
		} else if !anyNearby {
			hint("dev-searching", tr("正在搜索附近的电脑…"), nil)
		}
		if !a.signedIn() {
			hint("dev-signin", tr("登录账号，同一账号的电脑不用配对码"), a.openSignIn)
		}
	})
}

// nearbyRow is a computer found on the LAN or Tailscale that is not on the account.
func (a *App) nearbyRow(c *ui.Context, dh discovery.DiscoveredHost) {
	t := c.Theme()
	sym, ic := "laptopcomputer", svgLaptop
	sub := tr("附近 · 局域网")
	if dh.Source == "tailscale" {
		sub = tr("附近 · Tailscale")
	} else if dh.Source == "uu" {
		sub = tr("经 UU 远程")
		if h, ok := a.uuHostFor(dh.Host.HostID); ok && h.Via != "" && h.Via != dh.Host.Hostname {
			sub += " · " + h.Via
		}
	}
	if !dh.Host.HasGUI {
		sym, ic = "server.rack", svgServer
		sub += tr(" · 仅终端")
	}
	isConn := a.conn != nil && a.conn.Endpoint() == dh.Endpoint
	failed := false
	if msg := a.failureAt(dh.Endpoint); msg != "" {
		sub, failed = msg, true
	}
	a.deviceRowFail(c, "mdev-"+dh.Endpoint, sym, ic, dh.Host.Hostname, sub, failed, func() {
		if isConn {
			ui.Text(c, tr("已连接")).FontSize(13).Bold().TextColor(t.Success)
		} else if pillButton(c.Key("mconn-"+dh.Endpoint), tr("连接"), false, 32).Clicked() {
			a.selectedHostID = dh.Endpoint
			a.endpointInput = dh.Endpoint
			a.connectToEndpoint(dh.Endpoint, a.pinInput)
		}
	})
}

// relayedRow is a computer reached through another AnyRemote computer.
func (a *App) relayedRow(c *ui.Context, r relayedHost) {
	t := c.Theme()
	sym, ic := "laptopcomputer", svgLaptop
	sub := tr("经 ") + r.Via + tr(" 转接")
	if !r.HasGUI {
		sym, ic = "server.rack", svgServer
		sub += tr(" · 仅终端")
	}
	isConn := a.conn != nil && a.conn.Endpoint() == r.Endpoint
	failed := false
	if msg := a.failureAt(r.Endpoint); msg != "" {
		sub, failed = msg, true
	}
	a.deviceRowFail(c, "relay-"+r.HostID, sym, ic, r.Name, sub, failed, func() {
		if isConn {
			ui.Text(c, tr("已连接")).FontSize(13).Bold().TextColor(t.Success)
		} else if pillButton(c.Key("rconn-"+r.HostID), tr("连接"), false, 32).Clicked() {
			a.selectedHostID = r.Endpoint
			a.endpointInput = r.Endpoint
			a.connectToEndpoint(r.Endpoint, a.pinInput)
		}
	})
}

func (a *App) deviceRow(c *ui.Context, key, sym string, ic *ui.SVG, title, sub string, trailing func()) {
	a.deviceRowFail(c, key, sym, ic, title, sub, false, trailing)
}

func (a *App) deviceRowFail(c *ui.Context, key, sym string, ic *ui.SVG, title, sub string, failed bool, trailing func()) {
	ui.Row(c.Key(key)).FillWidth().Children(func() {
		a.deviceRowContent(c, sym, ic, title, sub, failed, trailing)
	})
}

func (a *App) deviceRowBody(c *ui.Context, sym string, ic *ui.SVG, title, sub string, trailing func()) {
	a.deviceRowContent(c, sym, ic, title, sub, false, trailing)
}

// failureAt is why the last try at one of these addresses failed, or "".
func (a *App) failureAt(endpoints ...string) string {
	if a.failedEP == "" || a.connecting || a.conn != nil {
		return ""
	}
	for _, ep := range endpoints {
		if ep == a.failedEP {
			a.failShown = true
			return a.failedMsg
		}
	}
	return ""
}

// deviceRowContent is a row; failed shows sub as the reason it could not connect.
func (a *App) deviceRowContent(c *ui.Context, sym string, ic *ui.SVG, title, sub string, failed bool, trailing func()) {
	t := c.Theme()
	subColor := t.TextMuted
	if failed {
		subColor = t.Danger
	}
	if macStyle {
		ui.Row(c).FillWidth().MinHeight(44).Padding(7, 12).Gap(10).AlignItems(ui.Center).Children(func() {
			sf(c, sym, ic, 17).Color(t.TextMuted)
			ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
				ui.Text(c, title).FontSize(13).SingleLine()
				if sub != "" {
					ui.Text(c, sub).FontSize(11.5).TextColor(subColor).SingleLine()
				}
			})
			if trailing != nil {
				trailing()
			}
		})
		return
	}
	ui.Row(c).FillWidth().MinHeight(60).Padding(10, 16).Gap(14).AlignItems(ui.Center).Children(func() {
		sf(c, sym, ic, 21).Color(t.Text)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, title).FontSize(16).FontWeight(500).SingleLine()
			if sub != "" {
				ui.Text(c, sub).FontSize(12.5).TextColor(subColor).SingleLine()
			}
		})
		if trailing != nil {
			trailing()
		}
	})
}

func (a *App) renderConnectedCard(c *ui.Context) {
	t := c.Theme()
	name := a.snapshot.Host.Hostname
	if a.isControllingLocalMac() {
		name = tr("此 Mac")
	} else if name == "" {
		name = a.conn.Endpoint()
	}
	proto := "TCP"
	if a.rtcConnected && !a.settings.ForceTCP {
		proto = tr("P2P 直连")
	}
	if via := a.relayVia(); via != "" {
		proto = tr("经 ") + via + tr(" 转接")
	} else if strings.Contains(a.conn.Endpoint(), "/r/") {
		proto = tr("经网关")
		if a.rtcConnected && !a.settings.ForceTCP {
			proto = tr("经网关 · P2P")
		}
	}
	_, _, _, _, quality, _ := a.presetParams()

	if macStyle {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			groupedCard(c, func() {
				ui.Row(c).FillWidth().Padding(12).Gap(12).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(40, 40).Radius(9).Background(t.Text.Alpha(0.07)).Center().Children(func() {
						sf(c, "laptopcomputer", svgLaptop, 20).Color(t.Text)
					})
					ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
						ui.Text(c, name).FontSize(13).FontWeight(600).SingleLine()
						ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
							ui.Box(c).Size(7, 7).Radius(3.5).Background(t.Success)
							ui.Textf(c, tr("已连接 · %s · %d ms"), proto, a.rttMs).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
						})
					})
					if pillButton(c.Key("cc-off"), tr("断开"), false, 24).Clicked() {
						a.disconnectRemote()
					}
				})
				macDivider(c)
				macKV(c, tr("窗口"), func() {
					ui.Textf(c, tr("%d 个"), a.totalOpenWindows()).FontSize(13).TextColor(t.TextMuted)
					if pillButton(c.Key("cc-win"), tr("打开…"), false, 24).Clicked() {
						a.page = navWindows
					}
				})
				macDivider(c)
				macKV(c, tr("终端会话"), func() {
					ui.Textf(c, tr("%d 个"), len(a.snapshot.Sessions)).FontSize(13).TextColor(t.TextMuted)
					if pillButton(c.Key("cc-term"), tr("打开…"), false, 24).Clicked() {
						a.page = navTerminals
					}
				})
				macDivider(c)
				macKV(c, tr("画质"), func() {
					ui.Text(c, quality).FontSize(13).TextColor(t.TextMuted)
				})
				a.renderHostUnlockConfigRows(c)
			})
		})
		return
	}

	ui.Column(c).FillWidth().Padding(18).Gap(18).Radius(22).Background(t.Surface).Children(func() {
		ui.Column(c).FillWidth().Gap(3).Children(func() {
			ui.Text(c, tr("已连接")).FontSize(13).Bold().TextColor(t.Success)
			ui.Text(c, name).FontSize(22).Bold().SingleLine()
			ui.Textf(c, "%s · %d ms", proto, a.rttMs).FontSize(13).TextColor(t.TextMuted)
		})
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			stat := func(v, label string) {
				ui.Column(c).Grow(1).Basis(0).MinWidth(0).Padding(10, 12).Gap(1).Radius(14).Background(t.Background).Children(func() {
					ui.Text(c, v).FontSize(19).Bold().SingleLine()
					ui.Text(c, label).FontSize(12).TextColor(t.TextMuted).SingleLine()
				})
			}
			stat(fmt.Sprintf("%d", a.totalOpenWindows()), tr("窗口"))
			stat(fmt.Sprintf("%d", len(a.snapshot.Sessions)), tr("终端会话"))
			stat(quality, tr("画质"))
		})
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			if pillButton(c.Key("cc-win"), tr("打开窗口"), true, 48).Grow(1).Basis(0).Clicked() {
				a.page = navWindows
			}
			if pillButton(c.Key("cc-term"), tr("终端"), false, 48).Grow(1).Basis(0).Clicked() {
				a.page = navTerminals
			}
			if pillButton(c.Key("cc-off"), tr("断开"), false, 48).Clicked() {
				a.disconnectRemote()
			}
		})
		a.renderHostUnlockConfigRows(c)
	})
}

func (a *App) renderManualConnectCard(c *ui.Context) {
	t := c.Theme()
	if macStyle && !a.needPINPrompt {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			sectionHeader(c, tr("通过地址连接"), "")
			groupedCard(c, func() {
				ui.Row(c).FillWidth().Padding(10, 12).Gap(8).AlignItems(ui.Center).Children(func() {
					in := macField(c, ui.TextInput(c.Key("m-ep-in"), &a.endpointInput).
						Autocorrect(false).Capitalize(ui.CapitalizeNone).Font("monospace").
						Placeholder("192.168.8.27:7890").Label(tr("电脑地址"))).Height(28).Grow(1).MinWidth(0)
					ep := strings.TrimSpace(a.endpointInput)
					if macButton(c.Key("m-cancel"), tr("取消"), false).Clicked() {
						a.manualOpen = false
					}
					if (macButton(c.Key("m-do-connect"), tr("连接"), true).Clicked() || in.Submitted()) && ep != "" {
						a.selectedHostID = ep
						a.pinInput = ""
						a.connectToEndpoint(ep, "")
					}
				})
			})
			ui.Text(c, tr("地址在那台电脑的「让手机连到这台电脑 › 本机地址」里。第一次连会再问配对码。")).
				FontSize(11.5).TextColor(t.TextMuted).Padding(0, 4)
		})
		return
	}
	ui.Column(c).FillWidth().Padding(18).Gap(12).Radius(22).Background(t.Surface).Children(func() {
		if a.needPINPrompt {
			target := a.pinPromptHost
			if target == "" {
				target = tr("那台电脑")
			}
			ui.Textf(c, tr("输入 %s 上的配对码"), target).FontSize(17).Bold()
			ui.Text(c, tr("在那台电脑的 AnyRemote「电脑 › 本机被控」里能看到。")).FontSize(13).TextColor(t.TextMuted)
			if a.pinPromptErr != "" {
				ui.Text(c, a.pinPromptErr).FontSize(13).Bold().TextColor(t.Danger)
			}
		} else {
			ui.Text(c, tr("地址")).FontSize(13).TextColor(t.TextMuted)
			ui.TextInput(c.Key("m-ep-in"), &a.endpointInput).
				Keyboard(ui.KeyboardURL).Autocorrect(false).Capitalize(ui.CapitalizeNone).ReturnKey(ui.ReturnNext).
				Font("monospace").Height(46).Radius(14).Background(t.Background).
				Placeholder(tr("192.168.8.27:7890 或 100.71.x.x:7890")).Label(tr("电脑地址"))
			ui.Text(c, tr("配对码（首次连接需要）")).FontSize(13).TextColor(t.TextMuted)
		}
		codeIn := a.pairingCodeField(c, "m-pin-in")
		connect := pillButton(c.Key("m-do-connect"), tr("连接电脑"), true, 50).FillWidth().Clicked() || codeIn.Submitted()
		if connect {
			ep := strings.TrimSpace(a.endpointInput)
			if a.needPINPrompt && a.desiredEndpoint != "" {
				ep = a.desiredEndpoint
			}
			if ep != "" {
				a.needPINPrompt = false
				a.selectedHostID = ep
				a.connectToEndpoint(ep, auth.NormalizePairingCode(a.pinInput))
			}
		}
		self := tr("这台手机")
		if a.desktop {
			self = tr("这台电脑")
		}
		ui.Text(c, tr("字母不区分大小写。配对成功后，")+self+tr("以后连接不再需要配对码。")).FontSize(12).TextColor(t.TextMuted)
	})
}

// MARK: - 添加电脑 sheet

func (a *App) renderAddSheet(c *ui.Context) {
	if !a.addSheetOpen {
		return
	}
	t := c.Theme()
	mobile.Sheet(c.Key("add-sheet"), &a.addSheetOpen, mobile.SheetOptions{Detents: []float32{0.34}, Label: tr("添加电脑")}, func() {
		ui.Column(c).FillWidth().Padding(8, 16, 26, 16).Gap(14).Children(func() {
			ui.Text(c, tr("添加电脑")).FontSize(22).Bold().Padding(0, 6)
			groupedCard(c, func() {
				scan := ui.ButtonBase(c.Key("add-scan")).FillWidth().Label(tr("扫码连接"))
				scan.Children(func() {
					a.deviceRowBody(c, "qrcode.viewfinder", svgGrid, tr("扫码连接"), tr("扫电脑「本机被控」页上的二维码"), func() {
						sf(c, "chevron.right", svgChevronRight, 13).Color(t.TextMuted)
					})
				})
				if scan.Clicked() {
					a.addSheetOpen = false
					if runtime.GOOS == "ios" {
						a.startQRScan() // the app's own scanner
					} else {
						a.scanSheetOpen = true // how to scan with the system camera
					}
				}
				ui.Divider(c).Margin(0, 0, 0, 52)
				manual := ui.ButtonBase(c.Key("add-manual")).FillWidth().Label(tr("输入地址"))
				manual.Children(func() {
					a.deviceRowBody(c, "keyboard", svgKeyboard, tr("输入地址"), tr("填电脑的地址和配对码"), func() {
						sf(c, "chevron.right", svgChevronRight, 13).Color(t.TextMuted)
					})
				})
				if manual.Clicked() {
					a.addSheetOpen, a.manualOpen = false, true
				}
			})
		})
	})
}

// MARK: - 扫码 sheet

func (a *App) renderScanSheet(c *ui.Context) {
	if !a.scanSheetOpen {
		return
	}
	t := c.Theme()
	mobile.Sheet(c.Key("scan-sheet"), &a.scanSheetOpen, mobile.SheetOptions{Detents: []float32{0.56}, Label: tr("扫码连接")}, func() {
		ui.Column(c).FillWidth().Padding(8, 22, 26, 22).Gap(18).Children(func() {
			ui.Text(c, tr("扫码连接")).FontSize(22).Bold()
			steps := []string{
				tr("在电脑上打开 AnyRemote，进入「电脑 › 本机被控」，屏幕上会显示一个二维码。"),
				tr("打开 iPhone 的「相机」，对准这个二维码。"),
				tr("点相机里出现的 AnyRemote 链接，就会回到这里自动配对并连接。"),
			}
			for i, s := range steps {
				ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Start).Children(func() {
					ui.Box(c).Size(26, 26).Radius(13).Shrink(0).Center().Background(secondaryFill(t)).Children(func() {
						ui.Textf(c, "%d", i+1).FontSize(13).Bold()
					})
					ui.Text(c, s).FontSize(15).LineHeight(1.45).Grow(1).MinWidth(0)
				})
			}
			ui.Text(c, tr("用的是系统相机，AnyRemote 不需要相机权限。二维码里的配对码只能用一次，5 分钟后失效。")).FontSize(12.5).TextColor(t.TextMuted)
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				if pillButton(c.Key("scan-manual"), tr("改为输入配对码"), false, 48).Grow(1).Basis(0).Clicked() {
					a.scanSheetOpen = false
					a.manualOpen = true
				}
				if pillButton(c.Key("scan-done"), tr("好的"), true, 48).Grow(1).Basis(0).Clicked() {
					a.scanSheetOpen = false
				}
			})
		})
	})
}

// MARK: - 本机被控 (this Mac as a host)

func (a *App) renderHostSharingPage(c *ui.Context) {
	t := c.Theme()
	_, _, bottomSafe, _ := c.SafeArea()
	wide := a.mainWidth(c) >= 720
	if macStyle {
		a.renderMacAssistPage(c)
		return
	}

	ui.Scroll(c).Grow(1).Basis(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(8, 16, a.tabBarReserve(bottomSafe), 16).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(980).Gap(22).Children(func() {
				// Master switch
				master := ui.Row(c).FillWidth().Padding(16, 18).Gap(12).Radius(18).Background(t.Surface).AlignItems(ui.Center)
				titleSize := float32(15)
				if macStyle {
					master.Padding(10, 12).Radius(10).Background(macGroupFill(t)).Border(0.5, macHairline(t))
					titleSize = 13
				}
				master.Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Text(c, tr("允许手机远程控制此电脑")).FontSize(titleSize).Bold()
						sub := tr("已配对的手机可以查看和操作这台电脑上的窗口与终端")
						if !a.localHostOn {
							sub = tr("已关闭。这台电脑仍然可以去连别的电脑。")
						}
						ui.Text(c, sub).FontSize(12.5).TextColor(t.TextMuted)
					})
					on := a.localHostOn
					if ui.Switch(c.Key("host-sw"), &on).Label(tr("允许远程控制")).Changed() {
						if on {
							a.startEmbeddedHost()
						} else {
							a.stopEmbeddedHost()
						}
					}
				})
				if a.localHostErr != "" && a.localHost == nil {
					ui.Text(c, a.localHostErr).FontSize(13).TextColor(t.Danger).Padding(0, 4)
				}
				if a.localHost == nil {
					return
				}

				left := func() { a.renderPairNewPhoneCard(c) }
				right := func() {
					ui.Column(c).FillWidth().Gap(22).Children(func() {
						a.renderActiveClientsSection(c)
						a.renderHostGatewaySection(c)
						a.renderHostPermissionsSection(c)
						a.renderTrustedPeersSection(c)
					})
				}
				if wide {
					ui.Row(c).FillWidth().Gap(20).AlignItems(ui.Start).Children(func() {
						ui.Column(c).Width(340).Shrink(0).Children(left)
						ui.Column(c).Grow(1).MinWidth(0).Children(right)
					})
				} else {
					left()
					right()
				}
			})
		})
	})
}

func (a *App) renderPairNewPhoneCard(c *ui.Context) {
	t := c.Theme()
	link, ok := a.localPairingLink()
	code := a.localHost.PIN()
	exp := a.localHost.PINExpiresAt()
	info := a.localHost.HostInfo()

	card := ui.Column(c).FillWidth().Padding(22).Gap(16).Radius(22).Background(t.Surface).AlignItems(ui.Center)
	titleSize, qr, codeSize := float32(16), float32(220), float32(30)
	if macStyle {
		card.Padding(16).Gap(12).Radius(10).Background(macGroupFill(t)).Border(0.5, macHairline(t))
		titleSize, qr, codeSize = 13, 180, 24
	}
	card.Children(func() {
		ui.Text(c, tr("连接新手机")).FontSize(titleSize).Bold().AlignSelf(ui.Start)
		ui.Box(c).Size(qr, qr).Padding(14).Radius(18).Background(ui.RGB(255, 255, 255)).Center().Children(func() {
			if !ok {
				ui.Text(c, tr("没有可用的网络地址")).FontSize(12.5).TextColor(ui.RGB(90, 90, 98))
			} else if bmp := a.pairingQRBitmap(link.URL()); bmp != nil {
				ui.Image(c, bmp).Fit(ui.Contain).Fill().Label(tr("配对二维码"))
			}
		})
		ui.Text(c, tr("用 iPhone 相机扫码，或在手机上输入配对码")).FontSize(13).TextColor(t.TextMuted).TextAlign(ui.Center)
		ui.Text(c, code).Font("monospace").FontSize(codeSize).FontWeight(500).LetterSpacing(3).Selectable()
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			if !exp.IsZero() {
				ui.Textf(c, tr("%s 后刷新"), formatCountdown(time.Until(exp))).FontSize(12.5).TextColor(t.TextMuted).FontFeatures("tnum")
			} else {
				ui.Text(c, tr("固定配对码")).FontSize(12.5).TextColor(t.TextMuted)
			}
			if pillButton(c.Key("host-rot"), tr("换一个"), false, 28).Clicked() {
				a.localHost.RotatePIN()
			}
			if pillButton(c.Key("host-cp"), tr("复制"), false, 28).Clicked() {
				c.WriteClipboard(code)
				c.Toast(tr("已复制配对码"))
			}
		})
		ui.Divider(c)
		kv := func(k, v string, mono bool) {
			ui.Row(c).FillWidth().Gap(12).Children(func() {
				ui.Text(c, k).FontSize(12.5).TextColor(t.TextMuted).Shrink(0)
				ui.Spacer(c)
				el := ui.Text(c, v).FontSize(12.5).SingleLine().TruncateMiddle().Selectable()
				if mono {
					el.Font("monospace")
				}
			})
		}
		kv(tr("设备 ID"), info.HostID, true)
		if len(link.LAN) == 0 {
			kv(tr("局域网"), tr("无"), false)
		}
		for _, ep := range link.LAN {
			if isTailscaleEndpoint(ep) {
				kv("Tailscale", ep, true)
			} else {
				kv(tr("局域网"), ep, true)
			}
		}
		online, relayURL, relayErr := a.localHost.RelayStatus()
		switch {
		case online:
			kv(tr("网关"), relayDisplayHost(relayURL), true)
		case relayURL != "" && a.localHost.RelayAwaitingApproval():
			kv(tr("网关"), tr("等待批准"), false)
		case relayURL != "" && relayErr != "":
			kv(tr("网关"), tr("连不上"), false)
		case relayURL != "":
			kv(tr("网关"), tr("正在连接…"), false)
		default:
			kv(tr("网关"), tr("未开启"), false)
		}
	})
}

func (a *App) renderActiveClientsSection(c *ui.Context) {
	t := c.Theme()
	clients := a.localHost.ActiveClients()
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		sectionHeader(c, tr("当前连接"), "")
		groupedCard(c, func() {
			if len(clients) == 0 {
				ui.Row(c).FillWidth().Padding(18, 16).Children(func() {
					ui.Text(c, tr("现在没有手机连着这台电脑")).FontSize(13).TextColor(t.TextMuted)
				})
				return
			}
			for i, cl := range clients {
				cl := cl
				if i > 0 {
					ui.Divider(c).Margin(0, 0, 0, 52)
				}
				name := cl.DeviceName
				if name == "" {
					name = tr("未命名设备")
				}
				var parts []string
				if cl.StreamingWindowID != 0 {
					parts = append(parts, tr("正在查看窗口"))
				} else {
					parts = append(parts, tr("已连接"))
				}
				if cl.P2P {
					parts = append(parts, "P2P")
				} else {
					parts = append(parts, "TCP")
				}
				parts = append(parts, formatRelativeTime(cl.ConnectedAt.Unix())+tr("连接"))
				a.deviceRow(c, "cl-"+cl.DeviceID, "iphone", svgPhone, name, strings.Join(parts, " · "), func() {
					if pillButton(c.Key("cl-off-"+cl.DeviceID), tr("断开"), false, 32).Clicked() {
						a.localHost.DisconnectClient(cl.DeviceID)
						c.Toast(tr("已断开 ") + name)
					}
				})
			}
		})
	})
}

// hostRelayURL is the gateway this Mac registers with, or "" when it should not.
func (a *App) hostRelayURL() string {
	if a.settings.HostRelayOff {
		return ""
	}
	u := strings.TrimSpace(a.settings.RelayURL)
	if u == "" {
		u = DefaultRelayURL
	}
	// The built-in gateway lets in only the devices signed in to the account: until this one is, it
	// would sit on the gateway's pending list, asking every few seconds.
	if u == DefaultRelayURL && strings.TrimSpace(a.settings.RelayToken) == "" && !a.accountActive() {
		return ""
	}
	return u
}

// syncHostRelay registers this computer with the gateway, or stops, as hostRelayURL says now (it
// changes with the sign-in).
func (a *App) syncHostRelay() {
	if a.localHost == nil {
		return
	}
	if _, cur, _ := a.localHost.RelayStatus(); cur != a.hostRelayURL() {
		a.localHost.SetRelay(a.hostRelayURL(), a.settings.RelayToken)
	}
}

func (a *App) applyHostRelay() {
	a.saveSettings()
	if a.localHost != nil {
		a.localHost.SetRelay(a.hostRelayURL(), a.settings.RelayToken)
	}
}

func (a *App) renderHostGatewaySection(c *ui.Context) {
	t := c.Theme()
	online, _, relayErr := a.localHost.RelayStatus()
	pending := a.localHost.RelayAwaitingApproval()
	on := a.hostRelayURL() != ""

	note, col := tr("关闭"), t.TextMuted
	switch {
	case !on:
	case online:
		note, col = tr("已连上"), t.Success
	case pending:
		note, col = tr("等待批准"), t.Warning
	case relayErr != "":
		note, col = tr("连不上"), t.Danger
	default:
		note, col = tr("正在连接…"), t.Warning
	}

	ui.Column(c).FillWidth().Gap(8).Children(func() {
		sectionHeader(c, tr("从任何网络连接"), "")
		ui.Column(c).FillWidth().Padding(16).Gap(12).Radius(14).Background(t.Surface).Children(func() {
			ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
					ui.Text(c, tr("不在同一网络时，经网关连到这台电脑")).FontSize(14).Bold()
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						statusDot(c, col)
						ui.Text(c, note).FontSize(12.5).TextColor(col)
						if on {
							ui.Text(c, "· "+relayDisplayHost(a.settings.RelayURL)).FontSize(12.5).TextColor(t.TextMuted).SingleLine().TruncateMiddle()
						}
					})
				})
				sw := on
				if ui.Switch(c.Key("host-relay-sw"), &sw).Label(tr("从任何网络连接")).Changed() {
					if sw && strings.TrimSpace(a.settings.RelayURL) == "" {
						if DefaultRelayURL == "" {
							a.gatewayEditing = true
							c.Toast(tr("先填网关地址"))
							return
						}
						a.settings.RelayURL = DefaultRelayURL
					}
					a.settings.HostRelayOff = !sw
					a.applyHostRelay()
				}
			})

			if on && pending {
				ui.Column(c).FillWidth().Padding(12).Gap(6).Radius(10).Background(t.Background).Children(func() {
					ui.Text(c, tr("网关管理员批准后自动连上")).FontSize(13).Bold()
					ui.Text(c, tr("请管理员打开网关控制台，在「待批准」里找到这台电脑。核对设备 ID：")).
						FontSize(12.5).TextColor(t.TextMuted).LineHeight(1.4)
					ui.Text(c, a.localHost.HostInfo().HostID).Font("monospace").FontSize(13).Selectable()
				})
			} else if on && relayErr != "" && !online {
				ui.Text(c, gatewayErrorMessage(relayErr)).FontSize(12.5).TextColor(t.Danger).MaxLines(2)
			}

			if !a.gatewayEditing {
				if ui.Text(c.Key("host-relay-edit"), tr("更改网关")).FontSize(13).TextColor(t.Accent).Clicked() {
					a.gatewayEditing = true
				}
				return
			}
			ui.TextInput(c.Key("host-relay-in"), &a.settings.RelayURL).
				Keyboard(ui.KeyboardURL).Autocorrect(false).Capitalize(ui.CapitalizeNone).
				Font("monospace").Height(40).Radius(10).Background(t.Background).
				Placeholder(tr("relay.example.dev（端口和协议会自动找）")).Label(tr("网关地址"))
			ui.TextInput(c.Key("host-relay-tok"), &a.settings.RelayToken).Password().
				Autocorrect(false).Capitalize(ui.CapitalizeNone).
				Height(40).Radius(10).Background(t.Background).
				Placeholder(tr("令牌（可选，有令牌就不用等批准）")).Label(tr("网关令牌"))
			if pillButton(c.Key("host-relay-apply"), tr("保存"), true, 36).AlignSelf(ui.End).Clicked() {
				a.gatewayEditing = false
				typed := strings.TrimSpace(a.settings.RelayURL)
				if typed != "" {
					a.settings.HostRelayOff = false
				}
				a.applyHostRelay()
				c.Toast(tr("已保存网关设置"))
				if typed != "" {
					// A bare host is resolved to the gateway's full address in the background; what was
					// typed stays in use if nothing answers, so the error shows where it always did.
					go func() {
						ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
						defer cancel()
						gw, err := relay.ResolveGateway(ctx, typed)
						if err != nil || gw == typed {
							return
						}
						a.runUI(func() {
							if strings.TrimSpace(a.settings.RelayURL) == typed {
								a.settings.RelayURL = gw
								a.applyHostRelay()
							}
						})
					}()
				}
			}
		})
	})
}

// gatewayErrorMessage turns a host's relay error into words.
func gatewayErrorMessage(e string) string {
	switch {
	case strings.Contains(e, "bad handshake"), strings.Contains(e, "401"):
		return tr("网关不让这台电脑进来：请登录账号后再试")
	case strings.Contains(e, "no such host"), strings.Contains(e, "connection refused"), strings.Contains(e, "timeout"), strings.Contains(e, "i/o timeout"):
		return tr("连不上网关，检查地址和网络")
	}
	return e
}

func (a *App) renderHostPermissionsSection(c *ui.Context) {
	if runtime.GOOS != "darwin" {
		return
	}
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		sectionHeader(c, tr("系统权限"), "")
		groupedCard(c, func() {
			a.renderPermStatusRow(c, screenRecordingTitle(), tr("只采集手机选中的那个窗口"), a.permScreenOK, permissionflow.ScreenRecording, true)
			ui.Divider(c)
			a.renderPermStatusRow(c, accessibilityTitle(), tr("把手机上的点按、滚动和键盘输入送到窗口"), a.permAccessOK, permissionflow.Accessibility, false)
		})
	})
}

func (a *App) renderTrustedPeersSection(c *ui.Context) {
	t := c.Theme()
	peers := a.localHost.TrustedPeers()
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		sectionHeader(c, tr("已配对设备"), fmt.Sprintf("%d", len(peers)))
		groupedCard(c, func() {
			if len(peers) == 0 {
				ui.Row(c).FillWidth().Padding(18, 16).Children(func() {
					ui.Text(c, tr("还没有配对过的设备")).FontSize(13).TextColor(t.TextMuted)
				})
				return
			}
			for i, p := range peers {
				p := p
				if i > 0 {
					ui.Divider(c).Margin(0, 0, 0, 52)
				}
				name := p.DeviceName
				if name == "" {
					name = tr("未命名设备")
				}
				sub := tr("配对于 ") + time.Unix(p.PairedAt, 0).Format("2006-01-02")
				a.deviceRow(c, "peer-"+p.DeviceID, "iphone", svgPhone, name, sub, func() {
					if pillButton(c.Key("rev-"+p.DeviceID), tr("移除"), false, 32).Clicked() {
						a.localHost.RemoveTrustedPeer(p.DeviceID)
						a.localHost.DisconnectClient(p.DeviceID)
						c.Toast(tr("已移除，") + name + tr(" 下次连接需要重新配对"))
					}
				})
			}
		})
	})
}

// MARK: - Connect 网关 (phone side)

func relayDisplayHost(raw string) string {
	s := strings.TrimSpace(raw)
	for _, p := range []string{"wss://", "ws://", "https://", "http://"} {
		s = strings.TrimPrefix(s, p)
	}
	return strings.TrimRight(s, "/")
}

func relayHTTPBase(raw string) string {
	s := strings.TrimRight(strings.TrimSpace(raw), "/")
	switch {
	case strings.HasPrefix(s, "wss://"):
		return "https://" + strings.TrimPrefix(s, "wss://")
	case strings.HasPrefix(s, "ws://"):
		return "http://" + strings.TrimPrefix(s, "ws://")
	case strings.HasPrefix(s, "http://"), strings.HasPrefix(s, "https://"):
		return s
	case s == "":
		return ""
	default:
		return "http://" + s
	}
}

func (a *App) gatewayOnlineCount() int {
	n := 0
	for _, h := range a.gatewayHosts {
		if h.Online {
			n++
		}
	}
	return n
}

// refreshGateway fetches the hosts registered on the configured gateway.
func (a *App) refreshGateway() {
	base := relayHTTPBase(a.settings.RelayURL)
	if base == "" || a.gatewayLoading {
		return
	}
	token := strings.TrimSpace(a.settings.RelayToken)
	a.gatewayLoading = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		var hosts []relay.HostStatus
		errMsg := ""
		// With the gateway's token, every host on it; without, the hosts of this account (a gateway that
		// takes account sign-ins, such as the default one).
		path, access := "/api/v1/hosts", ""
		if token == "" {
			path = "/api/v1/me/hosts"
			access, _ = a.relayAccessToken(ctx)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path, nil)
		if err == nil {
			if token != "" {
				req.Header.Set("X-Relay-Token", token)
			} else {
				req.Header.Set(relay.AccessTokenHeader, access)
			}
			var resp *http.Response
			resp, err = http.DefaultClient.Do(req)
			if err == nil {
				defer resp.Body.Close()
				switch resp.StatusCode {
				case http.StatusOK:
					var body struct {
						Hosts []relay.HostStatus `json:"hosts"`
					}
					if json.NewDecoder(resp.Body).Decode(&body) == nil {
						hosts = body.Hosts
					} else {
						errMsg = tr("网关返回的内容看不懂，版本可能太旧")
					}
				case http.StatusUnauthorized:
					errMsg = tr("登录账号后才能经网关连接")
					if token != "" {
						errMsg = tr("自建网关不接受保存的令牌")
					}
				case http.StatusNotFound:
					errMsg = tr("这个地址不是 AnyRemote Connect 网关，或者网关版本太旧")
				default:
					errMsg = fmt.Sprintf(tr("网关出错（HTTP %d）"), resp.StatusCode)
				}
			}
		}
		if err != nil {
			errMsg = tr("连不上网关")
		}
		a.runUI(func() {
			a.gatewayLoading = false
			a.gatewayErr = errMsg
			a.gatewayFetchedAt = time.Now()
			if errMsg == "" {
				a.gatewayHosts = hosts
			}
		})
	}()
}

func (a *App) renderGatewayPage(c *ui.Context) {
	t := c.Theme()
	_, _, bottomSafe, _ := c.SafeArea()
	if strings.TrimSpace(a.settings.RelayURL) == "" && DefaultRelayURL != "" && !a.gatewayEditing {
		a.settings.RelayURL = DefaultRelayURL
	}
	configured := a.settings.RelayURL != ""
	if !configured {
		a.gatewayEditing = true
	}
	builtIn := a.usingDefaultRelay()

	ui.Scroll(c).Grow(1).Basis(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().MaxWidth(560).Padding(8, 16, a.tabBarReserve(bottomSafe), 16).Gap(24).Children(func() {
			intro := tr("不在同一网络时经网关连到电脑。默认用内置网关，登录账号就能用，不用填地址和令牌。能直连就走 P2P，连不通才由网关中转；画面全程端到端加密。")
			if !builtIn {
				intro = tr("不在同一网络时经自建网关连到电脑。能直连就走 P2P，连不通才由网关中转；画面全程端到端加密。")
			}
			ui.Text(c, intro).FontSize(14).LineHeight(1.5).TextColor(t.TextMuted).Padding(0, 4)

			// Gateway card
			ui.Column(c).FillWidth().Padding(16).Gap(12).Radius(22).Background(t.Surface).Children(func() {
				if a.gatewayEditing {
					ui.Text(c, tr("自建网关地址")).FontSize(13).TextColor(t.TextMuted)
					ui.TextInput(c.Key("gw-url"), &a.settings.RelayURL).
						Keyboard(ui.KeyboardURL).Autocorrect(false).Capitalize(ui.CapitalizeNone).ReturnKey(ui.ReturnNext).
						Font("monospace").Height(46).Radius(14).Background(t.Background).
						Placeholder("wss://relay.example.dev").Label(tr("网关地址"))
					ui.Text(c, tr("令牌（可选）")).FontSize(13).TextColor(t.TextMuted)
					tok := ui.TextInput(c.Key("gw-tok"), &a.settings.RelayToken).Password().
						Autocorrect(false).Capitalize(ui.CapitalizeNone).ReturnKey(ui.ReturnDone).
						Height(46).Radius(14).Background(t.Background).
						Placeholder(tr("自建网关的管理令牌，没有就留空")).Label(tr("网关令牌"))
					if pillButton(c.Key("gw-save"), tr("保存"), true, 48).FillWidth().Clicked() || tok.Submitted() {
						if strings.TrimSpace(a.settings.RelayURL) != "" {
							a.saveSettings()
							a.gatewayEditing = false
							a.gatewayHosts = nil
							a.refreshGateway()
							a.applyHostRelay() // this computer is reached through it too
						}
					}
					if DefaultRelayURL != "" && macLink(c, "gw-default", tr("改回内置网关")) {
						a.settings.RelayURL, a.settings.RelayToken = DefaultRelayURL, ""
						a.saveSettings()
						a.gatewayEditing = false
						a.gatewayHosts = nil
						a.refreshGateway()
						a.applyHostRelay()
					}
					return
				}
				ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
					sf(c, "globe", svgNetwork, 24).Color(t.Text)
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						if builtIn {
							ui.Text(c, tr("内置网关")).FontSize(15).Bold()
						} else {
							ui.Text(c, relayDisplayHost(a.settings.RelayURL)).Font("monospace").FontSize(15).SingleLine().TruncateMiddle()
						}
						// A refresh keeps the last answer up (the toolbar's button spins); only the first
						// read says it is reading.
						switch {
						case a.gatewayLoading && a.gatewayFetchedAt.IsZero():
							ui.Text(c, tr("正在读取…")).FontSize(12.5).TextColor(t.TextMuted)
						case a.gatewayErr != "":
							ui.Text(c, a.gatewayErr).FontSize(12.5).Bold().TextColor(t.Danger)
						case !a.gatewayFetchedAt.IsZero():
							ui.Textf(c, tr("%d 台电脑在线"), a.gatewayOnlineCount()).FontSize(12.5).Bold().TextColor(t.Success)
						}
					})
					if pillButton(c.Key("gw-edit"), tr("用自建网关…"), false, 32).Clicked() {
						a.gatewayEditing = true
					}
				})
			})

			if !configured || a.gatewayEditing {
				return
			}

			// Hosts on the gateway
			ui.Column(c).FillWidth().Gap(8).Children(func() {
				hostsTitle := tr("网关上的电脑")
				if builtIn {
					hostsTitle = tr("账号下的电脑")
				}
				sectionHeader(c, hostsTitle, "")
				groupedCard(c, func() {
					if len(a.gatewayHosts) == 0 {
						msg := tr("网关上还没有电脑。在电脑的「设置 › 高级 › 网关」里填入这个网关。")
						if builtIn {
							msg = tr("同一账号下打开着 AnyRemote 的电脑会出现在这里。")
						}
						ui.Row(c).FillWidth().Padding(18, 16).Gap(8).AlignItems(ui.Center).Children(func() {
							if a.gatewayLoading && a.gatewayFetchedAt.IsZero() {
								ui.Spinner(c).Size(12, 12)
								msg = tr("正在读取…")
							}
							ui.Text(c, msg).FontSize(13).TextColor(t.TextMuted)
						})
						return
					}
					for i, h := range a.gatewayHosts {
						h := h
						if i > 0 {
							ui.Divider(c).Margin(0, 0, 0, 52)
						}
						sym, ic := "laptopcomputer", svgLaptop
						var tags []string
						if !h.HasGUI {
							sym, ic = "server.rack", svgServer
							tags = append(tags, tr("仅终端"))
						}
						ep := clientconn.FormatRelayEndpoint(a.settings.RelayURL, h.HostID)
						isConn := a.conn != nil && a.conn.Endpoint() == ep
						if !h.Online {
							tags = []string{tr("离线 · ") + formatRelativeTime(h.LastSeen)}
						}
						name := h.Hostname
						if name == "" {
							name = h.HostID
						}
						opacity := float32(1)
						if !h.Online {
							opacity = 0.5
						}
						ui.Box(c.Key("gwh-" + h.HostID)).FillWidth().Opacity(opacity).Children(func() {
							if h.HostID == a.authStore.Identity().DeviceID {
								tags = append([]string{tr("本机")}, tags...)
							}
							a.deviceRowBody(c, sym, ic, name, strings.Join(tags, " · "), func() {
								if !h.Online || h.HostID == a.authStore.Identity().DeviceID {
									return
								}
								if isConn {
									ui.Text(c, tr("已连接")).FontSize(13).Bold().TextColor(t.Success)
									return
								}
								// A host this phone never paired with asks for its code, which brings up the code card.
								if pillButton(c.Key("gwc-"+h.HostID), tr("连接"), false, 32).Clicked() {
									a.settings.RelayHostID = h.HostID
									a.saveSettings()
									a.selectedHostID = ep
									a.endpointInput = ep
									a.connectToEndpoint(ep, "")
								}
							})
						})
					}
				})
			})
		})
	})
}

// formatRelativeTime says how long ago a moment was: 刚刚, N分钟前, N小时前, or the date.
func formatRelativeTime(unixSec int64) string {
	if unixSec <= 0 {
		return ""
	}
	d := time.Since(time.Unix(unixSec, 0))
	if d < 45*time.Second {
		return tr("刚刚")
	}
	if d < time.Hour {
		return fmt.Sprintf(tr("%d分钟前"), int(d.Minutes()))
	}
	if d < 24*time.Hour {
		return fmt.Sprintf(tr("%d小时前"), int(d.Hours()))
	}
	return time.Unix(unixSec, 0).Format("01-02 15:04")
}

// renderMacPINPrompt asks for the pairing code, only once a computer has said it wants one.
func (a *App) renderMacPINPrompt(c *ui.Context) {
	t := c.Theme()
	target := a.pinPromptHost
	if target == "" {
		target = tr("那台电脑")
	}
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		sectionHeader(c, tr("第一次连接 ")+target, "")
		groupedCard(c, func() {
			ui.Column(c).FillWidth().Padding(12).Gap(10).Children(func() {
				ui.Text(c, tr("输入 ")+target+tr(" 上「让手机连到这台电脑」页显示的配对码。配对一次以后就不用再输。")).
					FontSize(12.5).TextColor(t.TextMuted)
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					in := macField(c, ui.TextInput(c.Key("m-pin-in"), &a.pinInput).
						Placeholder(tr("配对码")).Capitalize(ui.CapitalizeCharacters).Autocorrect(false).
						Font("monospace").MaxLength(16).Label(tr("配对码"))).Height(28).Grow(1).MinWidth(0)
					if macButton(c.Key("m-pin-cancel"), tr("取消"), false).Clicked() {
						a.needPINPrompt, a.pinPromptErr, a.pinInput = false, "", ""
						a.manualOpen = false
					}
					ep := a.desiredEndpoint
					if ep == "" {
						ep = strings.TrimSpace(a.endpointInput)
					}
					if (macButton(c.Key("m-do-connect"), tr("连接"), true).Clicked() || in.Submitted()) && ep != "" && strings.TrimSpace(a.pinInput) != "" {
						a.needPINPrompt = false
						a.selectedHostID = ep
						a.connectToEndpoint(ep, auth.NormalizePairingCode(a.pinInput))
					}
				})
				if a.pinPromptErr != "" {
					ui.Text(c, a.pinPromptErr).FontSize(12.5).TextColor(t.Danger)
				}
			})
		})
	})
}
