package uiapp

import (
	"fmt"
	"runtime"
	"strings"

	"anyremote/internal/protocol"

	"github.com/egoist/mygo/ui"
)

// MARK: - Desktop shell
//
// On a Mac (or any desktop) window wider than desktopMinWidth the app is laid out as a desktop app:
// a sidebar for navigation on the left and the page in the main area, no floating tab bar.
// Narrower windows fall back to the phone layout, which is also what iPhone and Android get.

const (
	desktopMinWidth = 720
	sidebarWidth    = 264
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
	if a.desktop {
		return w - sidebarWidth
	}
	return w
}

// desktopMainTheme is the main area's palette: a lighter canvas than the sidebar, with cards and
// controls as soft fills on it rather than white boxes on gray.
func desktopMainTheme(t *ui.Theme) *ui.Theme {
	m := *t
	if t.Dark {
		m.Background = ui.Hex("#1B1B1F")
		m.Surface = ui.Hex("#242429")
		m.SurfaceHover = ui.Hex("#2B2B31")
		m.SurfacePressed = ui.Hex("#323239")
		m.Border = ui.RGBA(255, 255, 255, 0.07)
	} else {
		m.Background = ui.Hex("#FFFFFF")
		m.Surface = ui.Hex("#F6F6F8")
		m.SurfaceHover = ui.Hex("#EEEEF1")
		m.SurfacePressed = ui.Hex("#E6E6EA")
		m.Border = ui.RGBA(0, 0, 0, 0.07)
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
	ui.Row(c).Grow(1).Basis(0).FillWidth().Background(sidebarBg(t)).Children(func() {
		a.renderDesktopSidebar(c)
		mt := desktopMainTheme(t)
		ui.Themed(c, mt).Grow(1).Basis(0).MinWidth(0).FillHeight().Background(mt.Background).Children(func() {
			a.renderMobileTopBar(c, winW, winH, 24, rightInset, bottomSafe)
			a.renderBanners(c)
			ui.Column(c).Grow(1).Basis(0).FillWidth().Children(func() {
				a.renderPage(c)
			})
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

// renderDesktopSidebar is the remote control's index: the computer's open windows (AI coding apps
// first) and its terminal sessions, one click from opening; the computer at the foot.
func (a *App) renderDesktopSidebar(c *ui.Context) {
	bar := c.TitleBar()

	ui.Column(c).Width(sidebarWidth).Shrink(0).FillHeight().Children(func() {
		// Room for the window's traffic lights; dragging here moves the window.
		top := float32(TitleBarHeight)
		if bar.Height > top {
			top = bar.Height
		}
		ui.Box(c).FillWidth().Height(top).Shrink(0).DragWindow()

		ui.Row(c).FillWidth().Padding(0, 10, 8, 10).Gap(2).AlignItems(ui.Center).Shrink(0).Children(func() {
			ui.Box(c).Grow(1).MinWidth(0).Children(func() {
				a.sidebarRow(c, sidebarItem{navWindows, "macwindow", svgWindow, "所有窗口", 0})
			})
			a.sidebarIconButton(c, navTerminals, "terminal", svgTerminal, "终端")
		})

		ui.Scroll(c).Grow(1).Basis(0).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Padding(4, 10, 12, 10).Gap(1).Children(func() {
				a.renderSidebarWindows(c)
			})
		})

		ui.Row(c).FillWidth().Padding(8, 10, 10, 10).Gap(2).AlignItems(ui.Center).Shrink(0).Children(func() {
			ui.Box(c).Grow(1).MinWidth(0).Children(func() { a.renderSidebarConnection(c) })
			if a.localHost != nil || runtime.GOOS == "darwin" {
				a.sidebarIconButton(c, navHostSharing, "iphone", svgPhone, "让手机连到这台电脑")
			}
			a.sidebarIconButton(c, navAccount, "person.crop.circle", svgUser, "账号")
			a.sidebarIconButton(c, navPreferences, "gearshape", svgGear, "偏好设置")
		})
	})
}

// renderSidebarWindows lists the open windows, AI coding apps first, then the terminal sessions.
func (a *App) renderSidebarWindows(c *ui.Context) {
	t := c.Theme()
	if a.conn == nil {
		ui.Text(c, "连上电脑后，这里会列出它打开的窗口").FontSize(12).TextColor(t.TextMuted).Padding(8, 10)
		return
	}
	var ai, others []appWinItem
	for _, app := range a.snapshot.Apps {
		for _, w := range app.Windows {
			cp := w
			switch app.Category {
			case protocol.CategoryAICoding:
				ai = append(ai, appWinItem{app: app, win: &cp})
			case protocol.CategoryGeneral:
				others = append(others, appWinItem{app: app, win: &cp})
			}
		}
	}
	section := func(title string, items []appWinItem) {
		if len(items) == 0 {
			return
		}
		a.sidebarSection(c, title)
		for _, it := range items {
			a.sidebarWindowRow(c, it)
		}
	}
	section("AI 编程", ai)
	section("其他窗口", others)
	if len(a.snapshot.Sessions) > 0 {
		a.sidebarSection(c, "终端")
		for _, s := range a.snapshot.Sessions {
			s := s
			title := s.Title
			if title == "" {
				title = s.Command
			}
			selected := a.page == navTerminals && a.activeTermID == s.SessionID
			btn := ui.ButtonBase(c.Key("side-term-"+s.SessionID)).FillWidth().Height(30).Padding(0, 10).Radius(8).
				AlignItems(ui.Center).Label(title).Selected(selected)
			if selected {
				btn.Background(t.Text.Alpha(0.075))
			} else if btn.Hovered() {
				btn.Background(t.Text.Alpha(0.04))
			}
			btn.Children(func() {
				ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(20, 20).Center().Children(func() {
						sf(c, "terminal", svgTerminal, 14).Color(t.Text.Alpha(0.7))
					})
					ui.Text(c, title).FontSize(13).Grow(1).MinWidth(0).SingleLine()
					if !s.Running {
						ui.Text(c, "已退出").FontSize(11).TextColor(t.TextMuted)
					} else {
						aiBadge(c, a.termShown(s))
					}
				})
			})
			if btn.Clicked() {
				a.page = navTerminals
				a.attachRemoteTerm(s.SessionID, title)
			}
		}
	}
	if len(ai)+len(others) == 0 && len(a.snapshot.Sessions) == 0 {
		ui.Text(c, "电脑上还没有打开的窗口").FontSize(12).TextColor(t.TextMuted).Padding(8, 10)
	}
}

// sidebarWindowRow is one open window: a click shows it.
func (a *App) sidebarWindowRow(c *ui.Context, it appWinItem) {
	t := c.Theme()
	label := it.app.Name
	if it.win.Title != "" {
		label = it.win.Title
	}
	btn := ui.ButtonBase(c.Key(fmt.Sprintf("side-win-%d", it.win.WindowID))).FillWidth().Height(32).Padding(0, 8).Radius(8).
		AlignItems(ui.Center).Label(label).Tooltip(it.app.Name + " · " + label)
	if btn.Hovered() {
		btn.Background(t.Text.Alpha(0.04))
	}
	win, app := *it.win, it.app
	btn.ContextMenu(func(m *ui.Menu) { a.buildWindowActionMenu(m, app, win) })
	btn.Children(func() {
		ui.Row(c).FillWidth().Gap(9).AlignItems(ui.Center).Children(func() {
			a.renderAppIcon(c, it.app, 20)
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, label).FontSize(13).SingleLine()
				if label != it.app.Name {
					ui.Text(c, it.app.Name).FontSize(11).TextColor(t.TextMuted).SingleLine()
				}
			})
			if st := a.windowShown(*it.win); st != aiNone {
				aiBadge(c, st)
			} else if it.win.Focused {
				statusDot(c, t.Success)
			}
		})
	})
	if btn.Clicked() {
		a.openWindowStreamWithMode(win, ConvertColumnSlice)
	}
}

