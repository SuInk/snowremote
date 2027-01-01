package uiapp

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/ui"

	"anyremote/internal/protocol"
)

// MARK: - The phone layout
//
// A window too narrow for the sidebar is laid out as the iPhone app is (ios/SnowRemote/Views): three
// tabs, 电脑 · 工作台 · 设置, a centered title, computers as cards with their screen, and 工作台
// unifying windows, terminals, and SSH servers. What a remote window looks like once open is mobile_ux.go's.

const (
	phoneMaxWidth = 640 // pages stop growing here, centered
	phoneThumbW   = 150 // a computer's screen on its card, as on the iPhone
	phoneThumbH   = 86
)

// phoneTermOpen is whether 终端 shows a terminal rather than the list of them.
func (a *App) phoneTermOpen() bool {
	return a.page == navTerminals && (a.termWidget != nil || a.termConn != nil || a.termAwait != nil)
}

// phoneFullPage is whether the page is one opened from a tab that needs the whole height: a terminal.
func (a *App) phoneFullPage() bool { return a.page == navSSH || a.phoneTermOpen() }

// phoneBack goes from a page opened inside a tab back to the tab's own; nil on a tab's own page.
func (a *App) phoneBack() func() {
	to := func(pg navPage) func() { return func() { a.page = pg } }
	switch {
	case a.phoneTermOpen():
		return func() {
			a.closeActiveTermWidget()
			a.termAwait = nil
		}
	case a.page == navMessages:
		return to(navDevices)
	case a.page == navSSH:
		return to(navTerminals)
	case a.page == navAccount, a.page == navDeviceGroup, a.page == navHostSharing, a.page == navSSHCreds:
		return to(navPreferences)
	case a.page == navPreferences && a.prefsSub != "":
		up := ""
		if a.prefsSub == "tailnet-account" || a.prefsSub == "tailnet-add" {
			up = "tailscale"
		}
		return func() { a.prefsSub = up }
	}
	return nil
}

func (a *App) phoneTitle() string {
	switch a.page {
	case navDevices:
		return tr("电脑")
	case navTerminals:
		if a.phoneTermOpen() {
			return firstNonEmpty(a.activeTermName, tr("终端"))
		}
		return tr("工作台")
	case navSSH:
		if st := a.sshStore(); st != nil {
			if h, ok := st.Host(a.sshActive); ok {
				return h.Label()
			}
		}
		return "SSH"
	case navSSHCreds:
		return tr("凭证")
	case navHostSharing:
		return tr("手机和当前连接")
	case navAccount:
		return tr("账号")
	case navDeviceGroup:
		return tr("设备组")
	case navMessages:
		return tr("消息中心")
	case navPreferences:
		if name, ok := prefsSubTitles()[a.prefsSub]; ok {
			return name
		}
		return tr("设置")
	}
	return tr("工作台")
}

// renderPhoneBar is the bar atop a page: back where there is somewhere to go back to, the title in
// the middle of the window, and the page's own buttons.
func (a *App) renderPhoneBar(c *ui.Context, leftPad, rightInset float32) {
	ui.Row(c).Height(TitleBarHeight).Shrink(0).FillWidth().Padding(0, rightInset+10, 0, leftPad).Gap(4).
		AlignItems(ui.Center).DragWindow().Children(func() {
		ui.Row(c).Absolute().Left(leftPad + 40).Right(leftPad + 40).Top(0).Bottom(0).Center().Children(func() {
			ui.Text(c, a.phoneTitle()).FontSize(15.5).FontWeight(600).SingleLine().MinWidth(0)
		})
		if back := a.phoneBack(); back != nil && toolbarBackIcon(c) {
			back()
		}
		ui.Spacer(c)
		switch {
		case a.page == navDevices:
			if toolbarIconButton(c.Key("ph-messages"), "bell", svgMegaphone, a.messageLabel(), false).Clicked() {
				a.openMessages()
			}
			if toolbarIconButton(c.Key("ph-refresh"), "arrow.clockwise", svgRefresh, tr("刷新"), false).Clicked() {
				a.remotePeekAt = nil // their screens too
				a.peekAt = time.Time{}
				a.RefreshCurrentHost()
			}
			if toolbarIconButton(c.Key("ph-add-ssh"), "plus", svgPlus, tr("添加服务器"), false).Clicked() {
				a.editSSH("")
			}
		case a.phoneTermOpen() && a.activeTermID != "" && a.conn != nil:
			if toolbarIconButton(c.Key("ph-term-end"), "xmark.circle", svgClose, tr("结束这个终端"), false).Clicked() {
				a.endTerminal(a.activeTermID)
			}
		}
	})
}

func (a *App) endTerminal(id string) {
	if id == a.activeTermID {
		a.closeActiveTermWidget()
		a.termAwait = nil
	}
	if a.conn != nil {
		_ = a.conn.KillTerm(id)
	}
}

