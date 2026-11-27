package uiapp

import (
	"fmt"
	"runtime"

	"github.com/egoist/mygo/ui"
)

// MARK: - Desktop shell
//
// On a Mac (or any desktop) window wider than desktopMinWidth the app is laid out as a desktop app:
// a sidebar for navigation on the left and the page in the main area, no floating tab bar.
// Narrower windows fall back to the phone layout, which is also what iPhone and Android get.

const (
	desktopMinWidth = 720
	sidebarWidth    = 228
)

var svgGlobe = fallbackSVG(`<circle cx="12" cy="12" r="10"/><path d="M2 12h20"/><path d="M12 2a15.3 15.3 0 0 1 4 10 15.3 15.3 0 0 1-4 10 15.3 15.3 0 0 1-4-10 15.3 15.3 0 0 1 4-10z"/>`)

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

func (a *App) renderDesktopShell(c *ui.Context, winW, winH, rightInset, bottomSafe float32) {
	t := c.Theme()
	ui.Row(c).Grow(1).Basis(0).FillWidth().Children(func() {
		a.renderDesktopSidebar(c)
		ui.Box(c).Width(1).FillHeight().Background(t.Border)
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).FillHeight().Background(t.Background).Children(func() {
			a.renderMobileTopBar(c, winW, winH, 20, rightInset, bottomSafe)
			ui.Divider(c)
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

func (a *App) renderDesktopSidebar(c *ui.Context) {
	t := c.Theme()
	bar := c.TitleBar()
	connected := a.conn != nil

	badge := func(n int) int {
		if !connected {
			return 0
		}
		return n
	}
	remote := []sidebarItem{
		{navChats, "bubble.left.and.bubble.right", svgChat, "对话", badge(len(a.agentThreads))},
		{navTerminals, "terminal", svgTerminal, "终端", badge(len(a.snapshot.Sessions))},
		{navWindows, "macwindow", svgWindow, "窗口", badge(a.totalOpenWindows())},
	}
	computers := []sidebarItem{
		{navDevices, "desktopcomputer", svgDisplay, "连接电脑", 0},
		{navGateway, "globe", svgGlobe, "Connect 网关", 0},
	}
	if a.localHost != nil || runtime.GOOS == "darwin" {
		computers = append([]sidebarItem{{navHostSharing, "iphone.and.arrow.forward", svgPhone, "本机被控", 0}}, computers...)
	}

	ui.Column(c).Width(sidebarWidth).Shrink(0).FillHeight().Background(t.Surface).Children(func() {
		// Room for the window's traffic lights; dragging here moves the window.
		top := float32(TitleBarHeight)
		if bar.Height > top {
			top = bar.Height
		}
		ui.Box(c).FillWidth().Height(top).Shrink(0).DragWindow()

		ui.Scroll(c).Grow(1).Basis(0).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Padding(4, 10, 12, 10).Gap(2).Children(func() {
				a.sidebarSection(c, "远程")
				for _, it := range remote {
					a.sidebarRow(c, it)
				}
				ui.Box(c).Height(14)
				a.sidebarSection(c, "电脑")
				for _, it := range computers {
					a.sidebarRow(c, it)
				}
			})
		})

		ui.Divider(c)
		ui.Column(c).FillWidth().Padding(10).Gap(4).Children(func() {
			a.renderSidebarConnection(c)
			a.sidebarRow(c, sidebarItem{navPreferences, "gearshape", svgGear, "偏好设置", 0})
		})
	})
}

func (a *App) sidebarSection(c *ui.Context, title string) {
	ui.Text(c, title).FontSize(11.5).Bold().TextColor(c.Theme().TextMuted).Padding(6, 10, 4, 10)
}

func (a *App) sidebarSelected(pg navPage) bool {
	switch pg {
	case navChats:
		return a.page == navChats || a.page == navDiffs
	default:
		return a.page == pg
	}
}

func (a *App) sidebarRow(c *ui.Context, it sidebarItem) {
	t := c.Theme()
	selected := a.sidebarSelected(it.page)
	btn := ui.ButtonBase(c.Key("side-"+it.label)).FillWidth().Height(34).Padding(0, 10).Radius(9).
		AlignItems(ui.Center).Label(it.label).Selected(selected)
	if selected {
		btn.Background(t.Text.Alpha(0.08))
	}
	btn.Children(func() {
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			col := t.TextMuted
			if selected {
				col = t.Text
			}
			ui.Box(c).Size(20, 20).Center().Children(func() {
				sf(c, it.sym, it.svg, 16).Color(col)
			})
			lbl := ui.Text(c, it.label).FontSize(13.5).TextColor(t.Text).Grow(1).SingleLine()
			if selected {
				lbl.Bold()
			}
			if it.badge > 0 {
				ui.Textf(c, "%d", it.badge).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
			}
		})
	})
	if btn.Clicked() {
		a.page = it.page
		if it.page == navChats && a.conn != nil {
			_ = a.conn.ListAgentThreads()
		}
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
		sub = fmt.Sprintf("已连接 · %s", proto)
	case a.reconnecting:
		name, sub, col = "重连中…", "正在恢复连接", t.Warning
	}
	btn := ui.ButtonBase(c.Key("side-conn")).FillWidth().Padding(8, 10).Radius(10).
		Background(t.Background).AlignItems(ui.Center).Label("当前电脑：" + name)
	btn.Children(func() {
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			statusDot(c, col)
			ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
				ui.Text(c, name).FontSize(13).Bold().SingleLine().TruncateMiddle()
				ui.Text(c, sub).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
			})
			sf(c, "chevron.right", svgChevronRight, 10).Color(t.TextMuted)
		})
	})
	if btn.Clicked() {
		a.page = navDevices
	}
}
