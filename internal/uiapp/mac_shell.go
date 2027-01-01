package uiapp

import (
	"fmt"
	"runtime"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/protocol"
)

// thisMacLabel names this computer on the sidebar row that lets a phone in.
func thisMacLabel() string {
	if runtime.GOOS == "darwin" {
		return tr("让手机连到这台 Mac")
	}
	return tr("让手机连到这台电脑")
}

// macSegment is a small segmented control; it returns the index clicked, or -1.
func macSegment(c *ui.Context, key string, labels []string, sel int, w float32) int {
	t := c.Theme()
	clicked := -1
	ui.Row(c.Key(key)).Padding(2).Gap(2).Radius(8).Background(t.Text.Alpha(0.07)).Shrink(0).Children(func() {
		for i, l := range labels {
			on := i == sel
			b := ui.ButtonBase(c.Key(fmt.Sprintf("%s-%d", key, i))).Width(w).Height(24).Radius(6).Center().Label(l).Selected(on).FocusRing(false)
			if on {
				b.Background(t.Text.Alpha(0.14))
			} else if b.Hovered() {
				b.Background(t.Text.Alpha(0.05))
			}
			b.Children(func() {
				col := t.Text.Alpha(0.7)
				if on {
					col = t.Text
				}
				txt := ui.Text(c, l).FontSize(12.5).TextColor(col).SingleLine()
				if on {
					txt.FontWeight(600)
				}
			})
			if b.Clicked() {
				clicked = i
			}
		}
	})
	return clicked
}

// macSelect is a drop-down of labels, showing the one at sel; it returns the index chosen, or -1.
// A width of 0 fills the row.
// Choices of a setting are drop-downs; macSegment stays for switching views.
func macSelect(c *ui.Context, key string, labels []string, sel int, w float32) int {
	t := c.Theme()
	cur := sel
	s := ui.SelectBase(c.Key(key), &cur)
	trig := s.Trigger
	if w > 0 {
		trig.Width(w)
	} else {
		trig.FillWidth()
	}
	trig.Height(26).Padding(0, 8, 0, 10).Radius(7).Gap(6).AlignItems(ui.Center).
		Background(macButtonFill(t, trig.Hovered() || s.Open())).FocusRing(false)
	shown := ""
	if sel >= 0 && sel < len(labels) {
		shown = labels[sel]
	}
	trig.Label(shown).Children(func() {
		ui.Text(c, shown).FontSize(12.5).SingleLine().Grow(1).MinWidth(0)
		sf(c, "chevron.down", svgChevronDown, 9.5).Color(t.TextMuted)
	})
	s.Popup(func(panel ui.Element) {
		bg := ui.Hex("#2C2C2F")
		if !t.Dark {
			bg = ui.Hex("#FFFFFF")
		}
		panel.MinWidth(w).Padding(4).Radius(8).Background(bg).Border(1, t.Text.Alpha(0.12)).Shadow(0, 6, 18, 0, ui.RGBA(0, 0, 0, 0.28))
		for i, l := range labels {
			it := s.Item(i).FillWidth().Height(26).Padding(0, 10, 0, 6).Radius(5).Gap(6).AlignItems(ui.Center)
			hi := it.Highlighted()
			if hi {
				it.Background(macAccent(t))
			}
			it.Children(func() {
				ui.Box(c).Size(12, 12).Shrink(0).Center().Children(func() {
					if i == sel {
						col := t.Text
						if hi {
							col = ui.RGB(255, 255, 255)
						}
						sf(c, "checkmark", svgCheck, 10).Color(col)
					}
				})
				col := t.Text
				if hi {
					col = ui.RGB(255, 255, 255)
				}
				ui.Text(c, l).FontSize(12.5).TextColor(col).SingleLine()
			})
		}
	})
	if cur != sel {
		return cur
	}
	return -1
}

