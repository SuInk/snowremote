package uiapp

import (
	"errors"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/account"
	"anyremote/internal/accountsession"
)

// MARK: - 邮箱注册和登录
//
// When the service takes emails (Providers().Email), the sign-in form has 邮箱 beside 用户名:
//
//   - 注册 mails a verification link; until it is opened, signing in is refused (ErrEmailUnverified)
//     and the form offers to send the link again.
//   - 忘记密码 mails a link to a page on the service where the new password is chosen.
//   - Both pages end on anyremote://auth/email, which brings back the email sign-in.

type emailState struct {
	emailMode       string // "signin", "register" or "forgot"; "" is the username form
	emailDraft      string
	emailSent       string // "verify" or "reset": the link went to emailSentTo
	emailSentTo     string
	emailUnverified bool // the last sign-in was refused until the link is opened
	// emailUsernameChosen: 用户名 was picked, so the form no longer opens on 邮箱 by itself.
	emailUsernameChosen bool
}

func (a *App) emailOn() bool {
	p := a.oauth.providers
	return p != nil && p.Email
}

// emailForm reports whether the sign-in form shows the email way: the person chose it, or the service
// takes emails and this Mac never signed in with a username.
func (a *App) emailForm() bool {
	if !a.emailOn() {
		return false
	}
	if a.emailMode == "" && a.settings.AccountUser == "" && !a.acctSignupMode && !a.acctResetMode && !a.emailUsernameChosen {
		a.emailMode = "signin"
	}
	return a.emailMode != ""
}

func isEmailLink(raw string) bool {
	return strings.HasPrefix(strings.ToLower(raw), "anyremote://auth/email")
}

// openEmailSignIn is where anyremote://auth/email lands: the email sign-in, ready for the password.
func (a *App) openEmailSignIn() {
	if a.signedIn() {
		return
	}
	if a.emailSentTo != "" {
		a.emailDraft = a.emailSentTo
	}
	a.emailMode, a.emailSent, a.emailUnverified = "signin", "", false
	a.acctSignupMode, a.acctResetMode = false, false
	a.openSignIn()
	a.signInMore = true
	a.acctErr, a.acctNote = "", tr("邮箱已确认，输入密码登录吧")
}

func (a *App) setEmailMode(m string) {
	a.emailMode, a.emailSent, a.emailUnverified = m, "", false
	a.acctErr, a.acctNote = "", ""
}

func validEmail(e string) bool {
	at := strings.IndexByte(e, '@')
	return at > 0 && at < len(e)-1 && !strings.ContainsAny(e, " \t") && strings.Contains(e[at:], ".")
}

// submitEmail does what the email form's button says.
func (a *App) submitEmail() {
	email, pass := strings.ToLower(strings.TrimSpace(a.emailDraft)), a.acctPassDraft
	if !validEmail(email) {
		a.acctErr = tr("请填写正确的邮箱")
		return
	}
	svc := a.accountService()
	switch a.emailMode {
	case "forgot":
		a.accountCall(func() error { return accountsession.EmailForgot(svc, email) }, func(err error) {
			if err == nil {
				a.emailSent, a.emailSentTo = "reset", email
			}
		})
	case "register":
		if len([]rune(pass)) < 8 {
			a.acctErr = tr("密码至少 8 位")
			return
		}
		a.accountCall(func() error {
			_, err := accountsession.EmailRegister(svc, email, pass)
			return err
		}, func(err error) {
			switch {
			case err == nil:
				a.emailSent, a.emailSentTo = "verify", email
			case errors.Is(err, account.ErrEmailTaken):
				a.emailMode = "signin" // the message says to sign in; the form is ready for it
			}
		})
	default:
		if pass == "" {
			a.acctErr = tr("请填写邮箱和密码")
			return
		}
		var st accountsession.Status
		a.emailUnverified = false
		a.accountCall(func() (err error) {
			st, err = a.acct.EmailSignIn(svc, email, pass)
			return err
		}, func(err error) {
			if errors.Is(err, account.ErrEmailUnverified) {
				a.emailUnverified, a.emailSentTo = true, email
				a.acctErr = tr("邮箱还没验证：打开验证邮件里的链接后再登录。")
				return
			}
			if err == nil {
				a.emailMode = "signin"
				a.afterSignIn(st)
			}
		})
	}
}

// resendEmail mails the verification link again.
func (a *App) resendEmail() {
	email := a.emailSentTo
	if email == "" {
		email = strings.ToLower(strings.TrimSpace(a.emailDraft))
	}
	svc := a.accountService()
	a.accountCall(func() error {
		_, err := accountsession.EmailResend(svc, email)
		return err
	}, func(err error) {
		if err == nil {
			a.emailSent, a.emailSentTo, a.emailUnverified = "verify", email, false
			a.acctNote = tr("已重新发送")
		}
	})
}

