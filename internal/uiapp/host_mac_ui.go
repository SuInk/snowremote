package uiapp

import (
	"runtime"
	"strings"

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
	addrs := a.localAddresses()
	first := tr("无")
	if len(addrs) > 0 {
		first = addrs[0]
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
	for _, ep := range addrs {
		if isTailscaleEndpoint(ep) {
			kv("Tailscale", ep)
		} else {
			kv(tr("局域网"), ep)
		}
	}
	ui.Box(c).Height(6)
}
