package uiapp

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log"
	"math"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
)

// MARK: - Menu bar icon (macOS), tray icon (Windows, Linux)
//
// The icon says at a glance whether another device is connected to this Mac: the app icon's two
// screens in outline when none is, filled while one is, faint while the Mac can't be controlled. Its
// menu disconnects a device, and turns control of this Mac off and on.

// trayIcon is how the menu bar icon looks.
type trayIcon int

const (
	trayIdle trayIcon = iota
	trayConnected
	trayOff
)

// trayItem is one line of its menu; the zero value is a separator.
type trayItem struct {
	label string
	id    string // the device it is about
	check bool   // a checkbox, checked as on says
	on    bool   //
	click func() // on the UI thread; nil for a line that only informs
}

// trayState is the icon and the menu now.
func (a *App) trayState() (trayIcon, []trayItem) {
	icon, status := trayIdle, tr("其他设备可以连接")
	var items []trayItem
	switch {
	case a.settings.HostOff:
		icon, status = trayOff, macText(tr("其他设备不能控制这台 Mac"), tr("其他设备不能控制这台电脑"))
	case a.localHost == nil && a.localHostErr != "":
		icon, status = trayOff, a.localHostErr
	case a.localHost == nil:
		icon, status = trayOff, tr("正在启动…")
	default:
		srv, seen := a.localHost, map[string]bool{a.localHost.HostID(): true} // the app's own connection to itself is no device
		for _, cl := range srv.ActiveClients() {
			if seen[cl.DeviceID] {
				continue
			}
			seen[cl.DeviceID] = true
			name := cl.DeviceName
			if name == "" {
				name = tr("未命名设备")
			}
			id := cl.DeviceID
			items = append(items, trayItem{label: fmt.Sprintf(tr("断开 %s"), name), id: id, click: func() { srv.DisconnectClient(id) }})
		}
		if len(items) > 0 {
			icon, status = trayConnected, fmt.Sprintf(tr("%d 台设备正在连接"), len(items))
		} else if len(a.hostPermsMissing()) > 0 {
			status = tr("需要授权，其他设备才能看到和操作这台电脑")
		}
	}
	items = append([]trayItem{{label: status}}, items...)
	return icon, append(items,
		trayItem{},
		trayItem{label: macText(tr("允许其他设备控制这台 Mac"), tr("允许其他设备控制这台电脑")), check: true, on: !a.settings.HostOff, click: func() {
			if a.settings.HostOff {
				a.setHostOff(false)
				return
			}
			// Off cuts everyone off: asked first, as by the switch in 设置.
			a.OpenPreferences()
			a.prefsSub = "host"
			a.confirmHostOff()
			a.bringForward()
		}},
		trayItem{},
		trayItem{label: tr("打开 SnowRemote"), click: a.bringForward},
		trayItem{label: tr("偏好设置…"), click: func() {
			a.OpenPreferences()
			a.bringForward()
		}},
	)
}

// bringForward shows the app's window in front of the others.
func (a *App) bringForward() {
	if a.win == nil {
		return // a test
	}
	a.mainWindowShown() // restore the Dock before showing and focusing the window
	if a.win.IsMinimized() {
		a.win.Restore()
	}
	a.win.Show()
	mygo.App.Focus()
	a.win.Focus()
}

// syncTray puts the icon in the menu bar and keeps it current. It is called on the UI thread about
// once a second, and touches the icon only when something changed.
func (a *App) syncTray() {
	if a.viewer || a.trayFailed || !hasTray(runtime.GOOS) || (runtime.GOOS == "linux" && !a.linuxTrayHost) {
		return
	}
	icon, items := a.trayState()
	if a.tray == nil {
		t, err := mygo.NewTray(mygo.TrayOptions{ID: "main", Icon: trayPNG(icon), IconIsTemplate: trayTemplate, ToolTip: "SnowRemote"})
		if err != nil {
			log.Printf("menu bar icon: %v", err)
			a.trayFailed = true
			return
		}
		a.tray, a.trayIcon = t, icon
		a.syncMenuBarDock() // StartHidden can run before the tray is ready
		if runtime.GOOS == "windows" || runtime.GOOS == "linux" {
			t.OnClick(func() { a.runUI(a.bringForward) })
		}
	}
	if icon != a.trayIcon {
		a.trayIcon = icon
		_ = a.tray.SetIcon(trayPNG(icon), trayTemplate)
	}
	if sig := traySignature(items); sig != a.traySig {
		a.traySig = sig
		a.tray.SetMenu(a.trayMenu(items))
	}
}

