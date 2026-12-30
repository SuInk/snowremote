package uiapp

import (
	"net"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
)

// MARK: - 设置 beside the sidebar
//
// Pages: 设备互联, 通用, MCP, 消息中心 and 关于. Nothing on them is folded away: every setting shows, in the group it
// belongs to. The pages in desktopPrefsUp open from another, with a link back to it. The servers and
// their keys are under 设备互联.

// desktopPrefsPages are the pages the sidebar lists.
var desktopPrefsPages = []string{"account", "general", "mcp", "messages", "about"}

// desktopPrefsUp is the page each of the others opens from.
var desktopPrefsUp = map[string]string{
	"feedback":        "about",
	"tailnet-account": "account", "tailnet-add": "account", "anyremote": "account", "wireguard": "account",
	"signin-ways": "anyremote", "signins": "anyremote",
}

// desktopPrefsPage is the page prefsSub opens beside the sidebar. The narrow layout's finer pages are
// parts of these, so whatever opens one of those lands in the right place.
func desktopPrefsPage(sub string) string {
	if desktopPrefsUp[sub] != "" || slices.Contains(desktopPrefsPages, sub) {
		return sub
	}
	switch sub {
	case "tailscale", "connections", "connlog":
		return "account"
	case "host", "control":
		return "general"
	}
	return desktopPrefsPages[0]
}

// desktopPrefsParent is the page the sidebar marks while page is open: itself, unless it opens from another.
func desktopPrefsParent(page string) string {
	for desktopPrefsUp[page] != "" {
		page = desktopPrefsUp[page]
	}
	return page
}

func desktopPrefsTitle(page string) string {
	switch page {
	case "mcp":
		return "MCP"
	case "about":
		return tr("关于")
	case "account":
		return tr("设备互联")
	case "tailnet-account":
		return tr("Tailscale 账号")
	case "tailnet-add":
		return tr("自建服务器")
	case "anyremote":
		return tr("SnowRemote 账号")
	case "signin-ways":
		return tr("绑定其他登录方式")
	case "signins":
		return tr("登录记录")
	case "wireguard":
		return "WireGuard"
	case "messages":
		return tr("消息中心")
	case "feedback":
		return tr("反馈")
	}
	return tr("通用")
}

func (a *App) renderDesktopPrefs(c *ui.Context) {
	page := desktopPrefsPage(a.prefsSub)
	if (page == "anyremote" || desktopPrefsUp[page] == "anyremote") && !a.signedIn() {
		a.prefsSub, page = "account", "account" // signed out there
	}
	ui.Column(c).FillWidth().Gap(4).Padding(0, 2).Children(func() {
		if up := desktopPrefsUp[page]; up != "" {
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
	case "account":
		a.renderAccountsPrefs(c)
	case "tailnet-account":
		a.renderTailnetAccount(c)
	case "tailnet-add":
		a.renderTailnetAdd(c)
	case "anyremote":
		a.renderAnyRemotePrefs(c)
	case "signin-ways":
		a.accountNotes(c)
		a.renderSignInMethods(c, waysOther)
	case "signins":
		a.renderSignInHistory(c)
	case "about":
		prefsRows(c, append([]func(*ui.Context){a.versionRow}, a.updateRows()...)...)
		prefsRows(c, a.activityRow, a.privacyPolicyRow)
		prefsRows(c, func(c *ui.Context) {
			if prefsLinkRow(c, "prefs-feedback", tr("反馈问题或建议"), "") {
				a.prefsSub = "feedback"
			}
		})
	case "mcp":
		a.renderMCPPreferences(c)
	case "wireguard":
		a.renderWireGuardSection(c)
	case "messages":
		a.renderMessages(c)
	case "feedback":
		a.renderFeedbackPrefs(c)
	default:
		a.renderGeneralPrefs(c)
	}
}

func (a *App) activityRow(c *ui.Context) {
	macSettingRow(c, tr("匿名使用统计"), tr("用随机安装标识统计活跃量，发送平台、版本和登录状态"), func() {
		on := !a.activityOff
		if macSwitch(c.Key("pref-activity"), &on).Label(tr("匿名使用统计")).Changed() {
			a.setActivityEnabled(on)
		}
	})
}

func (a *App) privacyPolicyRow(c *ui.Context) {
	if prefsLinkRow(c, "prefs-privacy-policy", tr("隐私政策"), "") {
		c.OpenURL(strings.TrimRight(a.accountService(), "/") + "/privacy")
	}
}

func (a *App) renderGeneralPrefs(c *ui.Context) {
	rows := []func(*ui.Context){a.hostControlRow, a.awakeRow}
	if a.lidRowShows() {
		rows = append(rows, a.lidRow)
	}
	if a.adminRowShows() {
		rows = append(rows, a.adminRow)
	}
	if activeRDP() {
		rows = append(rows, a.rdpRow)
	}
	prefsRows(c, rows...)
	a.renderPermsMissing(c)
	prefsSection(c, tr("启动和语言"), func() { prefsRows(c, a.loginRow, a.stayRow, a.languageRow) })
}

// renderConnectPrefs is 设备连接: what a device that connects may do, and which ones did.
func (a *App) renderConnectPrefs(c *ui.Context) {
	var rows []func(*ui.Context)
	if a.lanRowShows() {
		rows = append(rows, a.lanFirewallRow)
	}
	rows = append(rows, a.turnedOffRows()...)
	if isDesktopOS() {
		rows = append(rows, a.notifyRow)
	}
	if a.localHost != nil {
		rows = append(rows, a.addressRow)
	}
	prefsSection(c, tr("本机连接与权限"), func() { prefsRows(c, rows...) })
	a.renderPrivacyPrefs(c)
	if mic := a.micRows(); len(mic) > 0 {
		prefsSection(c, tr("手机麦克风"), func() { prefsRows(c, mic...) })
	}
	if vdd := a.windowsVDDRows(); len(vdd) > 0 {
		prefsSection(c, tr("虚拟显示器"), func() { prefsRows(c, vdd...) })
	}
	prefsSection(c, tr("连接记录"), func() { a.renderConnectionLog(c) })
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
