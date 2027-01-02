package uiapp

import (
	_ "embed"
	"fmt"

	"github.com/egoist/mygo/ui"
)

// MARK: - 登录首页
//
// The desktop sheet lists sign-in methods as stacked buttons above the legal links.
// While the service is asked which ways it takes, the page holds the buttons' places with a spinner;
// if it can't be asked, a line and 重试. The password and email forms show only when the service,
// asked, takes no other way (a private or test one), or for anyremote://auth/email (signInMore).

//go:embed app_icon.png
var appIconPNG []byte

var appIconBitmap *ui.Bitmap

func appIcon() *ui.Bitmap {
	if appIconBitmap == nil {
		appIconBitmap, _ = ui.DecodeBitmap(appIconPNG)
	}
	return appIconBitmap
}

// brandIcon is a provider's mark in its own colours; what has none of its own takes the text's.
func brandIcon(c *ui.Context, svg *ui.SVG, size float32) {
	ui.Image(c, svg).Size(size, size).TextColor(c.Theme().Text)
}

type signInWay struct {
	key, name string
	icon      func(c *ui.Context, size float32)
	start     func()
}

// signInWays are the ways other than a password the service takes, in the order the page shows them.
func (a *App) signInWays(c *ui.Context) []signInWay {
	t := c.Theme()
	svg := func(s *ui.SVG) func(*ui.Context, float32) {
		return func(c *ui.Context, size float32) { brandIcon(c, s, size) }
	}
	var ways []signInWay
	if a.githubOn() {
		ways = append(ways, signInWay{"oauth-github", "GitHub", svg(svgGitHubMark), func() { a.signInWithGitHub(c, false) }})
	}
	if a.googleOn() {
		ways = append(ways, signInWay{"oauth-google", "Google", svg(svgGoogleG), func() { a.signInWithGoogle(false) }})
	}
	if a.appleOn() {
		ways = append(ways, signInWay{"oauth-apple", "Apple", svg(svgAppleLogo), func() { a.signInWithApple(c, false) }})
	}
	if a.passkeyOn() {
		ways = append(ways, signInWay{"oauth-passkey", tr("通行密钥"), func(c *ui.Context, size float32) {
			sf(c, "person.badge.key.fill", svgKey, size).Color(t.Text)
		}, func() { a.signInWithPasskey(c) }})
	}
	return ways
}

// signInHome reports whether the sheet shows the home page rather than a form.
func (a *App) signInHome(c *ui.Context) bool {
	a.loadProviders()
	return !a.signInMore && a.emailSent == "" && (a.oauth.providers == nil || len(a.signInWays(c)) > 0)
}

// renderSignInHome is the sheet's first page.
func (a *App) renderSignInHome(c *ui.Context) {
	a.renderSignInChoices(c)
	if a.oauth.busy != "" && !a.oauth.link {
		a.renderWaitingFoot(c)
	} else {
		a.renderLegalLinks(c)
	}
}

func (a *App) renderSignInChoices(c *ui.Context) {
	t := c.Theme()
	a.openPendingOAuthPage(c)
	ways := a.signInWays(c)
	const rowH = 190
	switch {
	case len(ways) == 0 && a.oauth.providersFailed:
		ui.Column(c).FillWidth().Height(rowH).Gap(8).Center().Children(func() {
			ui.Text(c, tr("连不上账号服务")).FontSize(12.5).TextColor(t.TextMuted)
			if barButton(c, "providers-retry", "", nil, tr("重试"), "").Clicked() {
				a.retryProviders()
			}
		})
	case len(ways) == 0 && a.oauth.providers != nil: // a password is all the service takes
		ui.Column(c).FillWidth().Height(rowH).Center().Children(func() {
			if barButton(c, "account-form", "", nil, tr("用 SnowRemote 账号登录"), "").Clicked() {
				a.openSignIn()
			}
		})
	case len(ways) == 0:
		ui.Box(c).FillWidth().Height(rowH).Center().Children(func() { ui.Spinner(c).Size(16, 16) })
	default:
		// While a browser page is out, the buttons stay where they are: the one used turns its icon
		// into a spinner, the others dim, and the foot says what to do (waitingFoot).
		waiting := a.oauth.busy != "" && !a.oauth.link
		for _, w := range ways {
			label := fmt.Sprintf(tr("使用 %s 登录"), w.name)
			mine := w.key == "oauth-"+a.oauth.busy
			b := ui.ButtonBase(c.Key(w.key)).FillWidth().Height(40).Radius(10).Center().Label(label).
				Border(0.5, t.Text.Alpha(0.16)).FocusRing(false)
			if waiting {
				b.Disabled(true)
				if !mine {
					b.Opacity(0.45)
				}
			}
			bg := t.Text.Alpha(0.04)
			if b.Hovered() && !waiting {
				bg = t.Text.Alpha(0.09)
			}
			b.Background(bg).Children(func() {
				// Keep the last-used hint outside the centered label.
				ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(18, 18).Center().Children(func() {
						if waiting && mine {
							ui.Spinner(c).Size(16, 16)
						} else {
							w.icon(c, 16)
						}
					})
					ui.Text(c, label).FontSize(13).FontWeight(500).SingleLine()
				})
				if w.key == "oauth-"+a.settings.LastSignInWay {
					ui.Text(c, tr("上次使用")).Absolute().Right(10).Top(13).FontSize(10.5).TextColor(macAccent(t)).SingleLine()
				}
			})
			if b.Clicked() && !a.acctBusy && !waiting {
				w.start()
			}
		}
	}
	if a.acctErr != "" {
		ui.Text(c, a.acctErr).FontSize(12).LineHeight(1.4).TextColor(t.Danger).Padding(0, 2)
	}
}

