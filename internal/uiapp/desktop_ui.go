package uiapp

import (
	"fmt"
	"runtime"
	"sort"
	"sync"
	"time"

	"anyremote/internal/protocol"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// MARK: - Desktop shell
//
// On a Mac (or any desktop) window wider than desktopMinWidth the app is laid out as a desktop app:
// a sidebar for navigation on the left and the page in the main area, no floating tab bar.
// Narrower windows fall back to the phone layout, which is also what iPhone and Android get.

const (
	desktopMinWidth = 720
	sidebarWidth    = 240
)

// desktopLayout reports whether a window this wide gets the sidebar layout.
func (a *App) desktopLayout(winW float32) bool {
	if a.simulateMobile || runtime.GOOS == "ios" || runtime.GOOS == "android" {
		return false
	}
	return winW >= desktopMinWidth
}

// mainWidth is the width the current page gets: the window less the sidebar on desktop.
func (a *App) mainWidth(c *ui.Context) float32 {
	w, _ := c.Size()
	if a.desktop && !a.sideHidden {
		return w - sidebarWidth
	}
	return w
}

// desktopMainTheme is the main area's palette: a lighter canvas than the sidebar, with cards and
// controls as soft fills on it rather than white boxes on gray.
func desktopMainTheme(t *ui.Theme) *ui.Theme {
	m := *t
	if t.Dark {
		m.Background = ui.Hex("#141416")
		m.Surface = ui.RGBA(255, 255, 255, 0.045)
		m.SurfaceHover = ui.RGBA(255, 255, 255, 0.06)
		m.SurfacePressed = ui.RGBA(255, 255, 255, 0.1)
		m.Border = ui.RGBA(255, 255, 255, 0.07)
		m.Text = ui.Hex("#f5f5f7")
		m.TextMuted = ui.RGBA(235, 235, 245, 0.56)
	} else {
		m.Background = ui.Hex("#FFFFFF")
		m.Surface = ui.RGBA(0, 0, 0, 0.03)
		m.SurfaceHover = ui.RGBA(0, 0, 0, 0.04)
		m.SurfacePressed = ui.RGBA(0, 0, 0, 0.08)
		m.Border = ui.RGBA(0, 0, 0, 0.07)
		m.Text = ui.Hex("#1d1d1f")
		m.TextMuted = ui.RGBA(60, 60, 67, 0.62)
	}
	return &m
}

// sidebarBg is the sidebar's tint: a step darker than the main area, as in agent apps.
func sidebarBg(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.Hex("#141417")
	}
	return ui.Hex("#F3F3F5")
}

func (a *App) renderDesktopShell(c *ui.Context, winW, winH, rightInset, bottomSafe float32) {
	t := c.Theme()
	side := sidebarBg(t)
	if c.Vibrancy() {
		side = ui.Transparent // the window's frosted material shows through
	}
	ui.Row(c).Grow(1).Basis(0).FillWidth().Background(side).Children(func() {
		if !a.sideHidden {
			a.renderDesktopSidebar(c)
		}
		mt := desktopMainTheme(t)
		ui.Themed(c, mt).Grow(1).Basis(0).MinWidth(0).FillHeight().Background(mt.Background).Children(func() {
			a.renderMacTopBar(c, rightInset)
			a.renderBanners(c)
			ui.Column(c).Grow(1).Basis(0).FillWidth().Children(func() {
				a.renderPage(c)
			})
			a.renderMacDialogs(c)
		})
	})
}

type sidebarItem struct {
	page  navPage
	sym   string
	svg   *ui.SVG
	label string
	badge int
}

// Sidebar metrics, after the Claude desktop app's sidebar and macOS's own: 34pt rows inset 10pt
// from the edges, monochrome 16pt icons on the top rows only, quiet group headings with a chevron.
const (
	sideRowHeight = 34
	sideInset     = 10
	desktopBarH   = 52 // the strip the traffic lights sit in; the toolbar on the right matches it
)

