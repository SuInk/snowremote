package uiapp

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/account"
	"anyremote/internal/accountsession"
	"anyremote/internal/oauth"
)

// MARK: - Sign in with GitHub, Discord or Google
//
// The account service says which ways it takes (/v1/auth/providers). GitHub's and Discord's pages are
// opened in the browser and come back as anyremote://auth/github or /discord deep links (HandleOpenURL); Google's comes back
// to a loopback address this app listens on. Either way the service gets what it checks, and the
// device is signed in as with a password.

// oauthState is a sign-in with GitHub or Google on its way.
type oauthState struct {
	providers   *account.Providers
	providersAt time.Time
	loading     bool
	// providersFailed: the service couldn't be asked and nothing was fetched before; the sign-in
	// page offers 重试 rather than asking again on every frame.
	providersFailed bool

	busy       string      // "github", "discord" or "google" while the browser is out
	link       bool        // the page out is to add the provider to the signed-in account, not to sign in
	flow       *oauth.Flow // the GitHub or Discord page opened, to check the deep link against
	cancel     context.CancelFunc
	open       string // a page to open on the next frame (from a goroutine, which has no Context)
	opened     string // the page last opened, for 重新打开
	flowID     uint64 // invalidates pending work on cancel, even when restarting the same provider
	pageAction uint64
	pageNote   string
	pageError  bool
}

const providersFresh = 5 * time.Minute

// loadProviders asks the service how it can be signed in to, when it wasn't asked lately.
func (a *App) loadProviders() {
	o := &a.oauth
	if o.providers == nil && a.settings.SignInProviders != nil {
		o.providers = a.settings.SignInProviders // the buttons now; the fresh answer follows
	}
	if o.loading || o.providersFailed || (o.providers != nil && time.Since(o.providersAt) < providersFresh) {
		return
	}
	o.loading = true
	svc := a.accountService()
	go func() {
		p, err := accountsession.Providers(svc)
		a.runUI(func() {
			o.loading = false
			o.providersAt = time.Now()
			if err == nil {
				o.providers = &p
				if !reflect.DeepEqual(a.settings.SignInProviders, &p) {
					a.settings.SignInProviders = &p
					a.saveSettings()
				}
			}
			// What was fetched before still holds; with nothing yet, wait for 重试.
			o.providersFailed = err != nil && o.providers == nil
		})
	}()
}

// retryProviders is the sign-in page's 重试.
func (a *App) retryProviders() {
	a.oauth.providersFailed = false
	a.loadProviders()
}

func (a *App) githubOn() bool {
	p := a.oauth.providers
	return p != nil && p.GitHub != nil && p.GitHub.ClientID != ""
}

func (a *App) googleOn() bool {
	p := a.oauth.providers
	return p != nil && p.Google && p.GoogleClients != nil && p.GoogleClients.DesktopClientID != ""
}

// appleOn: the service takes Sign in with Apple on Apple's web page (it has a Services ID).
func (a *App) appleOn() bool {
	p := a.oauth.providers
	return p != nil && p.AppleWeb != nil && p.AppleWeb.ClientID != ""
}

func (a *App) discordOn() bool {
	p := a.oauth.providers
	return p != nil && p.Discord != nil && p.Discord.ClientID != ""
}

func (a *App) xOn() bool {
	p := a.oauth.providers
	return p != nil && p.X != nil && p.X.ClientID != ""
}

func (a *App) vercelOn() bool {
	p := a.oauth.providers
	return p != nil && p.Vercel != nil && p.Vercel.ClientID != ""
}

func (a *App) passkeyOn() bool {
	p := a.oauth.providers
	return p != nil && p.Passkey
}

// signInWithCode opens X's or Vercel's page (provider "x", "vercel"); like GitHub's, it comes back as
// a deep link. With link, the account is added to the signed-in account instead.
func (a *App) signInWithCode(c *ui.Context, provider string, link bool) {
	if a.acctBusy {
		return
	}
	p := a.oauth.providers
	switch {
	case provider == "x" && a.xOn():
		a.openCodeFlow(c, oauth.BeginX(p.X.ClientID, p.X.RedirectURI), link)
	case provider == "vercel" && a.vercelOn():
		a.openCodeFlow(c, oauth.BeginVercel(p.Vercel.ClientID, p.Vercel.RedirectURI), link)
	}
}

