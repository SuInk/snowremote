package uiapp

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/tailnet"
)

// MARK: - 全部设备
//
// Every device in one list: this Mac and the other computers (by group, when there are any), the
// servers, the phones. A row has the one thing most wanted of it, 打开, 连接 or 唤醒, and ⋯ for the rest.

// renderAllDevicesBar is the page's bar: its name, then search, 排序 and ＋.
func (a *App) renderAllDevicesBar(c *ui.Context, rightInset float32) {
	a.renderPageBar(c, rightInset, func() {
		ui.Text(c, tr("全部设备")).FontSize(17).FontWeight(600).SingleLine()
	}, nil, func() {
		a.barSearch(c, "all-search", &a.devicesQuery, tr("搜索设备"))
		barMenu(barIcon(c, "all-sort", "arrow.up.arrow.down", svgSort, tr("排序"), false), 200, a.buildDeviceSortMenu)
		if barIcon(c, "all-add-pc", "plus", svgPlus, tr("添加电脑"), false).Clicked() {
			a.addOpen = true
		}
	})
}

func (a *App) renderAllDevicesOverview(c *ui.Context) {
	t := c.Theme()
	q := queryOf(a.devicesQuery)
	matching := func(list []sideDevice) []sideDevice {
		return slices.DeleteFunc(slices.Clone(list), func(d sideDevice) bool {
			return !nameMatches(d.name+" "+d.ssh.Addr, q)
		})
	}
	type section struct {
		key, title string
		rows       []sideDevice
		end        func()
	}
	var list []section
	pcs := section{key: "pc", title: tr("电脑")}
	if nameMatches(hostDisplayName()+" "+thisComputerName(), q) {
		pcs.rows = append(pcs.rows, sideDevice{key: "self", kind: devSelf, name: hostDisplayName()})
	}
	for _, sec := range a.computerSections() {
		if sec.name == "" {
			pcs.rows = append(pcs.rows, matching(sec.rows)...)
		} else if rows := matching(sec.rows); len(rows) > 0 {
			list = append(list, section{key: "g-" + sec.name, title: sec.name, rows: rows})
		}
	}
	list = append([]section{pcs}, list...)
	servers := section{key: "ssh", title: tr("服务器"), end: func() {
		if macLink(c, "all-ssh-creds", tr("密钥和密码")) {
			a.openSSHCreds()
		}
	}}
	for _, h := range a.sshHosts() {
		servers.rows = append(servers.rows, sideDevice{key: "ssh:" + h.ID, kind: devSSH, name: h.DisplayLabel(), ssh: h})
	}
	servers.rows = matching(servers.rows)
	phones := section{key: "phone", title: tr("手机")}
	for _, p := range a.myPhones() {
		phones.rows = append(phones.rows, sideDevice{key: "phone:" + firstNonEmpty(p.id, p.name), kind: devPhone, name: p.name, phone: p})
	}
	phones.rows = matching(phones.rows)
	list = append(list, servers, phones)
	others := false
	for _, sec := range list {
		others = others || slices.ContainsFunc(sec.rows, func(d sideDevice) bool { return d.kind != devSelf })
	}
	if q == "" && !others && !a.tailnetSignedIn() && !a.signedIn() {
		ui.Column(c).Grow(1).Basis(0).FillWidth().Center().Padding(0, 20, 40, 20).Children(func() {
			ui.Column(c).Width(340).Gap(14).Children(func() {
				a.renderSignedOutCard(c, true)
				if a.failedMsg != "" && !a.connecting && a.conn == nil { // no row to say it on
					ui.Text(c, a.failedMsg).FontSize(12.5).LineHeight(1.45).TextColor(t.Danger).TextAlign(ui.Center)
				}
				if a.failedPuzzling && !a.connecting && a.conn == nil {
					ui.Row(c).AlignSelf(ui.Center).Children(func() { a.connectionFeedbackLink(c, "fb-failed") })
				}
			})
		})
		return
	}

	ui.Scroll(c).Grow(1).Basis(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(20, 20, 32, 20).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(720).Gap(20).Children(func() {
				a.renderSignedOutCard(c, false)
				a.renderFailedFeedback(c)
				shown := 0
				for _, sec := range list {
					if len(sec.rows) == 0 {
						continue
					}
					shown += len(sec.rows)
					ui.Column(c.Key("all-sec-" + sec.key)).FillWidth().Gap(8).Children(func() {
						ui.Row(c).FillWidth().Padding(0, 4).AlignItems(ui.Center).Children(func() {
							ui.Text(c, sec.title).FontSize(12.5).FontWeight(600).TextColor(t.TextMuted).Grow(1).SingleLine()
							if sec.end != nil {
								sec.end()
							}
						})
						groupedCard(c, func() {
							for i, d := range sec.rows {
								if i > 0 {
									ui.Box(c).FillWidth().Padding(0, 0, 0, 56).Children(func() {
										ui.Box(c).FillWidth().Height(0.5).Background(t.Text.Alpha(0.08))
									})
								}
								a.renderAllDevicesRow(c, d)
							}
						})
					})
				}
				if shown == 0 {
					ui.Text(c, tr("没有找到设备")).FontSize(12.5).TextColor(t.TextMuted).AlignSelf(ui.Center).Padding(40, 0)
				}
			})
		})
	})
}

