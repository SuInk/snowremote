package uiapp

import (
	"fmt"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/permissionflow"

	"github.com/egoist/mygo/ui"
)

// macSettingRow is a title, an optional note under it, and a control at the trailing edge.
func macSettingRow(c *ui.Context, title, sub string, trailing func()) {
	t := c.Theme()
	ui.Row(c).FillWidth().MinHeight(44).Padding(8, 12).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, title).FontSize(13)
			if sub != "" {
				ui.Text(c, sub).FontSize(11.5).TextColor(t.TextMuted)
			}
		})
		if trailing != nil {
			trailing()
		}
	})
}

func macRowDivider(c *ui.Context) { ui.Divider(c).Margin(0, 12, 0, 12) }

func (a *App) renderMacPairCard(c *ui.Context) {
	t := c.Theme()
	link, ok := a.localPairingLink()
	code := a.localHost.PIN()
	exp := a.localHost.PINExpiresAt()
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		groupedCard(c, func() {
			ui.Row(c).FillWidth().Padding(14).Gap(18).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(132, 132).Shrink(0).Padding(9).Radius(10).Background(ui.RGB(255, 255, 255)).Center().Children(func() {
					if !ok {
						ui.Text(c, tr("没有可用的网络地址")).FontSize(11.5).TextColor(ui.RGB(90, 90, 98))
					} else if bmp := a.pairingQRBitmap(link.URL()); bmp != nil {
						ui.Image(c, bmp).Fit(ui.Contain).Fill().Label(tr("配对二维码"))
					}
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(10).Children(func() {
					step := func(n, text string) {
						ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
							ui.Box(c).Size(18, 18).Radius(9).Shrink(0).Center().Background(t.Text.Alpha(0.12)).Children(func() {
								ui.Text(c, n).FontSize(11).FontWeight(600)
							})
							ui.Text(c, text).FontSize(13)
						})
					}
					step("1", tr("在手机上打开 AnyRemote"))
					step("2", tr("点「添加电脑」，扫左边的二维码"))
					ui.Box(c).FillWidth().Height(0.5).Background(t.Text.Alpha(0.1))
					ui.Column(c).Gap(2).Children(func() {
						ui.Text(c, tr("扫不了？在手机上输入配对码")).FontSize(11.5).TextColor(t.TextMuted)
						ui.Text(c, code).Font("monospace").FontSize(24).FontWeight(500).LetterSpacing(2).Selectable()
					})
					ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						if !exp.IsZero() {
							ui.Textf(c, tr("%s 后自动换新"), formatCountdown(time.Until(exp))).FontSize(11.5).TextColor(t.TextMuted).FontFeatures("tnum")
						} else {
							ui.Text(c, tr("固定配对码")).FontSize(11.5).TextColor(t.TextMuted)
						}
						ui.Spacer(c)
						if macButton(c.Key("host-cp"), tr("复制"), false).Clicked() {
							c.WriteClipboard(code)
							c.Toast(tr("已复制配对码"))
						}
						if macButton(c.Key("host-rot"), tr("换一个"), false).Clicked() {
							a.localHost.RotatePIN()
						}
					})
				})
			})
		})
	})
}

func (a *App) renderMacHostGateway(c *ui.Context) {
	t := c.Theme()
	online, _, relayErr := a.localHost.RelayStatus()
	pending := a.localHost.RelayAwaitingApproval()
	on := a.hostRelayURL() != ""
	note, col := "", t.TextMuted
	switch {
	case !on:
	case online:
		note, col = tr("已连上"), t.Success
	case pending:
		note, col = tr("等待网关管理员批准"), t.Warning
	case relayErr != "":
		note, col = gatewayErrorMessage(relayErr), t.Danger
	default:
		note, col = tr("正在连接…"), t.Warning
	}
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		sectionHeader(c, tr("更多"), "")
		groupedCard(c, func() {
			macSettingRow(c, tr("不在同一网络也能连"), tr("经网关转发，内容端到端加密"), func() {
				sw := on
				if ui.Switch(c.Key("host-relay-sw"), &sw).Label(tr("从任何网络连接")).Changed() {
					if sw && strings.TrimSpace(a.settings.RelayURL) == "" {
						if DefaultRelayURL == "" {
							a.page = navGateway
							c.Toast(tr("先填网关地址"))
							return
						}
						a.settings.RelayURL = DefaultRelayURL
					}
					a.settings.HostRelayOff = !sw
					a.applyHostRelay()
				}
			})
			if on && note != "" {
				macRowDivider(c)
				b := ui.ButtonBase(c.Key("host-gw-row")).FillWidth().MinHeight(40).Padding(8, 12).Gap(8).AlignItems(ui.Center).Label(tr("网关")).FocusRing(false)
				b.Children(func() {
					ui.Text(c, tr("网关")).FontSize(13).Shrink(0)
					ui.Spacer(c)
					statusDot(c, col)
					ui.Text(c, note).FontSize(11.5).TextColor(col).SingleLine().Shrink(1).MinWidth(0)
					sf(c, "chevron.right", svgChevronRight, 10).Color(t.TextMuted)
				})
				if b.Clicked() {
					a.page = navGateway
				}
			}
			if on && pending {
				macRowDivider(c)
				ui.Column(c).FillWidth().Padding(8, 12, 10, 12).Gap(4).Children(func() {
					ui.Text(c, tr("请管理员在网关控制台的「待批准」里核对这台电脑的设备 ID：")).FontSize(11.5).TextColor(t.TextMuted)
					ui.Text(c, a.localHost.HostInfo().HostID).Font("monospace").FontSize(12).Selectable()
				})
			}
			macRowDivider(c)
			a.renderMacPermSummary(c)
			macRowDivider(c)
			a.renderMacAddrRow(c)
		})
	})
}

