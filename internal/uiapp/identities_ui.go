package uiapp

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/account"
	"anyremote/internal/accountsession"
)

// MARK: - Ways to sign in (binding GitHub, Google and a password to the account)

// identityFor is the account's sign-in with provider, if it has one.
func (a *App) identityFor(provider string) (account.IdentitySummary, bool) {
	for _, i := range a.acctStatus.Identities {
		if i.Provider == provider {
			return i, true
		}
	}
	return account.IdentitySummary{}, false
}

// accountDisplayName is who is signed in: the username, else the first address a sign-in carries.
func (a *App) accountDisplayName() string {
	if sv := a.acct.Current(); sv != nil && sv.Username != "" {
		return sv.Username
	}
	for _, i := range a.acctStatus.Identities {
		if i.Username != "" {
			return i.Username
		}
	}
	for _, i := range a.acctStatus.Identities {
		if i.Email != "" {
			return i.Email
		}
	}
	if a.settings.AccountUser != "" {
		return a.settings.AccountUser
	}
	return tr("AnyRemote 账号")
}

// unlinkIdentity removes a way to sign in, after a second click on the same row.
func (a *App) unlinkIdentity(id string) {
	if a.acctConfirmUnlink != id {
		a.acctConfirmUnlink = id
		return
	}
	a.acctConfirmUnlink = ""
	var st accountsession.Status
	a.accountCall(func() (err error) { st, err = a.acct.Unlink(id); return err }, func(err error) {
		if err == nil {
			a.acctStatus = st
			a.acctNote = tr("已解绑")
		}
	})
}

// linkPassword gives an account made with GitHub or Google a username and password too.
func (a *App) linkPassword() {
	user, pass := strings.TrimSpace(a.acctUserDraft), a.acctNewPassDraft
	if user == "" || pass == "" {
		a.acctErr = tr("请填写用户名和密码")
		return
	}
	var st accountsession.Status
	a.accountCall(func() (err error) { st, err = a.acct.LinkPassword(user, pass); return err }, func(err error) {
		if err == nil && a.mergeAsked(st) {
			return
		}
		if err == nil {
			a.acctStatus = st
			a.acctLinkPassword, a.acctNewPassDraft = false, ""
			a.settings.AccountUser = user
			a.saveSettings()
			a.acctNote = tr("已设置用户名和密码")
		}
	})
}

// signInWaysShown is which of the ways to sign in a page lists.
type signInWaysShown int

const (
	waysAll   signInWaysShown = iota
	waysBound                 // the account's, with a row to the page of the others
	waysOther                 // those not bound yet
)

// unboundWays names the ways to sign in that can still be bound.
func (a *App) unboundWays() []string {
	var names []string
	for _, w := range []struct {
		id, name string
		on       bool
	}{{account.ProviderApple, "Apple", a.appleOn()}, {account.ProviderGitHub, "GitHub", a.githubOn()},
		{account.ProviderGoogle, "Google", a.googleOn()}, {account.ProviderDiscord, "Discord", a.discordOn()},
		{account.ProviderVercel, "Vercel", a.vercelOn()}, {account.ProviderX, "X", a.xOn()}} {
		if _, ok := a.identityFor(w.id); !ok && w.on {
			names = append(names, w.name)
		}
	}
	if a.passkeyOn() {
		names = append(names, "Passkey")
	}
	if _, ok := a.identityFor(account.ProviderPassword); !ok {
		names = append(names, tr("用户名和密码"))
	}
	return names
}

