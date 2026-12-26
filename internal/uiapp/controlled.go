package uiapp

import (
	"fmt"
	"math"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// MARK: - 正在控制这台电脑
//
// While a device watches a window or the desktop of this computer, a small capsule in the corner of
// its screen says which one. The device's picture leaves it out, so it lets the mouse through: it
// would take clicks from someone who can't see it. Only while this computer's own mouse is over it
// does it take the mouse, to be dragged elsewhere (controlledHold). The menu of the icon in the menu
// bar or notification area disconnects the device (tray.go).

const (
	controlledH, controlledMargin = 40, 12
	controlledPad, controlledDot  = 14, 7
	controlledGap                 = 8

	controlledTick  = 100 * time.Millisecond // how often to look where the mouse is
	controlledQuiet = 500 * time.Millisecond // the mouse is a device's for this long after its last input
	controlledRest  = 500 * time.Millisecond // the capsule was let go once it has been still this long
)

var controlledInk = ui.Span{Size: 12.5, Weight: 500}

// controlledName is how long a device's name may be, so that the rest of the line shows too.
const controlledName = 16

// controlledNow is the capsule, and what it says.
type controlledNow struct {
	win  *mygo.Window
	text string
	w    int            // how wide it is
	at   mygo.Rectangle // where it was put
	hold controlledHold
	stop chan struct{} // ends watchControlled
}

// ControlledSpot is where the capsule was dragged to: its middle, which tells the screen, and how far
// it is across and down the room it has there (0–1), so that it keeps to an edge or the middle
// whatever its width and the screen's size.
type ControlledSpot struct {
	X  int     `json:"x"`
	Y  int     `json:"y"`
	FX float64 `json:"fx"`
	FY float64 `json:"fy"`
}

// controlledHold tells when the capsule takes the mouse: while this computer's own mouse is on it, or
// drags it.
type controlledHold struct {
	cursor  mygo.Point
	seen    bool      // cursor is known
	local   bool      // this computer's own mouse moved last
	on      bool      // the capsule takes the mouse
	overAt  time.Time // when the mouse was last on it
	bounds  mygo.Rectangle
	movedAt time.Time
	moved   bool // dragged, and not kept yet
}

// step is told where the mouse and the capsule are, and when a device last used the mouse. It reports
// whether the capsule was dragged and let go.
func (h *controlledHold) step(now time.Time, cursor mygo.Point, bounds mygo.Rectangle, remote time.Time) (dropped bool) {
	switch {
	case now.Sub(remote) < controlledQuiet:
		h.local = false
	case h.seen && cursor != h.cursor:
		h.local = true
	}
	h.cursor, h.seen = cursor, true
	if h.on && (bounds.X != h.bounds.X || bounds.Y != h.bounds.Y) {
		h.moved, h.movedAt = true, now
	}
	h.bounds = bounds
	over := cursor.X >= bounds.X && cursor.X < bounds.X+bounds.Width && cursor.Y >= bounds.Y && cursor.Y < bounds.Y+bounds.Height
	if over && h.local {
		h.overAt = now
	}
	dropped = h.moved && (now.Sub(h.movedAt) >= controlledRest || !h.local)
	h.moved = h.moved && !dropped
	// In a quick drag the mouse is ahead of the capsule, from before it first moves.
	h.on = h.local && (h.moved || now.Sub(h.overAt) < controlledRest)
	return dropped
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
	default:
		if text != was {
			a.controlled.win.Invalidate()
		}
		a.putControlled() // the screens may have changed
	}
}

// openControlled opens it as wide as its text probably is; viewControlled measures it. The window is
// the capsule itself, not a clear one around it: Windows may paint those white.
func (a *App) openControlled() {
	a.controlled.w = controlledGuess(a.controlled.text)
	at := a.controlledBounds()
	w := mygo.NewWindow(mygo.WindowOptions{
		Title: "AnyRemote", Width: at.Width, Height: at.Height, X: at.X, Y: at.Y,
		Hidden: true, Panel: true, Frameless: true, CornerRadius: 12, BackgroundColor: "#1c1c1f",
		DisableResize: true, IgnoreMouseEvents: true,
		Content: ui.View(a.viewControlled),
	})
	w.SetContentProtection(true) // on a Mac the picture leaves out all of the app's windows anyway
	a.controlled.win, a.controlled.at = w, at
	a.controlled.hold, a.controlled.stop = controlledHold{}, make(chan struct{})
	w.ShowInactive()
	go a.watchControlled(a.controlled.stop)
}

// watchControlled lets this computer's own mouse drag the capsule, until stop is closed.
func (a *App) watchControlled(stop chan struct{}) {
	tick := time.NewTicker(controlledTick)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
			mygo.RunOnMain(func() {
				if a.controlled.stop == stop {
					a.followControlled()
				}
			})
		}
	}
}

