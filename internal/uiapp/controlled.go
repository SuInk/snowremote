package uiapp

import (
	"fmt"

	"github.com/egoist/mygo/ui"
)

// MARK: - 正在控制这台电脑
//
// While a device watches a window or the desktop of this computer, an in-app strip at the top of
// the AnyRemote window says which one (no system-wide floating overlay over other apps).

// controlledName is how long a device's name may be, so that the rest of the line shows too.
const controlledName = 16

// controlledNow keeps the latest in-app controlled banner state.
type controlledNow struct {
	text string
}

// ControlledSpot is kept for backwards compatibility with older saved settings files.
type ControlledSpot struct {
	X  int     `json:"x"`
	Y  int     `json:"y"`
	FX float64 `json:"fx"`
	FY float64 `json:"fy"`
}

// controlledText is what the in-app banner says now, or "" when nobody watches or it is turned off.
func (a *App) controlledText() string {
	if a.viewer || a.localHost == nil || a.settings.ControlledNoticeOff {
		return ""
	}
	seen := map[string]bool{a.localHost.HostID(): true} // the app's own connection to itself is no device
	first, n := "", 0
	for _, cl := range a.localHost.ActiveClients() {
		if cl.StreamingWindowID == 0 || seen[cl.DeviceID] {
			continue
		}
		seen[cl.DeviceID] = true
		if n++; n == 1 {
			if first = cl.DeviceName; first == "" {
				first = tr("未命名设备")
			}
		}
	}
	if r := []rune(first); len(r) > controlledName {
		first = string(r[:controlledName-1]) + "…"
	}
	switch n {
	case 0:
		return ""
	case 1:
		return fmt.Sprintf(tr("%s 正在控制这台电脑"), first)
	}
	return fmt.Sprintf(tr("%s 等 %d 台设备正在控制这台电脑"), first, n)
}

// syncControlled updates the in-app controlled notice text; no floating desktop window is opened.
func (a *App) syncControlled() {
	a.controlled.text = a.controlledText()
}

func (a *App) closeControlled() {
	a.controlled.text = ""
}

// renderControlledBanner shows the being-controlled notice inside the AnyRemote window only.
func (a *App) renderControlledBanner(c *ui.Context) {
	text := a.controlledText()
	a.controlled.text = text
	if text == "" {
		return
	}
	t := c.Theme()
	ui.Row(c.Key("controlled-banner")).FillWidth().Padding(8, 14).Gap(10).AlignItems(ui.Center).
		Background(t.Success.Alpha(0.14)).Children(func() {
		ui.Box(c).Size(7, 7).Radius(3.5).Background(t.Success).Shrink(0)
		ui.Text(c, text).FontSize(12.5).FontWeight(500).TextColor(t.Text).Grow(1).MinWidth(0).SingleLine()
		if macButton(c.Key("controlled-disconnect"), tr("断开"), false).Shrink(0).Clicked() {
			selfID := a.localHost.HostID()
			for _, cl := range a.localHost.ActiveClients() {
				if cl.StreamingWindowID != 0 && cl.DeviceID != selfID {
					a.localHost.DisconnectClient(cl.DeviceID)
				}
			}
		}
	})
}

func (a *App) controlledRow(c *ui.Context) {
	macSettingRow(c, tr("被控制时在应用内提醒"), tr("仅在 AnyRemote 窗口顶部显示，不在桌面悬浮"), func() {
		on := !a.settings.ControlledNoticeOff
		if macSwitch(c.Key("gen-controlled"), &on).Label(tr("被控制时在应用内提醒")).Changed() {
			a.settings.ControlledNoticeOff = !on
			a.saveSettings()
			a.syncControlled()
		}
	})
}