// signInWithPasskey opens the account service's passkey page in the browser; it comes back as
// anyremote://auth/passkey with a code.
func (a *App) signInWithPasskey(c *ui.Context) {
	if !a.passkeyOn() || a.acctBusy {
		return
	}
	a.openCodeFlow(c, oauth.BeginPasskey(a.accountService(), a.acctSignupMode || a.emailMode == "register"), false)
}

// addPasskey opens the page that adds a passkey to the signed-in account; it comes back as
// anyremote://auth/passkey?linked=1.
func (a *App) addPasskey() {
	if a.acctBusy || a.acct == nil {
		return
	}
	a.cancelOAuth()
	sess := a.acct
	a.oauth.busy, a.oauth.link = "passkey", true
	id := a.oauth.flowID
	a.acctErr, a.acctNote = "", ""
	go func() {
		u, err := sess.PasskeyAddURL()
		a.runUI(func() {
			if id != a.oauth.flowID || a.oauth.busy != "passkey" {
				return
			}
			if err != nil {
				a.oauth.busy, a.oauth.link = "", false
				a.acctErr = err.Error()
				return
			}
			a.oauth.open = u
		})
	}()
}

// passkeyAdded is anyremote://auth/passkey?linked=1: the page added a passkey to the account.
func (a *App) passkeyAdded() {
	if a.oauth.busy == "passkey" && a.oauth.link {
		a.oauth.busy, a.oauth.link = "", false
	}
	a.acctNote = tr("已添加 Passkey，以后也可以用它登录")
	a.refreshAccount()
}

// signInWithGitHub opens GitHub's page; the answer comes back through HandleOpenURL. With link, the
// GitHub account is added to the signed-in account instead.
func (a *App) signInWithGitHub(c *ui.Context, link bool) {
	if !a.githubOn() || a.acctBusy {
		return
	}
	p := a.oauth.providers.GitHub
	a.openCodeFlow(c, oauth.BeginGitHub(p.ClientID, p.RedirectURI), link)
}

// signInWithDiscord is signInWithGitHub for Discord.
func (a *App) signInWithDiscord(c *ui.Context, link bool) {
	if !a.discordOn() || a.acctBusy {
		return
	}
	p := a.oauth.providers.Discord
	a.openCodeFlow(c, oauth.BeginDiscord(p.ClientID, p.RedirectURI), link)
}

// signInWithApple opens Apple's sign-in page; Apple posts its answer to the service, which bounces it
// back as anyremote://auth/apple (HandleOpenURL).
func (a *App) signInWithApple(c *ui.Context, link bool) {
	if !a.appleOn() || a.acctBusy {
		return
	}
	p := a.oauth.providers.AppleWeb
	a.openCodeFlow(c, oauth.BeginApple(p.ClientID, p.RedirectURI), link)
}

// openCodeFlow opens the page of a provider that answers with a deep link (GitHub, Discord).
func (a *App) openCodeFlow(c *ui.Context, f *oauth.Flow, link bool) {
	a.cancelOAuth()
	a.oauth.flow, a.oauth.busy, a.oauth.link = f, f.Provider, link
	a.acctErr, a.acctNote = "", ""
	a.openOAuthPage(c, f.URL)
}

// Never display the OS error: on Windows it includes the full authorization URL.
func (a *App) openOAuthPage(c *ui.Context, u string) {
	o := &a.oauth
	o.opened, o.pageNote, o.pageError = u, "", false
	o.pageAction++
	action := o.pageAction
	c.OpenURLThen(u, func(err error) {
		if action != o.pageAction || o.busy == "" || err == nil {
			return
		}
		if o.link {
			a.cancelOAuth()
			a.acctErr = tr("无法打开浏览器，请检查默认浏览器设置后重试。")
			return
		}
		o.pageNote, o.pageError = tr("无法打开浏览器，请复制登录链接手动打开。"), true
	})
}

