package uiapp

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"anyremote/internal/account"
)

// 公告: what whoever runs the account service tells everyone (internal/account/announcements.go). The
// newest one not closed yet shows atop the page, and one marked so is also a system notification, once.
// No sign-in is needed.

const (
	announceFirst = 10 * time.Second
	announceEvery = 30 * time.Minute
	// An older one is not notified of: a new install isn't greeted with last month's news.
	announceFresh = 7 * 24 * time.Hour
)

// announceMemory is announcements.json: which ones were closed and notified of. Apart from
// ui_settings.json, which the viewer processes write too.
type announceMemory struct {
	Closed   []string `json:"closed,omitempty"`
	Notified []string `json:"notified,omitempty"`
}

type announceState struct {
	announcements []account.AnnouncementView
	announceMem   announceMemory
}

func (a *App) announcePath() string {
	return filepath.Join(dirOrDefault(a.configDir), "announcements.json")
}

func (a *App) saveAnnounceMemory() {
	b, _ := json.Marshal(a.announceMem)
	if err := os.WriteFile(a.announcePath(), b, 0o600); err != nil {
		log.Printf("announcements: %v", err)
	}
}

// watchAnnouncements looks for announcements now and then until the app quits.
func (a *App) watchAnnouncements() {
	if b, err := os.ReadFile(a.announcePath()); err == nil {
		_ = json.Unmarshal(b, &a.announceMem)
	}
	service := a.accountService()
	go func() {
		wait := announceFirst
		for {
			select {
			case <-a.scanCtx.Done():
				return
			case <-time.After(wait):
			}
			wait = announceEvery
			ctx, cancel := context.WithTimeout(a.scanCtx, 20*time.Second)
			list, err := (&account.Client{BaseURL: service}).Announcements(ctx, accountPlatform())
			cancel()
			if err != nil {
				continue // offline, or an older service: what was fetched before stays
			}
			a.runUI(func() {
				for _, n := range a.gotAnnouncements(list, time.Now()) {
					note := mygo.NewNotification(mygo.NotificationOptions{ID: "announce-" + n.ID, Title: n.Title, Body: n.Body, Group: "announcements"})
					go func() { _ = note.Show() }()
				}
			})
		}
	}()
}

// gotAnnouncements takes a fresh list and returns those to notify of, each only ever once.
func (a *App) gotAnnouncements(list []account.AnnouncementView, now time.Time) []account.AnnouncementView {
	a.announcements = list
	var out []account.AnnouncementView
	for _, n := range list {
		if !n.Notify || slices.Contains(a.announceMem.Notified, n.ID) {
			continue
		}
		a.announceMem.Notified = append(a.announceMem.Notified, n.ID)
		if !a.settings.AnnounceNotifyOff && !slices.Contains(a.announceMem.Closed, n.ID) && now.Sub(time.Unix(n.CreatedAt, 0)) < announceFresh {
			out = append(out, n)
		}
	}
	if len(a.announceMem.Notified) > 200 {
		a.announceMem.Notified = a.announceMem.Notified[len(a.announceMem.Notified)-200:]
	}
	a.saveAnnounceMemory()
	return out
}

// shownAnnouncement is the newest one neither closed nor over.
func (a *App) shownAnnouncement(now time.Time) (account.AnnouncementView, bool) {
	for _, n := range a.announcements {
		if (n.ExpiresAt == 0 || n.ExpiresAt > now.Unix()) && !slices.Contains(a.announceMem.Closed, n.ID) {
			return n, true
		}
	}
	return account.AnnouncementView{}, false
}

func (a *App) closeAnnouncement(id string) {
	a.announceMem.Closed = append(a.announceMem.Closed, id)
	if len(a.announceMem.Closed) > 200 {
		a.announceMem.Closed = a.announceMem.Closed[len(a.announceMem.Closed)-200:]
	}
	a.saveAnnounceMemory()
}

// renderAnnouncement is the strip atop the page; not over a remote window, whose picture it would push down.
func (a *App) renderAnnouncement(c *ui.Context) {
	if a.mode == modeWindowStream {
		return
	}
	n, ok := a.shownAnnouncement(time.Now())
	if !ok {
		return
	}
	t := c.Theme()
	accent := macAccent(t)
	ui.Box(c.Key("announce-"+n.ID)).FillWidth().Shrink(0).Padding(6, 12, 12, 12).Children(func() {
		ui.Row(c).FillWidth().Padding(9, 8, 9, 12).Gap(10).Radius(10).AlignItems(ui.Start).Background(accent.Alpha(0.1)).Children(func() {
			ui.Box(c).Height(20).Shrink(0).Center().Children(func() { sf(c, "megaphone", svgMegaphone, 14).Color(accent) })
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, n.Title).FontSize(13).FontWeight(600).LineHeight(1.45)
				if n.Body != "" {
					ui.Text(c, n.Body).FontSize(12.5).LineHeight(1.45).TextColor(t.TextMuted).MaxLines(6)
				}
				if n.Link != "" {
					l := ui.ButtonBase(c.Key("announce-link")).Padding(2, 0).Label(tr("查看详情")).AlignSelf(ui.Start).FocusRing(false)
					l.Children(func() { ui.Text(c, tr("查看详情")).FontSize(12.5).FontWeight(500).TextColor(accent) })
					if l.Clicked() {
						c.OpenURL(n.Link)
					}
				}
			})
			if toolbarIconButton(c.Key("announce-close"), "xmark", svgClose, tr("关闭"), false).Clicked() {
				a.closeAnnouncement(n.ID)
			}
		})
	})
}
