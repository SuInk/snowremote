package uiapp

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	"anyremote/internal/account"
	"anyremote/internal/protocol"

	"github.com/egoist/mygo/ui"
)

// MARK: - Desktop layout
//
// The desktop window is laid out as remote-desktop apps are: the sidebar lists the computers under
// 我的电脑 and the ways in under 远程协助; the main area has the page's name on the left of its bar,
// what can be done to it on the right, and the account and 设置 at the far right.

// renderDesktopSidebar is the window's index: the computers, 全部设备, and 开始协助.
func (a *App) renderDesktopSidebar(c *ui.Context) {
	bar := c.TitleBar()
	t := c.Theme()
	ui.Column(c).Width(sidebarWidth).Shrink(0).FillHeight().Children(func() {
		// Room for the traffic lights, and the button that tucks the sidebar away.
		ui.Row(c).FillWidth().Height(max(float32(desktopBarH), bar.Height)).Shrink(0).Padding(0, sideInset, 0, 0).
			AlignItems(ui.Center).DragWindow().Children(func() {
			ui.Spacer(c)
			if sideToggleButton(c, "side-hide", tr("收起侧栏")).Clicked() {
				a.sideHidden = true
			}
		})
		ui.Scroll(c).Grow(1).Basis(0).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Padding(0, sideInset, 16, sideInset).Gap(2).Children(func() {
				a.sideSection(c, "pcs", "macbook.and.iphone", svgLaptop, tr("我的电脑"), func() {
					add := ui.ButtonBase(c.Key("side-add")).Size(22, 22).Radius(6).Center().Label(tr("添加电脑")).Tooltip(tr("添加电脑 ⌘K")).FocusRing(false)
					sideFill(c, add, false)
					add.Children(func() { sf(c, "plus", svgPlus, 12).Color(t.Text.Alpha(0.7)) })
					if add.Clicked() {
						a.addOpen = true
					}
				}, func() {
					a.renderSidebarComputers(c)
					if a.sideNavRow(c, "side-all", "square.grid.2x2.fill", svgGrid, tr("全部设备"), a.onAllDevices()) {
						a.page = navDevices
					}
				})
				ui.Box(c).Height(10).Shrink(0)
				a.sideSection(c, "assist", "rectangle.connected.to.line.below", svgShare, tr("远程协助"), nil, func() {
					if a.sideNavRow(c, "side-assist", "qrcode", svgPhone, tr("开始协助"), a.page == navHostSharing) {
						a.page = navHostSharing
					}
					if a.sideNavRow(c, "side-gateway", "network", svgNetwork, tr("网关"), a.page == navGateway) {
						a.page = navGateway
						if a.settings.RelayURL != "" && len(a.gatewayHosts) == 0 {
							a.refreshGateway()
						}
					}
				})
			})
		})
		ui.Box(c).FillWidth().Height(0.5).Shrink(0).Background(t.Text.Alpha(0.08))
		a.renderSidebarFoot(c)
	})
}

// onAllDevices is whether the main area shows 全部设备: chosen, or no computer is open.
func (a *App) onAllDevices() bool {
	if a.page == navDevices {
		return true
	}
	return (a.page == navWindows || a.page == navTerminals) && a.conn == nil && !a.reconnecting && !a.connecting
}

// sideSection is a sidebar group: a symbol and a name that fold the rows away, and an optional
// button at its end.
func (a *App) sideSection(c *ui.Context, key, sym string, ic *ui.SVG, title string, trailing func(), rows func()) {
	t := c.Theme()
	folded := a.sideFolded[key]
	ui.Row(c).FillWidth().Height(32).Padding(0, 6, 0, 0).Gap(4).AlignItems(ui.Center).Children(func() {
		head := ui.ButtonBase(c.Key("side-sec-"+key)).Grow(1).MinWidth(0).Height(30).Padding(0, 8).Radius(7).Gap(8).
			AlignItems(ui.Center).Label(title).FocusRing(false)
		sideFill(c, head, false)
		head.Children(func() {
			sf(c, sym, ic, 14).Color(t.Text.Alpha(0.75))
			ui.Text(c, title).FontSize(13).FontWeight(600).TextColor(t.Text.Alpha(0.85)).Grow(1).MinWidth(0).SingleLine()
			chev, cic := "chevron.up", svgChevronUp
			if folded {
				chev, cic = "chevron.down", svgChevronDown
			}
			sf(c, chev, cic, 9).Color(t.TextMuted)
		})
		if head.Clicked() {
			a.toggleFold(key)
		}
		if trailing != nil {
			trailing()
		}
	})
	if !folded {
		ui.Column(c).FillWidth().Gap(1).Children(rows)
	}
}