// sideToggleButton shows or hides the sidebar, the same button in the sidebar and, while it is
// hidden, beside the traffic lights.
func sideToggleButton(c *ui.Context, key, label string) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).Size(28, 28).Radius(7).Center().Shrink(0).Label(label).Tooltip(label + " ⌘\\").FocusRing(false)
	sideFill(c, b, false)
	b.Children(func() { sf(c, "sidebar.left", svgSidebar, 15).Color(t.Text.Alpha(0.75)) })
	return b
}

func (a *App) sideGroup(c *ui.Context, key, title string, rows func()) {
	t := c.Theme()
	folded := a.sideFolded[key]
	ui.Box(c).Height(14).Shrink(0)
	head := ui.ButtonBase(c.Key("side-group-"+key)).Height(30).Padding(0, 10).Gap(6).AlignSelf(ui.Start).
		AlignItems(ui.Center).Label(title).FocusRing(false)
	head.Children(func() {
		col := t.TextMuted
		if head.Hovered() {
			col = t.Text.Alpha(0.75)
		}
		ui.Text(c, title).FontSize(13).TextColor(col).SingleLine()
		sym, ic := "chevron.down", svgChevronDown
		if folded {
			sym, ic = "chevron.right", svgChevronRight
		}
		sf(c, sym, ic, 9).Color(col)
	})
	if head.Clicked() {
		a.toggleFold(key)
	}
	if !folded {
		ui.Column(c).FillWidth().Gap(2).Children(rows)
	}
}

func (a *App) toggleFold(key string) {
	if a.sideFolded == nil {
		a.sideFolded = map[string]bool{}
	}
	a.sideFolded[key] = !a.sideFolded[key]
}

// sideRowButton is the shell of a sidebar row: 34pt, rounded, filled while chosen.
func sideRowButton(c *ui.Context, key, label string, selected bool) ui.Element {
	b := ui.ButtonBase(c.Key(key)).FillWidth().Height(sideRowHeight).Padding(0, 10).Radius(8).Gap(10).
		AlignItems(ui.Center).Label(label).Selected(selected).FocusRing(false)
	sideFill(c, b, selected)
	return b
}

// sideIcon is a top row's 16pt symbol, in the text's own color.
func sideIcon(c *ui.Context, sym string, svg *ui.SVG, col ui.Color) {
	ui.Box(c).Size(20, 20).Shrink(0).Center().Children(func() {
		sf(c, sym, svg, 16).Color(col)
	})
}

func (a *App) sidebarSelected(pg navPage) bool {
	return a.page == pg
}

// sidebarRow is one of the places at the top: a symbol and a name.
func (a *App) sidebarRow(c *ui.Context, it sidebarItem) {
	t := c.Theme()
	selected := a.sidebarSelected(it.page) && a.mode != modeWindowStream
	btn := sideRowButton(c, "side-"+it.label, it.label, selected)
	btn.Children(func() {
		sideIcon(c, it.sym, it.svg, t.Text.Alpha(0.85))
		ui.Text(c, it.label).FontSize(13.5).TextColor(t.Text).Grow(1).MinWidth(0).SingleLine()
	})
	if btn.Clicked() {
		a.page = it.page
		if it.page == navGateway && a.settings.RelayURL != "" && len(a.gatewayHosts) == 0 {
			a.refreshGateway()
		}
	}
}

// The account menu's icons, made once.
type sideMenuIconSet struct{ gear, user, phone, out, in ui.MenuIcon }

var (
	sideMenuIconsOnce sync.Once
	sideMenuIconsSet  sideMenuIconSet
)

func sideMenuIcons() sideMenuIconSet {
	sideMenuIconsOnce.Do(func() {
		mk := func(s *ui.SVG) ui.MenuIcon {
			if ic, err := mygo.NewMenuIconSVG(s, true); err == nil {
				return ic
			}
			return nil
		}
		sideMenuIconsSet = sideMenuIconSet{
			gear:  mk(svgGear),
			user:  mk(svgUser),
			phone: mk(svgPhone),
			out:   mk(fallbackSVG(`<path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"/><path d="m16 17 5-5-5-5"/><path d="M21 12H9"/>`)),
			in:    mk(fallbackSVG(`<path d="M15 3h4a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2h-4"/><path d="m10 17 5-5-5-5"/><path d="M15 12H3"/>`)),
		}
	})
	return sideMenuIconsSet
}

