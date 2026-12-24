package uiapp

import (
	"image"
	"slices"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/protocol"
)

// MARK: - The tabs over a picture
//
// A viewer, and the main window while it shows a picture, show one at a time and keep others of the
// same computer in tabs: its whole desktop, another of its screens, or a window. All share the one connection; the tab chosen is the
// one streamed.

// viewerTabsMax is how many tabs still fit the narrowest bar.
const viewerTabsMax = 8

// syncViewerTabs keeps the open tab on what is shown: the first picture, a window found again under
// a new ID after a reconnect, or another chosen from a menu.
func (a *App) syncViewerTabs() {
	win := *a.activeWindow
	if a.streamBitmap != nil {
		delete(a.viewerStills, win.WindowID) // the picture itself is here
	}
	if i := a.viewerTabOf(win.WindowID); i >= 0 {
		a.viewerTab = i
		return
	}
	if len(a.viewerTabs) == 0 {
		a.viewerTabs, a.viewerTab = []protocol.WindowInfo{win}, 0
		return
	}
	a.viewerTabs[a.viewerTab] = win
}

// viewerTabOf is the place of the tab showing id, or -1.
func (a *App) viewerTabOf(id uint32) int {
	return slices.IndexFunc(a.viewerTabs, func(w protocol.WindowInfo) bool { return w.WindowID == id })
}

// showViewerTab opens win in the viewer: in its own tab, a new one at the end if it has none.
func (a *App) showViewerTab(win protocol.WindowInfo) {
	if a.conn == nil || a.activeWindow == nil || win.WindowID == a.activeWindow.WindowID {
		return
	}
	i := a.viewerTabOf(win.WindowID)
	if i < 0 {
		if len(a.viewerTabs) >= viewerTabsMax {
			return
		}
		a.viewerTabs = append(a.viewerTabs, win)
		i = len(a.viewerTabs) - 1
	}
	a.releaseDesktopInput() // what is held belongs to the picture left
	a.keepViewerStill()
	a.viewerTab = i
	a.lastFPS = 0
	a.openWindowStreamWithMode(win, ConvertColumnSlice)
	a.viewerTitled(win)
}

// chooseViewerTab opens the tab at i; one whose window is closed on the computer goes instead.
func (a *App) chooseViewerTab(i int) {
	win, ok := a.viewerSource(a.viewerTabs[i])
	if !ok && i != a.viewerTab {
		a.dropViewerTab(i)
		a.pendingToast = tr("这个窗口已经在电脑上关闭了")
		return
	}
	a.showViewerTab(win)
}

// closeViewerTab takes the tab at i away; the open one gives its place to the next, or the one
// before. The last one stays: closing the window ends it.
func (a *App) closeViewerTab(i int) {
	if len(a.viewerTabs) < 2 || a.conn == nil {
		return
	}
	if i == a.viewerTab {
		next := i + 1
		if next == len(a.viewerTabs) {
			next = i - 1
		}
		a.showViewerTab(a.viewerTabs[next])
	}
	a.dropViewerTab(i)
}

// dropViewerTab takes a tab that isn't the open one off the list.
func (a *App) dropViewerTab(i int) {
	delete(a.viewerStills, a.viewerTabs[i].WindowID)
	a.viewerTabs = slices.Delete(a.viewerTabs, i, i+1)
	if i < a.viewerTab {
		a.viewerTab--
	}
}

// keepViewerStill keeps the picture shown for when its tab is chosen again: it stands there until
// the first new one comes, which takes a second or so.
func (a *App) keepViewerStill() {
	if a.streamBitmap == nil || a.streamFrame == nil {
		return
	}
	var still *ui.Bitmap
	switch f := copyFrame(a.streamFrame).(type) {
	case *ui.YUVImage:
		still = ui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 2, 2)))
		still.UpdateYUV(f)
	case image.Image:
		still = ui.NewBitmap(f)
	default:
		return
	}
	if a.viewerStills == nil {
		a.viewerStills = map[uint32]*ui.Bitmap{}
	}
	a.viewerStills[a.activeWindow.WindowID] = still
}

// copyFrame is a decoded picture in buffers of its own: the video decoder writes the next pictures
// into those it gave.
func copyFrame(frame any) any {
	switch f := frame.(type) {
	case *image.RGBA:
		cp := *f
		cp.Pix = slices.Clone(f.Pix)
		return &cp
	case *ui.YUVImage:
		cp := *f
		for i := range cp.Planes {
			cp.Planes[i] = slices.Clone(f.Planes[i])
		}
		return &cp
	}
	return frame // a JPEG's: decoded anew each time
}

// viewerSource is win as the computer has it now; false when it has it no more.
func (a *App) viewerSource(win protocol.WindowInfo) (protocol.WindowInfo, bool) {
	if protocol.IsDisplayStream(win.WindowID) {
		return win, slices.ContainsFunc(a.snapshot.Displays, func(d protocol.DisplayInfo) bool { return d.DisplayID == win.WindowID })
	}
	for _, app := range a.snapshot.Apps {
		for _, w := range app.Windows {
			if w.WindowID == win.WindowID {
				if w.AppPath == "" {
					w.AppPath = app.AppPath
				}
				return w, true
			}
		}
	}
	return win, false
}

// viewerTabName is a tab's text: the screen, or the app and its window.
func (a *App) viewerTabName(win protocol.WindowInfo) string {
	if protocol.IsDisplayStream(win.WindowID) {
		if len(a.snapshot.Displays) > 1 && win.Title != "" {
			return win.Title
		}
		return win.AppName
	}
	if win.Title != "" && win.Title != win.AppName {
		return win.AppName + " — " + win.Title
	}
	return win.AppName
}

