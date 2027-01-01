package uiapp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"

	"anyremote/internal/account"
	"anyremote/internal/tailnet"
)

// 公告: what whoever runs the account service tells everyone (internal/account/announcements.go). The
// newest one not closed yet shows at the foot of the sidebar, and one marked so is also a system notification, once.
// No sign-in is needed.

const (
	announceFirst = 10 * time.Second
	announceEvery = 2 * time.Minute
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
	inboxScope             string
	inboxBusy, inboxFailed bool
	announcements          []account.AnnouncementView
	announceMem            announceMemory
	announceRead           account.AnnouncementView // in the dialog while announceOpen
	announceOpen           bool
	announceText           markdown.Options // the dialog's, with the images it loaded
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
	a.inboxScope = a.messageScope()
	go func() {
		timer := time.NewTimer(announceFirst)
		defer timer.Stop()
		for {
			select {
			case <-a.scanCtx.Done():
				return
			case <-timer.C:
				a.runUI(a.refreshMessages)
				timer.Reset(announceEvery)
			}
		}
	}()
}

func (a *App) inboxNoticeEnabled(n account.AnnouncementView) bool {
	if n.IsReply {
		return !a.settings.ReplyNotifyOff
	}
	return !a.settings.AnnouncementNotifyOff
}

// gotAnnouncements takes a fresh list and returns those to notify of, each only ever once.
func (a *App) gotAnnouncements(list []account.AnnouncementView, now time.Time) []account.AnnouncementView {
	a.announcements = list
	changed := false
	var out []account.AnnouncementView
	for _, n := range list {
		if !n.Notify || slices.Contains(a.announceMem.Notified, n.ID) {
			continue
		}
		changed = true
		a.announceMem.Notified = append(a.announceMem.Notified, n.ID)
		if a.inboxNoticeEnabled(n) && !slices.Contains(a.announceMem.Closed, n.ID) && now.Sub(time.Unix(n.CreatedAt, 0)) < announceFresh {
			out = append(out, n)
		}
	}
	if len(a.announceMem.Notified) > 200 {
		a.announceMem.Notified = a.announceMem.Notified[len(a.announceMem.Notified)-200:]
	}
	if changed {
		a.saveAnnounceMemory()
	}
	return out
}

// shownAnnouncement is the newest one neither closed nor over.
func (a *App) shownAnnouncement(now time.Time) (account.AnnouncementView, bool) {
	for _, n := range a.announcements {
		if a.inboxNoticeEnabled(n) && (n.ExpiresAt == 0 || n.ExpiresAt > now.Unix()) && !slices.Contains(a.announceMem.Closed, n.ID) {
			return n, true
		}
	}
	return account.AnnouncementView{}, false
}

func (a *App) closeAnnouncement(ids ...string) {
	for _, id := range ids {
		a.announceMem.Closed = slices.DeleteFunc(a.announceMem.Closed, func(v string) bool { return v == id })
		a.announceMem.Closed = append(a.announceMem.Closed, id)
	}
	if n := len(a.announceMem.Closed); n > 500 {
		a.announceMem.Closed = a.announceMem.Closed[n-500:]
	}
	a.saveAnnounceMemory()
}

// renderAnnouncement is the strip atop the page, only without the sidebar, which has the card
// (renderSidebarAnnouncement); not over a remote window, whose picture it would push down.
func (a *App) renderAnnouncement(c *ui.Context) {
	if a.mode == modeWindowStream || a.page == navMessages || a.desktop && !a.sideHidden {
		return
	}
	if n, ok := a.shownAnnouncement(time.Now()); ok {
		ui.Box(c.Key("announce-"+n.ID)).FillWidth().Shrink(0).Padding(6, 20, 12, 20).Children(func() {
			a.announcementCard(c, n)
		})
	}
}