// Each sign-in owns its page. Late browser or clipboard callbacks can only update
// that page, and a retry reuses the same state and verifier.
type loginPage struct {
	app       *App
	url, note string
	failed    bool
	action    uint64
}

func (a *App) openLoginPage(c *ui.Context, u string) *loginPage {
	p := &loginPage{url: u, app: a}
	p.open(c)
	return p
}

func (p *loginPage) open(c *ui.Context) {
	p.note, p.failed = "", false
	p.action++
	action := p.action
	p.app.openSignInURL(c, p.url, func(err error) {
		if action == p.action && err != nil {
			// The Windows error can contain the full authorization URL.
			p.note, p.failed = tr("无法打开浏览器，请复制登录链接手动打开。"), true
		}
	})
}

func (p *loginPage) copyLink(c *ui.Context) {
	p.action++
	action := p.action
	c.WriteClipboardThen(p.url, func(err error) {
		if action != p.action {
			return
		}
		p.failed = err != nil
		if err != nil {
			p.note = tr("复制失败，请重试。")
		} else {
			p.note = tr("链接已复制，请在本机浏览器中打开。")
		}
	})
}

// Keep the manual fallback available even if the OS reports success but no page appears.
func (a *App) renderWaitingFoot(c *ui.Context) {
	renderLoginActions(c, providerName(a.oauth.busy), a.oauth.page, a.cancelOAuth)
}

func renderLoginActions(c *ui.Context, name string, page *loginPage, cancel func()) {
	t := c.Theme()
	link := func(key, text string) bool {
		b := ui.ButtonBase(c.Key(key)).Padding(5, 6).Label(text).FocusRing(false)
		col := macAccent(t)
		if b.Hovered() {
			col = col.Alpha(0.75)
		}
		b.Children(func() { ui.Text(c, text).FontSize(11).FontWeight(500).TextColor(col) })
		return b.Clicked()
	}
	note, color := fmt.Sprintf(tr("在浏览器里完成 %s 登录"), name), t.TextMuted
	if page != nil && page.note != "" {
		note = page.note
		if page.failed {
			color = t.Danger
		}
	}
	ui.Text(c, note).FontSize(12).TextColor(color).AlignSelf(ui.Center)
	ui.Row(c).AlignSelf(ui.Center).Gap(4).AlignItems(ui.Center).Children(func() {
		if page != nil {
			if link("oauth-reopen", tr("重新打开")) {
				page.open(c)
			}
			ui.Text(c, "·").FontSize(11).TextColor(t.Text.Alpha(0.3))
			if link("oauth-copy", tr("复制登录链接")) {
				page.copyLink(c)
			}
			ui.Text(c, "·").FontSize(11).TextColor(t.Text.Alpha(0.3))
		}
		if link("oauth-cancel", tr("取消")) {
			cancel()
		}
	})
}

// renderLegalLinks is 服务条款 · 隐私政策, faint, at the foot of the sign-in.
func (a *App) renderLegalLinks(c *ui.Context) {
	t := c.Theme()
	base := a.legalSite()
	link := func(key, text, path string) {
		b := ui.ButtonBase(c.Key(key)).Padding(2, 4).Label(text).FocusRing(false)
		col := t.Text.Alpha(0.38)
		if b.Hovered() {
			col = t.Text.Alpha(0.7)
		}
		b.Children(func() { ui.Text(c, text).FontSize(11).TextColor(col) })
		if b.Clicked() {
			c.OpenURL(base + path)
		}
	}
	ui.Row(c).AlignSelf(ui.Center).Gap(4).AlignItems(ui.Center).Children(func() {
		link("legal-terms", tr("服务条款"), "/terms")
		ui.Text(c, "·").FontSize(11).TextColor(t.Text.Alpha(0.3))
		link("legal-privacy", tr("隐私政策"), "/privacy")
	})
}