// sidebarIconButton is a quiet icon that opens a page, with its name as tooltip.
func (a *App) sidebarIconButton(c *ui.Context, pg navPage, sym string, svg *ui.SVG, label string) {
	t := c.Theme()
	on := a.page == pg
	b := ui.ButtonBase(c.Key("side-ic-"+label)).Size(32, 32).Radius(8).Center().Label(label).Selected(on).Tooltip(label)
	if on {
		b.Background(t.Text.Alpha(0.075))
	} else if b.Hovered() {
		b.Background(t.Text.Alpha(0.04))
	}
	b.Children(func() {
		col := t.TextMuted
		if on {
			col = t.Text
		}
		sf(c, sym, svg, 15).Color(col)
	})
	if b.Clicked() {
		a.page = pg
	}
}

func (a *App) sidebarSection(c *ui.Context, title string) {
	ui.Text(c, title).FontSize(11.5).Bold().TextColor(c.Theme().TextMuted).Padding(6, 10, 4, 10)
}

func (a *App) sidebarSelected(pg navPage) bool {
	switch pg {
	default:
		return a.page == pg
	}
}

func (a *App) sidebarRow(c *ui.Context, it sidebarItem) {
	t := c.Theme()
	selected := a.sidebarSelected(it.page)
	btn := ui.ButtonBase(c.Key("side-"+it.label)).FillWidth().Height(32).Padding(0, 10).Radius(8).
		AlignItems(ui.Center).Label(it.label).Selected(selected)
	if selected {
		btn.Background(t.Text.Alpha(0.075))
	} else if btn.Hovered() {
		btn.Background(t.Text.Alpha(0.04))
	}
	btn.Children(func() {
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(20, 20).Center().Children(func() {
				sf(c, it.sym, it.svg, 15).Color(t.Text.Alpha(0.75))
			})
			ui.Text(c, it.label).FontSize(13.5).TextColor(t.Text).Grow(1).SingleLine()
			if it.badge > 0 {
				ui.Textf(c, "%d", it.badge).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
			}
		})
	})
	if btn.Clicked() {
		a.page = it.page
		if it.page == navGateway && a.settings.RelayURL != "" && len(a.gatewayHosts) == 0 {
			a.refreshGateway()
		}
	}
}

