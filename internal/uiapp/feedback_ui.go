package uiapp

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/account"
)

type feedbackState struct {
	fbCategory int // 0 bug, 1 feature, 2 other
	fbMessage  string
	fbContact  string
	fbBusy     bool
	fbPicking  bool
	fbFiles    []account.FeedbackFile
	fbSent     bool
	fbErr      string

	fbReport     string // how the connection went, when it is about one that failed (feedback_failure.go)
	fbWithReport bool   // and it goes along
}

var feedbackEmail = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)

// feedbackContactOK is whether the contact will do: signed out, an answer has nowhere to go but an
// email address.
func feedbackContactOK(contact string, signedIn bool) bool {
	return signedIn || feedbackEmail.MatchString(strings.TrimSpace(contact))
}

func (a *App) renderFeedbackPrefs(c *ui.Context) {
	t := c.Theme()
	groupedCard(c, func() {
		ui.Column(c).FillWidth().Padding(14).Gap(14).Children(func() {
			cats := []string{tr("问题反馈"), tr("功能建议"), tr("其他")}
			ui.Row(c).FillWidth().Children(func() { // as wide as its three choices
				if i := macSegment(c, "fb-cat", cats, a.fbCategory, 90); i >= 0 {
					a.fbCategory = i
				}
			})

			ui.Column(c).FillWidth().Gap(6).Children(func() {
				ui.Text(c, tr("反馈内容")).FontSize(12.5).FontWeight(500)
				macField(c, ui.TextArea(c.Key("fb-msg"), &a.fbMessage).
					Placeholder(tr("遇到了什么问题，或者想要什么功能")).
					Label(tr("反馈内容")).FontSize(13)).Height(140).FillWidth()
			})
			ui.Column(c).FillWidth().Gap(6).Children(func() {
				title, hint, label := tr("邮箱（必填）"), tr("我们会回复到这个邮箱"), tr("邮箱")
				if a.signedIn() || a.fbReport != "" {
					title, hint, label = tr("联系方式（选填）"), tr("邮箱或其他联系方式"), tr("联系方式")
				}
				ui.Text(c, title).FontSize(12.5).FontWeight(500)
				macField(c, ui.TextInput(c.Key("fb-contact"), &a.fbContact).
					Placeholder(hint).
					Label(label).
					Autocorrect(false).Capitalize(ui.CapitalizeNone).FontSize(13)).FillWidth()
			})

			a.renderFeedbackFiles(c)
			a.renderFeedbackReport(c)

			if a.fbErr != "" {
				ui.Text(c, a.fbErr).FontSize(12).TextColor(ui.RGB(255, 59, 48))
			}
			if a.fbSent {
				ui.Text(c, tr("感谢你的反馈！")).FontSize(13).FontWeight(500).TextColor(ui.RGB(52, 199, 89))
				if macLink(c, "fb-inbox", tr("在本机消息中心查看回复")) {
					a.openMessages()
				}
			}

			ui.Row(c).FillWidth().Gap(14).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tr("会附带版本、平台和设备 ID（登录后还有账号 ID）")).
					FontSize(12).TextColor(t.TextMuted).LineHeight(1.45).Grow(1).MinWidth(0)
				btn := macButton(c.Key("fb-send"), tr("提交反馈"), true)
				if a.fbBusy || a.fbPicking {
					btn.Disabled(true)
				}
				if btn.Clicked() && !a.fbBusy && !a.fbPicking {
					a.submitFeedback()
				}
			})
		})
	})
	if macLink(c, "fb-github", tr("在 GitHub 提交公开 Issue")) {
		c.OpenURL("https://github.com/SuInk/snowremote/issues/new")
	}
}

func (a *App) submitFeedback() {
	if strings.TrimSpace(a.fbMessage) == "" {
		a.fbErr = tr("请填写反馈内容")
		return
	}
	// Whoever comes from a connection that failed is not held up for an address: what happened is in the report.
	if !feedbackContactOK(a.fbContact, a.signedIn() || a.fbReport != "") {
		a.fbErr = tr("请填写正确的邮箱，方便我们回复你")
		return
	}
	token, err := a.inboxToken(true)
	if err != nil {
		a.fbErr = tr("无法保存回复凭证，请稍后重试")
		return
	}
	a.fbBusy = true
	a.fbErr = ""
	a.fbSent = false

	cats := []string{"bug", "feature", "other"}
	cat := "other"
	if a.fbCategory >= 0 && a.fbCategory < len(cats) {
		cat = cats[a.fbCategory]
	}

	var deviceID, acctID string
	if a.authStore != nil {
		deviceID = a.authStore.Identity().DeviceID
	}
	if a.signedIn() {
		acctID = a.acctStatus.AccountID
	}

	f := account.FeedbackView{InboxToken: token, Attachments: a.fbFiles,
		AccountID: acctID,
		DeviceID:  deviceID,
		Platform:  accountPlatform(),
		Version:   shownVersion(),
		Category:  cat,
		Message:   a.feedbackText(),
		Contact:   a.fbContact,
	}
	service := a.accountService()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		err := (&account.Client{BaseURL: service}).SendFeedback(ctx, f)
		a.runUI(func() {
			a.fbBusy = false
			if err != nil {
				a.fbErr = err.Error()
				return
			}
			a.fbSent = true
			a.fbFiles = nil
			a.fbMessage = ""
			a.fbContact = ""
			a.fbCategory = 0
			a.fbReport, a.fbWithReport = "", false
		})
	}()
}
