package uiapp

import (
	"github.com/egoist/mygo/ui"
)

// MARK: - 正在控制这台电脑
//
// While a device watches a window or the desktop of this computer, the bottom of the sidebar says which
// one, with a button that disconnects it. The menu of the icon in the menu bar or notification area
// does too (tray.go). Nothing is put on the desktop.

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

func (a *App) renderSidebarControlled(c *ui.Context) {
	t := c.Theme()
	for _, d := range a.controllers() {
		ui.Row(c.Key("controlled-"+d.id)).FillWidth().Shrink(0).Padding(6, sideInset+4, 8, sideInset+8).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(7, 7).Radius(3.5).Shrink(0).Background(t.Success)
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(1).Children(func() {
				ui.Text(c, d.name).FontSize(12.5).FontWeight(600).SingleLine()
				ui.Text(c, tr("正在控制这台电脑")).FontSize(11).TextColor(t.TextMuted).SingleLine()
			})
			if pillButton(c.Key("off"), tr("断开"), false, 28).Clicked() {
				a.localHost.DisconnectClient(d.id)
			}
		})
	}
}