// renderMacHostAddresses lists where phones can reach this computer, for typing an address by hand.
func (a *App) renderMacHostAddresses(c *ui.Context) {
	t := c.Theme()
	link, _ := a.localPairingLink()
	info := a.localHost.HostInfo()
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		sectionHeader(c, tr("本机地址"), "")
		groupedCard(c, func() {
			first := true
			kv := func(k, v string) {
				if !first {
					macRowDivider(c)
				}
				first = false
				ui.Row(c).FillWidth().MinHeight(36).Padding(8, 12).Gap(12).AlignItems(ui.Center).Children(func() {
					ui.Text(c, k).FontSize(13).Shrink(0)
					ui.Spacer(c)
					ui.Text(c, v).FontSize(12).Font("monospace").TextColor(t.TextMuted).SingleLine().TruncateMiddle().Selectable()
				})
			}
			kv(tr("设备 ID"), info.HostID)
			lan := 0
			for _, ep := range link.LAN {
				if isTailscaleEndpoint(ep) {
					kv("Tailscale", ep)
				} else {
					lan++
					label := tr("局域网")
					if lan > 1 {
						label = fmt.Sprintf(tr("局域网 %d"), lan)
					}
					kv(label, ep)
				}
			}
			if len(link.LAN) == 0 {
				kv(tr("局域网"), tr("无"))
			}
		})
		ui.Text(c, tr("手机连不上二维码时，可以在手机上「通过地址连接」输入上面的地址。")).FontSize(11.5).TextColor(t.TextMuted).Padding(0, 4)
	})
}

// renderMacPhones lists the phones paired with this computer, those connected now first, each with
// what it is doing and the one thing to do to it.
func (a *App) renderMacPhones(c *ui.Context) {
	t := c.Theme()
	active := map[string]string{}
	var order []string
	names := map[string]string{}
	for _, cl := range a.localHost.ActiveClients() {
		st := tr("已连接")
		if cl.StreamingWindowID != 0 {
			st = tr("正在查看窗口")
		}
		active[cl.DeviceID] = st
		order = append(order, cl.DeviceID)
		names[cl.DeviceID] = cl.DeviceName
	}
	paired := map[string]int64{}
	for _, p := range a.localHost.TrustedPeers() {
		paired[p.DeviceID] = p.PairedAt
		if _, ok := active[p.DeviceID]; !ok {
			order = append(order, p.DeviceID)
		}
		if names[p.DeviceID] == "" {
			names[p.DeviceID] = p.DeviceName
		}
	}
	// The host keeps both in maps: a fixed order, so the rows don't swap places as they redraw.
	// Connected phones first, then by when they were paired, then by name.
	sort.SliceStable(order, func(i, j int) bool {
		x, y := order[i], order[j]
		_, xOn := active[x]
		_, yOn := active[y]
		if xOn != yOn {
			return xOn
		}
		if paired[x] != paired[y] {
			return paired[x] < paired[y]
		}
		if names[x] != names[y] {
			return names[x] < names[y]
		}
		return x < y
	})
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		groupedCard(c, func() {
			if len(order) == 0 {
				ui.Row(c).FillWidth().Padding(14, 12).Children(func() {
					ui.Text(c, tr("还没有手机连过这台电脑")).FontSize(12.5).TextColor(t.TextMuted)
				})
				return
			}
			for i, id := range order {
				id := id
				if i > 0 {
					macRowDivider(c)
				}
				name := names[id]
				if name == "" {
					name = tr("未命名设备")
				}
				st, on := active[id]
				sub, col := st, t.Success
				if !on {
					sub, col = tr("配对于 ")+time.Unix(paired[id], 0).Format("2006-01-02"), t.TextMuted
				}
				ui.Row(c.Key("ph-"+id)).FillWidth().MinHeight(48).Padding(6, 12).Gap(12).AlignItems(ui.Center).Children(func() {
					sf(c, "iphone", svgPhone, 17).Color(t.Text.Alpha(0.8))
					ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
						ui.Text(c, name).FontSize(13).SingleLine()
						ui.Text(c, sub).FontSize(11.5).TextColor(col).SingleLine()
					})
					if on {
						if macButton(c.Key("ph-off-"+id), tr("断开"), false).Clicked() {
							a.localHost.DisconnectClient(id)
							c.Toast(tr("已断开 ") + name)
						}
					} else if _, ok := paired[id]; ok {
						if macButton(c.Key("ph-rm-"+id), tr("移除"), false).Clicked() {
							a.localHost.RemoveTrustedPeer(id)
							a.localHost.DisconnectClient(id)
							c.Toast(tr("已移除，") + name + tr(" 下次连接需要重新配对"))
						}
					}
				})
			}
		})
	})
}

