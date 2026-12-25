package uiapp

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/account"
	"anyremote/internal/accountsession"
)

// MARK: - Merging two accounts, and deleting one
//
// Someone who signed in one way here and another way on the phone has two accounts without knowing.
// Binding the phone's way here finds that out: the question shows what the other one has, and 合并 makes
// them one (account.MergeOffer).

// mergeAsked takes the answer to binding a way to sign in: true when the way is another account's, and
// the question is open.
func (a *App) mergeAsked(st accountsession.Status) bool {
	if st.Merge == nil {
		return false
	}
	a.acctMerge, a.mergeAsk = st.Merge, true
	return true
}

func providerMark(provider string) *ui.SVG {
	switch provider {
	case account.ProviderGitHub:
		return svgGitHubMark
	case account.ProviderGoogle:
		return svgGoogleG
	case account.ProviderDiscord:
		return svgDiscord
	case account.ProviderX:
		return svgXMark
	case account.ProviderVercel:
		return svgVercel
	case account.ProviderApple:
		return svgAppleLogo
	}
	return nil
}

// identityName is what kind of sign-in it is.
func identityName(i account.IdentitySummary) string {
	switch i.Provider {
	case account.ProviderPassword:
		return tr("用户名和密码")
	case account.ProviderEmail:
		return tr("邮箱")
	}
	return providerName(i.Provider)
}

func (a *App) renderMergeSheet(c *ui.Context) {
	o := a.acctMerge
	if o == nil {
		a.mergeAsk = false
		return
	}
	var ways []string
	for _, i := range o.Identities {
		w := identityName(i)
		if who := firstNonEmpty(i.Username, i.Email); who != "" {
			w += " (" + who + ")"
		}
		ways = append(ways, w)
	}
	name := identityName(account.IdentitySummary{Provider: o.Provider})
	if name != "" && name[0] < 0x80 { // a Latin name stands apart from the Chinese around it
		name = " " + name + " "
	}
	note := strings.Join(strings.Fields(fmt.Sprintf(tr("这个%s以前单独登录过 AnyRemote，有自己的设备。合并后，两边的登录方式和设备会在一起。"), name)), " ")
	macDialog(c, &a.mergeAsk, tr("合并到一起？"), note, func() {
		t := c.Theme()
		list := func(title string, items []string) {
			if len(items) == 0 {
				return
			}
			ui.Column(c).FillWidth().Gap(3).Children(func() {
				ui.Text(c, title).FontSize(11.5).TextColor(t.TextMuted)
				ui.Text(c, strings.Join(items, tr("、"))).FontSize(13).LineHeight(1.45).FillWidth()
			})
		}
		list(tr("一起过来的登录方式"), ways)
		list(tr("一起过来的设备"), o.Devices)
		ui.Text(c, tr("合并后不能再分开。那边的恢复码会作废，这边的照常能用；装着旧版 App 的设备要重新登录一次。")).
			FontSize(12).LineHeight(1.45).TextColor(t.TextMuted).FillWidth()
		a.sheetButtons(c, "merge", &a.mergeAsk, func() bool {
			return macButton(c.Key("merge-go"), tr("合并"), true).Clicked()
		}, a.mergeAccount)
	})
}

// sheetButtons is a question's last row, 取消 and what goes ahead, with the error of a call that failed.
func (a *App) sheetButtons(c *ui.Context, key string, open *bool, confirm func() bool, do func()) {
	if a.acctErr != "" {
		ui.Text(c, a.acctErr).FontSize(12).LineHeight(1.4).TextColor(c.Theme().Danger).FillWidth()
	}
	ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
		ui.Spacer(c)
		if a.acctBusy {
			ui.Spinner(c).Size(16, 16)
			return
		}
		if macButton(c.Key(key+"-cancel"), tr("取消"), false).Clicked() {
			*open, a.acctErr = false, ""
		}
		if confirm() {
			do()
		}
	})
}

func (a *App) mergeAccount() {
	var st accountsession.Status
	a.accountCall(func() (err error) { st, err = a.acct.Merge(); return err }, func(err error) {
		if err != nil {
			return
		}
		a.mergeAsk, a.acctMerge = false, nil
		a.acctLinkPassword, a.acctNewPassDraft = false, ""
		a.acctStatus = st
		a.acctNote = tr("已合并。那些设备联网后会自动过来。")
		a.pushChainToHost()
		a.refreshAccount()
	})
}

func (a *App) renderDeleteAccountSheet(c *ui.Context) {
	note := fmt.Sprintf(tr("登录方式、设备列表、昵称和头像会立即删除，不能恢复。账号里的 %d 台设备都会退出登录。连这台电脑可能要重新点允许；其他电脑仍让以前允许过的设备连接。"), max(1, len(a.acctStatus.Devices)))
	macDialog(c, &a.deleteAsk, tr("注销账号？"), note, func() {
		a.sheetButtons(c, "delete", &a.deleteAsk, func() bool { return dangerButton(c, "delete-go", tr("注销")) }, a.deleteAccount)
	})
}

func (a *App) deleteAccount() {
	a.accountCall(a.acct.DeleteAccount, func(err error) {
		if err != nil {
			return
		}
		a.deleteAsk = false
		a.settings.AccountUser, a.settings.LastSignInWay = "", ""
		a.saveSettings()
		a.acctUserDraft = ""
		a.acctStatus, a.acctSignIns, a.acctNewCode = accountsession.Status{}, nil, ""
		a.acctNote = tr("账号已注销")
		a.pushChainToHost()
	})
}