func (a *App) copyLoginLink(c *ui.Context) {
	o := &a.oauth
	if o.busy == "" || o.link || o.opened == "" {
		return
	}
	o.pageAction++
	action := o.pageAction
	c.WriteClipboardThen(o.opened, func(err error) {
		if action != o.pageAction || o.busy == "" {
			return
		}
		o.pageError = err != nil
		if err != nil {
			o.pageNote = tr("复制失败，请重试。")
		} else {
			o.pageNote = tr("链接已复制，请在本机浏览器中打开。")
		}
	})
}

// oauthCallback says which provider a deep link answers for ("github", "discord"), else "".
func oauthCallback(raw string) string {
	low := strings.ToLower(raw)
	for _, p := range []string{"github", "discord", "x", "vercel", "passkey", "apple"} {
		if strings.HasPrefix(low, "anyremote://auth/"+p) {
			return p
		}
	}
	return ""
}

func providerName(p string) string {
	switch p {
	case "github":
		return "GitHub"
	case "discord":
		return "Discord"
	case "google":
		return "Google"
	case "x":
		return "X"
	case "vercel":
		return "Vercel"
	case "passkey":
		return "Passkey"
	case "apple":
		return "Apple"
	}
	return p
}

// finishCodeFlow takes a provider's answer, the deep link the service's callback bounced the browser to.
func (a *App) finishCodeFlow(provider, raw string) {
	if provider == "passkey" && strings.Contains(raw, "linked=1") {
		a.passkeyAdded()
		return
	}
	f := a.oauth.flow
	if f == nil || f.Provider != provider {
		return
	}
	a.oauth.flow = nil
	link := a.oauth.link
	if provider == "apple" {
		a.finishApple(f, raw, link)
		return
	}
	code, err := f.CodeFromURL(raw)
	a.oauth.busy = ""
	if err != nil {
		if !errors.Is(err, oauth.ErrCanceled) {
			a.acctErr = err.Error()
		}
		return
	}
	svc := a.accountService()
	var st accountsession.Status
	if link {
		a.accountCall(func() (err error) {
			switch provider {
			case "discord":
				st, err = a.acct.LinkDiscord(code, f.Verifier)
			case "github":
				st, err = a.acct.LinkGitHub(code, f.Verifier)
			default:
				st, err = a.acct.LinkCode(provider, code, f.Verifier)
			}
			return err
		}, func(err error) { a.afterLink(st, err, providerName(provider)) })
		return
	}
	a.accountCall(func() (err error) {
		switch provider {
		case "discord":
			st, err = a.acct.DiscordSignIn(svc, code, f.Verifier)
		case "github":
			st, err = a.acct.GitHubSignIn(svc, code, f.Verifier)
		case "passkey":
			st, err = a.acct.PasskeySignIn(svc, code, f.Verifier)
		default:
			st, err = a.acct.CodeSignIn(svc, provider, code, f.Verifier)
		}
		return err
	}, func(err error) {
		if err == nil {
			a.afterSignIn(st)
		}
	})
}

// finishApple signs in (or links) with the identity token Apple's page came back with.
func (a *App) finishApple(f *oauth.Flow, raw string, link bool) {
	a.oauth.busy = ""
	tok, code, err := f.AppleFromURL(raw)
	if err != nil {
		if !errors.Is(err, oauth.ErrCanceled) {
			a.acctErr = err.Error()
		}
		return
	}
	var st accountsession.Status
	if link {
		a.accountCall(func() (err error) {
			st, err = a.acct.LinkApple(tok, f.Nonce.Raw, code)
			return err
		}, func(err error) { a.afterLink(st, err, "Apple") })
		return
	}
	svc := a.accountService()
	a.accountCall(func() (err error) {
		st, err = a.acct.AppleSignIn(svc, tok, f.Nonce.Raw, code)
		return err
	}, func(err error) {
		if err == nil {
			a.afterSignIn(st)
		}
	})
}

