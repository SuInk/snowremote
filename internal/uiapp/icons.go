package uiapp

import (
	"strings"

	"github.com/egoist/mygo/plugins/sfsymbols"
	"github.com/egoist/mygo/ui"
)

func fallbackSVG(shapes string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.65" stroke-linecap="round" stroke-linejoin="round">` + shapes + `</svg>`))
}

// Clean minimal SVG fallbacks for non-macOS platforms (Windows / Linux) where SF Symbols aren't built-in.
var (
	svgSidebar      = fallbackSVG(`<rect width="18" height="18" x="3" y="3" rx="2"/><path d="M9 3v18"/>`)
	svgSearch       = fallbackSVG(`<circle cx="11" cy="11" r="7"/><path d="m20 20-4-4"/>`)
	svgSort         = fallbackSVG(`<path d="M7 4v16"/><path d="m3 16 4 4 4-4"/><path d="M17 20V4"/><path d="m13 8 4-4 4 4"/>`)
	svgUser         = fallbackSVG(`<circle cx="12" cy="12" r="10"/><circle cx="12" cy="10" r="3"/><path d="M7 20.66V19a2 2 0 0 1 2-2h6a2 2 0 0 1 2 2v1.66"/>`)
	svgLaptop       = fallbackSVG(`<path d="M20 16V7a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v9m16 0H4m16 0 1.28 2.55a1 1 0 0 1-.9 1.45H3.62a1 1 0 0 1-.9-1.45L4 16"/>`)
	svgServer       = fallbackSVG(`<rect width="20" height="8" x="2" y="2" rx="2"/><rect width="20" height="8" x="2" y="14" rx="2"/><path d="M6 6h.01"/><path d="M6 18h.01"/>`)
	svgWindow       = fallbackSVG(`<rect width="18" height="14" x="3" y="5" rx="2"/><path d="M3 9h18"/>`)
	svgTerminal     = fallbackSVG(`<polyline points="4 17 10 11 4 5"/><line x1="12" x2="20" y1="19" y2="19"/>`)
	svgGear         = fallbackSVG(`<circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 0 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 0 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 0 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 0 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 0 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"/>`)
	svgRefresh      = fallbackSVG(`<path d="M3 12a9 9 0 0 1 9-9 9.75 9.75 0 0 1 6.74 2.74L21 8"/><path d="M21 3v5h-5"/><path d="M21 12a9 9 0 0 1-9 9 9.75 9.75 0 0 1-6.74-2.74L3 16"/><path d="M8 16H3v5"/>`)
	svgPlus         = fallbackSVG(`<path d="M5 12h14"/><path d="M12 5v14"/>`)
	svgBack         = fallbackSVG(`<path d="m15 18-6-6 6-6"/>`)
	svgFit          = fallbackSVG(`<polyline points="15 3 21 3 21 9"/><polyline points="9 21 3 21 3 15"/><line x1="21" x2="14" y1="3" y2="10"/><line x1="3" x2="10" y1="21" y2="14"/>`)
	svgKeyboard     = fallbackSVG(`<rect width="20" height="16" x="2" y="4" rx="2"/><path d="M6 8h.01"/><path d="M10 8h.01"/><path d="M14 8h.01"/><path d="M18 8h.01"/><path d="M8 12h.01"/><path d="M12 12h.01"/><path d="M16 12h.01"/><path d="M7 16h10"/>`)
	svgShield       = fallbackSVG(`<path d="M20 13c0 5-3.5 7.5-7.66 8.95a1 1 0 0 1-.67-.01C7.5 20.5 4 18 4 13V6a1 1 0 0 1 1-1c2 0 4.5-1.2 6.24-2.72a1.17 1.17 0 0 1 1.52 0C14.51 3.81 17 5 19 5a1 1 0 0 1 1 1z"/>`)
	svgMegaphone    = fallbackSVG(`<path d="m3 11 18-5v12L3 14v-3z"/><path d="M11.6 16.8a3 3 0 1 1-5.8-1.6"/>`)
	svgClose        = fallbackSVG(`<path d="M18 6 6 18"/><path d="m6 6 12 12"/>`)
	svgDisplay      = fallbackSVG(`<rect width="20" height="14" x="2" y="3" rx="2"/><line x1="8" x2="16" y1="21" y2="21"/><line x1="12" x2="12" y1="17" y2="21"/>`)
	svgCursor       = fallbackSVG(`<path d="m4 4 7.07 17 2.51-7.39L21 11.07z"/>`)
	svgGauge        = fallbackSVG(`<path d="M12 14l4-4"/><path d="M3.34 19a10 10 0 1 1 17.32 0"/>`)
	svgBolt         = fallbackSVG(`<polygon points="13 2 3 14 12 14 11 22 21 10 12 10 13 2"/>`)
	svgGlobe        = fallbackSVG(`<circle cx="12" cy="12" r="10"/><path d="M12 2a14.500 14.500 0 0 0 0 20 14.500 14.500 0 0 0 0-20"/><path d="M2 12h20"/>`)
	svgNetwork      = fallbackSVG(`<path d="M5 12.55a11 11 0 0 1 14.08 0"/><path d="M1.42 9a16 16 0 0 1 21.16 0"/><path d="M8.53 16.11a6 6 0 0 1 6.95 0"/><line x1="12" x2="12.01" y1="20" y2="20"/>`)
	svgGrid         = fallbackSVG(`<rect width="7" height="7" x="3" y="3" rx="1"/><rect width="7" height="7" x="14" y="3" rx="1"/><rect width="7" height="7" x="14" y="14" rx="1"/><rect width="7" height="7" x="3" y="14" rx="1"/>`)
	svgList         = fallbackSVG(`<line x1="8" x2="21" y1="6" y2="6"/><line x1="8" x2="21" y1="12" y2="12"/><line x1="8" x2="21" y1="18" y2="18"/><line x1="3" x2="3.01" y1="6" y2="6"/><line x1="3" x2="3.01" y1="12" y2="12"/><line x1="3" x2="3.01" y1="18" y2="18"/>`)
	svgCopy         = fallbackSVG(`<rect width="14" height="14" x="8" y="8" rx="2"/><path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2"/>`)
	svgEye          = fallbackSVG(`<path d="M2 12s3-7 10-7 10 7 10 7-3 7-10 7-10-7-10-7Z"/><circle cx="12" cy="12" r="3"/>`)
	svgEyeSlash     = fallbackSVG(`<path d="M9.88 9.88a3 3 0 1 0 4.24 4.24"/><path d="M10.73 5.08A10.43 10.43 0 0 1 12 5c7 0 10 7 10 7a13.16 13.16 0 0 1-1.67 2.68"/><path d="M6.61 6.61A13.526 13.526 0 0 0 2 12s3 7 10 7a9.74 9.74 0 0 0 5.39-1.61"/><line x1="2" x2="22" y1="2" y2="22"/>`)
	svgArrowRight   = fallbackSVG(`<path d="M5 12h14"/><path d="m12 5 7 7-7 7"/>`)
	svgMore         = fallbackSVG(`<circle cx="12" cy="12" r="1"/><circle cx="19" cy="12" r="1"/><circle cx="5" cy="12" r="1"/>`)
	svgShare        = fallbackSVG(`<circle cx="18" cy="5" r="3"/><circle cx="6" cy="12" r="3"/><circle cx="18" cy="19" r="3"/><line x1="8.59" x2="15.42" y1="13.51" y2="17.49"/><line x1="15.41" x2="8.59" y1="6.51" y2="10.49"/>`)
	svgChevronDown  = fallbackSVG(`<path d="m6 9 6 6 6-6"/>`)
	svgCheck        = fallbackSVG(`<path d="M20 6 9 17l-5-5"/>`)
	svgChevronUp    = fallbackSVG(`<path d="m18 15-6-6-6 6"/>`)
	svgChevronRight = fallbackSVG(`<path d="m9 18 6-6-6-6"/>`)
	svgChevronLeft  = fallbackSVG(`<path d="m15 18-6-6 6-6"/>`)
	svgInfo         = fallbackSVG(`<circle cx="12" cy="12" r="10"/><path d="M12 16v-4"/><path d="M12 8h.01"/>`)
	svgChat         = fallbackSVG(`<path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z"/>`)
	svgArrows       = fallbackSVG(`<path d="M3 7h14"/><path d="m14 4 3 3-3 3"/><path d="M21 17H7"/><path d="m10 14-3 3 3 3"/>`)
	svgPaperclip    = fallbackSVG(`<path d="m21.44 11.05-9.19 9.19a6 6 0 0 1-8.49-8.49l8.57-8.57A4 4 0 1 1 18 8.84l-8.59 8.57a2 2 0 0 1-2.83-2.83l8.49-8.48"/>`)
	svgClipboard    = fallbackSVG(`<rect width="8" height="4" x="8" y="2" rx="1"/><path d="M16 4h2a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2h2"/>`)
	svgUpload       = fallbackSVG(`<path d="M12 15V3"/><path d="m7 8 5-5 5 5"/><path d="M20 15v4a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2v-4"/>`)
	svgFolder       = fallbackSVG(`<path d="M20 20a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z"/>`)
	svgFile         = fallbackSVG(`<path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M14 2v5h6"/>`)
	svgDownload     = fallbackSVG(`<path d="M12 3v12"/><path d="m7 10 5 5 5-5"/><path d="M20 15v4a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2v-4"/>`)
	svgPhone        = fallbackSVG(`<rect width="14" height="20" x="5" y="2" rx="2"/><path d="M12 18h.01"/>`)
	svgDevices      = fallbackSVG(`<path d="M18 14V7a2 2 0 0 0-2-2H5a2 2 0 0 0-2 2v8h11"/><path d="M2 15h12"/><rect width="6" height="10" x="16" y="10" rx="1.3"/><path d="M19 17.5h.01"/>`)
	svgSliders      = fallbackSVG(`<line x1="4" x2="20" y1="21" y2="21"/><line x1="4" x2="20" y1="14" y2="14"/><line x1="4" x2="20" y1="7" y2="7"/><circle cx="9" cy="7" r="2"/><circle cx="15" cy="14" r="2"/><circle cx="10" cy="21" r="2"/>`)
	svgLock         = fallbackSVG(`<rect width="18" height="11" x="3" y="11" rx="2" ry="2"/><path d="M7 11V7a5 5 0 0 1 10 0v4"/>`)
	svgUnlock       = fallbackSVG(`<rect width="18" height="11" x="3" y="11" rx="2" ry="2"/><path d="M7 11V7a5 5 0 0 1 9.9-1"/>`)
	svgPower        = fallbackSVG(`<path d="M12 2v10"/><path d="M18.4 6.6a9 9 0 1 1-12.77.04"/>`)
	svgTrash        = fallbackSVG(`<path d="M3 6h18"/><path d="M8 6V4h8v2"/><path d="M19 6l-1 14H6L5 6"/><path d="M10 11v5M14 11v5"/>`)
)