// MARK: Tab bar

func (a *App) renderGlassTabBar(c *ui.Context, bottomSafe float32) {
	t := c.Theme()
	wins, terms := a.windowsNeedingYou(), a.termsNeedingYou()
	tabs := []struct {
		pg     navPage
		sym    string
		svg    *ui.SVG
		label  string
		badge  int
		inside []navPage
	}{
		{navDevices, "laptopcomputer", svgLaptop, tr("电脑"), 0, nil},
		{navTerminals, "square.grid.2x2", svgGrid, tr("工作台"), wins + terms, []navPage{navWindows, navChat, navFiles, navPorts, navSSH}},
		{navPreferences, "gearshape", svgGear, tr("设置"), 0, []navPage{navAccount, navDeviceGroup, navHostSharing, navSSHCreds}},
	}
	winW, _ := c.Size()
	side := float32(16)
	if winW > 460 {
		side = (winW - 420) / 2 // a capsule, not a full-width bar, on wide windows
	}
	ui.Row(c).Absolute().Left(side).Right(side).Bottom(a.tabBarBottom(bottomSafe)).Height(tabBarHeight).
		Padding(5).Radius(tabBarHeight / 2).Material(glass.Glass{}).Children(func() {
		for _, tb := range tabs {
			tb := tb
			selected := a.page == tb.pg
			for _, pg := range tb.inside {
				selected = selected || a.page == pg
			}
			col := t.Text.Alpha(0.82)
			if selected {
				col = macAccent(t)
			}
			btn := ui.ButtonBase(c.Key("mtab-" + tb.label)).Grow(1).Basis(0).FillHeight().Radius(tabBarHeight/2 - 5).
				Center().Label(tb.label).Selected(selected).FocusRing(false)
			if selected {
				btn.Background(t.Text.Alpha(0.08))
			}
			btn.Children(func() {
				ui.Column(c).Center().Gap(2).Children(func() {
					ui.Box(c).Size(28, 22).Center().Children(func() {
						sf(c, tb.sym, tb.svg, 19).Color(col)
						if tb.badge > 0 {
							ui.Box(c).Absolute().Right(-9).Top(-4).Height(15).MinWidth(15).Padding(0, 4.5).Radius(7.5).Center().
								Background(ui.RGB(255, 59, 48)).Children(func() {
								ui.Textf(c, "%d", tb.badge).FontSize(10).Bold().TextColor(ui.RGB(255, 255, 255)).SingleLine()
							})
						}
					})
					ui.Text(c, tb.label).FontSize(10.5).FontWeight(600).TextColor(col).SingleLine()
				})
			})
			if btn.Clicked() {
				if selected { // the tab you are on: back to its own page
					if back := a.phoneBack(); back != nil {
						back()
					}
				}
				a.page = tb.pg
			}
		}
	})
}

// phonePage is a tab's scrolling page: a centered column that clears the tab bar.
func (a *App) phonePage(c *ui.Context, body func()) {
	_, _, bottomSafe, _ := c.SafeArea()
	ui.Scroll(c).Grow(1).Basis(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().MaxWidth(phoneMaxWidth).AlignSelf(ui.Center).
			Padding(8, 16, a.tabBarReserve(bottomSafe), 16).Gap(22).Children(body)
	})
}

// phoneActionRow is a list's last row, in the accent: 添加应用, 新建终端 and the like.
func phoneActionRow(c *ui.Context, key, sym string, ic *ui.SVG, label string) ui.Element {
	t := c.Theme()
	b := ui.ButtonBase(c.Key(key)).FillWidth().MinHeight(48).Padding(10, 16).Gap(14).AlignItems(ui.Center).
		Justify(ui.Start).Label(label).FocusRing(false)
	if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	b.Children(func() {
		ui.Box(c).Size(34, 22).Shrink(0).Center().Children(func() { sf(c, sym, ic, 18).Color(macAccent(t)) })
		ui.Text(c, label).FontSize(15).TextColor(macAccent(t)).SingleLine()
	})
	return b
}

func phoneRowDivider(c *ui.Context) { ui.Divider(c).Margin(0, 0, 0, 64) }

// phoneComputerHeader is a computer's section header: a dot, its name, and how it is.
func phoneComputerHeader(c *ui.Context, name, state string, on bool) {
	t := c.Theme()
	dot, col := t.TextMuted.Alpha(0.5), t.TextMuted
	if on {
		dot, col = ui.RGB(48, 209, 88), t.Success
	}
	ui.Row(c).FillWidth().Padding(0, 16).Gap(7).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Size(7, 7).Radius(3.5).Shrink(0).Background(dot)
		sf(c, "laptopcomputer", svgLaptop, 13).Color(t.TextMuted)
		ui.Text(c, name).FontSize(14).FontWeight(600).SingleLine().Grow(1).MinWidth(0)
		ui.Text(c, state).FontSize(12).FontWeight(500).TextColor(col).SingleLine()
	})
}