// sideNavRow is a sidebar row that opens a page: a tinted symbol and a name. It reports a click.
func (a *App) sideNavRow(c *ui.Context, key, sym string, ic *ui.SVG, label string, selected bool) bool {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).FillWidth().Height(sideRowHeight).Padding(0, 10, 0, 18).Radius(8).Gap(9).
		AlignItems(ui.Center).Label(label).Selected(selected).FocusRing(false)
	sideFill(c, b, selected)
	b.Children(func() {
		ui.Box(c).Size(20, 20).Shrink(0).Center().Children(func() {
			sf(c, sym, ic, 15).Color(macAccent(t))
		})
		ui.Text(c, label).FontSize(13.5).TextColor(t.Text).Grow(1).MinWidth(0).SingleLine()
	})
	return b.Clicked()
}

// computerBadge is a computer's small tile: a white symbol on blue, gray while it can't be reached.
func computerBadge(c *ui.Context, server, reachable bool, size float32) {
	t := c.Theme()
	bg := macAccent(t)
	if !reachable {
		bg = t.Text.Alpha(0.28)
	}
	sym, ic := "laptopcomputer", svgLaptop
	if server {
		sym, ic = "terminal", svgTerminal
	}
	ui.Box(c).Size(size, size).Radius(size * 0.26).Shrink(0).Center().Background(bg).Children(func() {
		sf(c, sym, ic, size*0.6).Color(ui.RGB(255, 255, 255))
	})
}

// computerStatus says how a computer is now, and in what color.
func (a *App) computerStatus(c *ui.Context, sc sideComputer, reachable bool) (string, ui.Color) {
	t := c.Theme()
	failed := a.failureAt(sc.ep)
	switch {
	case a.connecting && sc.ep != "" && a.desiredEndpoint == sc.ep:
		return tr("正在连接…"), t.TextMuted
	case a.sideConnected(sc):
		return tr("已连接"), t.Success
	case failed != "":
		return failed, t.Danger
	case !reachable:
		return tr("离线"), t.TextMuted
	case sc.via == "":
		return tr("在线"), t.TextMuted
	}
	return tr("在线 · ") + sc.via, t.TextMuted
}

// openComputer connects to a computer, or shows it when it is the connected one.
func (a *App) openComputer(sc sideComputer, reachable bool) {
	switch {
	case a.sideConnected(sc):
		if a.page != navTerminals {
			a.page = navWindows
		}
	case reachable && !(a.connecting && a.desiredEndpoint == sc.ep):
		a.selectedHostID = sc.ep
		a.endpointInput = sc.ep
		a.connectToEndpoint(sc.ep, "")
		a.page = navWindows
	}
}

