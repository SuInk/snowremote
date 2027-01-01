package uiapp

import (
	"encoding/json"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/account"
)

func TestAnnouncementsShownAndNotifiedOnce(t *testing.T) {
	now := time.Now()
	a := &App{configDir: t.TempDir()}
	fresh := account.AnnouncementView{ID: "new", Title: "新", Notify: true, CreatedAt: now.Unix()}
	quiet := account.AnnouncementView{ID: "quiet", Title: "静", CreatedAt: now.Unix()}
	old := account.AnnouncementView{ID: "old", Title: "旧", Notify: true, CreatedAt: now.Add(-30 * 24 * time.Hour).Unix()}
	list := []account.AnnouncementView{fresh, quiet, old}
	if got := a.gotAnnouncements(list, now); len(got) != 1 || got[0].ID != "new" {
		t.Fatalf("notified of %+v", got)
	}
	if got := a.gotAnnouncements(list, now); len(got) != 0 {
		t.Fatalf("notified again of %+v", got)
	}
	a.closeAnnouncement("new")
	if n, ok := a.shownAnnouncement(now); !ok || n.ID != "quiet" {
		t.Fatalf("shows %+v", n)
	}

	// Kept across launches.
	b := &App{configDir: a.configDir}
	raw, err := os.ReadFile(b.announcePath())
	if err != nil || json.Unmarshal(raw, &b.announceMem) != nil {
		t.Fatal(err)
	}
	if got := b.gotAnnouncements(list, now); len(got) != 0 {
		t.Fatalf("notified after a relaunch of %+v", got)
	}
	if n, _ := b.shownAnnouncement(now); n.ID != "quiet" {
		t.Fatalf("after a relaunch shows %+v", n)
	}

	// One over by now goes away without another fetch.
	c := &App{configDir: t.TempDir()}
	c.announcements = []account.AnnouncementView{{ID: "x", ExpiresAt: now.Unix() - 1}}
	if n, ok := c.shownAnnouncement(now); ok {
		t.Fatalf("shows one that is over: %+v", n)
	}
}

// ANYREMOTE_PREVIEW_ANNOUNCE is a prefix for pictures of it: in the sidebar, atop the page without the
// sidebar, and a long one in its dialog.
func TestAnnouncementPreview(t *testing.T) {
	out := os.Getenv("ANYREMOTE_PREVIEW_ANNOUNCE")
	app, err := New(Options{ConfigDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer app.cleanup()
	short := account.AnnouncementView{ID: "n", Title: "今晚 23:00 账号服务维护", Body: "大约 10 分钟，期间不能登录新设备。", Link: "https://snowremote.com"}
	long := account.AnnouncementView{ID: "l", Title: "0.2.4 发布了", Body: strings.Repeat("画面更清晰，连接更快，手机和电脑都要更新。\n", 8), Link: "https://snowremote.com"}
	rich := account.AnnouncementView{ID: "r", Title: "SnowRemote 0.2.5 来了", Body: "更新说明", Link: "https://snowremote.com",
		MD: "让**看电脑画面**更顺手，说明在[更新日志](https://snowremote.com)。\n\n## 新功能\n\n- 按钮可以放大\n- 卡片都有「⋯」\n  - 改名字\n\n![](/v1/announcements/images/x)\n\n> 先保存好工作。\n\n1. 打开设置\n2. `make update`，~~旧方法~~"}
	served := make(chan bool, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		im := image.NewRGBA(image.Rect(0, 0, 800, 300))
		draw.Draw(im, im.Bounds(), image.NewUniform(color.RGBA{58, 123, 255, 255}), image.Point{}, draw.Src)
		_ = png.Encode(w, im)
		served <- r.URL.Path == "/v1/announcements/images/x"
	}))
	defer srv.Close()
	app.settings.AccountService = srv.URL
	for _, v := range []struct {
		name   string
		n      account.AnnouncementView
		hidden bool
		open   bool
		theme  *ui.Theme
	}{
		{"side", short, false, false, ui.LightTheme()},
		{"side-dark", long, false, false, ui.DarkTheme()},
		{"top", short, true, false, ui.LightTheme()},
		{"dialog", long, false, true, ui.LightTheme()},
		{"rich", rich, false, true, ui.LightTheme()},
		{"rich-dark", rich, false, true, ui.DarkTheme()},
	} {
		app.announcements = []account.AnnouncementView{v.n}
		app.sideHidden, app.announceOpen, app.announceRead = v.hidden, v.open, v.n
		view := func(c *ui.Context) { c.SetTheme(v.theme); app.View(c) }
		_ = ui.Render(view, 1000, 640, 1)
		if v.name == "rich" {
			select {
			case ok := <-served:
				if !ok {
					t.Error("asked for another image")
				}
				time.Sleep(200 * time.Millisecond) // for it to be read
			case <-time.After(5 * time.Second):
				t.Error("the image was not fetched")
			}
		}
		img := ui.Render(view, 1000, 640, 1)
		if out == "" {
			continue
		}
		f, err := os.Create(out + "-" + v.name + ".png")
		if err != nil {
			t.Fatal(err)
		}
		_ = png.Encode(f, img)
		f.Close()
	}
}

func TestAnnouncementImageAddresses(t *testing.T) {
	for _, addr := range []string{"http://example.com/a.png", "file:///etc/hosts", "//example.com/a.png", "a.png"} {
		if _, err := announcementImage("https://a.invalid", addr); err == nil || err.Error() != "not an https address" {
			t.Errorf("%s: %v", addr, err)
		}
	}
}

func TestInboxNotificationChoices(t *testing.T) {
	now := time.Now()
	list := []account.AnnouncementView{
		{ID: "reply", IsReply: true, Notify: true, CreatedAt: now.Unix()},
		{ID: "announcement", Notify: true, CreatedAt: now.Unix()},
	}
	for mask := 0; mask < 8; mask++ {
		a := &App{configDir: t.TempDir()}
		a.settings.MessageNotifyOff = mask&4 != 0
		a.settings.AnnouncementNotifyOff = mask&2 != 0
		a.settings.ReplyNotifyOff = mask&1 != 0
		var want []string
		if mask&1 == 0 {
			want = append(want, "reply")
		}
		if mask&2 == 0 {
			want = append(want, "announcement")
		}
		var got []string
		for _, n := range a.gotAnnouncements(list, now) {
			got = append(got, n.ID)
		}
		if !slices.Equal(got, want) || a.unreadMessages() != 2 {
			t.Fatalf("mask %d: got %v, want %v and both unread", mask, got, want)
		}
		if n, ok := a.shownAnnouncement(now); ok != (len(want) > 0) || ok && n.ID != want[0] {
			t.Fatalf("wrong banner for mask %d", mask)
		}
		a.settings.ReplyNotifyOff, a.settings.AnnouncementNotifyOff = false, false
		if len(a.gotAnnouncements(list, now)) != 0 {
			t.Fatal("old items notified after enabling reminders")
		}
	}
}
