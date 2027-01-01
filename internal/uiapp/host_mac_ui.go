package uiapp

import (
	"runtime"

	"anyremote/internal/permissionflow"

	"github.com/egoist/mygo/ui"
)

// macSettingRow is a title, an optional note under it, and a control at the trailing edge.
func macSettingRow(c *ui.Context, title, sub string, trailing func()) {
	t := c.Theme()
	ui.Row(c).FillWidth().MinHeight(48).Padding(9, 16).Gap(14).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, title).FontSize(13.5)
			if sub != "" {
				ui.Text(c, sub).FontSize(12).TextColor(t.TextMuted)
			}
		})
		if trailing != nil {
			trailing()
		}
	})
}

func macRowDivider(c *ui.Context) { ui.Divider(c).Margin(0, 16, 0, 16) }

// renderMacPermSummary is one line while both permissions are granted, the full rows otherwise.
func (a *App) renderMacPermSummary(c *ui.Context) {
	t := c.Theme()
	if runtime.GOOS != "darwin" {
		return
	}
	if a.permScreenOK && a.permAccessOK {
		ui.Row(c).FillWidth().MinHeight(40).Padding(8, 16).Gap(8).AlignItems(ui.Center).Children(func() {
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
	ui.Row(c).FillWidth().Padding(4, 16, 10, 16).Children(func() {
		ui.Spacer(c)
		a.permissionHelpButton(c)
	})
}

// renderMacAddrRow shows this computer's first address; a click opens out all of them.
func (a *App) renderMacAddrRow(c *ui.Context) {
	t := c.Theme()
	addrs := a.localAddresses()
	first := tr("无")
	if len(addrs) > 0 {
		first = addrs[0]
	}
	b := ui.ButtonBase(c.Key("host-addr")).FillWidth().MinHeight(40).Padding(8, 16).Gap(8).AlignItems(ui.Center).Label(tr("本机地址")).FocusRing(false)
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
	kv(tr("设备 ID"), a.localHost.HostID())
	for _, ep := range addrs {
		if isTailscaleEndpoint(ep) {
			kv("Tailscale", ep)
		} else {
			kv(tr("局域网"), ep)
		}
	}
	ui.Box(c).Height(6)
}
