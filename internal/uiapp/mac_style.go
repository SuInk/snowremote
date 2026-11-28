package uiapp

import (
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
	b := ui.ButtonBase(c).Height(24).Padding(0, 12).Radius(6).Center().Shrink(0).Label(label)
	fg := t.Text
	if primary {
		fg = ui.RGB(255, 255, 255)
		bg := macAccent(t)
		if b.Pressed() {
			bg = bg.Mix(ui.RGB(0, 0, 0), 0.12)
		}
		b.Background(bg).Shadow(0, 0.5, 1, 0, ui.RGBA(0, 0, 0, 0.18))
	} else {
		bg := ui.RGB(255, 255, 255)
		if t.Dark {
			bg = ui.RGBA(255, 255, 255, 0.14)
		}
		if b.Pressed() {
			bg = t.SurfacePressed
		}
		b.Background(bg).Border(0.5, macHairline(t)).Shadow(0, 0.5, 1, 0, ui.RGBA(0, 0, 0, 0.10))
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(13).FontWeight(500).TextColor(fg).SingleLine()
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