func (a *App) renderAllDevicesRow(c *ui.Context, d sideDevice) {
	t := c.Theme()
	sub, dot := a.deviceRowMeta(c, d)
	// The row's own buttons are beside the one that opens the device, not in it: a screen reader doesn't
	// look inside a button.
	row := ui.Row(c.Key("all-dev-"+d.key)).FillWidth().Padding(0, 10, 0, 0).Gap(6).AlignItems(ui.Center)
	if row.Hovered() {
		row.Background(t.Text.Alpha(0.04))
	}
	menu := func(m *ui.Menu) {
		if d.kind == devSSH {
			a.buildSSHMenu(m, d.ssh.ID)
			return
		}
		a.buildDeviceMenu(c, m, d)
	}
	row.ContextMenu(menu)
	opened := false
	row.Children(func() {
		b := ui.ButtonBase(c.Key("open")).Grow(1).MinWidth(0).MinHeight(54).Padding(8, 6, 8, 14).Gap(12).
			AlignItems(ui.Center).Label(d.name).FocusRing(false)
		b.TextColor(t.Text)
		opened = b.Clicked()
		b.Children(func() {
			deviceTile(c, d, 32)
			name := d.name
			if d.kind == devSelf {
				name += tr("（这台）")
			}
			deviceNameLines(c, name, sub, dot)
		})
		label, act := "", func() {}
		switch d.kind {
		case devPC:
			label, act = tr("连接"), func() { a.connectAndStay(d) }
			switch {
			case a.connecting && a.desiredEndpoint == d.pc.ep:
				label = tr("正在连接…")
			case a.sideConnected(d.pc) && a.conn != nil:
				label, act = tr("打开"), func() { a.chooseDevice(d) }
			}
		case devSSH:
			label, act = tr("连接"), func() { a.openSSH(d.ssh.ID) }
			if a.sshOpen(d.ssh.ID) {
				label = tr("打开")
			}
		case devOffline:
			if a.canWake(d.offline.DeviceID) {
				label, act = tr("唤醒"), func() { a.wakeComputer(d.offline.DeviceID, d.name) }
				if a.isWaking(d.offline.DeviceID) {
					label = tr("正在唤醒…")
				}
			}
		}
		if label != "" && barButton(c, "all-act-"+d.key, "", nil, label, "").Clicked() {
			act()
		}
		barMenu(barIcon(c, "all-more-"+d.key, "ellipsis", svgMore, tr("更多")+" "+d.name, false), 188, menu)
	})
	if opened {
		if d.kind == devSelf {
			a.page, a.prefsSub = navPreferences, "host"
			return
		}
		a.chooseDevice(d)
	}
}

// connectAndStay connects to a computer and shows its 主页.
func (a *App) connectAndStay(d sideDevice) {
	a.wantStayOnDevice = true
	a.openComputer(d.pc, true)
	a.page = navDevices
}