// phoneFold is a section's title that folds it; it reports whether the section is open.
func (a *App) phoneFold(c *ui.Context, key, title string, busy bool) bool {
	t := c.Theme()
	b := ui.ButtonBase(c.Key("fold-"+key)).AlignSelf(ui.Start).Padding(2, 4).Gap(6).AlignItems(ui.Center).Label(title).FocusRing(false)
	open := !a.sideFolded[key]
	b.Children(func() {
		ui.Text(c, title).FontSize(14).FontWeight(600).TextColor(t.TextMuted)
		if busy {
			ui.Spinner(c).Size(12, 12)
			return
		}
		sym, ic := "chevron.down", svgChevronDown
		if !open {
			sym, ic = "chevron.right", svgChevronRight
		}
		sf(c, sym, ic, 10).Color(t.TextMuted)
	})
	if b.Clicked() {
		a.toggleFold(key)
	}
	return open
}

// MARK: 电脑

// renderPhoneComputers is the 电脑 tab: every computer as a card with its screen.
func (a *App) renderPhoneComputers(c *ui.Context) {
	a.phonePage(c, func() { a.renderComputerCards(c) })
}

func (a *App) renderComputerCards(c *ui.Context) {
	t := c.Theme()
	online := a.sidebarComputers()
	offline := a.offlineSidebarComputers(online)
	a.failShown = false
	a.renderTailnetLoginCard(c)

	ui.Column(c).FillWidth().Gap(10).Children(func() {
		if a.phoneFold(c, "ph-online", fmt.Sprintf(tr("在线 %d"), len(online)), len(online) == 0) {
			for _, sc := range online {
				a.renderComputerCard(c, sideDevice{key: pcKey(sc), kind: devPC, name: sc.name, pc: sc})
			}
			if len(online) == 0 {
				ui.Text(c, tr("正在搜索附近的电脑…")).FontSize(12.5).TextColor(t.TextMuted).Padding(0, 4)
			}
		}
		// A failure no card owns (an address typed in): under the list.
		if a.failedMsg != "" && !a.failShown && !a.connecting && a.conn == nil {
			ui.Text(c, a.failedMsg).FontSize(12.5).TextColor(t.Danger).Padding(0, 4)
		}
		a.renderFailedFeedback(c)
	})
	a.renderPhoneSSH(c)
	if len(offline) > 0 {
		ui.Column(c).FillWidth().Gap(10).Children(func() {
			if a.phoneFold(c, "ph-offline", fmt.Sprintf(tr("离线 %d"), len(offline)), false) {
				for _, off := range offline {
					a.renderComputerCard(c, sideDevice{key: "off:" + off.DeviceID, kind: devOffline,
						name: firstNonEmpty(off.DeviceName, off.DeviceID), offline: off})
				}
			}
		})
	}
}

// renderComputerCard is one computer: its screen flush on the left, its name and how it is reached.
// A click goes into its desktop, connecting first when needed; a right click has the rest.
func (a *App) renderComputerCard(c *ui.Context, d sideDevice) {
	t := c.Theme()
	off := d.kind == devOffline
	connected := !off && a.sideConnected(d.pc) && a.conn != nil
	dialing := !off && a.connecting && a.desiredEndpoint == d.pc.ep
	var still *ui.Bitmap
	if off {
		still = a.wallpaperOf(d.offline.DeviceID)
	}
	badge, badgeCol := "", ui.RGB(48, 209, 88)
	if !off {
		still = a.previewOf(d.pc)
		switch {
		case connected:
			a.maybeRequestScreenPeek(peekMinWidth)
			badge = tr("已连接")
		case dialing:
			badge, badgeCol = tr("连接中"), ui.RGB(255, 159, 10)
		default:
			a.maybeRemotePeek(d.pc, peekMinWidth)
			badge = tr("在线")
		}
	}
	sub, col := a.deviceRowMeta(c, d)
	if col != t.Danger && col != t.Warning {
		col = t.TextMuted
	}
	if on := tr("在线 · "); strings.HasPrefix(sub, on) {
		sub = strings.TrimPrefix(sub, on) // the badge says 在线
	}

	card := ui.ButtonBase(c.Key("pc-" + d.key)).FillWidth().Radius(12).Clip().Gap(14).AlignItems(ui.Center).
		Background(t.Surface).Label(d.name).FocusRing(false)
	if card.Hovered() && !off {
		card.Background(t.SurfaceHover)
	}
	card.ContextMenu(func(m *ui.Menu) {
		if off {
			if _, ok := a.removalOf(d); !ok {
				m.Item(tr("离线")).Disabled(true)
				return
			}
		}
		a.buildDeviceMenu(c, m, d)
	})
	card.Children(func() {
		ui.Box(c).Size(phoneThumbW, phoneThumbH).Shrink(0).Clip().Children(func() {
			if still != nil {
				ui.Image(c, still).Fill().Fit(ui.Cover).Label(d.name)
			} else {
				from, to := ui.RGB(64, 115, 217), ui.RGB(115, 77, 204)
				if off {
					from, to = t.Text.Alpha(0.10), t.Text.Alpha(0.16)
				}
				sym, ic := deviceSymbol(d)
				ui.Box(c).Fill().Center().Gradient(from, to, 135).Children(func() {
					sf(c, sym, ic, 24).Color(ui.RGBA(255, 255, 255, 0.85))
				})
			}
			if badge != "" {
				ui.Row(c).Absolute().Left(6).Top(6).Height(17).Padding(0, 7).Gap(4).Radius(8.5).AlignItems(ui.Center).
					Background(ui.RGBA(0, 0, 0, 0.55)).Children(func() {
					ui.Box(c).Size(6, 6).Radius(3).Background(badgeCol)
					ui.Text(c, badge).FontSize(10).FontWeight(600).TextColor(ui.RGB(255, 255, 255)).SingleLine()
				})
			}
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
			name := ui.Text(c, d.name).FontSize(16).FontWeight(600).SingleLine()
			if off {
				name.TextColor(t.TextMuted)
			}
			ui.Text(c, sub).FontSize(13).TextColor(col).FontFeatures("tnum").SingleLine()
		})
		ui.Row(c).Shrink(0).Padding(0, 16, 0, 0).Children(func() {
			switch {
			case dialing:
				ui.Spinner(c).Size(14, 14)
			case !off:
				sf(c, "chevron.right", svgChevronRight, 12).Color(t.TextMuted)
			}
		})
	})
	if card.Clicked() && !off && !dialing {
		a.enterComputer(d.pc)
	}
}