func (a *App) followControlled() {
	win, h := a.controlled.win, &a.controlled.hold
	if win == nil || a.localHost == nil {
		return
	}
	was := h.on
	dropped := h.step(time.Now(), mygo.Screen.CursorScreenPoint(), win.Bounds(), a.localHost.PointerInputAt())
	if h.on != was {
		win.SetIgnoreMouseEvents(!h.on)
	}
	if dropped {
		b := h.bounds
		area := controlledArea(mygo.Screen.Displays(), b.X+b.Width/2, b.Y+b.Height/2)
		a.settings.ControlledAt = controlledSpot(area, b)
		a.saveSettings()
		a.controlled.at = b
		a.putControlled()
	}
}

// controlledBounds is where the capsule goes.
func (a *App) controlledBounds() mygo.Rectangle {
	x, y := 0, 0
	displays, spot := mygo.Screen.Displays(), a.settings.ControlledAt
	if spot != nil {
		x, y = spot.X, spot.Y
	}
	return controlledPlace(controlledArea(displays, x, y), a.controlled.w, spot)
}

// putControlled moves the capsule to its place, unless it is being dragged.
func (a *App) putControlled() {
	if a.controlled.win == nil || a.controlled.hold.moved {
		return
	}
	if at := a.controlledBounds(); at != a.controlled.at {
		a.controlled.at = at
		a.controlled.win.SetBounds(at)
		a.controlled.hold.bounds = at
	}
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

// fitControlled makes the window w wide, still in its place.
func (a *App) fitControlled(w int) {
	if a.controlled.win == nil || a.controlled.w == w {
		return
	}
	a.controlled.w = w
	a.putControlled()
}

func (a *App) closeControlled() {
	if w := a.controlled.win; w != nil {
		a.controlled.win = nil
		close(a.controlled.stop)
		a.controlled.stop = nil
		w.Close()
	}
}

// controlledArea is the work area of the screen that x, y is on, or of the primary one when that
// screen is gone.
func controlledArea(displays []mygo.Display, x, y int) mygo.Rectangle {
	var area mygo.Rectangle
	for i, d := range displays {
		if b := d.Bounds; x >= b.X && x < b.X+b.Width && y >= b.Y && y < b.Y+b.Height {
			return d.WorkArea
		}
		if i == 0 || d.Primary {
			area = d.WorkArea
		}
	}
	return area
}

// controlledPlace is where a capsule w wide goes in a screen's work area: where it was dragged to, or
// the lower right corner.
func controlledPlace(area mygo.Rectangle, w int, spot *ControlledSpot) mygo.Rectangle {
	fx, fy := 1.0, 1.0
	if spot != nil {
		fx, fy = min(1, max(0, spot.FX)), min(1, max(0, spot.FY))
	}
	along := func(from, size, own int, f float64) int {
		return from + controlledMargin + int(math.Round(f*float64(max(0, size-own-2*controlledMargin))))
	}
	return mygo.Rectangle{X: along(area.X, area.Width, w, fx), Y: along(area.Y, area.Height, controlledH, fy), Width: w, Height: controlledH}
}

// controlledSpot is the spot of a capsule let go at b.
func controlledSpot(area, b mygo.Rectangle) *ControlledSpot {
	part := func(at, from, size, own int) float64 {
		room := size - own - 2*controlledMargin
		if room <= 0 {
			return 0
		}
		return min(1, max(0, float64(at-from-controlledMargin)/float64(room)))
	}
	return &ControlledSpot{X: b.X + b.Width/2, Y: b.Y + b.Height/2,
		FX: part(b.X, area.X, area.Width, b.Width), FY: part(b.Y, area.Y, area.Height, b.Height)}
}

func (a *App) viewControlled(c *ui.Context) {
	ink := controlledInk
	ink.Text = a.controlled.text
	tw, _ := c.MeasureText(0, ink)
	if w := int(math.Ceil(float64(tw))) + 1 + 2*controlledPad + controlledDot + controlledGap; w != a.controlled.w {
		a.runUI(func() { a.fitControlled(w) })
	}
	ui.Row(c).Fill().Padding(0, controlledPad).Gap(controlledGap).AlignItems(ui.Center).Background(ui.RGB(28, 28, 31)).DragWindow().Cursor(ui.CursorGrab).Children(func() {
		ui.Box(c).Size(controlledDot, controlledDot).Radius(controlledDot / 2.0).Background(ui.RGB(52, 199, 89)).Shrink(0)
		ui.Text(c, a.controlled.text).FontSize(12.5).FontWeight(500).TextColor(ui.RGB(255, 255, 255)).SingleLine()
	})
}

func (a *App) controlledRow(c *ui.Context) {
	macSettingRow(c, tr("被控制时在屏幕上提醒"), tr("显示是哪台设备，用鼠标可以拖到别处；对方的画面里没有"), func() {
		on := !a.settings.ControlledNoticeOff
		if macSwitch(c.Key("gen-controlled"), &on).Label(tr("被控制时在屏幕上提醒")).Changed() {
			a.settings.ControlledNoticeOff = !on
			a.saveSettings()
			a.syncControlled()
		}
	})
}