// macDialog is a sheet over the window: 440 wide, the window's own surface, a title and a note.
func macDialog(c *ui.Context, open *bool, title, note string, body func()) {
	macSheet(c, open, 440, func() {
		t := c.Theme()
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			ui.Text(c, title).FontSize(15).FontWeight(600)
			if note != "" {
				ui.Text(c, note).FontSize(12.5).LineHeight(1.45).TextColor(t.TextMuted)
			}
		})
		body()
	})
}

// macSheet is macDialog's panel without a title: w wide, body inside.
func macSheet(c *ui.Context, open *bool, w float32, body func()) {
	t := c.Theme()
	ui.DialogBase(c, open, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.42))
		bg := ui.Hex("#2A2A2D")
		if !t.Dark {
			bg = ui.Hex("#F4F4F6")
		}
		winW, _ := c.Size()
		panel.Width(min(w, winW-32)).Padding(20, 20, 18, 20).Gap(14).Radius(14).Background(bg).
			Border(0.5, t.Text.Alpha(0.12)).Shadow(0, 24, 60, 0, ui.RGBA(0, 0, 0, 0.45))
		body()
	})
}

// renderMacDialogs shows 添加电脑 and the other sheets.
func (a *App) renderMacDialogs(c *ui.Context) {
	if a.addOpen {
		a.renderMacAddDialog(c)
	}
	if a.sshForm.open {
		a.renderSSHDialog(c)
	}
	if a.signInOpen {
		a.renderMacSignInDialog(c)
	} else if a.tn.wantLogin {
		a.renderTailnetLoginDialog(c)
	}
	if a.tn.remindAnyRemote && !a.signedIn() && !a.signInOpen {
		a.renderTailnetAnyRemoteRemindDialog(c)
	}
	if a.tn.remindTailscale && a.signedIn() && !a.tailnetSignedIn() && !a.signInOpen && !a.tn.wantLogin {
		a.renderAccountTailnetRemindDialog(c)
	}
	if a.signOutAsk {
		a.renderSignOutSheet(c)
	}
	if a.mergeAsk {
		a.renderMergeSheet(c)
	}
	if a.deleteAsk {
		a.renderDeleteAccountSheet(c)
	}
	if a.tn.askOpen {
		a.renderTailnetAsk(c)
	}
	if a.perms.resetOpen {
		a.renderPermissionReset(c)
	} else if a.perms.helpOpen {
		a.renderPermissionHelp(c)
	}
	if a.hostOffAsk {
		a.renderHostOffSheet(c)
	}
	if a.chatDelAsk.open {
		a.renderChatDeleteSheet(c)
	}
	if a.termEnd.open {
		a.renderTermEndSheet(c)
	}
	if a.newUI.open {
		a.renderNewWindowSheet(c)
	}
	if a.clearRecordsAsk.open {
		a.renderClearRecordsSheet(c)
	}
	if a.removeAskOpen {
		a.renderRemoveDeviceSheet(c)
	}
	if a.computerEdit.open {
		a.renderComputerNameEdit(c)
	}
	if a.customResOpen {
		a.renderCustomResDialog(c)
	}
	if a.groupAsk.open {
		a.renderGroupAskSheet(c)
	}
	if a.lanAsk != nil {
		a.renderLANAskSheet(c)
	}
	if a.askingCode != "" && !a.signInOpen && a.lanAsk == nil {
		a.renderAskingSheet(c)
	}
	if a.announceOpen {
		a.renderAnnouncementDialog(c)
	}
	if a.rdp.ask {
		a.renderRDPConfirm(c)
	} else if a.adminAskShows() {
		a.renderAdminAsk(c)
	}
	if a.lanFirewallAskShows() {
		a.renderLANFirewallAsk(c)
	} else if a.legacyCleanup && !a.announceOpen && !a.signInOpen && !a.adminAskShows() && a.lanAsk == nil {
		a.renderLegacyCleanup(c)
	}
}