// enterComputer goes into a computer's desktop, or to its terminals when it has no screen.
func (a *App) enterComputer(pc sideComputer) {
	if a.sideConnected(pc) && a.conn != nil {
		switch {
		case pc.server || len(a.snapshot.Displays) == 0:
			a.page = navTerminals
		case a.snapshot.Host.ScreenLocked && !a.snapshot.Host.SessionDisconnected:
			a.page, a.wantDesktop = navWindows, true // where it is unlocked
		default:
			a.openChosenDesktop(a.settings.ViewOnly)
		}
		return
	}
	a.connectComputer(pc)
	a.wantStayOnDevice = true
	if pc.server {
		a.page = navTerminals
		return
	}
	a.wantDesktop = true
}

// connectComputer connects to a computer and stays on the page.
func (a *App) connectComputer(pc sideComputer) {
	a.wantDesktop = false
	a.selectedHostID, a.endpointInput = pc.ep, pc.ep
	a.stopPeek(pc.id)
	eps := pc.eps
	if len(eps) == 0 {
		eps = []string{pc.ep}
	}
	a.connectToEndpoints(eps)
}

// renderPhoneSSH lists the SSH servers, when there are any.
func (a *App) renderPhoneSSH(c *ui.Context) {
	t := c.Theme()
	hosts := a.sshHosts()
	if len(hosts) == 0 {
		return
	}
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		sectionHeader(c, tr("服务器"), "")
		groupedCard(c, func() {
			for i, h := range hosts {
				h := h
				if i > 0 {
					phoneRowDivider(c)
				}
				b := ui.ButtonBase(c.Key("ph-ssh-" + h.ID)).FillWidth().Label(h.DisplayLabel()).FocusRing(false)
				if b.Hovered() {
					b.Background(t.SurfaceHover)
				}
				b.ContextMenu(func(m *ui.Menu) {
					if m.Item(tr("编辑…")).Chosen() {
						a.editSSH(h.ID)
					}
				})
				b.Children(func() {
					sub := tr(h.Summary())
					if a.sshOpen(h.ID) {
						sub = tr("已连接") + " · " + sub
					}
					a.deviceRowBody(c, "server.rack", svgServer, h.DisplayLabel(), sub, func() {
						sf(c, "chevron.right", svgChevronRight, 12).Color(t.TextMuted)
					})
				})
				if b.Clicked() {
					a.openSSH(h.ID)
				}
			}
		})
	})
}

// MARK: 工作台

