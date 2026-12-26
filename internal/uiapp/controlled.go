package uiapp

import (
	"fmt"
	"math"
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// MARK: - 正在控制这台电脑
//
// While a device watches a window or the desktop of this computer, a small capsule in the corner of
// its screen says which one. The device's picture leaves it out, so it lets the mouse through: a
// button there would take clicks from someone who can't see it. The menu of the icon in the menu bar
// or notification area disconnects the device (tray.go).

const (
	controlledH, controlledMargin = 40, 12
	controlledPad, controlledDot  = 14, 7
	controlledGap                 = 8
)

var controlledInk = ui.Span{Size: 12.5, Weight: 500}

// controlledName is how long a device's name may be, so that the rest of the line shows too.
const controlledName = 16

// controlledNow is the capsule, and what it says.
type controlledNow struct {
	win  *mygo.Window
	text string
	w    int // how wide it is
}

// controlledText is what the capsule says now, or "" when nobody watches or it is turned off.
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

// syncControlled shows, changes or takes away the capsule. It is called on the UI thread with
// syncTray, about once a second.
func (a *App) syncControlled() {
	if a.win == nil || !hasTray(runtime.GOOS) { // a test, or Linux, where the picture would have it too
		return
	}
	text := a.controlledText()
	was := a.controlled.text
	a.controlled.text = text
	switch {
	case text == "":
		a.closeControlled()
	case a.controlled.win == nil:
		a.openControlled()
	case text != was:
		a.controlled.win.Update(func() {})
	}
}

// openControlled opens it as wide as its text probably is; viewControlled measures it. The window is
// the capsule itself, not a clear one around it: Windows may paint those white.
func (a *App) openControlled() {
	a.controlled.w = controlledGuess(a.controlled.text)
	x, y := controlledPlace(mygo.Screen.PrimaryDisplay().WorkArea, a.controlled.w)
	w := mygo.NewWindow(mygo.WindowOptions{
		Title: "AnyRemote", Width: a.controlled.w, Height: controlledH, X: x, Y: y,
		Hidden: true, Panel: true, Frameless: true, CornerRadius: 12, BackgroundColor: "#1c1c1f",
		DisableResize: true, IgnoreMouseEvents: true,
		Content: ui.View(a.viewControlled),
	})
	w.SetContentProtection(true) // on a Mac the picture leaves out all of the app's windows anyway
	a.controlled.win = w
	w.ShowInactive()
}

// controlledGuess is about how wide the capsule is with this text.
func controlledGuess(text string) int {
	w := 2*controlledPad + controlledDot + controlledGap
	for _, r := range text {
		if r < 0x2E80 {
			w += 7
		} else {
			w += 13
		}
	}
	return w
}

// fitControlled makes the window w wide, still in its corner.
func (a *App) fitControlled(w int) {
	if a.controlled.win == nil || a.controlled.w == w {
		return
	}
	a.controlled.w = w
	x, y := controlledPlace(mygo.Screen.PrimaryDisplay().WorkArea, w)
	a.controlled.win.SetBounds(mygo.Rectangle{X: x, Y: y, Width: w, Height: controlledH})
}

func (a *App) closeControlled() {
	if w := a.controlled.win; w != nil {
		a.controlled.win = nil
		w.Close()
	}
}

// controlledPlace is where a capsule w wide goes: the lower right corner of a screen's work area.
func controlledPlace(area mygo.Rectangle, w int) (x, y int) {
	return area.X + area.Width - w - controlledMargin, area.Y + area.Height - controlledH - controlledMargin
}

func (a *App) viewControlled(c *ui.Context) {
	ink := controlledInk
	ink.Text = a.controlled.text
	tw, _ := c.MeasureText(0, ink)
	if w := int(math.Ceil(float64(tw))) + 1 + 2*controlledPad + controlledDot + controlledGap; w != a.controlled.w {
		a.runUI(func() { a.fitControlled(w) })
	}
	ui.Row(c).Fill().Padding(0, controlledPad).Gap(controlledGap).AlignItems(ui.Center).Background(ui.RGB(28, 28, 31)).Children(func() {
		ui.Box(c).Size(controlledDot, controlledDot).Radius(controlledDot / 2.0).Background(ui.RGB(52, 199, 89)).Shrink(0)
		ui.Text(c, a.controlled.text).FontSize(12.5).FontWeight(500).TextColor(ui.RGB(255, 255, 255)).SingleLine()
	})
}

func (a *App) controlledRow(c *ui.Context) {
	macSettingRow(c, tr("被控制时在屏幕上提醒"), tr("屏幕右下角显示是哪台设备，对方的画面里没有"), func() {
		on := !a.settings.ControlledNoticeOff
		if macSwitch(c.Key("gen-controlled"), &on).Label(tr("被控制时在屏幕上提醒")).Changed() {
			a.settings.ControlledNoticeOff = !on
			a.saveSettings()
			a.syncControlled()
		}
	})
}