func (a *App) renderMacAddDialog(c *ui.Context) {
	t := c.Theme()
	macDialog(c, &a.addOpen, tr("添加电脑"), tr("那台电脑要开着 SnowRemote。"), func() {
		localEP := fmt.Sprintf("127.0.0.1:%d", protocol.DefaultPort)
		selfID := a.authStore.Identity().DeviceID
		n := 0
		// As 设置 shows things: a grouped card of rows, soft capsule buttons.
		groupedCard(c, func() {
			for _, dh := range bestRoutes(a.discovered) {
				if dh.Endpoint == localEP || dh.Host.HostID == selfID || (a.localHost != nil && dh.Host.HostID == a.localHost.HostID()) {
					continue
				}
				if n > 0 {
					macRowDivider(c)
				}
				n++
				dh := dh
				via := tr("局域网")
				switch dh.Source {
				case "group":
					via = tr("跨网中继")
				case "tailscale":
					via = "Tailscale"
				}
				if f := a.failureAt(dh.Endpoint); f != "" {
					via = f
				}
				busy := a.connecting && a.desiredEndpoint == dh.Endpoint
				rowKey := firstNonEmpty(dh.Host.HostID, dh.Endpoint) + "-" + dh.Endpoint
				row := ui.ButtonBase(c.Key("add-"+rowKey)).FillWidth().MinHeight(52).Padding(8, 14).Gap(12).
					AlignItems(ui.Center).Label(dh.Host.Hostname).FocusRing(false)
				if row.Hovered() {
					row.Background(t.Text.Alpha(0.04))
				}
				row.Children(func() {
					deviceTile(c, sideDevice{kind: devPC, pc: sideComputer{server: !dh.Host.HasGUI}}, 32)
					ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
						ui.Text(c, dh.Host.Hostname).FontSize(13).FontWeight(500).SingleLine()
						ui.Text(c, via).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
					})
					if busy {
						ui.Spinner(c).Size(14, 14)
						return
					}
					ui.Box(c).Height(28).Padding(0, 12).Radius(8).Center().Shrink(0).Background(macButtonFill(t, row.Hovered())).Children(func() {
						ui.Text(c, tr("连接")).FontSize(12.5).FontWeight(500).SingleLine()
					})
				})
				if row.Clicked() && !busy {
					a.addOpen = false
					a.selectedHostID = dh.Endpoint
					a.deviceSel = "pc:" + dh.Host.HostID
					a.wantStayOnDevice = true
					a.connectToEndpoints(append([]string{dh.Endpoint}, dh.Others...))
					a.page = navDevices
				}
			}
			if n > 0 {
				macRowDivider(c)
			}
			ui.Row(c).FillWidth().MinHeight(40).Padding(8, 16).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Spinner(c).Size(12, 12)
				msg := tr("还在找…")
				if n == 0 {
					msg = tr("正在找附近的电脑…")
				}
				ui.Text(c, msg).FontSize(12).TextColor(t.TextMuted)
			})
		})
		groupedCard(c, func() {
			b := ui.ButtonBase(c.Key("add-ssh")).FillWidth().MinHeight(44).Padding(8, 16).Gap(12).
				AlignItems(ui.Center).Label(tr("SSH、VNC、RDP")).FocusRing(false)
			if b.Hovered() {
				b.Background(t.Text.Alpha(0.04))
			}
			b.Children(func() {
				sf(c, "terminal", svgTerminal, 15).Color(t.Text.Alpha(0.75))
				ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
					ui.Text(c, tr("SSH、VNC、RDP")).FontSize(13)
					ui.Text(c, tr("没装 SnowRemote 的电脑和服务器")).FontSize(11.5).TextColor(t.TextMuted)
				})
				sf(c, "chevron.right", svgChevronRight, 10).Color(t.TextMuted)
			})
			if b.Clicked() {
				a.editSSH("")
			}
		})
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Spacer(c)
			if macButton(c.Key("add-cancel"), tr("取消"), false).Clicked() {
				a.addOpen = false
			}
		})
	})
}