// sideComputer is a computer the sidebar lists.
type sideComputer struct {
	id, name, ep string
	via          string // how it is reached: 附近, 同一账号, 经网关…
	server       bool   // no screen to show: terminals only
}

// sidebarComputers gathers the computers to list: the account's, those found nearby and those
// reached through another computer, the connected one first; then the account's offline ones.
func (a *App) sidebarComputers() (online, offline []sideComputer) {
	localEP := fmt.Sprintf("127.0.0.1:%d", protocol.DefaultPort)
	selfID := a.authStore.Identity().DeviceID
	seen := map[string]bool{selfID: true}
	if a.localHost != nil {
		seen[a.localHost.HostInfo().HostID] = true
	}
	if a.signedIn() {
		for _, d := range a.accountDevices() {
			if d.IsSelf || !d.isComputer() || seen[d.DeviceID] {
				continue
			}
			seen[d.DeviceID] = true
			name := d.DeviceName
			if name == "" {
				name = d.DeviceID
			}
			sc := sideComputer{id: d.DeviceID, name: name, via: tr("同一账号")}
			if ep, via := a.accountDeviceEndpoint(d); ep != "" {
				sc.ep = ep
				if via != "" {
					sc.via = via
				}
				online = append(online, sc)
			} else {
				offline = append(offline, sc)
			}
		}
	}
	for _, dh := range a.allDiscovered() {
		if dh.Endpoint == localEP || seen[dh.Host.HostID] {
			continue
		}
		seen[dh.Host.HostID] = true
		via := tr("附近")
		switch dh.Source {
		case "tailscale":
			via = "Tailscale"
		case "uu":
			via = tr("经 UU 远程")
		}
		online = append(online, sideComputer{id: dh.Host.HostID, name: dh.Host.Hostname, ep: dh.Endpoint, via: via, server: !dh.Host.HasGUI})
	}
	for _, r := range a.relayed {
		if seen[r.HostID] {
			continue
		}
		seen[r.HostID] = true
		online = append(online, sideComputer{id: r.HostID, name: r.Name, ep: r.Endpoint, via: tr("经 ") + r.Via, server: !r.HasGUI})
	}
	// Found nearby and on the account in no fixed order: by name, so rows keep their places.
	sort.SliceStable(online, func(i, j int) bool {
		if online[i].name != online[j].name {
			return online[i].name < online[j].name
		}
		return online[i].id+online[i].ep < online[j].id+online[j].ep
	})
	// The connected one leads, even when reached by an address typed in.
	if a.conn != nil && !a.isControllingLocalMac() {
		cur := -1
		for i, sc := range online {
			if a.sideConnected(sc) {
				cur = i
			}
		}
		if cur > 0 {
			online = append([]sideComputer{online[cur]}, append(online[:cur:cur], online[cur+1:]...)...)
		} else if cur < 0 {
			name := a.snapshot.Host.Hostname
			if name == "" {
				name = a.conn.Endpoint()
			}
			online = append([]sideComputer{{id: a.snapshot.Host.HostID, name: name, ep: a.conn.Endpoint()}}, online...)
		}
	}
	sort.Slice(offline, func(i, j int) bool { return offline[i].name < offline[j].name })
	return online, offline
}

func (a *App) sideConnected(sc sideComputer) bool {
	if a.conn == nil {
		return false
	}
	return (sc.id != "" && sc.id == a.snapshot.Host.HostID) || (sc.ep != "" && sc.ep == a.conn.Endpoint())
}

// buildComputerMenu is what can be done to the connected computer.
func (a *App) buildComputerMenu(m *ui.Menu) {
	if m.Item(tr("刷新")).Chosen() && a.conn != nil {
		_ = a.conn.RefreshState()
	}
	m.Separator()
	if m.Item(tr("断开连接")).Chosen() {
		a.disconnectRemote()
	}
}

