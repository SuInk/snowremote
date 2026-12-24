package uiapp

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"

	"anyremote/internal/account"
)

// 公告: what whoever runs the account service tells everyone (internal/account/announcements.go). The
// newest one not closed yet shows at the foot of the sidebar, and one marked so is also a system notification, once.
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
	announceRead  account.AnnouncementView // in the dialog while announceOpen
	announceOpen  bool
	announceText  markdown.Options // the dialog's, with the images it loaded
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

// renderAnnouncement is the strip atop the page, only without the sidebar, which has the card
// (renderSidebarAnnouncement); not over a remote window, whose picture it would push down.
func (a *App) renderAnnouncement(c *ui.Context) {
	if a.mode == modeWindowStream || a.desktop && !a.sideHidden {
		return
	}
	if n, ok := a.shownAnnouncement(time.Now()); ok {
		ui.Box(c.Key("announce-"+n.ID)).FillWidth().Shrink(0).Padding(6, 20, 12, 20).Children(func() {
			a.announcementCard(c, n)
		})
	}
}

// renderSidebarAnnouncement is the card at the foot of the sidebar, over 全部设备: it is about the
// app, not about the computer the page shows.
func (a *App) renderSidebarAnnouncement(c *ui.Context) {
	if n, ok := a.shownAnnouncement(time.Now()); ok {
		ui.Box(c.Key("announce-"+n.ID)).FillWidth().Shrink(0).Padding(4, sideInset, 8, sideInset).Children(func() {
			a.announcementCard(c, n)
		})
	}
}

// announcementLong is whether a card may cut the text short, or leaves out more than that: a link, an
// image, bold text.
func announcementLong(n account.AnnouncementView) bool {
	return n.MD != "" && n.MD != n.Body || utf8.RuneCountInString(n.Body) > 45 || utf8.RuneCountInString(n.Title) > 24 || strings.Contains(n.Body, "\n")
}

func (a *App) announcementCard(c *ui.Context, n account.AnnouncementView) {
	t := c.Theme()
	accent := macAccent(t)
	ui.Row(c).FillWidth().Padding(8, 6, 9, 10).Gap(8).Radius(10).AlignItems(ui.Start).Background(accent.Alpha(0.1)).Children(func() {
		ui.Box(c).Height(20).Shrink(0).Center().Children(func() { sf(c, "megaphone", svgMegaphone, 13).Color(accent) })
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, n.Title).FontSize(12.5).FontWeight(600).LineHeight(1.5).MaxLines(2)
			if n.Body != "" {
				ui.Text(c, n.Body).FontSize(12).LineHeight(1.45).TextColor(t.TextMuted).MaxLines(3)
			}
			switch {
			case announcementLong(n):
				if announcementLink(c, "announce-more", tr("查看全文")) {
					a.announceOpen, a.announceRead = true, n
				}
			case n.Link != "":
				if announcementLink(c, "announce-link", tr("查看详情")) {
					c.OpenURL(n.Link)
				}
			}
		})
		x := ui.ButtonBase(c.Key("announce-close")).Size(22, 22).Radius(6).Shrink(0).Center().Label(tr("关闭")).Tooltip(tr("关闭")).FocusRing(false)
		if x.Hovered() {
			x.Background(t.Text.Alpha(0.08))
		}
		x.Children(func() { sf(c, "xmark", svgClose, 10).Color(t.TextMuted) })
		if x.Clicked() {
			a.closeAnnouncement(n.ID)
		}
	})
}

func announcementLink(c *ui.Context, key, text string) bool {
	b := ui.ButtonBase(c.Key(key)).Padding(2, 0).Label(text).AlignSelf(ui.Start).FocusRing(false)
	b.Children(func() { ui.Text(c, text).FontSize(12).FontWeight(500).TextColor(macAccent(c.Theme())) })
	return b.Clicked()
}

// announcementImage loads an image of an announcement. One uploaded with it is a path on service.
func announcementImage(service, addr string) (ui.ImageSource, error) {
	if strings.HasPrefix(addr, "/") && !strings.HasPrefix(addr, "//") {
		addr = strings.TrimSuffix(service, "/") + addr
	} else if !strings.HasPrefix(addr, "https://") {
		return nil, errors.New("not an https address")
	}
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Get(addr)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, errors.New(resp.Status)
	}
	const most = 10 << 20
	b, err := io.ReadAll(io.LimitReader(resp.Body, most+1))
	if err != nil {
		return nil, err
	}
	if len(b) > most {
		return nil, errors.New("too large")
	}
	return ui.DecodeBitmap(b)
}

// announcementOptions reads what the service does (internal/account/announcemd.go), no more.
func (a *App) announcementOptions(c *ui.Context) *markdown.Options {
	o := &a.announceText
	th := markdown.DefaultTheme(c.Theme())
	th.FontSize, th.Link = 13, macAccent(c.Theme())
	for i, size := range []float32{1.4, 1.25, 1.1} {
		th.Headings[i].Size, th.Headings[i].Rule = size, false
	}
	o.Theme = th
	o.Extensions = parser.ExtStrikethrough | parser.ExtAutolinks
	o.OnLink = func(dest string) {
		if u, err := url.Parse(dest); err == nil && (u.Scheme == "https" || u.Scheme == "http" || u.Scheme == "mailto") {
			c.OpenURL(dest)
		}
	}
	if o.LoadImage == nil {
		service := a.accountService()
		o.LoadImage = func(addr string) (ui.ImageSource, error) { return announcementImage(service, addr) }
	}
	return o
}

// renderAnnouncementDialog is a long announcement in full.
func (a *App) renderAnnouncementDialog(c *ui.Context) {
	n := a.announceRead
	macDialog(c, &a.announceOpen, n.Title, "", func() {
		_, winH := c.Size()
		if n.Body != "" {
			ui.Scroll(c).FillWidth().MaxHeight(max(120, winH-240)).Children(func() {
				if n.MD != "" {
					markdown.View(c, n.MD, a.announcementOptions(c))
				} else { // a service from before Markdown
					ui.Text(c, n.Body).FontSize(13).LineHeight(1.5).Selectable()
				}
			})
		}
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			if n.Link != "" && announcementLink(c, "announce-dialog-link", tr("查看详情")) {
				c.OpenURL(n.Link)
			}
			ui.Spacer(c)
			if macButton(c.Key("announce-done"), tr("关闭"), true).Clicked() {
				a.announceOpen = false
				a.closeAnnouncement(n.ID)
			}
		})
	})
}