// renderPhoneWorkspace is the unified 工作台 tab: a terminal once one is open; otherwise a single
// page combining windows/apps, terminals, and SSH servers, matching iOS and Android.
func (a *App) renderPhoneWorkspace(c *ui.Context) {
	if a.termAwait != nil {
		if a.conn != nil && time.Since(a.termAwaitAt) < 5*time.Second {
			a.ensureDefaultTerminal() // opens the new one once the computer lists it
			c.AnimationFrame()
		} else {
			a.termAwait = nil
		}
	}
	if a.phoneTermOpen() {
		a.renderTerminalView(c)
		return
	}
	online := a.sidebarComputers()
	a.syncPeeks(online)
	a.maybeRequestThumbnails()
	a.phonePage(c, func() {
		ui.SearchField(c, &a.searchQuery).Placeholder(tr("搜索应用、窗口或终端")).FillWidth()
		a.renderWindowsNotices(c)
		q := strings.ToLower(strings.TrimSpace(a.searchQuery))

		comps := a.homeComputers()
		var urgentWins []appWinItem
		urgentWinIDs := map[uint32]bool{}
		if a.conn != nil && len(comps) > 0 {
			for _, it := range homeWindows(comps[0], q, func(protocol.AppEntry) bool { return true }) {
				if a.windowShown(*it.win).needsYou() {
					urgentWins = append(urgentWins, it)
					urgentWinIDs[it.win.WindowID] = true
				}
			}
		}

		var urgentTerms, calmTerms []protocol.TermSessionInfo
		if a.conn != nil {
			for _, s := range a.snapshot.Sessions {
				if !s.Running {
					continue
				}
				name := firstNonEmpty(s.Title, tr("终端"))
				if q != "" && !strings.Contains(strings.ToLower(name), q) && !strings.Contains(strings.ToLower(a.hostDisplayName()), q) {
					continue
				}
				if a.termShown(s).needsYou() {
					urgentTerms = append(urgentTerms, s)
				} else {
					calmTerms = append(calmTerms, s)
				}
			}
		}

		if len(urgentWins)+len(urgentTerms) > 0 {
			ui.Column(c).FillWidth().Gap(8).Children(func() {
				sectionHeader(c, tr("等你处理"), "")
				groupedCard(c, func() {
					n := 0
					for _, it := range urgentWins {
						if n > 0 {
							phoneRowDivider(c)
						}
						a.renderPhoneWindowRow(c, comps[0], it, false)
						n++
					}
					for _, s := range urgentTerms {
						if n > 0 {
							phoneRowDivider(c)
						}
						a.renderPhoneTermRow(c, s)
						n++
					}
				})
			})
		}

		// Keep the connection actions available before and after a window preview arrives.
		pending := make(map[string]sideComputer)
		if q == "" {
			for _, sc := range online {
				if !sc.server && !a.sideConnected(sc) {
					pending[sc.id] = sc
				}
			}
		}
		found := len(urgentWins) + len(urgentTerms) + len(calmTerms)
		for _, hc := range comps {
			hc := hc
			sc, canConnect := pending[hc.id]
			delete(pending, hc.id)
			wins := homeWindows(hc, q, func(app protocol.AppEntry) bool { return q != "" || a.onHome(app) })
			if hc.main {
				kept := wins[:0]
				for _, it := range wins {
					if !urgentWinIDs[it.win.WindowID] {
						kept = append(kept, it)
					}
				}
				wins = kept
			} else {
				var ids []uint32
				for _, it := range wins {
					if !it.win.Minimized {
						ids = append(ids, it.win.WindowID)
					}
				}
				a.maybeRequestPeekThumbnails(hc.peek, ids)
			}
			found += len(wins)
			hasTerms := hc.main && a.conn != nil
			if q != "" && len(wins) == 0 && (!hasTerms || len(calmTerms) == 0) {
				continue
			}
			ui.Column(c.Key("ph-ws-" + hc.id)).FillWidth().Gap(8).Children(func() {
				state := tr("在线")
				if hc.main {
					state = tr("已连接")
				}
				phoneComputerHeader(c, hc.name, state, true)
				groupedCard(c, func() {
					rows := 0
					for i, it := range wins {
						extra := i > 0 && wins[i-1].app.ID == it.app.ID
						if rows > 0 {
							phoneRowDivider(c)
						}
						a.renderPhoneWindowRow(c, hc, it, extra)
						rows++
					}
					if hasTerms {
						for _, s := range calmTerms {
							if rows > 0 {
								phoneRowDivider(c)
							}
							a.renderPhoneTermRow(c, s)
							rows++
						}
					}
					if q != "" {
						return
					}
					if rows > 0 {
						phoneRowDivider(c)
					}
					phoneActionRow(c, "ph-win-add-"+hc.id, "plus.circle", svgPlus, tr("添加应用")).
						Menu(func(m *ui.Menu) { a.buildHomeAppsMenu(m, []homeComputer{hc}) })
					if hasTerms {
						phoneRowDivider(c)
						phoneActionRow(c, "ph-term-new", "apple.terminal", svgTerminal, tr("新建终端")).Menu(func(m *ui.Menu) {
							if m.Item(tr("终端（Shell）")).Chosen() {
								a.createAndOpenTerm("shell", tr("终端"))
							}
							for _, app := range a.snapshot.Apps {
								if app.InstalledCLI && app.Category != protocol.CategoryTerminal && m.Item(app.Name).Chosen() {
									a.createAndOpenTerm(app.ID, app.Name)
								}
							}
						})
					} else if canConnect {
						phoneRowDivider(c)
						a.renderPhoneConnectRows(c, "ph-ws-", sc, a.settings.LastTerminals[sc.id])
					}
				})
				if hasTerms && len(calmTerms)+len(urgentTerms) == 0 && len(wins) == 0 {
					ui.Text(c, tr("断开后，终端继续运行")).FontSize(12.5).
						TextColor(c.Theme().TextMuted).Padding(0, 16)
				}
			})
		}

		for _, sc := range online {
			if _, ok := pending[sc.id]; !ok {
				continue
			}
			a.renderPhoneConnectSection(c, "ph-ws-", sc, a.settings.LastTerminals[sc.id])
		}

		if q == "" {
			a.renderPhoneSSH(c)
			ui.Column(c).FillWidth().Gap(8).Children(func() {
				groupedCard(c, func() {
					if phoneActionRow(c, "ph-term-ssh", "server.rack", svgServer, tr("添加服务器")).Clicked() {
						a.editSSH("")
					}
				})
				ui.Text(c, tr("没装 SnowRemote 的电脑和服务器")).FontSize(12.5).
					TextColor(c.Theme().TextMuted).Padding(0, 16)
			})
		} else if found == 0 {
			ui.Text(c, tr("没有匹配的应用或终端")).FontSize(13).TextColor(c.Theme().TextMuted).TextAlign(ui.Center).FillWidth().Padding(24, 16)
		}
	})
}