// renderSignedOutCard is the ways to sign in, atop 全部设备 while on neither account; alone, with no other
// device to list, it is the middle of the page, laid out as the sign-in sheet.
func (a *App) renderSignedOutCard(c *ui.Context, alone bool) {
	a.followTailnetLogin(c, tailnet.Current())
	// tailnetSignedIn, not the node's state: while the node starts, a login it remembers counts, so
	// the card doesn't flash at every launch.
	if a.tailnetSignedIn() || a.signedIn() {
		return
	}
	t := c.Theme()
	if a.configDir == "" { // the real app: a test asks no service
		a.loadProviders()
	}
	waiting := a.oauth.busy != "" && !a.oauth.link
	nearby := func() {
		if waiting {
			a.renderWaitingFoot(c)
		} else if macLink(c, "card-nearby", tr("不登录，直接连局域网里的电脑")) {
			a.addOpen = true
		}
	}
	if alone {
		ui.Column(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tr("连接你的电脑")).FontSize(17).FontWeight(600)
			ui.Text(c, a.tailscaleSub()).FontSize(12.5).LineHeight(1.45).TextColor(t.TextMuted).TextAlign(ui.Center)
			ui.Box(c).Height(4)
			a.renderSignInChoices(c)
			ui.Row(c).AlignSelf(ui.Center).Children(nearby)
		})
		return
	}
	a.openPendingOAuthPage(c)
	groupedCard(c, func() {
		ui.Column(c).FillWidth().Padding(16).Gap(12).Children(func() {
			ui.Column(c).FillWidth().Gap(4).Children(func() {
				ui.Text(c, tr("连接你的电脑")).FontSize(14).FontWeight(600)
				ui.Text(c, a.tailscaleSub()).FontSize(12.5).TextColor(t.TextMuted)
			})
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				a.tailscaleButton(c)
				if barButton(c, "card-account", "", nil, tr("用 AnyRemote 账号登录"), "").Disabled(waiting).Clicked() {
					a.openSignIn()
				}
				ui.Spacer(c)
				nearby()
			})
			if a.acctErr != "" {
				ui.Text(c, a.acctErr).FontSize(12).TextColor(t.Danger)
			}
		})
	})
}

// clearAsk is the device whose records 清除记录 asks about.
type clearAsk struct {
	open  bool
	hosts []string // its IDs: a phone can have several
	name  string
	phone bool
}

// clearRecordsItem is 清除记录, once there is something kept.
func (a *App) clearRecordsItem(m *ui.Menu, d sideDevice) {
	ids := []string{orderID(d)}
	if d.kind == devPhone {
		ids = a.phoneIDs(d.phone)
	}
	kept := slices.ContainsFunc(ids, func(id string) bool { return id != "" && a.hasRecords(id) })
	if kept && m.Item(tr("清除记录…")).Chosen() {
		a.clearRecordsAsk = clearAsk{true, ids, d.name, d.kind == devPhone}
	}
}

func (a *App) renderClearRecordsSheet(c *ui.Context) {
	ask := &a.clearRecordsAsk
	text := tr("这台 Mac 上存的传输记录、终端内容和窗口画面会删掉，还没发出去的消息也会删掉，不能恢复。那台电脑上的东西不受影响。")
	if ask.phone {
		text = tr("和这台手机互传的记录会删掉，还没发出去的消息也会删掉，不能恢复。文件本身不受影响。")
	}
	macDialog(c, &ask.open, fmt.Sprintf(tr("清除“%s”的记录？"), ask.name),
		text, func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Spacer(c)
				if macButton(c.Key("clrec-cancel"), tr("取消"), false).Clicked() {
					ask.open = false
				}
				if dangerButton(c, "clrec-go", tr("清除")) {
					ask.open = false
					for _, id := range ask.hosts {
						a.clearRecords(id)
					}
					c.Toast(tr("已清除记录"))
				}
			})
		})
}

// selectConnected makes the connected computer the one the pages are about.
func (a *App) selectConnected() {
	if a.conn != nil && a.snapshot.Host.HostID != "" {
		a.deviceSel = "pc:" + a.snapshot.Host.HostID
	}
}

// awayDevice is the computer chosen, when it is one that is away.
func (a *App) awayDevice() (sideDevice, bool) {
	_, id, ok := strings.Cut(a.deviceSel, ":")
	if !ok || !a.desktop {
		return sideDevice{}, false
	}
	d := a.chosenDevice()
	return d, d.kind == devOffline && d.offline.DeviceID == id
}