// signInWithGoogle opens Google's page and waits for it on a loopback address. With link, the Google
// account is added to the signed-in account instead.
func (a *App) signInWithGoogle(link bool) {
	if !a.googleOn() || a.acctBusy {
		return
	}
	a.cancelOAuth()
	gc := *a.oauth.providers.GoogleClients
	svc := a.accountService()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	a.oauth.cancel, a.oauth.busy, a.oauth.link = cancel, "google", link
	id := a.oauth.flowID
	a.acctErr, a.acctNote = "", ""
	open := func(u string) error {
		a.runUI(func() {
			if id == a.oauth.flowID && a.oauth.busy == "google" {
				a.oauth.open = u
			}
		})
		return nil
	}
	go func() {
		defer cancel()
		tok, nonce, err := oauth.GoogleLoopback(ctx, gc.DesktopClientID, gc.DesktopClientSecret, open)
		a.runUI(func() {
			if id != a.oauth.flowID || a.oauth.busy != "google" {
				return // given up in the meantime
			}
			a.oauth.busy, a.oauth.cancel = "", nil
			if err != nil {
				if !errors.Is(err, oauth.ErrCanceled) {
					a.acctErr = err.Error()
				}
				return
			}
			var st accountsession.Status
			if link {
				a.accountCall(func() (err error) {
					st, err = a.acct.LinkGoogle(tok, nonce)
					return err
				}, func(err error) { a.afterLink(st, err, "Google") })
				return
			}
			a.accountCall(func() (err error) {
				st, err = a.acct.GoogleSignIn(svc, tok, nonce)
				return err
			}, func(err error) {
				if err == nil {
					a.afterSignIn(st)
				}
			})
		})
	}()
}

// cancelOAuth gives up a sign-in whose page is out in the browser.
func (a *App) cancelOAuth() {
	if a.oauth.cancel != nil {
		a.oauth.cancel()
	}
	a.oauth.cancel, a.oauth.flow, a.oauth.busy, a.oauth.link, a.oauth.opened = nil, nil, "", false, ""
	a.oauth.flowID++
	a.oauth.pageAction++
	a.oauth.open, a.oauth.pageNote, a.oauth.pageError = "", "", false
}

// afterLink shows the account with the GitHub or Google account just added.
func (a *App) afterLink(st accountsession.Status, err error, name string) {
	if err != nil {
		return // accountCall shows it
	}
	if a.mergeAsked(st) {
		return
	}
	a.acctStatus, a.acctFetchedAt = st, time.Now()
	a.acctNote = fmt.Sprintf(tr("已绑定 %s，以后也可以用它登录"), name)
}

// renderOAuthButtons is 使用 GitHub/Google 登录 under the password form, for the ways the service takes.
func (a *App) renderOAuthButtons(c *ui.Context) {
	a.loadProviders()
	a.openPendingOAuthPage(c)
	type way struct {
		key, name string
		icon      *ui.SVG
		start     func()
	}
	var ways []way
	if a.githubOn() {
		ways = append(ways, way{"oauth-github", "GitHub", svgGitHubMark, func() { a.signInWithGitHub(c, false) }})
	}
	if a.googleOn() {
		ways = append(ways, way{"oauth-google", "Google", svgGoogleG, func() { a.signInWithGoogle(false) }})
	}
	if a.discordOn() && a.offersRareWay("discord") {
		ways = append(ways, way{"oauth-discord", "Discord", svgDiscord, func() { a.signInWithDiscord(c, false) }})
	}
	if a.xOn() {
		ways = append(ways, way{"oauth-x", "X", svgXMark, func() { a.signInWithCode(c, "x", false) }})
	}
	if a.vercelOn() && a.offersRareWay("vercel") {
		ways = append(ways, way{"oauth-vercel", "Vercel", svgVercel, func() { a.signInWithCode(c, "vercel", false) }})
	}
	if len(ways) == 0 && !a.passkeyOn() {
		return
	}
	t := c.Theme()
	ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Margin(6, 0, 2, 0).Children(func() {
		ui.Box(c).Grow(1).Height(1).Background(t.Text.Alpha(0.1))
		ui.Text(c, tr("或")).FontSize(11.5).TextColor(t.TextMuted)
		ui.Box(c).Grow(1).Height(1).Background(t.Text.Alpha(0.1))
	})
	if b := a.oauth.busy; b != "" && !a.oauth.link {
		a.renderWaitingFoot(c)
		return
	}
	button := func(key, label, text string, icon func()) ui.Element {
		b := ui.ButtonBase(c.Key(key)).FillWidth().Height(32).Radius(8).Gap(8).Center().Label(label).Tooltip(label).FocusRing(false).
			Border(1, t.Text.Alpha(0.14))
		if b.Hovered() {
			b.Background(t.Text.Alpha(0.05))
		}
		b.Children(func() {
			icon()
			ui.Text(c, text).FontSize(13).FontWeight(500).SingleLine()
		})
		return b
	}
	if a.passkeyOn() {
		if button("oauth-passkey", tr("使用 Passkey 登录"), tr("使用 Passkey 登录"), func() {
			sf(c, "person.badge.key.fill", svgKey, 15).Color(t.Text)
		}).Clicked() && !a.acctBusy {
			a.signInWithPasskey(c)
		}
	}
	// Two providers or fewer: a full-width button each; more: two to a row, by name.
	if len(ways) <= 2 {
		for _, w := range ways {
			w := w
			label := fmt.Sprintf(tr("使用 %s 登录"), w.name)
			if button(w.key, label, label, func() { brandIcon(c, w.icon, 16) }).Clicked() && !a.acctBusy {
				w.start()
			}
		}
		return
	}
	for i := 0; i < len(ways); i += 2 {
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			for _, w := range ways[i:min(i+2, len(ways))] {
				w := w
				label := fmt.Sprintf(tr("使用 %s 登录"), w.name)
				if button(w.key, label, w.name, func() { brandIcon(c, w.icon, 15) }).Grow(1).Basis(0).Clicked() && !a.acctBusy {
					w.start()
				}
			}
		})
	}
}

