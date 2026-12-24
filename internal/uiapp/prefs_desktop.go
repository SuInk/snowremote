package uiapp

import (
	"net"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/tailnet"
)

// MARK: - 设置 beside the sidebar
//
// Three pages: 通用, 服务器 and 网络; the account is a row above them. 通用 shows what people do change and
// folds the rest under 高级. 连接记录, 反馈 and 密钥和密码 open from a page, with a link back to it.

// desktopPrefsPages are the pages the sidebar lists.
var desktopPrefsPages = []string{"general", "servers", "network"}

// desktopPrefsPage is the page prefsSub opens beside the sidebar. The narrow layout's finer pages are
// parts of these three, so whatever opens one of those lands in the right place.
func desktopPrefsPage(sub string) string {
	switch sub {
	case "servers", "network", "account", "connlog", "creds", "feedback":
		return sub
	case "control":
		return "servers"
	case "tailscale", "wireguard":
		return "network"
	}
	return "general"
}

// desktopPrefsParent is the listed page that page opens from: itself, unless it has a link back.
func desktopPrefsParent(page string) string {
	switch page {
	case "connlog", "feedback":
		return "general"
	case "creds":
		return "servers"
	}
	return page
}

func desktopPrefsTitle(page string) string {
	switch page {
	case "servers":
		return tr("服务器")
	case "network":
		return tr("网络")
	case "account":
		return tr("账号")
	case "connlog":
		return tr("连接记录")
	case "creds":
		return tr("密钥和密码")
	case "feedback":
		return tr("反馈")
	}
	return tr("通用")
}

// advancedPrefsWords is what searching finds 高级 by; a search for one of them opens it.
func advancedPrefsWords() string {
	return strings.ToLower(tr("高级 合盖 局域网 陌生设备 菜单栏 关闭窗口 自动安装更新 测试版"))
}

func (a *App) renderDesktopPrefs(c *ui.Context) {
	page := desktopPrefsPage(a.prefsSub)
	ui.Column(c).FillWidth().Gap(4).Padding(0, 2).Children(func() {
		if up := desktopPrefsParent(page); up != page {
			b := ui.ButtonBase(c.Key("prefs-back")).Height(28).Padding(0, 6, 0, 0).Gap(5).AlignSelf(ui.Start).
				AlignItems(ui.Center).Label(tr("返回") + " " + desktopPrefsTitle(up)).FocusRing(false)
			b.Children(func() {
				sf(c, "chevron.left", svgChevronLeft, 11).Color(macAccent(c.Theme()))
				ui.Text(c, desktopPrefsTitle(up)).FontSize(13).TextColor(macAccent(c.Theme()))
			})
			if b.Clicked() {
				a.prefsSub = up
			}
		}
		ui.Text(c, desktopPrefsTitle(page)).FontSize(26).FontWeight(700)
	})
	switch page {
	case "servers":
		if rows := a.sshServerRows(); len(rows) > 0 {
			prefsRows(c, rows...)
		}
		prefsRows(c, a.addServerRow, func(c *ui.Context) {
			a.credsRow(c, func() { a.prefsSub = "creds" })
		})
	case "network":
		a.renderTailnetSwitch(c)
		a.renderWireGuardSection(c)
	case "account":
		a.renderAccountsPrefs(c)
	case "connlog":
		if isDesktopOS() {
			prefsRows(c, a.connectNotifyRow)
		}
		a.renderConnectionLog(c)
	case "creds":
		a.renderSSHCreds(c)
	case "feedback":
		a.renderFeedbackPrefs(c)
	default:
		a.renderGeneralPrefs(c)
	}
}

func (a *App) renderGeneralPrefs(c *ui.Context) {
	a.renderMacStatusCard(c)
	prefsSection(c, tr("远程控制"), func() {
		rows := []func(*ui.Context){a.awakeRow, a.clipboardRow, a.connLogRow}
		if a.localHost != nil {
			rows = append(rows, a.addressRow)
		}
		prefsRows(c, rows...)
	})
	prefsSection(c, tr("启动和更新"), func() {
		prefsRows(c, a.loginRow, a.languageRow, a.versionRow)
	})
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		q := strings.ToLower(strings.TrimSpace(a.deviceSearch))
		found := q != "" && strings.Contains(advancedPrefsWords(), q)
		if !a.foldHeaderClosed(c, "prefs-advanced", tr("高级")) && !found {
			return
		}
		var rows []func(*ui.Context)
		if a.lidRowShows() {
			rows = append(rows, a.lidRow)
		}
		rows = append(rows, a.lanAskRow, a.stayRow)
		prefsRows(c, append(rows, a.updateRows()...)...)
	})
	if macLink(c, "prefs-feedback", tr("反馈问题或建议")) {
		a.prefsSub = "feedback"
	}
}

