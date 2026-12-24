package uiapp

import (
	"context"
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
	fbSent     bool
	fbErr      string
}

func (a *App) renderFeedbackPrefs(c *ui.Context) {
	t := c.Theme()
	groupedCard(c, func() {
		ui.Column(c).FillWidth().Padding(12).Gap(12).Children(func() {
			ui.Text(c, tr("告诉我们你的想法、遇到的问题，或希望加入的功能。")).FontSize(12.5).TextColor(t.TextMuted).LineHeight(1.45)

			// Category
			ui.Text(c, tr("类型")).FontSize(12.5).FontWeight(500)
			cats := []string{tr("问题反馈"), tr("功能建议"), tr("其他")}
			if i := macSelect(c, "fb-cat", cats, a.fbCategory, 160); i >= 0 {
				a.fbCategory = i
			}

			// Message
			ui.Text(c, tr("内容")).FontSize(12.5).FontWeight(500)
			macField(c, ui.TextArea(c.Key("fb-msg"), &a.fbMessage).
				Placeholder(tr("请描述你的反馈…")).
				Label(tr("反馈内容")).FontSize(13)).Height(120).FillWidth()

			// Contact
			ui.Text(c, tr("联系方式（选填）")).FontSize(12.5).FontWeight(500)
			macField(c, ui.TextInput(c.Key("fb-contact"), &a.fbContact).
				Placeholder(tr("邮箱或其他联系方式")).
				Label(tr("联系方式")).
				Autocorrect(false).Capitalize(ui.CapitalizeNone).FontSize(13)).FillWidth()

			if a.fbErr != "" {
				ui.Text(c, a.fbErr).FontSize(12).TextColor(ui.RGB(255, 59, 48))
			}

			if a.fbSent {
				ui.Text(c, tr("感谢你的反馈！")).FontSize(13).FontWeight(500).TextColor(ui.RGB(52, 199, 89))
			}

			// Submit button
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Spacer(c)
				btn := macButton(c.Key("fb-send"), tr("提交反馈"), true)
				if a.fbBusy {
					btn.Disabled(true)
				}
				if btn.Clicked() && !a.fbBusy {
					a.submitFeedback()
				}
			})
		})
	})

	groupedCard(c, func() {
		macSettingRow(c, "AnyRemote "+shownVersion(), tr("反馈会附带版本、平台和设备 ID（登录后还有账号 ID），帮助我们定位问题。"), nil)
	})
}

func (a *App) submitFeedback() {
	if strings.TrimSpace(a.fbMessage) == "" {
		a.fbErr = tr("请填写反馈内容")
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

	f := account.FeedbackView{
		AccountID: acctID,
		DeviceID:  deviceID,
		Platform:  accountPlatform(),
		Version:   shownVersion(),
		Category:  cat,
		Message:   a.fbMessage,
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
			a.fbMessage = ""
			a.fbContact = ""
			a.fbCategory = 0
		})
	}()
}