// renderSidebarWindows is what the connected computer has open, indented under it: AI coding apps
// first, then the other windows, then its terminal sessions; names only, as the sidebar's children.
func (a *App) renderSidebarWindows(c *ui.Context) {
	t := c.Theme()
	if a.conn == nil {
		return
	}
	var items []appWinItem
	for _, cat := range []protocol.AppCategory{protocol.CategoryAICoding, protocol.CategoryGeneral} {
		for _, app := range a.snapshot.Apps {
			if app.Category != cat {
				continue
			}
			for _, w := range app.Windows {
				cp := w
				items = append(items, appWinItem{app: app, win: &cp})
			}
		}
	}
	for _, it := range items {
		label := it.app.Name
		if it.win.Title != "" && it.win.Title != it.app.Name {
			label = it.app.Name + " — " + it.win.Title
		}
		selected := a.mode == modeWindowStream && a.activeWindow != nil && a.activeWindow.WindowID == it.win.WindowID
		btn := sideRowButton(c, fmt.Sprintf("side-win-%d", it.win.WindowID), label, selected).Padding(0, 10, 0, 30).Tooltip(label)
		win, app := *it.win, it.app
		btn.ContextMenu(func(m *ui.Menu) { a.buildWindowActionMenu(m, app, win) })
		btn.Children(func() {
			ui.Text(c, label).FontSize(13.5).Grow(1).MinWidth(0).SingleLine()
			if st := a.windowShown(win); st != aiNone {
				aiBadge(c, st)
			}
		})
		if btn.Clicked() {
			a.openWindowStreamWithMode(win, ConvertColumnSlice)
		}
	}
	for _, s := range a.snapshot.Sessions {
		s := s
		title := s.Title
		if title == "" {
			title = s.Command
		}
		selected := a.page == navTerminals && a.activeTermID == s.SessionID && a.mode != modeWindowStream
		btn := sideRowButton(c, "side-term-"+s.SessionID, title, selected).Padding(0, 10, 0, 30)
		btn.Children(func() {
			ui.Text(c, tr("终端 — ")+title).FontSize(13.5).Grow(1).MinWidth(0).SingleLine()
			if !s.Running {
				ui.Text(c, tr("已退出")).FontSize(11).TextColor(t.TextMuted)
			} else {
				aiBadge(c, a.termShown(s))
			}
		})
		if btn.Clicked() {
			a.page = navTerminals
			a.attachRemoteTerm(s.SessionID, title)
		}
	}
	if len(items) == 0 && len(a.snapshot.Sessions) == 0 {
		ui.Text(c, tr("没有打开的窗口")).FontSize(12.5).TextColor(t.TextMuted).Padding(6, 10, 6, 30)
	}
}

// renderDesktopWindowGrid shows windows as tiles; a click opens the window. The phone's viewing
// modes (分栏, 掌机, 竖屏重排) are not offered here: on a desktop the window is shown as it is.
func (a *App) renderDesktopWindowGrid(c *ui.Context, title string, items []appWinItem) {
	if len(items) == 0 {
		return
	}
	t := c.Theme()
	cols := int((a.mainWidth(c) - 48) / 240)
	cols = max(1, min(cols, 4))
	ui.Column(c).FillWidth().Gap(10).Children(func() {
		ui.Text(c, title).FontSize(12.5).TextColor(t.TextMuted).Padding(4, 2, 0, 2)
		for i := 0; i < len(items); i += cols {
			ui.Row(c).FillWidth().Gap(12).Children(func() {
				for j := 0; j < cols; j++ {
					if i+j >= len(items) {
						ui.Box(c).Grow(1).Basis(0)
						continue
					}
					a.renderDesktopWindowTile(c, items[i+j])
				}
			})
		}
	})
}