// renderSidebarComputers lists the computers: a dot while one is online, its tile and its name.
// A click connects to it and shows its windows.
func (a *App) renderSidebarComputers(c *ui.Context) {
	t := c.Theme()
	online, offline := a.sidebarComputers()
	defer a.renderSidebarSSH(c)
	if len(online)+len(offline) == 0 && len(a.sshHosts()) == 0 {
		b := ui.ButtonBase(c.Key("side-add-row")).FillWidth().Height(sideRowHeight).Padding(0, 10, 0, 18).Radius(8).Gap(9).
			AlignItems(ui.Center).Justify(ui.Start).Label(tr("添加电脑")).FocusRing(false)
		sideFill(c, b, false)
		b.Children(func() {
			ui.Box(c).Size(20, 20).Shrink(0).Center().Children(func() { sf(c, "plus", svgPlus, 14).Color(t.TextMuted) })
			ui.Text(c, tr("添加电脑…")).FontSize(13.5).TextColor(t.TextMuted)
		})
		if b.Clicked() {
			a.addOpen = true
		}
		return
	}
	row := func(sc sideComputer, reachable bool) {
		connected := a.sideConnected(sc)
		connecting := a.connecting && sc.ep != "" && a.desiredEndpoint == sc.ep
		failed := a.failureAt(sc.ep)
		selected := connected && (a.page == navWindows || a.page == navTerminals)
		status, _ := a.computerStatus(c, sc, reachable)
		btn := ui.ButtonBase(c.Key("side-pc-"+sc.id+sc.ep)).FillWidth().Height(sideRowHeight).Padding(0, 8, 0, 6).Radius(8).Gap(4).
			AlignItems(ui.Center).Justify(ui.Start).Label(sc.name).Tooltip(sc.name + " · " + status).FocusRing(false)
		sideFill(c, btn, selected)
		btn.Children(func() {
			ui.Box(c).Size(12, 12).Shrink(0).Center().Children(func() {
				switch {
				case failed != "":
					ui.Box(c).Size(6, 6).Radius(3).Background(t.Danger)
				case reachable:
					ui.Box(c).Size(6, 6).Radius(3).Background(t.Success)
				}
			})
			computerBadge(c, sc.server, reachable, 20)
			col := t.Text
			if !reachable {
				col = t.TextMuted
			}
			ui.Text(c, sc.name).FontSize(13.5).TextColor(col).Grow(1).MinWidth(0).SingleLine().Margin(0, 0, 0, 5)
			switch {
			case connecting:
				ui.Spinner(c).Size(12, 12)
			case connected && btn.Hovered():
				more := ui.ButtonBase(c.Key("side-pc-more")).Size(22, 22).Radius(6).Center().Label(tr("更多")).FocusRing(false)
				if more.Hovered() {
					more.Background(t.Text.Alpha(0.08))
				}
				more.Children(func() { sf(c, "ellipsis", svgMore, 13).Color(t.Text.Alpha(0.8)) })
				more.Menu(func(m *ui.Menu) { a.buildComputerMenu(m) })
			}
		})
		if connected {
			btn.ContextMenu(func(m *ui.Menu) { a.buildComputerMenu(m) })
		}
		if btn.Clicked() {
			a.openComputer(sc, reachable)
		}
	}
	for _, sc := range online {
		row(sc, true)
	}
	for _, sc := range offline {
		row(sc, false)
	}
}

