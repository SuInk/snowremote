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
// (Passkey, GitHub, Google, in that order, as the service takes them), the other ways as a row of small
// icon buttons, and at the foot, out of the way, 「用邮箱继续」: the password form (email or username,
// signing up, resetting the password, mailing the link again). 服务条款 and 隐私政策 sit at the very bottom.
//
// The password and email forms are the page behind it (signInMore); so is everything when the service
// takes no other way.

//go:embed app_icon.png
var appIconPNG []byte

var appIconBitmap *ui.Bitmap

func appIcon() *ui.Bitmap {
	if appIconBitmap == nil {
		appIconBitmap, _ = ui.DecodeBitmap(appIconPNG)
	}
	return appIconBitmap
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
		return func(c *ui.Context, size float32) { ui.Icon(c, s).Size(size, size).TextColor(t.Text) }
	}
	var ways []signInWay
	if a.passkeyOn() {
		ways = append(ways, signInWay{"oauth-passkey", "Passkey", func(c *ui.Context, size float32) {
			sf(c, "person.badge.key.fill", svgKey, size).Color(t.Text)
		}, func() { a.signInWithPasskey(c) }})
	}
	if a.githubOn() {
		ways = append(ways, signInWay{"oauth-github", "GitHub", svg(svgGitHubMark), func() { a.signInWithGitHub(c, false) }})
	}
	if a.googleOn() {
		ways = append(ways, signInWay{"oauth-google", "Google", svg(svgGoogleG), func() { a.signInWithGoogle(false) }})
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
	return !a.signInMore && !a.acctResetMode && a.emailSent == "" && len(a.signInWays(c)) > 0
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
	ui.Box(c).Height(4)
	ui.Text(c, tr("同一账号里的电脑和手机连接时不用配对码。")).FontSize(12.5).LineHeight(1.45).
		TextColor(t.TextMuted).TextAlign(ui.Center).FillWidth()
	ui.Box(c).Height(14)

	if b := a.oauth.busy; b != "" && !a.oauth.link {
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
			b := outline(ui.ButtonBase(c.Key(w.key)).FillWidth().Height(38).Radius(999).Gap(8).Center().Label(label))
			b.Children(func() {
				w.icon(c, 16)
				ui.Text(c, label).FontSize(13).FontWeight(500).SingleLine()
			})
			if b.Clicked() && !a.acctBusy {
				w.start()
			}
		}
		if len(small) > 0 {
			ui.Box(c).Height(2)
			ui.Row(c).FillWidth().Gap(10).Children(func() {
				for _, w := range small {
					label := fmt.Sprintf(tr("使用 %s 登录"), w.name)
					b := outline(ui.ButtonBase(c.Key(w.key)).Grow(1).Basis(0).Height(38).Radius(999).Center().Label(label).Tooltip(label))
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

	// Email (and username) sign-in and sign-up: kept, but out of the way, a small link at the foot.
	ui.Box(c).Height(14)
	label := tr("用邮箱继续")
	if !a.emailOn() {
		label = tr("用用户名和密码继续")
	}
	ui.Row(c).AlignSelf(ui.Center).Children(func() {
		if macLink(c, "signin-email", label) {
			a.openSignInForm(false)
		}
	})
	ui.Box(c).Height(2)
	a.renderLegalLinks(c)
}

// openSignInForm goes from the home page to the password form: signing in, or signing up.
func (a *App) openSignInForm(signup bool) {
	a.signInMore = true
	a.acctErr, a.acctNote, a.acctResetMode = "", "", false
	if a.emailOn() {
		a.acctSignupMode = false
		if signup {
			a.setEmailMode("register")
		} else if a.emailMode == "" && !a.emailUsernameChosen {
			a.setEmailMode("signin")
		} else if a.emailMode == "register" {
			a.setEmailMode("signin")
		}
		return
	}
	a.acctSignupMode = signup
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
