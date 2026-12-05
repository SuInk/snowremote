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

// MARK: - Sign in with GitHub or Google
//
// The account service says which ways it takes (/v1/auth/providers). GitHub's page is opened in the
// browser and comes back as an anyremote://auth/github deep link (HandleOpenURL); Google's comes back
// to a loopback address this app listens on. Either way the service gets what it checks, and the
// device is signed in as with a password.

// oauthState is a sign-in with GitHub or Google on its way.
type oauthState struct {
	providers   *account.Providers
	providersAt time.Time
	loading     bool

	busy   string      // "github" or "google" while the browser is out
	link   bool        // the page out is to add GitHub/Google to the signed-in account, not to sign in
	github *oauth.Flow // the GitHub page opened, to check the deep link against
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

// signInWithGitHub opens GitHub's page; the answer comes back through HandleOpenURL. With link, the
// GitHub account is added to the signed-in account instead.
func (a *App) signInWithGitHub(c *ui.Context, link bool) {
	if !a.githubOn() || a.acctBusy {
		return
	}
	a.cancelOAuth()
	p := a.oauth.providers.GitHub
	f := oauth.BeginGitHub(p.ClientID, p.RedirectURI)
	a.oauth.github, a.oauth.busy, a.oauth.link = f, "github", link
	a.acctErr, a.acctNote = "", ""
	c.OpenURL(f.URL)
}

// isGitHubCallback reports whether a deep link is GitHub's answer.
func isGitHubCallback(raw string) bool {
	return strings.HasPrefix(strings.ToLower(raw), "anyremote://auth/github")
}

// finishGitHub takes GitHub's answer, the deep link the service's callback bounced the browser to.
func (a *App) finishGitHub(raw string) {
	f := a.oauth.github
	if f == nil {
		return
	}
	a.oauth.github = nil
	link := a.oauth.link
	code, err := f.CodeFromURL(raw)
	if err != nil {
		a.oauth.busy = ""
		if !errors.Is(err, oauth.ErrCanceled) {
			a.acctErr = err.Error()
		}
		return
	}
	svc := a.accountService()
	var st accountsession.Status
	a.oauth.busy = ""
	if link {
		a.accountCall(func() (err error) {
			st, err = a.acct.LinkGitHub(code, f.Verifier)
			return err
		}, func(err error) { a.afterLink(st, err, "GitHub") })
		return
	}
	a.accountCall(func() (err error) {
		st, err = a.acct.GitHubSignIn(svc, code, f.Verifier)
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
	a.oauth.cancel, a.oauth.github, a.oauth.busy, a.oauth.link = nil, nil, "", false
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
	if !a.githubOn() && !a.googleOn() {
		return
	}
	t := c.Theme()
	ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Margin(6, 0, 2, 0).Children(func() {
		ui.Box(c).Grow(1).Height(1).Background(t.Text.Alpha(0.1))
		ui.Text(c, tr("或")).FontSize(11.5).TextColor(t.TextMuted)
		ui.Box(c).Grow(1).Height(1).Background(t.Text.Alpha(0.1))
	})
	if b := a.oauth.busy; b != "" && !a.oauth.link {
		name := "GitHub"
		if b == "google" {
			name = "Google"
		}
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
}

var (
	svgGitHubMark = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" fill="currentColor"><path d="M8 0C3.58 0 0 3.58 0 8c0 3.54 2.29 6.53 5.47 7.59.4.07.55-.17.55-.38 0-.19-.01-.82-.01-1.49-2.01.37-2.53-.49-2.69-.94-.09-.23-.48-.94-.82-1.13-.28-.15-.68-.52-.01-.53.63-.01 1.08.58 1.23.82.72 1.21 1.87.87 2.33.66.07-.52.28-.87.51-1.07-1.78-.2-3.64-.89-3.64-3.95 0-.87.31-1.59.82-2.15-.08-.2-.36-1.02.08-2.12 0 0 .67-.21 2.2.82.64-.18 1.32-.27 2-.27.68 0 1.36.09 2 .27 1.53-1.04 2.2-.82 2.2-.82.44 1.1.16 1.92.08 2.12.51.56.82 1.27.82 2.15 0 3.07-1.87 3.75-3.65 3.95.29.25.54.73.54 1.48 0 1.07-.01 1.93-.01 2.2 0 .21.15.46.55.38A8.013 8.013 0 0016 8c0-4.42-3.58-8-8-8z"/></svg>`))
	svgGoogleG    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 48 48"><path fill="#EA4335" d="M24 9.5c3.54 0 6.71 1.22 9.21 3.6l6.85-6.85C35.9 2.38 30.47 0 24 0 14.62 0 6.51 5.38 2.56 13.22l7.98 6.19C12.43 13.72 17.74 9.5 24 9.5z"/><path fill="#4285F4" d="M46.98 24.55c0-1.57-.15-3.09-.38-4.55H24v9.02h12.94c-.58 2.96-2.26 5.48-4.78 7.18l7.73 6c4.51-4.18 7.09-10.36 7.09-17.65z"/><path fill="#FBBC05" d="M10.53 28.59c-.48-1.45-.76-2.99-.76-4.59s.27-3.14.76-4.59l-7.98-6.19C.92 16.46 0 20.12 0 24c0 3.88.92 7.54 2.56 10.78l7.97-6.19z"/><path fill="#34A853" d="M24 48c6.48 0 11.93-2.13 15.89-5.81l-7.73-6c-2.15 1.45-4.92 2.3-8.16 2.3-6.26 0-11.57-4.22-13.47-9.91l-7.98 6.19C6.51 42.62 14.62 48 24 48z"/></svg>`))
)