// appleMobileTheme is AnyRemote's quiet palette: neutral grounds, ink as the one accent (solid
// capsule buttons, the selected tab), green only for status. Glass is kept for what floats over content.
func appleMobileTheme(base *ui.Theme) *ui.Theme {
	cp := *base
	cp.Radius = 12
	if cp.Dark {
		cp.Background = ui.Hex("#111114")
		cp.Surface = ui.Hex("#1C1C20")
		cp.SurfaceHover = ui.Hex("#24242A")
		cp.SurfacePressed = ui.Hex("#2C2C33")
		cp.Border = ui.RGBA(255, 255, 255, 0.09)
		cp.Text = ui.Hex("#F2F2F4")
		cp.TextMuted = ui.Hex("#A0A0A8")
		cp.Accent = ui.Hex("#F2F2F4")
		cp.AccentHover = ui.Hex("#FFFFFF")
		cp.AccentPressed = ui.Hex("#D6D6DC")
		cp.AccentText = ui.Hex("#111114")
		cp.InactiveAccent = ui.Hex("#A0A0A8")
		cp.Success = ui.Hex("#7FD69B")
		cp.Warning = ui.Hex("#F2C46B")
		cp.Danger = ui.Hex("#F08A82")
	} else {
		cp.Background = ui.Hex("#F2F2F4")
		cp.Surface = ui.Hex("#FFFFFF")
		cp.SurfaceHover = ui.Hex("#EDEDF0")
		cp.SurfacePressed = ui.Hex("#E2E2E7")
		cp.Border = ui.RGBA(0, 0, 0, 0.08)
		cp.Text = ui.Hex("#111114")
		cp.TextMuted = ui.Hex("#6B6B73")
		cp.Accent = ui.Hex("#111114")
		cp.AccentHover = ui.Hex("#2A2A30")
		cp.AccentPressed = ui.Hex("#000000")
		cp.AccentText = ui.Hex("#FFFFFF")
		cp.InactiveAccent = ui.Hex("#6B6B73")
		cp.Success = ui.Hex("#1F7A45")
		cp.Warning = ui.Hex("#8A5A00")
		cp.Danger = ui.Hex("#B3261E")
	}
	return &cp
}