// renderSignInMethods lists the account's ways to sign in: each can be bound or unbound here, and the
// last one stays so the account can always be signed in to.
func (a *App) renderSignInMethods(c *ui.Context, which signInWaysShown) {
	a.loadProviders()
	if u := a.oauth.open; u != "" {
		a.oauth.open = ""
		c.OpenURL(u)
	}
	t := c.Theme()
	only := len(a.acctStatus.Identities) <= 1
	bound, other := which != waysOther, which != waysBound
	shows := func(ok, on bool) bool { return ok && bound || !ok && on && other }

	row := func(key string, icon func(), title, sub string, trailing func()) {
		ui.Row(c.Key(key)).FillWidth().MinHeight(macOr(44, 60)).Padding(macOr(7, 10), macOr(12, 16)).Gap(macOr(10, 14)).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(macOr(18, 22), macOr(18, 22)).Center().Children(icon)
			ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
				ui.Text(c, title).FontSize(macOr(13, 16)).SingleLine()
				if sub != "" {
					ui.Text(c, sub).FontSize(macOr(11.5, 12.5)).TextColor(t.TextMuted).SingleLine().TruncateMiddle()
				}
			})
			trailing()
		})
	}
	brand := func(svg *ui.SVG) func() {
		return func() { ui.Icon(c, svg).Size(macOr(16, 20), macOr(16, 20)).TextColor(t.Text) }
	}
	// action is the trailing button: 绑定 when unbound, 解绑 (then 确认解绑) when bound.
	action := func(key string, id account.IdentitySummary, bound bool, bind func()) func() {
		return func() {
			if busy := a.oauth.busy; busy != "" && a.oauth.link && strings.HasPrefix(key, busy) {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Spinner(c).Size(13, 13)
					if macLink(c, key+"-cancel", tr("取消")) {
						a.cancelOAuth()
					}
				})
				return
			}
			if !bound {
				if pillButton(c.Key(key+"-bind"), tr("绑定"), false, 30).Clicked() && !a.acctBusy {
					a.acctConfirmUnlink = ""
					bind()
				}
				return
			}
			if only {
				ui.Text(c, tr("唯一的登录方式")).FontSize(macOr(11.5, 12.5)).TextColor(t.TextMuted)
				return
			}
			label := tr("解绑")
			if a.acctConfirmUnlink == id.ID {
				label = tr("确认解绑")
			}
			if pillButton(c.Key(key+"-unbind"), label, false, 30).Clicked() && !a.acctBusy {
				a.unlinkIdentity(id.ID)
			}
		}
	}

	ui.Column(c).FillWidth().Gap(8).Children(func() {
		if which != waysOther { // its page says it
			sectionHeader(c, tr("登录方式"), "")
		}
		groupedCard(c, func() {
			first := true
			divider := func() {
				if !first {
					ui.Divider(c).Margin(0, 0, 0, macOr(40, 52))
				}
				first = false
			}

			pw, hasPw := a.identityFor(account.ProviderPassword)
			if shows(hasPw, true) {
				divider()
				sub := tr("未设置")
				if hasPw {
					sub = pw.Username
				}
				row("id-password", func() { sf(c, "key", svgLock, macOr(15, 19)).Color(t.Text) }, tr("用户名和密码"), sub,
					action("password", pw, hasPw, func() {
						a.acctLinkPassword, a.acctErr, a.acctNote = true, "", ""
					}))
			}
			if a.acctLinkPassword && !hasPw && other {
				ui.Column(c).FillWidth().Gap(8).Padding(0, macOr(12, 16), macOr(10, 14), macOr(12, 16)).Children(func() {
					a.accountInput(c, "id-pw-user", tr("用户名"), &a.acctUserDraft, tr("字母、数字"), false)
					a.accountInput(c, "id-pw-pass", tr("密码"), &a.acctNewPassDraft, tr("至少 8 位"), true)
					ui.Row(c).FillWidth().Gap(8).Children(func() {
						if pillButton(c.Key("id-pw-cancel"), tr("取消"), false, 36).Grow(1).Clicked() {
							a.acctLinkPassword, a.acctNewPassDraft = false, ""
						}
						if pillButton(c.Key("id-pw-save"), tr("保存"), true, 36).Grow(1).Clicked() {
							a.linkPassword()
						}
					})
				})
			}

			if gh, ok := a.identityFor(account.ProviderGitHub); shows(ok, a.githubOn()) {
				divider()
				sub := tr("未绑定")
				if ok {
					sub = gh.Email
					if sub == "" {
						sub = tr("已绑定")
					}
				}
				row("id-github", brand(svgGitHubMark), "GitHub", sub, action("github", gh, ok, func() { a.signInWithGitHub(c, true) }))
			}
			if g, ok := a.identityFor(account.ProviderGoogle); shows(ok, a.googleOn()) {
				divider()
				sub := tr("未绑定")
				if ok {
					sub = g.Email
					if sub == "" {
						sub = tr("已绑定")
					}
				}
				row("id-google", brand(svgGoogleG), "Google", sub, action("google", g, ok, func() { a.signInWithGoogle(true) }))
			}
			if d, ok := a.identityFor(account.ProviderDiscord); shows(ok, a.discordOn()) {
				divider()
				sub := tr("未绑定")
				if ok {
					sub = d.Email
					if sub == "" {
						sub = tr("已绑定")
					}
				}
				row("id-discord", brand(svgDiscord), "Discord", sub, action("discord", d, ok, func() { a.signInWithDiscord(c, true) }))
			}
			for _, pv := range []struct {
				id, name string
				svg      *ui.SVG
				on       bool
			}{{account.ProviderX, "X", svgXMark, a.xOn()}, {account.ProviderVercel, "Vercel", svgVercel, a.vercelOn()}} {
				pv := pv
				if ident, ok := a.identityFor(pv.id); shows(ok, pv.on) {
					divider()
					sub := tr("未绑定")
					if ok {
						sub = ident.Email
						if sub == "" {
							sub = tr("已绑定")
						}
					}
					row("id-"+pv.id, brand(pv.svg), pv.name, sub, action(pv.id, ident, ok, func() { a.signInWithCode(c, pv.id, true) }))
				}
			}
			// Passkeys: each can be removed, and more added.
			n := 0
			for _, ident := range a.acctStatus.Identities {
				if ident.Provider != account.ProviderPasskey || !bound {
					continue
				}
				n++
				ident := ident
				divider()
				row("id-passkey-"+ident.ID, func() { sf(c, "person.badge.key.fill", svgKey, macOr(15, 19)).Color(t.Text) },
					fmt.Sprintf(tr("Passkey %d"), n), tr("已添加"), action("pk-"+ident.ID, ident, true, func() {}))
			}
			if a.passkeyOn() && other {
				divider()
				sub := tr("用指纹、面容或设备密码登录，不用记密码")
				row("id-passkey-add", func() { sf(c, "person.badge.key.fill", svgKey, macOr(15, 19)).Color(t.Text) }, "Passkey", sub, func() {
					if a.oauth.busy == "passkey" && a.oauth.link {
						ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
							ui.Spinner(c).Size(13, 13)
							if macLink(c, "passkey-add-cancel", tr("取消")) {
								a.cancelOAuth()
							}
						})
						return
					}
					label := tr("添加")
					if n > 0 {
						label = tr("再添加一个")
					}
					if pillButton(c.Key("passkey-add"), label, false, 30).Clicked() && !a.acctBusy {
						a.addPasskey()
					}
				})
			}
			if em, ok := a.identityFor(account.ProviderEmail); ok && bound {
				divider()
				row("id-email", func() { sf(c, "envelope", svgUser, macOr(15, 19)).Color(t.Text) }, tr("邮箱"), em.Email, action("email", em, true, func() {}))
			}
			if ap, ok := a.identityFor(account.ProviderApple); shows(ok, a.appleOn()) {
				divider()
				sub := tr("未绑定")
				if ok {
					sub = ap.Email
					if sub == "" {
						sub = tr("已绑定")
					}
				}
				row("id-apple", brand(svgAppleLogo), "Apple", sub, action("apple", ap, ok, func() { a.signInWithApple(c, true) }))
			}
			// After a merge the account can have two of a kind; the rows above show the first.
			seen := map[string]bool{account.ProviderPasskey: true}
			for _, ident := range a.acctStatus.Identities {
				if !seen[ident.Provider] {
					seen[ident.Provider] = ident.Provider != account.ProviderPasskey
					continue
				}
				if ident.Provider == account.ProviderPasskey || !bound {
					continue
				}
				ident := ident
				divider()
				icon := func() { sf(c, "key", svgLock, macOr(15, 19)).Color(t.Text) }
				if svg := providerMark(ident.Provider); svg != nil {
					icon = brand(svg)
				}
				row("id-more-"+ident.ID, icon, identityName(ident), firstNonEmpty(ident.Username, ident.Email, tr("已绑定")),
					action("more-"+ident.ID, ident, true, func() {}))
			}
		})
		if which == waysBound {
			prefsRows(c, func(c *ui.Context) {
				if prefsLinkRow(c, "id-more", tr("绑定其他登录方式"), strings.Join(a.unboundWays(), tr("、"))) {
					a.OpenPreferences()
					a.prefsSub = "signin-ways"
				}
			})
			ui.Text(c, tr("用哪一个登录，进的都是这个账号。")).FontSize(12).TextColor(t.TextMuted).Padding(0, 2)
			return
		}
		ui.Text(c, tr("绑定后，用其中任何一种都能登录这个账号。至少要留一种。")).FontSize(12.5).TextColor(t.TextMuted).Padding(0, 4)
	})
}
