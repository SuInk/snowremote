package uiapp

import (
	_ "embed"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
)

// MARK: - 登录首页
//
// The Mac's sign-in sheet opens on a page with no fields: the app's icon, up to three large buttons
// (GitHub, Google, then Apple or Passkey, as the service takes them), the other ways as a row of small
// icon buttons, and 服务条款 and 隐私政策 at the very bottom. No email or password: those ways are off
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

// bigLabelWidth is the icon-and-name block in each large button: wide enough for the longest name
// ("Sign in with Passkey").
const bigLabelWidth = 160

type signInWay struct {
	key, name string
	icon      func(c *ui.Context, size float32)
	start     func()
}

// signInWays are the ways other than a password the service takes, in the order the page shows them.
func (a *App) signInWays(c *ui.Context) []signInWay {
	t := c.Theme()
	svg := func(s *ui.SVG) func(*ui.Context, float32) {
		return func(c *ui.Context, size float32) { ui.Icon(c, s).Size(size, size).TextColor(t.Text) }
	}
	// GitHub, Google, then Apple (once the apps sign in with it), then the rest; the first three are
	// the large buttons, so Passkey moves into the small row when Apple comes.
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
	if a.discordOn() {
		ways = append(ways, signInWay{"oauth-discord", "Discord", svg(svgDiscord), func() { a.signInWithDiscord(c, false) }})
	}
	if a.xOn() {
		ways = append(ways, signInWay{"oauth-x", "X", svg(svgXMark), func() { a.signInWithCode(c, "x", false) }})
	}
	if a.vercelOn() {
		ways = append(ways, signInWay{"oauth-vercel", "Vercel", svg(svgVercel), func() { a.signInWithCode(c, "vercel", false) }})
	}
	return ways
}

// signInHome reports whether the sheet shows the home page rather than a form.
func (a *App) signInHome(c *ui.Context) bool {
	a.loadProviders()
	return !a.signInMore && !a.acctResetMode && a.emailSent == "" && (a.oauth.providers == nil || len(a.signInWays(c)) > 0)
}

// renderSignInHome is the page with the big buttons.
func (a *App) renderSignInHome(c *ui.Context) {
	t := c.Theme()
	if u := a.oauth.open; u != "" {
		a.oauth.open = ""
		c.OpenURL(u)
	}
	ways := a.signInWays(c)
	big, small := ways, []signInWay(nil)
	if len(ways) > 3 {
		big, small = ways[:3], ways[3:]
	}

	ui.Box(c).Height(14)
	if bmp := appIcon(); bmp != nil {
		ui.Image(c, bmp).Size(76, 76).AlignSelf(ui.Center).Shrink(0).Label("AnyRemote")
	}
	ui.Box(c).Height(26)

	if len(ways) == 0 && a.oauth.providersFailed {
		ui.Column(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tr("连不上账号服务")).FontSize(13).TextColor(t.TextMuted)
			b := ui.ButtonBase(c.Key("providers-retry")).FillWidth().Height(38).Radius(10).Center().Label(tr("重试")).FocusRing(false)
			bg := t.Text.Alpha(0.04)
			if b.Hovered() {
				bg = t.Text.Alpha(0.09)
			}
			b.Background(bg).Border(0.5, t.Text.Alpha(0.16))
			b.Children(func() { ui.Text(c, tr("重试")).FontSize(13).FontWeight(500) })
			if b.Clicked() {
				a.retryProviders()
			}
		})
	} else if len(ways) == 0 {
		// The buttons' places, with a spinner, while the service is asked which ways it takes.
		ui.Box(c).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Gap(10).Children(func() {
				for i := 0; i < 3; i++ {
					ui.Box(c).FillWidth().Height(38).Radius(10).Background(t.Text.Alpha(0.04))
				}
			})
			ui.Box(c).Absolute().Fill().Center().Children(func() { ui.Spinner(c).Size(16, 16) })
		})
	} else if b := a.oauth.busy; b != "" && !a.oauth.link {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Padding(4, 2).Children(func() {
			ui.Spinner(c).Size(14, 14)
			ui.Text(c, fmt.Sprintf(tr("在浏览器里登录 %s，完成后会回到这里。"), providerName(b))).FontSize(12).TextColor(t.TextMuted).Grow(1).MinWidth(0)
			if macLink(c, "oauth-cancel", tr("取消")) {
				a.cancelOAuth()
			}
		})
	} else {
		outline := func(b ui.Element) ui.Element {
			bg := t.Text.Alpha(0.04)
			if b.Hovered() {
				bg = t.Text.Alpha(0.09)
			}
			return b.Background(bg).Border(0.5, t.Text.Alpha(0.16)).FocusRing(false)
		}
		for _, w := range big {
			label := fmt.Sprintf(tr("使用 %s 登录"), w.name)
			b := outline(ui.ButtonBase(c.Key(w.key)).FillWidth().Height(38).Radius(10).Center().Label(label))
			// Icon and name as one block of a fixed width, centered: the icons line up down the
			// buttons, and so do the names' left edges.
			b.Children(func() {
				ui.Row(c).Width(bigLabelWidth).Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(18, 18).Shrink(0).Center().Children(func() { w.icon(c, 16) })
					ui.Text(c, label).FontSize(13).FontWeight(500).SingleLine().Grow(1).MinWidth(0)
				})
			})
			if b.Clicked() && !a.acctBusy {
				w.start()
			}
		}
		if len(small) > 0 {
			ui.Box(c).Height(2)
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				for _, w := range small {
					label := fmt.Sprintf(tr("使用 %s 登录"), w.name)
					b := outline(ui.ButtonBase(c.Key(w.key)).Grow(1).Basis(0).Height(38).Radius(10).Center().Label(label).Tooltip(label))
					b.Children(func() { w.icon(c, 16) })
					if b.Clicked() && !a.acctBusy {
						w.start()
					}
				}
			})
		}
	}
	if a.acctErr != "" {
		ui.Text(c, a.acctErr).FontSize(12).LineHeight(1.4).TextColor(t.Danger).Padding(0, 2)
	}

	ui.Box(c).Height(16)
	a.renderLegalLinks(c)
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