// traySignature tells whether two menus are the same.
func traySignature(items []trayItem) string {
	var b strings.Builder
	for _, it := range items {
		fmt.Fprintf(&b, "%s\x00%s\x00%v%v\n", it.label, it.id, it.check, it.on)
	}
	return b.String()
}

func (a *App) trayMenu(items []trayItem) *mygo.Menu {
	var out []*mygo.MenuItem
	for _, it := range items {
		if it.label == "" {
			out = append(out, &mygo.MenuItem{Type: mygo.MenuItemSeparator})
			continue
		}
		mi := &mygo.MenuItem{Label: it.label, Disabled: it.click == nil}
		if it.check {
			mi.Type, mi.Checked = mygo.MenuItemCheckbox, it.on
		}
		if click := it.click; click != nil {
			mi.Click = func(*mygo.MenuItem, *mygo.Window) {
				a.runUI(func() {
					click()
					a.traySig = "" // the check mark flipped by itself, whatever came of the click
					a.syncTray()
				})
			}
		}
		out = append(out, mi)
	}
	out = append(out, &mygo.MenuItem{Type: mygo.MenuItemSeparator}, &mygo.MenuItem{Role: mygo.RoleQuit, Label: tr("退出 SnowRemote")})
	return mygo.NewMenu(out)
}

// AppIndicator knows the desktop color preference, not the panel background.
// Keep both a white stroke and a dark rim on Linux, even on theme changes.
const trayTemplate = runtime.GOOS != "linux"

// trayPNG draws the icon, 18 points at two pixels each: a computer's
// screen, and in front of its lower left corner a phone.
func trayPNG(icon trayIcon) []byte {
	const px, sub = 36, 4 // samples a side of each pixel
	// How far (x, y) is outside a rounded rectangle; negative inside.
	dist := func(x, y, x0, y0, x1, y1, r float64) float64 {
		dx := math.Abs(x-(x0+x1)/2) - (x1-x0)/2 + r
		dy := math.Abs(y-(y0+y1)/2) - (y1-y0)/2 + r
		return math.Hypot(max(dx, 0), max(dy, 0)) + min(max(dx, dy), 0) - r
	}
	ink := func(x, y, pad float64) bool {
		screen := dist(x, y, 9, 6, 34, 24, 4)
		phone := dist(x, y, 2, 14, 14, 32, 3.5)
		switch {
		case phone < pad:
			return icon == trayConnected || phone > -2.6-pad
		case phone < 2.4-pad: // a gap around the phone
			return false
		}
		return screen < pad && (icon == trayConnected || screen > -2.6-pad)
	}
	full := 255.0
	if icon == trayOff {
		full = 110
	}
	img := image.NewNRGBA(image.Rect(0, 0, px, px))
	for y := range px {
		for x := range px {
			stroke, total := 0, 0
			for i := range sub * sub {
				sx := float64(x) + (float64(i%sub)+0.5)/sub
				sy := float64(y) + (float64(i/sub)+0.5)/sub
				if ink(sx, sy, 0) {
					stroke++
					total++
				} else if !trayTemplate && ink(sx, sy, 1.6) {
					total++
				}
			}
			var gray uint8
			if !trayTemplate && total > 0 {
				gray = uint8(255 * stroke / total)
			}
			img.SetNRGBA(x, y, color.NRGBA{R: gray, G: gray, B: gray, A: uint8(full * float64(total) / (sub * sub))})
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}