// announcementRow renders an announcement inside the unified sidebar notice card.
func (a *App) announcementRow(c *ui.Context, n account.AnnouncementView) {
	t := c.Theme()
	accent := macAccent(t)
	ui.Row(c.Key("announce-"+n.ID)).FillWidth().Padding(8, 6, 8, 10).Gap(9).AlignItems(ui.Start).Background(accent.Alpha(0.06)).Children(func() {
		ui.Box(c).Size(18, 18).Shrink(0).Center().Children(func() {
			if n.IsReply {
				sf(c, "bubble.left", svgChat, 13).Color(accent)
			} else {
				sf(c, "megaphone", svgMegaphone, 13).Color(accent)
			}
		})
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, n.Title).FontSize(12.5).FontWeight(600).LineHeight(1.45).MaxLines(2)
			if n.Body != "" && !n.IsReply {
				ui.Text(c, n.Body).FontSize(11.5).LineHeight(1.4).TextColor(t.TextMuted).MaxLines(3)
			}
			switch {
			case announcementLong(n) || n.IsReply:
				if announcementLink(c, "announce-more", tr("查看全文")) {
					a.announceOpen, a.announceRead = true, n
					a.closeAnnouncement(n.ID)
				}
			case n.Link != "":
				if announcementLink(c, "announce-link", tr("查看详情")) {
					a.closeAnnouncement(n.ID)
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

// announcementLong is whether a card may cut the text short, or leaves out more than that: a link, an
// image, bold text.
func announcementLong(n account.AnnouncementView) bool {
	return n.MD != "" && n.MD != n.Body || utf8.RuneCountInString(n.Body) > 45 || utf8.RuneCountInString(n.Title) > 24 || strings.Contains(n.Body, "\n")
}

func (a *App) announcementCard(c *ui.Context, n account.AnnouncementView) {
	t := c.Theme()
	accent := macAccent(t)
	ui.Row(c).FillWidth().Padding(8, 6, 9, 10).Gap(8).Radius(10).AlignItems(ui.Start).Background(accent.Alpha(0.1)).Children(func() {
		ui.Box(c).Height(20).Shrink(0).Center().Children(func() {
			if n.IsReply {
				sf(c, "bubble.left", svgChat, 13).Color(accent)
			} else {
				sf(c, "megaphone", svgMegaphone, 13).Color(accent)
			}
		})
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, n.Title).FontSize(12.5).FontWeight(600).LineHeight(1.5).MaxLines(2)
			if n.Body != "" && !n.IsReply {
				ui.Text(c, n.Body).FontSize(12).LineHeight(1.45).TextColor(t.TextMuted).MaxLines(3)
			}
			switch {
			case announcementLong(n) || n.IsReply:
				if announcementLink(c, "announce-more", tr("查看全文")) {
					a.announceOpen, a.announceRead = true, n
					a.closeAnnouncement(n.ID)
				}
			case n.Link != "":
				if announcementLink(c, "announce-link", tr("查看详情")) {
					a.closeAnnouncement(n.ID)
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

// Credentials are installation-local and kept apart across accounts and service URLs.
func (a *App) messageScope() string {
	identity := "guest"
	if a.acct != nil {
		if sv := a.acct.Current(); sv != nil {
			identity = "user." + sv.AccountID
		}
	}
	// The scope is hashed into the filename. Keep the original namespace so
	// an upgrade can still retrieve replies to feedback sent before migration.
	service := a.accountService()
	if service == account.DefaultService {
		service = account.LegacyService
	}
	return service + "\x00" + identity
}

func (a *App) inboxToken(create bool) (string, error) {
	path := filepath.Join(dirOrDefault(a.configDir), fmt.Sprintf("inbox-%x.token", sha256.Sum256([]byte(a.messageScope()))))
	b, err := os.ReadFile(path)
	if err == nil {
		if raw, decodeErr := hex.DecodeString(string(b)); decodeErr != nil || len(raw) != 32 {
			return "", errors.New("invalid inbox credential")
		}
		return string(b), nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if !create {
		return "", nil
	}
	var key [32]byte
	rand.Read(key[:])
	token := hex.EncodeToString(key[:])
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", err
	}
	_, err = file.WriteString(token)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(path)
		return "", err
	}
	return token, nil
}

func (a *App) messageFeatures() []string {
	features := []string{runtime.GOARCH}
	if a.signedIn() {
		features = append(features, "signed-in")
	} else {
		features = append(features, "guest")
	}
	if a.grouped() {
		features = append(features, "paired")
	}
	if a.tn.status.State == tailnet.StateRunning {
		features = append(features, "tailscale")
	}
	if strings.Contains(shownVersion(), "-canary.") {
		features = append(features, "canary")
	}
	return features
}

// Called on the UI thread; an old account's in-flight response must not appear after switching.
func (a *App) refreshMessages() {
	scope := a.messageScope()
	if scope != a.inboxScope {
		a.inboxScope = scope
		a.announcements = nil
		a.announceOpen = false
		a.announceRead = account.AnnouncementView{}
		a.inboxBusy = false
	}
	if a.inboxBusy {
		return
	}
	token, err := a.inboxToken(false)
	if err != nil {
		a.inboxFailed = true
		return
	}
	a.inboxBusy = true
	service, version, features := a.accountService(), shownVersion(), a.messageFeatures()
	go func() {
		ctx, cancel := context.WithTimeout(a.scanCtx, 20*time.Second)
		defer cancel()
		list, err := (&account.Client{BaseURL: service}).Messages(ctx, accountPlatform(), version, features, token)
		a.runUI(func() {
			if scope != a.inboxScope {
				return
			}
			a.inboxBusy = false
			if scope != a.messageScope() {
				return
			}
			a.inboxFailed = err != nil
			if err != nil {
				return
			}
			for _, n := range a.gotAnnouncements(list, time.Now()) {
				note := mygo.NewNotification(mygo.NotificationOptions{ID: "announce-" + n.ID, Title: n.Title, Body: n.Body, Group: "announcements"})
				go func() { _ = note.Show() }()
			}
		})
	}()
}

func (a *App) unreadMessages() int {
	count := 0
	now := time.Now().Unix()
	for _, n := range a.announcements {
		if (n.ExpiresAt == 0 || n.ExpiresAt > now) && !slices.Contains(a.announceMem.Closed, n.ID) {
			count++
		}
	}
	return count
}

func (a *App) messageLabel() string {
	label := tr("消息中心")
	if count := a.unreadMessages(); count > 0 {
		label += fmt.Sprintf("  ·  %d", count)
	}
	return label
}

func (a *App) openMessages() {
	if a.mode == modeWindowStream {
		a.leaveStreamToBrowser()
	}
	a.page, a.prefsSub = navMessages, ""
	a.refreshMessages()
}

func (a *App) renderMessageCenter(c *ui.Context) {
	_, _, bottom, _ := c.SafeArea()
	ui.Scroll(c).Grow(1).Basis(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(16, 16, a.tabBarReserve(bottom), 16).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(640).Gap(16).Children(func() { a.renderMessages(c) })
		})
	})
}

func (a *App) renderMessages(c *ui.Context) {
	t := c.Theme()
	var list []account.AnnouncementView
	now := time.Now().Unix()
	for _, n := range a.announcements {
		if n.ExpiresAt == 0 || n.ExpiresAt > now {
			list = append(list, n)
		}
	}
	ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
		label := fmt.Sprintf(tr("%d 条未读"), a.unreadMessages())
		if a.inboxFailed {
			label = tr("刷新失败，请重试")
		}
		ui.Text(c, label).FontSize(12).TextColor(t.TextMuted)
		ui.Spacer(c)
		if macLink(c, "messages-refresh", tr("刷新")) {
			a.refreshMessages()
		}
		if a.unreadMessages() > 0 && announcementLink(c, "messages-all", tr("全部已读")) {
			ids := make([]string, 0, len(list))
			for _, n := range list {
				ids = append(ids, n.ID)
			}
			a.closeAnnouncement(ids...)
		}
	})
	if len(list) == 0 {
		ui.Text(c, tr("暂无消息")).TextColor(t.TextMuted).Padding(20, 0)
		return
	}
	groupedCard(c, func() {
		for i, n := range list {
			if i != 0 {
				ui.Divider(c).Margin(0, 16)
			}
			b := ui.ButtonBase(c.Key("message-"+n.ID)).FillWidth().Padding(14, 16).Gap(12).AlignItems(ui.Start).Label(n.Title).FocusRing(false)
			if b.Hovered() {
				b.Background(t.Text.Alpha(0.04))
			}
			b.Children(func() {
				if n.IsReply {
					sf(c, "bubble.left", svgChat, 16).Color(macAccent(t))
				} else {
					sf(c, "megaphone", svgMegaphone, 16).Color(macAccent(t))
				}
				ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(5).Children(func() {
					ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
						if !slices.Contains(a.announceMem.Closed, n.ID) {
							ui.Box(c).Size(7, 7).Radius(4).Background(macAccent(t))
						}
						ui.Text(c, n.Title).Grow(1).MinWidth(0).FontSize(13).FontWeight(600).MaxLines(2)
						ui.Text(c, time.Unix(n.CreatedAt, 0).Format("01-02 15:04")).FontSize(11).TextColor(t.TextMuted)
					})
					if n.Body != "" {
						ui.Text(c, strings.Join(strings.Fields(n.Body), " ")).FontSize(12.5).TextColor(t.TextMuted).LineHeight(1.45).MaxLines(2)
					}
				})
			})
			if b.Clicked() {
				a.announceOpen, a.announceRead = true, n
				a.closeAnnouncement(n.ID)
			}
		}
	})
}