// MARK: 窗口

// renderPhoneWindows is the 窗口 tab: what waits for you on top, then a section per computer with the
// apps put on the page, a row an app with its other windows under it.
func (a *App) renderPhoneWindows(c *ui.Context) {
	online := a.sidebarComputers()
	a.syncPeeks(online)
	a.maybeRequestThumbnails()
	a.phonePage(c, func() {
		if a.conn == nil && len(online) == 0 {
			a.renderComputerCards(c)
			return
		}
		comps := a.homeComputers()
		listed := map[string]bool{}
		ui.SearchField(c, &a.searchQuery).Placeholder(tr("搜索应用或窗口标题")).FillWidth()
		a.renderWindowsNotices(c)
		q := strings.ToLower(strings.TrimSpace(a.searchQuery))

		var urgent []appWinItem
		urgentIDs := map[uint32]bool{}
		if a.conn != nil {
			for _, it := range homeWindows(comps[0], q, func(protocol.AppEntry) bool { return true }) {
				if a.windowShown(*it.win).needsYou() {
					urgent = append(urgent, it)
					urgentIDs[it.win.WindowID] = true
				}
			}
		}
		if len(urgent) > 0 {
			ui.Column(c).FillWidth().Gap(8).Children(func() {
				sectionHeader(c, tr("等你处理"), "")
				groupedCard(c, func() {
					for i, it := range urgent {
						if i > 0 {
							phoneRowDivider(c)
						}
						a.renderPhoneWindowRow(c, comps[0], it, false)
					}
				})
			})
		}

		found := len(urgent)
		for _, hc := range comps {
			hc := hc
			listed[hc.id] = true
			// A search looks through every app, not only the ones on the page.
			wins := homeWindows(hc, q, func(app protocol.AppEntry) bool { return q != "" || a.onHome(app) })
			if hc.main {
				kept := wins[:0]
				for _, it := range wins {
					if !urgentIDs[it.win.WindowID] {
						kept = append(kept, it)
					}
				}
				wins = kept
			} else {
				var ids []uint32
				for _, it := range wins {
					if !it.win.Minimized {
						ids = append(ids, it.win.WindowID)
					}
				}
				a.maybeRequestPeekThumbnails(hc.peek, ids)
			}
			found += len(wins)
			if q != "" && len(wins) == 0 {
				continue
			}
			ui.Column(c.Key("ph-win-" + hc.id)).FillWidth().Gap(8).Children(func() {
				state := tr("在线")
				if hc.main {
					state = tr("已连接")
				}
				phoneComputerHeader(c, hc.name, state, true)
				groupedCard(c, func() {
					for i, it := range wins {
						extra := i > 0 && wins[i-1].app.ID == it.app.ID
						if i > 0 {
							phoneRowDivider(c)
						}
						a.renderPhoneWindowRow(c, hc, it, extra)
					}
					if q != "" {
						return
					}
					if len(wins) > 0 {
						phoneRowDivider(c)
					}
					phoneActionRow(c, "ph-win-add-"+hc.id, "plus.circle", svgPlus, tr("添加应用")).
						Menu(func(m *ui.Menu) { a.buildHomeAppsMenu(m, []homeComputer{hc}) })
				})
			})
		}
		// Computers whose windows aren't known: one click from them.
		for _, sc := range online {
			sc := sc
			if q != "" || listed[sc.id] || a.sideConnected(sc) || sc.server {
				continue
			}
			a.renderPhoneConnectSection(c, "ph-win-", sc, nil)
		}
		if q != "" && found == 0 {
			ui.Text(c, tr("没有匹配的应用或窗口")).FontSize(13).TextColor(c.Theme().TextMuted).TextAlign(ui.Center).FillWidth().Padding(24, 16)
		}
	})
}

