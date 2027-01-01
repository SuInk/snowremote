package uiapp

import (
	"github.com/egoist/mygo/ui"
)

// MARK: - 正在控制这台电脑
//
// Keep the device and its disconnect button in the sidebar, or under the top bar when
// there's no sidebar. Neither belongs in the scrolling part of a page.

// controller is a device that watches this computer.
type controller struct{ id, name string }

// controllers are the devices that watch this computer now.
func (a *App) controllers() (out []controller) {
	if a.viewer || a.localHost == nil {
		return nil
	}
	seen := map[string]bool{a.localHost.HostID(): true} // the app's own connection to itself is no device
	for _, cl := range a.localHost.ActiveClients() {
		if cl.StreamingWindowID == 0 || seen[cl.DeviceID] {
			continue
		}
		seen[cl.DeviceID] = true
		out = append(out, controller{cl.DeviceID, firstNonEmpty(cl.DeviceName, tr("未命名设备"))})
	}
	return out
}

func (a *App) renderControlled(c *ui.Context) {
	t := c.Theme()
	for _, d := range a.controllers() {
		row := ui.Row(c.Key("controlled-"+d.id)).FillWidth().Shrink(0).Padding(6, sideInset+4, 6, sideInset+8).Gap(8).AlignItems(ui.Center).Background(t.Success.Alpha(0.10))
		row.Children(func() {
			ui.Box(c).Size(7, 7).Radius(3.5).Shrink(0).Background(t.Success)
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(1).Children(func() {
				ui.Text(c, d.name).FontSize(12.5).FontWeight(600).SingleLine()
				ui.Text(c, tr("正在控制这台电脑")).FontSize(11).TextColor(t.TextMuted).SingleLine()
			})
			if pillButton(c.Key("off"), tr("断开"), false, 26).Clicked() {
				a.localHost.DisconnectClient(d.id)
			}
		})
	}
}

func (a *App) controlledSidebarRow(c *ui.Context, d controller) {
	t := c.Theme()
	ui.Row(c.Key("controlled-"+d.id)).FillWidth().Padding(7, 8, 7, 10).Gap(9).AlignItems(ui.Center).Background(t.Success.Alpha(0.06)).Children(func() {
		ui.Box(c).Size(18, 18).Shrink(0).Center().Children(func() {
			ui.Box(c).Size(7, 7).Radius(3.5).Background(t.Success)
		})
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(1).Children(func() {
			ui.Text(c, d.name).FontSize(12.5).FontWeight(600).TextColor(t.Text.Alpha(0.92)).SingleLine()
			ui.Text(c, tr("正在控制这台电脑")).FontSize(11).TextColor(t.TextMuted).SingleLine()
		})
		off := ui.ButtonBase(c.Key("off")).Height(24).Padding(0, 8).Radius(6).Shrink(0).Center().Label(tr("断开")).FocusRing(false)
		bg := t.Text.Alpha(0.08)
		if off.Hovered() {
			bg = t.Text.Alpha(0.14)
		}
		off.Background(bg).Children(func() {
			ui.Text(c, tr("断开")).FontSize(11.5).FontWeight(500).TextColor(t.Text.Alpha(0.85)).SingleLine()
		})
		if off.Clicked() {
			a.localHost.DisconnectClient(d.id)
		}
	})
}
