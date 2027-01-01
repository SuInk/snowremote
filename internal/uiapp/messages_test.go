package uiapp

import (
	"os"
	"testing"
	"time"

	"anyremote/internal/account"
)

func TestMessageCenter(t *testing.T) {
	a, _, tt := macApp(t)
	tt.SetSize(940, 560)
	a.permScreenOK, a.permAccessOK = true, true
	a.page, a.prefsSub = navPreferences, "notifications"
	tt.Frame()
	if !tt.HasText("通知设置") || !tt.HasText("有设备连接时通知") || tt.HasText("暂无消息") {
		t.Fatalf("notification settings: %v", tt.Texts())
	}
	a.page, a.prefsSub = navDevices, ""
	a.inboxScope, a.inboxBusy = a.messageScope(), true // keep the test offline
	tt.Frame()
	if err := tt.Click("消息中心"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.page != navMessages || a.prefsSub != "" {
		t.Fatal("message center opened inside settings")
	}
	now := time.Now().Unix()
	a.announcements = []account.AnnouncementView{
		{ID: "reply-first", Title: "反馈回复", Body: "连接问题已修复，请更新后再试。\n\n你的反馈\n切换网络后连接中断", CreatedAt: now, IsReply: true},
		{ID: "test", Title: "设备互联支持自动发现", Body: "打开设备列表即可查看附近的电脑。", CreatedAt: now - 3600},
		{ID: "expired", Title: "过期消息", ExpiresAt: now - 1},
	}
	tt.Frame()
	saveSnap(t, tt, "messages.png")
	if tt.HasText("有设备连接时通知") || !tt.HasText("2 条未读") || tt.HasText("过期消息") {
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

func TestNotificationSettingsMigration(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(settingsFilePath(dir), []byte(`{"file_notify_off":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := loadUserSettings(dir)
	if !cfg.MessageNotifyOff || !cfg.FileNotifyOff || cfg.ConnectNotifyOff {
		t.Fatal("legacy notification choices lost")
	}
	if err := os.WriteFile(settingsFilePath(dir), []byte(`{"message_notify_off":true}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg = loadUserSettings(dir)
	if !cfg.AnnouncementNotifyOff || !cfg.ReplyNotifyOff || cfg.FileNotifyOff {
		t.Fatal("inbox notifications should inherit message preference")
	}
	for mask := 0; mask < 32; mask++ {
		cfg.AnnouncementNotifyOff, cfg.ReplyNotifyOff = mask&8 != 0, mask&16 != 0
		cfg.ConnectNotifyOff, cfg.MessageNotifyOff, cfg.FileNotifyOff = mask&1 != 0, mask&2 != 0, mask&4 != 0
		saveUserSettings(dir, cfg)
		got := loadUserSettings(dir)
		if got.ConnectNotifyOff != cfg.ConnectNotifyOff || got.MessageNotifyOff != cfg.MessageNotifyOff || got.FileNotifyOff != cfg.FileNotifyOff || got.AnnouncementNotifyOff != cfg.AnnouncementNotifyOff || got.ReplyNotifyOff != cfg.ReplyNotifyOff {
			t.Errorf("notification choices changed after restart for mask %d", mask)
		}
	}
}
