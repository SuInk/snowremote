package uiapp

import (
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/plugins/permissionflow"
	"github.com/egoist/mygo/ui"

	"anyremote/internal/discovery"
	"anyremote/internal/protocol"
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
				(tb.pg == navDevices && (a.page == navPreferences || a.page == navHostSharing))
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
	ui.Scroll(c).Grow(1).Basis(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().MaxWidth(600).AlignSelf(ui.Center).Padding(8, 16, a.tabBarReserve(bottomSafe), 16).Gap(22).Children(func() {

			// Connected computer
			if a.conn != nil {
				a.renderConnectedCard(c)
			}

			a.renderComputersSection(c)

			// This Mac as a host (the sidebar has it on desktop)
			if isDesktop && !a.desktop {
				ui.Column(c).FillWidth().Gap(8).Children(func() {
					sectionHeader(c, tr("本机被控"), "")
					groupedCard(c, func() {
						sub := tr("已关闭，其他设备连不到这台电脑")
						if a.localHostOn {
							sub = tr("同一账号的手机可以连到这台电脑")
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

// renderComputersSection is the one list of computers to connect to: the ones found on the local
// network and the ones on this Tailscale account. This device itself is never listed: a device does
// not control itself.
func (a *App) renderComputersSection(c *ui.Context) {
	t := c.Theme()
	localEP := fmt.Sprintf("127.0.0.1:%d", protocol.DefaultPort)
	selfID := a.authStore.Identity().DeviceID
	var found []discovery.DiscoveredHost
	for _, dh := range bestRoutes(a.discovered) {
		if dh.Endpoint == localEP || dh.Host.HostID == selfID || (a.localHost != nil && dh.Host.HostID == a.localHost.HostInfo().HostID) {
			continue
		}
		found = append(found, dh)
	}

	a.failShown = false
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		a.renderTailnetLoginCard(c)
		if len(found) > 0 {
			sectionHeader(c, tr("在线"), "")
			groupedCard(c, func() {
				for i, dh := range found {
					if i > 0 {
						ui.Divider(c).Margin(0, 0, 0, 52)
					}
					a.nearbyRow(c, dh)
				}
			})
		}
		// A failure no row owns (an address typed in): under the list.
		if a.failedMsg != "" && !a.failShown && !a.connecting && a.conn == nil {
			ui.Text(c, a.failedMsg).FontSize(12.5).TextColor(t.Danger).Padding(0, 16)
		}
		if len(found) == 0 {
			if macStyle {
				groupedCard(c, func() {
					ui.Column(c).FillWidth().Padding(28, 16).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Spinner(c).Size(14, 14)
							ui.Text(c, tr("正在寻找附近的电脑…")).FontSize(13)
						})
						ui.Text(c, tr("那台电脑要开着 AnyRemote，并且和这台在同一个网络里。")).FontSize(11.5).TextColor(t.TextMuted).TextAlign(ui.Center)
					})
				})
			} else {
				ui.Text(c, tr("正在搜索附近的电脑…")).FontSize(12.5).TextColor(t.TextMuted).Padding(0, 16)
			}
		}
	})
}

// nearbyRow is a computer found on the LAN or on the Tailscale account.
func (a *App) nearbyRow(c *ui.Context, dh discovery.DiscoveredHost) {
	t := c.Theme()
	sym, ic := "laptopcomputer", svgLaptop
	sub := tr("附近 · 局域网")
	if dh.Source == "tailscale" {
		sub = tr("附近 · Tailscale")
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
	rowKey := firstNonEmpty(dh.Host.HostID, dh.Endpoint) + "-" + dh.Endpoint
	a.deviceRowFail(c, "mdev-"+rowKey, sym, ic, dh.Host.Hostname, sub, failed, func() {
		if isConn {
			ui.Text(c, tr("已连接")).FontSize(13).Bold().TextColor(t.Success)
		} else if pillButton(c.Key("mconn-"+rowKey), tr("连接"), false, 32).Clicked() {
			a.selectedHostID = dh.Endpoint
			a.endpointInput = dh.Endpoint
			a.connectToEndpoints(append([]string{dh.Endpoint}, dh.Others...))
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
	if ts := a.tailnetRouteLabel(); ts != "" {
		proto = ts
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

// MARK: - 添加电脑 sheet

// MARK: - 扫码 sheet

// MARK: - 本机被控 (this Mac as a host)

func (a *App) renderHostSharingPage(c *ui.Context) {
	t := c.Theme()
	_, _, bottomSafe, _ := c.SafeArea()
	if macStyle {
		a.page = navDevices // the Mac has no page of its own for this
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
					if macSwitch(c.Key("host-sw"), &on).Label(tr("允许远程控制")).Changed() {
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

				a.renderActiveClientsSection(c)
				a.renderHostPermissionsSection(c)
			})
		})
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
				if cl.Tailnet {
					parts = append(parts, "Tailscale")
				} else if cl.P2P {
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