// renderMacPermSummary is one line while both permissions are granted, the full rows otherwise.
func (a *App) renderMacPermSummary(c *ui.Context) {
	t := c.Theme()
	if runtime.GOOS != "darwin" {
		return
	}
	if a.permScreenOK && a.permAccessOK {
		ui.Row(c).FillWidth().MinHeight(40).Padding(8, 12).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tr("系统权限")).FontSize(13)
			ui.Spacer(c)
			statusDot(c, t.Success)
			ui.Text(c, tr("都已授权")).FontSize(12).TextColor(t.TextMuted)
		})
		return
	}
	a.renderPermStatusRow(c, screenRecordingTitle(), tr("只采集手机选中的那个窗口"), a.permScreenOK, permissionflow.ScreenRecording, true)
	macRowDivider(c)
	a.renderPermStatusRow(c, accessibilityTitle(), tr("把手机上的点按、滚动和键盘输入送到窗口"), a.permAccessOK, permissionflow.Accessibility, false)
}

// renderMacAddrRow shows this computer's first address; a click opens out all of them.
func (a *App) renderMacAddrRow(c *ui.Context) {
	t := c.Theme()
	link, _ := a.localPairingLink()
	first := tr("无")
	if len(link.LAN) > 0 {
		first = link.LAN[0]
	}
	b := ui.ButtonBase(c.Key("host-addr")).FillWidth().MinHeight(40).Padding(8, 12).Gap(8).AlignItems(ui.Center).Label(tr("本机地址")).FocusRing(false)
	b.Children(func() {
		ui.Text(c, tr("本机地址")).FontSize(13)
		ui.Spacer(c)
		if !a.hostAddrOpen {
			ui.Text(c, first).FontSize(12).Font("monospace").TextColor(t.TextMuted).SingleLine()
		}
		sym, ic := "chevron.right", svgChevronRight
		if a.hostAddrOpen {
			sym, ic = "chevron.down", svgChevronDown
		}
		sf(c, sym, ic, 10).Color(t.TextMuted)
	})
	if b.Clicked() {
		a.hostAddrOpen = !a.hostAddrOpen
	}
	if !a.hostAddrOpen {
		return
	}
	kv := func(k, v string) {
		ui.Row(c).FillWidth().Padding(4, 12, 4, 24).Gap(12).AlignItems(ui.Center).Children(func() {
			ui.Text(c, k).FontSize(12).TextColor(t.TextMuted).Shrink(0)
			ui.Spacer(c)
			ui.Text(c, v).FontSize(12).Font("monospace").SingleLine().TruncateMiddle().Selectable()
		})
	}
	kv(tr("设备 ID"), a.localHost.HostInfo().HostID)
	for _, ep := range link.LAN {
		if isTailscaleEndpoint(ep) {
			kv("Tailscale", ep)
		} else {
			kv(tr("局域网"), ep)
		}
	}
	ui.Box(c).Height(6)
}