// secondaryFill returns Apple's understated secondarySystemFill for pills, segmented tracks, and secondary buttons.
func secondaryFill(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.RGBA(120, 124, 138, 0.16)
	}
	return ui.RGBA(118, 118, 128, 0.11)
}

// sf renders a crisp native Apple SF Symbol on macOS with vector SVG fallback elsewhere.
func sf(c *ui.Context, name string, fallback *ui.SVG, size float32) sfsymbols.SymbolElement {
	return sfsymbols.Symbol(c, name).Fallback(fallback).Size(size)
}

// toolbarIconButton renders a standard macOS borderless toolbar icon button (28x28, subtle hover, active tint).
func toolbarIconButton(c *ui.Context, symbol string, fallback *ui.SVG, tip string, active bool) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c).Size(30, 28).Radius(6).Shrink(0).Center().Label(tip).Tooltip(tip)
	if active {
		b.Background(t.Accent.Alpha(0.14)).TextColor(t.Accent)
	} else if b.Hovered() {
		b.Background(t.SurfaceHover).TextColor(t.Text)
	} else {
		b.TextColor(t.TextMuted)
	}
	b.Children(func() {
		sf(c, symbol, fallback, 15)
	})
	return b
}

// toolbarBackButton renders a macOS Finder/Screen Sharing style "< 返回" toolbar button.
func toolbarBackButton(c *ui.Context, label string) bool {
	t := c.Theme()
	b := ui.ButtonBase(c).Height(28).Padding(0, 10, 0, 7).Radius(6).Shrink(0).AlignItems(ui.Center)
	if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	b.Children(func() {
		ui.Row(c).Gap(3).AlignItems(ui.Center).Children(func() {
			sf(c, "chevron.left", svgBack, 13).Color(t.Text)
			ui.Text(c, label).FontSize(13).TextColor(t.Text).SingleLine()
		})
	})
	return b.Clicked()
}

