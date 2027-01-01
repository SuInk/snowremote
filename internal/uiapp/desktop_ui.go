package uiapp

import (
	"fmt"
	"runtime"
	"sort"

	"anyremote/internal/discovery"
	"anyremote/internal/protocol"

	"github.com/egoist/mygo/ui"
)

// MARK: - Desktop shell
//
// On a Mac (or any desktop) window wider than desktopMinWidth the app is laid out as a desktop app:
// a sidebar for navigation on the left and the page in the main area, no floating tab bar.
// Narrower windows fall back to the phone layout; not a remote window's picture, which has its slim
// bar at any width.

const (
	desktopMinWidth = 720
	sidebarWidth    = 256 // the usual width of the floating sidebar card and the margin around it
	sideMargin      = 8   // the gap between the window's edges and the sidebar card
)

// desktopLayout reports whether a window this wide gets the desktop layout. A viewer does at any
// width: it takes the shape of what it shows, which is a phone's while one looks at that computer.
func (a *App) desktopLayout(winW float32) bool {
	if a.viewer || a.mode == modeWindowStream {
		return true
	}
	if a.simulateMobile || runtime.GOOS == "ios" || runtime.GOOS == "android" {
		return false
	}
	return winW >= desktopMinWidth
}

// sideShown reports whether the sidebar takes room beside the page.
func (a *App) sideShown() bool {
	return a.desktop && !a.sideHidden && !a.narrow && !a.isStreamFullScreen()
}

// mainWidth is the width the current page gets: the window less the sidebar on desktop.
func (a *App) mainWidth(c *ui.Context) float32 {
	w, _ := c.Size()
	if a.sideShown() {
		return w - a.sideWidth(w)
	}
	return w
}

// desktopMainTheme is the main area's palette: a quiet canvas with the cards a step lighter on it.
func desktopMainTheme(t *ui.Theme) *ui.Theme {
	m := *t
	if t.Dark {
		m.Background = ui.Hex("#1E1E20")
		m.Surface = ui.RGBA(255, 255, 255, 0.045)
		m.SurfaceHover = ui.RGBA(255, 255, 255, 0.06)
		m.SurfacePressed = ui.RGBA(255, 255, 255, 0.1)
		m.Border = ui.RGBA(255, 255, 255, 0.07)
		m.Text = ui.Hex("#f5f5f7")
		m.TextMuted = ui.RGBA(235, 235, 245, 0.56)
	} else {
		m.Background = ui.Hex("#F4F4F6")
		m.Surface = ui.Hex("#FFFFFF")
		m.SurfaceHover = ui.RGBA(0, 0, 0, 0.05)
		m.SurfacePressed = ui.RGBA(0, 0, 0, 0.09)
		m.Border = ui.RGBA(0, 0, 0, 0.08)
		m.Text = ui.Hex("#1d1d1f")
		m.TextMuted = ui.Hex("#66666C")
	}
	return &m
}

// sidebarBg is the floating sidebar card's fill: a raised gray over the main area.
func sidebarBg(t *ui.Theme) ui.Color {
	if t.Dark {
		return ui.Hex("#2C2C30")
	}
	return ui.Hex("#E9E9ED")
}

