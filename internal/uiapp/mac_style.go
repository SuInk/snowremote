package uiapp

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// macStyle is on while the app draws its desktop layout. The shared controls (pillButton, groupedCard,
// sectionHeader, device rows) then take macOS proportions: 13pt text, 24pt push buttons with a 6pt
// radius, hairline-bordered groups and compact rows, as in System Settings. On a phone they keep their
// touch sizes.
var macStyle bool

// macAccent is the system blue macOS uses for a default button.
func macAccent(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.RGB(10, 132, 255)
	}
	return ui.RGB(0, 122, 255)
}

// macBlue fills the one button to press; white text on it reads in both themes.
var macBlue = ui.Hex("#0A6FE0")

// macButton is a push button: the primary one is blue, the others a soft gray fill. Both deepen under
// the pointer and give a little as they are pressed.
func macButton(c *ui.Context, label string, primary bool) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c).Height(28).Padding(0, 14).Radius(8).Center().Shrink(0).Label(label).FocusRing(false)
	fg, bg, weight := t.Text, macButtonFill(t, b.Hovered()), 400
	if primary {
		fg, bg, weight = ui.RGB(255, 255, 255), macBlue, 500
		if b.Hovered() {
			bg = ui.Hex("#0862C7")
		}
	}
	b.Background(b.AnimateColor("bg", bg, ui.Animation{Duration: 120 * time.Millisecond}))
	pose := ui.Pose{}
	if b.Pressed() {
		pose.Scale = 0.96
	}
	b.AnimatePose(pose, ui.Snappy)
	b.Children(func() {
		ui.Text(c, label).FontSize(13).FontWeight(weight).TextColor(fg).SingleLine()
	})
	return b
}

// macButtonFill is the gray of a button or a drop-down on a card.
func macButtonFill(t *ui.Theme, hovered bool) ui.Color {
	switch {
	case t.Dark && hovered:
		return ui.RGBA(255, 255, 255, 0.18)
	case t.Dark:
		return ui.RGBA(255, 255, 255, 0.12)
	case hovered:
		return ui.RGBA(0, 0, 0, 0.10)
	}
	return ui.RGBA(0, 0, 0, 0.06)
}

// macHairline is the border of grouped boxes and bezels.
func macHairline(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.RGBA(255, 255, 255, 0.10)
	}
	return ui.RGBA(0, 0, 0, 0.10)
}

// macGroupFill is the fill of a group of rows, a step lighter than the page in both themes: white on
// gray, and gray on near black.
func macGroupFill(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.RGBA(255, 255, 255, 0.06)
	}
	return ui.RGB(255, 255, 255)
}

// macCardEdge outlines a white card on the light page; the dark one needs none.
func macCardEdge(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.Transparent
	}
	return ui.RGBA(0, 0, 0, 0.07)
}

// macField styles a text input as a macOS text field.
func macField(c *ui.Context, in ui.Element) ui.Element {
	t := c.Theme()
	bg := ui.RGB(255, 255, 255)
	if t.Dark {
		bg = ui.RGBA(255, 255, 255, 0.06)
	}
	return in.Height(26).Radius(6).Background(bg).Border(0.5, macHairline(t)).FontSize(13)
}

// macDivider separates rows inside a group.
func macDivider(c *ui.Context) {
	ui.Box(c).FillWidth().Height(0.5).Margin(0, 12).Background(macHairline(c.Theme()))
}

// macSwitch is ui.Switch in green when on, as macOS's own: the app's accent is near white in the
// dark, where a white knob on it can't be told from off.
func macSwitch(c *ui.Context, on *bool) ui.Element {
	sw := ui.Switch(c, on)
	if *on {
		if c.Theme().Dark {
			sw.Background(ui.RGB(48, 209, 88))
		} else {
			sw.Background(ui.RGB(52, 199, 89))
		}
	}
	return sw
}