// toolbarBackIcon is the page-level back button: just the chevron, like iOS
// navigation bars. The label stays for accessibility and tests.
func toolbarBackIcon(c *ui.Context) bool {
	t := c.Theme()
	b := ui.ButtonBase(c).Size(34, 30).Radius(6).Shrink(0).Center().Label(tr("返回"))
	if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	b.Children(func() {
		sf(c, "chevron.left", svgBack, 17).Color(t.Text)
	})
	return b.Clicked()
}

// toolbarMenuButton renders a labeled Apple-style toolbar pull-down button with an SF Symbol and chevron.
func toolbarMenuButton(c *ui.Context, symbol string, fallback *ui.SVG, label string, tinted bool, build func(m *ui.Menu)) {
	t := c.Theme()
	b := ui.ButtonBase(c).Height(28).Padding(0, 9).Radius(6).Shrink(0).AlignItems(ui.Center)
	if tinted {
		b.Background(t.Accent.Alpha(0.14))
	} else if b.Hovered() {
		b.Background(t.SurfaceHover)
	} else {
		b.Background(t.Surface).Border(1, t.Border)
	}
	fg := t.Text
	if tinted {
		fg = t.Accent
	}
	b.Children(func() {
		ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
			sf(c, symbol, fallback, 13).Color(fg)
			ui.Text(c, label).FontSize(12).TextColor(fg).SingleLine()
			sf(c, "chevron.down", svgChevronDown, 9.5).Color(t.TextMuted)
		})
	})
	b.Menu(build)
}

// statusDot draws a crisp 7px status indicator circle.
func statusDot(c *ui.Context, col ui.Color) {
	ui.Box(c).Size(7, 7).Radius(3.5).Shrink(0).Background(col)
}

// groupedCard begins an iOS System-Settings-style inset grouped container.
func groupedCard(c *ui.Context, fn func()) {
	t := c.Theme()
	if macStyle {
		ui.Column(c).FillWidth().Radius(12).Clip().Background(macGroupFill(t)).Border(0.5, macCardEdge(t)).Children(fn)
		return
	}
	ui.Column(c).FillWidth().Radius(18).Clip().
		Background(t.Surface).Children(fn)
}

// touchKeyButton renders a clean, understated Apple iPadOS keyboard accessory bar key.
func touchKeyButton(c *ui.Context, label string) bool {
	t := c.Theme()
	b := ui.ButtonBase(c).Padding(5, 11).Radius(6).Shrink(0)
	if b.Hovered() {
		b.Background(t.SurfaceHover).Border(1, t.Border)
	} else {
		b.Background(t.Surface).Border(1, t.Border)
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(12).TextColor(t.Text).SingleLine()
	})
	return b.Clicked()
}

// neutralAppMonogram picks calm, provider-aware squircle tones when a local app icon isn't cached yet.
func neutralAppMonogram(name string) (bg, fg ui.Color, mono string) {
	low := strings.ToLower(strings.TrimSpace(name))
	switch {
	case strings.Contains(low, "antigravity"):
		c := ui.Hex("#0A84FF")
		return c.Alpha(0.15), c, "A"
	case strings.Contains(low, "claude"):
		c := ui.Hex("#D97757")
		return c.Alpha(0.16), c, "C"
	case strings.Contains(low, "codex"):
		c := ui.Hex("#10A37F")
		return c.Alpha(0.16), c, "X"
	}
	r := []rune(strings.TrimSpace(name))
	mono = "A"
	if len(r) >= 1 {
		mono = strings.ToUpper(string(r[:1]))
	}
	return ui.RGBA(120, 124, 136, 0.16), ui.RGB(165, 170, 182), mono
}
