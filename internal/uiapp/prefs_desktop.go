package uiapp

import (
	"fmt"
	"net"
	"runtime"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
)

// MARK: - 设置 beside the sidebar
//
// Pages: 设备互联, 通用, MCP, 通知设置 and 关于. Nothing on them is folded away: every setting shows, in the group it
// belongs to. The pages in desktopPrefsUp open from another, with a link back to it. The servers and
// their keys are under 设备互联.

// desktopPrefsPages are the pages the sidebar lists.
var desktopPrefsPages = []string{"account", "general", "mcp", "notifications", "about"}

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
		return tr("内置 Tailscale")
	case "tailnet-add":
		return tr("自建服务器")
	case "anyremote":
		return tr("SnowRemote 账号")
	case "signin-ways":
		return tr("绑定登录方式或合并账号")
	case "signins":
		return tr("登录记录")
	case "wireguard":
		return "WireGuard"
	case "notifications":
		return tr("通知设置")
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
		prefsRows(c, a.websiteRow, a.githubRepoRow)
		prefsRows(c, a.privacyPolicyRow, func(c *ui.Context) {
			if prefsLinkRow(c, "prefs-feedback", tr("反馈问题或建议"), "") {
				a.prefsSub = "feedback"
			}
		})
	case "mcp":
		a.renderMCPPreferences(c)
	case "wireguard":
		a.renderWireGuardSection(c)
	case "notifications":
		a.renderNotificationSettings(c)
	case "feedback":
		a.renderFeedbackPrefs(c)
	default:
		a.renderGeneralPrefs(c)
	}
}

func (a *App) websiteRow(c *ui.Context) {
	if prefsLinkRow(c, "prefs-website", tr("官方网站"), "snowremote.com") {
		c.OpenURL("https://snowremote.com")
	}
}

func (a *App) githubRepoRow(c *ui.Context) {
	if prefsLinkRow(c, "prefs-github-repo", tr("开源仓库"), "github.com/SuInk/snowremote") {
		c.OpenURL("https://github.com/SuInk/snowremote")
	}
}

func (a *App) privacyPolicyRow(c *ui.Context) {
	if prefsLinkRow(c, "prefs-privacy-policy", tr("隐私政策"), "") {
		c.OpenURL(a.legalSite() + "/privacy")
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
	if runtime.GOOS == "windows" {
		rows = append(rows, a.phoneFitRow)
	}
	prefsRows(c, rows...)
	a.renderPermsMissing(c)
	prefsSection(c, tr("远程画面"), func() { prefsRows(c, a.autoHideStreamBarRow) })
	prefsSection(c, tr("启动和语言"), func() { prefsRows(c, a.loginRow, a.stayRow, a.languageRow, a.quitRow) })
}

func (a *App) autoHideStreamBarRow(c *ui.Context) {
	macSettingRow(c, tr("窗口模式自动隐藏顶栏"), tr("远程画面铺满整个窗口，鼠标移到顶边时再浮出工具条。"), func() {
		on := a.settings.AutoHideStreamBar
		if macSwitch(c.Key("pref-autohide-bar"), &on).Label(tr("窗口模式自动隐藏顶栏")).Changed() {
			a.setAutoHideStreamBar(on)
		}
	})
}

// renderConnectPrefs is 设备连接: what a device that connects may do, and which ones did.
func (a *App) renderConnectPrefs(c *ui.Context) {
	var rows []func(*ui.Context)
	if a.lanRowShows() {
		rows = append(rows, a.lanFirewallRow)
	}
	rows = append(rows, a.turnedOffRows()...)
	if a.localHost != nil {
		rows = append(rows, a.addressRow)
	}
	if len(rows) > 0 {
		prefsSection(c, tr("本机连接与权限"), func() { prefsRows(c, rows...) })
	}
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

// builtinTailscaleIPs returns the IPv4 addresses of the app's own embedded Tailscale node.
func (a *App) builtinTailscaleIPs() []string {
	if !a.settings.TailnetOn {
		return nil
	}
	var out []string
	for _, ip := range a.tn.status.IPs {
		if strings.Contains(ip, ".") && !slices.Contains(out, ip) {
			out = append(out, ip)
		}
	}
	return out
}

// systemTailscaleIP returns the local 100.64.0.0/10 IPv4 address from an OS-level Tailscale/VPN interface
// (distinct from the embedded userspace tsnet node), or "" if none is present.
func (a *App) systemTailscaleIP() string {
	builtin := a.builtinTailscaleIPs()
	for _, ep := range a.localAddresses() {
		if h, _, err := net.SplitHostPort(ep); err == nil && isTailscaleEndpoint(h) && !slices.Contains(builtin, h) {
			return h
		}
	}
	return ""
}

// systemNetworkRow clarifies non-built-in (system) Tailscale / ZeroTier / EasyTier under 其他网络.
func (a *App) systemNetworkRow(c *ui.Context) {
	if sysIP := a.systemTailscaleIP(); sysIP != "" {
		macSettingRow(c, tr("系统 Tailscale"), fmt.Sprintf(tr("已检测到系统客户端 · %s"), sysIP), func() {
			if macButton(c.Key("prefs-sys-ts-copy"), tr("复制"), false).Clicked() {
				c.WriteClipboard(sysIP)
				c.Toast(tr("已复制") + " " + sysIP)
			}
		})
		return
	}
	macSettingRow(c, tr("系统 Tailscale / ZeroTier / EasyTier"), tr("已运行系统组网客户端时无需开启内置节点，直接通过组网 IP 互通"), nil)
}

// addressRow is where a phone's 添加电脑 finds this computer; 复制 asks which when there are several.
func (a *App) addressRow(c *ui.Context) {
	builtin := a.builtinTailscaleIPs()
	var ips []string
	for _, ep := range a.localAddresses() {
		if h, _, err := net.SplitHostPort(ep); err == nil && !slices.Contains(ips, h) && !proxyIP(h) {
			ips = append(ips, h)
		}
	}
	for _, ip := range builtin {
		if !slices.Contains(ips, ip) {
			ips = append(ips, ip)
		}
	}
	if len(ips) == 0 {
		macSettingRow(c, tr("本机地址"), tr("无"), nil)
		return
	}
	ipLabel := func(ip string) string {
		if slices.Contains(builtin, ip) {
			return ip + " (" + tr("内置 Tailscale") + ")"
		}
		if isTailscaleEndpoint(ip) {
			return ip + " (" + tr("系统 Tailscale") + ")"
		}
		return ip
	}
	labeled := make([]string, len(ips))
	for i, ip := range ips {
		labeled[i] = ipLabel(ip)
	}
	copyIP := func(ip string) {
		c.WriteClipboard(ip)
		c.Toast(tr("已复制"))
	}
	macSettingRow(c, tr("本机地址"), strings.Join(labeled, " · "), func() {
		b := macButton(c.Key("prefs-addr-copy"), tr("复制"), false)
		if len(ips) == 1 {
			if b.Clicked() {
				copyIP(ips[0])
			}
			return
		}
		b.PopoverMenuButton(func(m *ui.Menu) {
			for _, ip := range ips {
				if m.Item(ipLabel(ip)).Chosen() {
					copyIP(ip)
				}
			}
		})
	})
}