func (a *App) renderDesktopWindowTile(c *ui.Context, it appWinItem) {
	t := c.Theme()
	key := "dtile-" + it.app.ID
	label := it.app.Name
	if it.win != nil {
		key = fmt.Sprintf("dtile-%d", it.win.WindowID)
		if it.win.Title != "" {
			label = it.win.Title
		}
	}
	tile := ui.ButtonBase(c.Key(key)).Grow(1).Basis(0).MinWidth(0).Padding(10).Radius(14).
		Background(t.Surface).AlignItems(ui.Stretch).Label(label)
	if tile.Hovered() {
		tile.Background(t.SurfaceHover)
	}
	if it.win != nil {
		win, app := *it.win, it.app
		tile.ContextMenu(func(m *ui.Menu) { a.buildWindowActionMenu(m, app, win) })
	}
	tile.Children(func() {
		ui.Column(c).FillWidth().Gap(10).Children(func() {
			if it.win != nil {
				a.renderWindowThumb(c, it.app, *it.win, 8)
			}
			ui.Row(c).FillWidth().Gap(10).Padding(0, 4, 4, 4).AlignItems(ui.Center).Children(func() {
				a.renderAppIcon(c, it.app, 28)
				ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
					ui.Text(c, label).FontSize(13.5).Bold().SingleLine()
					sub := it.app.Name
					switch {
					case it.idle && !it.app.InstalledGUI && !it.app.InstalledCLI:
						sub = tr("未安装")
					case it.idle:
						sub = tr("没有打开的窗口 · 点击启动")
					case it.win != nil:
						sub = fmt.Sprintf("%s · %.0f×%.0f", it.app.Name, it.win.Bounds.Width, it.win.Bounds.Height)
					}
					ui.Text(c, sub).FontSize(12).TextColor(t.TextMuted).SingleLine()
				})
				if it.win != nil {
					if st := a.windowShown(*it.win); st != aiNone {
						aiBadge(c, st)
					} else if it.win.Focused {
						statusDot(c, t.Success)
					}
				}
			})
		})
	})
	if tile.Clicked() {
		switch {
		case it.win != nil:
			a.openWindowStreamWithMode(*it.win, ConvertColumnSlice)
		case it.idle && it.app.InstalledGUI && a.conn != nil:
			_ = a.conn.LaunchApp(it.app.ID, "")
			c.Toast(tr("正在电脑上启动 ") + it.app.Name)
		case it.idle && it.app.InstalledCLI:
			a.createAndOpenTerm(it.app.ID, it.app.Name)
		}
	}
}

// renderDesktopIdleApps lists installed AI apps with no window open: a click starts one.
func (a *App) renderDesktopIdleApps(c *ui.Context, items []appWinItem) {
	if len(items) == 0 {
		return
	}
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		ui.Text(c, tr("没打开的 AI 应用")).FontSize(12.5).TextColor(t.TextMuted).Padding(4, 2, 0, 2)
		ui.Row(c).FillWidth().Gap(8).Wrap().Children(func() {
			for _, it := range items {
				it := it
				chip := ui.ButtonBase(c.Key("idle-"+it.app.ID)).Padding(6, 12, 6, 8).Radius(16).Gap(8).
					AlignItems(ui.Center).Background(t.Surface).Label(it.app.Name).Tooltip(tr("点击在电脑上启动 ") + it.app.Name)
				if chip.Hovered() {
					chip.Background(t.SurfaceHover)
				}
				chip.Children(func() {
					a.renderAppIcon(c, it.app, 20)
					ui.Text(c, it.app.Name).FontSize(13)
				})
				if chip.Clicked() {
					switch {
					case it.app.InstalledGUI && a.conn != nil:
						_ = a.conn.LaunchApp(it.app.ID, "")
						c.Toast(tr("正在电脑上启动 ") + it.app.Name)
					case it.app.InstalledCLI:
						a.createAndOpenTerm(it.app.ID, it.app.Name)
					}
				}
			}
		})
	})
}

// sideFill colors a sidebar button: a soft fill while chosen, fainter under the pointer, easing
// between them as macOS sidebars do.
func sideFill(c *ui.Context, b ui.Element, selected bool) {
	t := c.Theme()
	bg := ui.Transparent
	switch {
	case selected:
		bg = t.Text.Alpha(0.1)
	case b.Hovered():
		bg = t.Text.Alpha(0.045)
	}
	b.Background(b.AnimateColor("bg", bg, ui.Animation{Duration: 120 * time.Millisecond}))
}
