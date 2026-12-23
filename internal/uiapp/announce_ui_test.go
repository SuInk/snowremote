package uiapp

import (
	"encoding/json"
	"image/png"
	"os"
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

	// Turned off: none, nor later when turned on again.
	c := &App{configDir: t.TempDir()}
	c.settings.AnnounceNotifyOff = true
	if got := c.gotAnnouncements(list, now); len(got) != 0 {
		t.Fatalf("notified while off of %+v", got)
	}
	// One over by now goes away without another fetch.
	c.announcements = []account.AnnouncementView{{ID: "x", ExpiresAt: now.Unix() - 1}}
	if n, ok := c.shownAnnouncement(now); ok {
		t.Fatalf("shows one that is over: %+v", n)
	}
}

// ANYREMOTE_PREVIEW_ANNOUNCE is a prefix for pictures of the strip.
func TestAnnouncementPreview(t *testing.T) {
	out := os.Getenv("ANYREMOTE_PREVIEW_ANNOUNCE")
	app, err := New(Options{ConfigDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer app.cleanup()
	app.announcements = []account.AnnouncementView{{ID: "n", Title: "今晚 23:00 账号服务维护", Body: "大约 10 分钟，期间不能登录新设备，已连接的电脑不受影响。", Link: "https://anyremote.0oq.net"}}
	for name, th := range map[string]*ui.Theme{"light": ui.LightTheme(), "dark": ui.DarkTheme()} {
		view := func(c *ui.Context) { c.SetTheme(th); app.View(c) }
		_ = ui.Render(view, 1100, 700, 1)
		img := ui.Render(view, 1100, 700, 1)
		if out == "" {
			continue
		}
		f, err := os.Create(out + "-" + name + ".png")
		if err != nil {
			t.Fatal(err)
		}
		_ = png.Encode(f, img)
		f.Close()
	}
}