// renderMacTopBar is the strip level with the traffic lights: the page's name on the left (for a
// computer, whether it is connected and its menu), the page's actions and the account on the right.
func (a *App) renderMacTopBar(c *ui.Context, rightInset float32) {
	t := c.Theme()
	onComputer := a.page == navWindows || a.page == navTerminals
	connected := a.conn != nil && onComputer
	ui.Box(c).FillWidth().Height(desktopBarH).Shrink(0).DragWindow().Children(func() {
		ui.Row(c).FillWidth().FillHeight().Padding(0, rightInset+12, 0, 20).Gap(10).AlignItems(ui.Center).Children(func() {
			if a.sideHidden {
				ui.Box(c).Width(56).Shrink(0) // the traffic lights
				if sideToggleButton(c, "side-show", tr("展开侧栏")).Clicked() {
					a.sideHidden = false
				}
			}
			title := func(s string) {
				ui.Text(c, s).FontSize(15).FontWeight(600).SingleLine().Shrink(1).MinWidth(0)
			}
			switch {
			case connected || (a.reconnecting && onComputer):
				name := a.snapshot.Host.Hostname
				if a.isControllingLocalMac() {
					name = tr("此 Mac")
				} else if name == "" && a.conn != nil {
					name = a.conn.Endpoint()
				}
				if connected {
					statusPill(c, tr("已连接"), t.Success)
				} else {
					statusPill(c, tr("正在重新连接…"), t.Warning)
				}
				title(name)
				if connected {
					proto := "TCP"
					if a.rtcConnected && !a.settings.ForceTCP {
						proto = "P2P"
					}
					ui.Text(c, fmt.Sprintf("%s · %d ms", proto, a.rttMs)).FontSize(11.5).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine().Shrink(0)
					more := ui.ButtonBase(c.Key("top-pc-more")).Size(24, 26).Radius(6).Center().Label(tr("更多")).FocusRing(false)
					if more.Hovered() {
						more.Background(t.Text.Alpha(0.07))
					}
					more.Children(func() { sf(c, "ellipsis", svgMore, 14).Color(t.Text.Alpha(0.8)) })
					more.Menu(func(m *ui.Menu) { a.buildComputerMenu(m) })
				}
			case a.page == navSSH:
				a.renderSSHTopBar(c)
			case onComputer && a.connecting:
				title(tr("正在连接…"))
			case a.page == navHostSharing:
				title(tr("开始协助"))
			case a.page == navPreferences || a.page == navAccount:
				title(tr("设置"))
			case a.page == navGateway:
				title(tr("网关"))
			default:
				title(tr("全部设备"))
			}
			ui.Spacer(c)
			switch {
			case connected:
				sel := 0
				if a.page == navTerminals {
					sel = 1
				}
				switch macSegment(c, "top-tabs", []string{tr("窗口"), tr("终端")}, sel, 56) {
				case 0:
					a.page = navWindows
				case 1:
					a.page = navTerminals
				}
				if a.page == navWindows {
					if toolbarIconButton(c.Key("top-ref"), "arrow.clockwise", svgRefresh, tr("刷新"), false).Clicked() {
						_ = a.conn.RefreshState()
					}
				} else {
					ui.PopoverMenuButton(c.Key("top-newterm"), tr("新建终端"), func(m *ui.Menu) {
						if m.Item(tr("系统默认 Shell")).Chosen() {
							a.createAndOpenTerm("shell", tr("终端"))
						}
						for _, app := range a.snapshot.Apps {
							if !app.InstalledCLI || app.Category == protocol.CategoryTerminal {
								continue
							}
							app := app
							if m.Item(app.Name + " CLI").Chosen() {
								a.createAndOpenTerm(app.ID, app.Name)
							}
						}
					})
				}
			case a.page == navGateway && a.settings.RelayURL != "":
				if toolbarIconButton(c.Key("gw-ref"), "arrow.clockwise", svgRefresh, tr("刷新"), a.gatewayLoading).Clicked() {
					a.refreshGateway()
				}
			}
		})
	})
}

// statusPill is a small dark capsule with a colored dot: 已连接, 在线.
func statusPill(c *ui.Context, text string, dot ui.Color) {
	t := c.Theme()
	bg, fg := ui.Hex("#1d1d1f"), ui.RGB(255, 255, 255)
	if t.Dark {
		bg, fg = ui.RGBA(255, 255, 255, 0.12), t.Text
	}
	ui.Row(c).Height(22).Padding(0, 9, 0, 8).Gap(5).Radius(11).Shrink(0).AlignItems(ui.Center).Background(bg).Children(func() {
		ui.Box(c).Size(6, 6).Radius(3).Background(dot)
		ui.Text(c, text).FontSize(11.5).FontWeight(600).TextColor(fg).SingleLine()
	})
}