// renderSidebarConnection is the computer this app is controlling, at the foot of the sidebar.
func (a *App) renderSidebarConnection(c *ui.Context) {
	t := c.Theme()
	name, sub, col := "未连接电脑", "点此连接", t.TextMuted
	switch {
	case a.conn != nil:
		col = t.Success
		if a.isControllingLocalMac() {
			name = "此 Mac"
		} else if a.snapshot.Host.Hostname != "" {
			name = a.snapshot.Host.Hostname
		} else {
			name = a.conn.Endpoint()
		}
		proto := "TCP"
		if a.rtcConnected && !a.settings.ForceTCP {
			proto = "P2P"
		}
		if via := a.relayVia(); via != "" {
			proto = "经 " + via
		} else if strings.Contains(a.conn.Endpoint(), "/r/") {
			proto = "经网关"
		}
		sub = fmt.Sprintf("已连接 · %s", proto)
	case a.reconnecting:
		name, sub, col = "重连中…", "正在恢复连接", t.Warning
	}
	btn := ui.ButtonBase(c.Key("side-conn")).FillWidth().Padding(7, 10).Radius(9).
		AlignItems(ui.Center).Label("当前电脑：" + name)
	if a.page == navDevices {
		btn.Background(t.Text.Alpha(0.075))
	} else if btn.Hovered() {
		btn.Background(t.Text.Alpha(0.04))
	}
	btn.Children(func() {
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			statusDot(c, col)
			ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
				ui.Text(c, name).FontSize(13).Bold().SingleLine().TruncateMiddle()
				ui.Text(c, sub).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
			})
		})
	})
	if btn.Clicked() {
		a.page = navDevices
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
						sub = "未安装"
					case it.idle:
						sub = "没有打开的窗口 · 点击启动"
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
			c.Toast("正在电脑上启动 " + it.app.Name)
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
		ui.Text(c, "没打开的 AI 应用").FontSize(12.5).TextColor(t.TextMuted).Padding(4, 2, 0, 2)
		ui.Row(c).FillWidth().Gap(8).Wrap().Children(func() {
			for _, it := range items {
				it := it
				chip := ui.ButtonBase(c.Key("idle-"+it.app.ID)).Padding(6, 12, 6, 8).Radius(16).Gap(8).
					AlignItems(ui.Center).Background(t.Surface).Label(it.app.Name).Tooltip("点击在电脑上启动 " + it.app.Name)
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
						c.Toast("正在电脑上启动 " + it.app.Name)
					case it.app.InstalledCLI:
						a.createAndOpenTerm(it.app.ID, it.app.Name)
					}
				}
			}
		})
	})
}
