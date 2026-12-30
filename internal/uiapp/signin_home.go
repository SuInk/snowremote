package uiapp

import (
	_ "embed"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/tailnet"
)

// MARK: - 登录首页
//
// The Mac's sign-in sheet opens on a page with no fields, laid out as the iPhone's: Tailscale, the
// other account a computer takes, as the one large button, the ways into the SnowRemote account
// (GitHub, Google, Apple, Passkey) as a row of round icons, and 服务条款 and 隐私政策 at the very bottom. No email or password: those ways are off
// in the apps (the service keeps them; anyremote://auth/email still opens their form).
//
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

// offersRareWay: Discord and Vercel, which the service also takes, are shown only to someone whose
// account was made with one: it is the way used last here, or they are signing in the old way.
func (a *App) offersRareWay(provider string) bool {
	return a.acctUseExisting || a.settings.LastSignInWay == provider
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
		ways = append(ways, signInWay{"oauth-passkey", "Passkey", func(c *ui.Context, size float32) {
			sf(c, "person.badge.key.fill", svgKey, size).Color(t.Text)
		}, func() { a.signInWithPasskey(c) }})
	}
	if a.discordOn() && a.offersRareWay("discord") {
		ways = append(ways, signInWay{"oauth-discord", "Discord", svg(svgDiscord), func() { a.signInWithDiscord(c, false) }})
	}
	if a.vercelOn() && a.offersRareWay("vercel") {
		ways = append(ways, signInWay{"oauth-vercel", "Vercel", svg(svgVercel), func() { a.signInWithCode(c, "vercel", false) }})
	}
	// The way used last comes first.
	for i, w := range ways {
		if w.key == "oauth-"+a.settings.LastSignInWay {
			copy(ways[1:i+1], ways[:i])
			ways[0] = w
			break
		}
	}
	return ways
}

// signInHome reports whether the sheet shows the home page rather than a form.
func (a *App) signInHome(c *ui.Context) bool {
	a.loadProviders()
	return !a.signInMore && a.emailSent == "" && (a.oauth.providers == nil || len(a.signInWays(c)) > 0)
}

// tailscaleOffered: Tailscale is not a way into the SnowRemote account but the other one a computer
// takes, and what reaches it from anywhere. It comes first, as on the phones.
func (a *App) tailscaleOffered() bool { return !a.tailnetSignedIn() && !a.acctUseExisting }

// tailscaleSub is what signing in to Tailscale is for, or how it is going.
func (a *App) tailscaleSub() string {
	if a.tn.wantLogin {
		return tr("请在浏览器里完成登录…")
	}
	if st := tailnet.Current(); st.State == tailnet.StateError && st.Error != "" {
		return st.Error
	}
	return tr("两台电脑登录同一个 Tailscale 账号")
}

// tailscaleButton signs in to Tailscale on its own page, and closes the sheet it is in.
func (a *App) tailscaleButton(c *ui.Context) ui.Element {
	b := barButton(c, "oauth-tailscale", "circle.grid.3x3.fill", svgGrid, tr("用 Tailscale 登录"), "primary")
	if b.Clicked() {
		a.cancelOAuth()
		a.tailnetLogin(c)
		a.signInOpen = false
	}
	return b
}

// renderSignInHome is the sheet's first page.
func (a *App) renderSignInHome(c *ui.Context) {
	t := c.Theme()
	if a.tailscaleOffered() {
		ui.Text(c, a.tailscaleSub()).FontSize(12.5).LineHeight(1.45).TextColor(t.TextMuted).FillWidth()
	} else if !a.acctUseExisting {
		ui.Text(c, tr("登录同一个 SnowRemote 账号后，你的电脑和手机会自动互信，连接时免认证、无需配对。")).FontSize(12.5).LineHeight(1.45).TextColor(t.TextMuted).FillWidth()
	}
	ui.Box(c).Height(8)
	a.renderSignInChoices(c)
	ui.Box(c).Height(12)
	if a.oauth.busy != "" && !a.oauth.link {
		a.renderWaitingFoot(c)
	} else {
		a.renderLegalLinks(c)
	}
}

// renderSignInChoices is laid out as the phones' sign-in: Tailscale on its own, then the ways into the
// SnowRemote account in a row of icons.
func (a *App) renderSignInChoices(c *ui.Context) {
	t := c.Theme()
	a.openPendingOAuthPage(c)
	ways := a.signInWays(c)
	if a.tailscaleOffered() {
		a.tailscaleButton(c).Height(38).Radius(10).FillWidth()
		ui.Row(c).FillWidth().Gap(10).Padding(10, 0, 4, 0).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Grow(1).Height(0.5).Background(t.Text.Alpha(0.14))
			ui.Text(c, tr("或者用 SnowRemote 账号同步电脑列表")).FontSize(12).TextColor(t.TextMuted).SingleLine()
			ui.Box(c).Grow(1).Height(0.5).Background(t.Text.Alpha(0.14))
		})
	}
	const rowH = 86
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
		ui.Row(c).FillWidth().MinHeight(rowH).AlignItems(ui.Start).Children(func() {
			for _, w := range ways {
				label := fmt.Sprintf(tr("使用 %s 登录"), w.name)
				b := ui.ButtonBase(c.Key(w.key)).Grow(1).Basis(0).MinWidth(0).Padding(4, 0).Label(label).Tooltip(label).FocusRing(false)
				mine := w.key == "oauth-"+a.oauth.busy
				if waiting {
					b.Disabled(true)
					if !mine {
						b.Opacity(0.45)
					}
				}
				b.Children(func() {
					name := w.name
					if w.key == "oauth-passkey" {
						name = tr("通行密钥")
					}
					ui.Column(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Box(c).Size(48, 48).Radius(24).Center().Background(signInCircle(t, b.Hovered())).Shadow(0, 1, 3, 0, ui.RGBA(0, 0, 0, 0.12)).Children(func() {
							if waiting && mine {
								ui.Spinner(c).Size(18, 18)
							} else {
								w.icon(c, 21)
							}
						})
						ui.Text(c, name).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
						if w.key == "oauth-"+a.settings.LastSignInWay {
							ui.Text(c, tr("上次使用")).FontSize(10.5).TextColor(macAccent(t)).SingleLine()
						}
					})
				})
				if b.Clicked() && !a.acctBusy && !waiting {
					w.start()
				}
			}
		})
	}
	if a.acctErr != "" {
		ui.Text(c, a.acctErr).FontSize(12).LineHeight(1.4).TextColor(t.Danger).Padding(0, 2)
	}
}

// signInCircle is what a provider's mark sits on: white, as the marks are drawn for, or a dark grey.
func signInCircle(t *ui.Theme, hovered bool) ui.Color {
	if t.Dark {
		return macButtonFill(t, hovered)
	}
	if hovered {
		return ui.Hex("#F0F0F2")
	}
	return ui.RGB(255, 255, 255)
}

// Each sign-in owns its page. Late browser or clipboard callbacks can only update
// that page, and a retry reuses the same state and verifier.
type loginPage struct {
	url, note string
	failed    bool
	action    uint64
}

func openLoginPage(c *ui.Context, u string) *loginPage {
	p := &loginPage{url: u}
	p.open(c)
	return p
}

func (p *loginPage) open(c *ui.Context) {
	p.note, p.failed = "", false
	p.action++
	action := p.action
	c.OpenURLThen(p.url, func(err error) {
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
	base := strings.TrimRight(a.accountService(), "/")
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