// renderSidebarFoot is the foot of the sidebar: the account with its menu, the app's version
// under it, and 设置.
func (a *App) renderSidebarFoot(c *ui.Context) {
	t := c.Theme()
	name, note := tr("未登录"), ""
	switch {
	case a.signedIn() && a.acctStatus.DeviceStatus == account.StatusPending:
		name, note = a.settings.AccountUser, tr("等待批准")
	case a.signedIn():
		name = a.settings.AccountUser
	}
	if name == "" {
		name = tr("账号")
	}
	ui.Row(c).FillWidth().Padding(8, sideInset, 10, sideInset).Gap(4).Shrink(0).AlignItems(ui.Center).Children(func() {
		b := ui.ButtonBase(c.Key("side-account")).Grow(1).MinWidth(0).Height(42).Padding(0, 8).Radius(8).Gap(10).
			AlignItems(ui.Center).Label(name).FocusRing(false)
		sideFill(c, b, false)
		b.Children(func() {
			avatar := ui.Box(c).Size(28, 28).Radius(14).Shrink(0).Center()
			if r := []rune(name); len(r) > 0 && a.signedIn() {
				avatar.Background(macAccent(t).Alpha(0.9)).Children(func() {
					ui.Text(c, strings.ToUpper(string(r[0]))).FontSize(12.5).FontWeight(600).TextColor(ui.RGB(255, 255, 255))
				})
			} else {
				avatar.Background(t.Text.Alpha(0.1)).Children(func() {
					sf(c, "person.fill", svgUser, 14).Color(t.TextMuted)
				})
			}
			ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
				head := name
				if note != "" {
					head += " · " + note
				}
				ui.Text(c, head).FontSize(13).FontWeight(500).SingleLine()
				ui.Text(c, "v"+shownVersion()).FontSize(11).TextColor(t.TextMuted).FontFeatures("tnum").SingleLine()
			})
		})
		b.PopoverMenuButton(func(m *ui.Menu) {
			ic := sideMenuIcons()
			if m.Item(tr("账号与设备")).Icon(ic.user).Chosen() {
				a.page, a.prefsTab = navPreferences, 1
			}
			if m.Item(tr("设置")).Icon(ic.gear).Shortcut(ui.Cmd, ui.KeyComma).Chosen() {
				a.page = navPreferences
			}
			m.Separator()
			if a.signedIn() {
				if m.Item(tr("退出登录")).Icon(ic.out).Chosen() {
					a.signOutAccount()
				}
			} else if m.Item(tr("登录…")).Icon(ic.in).Chosen() {
				a.openSignIn()
			}
		}, ui.PopoverMenuButtonOptions{
			At: ui.AnchorTopStart, Self: ui.AnchorBottomStart,
			Panel: func(p ui.Element) { p.Width(sidebarWidth - 2*sideInset).Radius(12) },
			Item:  func(it ui.Element) { it.Radius(7) },
		})
		gear := ui.ButtonBase(c.Key("side-prefs")).Size(32, 32).Radius(8).Shrink(0).Center().Label(tr("设置")).Tooltip(tr("设置") + " ⌘,").FocusRing(false)
		sideFill(c, gear, a.page == navPreferences)
		gear.Children(func() { sf(c, "gearshape", svgGear, 16).Color(t.Text.Alpha(0.75)) })
		if gear.Clicked() {
			a.page = navPreferences
		}
	})
}

// macPage is a page's scrolling column, centered and as wide as a page reads well.
func macPage(c *ui.Context, body func()) {
	ui.Scroll(c).Grow(1).Basis(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(12, 28, 32, 28).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(640).Gap(22).Children(body)
		})
	})
}

// foldHeader is a page section's heading, "∨ 电脑 5", that folds the section away.
func (a *App) foldHeader(c *ui.Context, key, title string, n int, trailing func()) bool {
	t := c.Theme()
	folded := a.sideFolded[key]
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		b := ui.ButtonBase(c.Key("fold-"+key)).Padding(2, 2).Gap(6).AlignItems(ui.Center).Label(title).FocusRing(false)
		b.Children(func() {
			chev, ic := "chevron.down", svgChevronDown
			if folded {
				chev, ic = "chevron.right", svgChevronRight
			}
			sf(c, chev, ic, 10).Color(t.TextMuted)
			ui.Text(c, title).FontSize(13).FontWeight(600)
			ui.Text(c, fmt.Sprint(n)).FontSize(12.5).TextColor(t.TextMuted)
		})
		if b.Clicked() {
			a.toggleFold(key)
		}
		ui.Spacer(c)
		if trailing != nil {
			trailing()
		}
	})
	return !folded
}