// renderPhoneConnectSection is a computer that isn't connected: its terminals from last time (on 终端),
// and a row that connects to it.
func (a *App) renderPhoneConnectSection(c *ui.Context, key string, sc sideComputer, terms []SavedTerminal) {
	t := c.Theme()
	ui.Column(c.Key(key + sc.id + sc.ep)).FillWidth().Gap(8).Children(func() {
		phoneComputerHeader(c, sc.name, tr("在线"), true)
		groupedCard(c, func() {
			a.renderPhoneConnectRows(c, key, sc, terms)
		})
		if f := a.failureAt(sc.ep); f != "" {
			ui.Text(c, f).FontSize(12.5).TextColor(t.Danger).Padding(0, 16)
		}
	})
}

func (a *App) renderPhoneConnectRows(c *ui.Context, key string, sc sideComputer, terms []SavedTerminal) {
	for _, s := range terms {
		a.renderSavedTermRow(c, sc, s)
		phoneRowDivider(c)
	}
	label := tr("连接")
	if a.connecting && a.desiredEndpoint == sc.ep {
		label = tr("正在连接…")
	}
	if phoneActionRow(c, key+"go-"+sc.id, "bolt.horizontal", svgBolt, label).Clicked() {
		a.connectComputer(sc)
	}
}

// renderPhoneWindowRow is one window: its app's icon and name, the title beneath, what its AI is
// doing and a small still. extra is one more window of the app in the row above: its title only.
func (a *App) renderPhoneWindowRow(c *ui.Context, hc homeComputer, it appWinItem, extra bool) {
	t := c.Theme()
	win, app := *it.win, it.app
	sub := homeWindowSubtitle(app, win)
	row := ui.ButtonBase(c.Key(fmt.Sprintf("wrow-%s-%d", hc.id, win.WindowID))).FillWidth().MinHeight(macOr(0, 48)).
		Padding(9, 16).Gap(14).AlignItems(ui.Center).Label(app.Name + " " + sub).FocusRing(false)
	if row.Hovered() {
		row.Background(t.SurfaceHover)
	}
	row.ContextMenu(func(m *ui.Menu) {
		if hc.main {
			a.buildWindowActionMenu(m, app, win)
			m.Separator()
		}
		if on := a.onHome(app); on && m.Item(tr("从窗口页移除")).Chosen() {
			a.setOnHome(app, false)
		} else if !on && m.Item(tr("添加到窗口页")).Chosen() {
			a.setOnHome(app, true)
		}
	})
	thumbs := a.thumbs
	if hc.peek != nil {
		thumbs = hc.peek.thumbs
	}
	row.Children(func() {
		if extra {
			ui.Box(c).Size(34, 1).Shrink(0)
			ui.Text(c, sub).FontSize(13.5).TextColor(t.TextMuted).SingleLine().Grow(1).MinWidth(0)
		} else {
			a.renderAppIcon(c, app, 34)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, app.Name).FontSize(15.5).FontWeight(600).SingleLine()
				ui.Text(c, sub).FontSize(13).TextColor(t.TextMuted).SingleLine()
			})
		}
		if hc.main {
			if st := a.windowShown(win); st != aiNone && st != aiIdle {
				aiBadge(c, st)
			}
		}
		if bmp := thumbs[win.WindowID]; bmp != nil && !win.Minimized {
			ui.Image(c, bmp).Size(64, 40).Shrink(0).Radius(6).Clip().Fit(ui.Cover).ObjectPosition(0.5, 0).Label(app.Name + tr(" 窗口预览"))
		} else {
			sf(c, "chevron.right", svgChevronRight, 12).Color(t.TextMuted)
		}
	})
	if row.Clicked() {
		if hc.main {
			a.openWindowStream(win)
		} else {
			a.openHomeWindow(hc, win, false)
		}
	}
}

// MARK: 终端

