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
// the way it signed in: the AnyRemote account, else Tailscale. The built-in node's switch and control
// server are under 高级.

// accountSummary is the account as one line: its name, how it signed in, and its symbol.
func (a *App) accountSummary() (title, sub, icon string) {
	title, icon = tr("登录"), "person.crop.circle.fill"
	switch {
	case a.signedIn():
		title = firstNonEmpty(a.accountName(), a.settings.AccountUser, tr("已登录"))
		sub = tr("AnyRemote 账号")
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

func (a *App) renderAccountGroup(c *ui.Context) {
	t := c.Theme()
	title, sub := tr("登录"), ""
	switch {
	case a.signedIn():
		title = firstNonEmpty(a.accountName(), a.settings.AccountUser, tr("已登录"))
		sub = tr("AnyRemote 账号")
		if way := a.accountSignInWay(); way != "" {
			sub = fmt.Sprintf(tr("通过 %s 登录"), way)
		}
	case a.tailnetSignedIn():
		title = firstNonEmpty(a.tailnetName(), tailnet.Current().Tailnet, "Tailscale")
		sub = tr("通过 Tailscale 登录")
	}
	groupedCard(c, func() {
		ui.Row(c).FillWidth().MinHeight(52).Padding(8, 12).Gap(12).AlignItems(ui.Center).Children(func() {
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
			case a.signedIn():
				if macButton(c.Key("acct-row"), tr("管理…"), false).Clicked() {
					a.openSignIn()
				}
			case a.tailnetSignedIn():
			default:
				if macButton(c.Key("acct-row"), tr("登录…"), true).Clicked() {
					a.openSignIn()
				}
			}
		})
	})
}

// accountSignInWay is the way the AnyRemote account signed in, as a person reads it: the first of its
// linked identities. "" when not known.
func (a *App) accountSignInWay() string {
	for _, id := range a.acctStatus.Identities {
		switch id.Provider {
		case "email":
			return tr("邮箱")
		case "password":
			return tr("用户名密码")
		case "":
		default:
			return providerName(id.Provider)
		}
	}
	return ""
}