// renderMacAllDevices is 全部设备: this computer and the others under 电脑, the paired phones
// under 手机. A click on a computer connects to it.
func (a *App) renderMacAllDevices(c *ui.Context) {
	t := c.Theme()
	online, offline := a.sidebarComputers()
	macPage(c, func() {
		if a.failedMsg != "" && a.conn == nil && !a.connecting {
			ui.Row(c).FillWidth().Padding(10, 14).Gap(10).Radius(10).AlignItems(ui.Center).Background(t.Danger.Alpha(0.1)).Children(func() {
				ui.Text(c, a.failedMsg).FontSize(12.5).TextColor(t.Danger).Grow(1).MinWidth(0)
			})
		}
		if !a.signedIn() {
			ui.Row(c).FillWidth().Padding(12, 14).Gap(12).Radius(10).AlignItems(ui.Center).Background(macAccent(t).Alpha(0.1)).Children(func() {
				sf(c, "info.circle.fill", svgShield, 16).Color(macAccent(t))
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, tr("登录账号，自动看到你的其他电脑")).FontSize(13).FontWeight(600)
					ui.Text(c, tr("同一账号的电脑会自动出现在这里，连接时不用配对码。")).FontSize(12).TextColor(t.TextMuted)
				})
				if macButton(c.Key("all-signin"), tr("登录…"), false).Clicked() {
					a.openSignIn()
				}
			})
		}

		ui.Column(c).FillWidth().Gap(10).Children(func() {
			open := a.foldHeader(c, "all-pc", tr("电脑"), len(online)+len(offline)+1, func() {
				if macLink(c, "all-add", tr("添加电脑…")) {
					a.addOpen = true
				}
			})
			if !open {
				return
			}
			card := func(key string, body func(hovered bool), click func()) {
				b := ui.ButtonBase(c.Key(key)).FillWidth().MinHeight(52).Padding(8, 14).Gap(12).Radius(10).
					AlignItems(ui.Center).FocusRing(false)
				bg := macGroupFill(t)
				if b.Hovered() {
					bg = t.Text.Alpha(0.075)
				}
				b.Background(bg)
				b.Children(func() { body(b.Hovered()) })
				if b.Clicked() {
					click()
				}
			}
			// This computer, which phones connect to.
			card("all-self", func(bool) {
				computerBadge(c, false, true, 30)
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Text(c, hostDisplayName()).FontSize(13.5).FontWeight(500).SingleLine().Shrink(1).MinWidth(0)
						ui.Box(c).Padding(1, 5).Radius(4).Background(macAccent(t).Alpha(0.14)).Children(func() {
							ui.Text(c, tr("本机")).FontSize(10.5).FontWeight(600).TextColor(macAccent(t))
						})
					})
					sub := tr("手机连接：已关闭")
					if a.localHostOn {
						sub = tr("手机连接：已打开")
					}
					ui.Text(c, sub).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
				})
				sf(c, "chevron.right", svgChevronRight, 11).Color(t.TextMuted)
			}, func() { a.page = navHostSharing })
			row := func(sc sideComputer, reachable bool) {
				card("all-pc-"+sc.id+sc.ep, func(hovered bool) {
					computerBadge(c, sc.server, reachable, 30)
					status, col := a.computerStatus(c, sc, reachable)
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Text(c, sc.name).FontSize(13.5).FontWeight(500).SingleLine()
						ui.Text(c, status).FontSize(11.5).TextColor(col).SingleLine()
					})
					switch {
					case a.connecting && a.desiredEndpoint == sc.ep:
						ui.Spinner(c).Size(14, 14)
					case a.sideConnected(sc) || (reachable && hovered):
						label := tr("连接")
						if a.sideConnected(sc) {
							label = tr("打开")
						}
						ui.Text(c, label).FontSize(12.5).FontWeight(500).TextColor(macAccent(t))
						sf(c, "arrow.right", svgChevronRight, 11).Color(macAccent(t))
					}
				}, func() { a.openComputer(sc, reachable) })
			}
			for _, sc := range online {
				row(sc, true)
			}
			for _, sc := range offline {
				row(sc, false)
			}
		})

		a.renderAllDevicesSSH(c)

		ui.Column(c).FillWidth().Gap(10).Children(func() {
			n := 0
			if a.localHost != nil {
				n = len(a.localHost.TrustedPeers())
			}
			if !a.foldHeader(c, "all-phone", tr("手机"), n, nil) {
				return
			}
			if a.localHost == nil {
				groupedCard(c, func() {
					ui.Row(c).FillWidth().Padding(14, 14).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Text(c, tr("手机连接已关闭。在「开始协助」里打开后，这里会列出连过的手机。")).FontSize(12.5).TextColor(t.TextMuted).Grow(1).MinWidth(0)
						if macLink(c, "all-host", tr("开始协助")) {
							a.page = navHostSharing
						}
					})
				})
				return
			}
			a.renderMacPhones(c)
		})
	})
}

