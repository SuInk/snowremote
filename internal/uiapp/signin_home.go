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
// (GitHub, Google, then Apple or Passkey, as the service takes them), the other ways (Discord, Vercel,
// and Tailscale, the other account a computer takes) as a row of small icon buttons, and 服务条款 and 隐私政策 at the very bottom. No email or password: those ways are off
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
	if a.vercelOn() {
		ways = append(ways, signInWay{"oauth-vercel", "Vercel", svg(svgVercel), func() { a.signInWithCode(c, "vercel", false) }})
	}
	// Tailscale is not the AnyRemote account but the other one a computer takes: the built-in node
	// signs in on Tailscale's own page. Offered once the service has answered, so it never stands alone.
	if len(ways) > 0 && !a.tailnetSignedIn() && !a.acctUseExisting {
		ways = append(ways, signInWay{"oauth-tailscale", "Tailscale", func(c *ui.Context, size float32) {
			sf(c, "network", svgNetwork, size).Color(t.Text)
		}, func() {
			a.tailnetLogin(c)
			a.signInOpen = false
		}})
	}
	// The way used last comes first, so it is one of the large buttons.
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
	return !a.signInMore && !a.acctResetMode && a.emailSent == "" && (a.oauth.providers == nil || len(a.signInWays(c)) > 0)
}

// renderSignInHome is the page with the big buttons.
func (a *App) renderSignInHome(c *ui.Context) {
	t := c.Theme()
	a.openPendingOAuthPage(c)
	ways := a.signInWays(c)
	big, small := ways, []signInWay(nil)
	if len(ways) > 3 {
		big, small = ways[:3], ways[3:]
	}

	ui.Box(c).Height(14)
	if bmp := appIcon(); bmp != nil {
		ui.Image(c, bmp).Size(76, 76).AlignSelf(ui.Center).Shrink(0).Label("AnyRemote")
	}
	if !a.acctUseExisting {
		ui.Box(c).Height(10)
		ui.Text(c, tr("同一账号里的电脑和手机会自动互相认识，无需配对就能直接连接。")).
			FontSize(12.5).LineHeight(1.45).TextColor(t.TextMuted).TextAlign(ui.Center).FillWidth()
		ui.Box(c).Height(16)
	} else {
		ui.Box(c).Height(26)
	}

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
	} else {
		// While a browser page is out, the buttons stay where they are: the one used turns its icon
		// into a spinner, the others dim, and the foot says what to do (waitingFoot).
		waiting := a.oauth.busy != "" && !a.oauth.link
		icon := func(w signInWay, size float32) {
			if waiting && w.key == "oauth-"+a.oauth.busy {
				ui.Spinner(c).Size(size-2, size-2)
				return
			}
			w.icon(c, size)
		}
		dim := func(b ui.Element, w signInWay) {
			if waiting {
				b.Disabled(true)
				if w.key != "oauth-"+a.oauth.busy {
					b.Opacity(0.45)
				}
			}
		}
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
			dim(b, w)
			// Icon and name as one block of a fixed width, centered: the icons line up down the
			// buttons, and so do the names' left edges.
			b.Children(func() {
				ui.Row(c).Width(bigLabelWidth).Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(18, 18).Shrink(0).Center().Children(func() { icon(w, 16) })
					ui.Text(c, label).FontSize(13).FontWeight(500).SingleLine().Grow(1).MinWidth(0)
				})
				if w.key == "oauth-"+a.settings.LastSignInWay {
					ui.Row(c).Absolute().Top(0).Right(12).Height(38).AlignItems(ui.Center).Children(func() {
						ui.Text(c, tr("上次使用")).FontSize(10.5).TextColor(t.TextMuted).SingleLine()
					})
				}
			})
			if b.Clicked() && !a.acctBusy && !waiting {
				w.start()
			}
		}
		if len(small) > 0 {
			ui.Box(c).Height(2)
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				for _, w := range small {
					label := fmt.Sprintf(tr("使用 %s 登录"), w.name)
					b := outline(ui.ButtonBase(c.Key(w.key)).Grow(1).Basis(0).Height(38).Radius(10).Center().Label(label).Tooltip(label))
					dim(b, w)
					b.Children(func() { icon(w, 16) })
					if b.Clicked() && !a.acctBusy && !waiting {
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
	if a.oauth.busy != "" && !a.oauth.link {
		a.renderWaitingFoot(c)
	} else {
		a.renderLegalLinks(c)
	}
}

// renderWaitingFoot takes the legal links' place, at their height, while a browser page is out:
// where to finish, and 重新打开 / 取消 for a page that didn't show or was closed.
func (a *App) renderWaitingFoot(c *ui.Context) {
	t := c.Theme()
	link := func(key, text string) bool {
		b := ui.ButtonBase(c.Key(key)).Padding(2, 4).Label(text).FocusRing(false)
		col := macAccent(t)
		if b.Hovered() {
			col = col.Alpha(0.75)
		}
		b.Children(func() { ui.Text(c, text).FontSize(11).FontWeight(500).TextColor(col) })
		return b.Clicked()
	}
	ui.Row(c).AlignSelf(ui.Center).Gap(4).AlignItems(ui.Center).Children(func() {
		ui.Text(c, fmt.Sprintf(tr("在浏览器里完成 %s 登录"), providerName(a.oauth.busy))).FontSize(11).TextColor(t.TextMuted).Padding(2, 0)
		ui.Text(c, "·").FontSize(11).TextColor(t.Text.Alpha(0.3))
		if a.oauth.opened != "" {
			if link("oauth-reopen", tr("重新打开")) {
				c.OpenURL(a.oauth.opened)
			}
			ui.Text(c, "·").FontSize(11).TextColor(t.Text.Alpha(0.3))
		}
		if link("oauth-cancel", tr("取消")) {
			a.cancelOAuth()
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