// renderPhoneTerminals is the 终端 tab: a terminal once one is open; else what waits for you, then a
// section per computer with its terminals, and the SSH servers.
func (a *App) renderPhoneTerminals(c *ui.Context) {
	if a.termAwait != nil {
		if a.conn != nil && time.Since(a.termAwaitAt) < 5*time.Second {
			a.ensureDefaultTerminal() // opens the new one once the computer lists it
			c.AnimationFrame()
		} else {
			a.termAwait = nil
		}
	}
	if a.phoneTermOpen() {
		a.renderTerminalView(c)
		return
	}
	online := a.sidebarComputers()
	a.phonePage(c, func() {
		var urgent, calm []protocol.TermSessionInfo
		if a.conn != nil {
			for _, s := range a.snapshot.Sessions {
				switch {
				case !s.Running:
				case a.termShown(s).needsYou():
					urgent = append(urgent, s)
				default:
					calm = append(calm, s)
				}
			}
		}
		if len(urgent) > 0 {
			ui.Column(c).FillWidth().Gap(8).Children(func() {
				sectionHeader(c, tr("等你处理"), "")
				groupedCard(c, func() {
					for i, s := range urgent {
						if i > 0 {
							phoneRowDivider(c)
						}
						a.renderPhoneTermRow(c, s)
					}
				})
			})
		}
		if a.conn != nil {
			ui.Column(c).FillWidth().Gap(8).Children(func() {
				phoneComputerHeader(c, a.hostDisplayName(), tr("已连接"), true)
				groupedCard(c, func() {
					for _, s := range calm {
						a.renderPhoneTermRow(c, s)
						phoneRowDivider(c)
					}
					phoneActionRow(c, "ph-term-new", "plus.circle", svgPlus, tr("新建终端")).Menu(func(m *ui.Menu) {
						if m.Item(tr("终端（Shell）")).Chosen() {
							a.createAndOpenTerm("shell", tr("终端"))
						}
						for _, app := range a.snapshot.Apps {
							if app.InstalledCLI && app.Category != protocol.CategoryTerminal && m.Item(app.Name).Chosen() {
								a.createAndOpenTerm(app.ID, app.Name)
							}
						}
					})
				})
				if len(calm)+len(urgent) == 0 {
					ui.Text(c, tr("断开后，终端继续运行")).FontSize(12.5).
						TextColor(c.Theme().TextMuted).Padding(0, 16)
				}
			})
		}
		for _, sc := range online {
			if !a.sideConnected(sc) {
				a.renderPhoneConnectSection(c, "ph-term-", sc, a.settings.LastTerminals[sc.id])
			}
		}
		a.renderPhoneSSH(c)
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			groupedCard(c, func() {
				if phoneActionRow(c, "ph-term-ssh", "server.rack", svgServer, tr("添加服务器")).Clicked() {
					a.editSSH("")
				}
			})
			ui.Text(c, tr("没装 SnowRemote 的电脑和服务器")).FontSize(12.5).
				TextColor(c.Theme().TextMuted).Padding(0, 16)
		})
	})
}

// renderPhoneTermRow is one of the connected computer's terminals.
func (a *App) renderPhoneTermRow(c *ui.Context, s protocol.TermSessionInfo) {
	t := c.Theme()
	title := firstNonEmpty(s.Title, s.Command, tr("终端"))
	b := ui.ButtonBase(c.Key("ph-term-"+s.SessionID)).FillWidth().MinHeight(54).Padding(9, 16).Gap(14).
		AlignItems(ui.Center).Label(title).FocusRing(false)
	if b.Hovered() {
		b.Background(t.SurfaceHover)
	}
	b.ContextMenu(func(m *ui.Menu) {
		if m.Item(tr("结束这个终端")).Danger().Chosen() {
			a.endTerminal(s.SessionID)
		}
	})
	b.Children(func() {
		ui.Box(c).Size(34, 24).Shrink(0).Center().Children(func() {
			sf(c, "apple.terminal", svgTerminal, 20).Color(macAccent(t))
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, title).FontSize(15.5).SingleLine()
			ui.Text(c, termDoing(s)).FontSize(13).TextColor(t.TextMuted).SingleLine()
		})
		if st := a.termShown(s); st != aiNone && st != aiIdle {
			aiBadge(c, st)
		}
		sf(c, "chevron.right", svgChevronRight, 12).Color(t.TextMuted)
	})
	if b.Clicked() {
		a.attachRemoteTerm(s.SessionID, title)
	}
}

// MARK: 设置 › 手机

// renderPhonesSection is the phones this Mac knows, each with 移除: in the sidebar layout they are
// under 全部设备.
func (a *App) renderPhonesSection(c *ui.Context) {
	phones := a.myPhones()
	if len(phones) == 0 {
		return
	}
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		sectionHeader(c, tr("手机"), "")
		groupedCard(c, func() {
			for i, p := range phones {
				if i > 0 {
					phoneRowDivider(c)
				}
				d := sideDevice{key: "phone:" + firstNonEmpty(p.id, p.name), kind: devPhone, name: p.name, phone: p}
				a.deviceRow(c, "ph-"+d.key, "iphone", svgPhone, p.name, firstNonEmpty(p.status, tr("手机")), func() {
					if _, ok := a.removalOf(d); ok && pillButton(c.Key("ph-rm-"+d.key), tr("移除…"), false, 32).Clicked() {
						a.askRemoveDevice(d)
					}
				})
			}
		})
	})
}