// renderViewerTabs is the tabs and the + that adds one, in room points of the viewer's bar. Several
// share it evenly, as a browser's do: short of room they lose their names, then their ×, which a
// right click has too. Where the rest of the bar takes more than counted on (its text is wider in
// some fonts), they give way, not the buttons after them.
func (a *App) renderViewerTabs(c *ui.Context, room float32) {
	t := c.Theme()
	n := len(a.viewerTabs)
	tabW := max(34, min(190, room/float32(max(n, 1))-4))
	named, closes := n == 1 || tabW >= 92, n > 1 && tabW >= 58
	pad := float32(9)
	if !named && !closes {
		pad = 2 // the icon alone, centered in what is left
	}
	choose, remove := -1, -1
	ui.Row(c.Key("vt-tabs")).Role(ui.RoleTabList).Label(tr("标签页")).Shrink(1).MinWidth(0).Gap(4).AlignItems(ui.Center).Children(func() {
		for i, win := range a.viewerTabs {
			if now, ok := a.viewerSource(win); ok {
				win = now // its title moves on
			}
			name, on := a.viewerTabName(win), i == a.viewerTab
			tab := ui.Row(c.Key(win.WindowID)).Height(26).Shrink(1).MinWidth(0).Radius(7).AlignItems(ui.Center).Clip()
			if n > 1 {
				tab.Width(tabW)
			} else {
				tab.MaxWidth(max(60, min(320, room)))
			}
			if on {
				tab.Background(t.Text.Alpha(0.12))
			} else if tab.Hovered() {
				tab.Background(t.Text.Alpha(0.06))
			}
			tab.Children(func() {
				b := ui.ButtonBase(c.Key("tab")).Height(26).Padding(0, pad).Gap(6).Grow(1).Shrink(1).MinWidth(0).AlignItems(ui.Center).
					Role(ui.RoleTab).AccessSelected(on).Label(name).Tooltip(name).FocusRing(false)
				if pad < 9 {
					b.Justify(ui.Center)
				}
				b.Children(func() {
					if app, ok := a.appOf(win); ok {
						a.renderAppIcon(c, app, 16)
					} else {
						sf(c, "display", svgDisplay, 12.5).Color(t.Text.Alpha(0.8))
					}
					if !named {
						return
					}
					col, weight := t.TextMuted, 400
					if on {
						col, weight = t.Text, 600
					}
					ui.Text(c, name).FontSize(12.5).FontWeight(weight).TextColor(col).SingleLine().Shrink(1).MinWidth(0)
				})
				if b.Clicked() {
					choose = i
				}
				if n > 1 {
					b.ContextMenu(func(m *ui.Menu) {
						if m.Item(tr("关闭标签页")).Chosen() {
							a.closeViewerTab(i)
						}
					})
				}
				if closes {
					x := ui.ButtonBase(c.Key("close")).Size(18, 18).Radius(5).Margin(0, 5, 0, 0).Center().Shrink(0).
						Label(tr("关闭标签页") + " " + name).Tooltip(tr("关闭标签页")).FocusRing(false)
					if x.Hovered() {
						x.Background(t.Text.Alpha(0.12))
					}
					x.Children(func() { sf(c, "xmark", svgClose, 8.5).Color(t.TextMuted) })
					if x.Clicked() {
						remove = i
					}
				}
			})
		}
	})
	add := ui.ButtonBase(c.Key("vt-add")).Size(24, 24).Radius(6).Center().Shrink(0).Label(tr("新标签页")).
		Tooltip(tr("新标签页")).Disabled(len(a.viewerTabs) >= viewerTabsMax).FocusRing(false)
	if add.Hovered() {
		add.Background(t.Text.Alpha(0.07))
	}
	add.Children(func() { sf(c, "plus", svgPlus, 12).Color(t.Text.Alpha(0.8)) })
	add.Menu(a.buildViewerAddMenu)
	switch { // once the tabs are drawn: these change them
	case remove >= 0:
		a.closeViewerTab(remove)
	case choose >= 0 && choose != a.viewerTab:
		a.chooseViewerTab(choose)
	}
}

// buildViewerAddMenu lists what a new tab can show: the computer's screens, then its windows. One
// that has a tab already is checked, and goes to it.
func (a *App) buildViewerAddMenu(m *ui.Menu) {
	item := func(m *ui.Menu, win protocol.WindowInfo) {
		if m.Item(a.viewerTabName(win)).Checked(a.viewerTabOf(win.WindowID) >= 0).Chosen() {
			a.showViewerTab(win)
		}
	}
	for _, d := range a.snapshot.Displays {
		item(m, displayWindow(d))
	}
	hc := homeComputer{main: true, snap: a.snapshot}
	home := homeWindows(hc, "", a.onHome)
	rest := homeWindows(hc, "", func(app protocol.AppEntry) bool { return !a.onHome(app) })
	if len(a.snapshot.Displays) > 0 && len(home)+len(rest) > 0 {
		m.Separator()
	}
	add := func(m *ui.Menu, items []appWinItem) {
		for _, it := range items {
			if win, ok := a.viewerSource(*it.win); ok {
				item(m, win)
			}
		}
	}
	add(m, home)
	if len(home) == 0 {
		add(m, rest)
	} else if len(rest) > 0 {
		m.Submenu(tr("其他窗口"), func(sub *ui.Menu) { add(sub, rest) })
	}
	if len(a.snapshot.Displays)+len(home)+len(rest) == 0 {
		m.Item(tr("没有打开的窗口")).Disabled(true)
	}
}