// hostDisplayName is this computer's name as others see it.
func hostDisplayName() string {
	if n, err := os.Hostname(); err == nil && n != "" {
		return strings.TrimSuffix(n, ".local")
	}
	if runtime.GOOS == "darwin" {
		return tr("这台 Mac")
	}
	return tr("这台电脑")
}

// renderMacConnecting is the main area while a computer is being connected to.
func (a *App) renderMacConnecting(c *ui.Context) {
	t := c.Theme()
	ui.Column(c).Grow(1).Basis(0).FillWidth().AlignItems(ui.Center).Justify(ui.Center).Padding(0, 40, 64, 40).Gap(12).Children(func() {
		ui.Spinner(c).Size(20, 20)
		ui.Text(c, tr("正在连接…")).FontSize(14).FontWeight(500)
		ui.Text(c, a.desiredEndpoint).FontSize(12).Font("monospace").TextColor(t.TextMuted)
		if macButton(c.Key("conn-cancel"), tr("取消"), false).Clicked() {
			a.disconnectRemote()
			a.page = navDevices
		}
	})
}

// renderMacHostPage is 开始协助: a card for this computer (whether phones may connect, its QR
// code and pairing code) and one for connecting to another computer by its address.
func (a *App) renderMacHostPage(c *ui.Context) {
	t := c.Theme()
	macPage(c, func() {
		groupedCard(c, func() {
			ui.Row(c).FillWidth().Padding(14, 16, 12, 16).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, tr("本机")).FontSize(15).FontWeight(600)
					ui.Text(c, tr("让手机连到这台电脑，查看和操作它的窗口")).FontSize(12).TextColor(t.TextMuted).SingleLine()
				})
				ui.Text(c, tr("允许手机连接")).FontSize(12.5).TextColor(t.TextMuted).Shrink(0)
				on := a.localHostOn
				if ui.Switch(c.Key("host-sw"), &on).Label(tr("允许手机连接")).Changed() {
					if on {
						a.startEmbeddedHost()
					} else {
						a.stopEmbeddedHost()
					}
				}
			})
			ui.Divider(c).Margin(0, 16, 0, 16)
			if a.localHost == nil {
				ui.Column(c).FillWidth().Padding(18, 16, 20, 16).Gap(6).Children(func() {
					if a.localHostErr != "" {
						ui.Text(c, a.localHostErr).FontSize(12.5).TextColor(t.Danger)
					}
					ui.Text(c, tr("已关闭。打开右边的开关，手机才能连到这台电脑；这台电脑仍然可以去连别的电脑。")).FontSize(12.5).TextColor(t.TextMuted)
				})
				return
			}
			a.renderMacPairBody(c)
		})

		groupedCard(c, func() {
			ui.Column(c).FillWidth().Padding(14, 16, 16, 16).Gap(12).Children(func() {
				ui.Column(c).FillWidth().Gap(2).Children(func() {
					ui.Text(c, tr("连接其他电脑")).FontSize(15).FontWeight(600)
					ui.Text(c, tr("输入那台电脑的地址，它要开着 AnyRemote。")).FontSize(12).TextColor(t.TextMuted)
				})
				ui.Column(c).FillWidth().Gap(6).Children(func() {
					ui.Text(c, tr("电脑地址")).FontSize(12).TextColor(t.TextMuted)
					ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						in := macField(c, ui.TextInput(c.Key("assist-ep"), &a.endpointInput).
							Autocorrect(false).Capitalize(ui.CapitalizeNone).Font("monospace").
							Placeholder("192.168.1.20").Label(tr("电脑地址"))).Height(30).Width(260)
						ep := strings.TrimSpace(a.endpointInput)
						if (macButton(c.Key("assist-go"), tr("连接"), ep != "").Clicked() || in.Submitted()) && ep != "" {
							a.selectedHostID = ep
							a.pinInput = ""
							a.connectToEndpoint(ep, "")
							a.page = navWindows
						}
					})
				})
				if macLink(c, "assist-nearby", tr("从附近的电脑里选…")) {
					a.addOpen = true
				}
			})
		})

		if a.localHost != nil {
			a.renderMacHostGateway(c)
		}
	})
}

