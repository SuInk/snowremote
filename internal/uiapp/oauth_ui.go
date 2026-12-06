package uiapp

import (
	"context"
	"errors"
	"fmt"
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

	busy   string      // "github", "discord" or "google" while the browser is out
	link   bool        // the page out is to add the provider to the signed-in account, not to sign in
	flow   *oauth.Flow // the GitHub or Discord page opened, to check the deep link against
	cancel context.CancelFunc
	open   string // a page to open on the next frame (from a goroutine, which has no Context)
}

const providersFresh = 5 * time.Minute

// loadProviders asks the service how it can be signed in to, when it wasn't asked lately.
func (a *App) loadProviders() {
	o := &a.oauth
	if o.loading || (o.providers != nil && time.Since(o.providersAt) < providersFresh) {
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
			}
		})
	}()
}

func (a *App) githubOn() bool {
	p := a.oauth.providers
	return p != nil && p.GitHub != nil && p.GitHub.ClientID != ""
}

func (a *App) googleOn() bool {
	p := a.oauth.providers
	return p != nil && p.Google && p.GoogleClients != nil && p.GoogleClients.DesktopClientID != ""
}

func (a *App) discordOn() bool {
	p := a.oauth.providers
	return p != nil && p.Discord != nil && p.Discord.ClientID != ""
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

// openCodeFlow opens the page of a provider that answers with a deep link (GitHub, Discord).
func (a *App) openCodeFlow(c *ui.Context, f *oauth.Flow, link bool) {
	a.cancelOAuth()
	a.oauth.flow, a.oauth.busy, a.oauth.link = f, f.Provider, link
	a.acctErr, a.acctNote = "", ""
	c.OpenURL(f.URL)
}

// oauthCallback says which provider a deep link answers for ("github", "discord"), else "".
func oauthCallback(raw string) string {
	low := strings.ToLower(raw)
	for _, p := range []string{"github", "discord"} {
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
	}
	return p
}

// finishCodeFlow takes a provider's answer, the deep link the service's callback bounced the browser to.
func (a *App) finishCodeFlow(provider, raw string) {
	f := a.oauth.flow
	if f == nil || f.Provider != provider {
		return
	}
	a.oauth.flow = nil
	link := a.oauth.link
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
			if provider == "discord" {
				st, err = a.acct.LinkDiscord(code, f.Verifier)
			} else {
				st, err = a.acct.LinkGitHub(code, f.Verifier)
			}
			return err
		}, func(err error) { a.afterLink(st, err, providerName(provider)) })
		return
	}
	a.accountCall(func() (err error) {
		if provider == "discord" {
			st, err = a.acct.DiscordSignIn(svc, code, f.Verifier)
		} else {
			st, err = a.acct.GitHubSignIn(svc, code, f.Verifier)
		}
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
	a.acctErr, a.acctNote = "", ""
	open := func(u string) error {
		a.runUI(func() { a.oauth.open = u })
		return nil
	}
	go func() {
		defer cancel()
		tok, nonce, err := oauth.GoogleLoopback(ctx, gc.DesktopClientID, gc.DesktopClientSecret, open)
		a.runUI(func() {
			if a.oauth.busy != "google" {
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
	a.oauth.cancel, a.oauth.flow, a.oauth.busy, a.oauth.link = nil, nil, "", false
}

// afterLink shows the account with the GitHub or Google account just added.
func (a *App) afterLink(st accountsession.Status, err error, name string) {
	if err != nil {
		return // accountCall shows it
	}
	a.acctStatus, a.acctFetchedAt = st, time.Now()
	a.acctNote = fmt.Sprintf(tr("已绑定 %s，以后也可以用它登录"), name)
}

// renderOAuthButtons is 使用 GitHub/Google 登录 under the password form, for the ways the service takes.
func (a *App) renderOAuthButtons(c *ui.Context) {
	a.loadProviders()
	if u := a.oauth.open; u != "" {
		a.oauth.open = ""
		c.OpenURL(u)
	}
	if !a.githubOn() && !a.googleOn() && !a.discordOn() {
		return
	}
	t := c.Theme()
	ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Margin(6, 0, 2, 0).Children(func() {
		ui.Box(c).Grow(1).Height(1).Background(t.Text.Alpha(0.1))
		ui.Text(c, tr("或")).FontSize(11.5).TextColor(t.TextMuted)
		ui.Box(c).Grow(1).Height(1).Background(t.Text.Alpha(0.1))
	})
	if b := a.oauth.busy; b != "" && !a.oauth.link {
		name := providerName(b)
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Padding(4, 2).Children(func() {
			ui.Spinner(c).Size(14, 14)
			ui.Text(c, fmt.Sprintf(tr("在浏览器里登录 %s，完成后会回到这里。"), name)).FontSize(12).TextColor(t.TextMuted).Grow(1).MinWidth(0)
			if macLink(c, "oauth-cancel", tr("取消")) {
				a.cancelOAuth()
			}
		})
		return
	}
	provider := func(key, label string, icon *ui.SVG) bool {
		b := ui.ButtonBase(c.Key(key)).FillWidth().Height(32).Radius(8).Gap(8).Center().Label(label).FocusRing(false).
			Border(1, t.Text.Alpha(0.14))
		if b.Hovered() {
			b.Background(t.Text.Alpha(0.05))
		}
		b.Children(func() {
			ui.Icon(c, icon).Size(16, 16).TextColor(t.Text)
			ui.Text(c, label).FontSize(13).FontWeight(500)
		})
		return b.Clicked() && !a.acctBusy
	}
	if a.githubOn() && provider("oauth-github", tr("使用 GitHub 登录"), svgGitHubMark) {
		a.signInWithGitHub(c, false)
	}
	if a.googleOn() && provider("oauth-google", tr("使用 Google 登录"), svgGoogleG) {
		a.signInWithGoogle(false)
	}
	if a.discordOn() && provider("oauth-discord", tr("使用 Discord 登录"), svgDiscord) {
		a.signInWithDiscord(c, false)
	}
}

var (
	svgGitHubMark = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="currentColor"><path d="M8 0C3.58 0 0 3.58 0 8c0 3.54 2.29 6.53 5.47 7.59.4.07.55-.17.55-.38 0-.19-.01-.82-.01-1.49-2.01.37-2.53-.49-2.69-.94-.09-.23-.48-.94-.82-1.13-.28-.15-.68-.52-.01-.53.63-.01 1.08.58 1.23.82.72 1.21 1.87.87 2.33.66.07-.52.28-.87.51-1.07-1.78-.2-3.64-.89-3.64-3.95 0-.87.31-1.59.82-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82.64-.18 1.32-.27 2-.27.68 0 1.36.09 2 .27 1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.27.82 2.15 0 3.07-1.87 3.75-3.65 3.95.29.25.54.73.54 1.48 0 1.07-.01 1.93-.01 2.2 0 .21.15.46.55.38A8.013 8.013 0 0016 8c0-4.42-3.58-8-8-8z"/></svg>`))
	svgDiscord    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="#5865F2" d="M20.317 4.37a19.79 19.79 0 0 0-4.885-1.515.074.074 0 0 0-.079.037c-.21.375-.444.864-.608 1.25a18.27 18.27 0 0 0-5.487 0 12.64 12.64 0 0 0-.617-1.25.077.077 0 0 0-.079-.037A19.74 19.74 0 0 0 3.677 4.37a.07.07 0 0 0-.032.027C.533 9.046-.32 13.58.099 18.057a.082.082 0 0 0 .031.057 19.9 19.9 0 0 0 5.993 3.03.078.078 0 0 0 .084-.028c.462-.63.874-1.295 1.226-1.994a.076.076 0 0 0-.041-.106 13.1 13.1 0 0 1-1.872-.892.077.077 0 0 1-.008-.128c.126-.094.252-.192.372-.291a.074.074 0 0 1 .077-.01c3.928 1.793 8.18 1.793 12.062 0a.074.074 0 0 1 .078.01c.12.098.246.198.373.292a.077.077 0 0 1-.006.127 12.3 12.3 0 0 1-1.873.892.077.077 0 0 0-.041.107c.36.698.772 1.362 1.225 1.993a.076.076 0 0 0 .084.028 19.84 19.84 0 0 0 6.002-3.03.077.077 0 0 0 .032-.054c.5-5.177-.838-9.674-3.549-13.66a.061.061 0 0 0-.031-.03zM8.02 15.33c-1.183 0-2.157-1.085-2.157-2.419 0-1.333.956-2.419 2.157-2.419 1.21 0 2.176 1.096 2.157 2.42 0 1.333-.956 2.418-2.157 2.418zm7.975 0c-1.183 0-2.157-1.085-2.157-2.419 0-1.333.955-2.419 2.157-2.419 1.21 0 2.176 1.096 2.157 2.42 0 1.333-.946 2.418-2.157 2.418z"/></svg>`))
	svgGoogleG    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 48 48"><path fill="#EA4335" d="M24 9.5c3.54 0 6.71 1.22 9.21 3.6l6.85-6.85C35.9 2.38 30.47 0 24 0 14.62 0 6.51 5.38 2.56 13.22l7.98 6.19C12.43 13.72 17.74 9.5 24 9.5z"/><path fill="#4285F4" d="M46.98 24.55c0-1.57-.15-3.09-.38-4.55H24v9.02h12.94c-.58 2.96-2.26 5.48-4.78 7.18l7.73 6c4.51-4.18 7.09-10.36 7.09-17.65z"/><path fill="#FBBC05" d="M10.53 28.59c-.48-1.45-.76-2.99-.76-4.59s.27-3.14.76-4.59l-7.98-6.19C.92 16.46 0 20.12 0 24c0 3.88.92 7.54 2.56 10.78l7.97-6.19z"/><path fill="#34A853" d="M24 48c6.48 0 11.93-2.13 15.89-5.81l-7.73-6c-2.15 1.45-4.92 2.3-8.16 2.3-6.26 0-11.57-4.22-13.47-9.91l-7.98 6.19C6.51 42.62 14.62 48 24 48z"/></svg>`))
)