// renderSignInWay is 邮箱 | 用户名 over the sign-in form, when the service takes emails.
func (a *App) renderSignInWay(c *ui.Context) {
	if !a.emailOn() || a.acctResetMode || a.emailSent != "" {
		return
	}
	email := a.emailForm()
	t := c.Theme()
	ui.Row(c).FillWidth().Height(macOr(28, 36)).Padding(2).Radius(macOr(8, 12)).Background(t.Text.Alpha(0.07)).Children(func() {
		seg := func(key, label string, on bool) bool {
			b := ui.ButtonBase(c.Key(key)).Grow(1).Basis(0).FillHeight().Radius(macOr(6, 10)).Center().Label(label).FocusRing(false)
			if on {
				b.Background(macOr2(t.Surface, t.Background)).Shadow(0, 1, 2, 0, ui.RGBA(0, 0, 0, 0.12))
			}
			fg := t.TextMuted
			if on {
				fg = t.Text
			}
			b.Children(func() { ui.Text(c, label).FontSize(macOr(12, 14)).FontWeight(500).TextColor(fg) })
			return b.Clicked() && !on
		}
		if seg("way-email", tr("邮箱"), email) {
			mode := "signin"
			if a.acctSignupMode {
				mode = "register"
			}
			a.acctSignupMode = false
			a.setEmailMode(mode)
		}
		if seg("way-user", tr("用户名"), !email) {
			a.acctSignupMode = a.emailMode == "register"
			a.emailUsernameChosen = true
			a.setEmailMode("")
		}
	})
}

func macOr2(mac, phone ui.Color) ui.Color {
	if macStyle {
		return mac
	}
	return phone
}

// emailTitle is the sign-in sheet's title and line under it while the email form shows.
func (a *App) emailTitle() (title, note string) {
	switch {
	case a.emailSent == "verify":
		return tr("查收验证邮件"), fmt.Sprintf(tr("验证邮件已发到 %s，点邮件里的链接后再登录。"), a.emailSentTo)
	case a.emailSent == "reset":
		return tr("查收邮件"), fmt.Sprintf(tr("重设密码的链接已发到 %s，去邮箱打开链接设置新密码。"), a.emailSentTo)
	case a.emailMode == "register":
		return tr("用邮箱注册"), tr("注册后去邮箱点验证链接，验证过才能登录。")
	case a.emailMode == "forgot":
		return tr("重设密码"), tr("填写注册时的邮箱，我们会发一个设置新密码的链接。")
	}
	return tr("登录 AnyRemote"), tr("同一账号里的电脑和手机不用配对码，第一次连接在电脑上点允许就行。")
}

// renderEmailForm is the email way's fields, button and links (the title is the caller's).
func (a *App) renderEmailForm(c *ui.Context) {
	t := c.Theme()
	field := func(key, placeholder string, v *string, password bool) ui.Element {
		var in ui.Element
		if macStyle {
			in = macField(c, ui.TextInput(c.Key(key), v).Autocorrect(false).Capitalize(ui.CapitalizeNone).
				Placeholder(placeholder).Label(placeholder)).Height(30).FillWidth()
		} else {
			in = a.accountInput(c, key, "", v, placeholder, false)
		}
		if password {
			in = in.Password()
		}
		return in
	}
	button := func(key, label string, primary bool) bool {
		if a.acctBusy && primary {
			label = tr("请稍候…")
		}
		if macStyle {
			return macButton(c.Key(key), label, primary).Height(32).Radius(8).FillWidth().Clicked() && !a.acctBusy
		}
		return pillButton(c.Key(key), label, primary, macOr(36, 48)).FillWidth().Clicked() && !a.acctBusy
	}
	messages := func() {
		if a.acctErr != "" {
			ui.Text(c, a.acctErr).FontSize(12).LineHeight(1.4).TextColor(t.Danger).Padding(0, 2)
		}
		if a.acctNote != "" {
			ui.Text(c, a.acctNote).FontSize(12).TextColor(t.Success).Padding(0, 2)
		}
	}

	// The link went out: say where, and offer it again.
	if a.emailSent != "" {
		messages()
		if a.emailSent == "verify" && button("email-resend", tr("重新发送"), false) {
			a.resendEmail()
		}
		if button("email-sent-back", tr("去登录"), true) {
			a.emailDraft = a.emailSentTo
			a.setEmailMode("signin")
		}
		return
	}

	var last ui.Element
	last = field("acct-email", tr("邮箱"), &a.emailDraft, false)
	if a.emailMode != "forgot" {
		ph := tr("密码")
		if a.emailMode == "register" {
			ph = tr("密码（至少 8 位）")
		}
		last = field("acct-email-pass", ph, &a.acctPassDraft, true)
	}
	messages()
	if a.emailUnverified && button("email-resend", tr("重新发送验证邮件"), false) {
		a.resendEmail()
	}
	ui.Box(c).Height(4)
	action := tr("登录")
	switch a.emailMode {
	case "register":
		action = tr("注册")
	case "forgot":
		action = tr("发送重设链接")
	}
	if button("acct-email-submit", action, true) || (last.Submitted() && !a.acctBusy) {
		a.submitEmail()
	}
	if a.emailMode != "forgot" && !(macStyle && len(a.signInWays(c)) > 0) { // a Mac has them on the home page
		a.renderOAuthButtons(c)
	}
	ui.Box(c).Height(6)
	link := func(key, text string) bool { return macLink(c, key, text) }
	ui.Row(c).AlignSelf(ui.Center).Gap(6).AlignItems(ui.Center).Children(func() {
		switch a.emailMode {
		case "forgot":
			if link("email-back", tr("返回登录")) {
				a.setEmailMode("signin")
			}
		case "register":
			ui.Text(c, tr("已有账号？")).FontSize(12.5).TextColor(t.TextMuted)
			if link("email-to-signin", tr("登录")) {
				a.setEmailMode("signin")
			}
		default:
			if link("email-to-register", tr("注册账号")) {
				a.setEmailMode("register")
			}
			ui.Text(c, "·").FontSize(12.5).TextColor(t.TextMuted)
			if link("email-to-forgot", tr("忘记密码？")) {
				a.setEmailMode("forgot")
			}
		}
	})
}
