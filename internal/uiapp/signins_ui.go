package uiapp

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/account"
)

// MARK: - 登录记录
//
// The account's latest sign-ins, as the service logged them: which device, when, how, from what address
// and where. A sign-in nobody recognizes is the cue to remove that device and change the password.

const signInsShown = 6 // before 显示全部

// signInMethodName names how a sign-in was made.
func signInMethodName(provider string) string {
	switch provider {
	case "":
		return ""
	case account.ProviderPassword:
		return tr("用户名密码")
	case account.ProviderEmail:
		return tr("邮箱")
	case account.ProviderApple:
		return "Apple"
	}
	return providerName(provider)
}

// signInWhen is a sign-in's time as a person reads it: 今天 15:04, 昨天 15:04, 12月6日 15:04, or with the year.
func signInWhen(at, now time.Time) string {
	at, now = at.Local(), now.Local()
	day := func(t time.Time) time.Time { y, m, d := t.Date(); return time.Date(y, m, d, 0, 0, 0, 0, time.Local) }
	clock := at.Format("15:04")
	switch days := int(day(now).Sub(day(at)).Hours() / 24); {
	case days == 0:
		return tr("今天") + " " + clock
	case days == 1:
		return tr("昨天") + " " + clock
	case at.Year() == now.Year():
		return fmt.Sprintf(tr("%d月%d日"), int(at.Month()), at.Day()) + " " + clock
	}
	return fmt.Sprintf(tr("%d年%d月%d日"), at.Year(), int(at.Month()), at.Day()) + " " + clock
}

// signInDetail is the line under a sign-in's device: when · how · address · place.
func signInDetail(s account.SignIn, now time.Time) string {
	parts := []string{signInWhen(s.At, now)}
	for _, p := range []string{signInMethodName(s.Provider), s.IP, s.Location} {
		if p = strings.TrimSpace(p); p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, " · ")
}

func (a *App) renderSignInHistory(c *ui.Context) {
	if len(a.acctSignIns) == 0 {
		return
	}
	t := c.Theme()
	list := a.acctSignIns
	if !macStyle && !a.acctSignInsAll && len(list) > signInsShown {
		list = list[:signInsShown]
	}
	now := time.Now()
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		if !macStyle { // there on a page of its own, all of it
			sectionHeader(c, tr("登录记录"), "")
		}
		groupedCard(c, func() {
			for i, s := range list {
				if i > 0 {
					ui.Divider(c).Margin(0, 0, 0, 52)
				}
				sym, ic := deviceIcon(acctDevice{DeviceID: s.DeviceID, DeviceName: s.DeviceName, Platform: s.Platform})
				name := s.DeviceName
				if name == "" {
					name = tr("未命名设备")
				}
				ui.Box(c.Key(fmt.Sprintf("signin-%d", i))).FillWidth().Children(func() {
					a.deviceRowBody(c, sym, ic, name, signInDetail(s, now), func() {
						if s.ThisDevice {
							ui.Text(c, tr("本机")).FontSize(11).FontWeight(600).TextColor(macAccent(t)).
								Padding(2, 6).Radius(5).Background(macAccent(t).Alpha(0.12))
						}
					})
				})
			}
		})
		ui.Row(c).FillWidth().AlignItems(ui.Center).Padding(0, 4).Children(func() {
			hint := tr("不认识的登录：移除那台设备，再修改密码。")
			ui.Text(c, hint).FontSize(12.5).TextColor(t.TextMuted).Grow(1).MinWidth(0)
			if !macStyle && len(a.acctSignIns) > signInsShown {
				label := fmt.Sprintf(tr("显示全部 %d 条"), len(a.acctSignIns))
				if a.acctSignInsAll {
					label = tr("收起")
				}
				if macLink(c, "signins-all", label) {
					a.acctSignInsAll = !a.acctSignInsAll
				}
			}
		})
	})
}
