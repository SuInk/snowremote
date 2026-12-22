package uiapp

import (
	"fmt"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/accountsession"
)

// MARK: - A way to sign in that no account has yet
//
// One person has one account; GitHub, Google and the rest are only ways into it. So a way nobody signed
// in with before doesn't quietly make a second account: the sign-in asks (askNewWay) whether there is
// one already. 我已有账号 goes back to the buttons, and signing in the old way adds the new one to it
// (accountsession.Session.UseExisting); 新建账号 makes the account.

// newWayAsked takes a sign-in's answer that its way has no account yet. False: it has one.
func (a *App) newWayAsked(st accountsession.Status) bool {
	if st.NewWay == nil {
		return false
	}
	a.cancelOAuth()
	a.acctNewWay, a.acctUseExisting = st.NewWay, false
	return true
}

func (a *App) forgetNewWay() {
	if a.acctNewWay != nil && a.acct != nil {
		sess := a.acct
		go sess.ForgetNewWay() // it waits for a call under way
	}
	a.acctNewWay, a.acctUseExisting = nil, false
}

// askingNewWay: the sign-in shows the question instead of the buttons.
func (a *App) askingNewWay() bool { return a.acctNewWay != nil && !a.acctUseExisting }

// signInDoneText is what to say once signed in: whether the way asked about was added.
func signInDoneText(st accountsession.Status, asked *accountsession.NewWay) string {
	switch {
	case st.Linked != "":
		return fmt.Sprintf(tr("已登录，并绑定了 %s"), providerName(st.Linked))
	case st.LinkError != "" && asked != nil:
		return fmt.Sprintf(tr("已登录，但没能绑定 %s：%s"), providerName(asked.Provider), st.LinkError)
	}
	return tr("已登录")
}

func (a *App) renderNewWay(c *ui.Context) {
	t := c.Theme()
	name := providerName(a.acctNewWay.Provider)
	who := name
	if l := a.acctNewWay.Label; l != "" {
		who = name + " (" + l + ")"
	}
	ui.Text(c, fmt.Sprintf(tr("%s 还没有对应的账号。如果你以前用别的方式登录过，选「我已有账号」，电脑和手机才会在一起。"), who)).
		FontSize(12.5).LineHeight(1.5).TextColor(t.TextMuted).FillWidth()
	ui.Box(c).Height(4)
	choice := func(key, title, sub string) bool {
		b := ui.ButtonBase(c.Key(key)).FillWidth().Padding(11, 14).Radius(10).Label(title).FocusRing(false).Disabled(a.acctBusy)
		bg := t.Text.Alpha(0.04)
		if b.Hovered() {
			bg = t.Text.Alpha(0.09)
		}
		b.Background(bg).Border(0.5, t.Text.Alpha(0.16)).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
				ui.Text(c, title).FontSize(13).FontWeight(600)
				ui.Text(c, sub).FontSize(11.5).LineHeight(1.4).TextColor(t.TextMuted)
			})
		})
		return b.Clicked() && !a.acctBusy
	}
	if choice("newway-existing", tr("我已有账号"), fmt.Sprintf(tr("用原来的方式登录一次，%s 会自动绑上去"), name)) {
		a.acctUseExisting, a.acctErr = true, ""
		a.acct.UseExisting()
	}
	if choice("newway-create", tr("新建账号"), tr("第一次用 AnyRemote")) {
		var st accountsession.Status
		a.accountCall(func() (err error) { st, err = a.acct.CreateNew(); return err }, func(err error) {
			if err == nil {
				a.afterSignIn(st)
			}
		})
	}
	if a.acctBusy {
		ui.Spinner(c).Size(16, 16).AlignSelf(ui.Center)
	}
	if a.acctErr != "" {
		ui.Text(c, a.acctErr).FontSize(12).LineHeight(1.4).TextColor(t.Danger).Padding(0, 2)
	}
}

// askSignOut asks before this computer leaves its account: from away, the account's phones may have no
// other way in.
func (a *App) askSignOut() { a.signOutAsk = true }

func (a *App) renderSignOutSheet(c *ui.Context) {
	macDialog(c, &a.signOutAsk, tr("退出登录？"),
		tr("这台电脑会离开账号。账号里的手机和其他电脑要重新配对才能连上它；你在外面时，可能就连不上了。"), func() {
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