var (
	svgGitHubMark = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="currentColor"><path d="M8 0C3.58 0 0 3.58 0 8c0 3.54 2.29 6.53 5.47 7.59.4.07.55-.17.55-.38 0-.19-.01-.82-.01-1.49-2.01.37-2.53-.49-2.69-.94-.09-.23-.48-.94-.82-1.13-.28-.15-.68-.52-.01-.53.63-.01 1.08.58 1.23.82.72 1.21 1.87.87 2.33.66.07-.52.28-.87.51-1.07-1.78-.2-3.64-.89-3.64-3.95 0-.87.31-1.59.82-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82.64-.18 1.32-.27 2-.27.68 0 1.36.09 2 .27 1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.27.82 2.15 0 3.07-1.87 3.75-3.65 3.95.29.25.54.73.54 1.48 0 1.07-.01 1.93-.01 2.2 0 .21.15.46.55.38A8.013 8.013 0 0016 8c0-4.42-3.58-8-8-8z"/></svg>`))
	svgAppleLogo  = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="currentColor" d="M16.37 12.73c-.02-2.33 1.9-3.45 1.99-3.5-1.09-1.59-2.78-1.81-3.38-1.83-1.44-.15-2.81.85-3.54.85-.73 0-1.86-.83-3.06-.81-1.57.02-3.02.92-3.83 2.33-1.63 2.83-.42 7.02 1.17 9.32.78 1.12 1.7 2.38 2.92 2.34 1.17-.05 1.61-.76 3.03-.76 1.41 0 1.81.76 3.05.73 1.26-.02 2.06-1.14 2.83-2.27.89-1.3 1.26-2.56 1.28-2.62-.03-.01-2.45-.94-2.46-3.78zM14.05 5.88c.64-.78 1.08-1.87.96-2.95-.93.04-2.06.62-2.72 1.4-.6.69-1.12 1.79-.98 2.85 1.04.08 2.1-.53 2.74-1.3z"/></svg>`))
	svgDiscord    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="#5865F2" d="M20.317 4.37a19.79 19.79 0 0 0-4.885-1.515.074.074 0 0 0-.079.037c-.21.375-.444.864-.608 1.25a18.27 18.27 0 0 0-5.487 0 12.64 12.64 0 0 0-.617-1.25.077.077 0 0 0-.079-.037A19.74 19.74 0 0 0 3.677 4.37a.07.07 0 0 0-.032.027C.533 9.046-.32 13.58.099 18.057a.082.082 0 0 0 .031.057 19.9 19.9 0 0 0 5.993 3.03.078.078 0 0 0 .084-.028c.462-.63.874-1.295 1.226-1.994a.076.076 0 0 0-.041-.106 13.1 13.1 0 0 1-1.872-.892.077.077 0 0 1-.008-.128c.126-.094.252-.192.372-.291a.074.074 0 0 1 .077-.01c3.928 1.793 8.18 1.793 12.062 0a.074.074 0 0 1 .078.01c.12.098.246.198.373.292a.077.077 0 0 1-.006.127 12.3 12.3 0 0 1-1.873.892.077.077 0 0 0-.041.107c.36.698.772 1.362 1.225 1.993a.076.076 0 0 0 .084.028 19.84 19.84 0 0 0 6.002-3.03.077.077 0 0 0 .032-.054c.5-5.177-.838-9.674-3.549-13.66a.061.061 0 0 0-.031-.03zM8.02 15.33c-1.183 0-2.157-1.085-2.157-2.419 0-1.333.956-2.419 2.157-2.419 1.21 0 2.176 1.096 2.157 2.42 0 1.333-.956 2.418-2.157 2.418zm7.975 0c-1.183 0-2.157-1.085-2.157-2.419 0-1.333.955-2.419 2.157-2.419 1.21 0 2.176 1.096 2.157 2.42 0 1.333-.946 2.418-2.157 2.418z"/></svg>`))
	svgXMark      = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor"><path d="M18.244 2.25h3.308l-7.227 8.26 8.502 11.24H16.17l-5.214-6.817L4.99 21.75H1.68l7.73-8.835L1.254 2.25H8.08l4.713 6.231zm-1.161 17.52h1.833L7.084 4.126H5.117z"/></svg>`))
	svgVercel     = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="currentColor"><path d="M12 2.5 23 21.5H1z"/></svg>`))
	svgKey        = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="7.5" cy="15.5" r="4.5"/><path d="m10.7 12.3 9.8-9.8M17 6l3 3M14.5 8.5l2 2"/></svg>`))
	svgGoogleG    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 48 48"><path fill="#EA4335" d="M24 9.5c3.54 0 6.71 1.22 9.21 3.6l6.85-6.85C35.9 2.38 30.47 0 24 0 14.62 0 6.51 5.38 2.56 13.22l7.98 6.19C12.43 13.72 17.74 9.5 24 9.5z"/><path fill="#4285F4" d="M46.98 24.55c0-1.57-.15-3.09-.38-4.55H24v9.02h12.94c-.58 2.96-2.26 5.48-4.78 7.18l7.73 6c4.51-4.18 7.09-10.36 7.09-17.65z"/><path fill="#FBBC05" d="M10.53 28.59c-.48-1.45-.76-2.99-.76-4.59s.27-3.14.76-4.59l-7.98-6.19C.92 16.46 0 20.12 0 24c0 3.88.92 7.54 2.56 10.78l7.97-6.19z"/><path fill="#34A853" d="M24 48c6.48 0 11.93-2.13 15.89-5.81l-7.73-6c-2.15 1.45-4.92 2.3-8.16 2.3-6.26 0-11.57-4.22-13.47-9.91l-7.98 6.19C6.51 42.62 14.62 48 24 48z"/></svg>`))
)

// openPendingOAuthPage opens the page a goroutine asked for (Google's), remembering it for 重新打开.
func (a *App) openPendingOAuthPage(c *ui.Context) {
	if u := a.oauth.open; u != "" {
		a.oauth.open = ""
		a.openOAuthPage(c, u)
	}
}

// HandleOpenURL handles snowremote:// and anyremote:// deep links: pairing and sign-in callbacks.
func (a *App) HandleOpenURL(rawURL string) {
	if rawURL == "snowremote://pair" || rawURL == "anyremote://pair" {
		a.runUI(a.openPairDialog)
		return
	}
	if p := oauthCallback(rawURL); p != "" {
		a.runUI(func() { a.finishCodeFlow(p, rawURL) })
		return
	}
	if isEmailLink(rawURL) {
		a.runUI(a.openEmailSignIn)
		return
	}
}
