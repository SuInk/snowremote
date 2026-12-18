package uiapp

import (
	"github.com/egoist/mygo/ui"

	"anyremote/internal/tailnet"
)

// MARK: - 设置 › 账号
//
// The two accounts a device can be on, side by side: the AnyRemote account (Passkey, Apple, Google,
// GitHub, Discord, Vercel) and Tailscale. A computer lets in the devices on either. Signing in to
// either opens the same sign-in page (renderMacSignInDialog), where Tailscale is one of the ways.

func (a *App) renderAccountGroup(c *ui.Context) {
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		sectionHeader(c, tr("账号"), "")
		groupedCard(c, func() {
			who := tr("未登录")
			if a.signedIn() {
				who = firstNonEmpty(a.accountName(), a.settings.AccountUser, tr("已登录"))
			}
			macSettingRow(c, tr("AnyRemote 账号"), who, func() {
				label := tr("登录…")
				if a.signedIn() {
					label = tr("管理…")
				}
				if macButton(c.Key("acct-group-anyremote"), label, !a.signedIn()).Clicked() {
					a.openSignIn()
				}
			})
			macRowDivider(c)
			tsWho := tr("未登录")
			if tailnet.Running() {
				tsWho = firstNonEmpty(tailnet.Login(), tr("已登录"))
			}
			macSettingRow(c, "Tailscale", tsWho, func() {
				if tailnet.Running() {
					return
				}
				if macButton(c.Key("acct-group-tailnet"), tr("登录…"), false).Clicked() {
					a.tailnetLogin(c)
				}
			})
		})
		ui.Text(c, tr("登录同一 AnyRemote 账号或同一 Tailscale 账号的设备，不用配对就能互相连接。")).
			FontSize(11.5).TextColor(c.Theme().TextMuted).Padding(0, 4)
	})
}