func (a *App) renderDesktopShell(c *ui.Context, winW, winH, rightInset, bottomSafe float32) {
	t := c.Theme()
	mt := desktopMainTheme(t)
	a.connectWoken()
	a.registerComputerShortcuts(c) // ⌃1–⌃9, with the sidebar shown or not (mac_sidebar.go)
	// The sidebar floats as a rounded card inset from the window's edges, over the main area's canvas.
	ui.Row(c).Grow(1).Basis(0).FillWidth().Background(mt.Background).Children(func() {
		if a.sideShown() {
			a.renderDesktopSidebar(c, winW)
		}
		ui.Themed(c, mt).Grow(1).Basis(0).MinWidth(0).FillHeight().Background(mt.Background).Children(func() {
			a.renderAmbient(c)
			if a.mode == modeWindowStream && (a.conn == nil && !a.reconnecting || a.activeWindow == nil) {
				a.leaveStreamToBrowser()
			}
			if a.mode == modeWindowStream {
				// A window open: its picture fills the main area, beside the sidebar.
				// In fullscreen (or when windowed auto-hide is on), hide the fixed top bar so the
				// remote screen fills 100% of the window height.
				a.syncStreamBarOverlayState()
				if !a.isStreamBarAutoHidden() {
					a.renderDesktopStreamBar(c, rightInset, false)
					a.renderBanners(c)
				}
				a.renderPanes(c)
				if a.isStreamBarAutoHidden() {
					a.renderStreamBarOverlay(c, rightInset)
				}
				a.syncWindowButtonsHidden()
				a.renderInputBlocked(c)
			} else if still := a.openingStill(); still != nil {
				a.wasStreamBarHidden = false
				a.syncWindowButtonsHidden()
				a.renderOpeningStill(c, still)
			} else {
				a.wasStreamBarHidden = false
				a.syncWindowButtonsHidden()
				d, sideW, showSide := a.homeSideState(c)
				ui.Row(c.Key("home-split")).Grow(1).Basis(0).FillWidth().FillHeight().Children(func() {
					ui.Column(c).Grow(1).Basis(0).MinWidth(0).FillHeight().Children(func() {
						topRight := rightInset
						if sideW > 0 {
							topRight = 0
						}
						a.renderMacTopBar(c, topRight)
						a.renderBanners(c)
						ui.Column(c).Grow(1).Basis(0).FillWidth().Children(func() {
							a.renderPage(c)
						})
					})
					if showSide {
						a.renderHomeSideHandle(c, sideW)
					}
					if sideW > 0 {
						a.renderHomeSidePanel(c, d, sideW, rightInset)
					}
				})
			}
			a.renderMacDialogs(c)
		})
		if !a.narrow && !a.isStreamFullScreen() {
			a.renderSideHandle(c, winW) // last: over the gap between the two
		}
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
	b := ui.ButtonBase(c.Key(key)).Size(28, 28).Radius(7).Center().Shrink(0).Label(label).Tooltip(label + " " + keyLabel("\\")).FocusRing(false)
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
	}
}

// sideComputer is a computer the sidebar lists.
type sideComputer struct {
	id, name, ep string
	eps          []string // all known addresses (LAN first, then Tailscale/WireGuard) for racing
	via          string   // how it is reached: 局域网 or Tailscale
	server       bool     // no screen to show: terminals only
}

// sidebarComputers gathers the computers to list: those found on the local network and on the
// tailnet, the connected one first.
func (a *App) sidebarComputers() (online []sideComputer) {
	localEP := fmt.Sprintf("127.0.0.1:%d", protocol.DefaultPort)
	selfID := a.authStore.Identity().DeviceID
	seen := map[string]bool{selfID: true}
	if a.localHost != nil {
		seen[a.localHost.HostID()] = true
	}
	for _, dh := range bestRoutes(a.discovered) {
		if dh.Endpoint == localEP || seen[dh.Host.HostID] {
			continue
		}
		seen[dh.Host.HostID] = true
		via := tr("局域网")
		switch dh.Source {
		case "group":
			via = tr("跨网中继")
		case "tailscale":
			via = "Tailscale"
		}
		allEps := make([]string, 0, 1+len(dh.Others))
		for _, candidate := range append([]string{dh.Endpoint}, dh.Others...) {
			if candidate != "" && candidate != localEP {
				allEps = append(allEps, candidate)
			}
		}
		online = append(online, sideComputer{id: dh.Host.HostID, name: dh.Host.Hostname, ep: dh.Endpoint, eps: allEps, via: via, server: !dh.Host.HasGUI})
	}
	if v := a.split; v != nil && v.conn != nil {
		h := v.snapshot.Host
		if !seen[h.HostID] {
			online = append(online, sideComputer{id: h.HostID, name: h.Hostname, ep: v.conn.Endpoint(), server: !h.HasGUI})
			seen[h.HostID] = true
		}
	}
	for _, session := range a.retained.List() {
		h := session.Host
		if !seen[h.HostID] {
			online = append(online, sideComputer{id: h.HostID, name: h.Hostname, ep: session.Endpoint, server: !h.HasGUI})
			seen[h.HostID] = true
		}
	}
	for i := range online {
		if name := a.computerAlias(online[i].id); name != "" {
			online[i].name = name
		}
	}
	// Found nearby and on the tailnet in no fixed order: by name, so rows keep their places.
	sort.SliceStable(online, func(i, j int) bool {
		if online[i].name != online[j].name {
			return online[i].name < online[j].name
		}
		return online[i].id+online[i].ep < online[j].id+online[j].ep
	})
	mode := a.deviceSort()
	switch mode {
	case sortByHand: // as the user dragged them, the ones not placed yet after
		place := orderPlaces(a.settings.ComputerOrder)
		sort.SliceStable(online, func(i, j int) bool { return placeOf(place, online[i].id) < placeOf(place, online[j].id) })
	case sortRecent:
		sort.SliceStable(online, func(i, j int) bool { return a.settings.LastUsed[online[i].id] > a.settings.LastUsed[online[j].id] })
	}
	// The connected one leads, even when reached by an address typed in.
	if a.conn != nil && !a.isControllingLocalMac() {
		cur := -1
		for i, sc := range online {
			if a.sideConnected(sc) {
				cur = i
			}
		}
		if cur > 0 && mode == sortOnline {
			online = append([]sideComputer{online[cur]}, append(online[:cur:cur], online[cur+1:]...)...)
		} else if cur < 0 {
			name := firstNonEmpty(a.computerAlias(a.snapshot.Host.HostID), a.snapshot.Host.Hostname)
			if name == "" {
				name = a.conn.Endpoint()
			}
			online = append([]sideComputer{{id: a.snapshot.Host.HostID, name: name, ep: a.conn.Endpoint()}}, online...)
		}
	}
	return online
}

func (a *App) sideConnected(sc sideComputer) bool {
	if a.conn == nil {
		return false
	}
	if sc.id != "" && a.snapshot.Host.HostID != "" {
		return sc.id == a.snapshot.Host.HostID
	}
	return sc.ep != "" && sc.ep == a.conn.Endpoint()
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
			a.openWindowStream(win)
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
	b.Background(bg) // set outright: an animated fill could stay on a row after the page changed
}

// bestRoutes keeps one entry per computer: the one on the same network over Tailscale, in the
// order found. Found both ways, a computer used to take whichever its scan listed first, so its row
// flipped between 局域网 and Tailscale, and its address with it, at every scan.
func bestRoutes(found []discovery.DiscoveredHost) []discovery.DiscoveredHost {
	rank := func(src string) int {
		switch src {
		case "lan":
			return 0
		case "tailscale":
			return 1
		}
		return 2
	}
	mergeAddrs := func(dst, extra discovery.DiscoveredHost) discovery.DiscoveredHost {
		seen := map[string]bool{dst.Endpoint: true}
		for _, a := range dst.Others {
			seen[a] = true
		}
		for _, a := range append([]string{extra.Endpoint}, extra.Others...) {
			if a != "" && !seen[a] {
				seen[a] = true
				dst.Others = append(dst.Others, a)
			}
		}
		return dst
	}
	best := map[string]int{}
	var out []discovery.DiscoveredHost
	for _, dh := range found {
		id := dh.Host.HostID
		if id == "" {
			out = append(out, dh)
			continue
		}
		if i, ok := best[id]; ok {
			if rank(dh.Source) < rank(out[i].Source) {
				out[i] = mergeAddrs(dh, out[i])
			} else {
				out[i] = mergeAddrs(out[i], dh)
			}
			continue
		}
		best[id] = len(out)
		out = append(out, dh)
	}
	return out
}

// orderPlaces is each host ID's place in a hand-made order.
func orderPlaces(order []string) map[string]int {
	place := make(map[string]int, len(order))
	for i, id := range order {
		if _, ok := place[id]; !ok {
			place[id] = i
		}
	}
	return place
}

// placeOf is id's place, after every placed one when it has none.
func placeOf(place map[string]int, id string) int {
	if p, ok := place[id]; ok && id != "" {
		return p
	}
	return len(place)
}

// moveComputer puts the computer dragged just before the one it was dropped on, in the order the
// sidebar shows (shown); the others keep their places, and it stays ordered by hand from then on.
func (a *App) moveComputer(dragged, before string, shown []string) {
	if dragged == "" || dragged == before {
		return
	}
	var order []string
	for _, id := range shown {
		if id == dragged || id == "" {
			continue
		}
		if id == before {
			order = append(order, dragged)
		}
		order = append(order, id)
	}
	if before == "" {
		order = append(order, dragged)
	}
	inList := make(map[string]bool, len(order))
	for _, id := range order {
		inList[id] = true
	}
	for _, id := range a.settings.ComputerOrder {
		if !inList[id] {
			order = append(order, id)
		}
	}
	a.settings.ComputerOrder, a.settings.DeviceSort = order, sortByHand
	a.saveSettings()
}