// renderMacPairBody is the 本机 card's body: the QR code, and the pairing code to type instead.
func (a *App) renderMacPairBody(c *ui.Context) {
	t := c.Theme()
	link, ok := a.localPairingLink()
	code := a.localHost.PIN()
	exp := a.localHost.PINExpiresAt()
	ui.Row(c).FillWidth().Padding(16, 16, 16, 16).Gap(20).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Size(116, 116).Shrink(0).Padding(8).Radius(10).Background(ui.RGB(255, 255, 255)).Center().Children(func() {
			if !ok {
				ui.Text(c, tr("没有可用的网络地址")).FontSize(11.5).TextColor(ui.RGB(90, 90, 98))
			} else if bmp := a.pairingQRBitmap(link.URL()); bmp != nil {
				ui.Image(c, bmp).Fit(ui.Contain).Fill().Label(tr("配对二维码"))
			}
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(12).Children(func() {
			ui.Row(c).FillWidth().Gap(24).Children(func() {
				ui.Column(c).Gap(4).Shrink(0).Children(func() {
					ui.Text(c, tr("配对码")).FontSize(12).TextColor(t.TextMuted)
					ui.Text(c, code).Font("monospace").FontSize(24).FontWeight(600).LetterSpacing(1.5).Selectable()
					if !exp.IsZero() {
						ui.Textf(c, tr("%s 后自动换新"), formatCountdown(time.Until(exp))).FontSize(11).TextColor(t.TextMuted).FontFeatures("tnum")
					} else {
						ui.Text(c, tr("固定配对码")).FontSize(11).TextColor(t.TextMuted)
					}
				})
				ui.Column(c).Gap(4).Grow(1).MinWidth(0).Children(func() {
					ui.Text(c, tr("本机地址")).FontSize(12).TextColor(t.TextMuted)
					addr := tr("无")
					if len(link.LAN) > 0 {
						addr = link.LAN[0]
					}
					ui.Text(c, addr).Font("monospace").FontSize(14).SingleLine().TruncateMiddle().Selectable()
				})
			})
			ui.Text(c, tr("在手机上打开 AnyRemote，点「添加电脑」扫左边的二维码，或输入配对码。")).FontSize(12).TextColor(t.TextMuted)
			ui.Row(c).Gap(8).Children(func() {
				if macButton(c.Key("host-cp"), tr("复制配对码"), true).Clicked() {
					c.WriteClipboard(code)
					c.Toast(tr("已复制配对码"))
				}
				if macButton(c.Key("host-rot"), tr("换一个"), false).Clicked() {
					a.localHost.RotatePIN()
				}
			})
		})
	})
}
