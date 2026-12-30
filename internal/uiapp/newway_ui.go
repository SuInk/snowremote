package uiapp

import "github.com/egoist/mygo/ui"

// askSignOut asks before this computer leaves its account: from away, the account's phones may have no
// other way in.
func (a *App) askSignOut() { a.signOutAsk = true }

func (a *App) renderSignOutSheet(c *ui.Context) {
	macDialog(c, &a.signOutAsk, tr("退出登录？"),
		tr("这台电脑会退出账号。已有设备组会保留，仍可用匹配码关联设备。"), func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Spacer(c)
				if macButton(c.Key("signout-cancel"), tr("取消"), false).Clicked() {
					a.signOutAsk = false
				}
				if dangerButton(c, "signout-go", tr("退出")) {
					a.signOutAsk = false
					a.signOutAccount()
				}
			})
		})
}
