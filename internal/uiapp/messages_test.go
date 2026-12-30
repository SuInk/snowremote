package uiapp

import (
	"testing"
	"time"

	"anyremote/internal/account"
)

func TestMessageCenter(t *testing.T) {
	a, _, tt := macApp(t)
	tt.SetSize(940, 560)
	a.permScreenOK, a.permAccessOK = true, true
	a.page, a.prefsSub = navPreferences, "messages"
	now := time.Now().Unix()
	a.announcements = []account.AnnouncementView{
		{ID: "reply-first", Title: "反馈回复", Body: "连接问题已修复，请更新后再试。\n\n你的反馈\n切换网络后连接中断", CreatedAt: now, IsReply: true},
		{ID: "test", Title: "设备互联支持自动发现", Body: "打开设备列表即可查看附近的电脑。", CreatedAt: now - 3600},
		{ID: "expired", Title: "过期消息", ExpiresAt: now - 1},
	}
	tt.Frame()
	saveSnap(t, tt, "messages.png")
	if !tt.HasText("2 条未读") || tt.HasText("过期消息") {
		t.Fatalf("message list: %v", tt.Texts())
	}
	if err := tt.Click("反馈回复"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.announceOpen || a.unreadMessages() != 1 {
		t.Fatalf("open: %v %v", a.announceOpen, a.unreadMessages())
	}
	a.announceOpen = false
	tt.Frame()
	if err := tt.Click("全部已读"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.unreadMessages() != 0 || !tt.HasText("反馈回复") {
		t.Fatal("mark all read removed history or left unread")
	}
	if token, err := a.inboxToken(false); token != "" || err != nil {
		t.Fatalf("unexpected credential %v", err)
	}
	token, err := a.inboxToken(true)
	if err != nil || len(token) != 64 {
		t.Fatalf("credential: %v", err)
	}
	if got, err := a.inboxToken(false); err != nil || got != token {
		t.Fatal("lost inbox credential")
	}
	a.settings.AccountService = "https://other.example"
	if got, err := a.inboxToken(false); err != nil || got != "" {
		t.Fatal("wrong service inherited credential")
	}
}
