package uiapp

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/tailnet"
)

// MARK: - 设置 › the account row
//
// One row at the top of 设置: 登录 while this device is on neither account, which opens the one
// sign-in page (renderMacSignInDialog, Tailscale among its ways). Signed in, the picture, the name and
// the way it signed in: the SnowRemote account, else Tailscale. The built-in node's switch and control
// server are under 高级.

// accountSummary is the account as one line: its name, how it signed in, and its symbol.
func (a *App) accountSummary() (title, sub, icon string) {
	title, icon = tr("登录"), "person.crop.circle.fill"
	switch {
	case a.signedIn():
		title = firstNonEmpty(a.accountName(), a.settings.AccountUser, tr("已登录"))
		sub = tr("SnowRemote 账号")
		if way := a.accountSignInWay(); way != "" {
			sub = fmt.Sprintf(tr("通过 %s 登录"), way)
		}
	case a.tailnetSignedIn():
		title = firstNonEmpty(a.tailnetName(), tailnet.Current().Tailnet, "Tailscale")
		sub, icon = tr("通过 Tailscale 登录"), "network"
	default:
		sub = tr("登录后同步电脑列表")
	}
	return
}

// openAccount opens the account this device is signed in to, or the sign-in while on neither. Beside
// the sidebar 设置 › 账号 has both accounts; the narrow layout opens the one's own page.
func (a *App) openAccount() {
	switch {
	case !a.signedIn() && !a.tailnetSignedIn():
		a.openSignIn()
	case a.desktop:
		a.OpenPreferences()
		a.prefsSub = "account"
	case a.signedIn():
		a.openAccountPage()
	default:
		a.OpenPreferences()
		a.prefsSub = "tailscale"
	}
}

func (a *App) renderAccountGroup(c *ui.Context) {
	t := c.Theme()
	title, sub := tr("登录"), ""
	switch {
	case a.signedIn():
		title = firstNonEmpty(a.accountName(), a.settings.AccountUser, tr("已登录"))
		sub = tr("SnowRemote 账号")
		if way := a.accountSignInWay(); way != "" {
			sub = fmt.Sprintf(tr("通过 %s 登录"), way)
		}
	case a.tailnetSignedIn():
		title = firstNonEmpty(a.tailnetName(), tailnet.Current().Tailnet, "Tailscale")
		sub = tr("通过 Tailscale 登录")
	}
	groupedCard(c, func() {
		ui.Row(c).FillWidth().MinHeight(52).Padding(8, 16).Gap(12).AlignItems(ui.Center).Children(func() {
			icon := "person.crop.circle.fill"
			if !a.signedIn() && a.tailnetSignedIn() {
				icon = "network"
			}
			sf(c, icon, svgUser, 28).Color(t.Accent)
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, title).FontSize(13).FontWeight(600).SingleLine()
				if sub != "" {
					ui.Text(c, sub).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
				}
			})
			switch {
			case a.signedIn() || a.tailnetSignedIn():
				if macButton(c.Key("acct-row"), tr("管理…"), false).Clicked() {
					a.openAccount()
				}
			default:
				if macButton(c.Key("acct-row"), tr("登录…"), true).Clicked() {
					a.openSignIn()
				}
			}
		})
	})
}

// accountSignInWay is the way this device signed in to the SnowRemote account, as a person reads it. ""
// when not known.
func (a *App) accountSignInWay() string {
	switch p := a.acctStatus.Provider; p {
	case "email":
		return tr("邮箱")
	case "password":
		return tr("用户名密码")
	default:
		return providerName(p)
	}
}