// connLogRow says who came last; all of it opens the list.
func (a *App) connLogRow(c *ui.Context) {
	t := c.Theme()
	sub := tr("还没有设备连过")
	if a.localHost != nil {
		if log := a.localHost.ConnectionLog(); len(log) > 0 {
			when := tr("正在连接")
			if !log[0].End.IsZero() {
				when = shortWhen(log[0].Start)
			}
			sub = firstNonEmpty(log[0].DeviceName, tr("未命名设备")) + " · " + when
		}
	}
	b := ui.ButtonBase(c.Key("prefs-connlog")).FillWidth().MinHeight(44).Padding(8, 12).Gap(12).
		AlignItems(ui.Center).Label(tr("连接记录")).FocusRing(false)
	if b.Hovered() {
		b.Background(t.Text.Alpha(0.04))
	}
	b.Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, tr("连接记录")).FontSize(13)
			ui.Text(c, sub).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
		})
		sf(c, "chevron.right", svgChevronRight, 11).Color(t.TextMuted)
	})
	if b.Clicked() {
		a.prefsSub = "connlog"
	}
}

// proxyIP: ip is one a proxy app's virtual interface has (198.18.0.0/15), which no other device reaches.
func proxyIP(ip string) bool {
	v4 := net.ParseIP(ip).To4()
	return v4 != nil && v4[0] == 198 && v4[1]&0xFE == 18
}

// addressRow is where a phone's 添加电脑 finds this computer; 复制 asks which when there are several.
func (a *App) addressRow(c *ui.Context) {
	var ips []string
	for _, ep := range a.localAddresses() {
		if h, _, err := net.SplitHostPort(ep); err == nil && !slices.Contains(ips, h) && !proxyIP(h) {
			ips = append(ips, h)
		}
	}
	if len(ips) == 0 {
		macSettingRow(c, tr("本机地址"), tr("无"), nil)
		return
	}
	copyIP := func(ip string) {
		c.WriteClipboard(ip)
		c.Toast(tr("已复制"))
	}
	macSettingRow(c, tr("本机地址"), strings.Join(ips, " · "), func() {
		b := macButton(c.Key("prefs-addr-copy"), tr("复制"), false)
		if len(ips) == 1 {
			if b.Clicked() {
				copyIP(ips[0])
			}
			return
		}
		b.PopoverMenuButton(func(m *ui.Menu) {
			for _, ip := range ips {
				label := ip
				if isTailscaleEndpoint(ip) {
					label += " (Tailscale)"
				}
				if m.Item(label).Chosen() {
					copyIP(ip)
				}
			}
		})
	})
}

// renderAccountsPrefs is 账号: the Tailscale one, and the AnyRemote one, which nobody needs beside it.
func (a *App) renderAccountsPrefs(c *ui.Context) {
	st := a.tn.status
	a.followTailnetLogin(c, st)
	groupedCard(c, func() {
		if a.tailnetSignedIn() {
			sub := tr("已用 Tailscale 登录")
			if ips := tailnet.Current().IPs; len(ips) > 0 {
				sub += " · " + ips[0]
			}
			macSettingRow(c, firstNonEmpty(a.tailnetName(), "Tailscale"), sub, func() {
				if macButton(c.Key("tailnet-logout"), tr("退出登录"), false).Clicked() {
					a.tailnetSignOut()
				}
			})
			return
		}
		sub := tr("同一账号的设备，在外面也能直接连")
		switch {
		case a.tn.err != "":
			sub = a.tn.err
		case a.tn.wantLogin:
			sub = tr("请在浏览器里完成登录…")
		case st.State == tailnet.StateError && st.Error != "":
			sub = st.Error
		}
		macSettingRow(c, "Tailscale", sub, func() {
			if macButton(c.Key("prefs-tailnet-login"), tr("登录…"), true).Clicked() {
				a.tailnetLogin(c)
			}
		})
	})
	groupedCard(c, func() {
		if a.signedIn() {
			_, sub, _ := a.accountSummary()
			macSettingRow(c, firstNonEmpty(a.accountName(), a.settings.AccountUser, tr("AnyRemote 账号")), sub, func() {
				if macButton(c.Key("prefs-anyremote"), tr("管理…"), false).Clicked() {
					a.openAccountPage()
				}
			})
			return
		}
		macSettingRow(c, tr("AnyRemote 账号（可选）"), tr("不登录也能用；登录后，同一账号的设备也互相信任"), func() {
			if macButton(c.Key("tailnet-anyremote"), tr("登录…"), false).Clicked() {
				a.openSignIn()
			}
		})
	})
}
