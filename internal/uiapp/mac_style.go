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

// macButton is a macOS push button: the default (primary) one is blue, the others are a light bezel.
func macButton(c *ui.Context, label string, primary bool) ui.Element {
	t := c.Theme()
	// A soft capsule, as in Apple's newer apps: a fill that deepens under the pointer and gives a
	// little as it is pressed, rather than a bordered white box.
	b := ui.ButtonBase(c).Height(28).Padding(0, 14).Radius(999).Center().Shrink(0).Label(label).FocusRing(false)
	// Neutral, like the rest of the window: the default button is solid ink (white on dark, black on
	// light), the others an outline that fills in under the pointer. No saturated color to clash.
	fg := t.Text
	var bg ui.Color
	weight := 400
	if primary {
		weight = 500
		if t.Dark {
			bg, fg = ui.RGB(242, 242, 244), ui.RGB(29, 29, 31)
			if b.Hovered() {
				bg = ui.RGB(255, 255, 255)
			}
		} else {
			bg, fg = ui.RGB(29, 29, 31), ui.RGB(255, 255, 255)
			if b.Hovered() {
				bg = ui.RGB(58, 58, 62)
			}
		}
	} else {
		bg = t.Text.Alpha(0)
		if b.Hovered() {
			bg = t.Text.Alpha(0.07)
		}
		b.Border(0.5, t.Text.Alpha(0.18))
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

// macHairline is the border of grouped boxes and bezels.
func macHairline(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.RGBA(255, 255, 255, 0.10)
	}
	return ui.RGBA(0, 0, 0, 0.10)
}

// macGroupFill is the fill of a System Settings group.
func macGroupFill(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.RGBA(255, 255, 255, 0.045)
	}
	return ui.RGBA(0, 0, 0, 0.028)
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

// macKV is a System Settings row: label on the left, value or controls on the right.
func macKV(c *ui.Context, label string, trailing func()) {
	ui.Row(c).FillWidth().MinHeight(40).Padding(6, 12).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Text(c, label).FontSize(13).Grow(1).MinWidth(0).SingleLine()
		trailing()
	})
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
