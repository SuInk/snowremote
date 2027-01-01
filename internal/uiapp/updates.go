package uiapp

import (
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/plugins/updater/native"
	"github.com/egoist/mygo/ui"
)

// updatesOn is whether the updater plugin is used: only the desktop apps
// update themselves, from the signed builds of the latest GitHub release of
// SuInk/anyremote-releases (updates in mygo.json, published by make
// release-mac), through the mirror on dl.snowremote.com first (update_mirror.go).
var updatesOn atomic.Bool

// UseUpdater turns on updates for the desktop apps. Call it before the app
// runs.
func UseUpdater() {
	if runtime.GOOS == "ios" || runtime.GOOS == "android" {
		return
	}
	// The update window's own checks (with 自动安装 off): every 30 minutes, as the automatic ones.
	mygo.Use(native.New(updater.Options{Interval: autoCheckEvery}))
	updatesOn.Store(true)
	loadUpdatePrefs()
	loadUpdateCheck()
	mygo.App.WhenReady(startAutoUpdates)
	if feed := os.Getenv("ANYREMOTE_UPDATE_FEED"); feed != "" {
		log.Printf("updates: reading the feed %s instead of updates.url", feed)
		mygo.Updater.SetSource(cacheUpdates(feedDir(feed)))
		return
	}
	mygo.Updater.SetSource(cacheUpdates(newMirrorSource()))
}

// feedDir is a feed directory other than the configured one, an http(s) URL or a
// folder, from ANYREMOTE_UPDATE_FEED: a release built by make release-mac
// can be tried on this Mac before it is published. Files are found by the
// base name of the manifest's URLs. The updater still checks them against
// the key built into the app, so it installs only updates signed with it.
type feedDir string

func (d feedDir) Manifest(ctx context.Context, _ bool) (io.ReadCloser, error) {
	return d.Open(ctx, "update-"+runtime.GOOS+"-"+runtime.GOARCH+".json")
}

func (d feedDir) Open(ctx context.Context, rawURL string) (io.ReadCloser, error) {
	name := path.Base(rawURL)
	base := string(d)
	if !strings.HasPrefix(base, "http://") && !strings.HasPrefix(base, "https://") {
		return os.Open(filepath.Join(base, name))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(base, "/")+"/"+name, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("GET %s: %s", req.URL, resp.Status)
	}
	return resp.Body, nil
}

// InstallUpdateNow installs a newer version without the update window and
// relaunches into it: SnowRemote -install-update, e.g. through
// `open -a SnowRemote --args -install-update` over SSH on a Mac that is only
// reached remotely. It does nothing when the app is up to date.
func InstallUpdateNow(ctx context.Context) error {
	if !updatesOn.Load() || !mygo.Updater.Enabled() {
		return mygo.ErrUpdatesDisabled
	}
	up, err := checkForUpdate(ctx)
	if err != nil {
		return err
	}
	if up == nil {
		log.Printf("updates: %s is the newest version", shownVersion())
		return nil
	}
	autoRunning.Lock()
	defer autoRunning.Unlock()
	return installAndRelaunch(ctx, up, false)
}

// relaunchArgs are the arguments of the app relaunched into an update: those
// it started with but -install-update, which would install again, -hidden
// and any earlier -updated-from. A bundle rename alone has no previous version.
func relaunchArgs(args []string, from string) []string {
	out := make([]string, 0, len(args)+1)
	for _, a := range args {
		name, _, _ := strings.Cut(strings.TrimLeft(a, "-"), "=")
		if strings.HasPrefix(a, "-") && (name == "install-update" || name == "updated-from" || name == "hidden") {
			continue
		}
		out = append(out, a)
	}
	if from != "" {
		out = append(out, "-updated-from="+from)
	}
	return out
}

// updateMenuItem is the menu's "检查更新…", hidden without updates.
func updateMenuItem() *mygo.MenuItem {
	if !updatesOn.Load() {
		return &mygo.MenuItem{Label: tr("检查更新…"), Hidden: true}
	}
	return updater.MenuItem()
}

// shownVersion is the version the app was built as.
func shownVersion() string {
	if v := mygo.App.Version(); v != "" {
		return v
	}
	return appVersion
}

func (a *App) languageRow(c *ui.Context) {
	macSettingRow(c, tr("语言"), "", func() {
		chosen := chosenLanguage()
		sel := 0
		labels := make([]string, len(languageChoices))
		for i, tag := range languageChoices {
			labels[i] = languageChoiceLabel(tag)
			if tag == chosen {
				sel = i
			}
		}
		if i := macSelect(c, "pref-lang", labels, sel, 140); i >= 0 && i != sel {
			chooseLanguage(languageChoices[i])
		}
	})
}

// versionRow is the version, whether there is a newer one, and 检查更新.
func (a *App) versionRow(c *ui.Context) {
	if !updatesOn.Load() || !mygo.Updater.Enabled() {
		macSettingRow(c, fmt.Sprintf(tr("版本 %s"), shownVersion()), tr("开发版本不会自动更新"), nil)
		return
	}
	a.watchUpdates()
	sub := tr("从未检查")
	newer, last := updateStatus()
	if newer != "" {
		sub = fmt.Sprintf(tr("有新版本 %s"), newer)
	} else if !last.IsZero() {
		sub = tr("已是最新版本") + " · " + fmt.Sprintf(tr("上次检查：%s"), formatRelativeTime(last.Unix()))
	}
	macSettingRow(c, fmt.Sprintf(tr("版本 %s"), shownVersion()), sub, func() {
		if updateButton(c, newer) {
			updater.CheckForUpdates()
		}
	})
}

// updateButton is 检查更新 in plain accent text beside the switches, and a filled 更新 once there is a newer
// version.
func updateButton(c *ui.Context, newer string) bool {
	if newer != "" {
		return macButton(c.Key("pref-update-check"), tr("更新"), true).Clicked()
	}
	b := ui.ButtonBase(c.Key("pref-update-check")).Height(28).Padding(0, 6).Radius(6).AlignItems(ui.Center).
		Label(tr("检查更新")).FocusRing(false)
	col := macAccent(c.Theme())
	if b.Hovered() {
		b.Background(col.Alpha(0.10))
	}
	b.Children(func() { ui.Text(c, tr("检查更新")).FontSize(13).TextColor(col).SingleLine() })
	return b.Clicked()
}

// updateRows is how updates come; none in a development build, which never updates.
func (a *App) updateRows() []func(*ui.Context) {
	if !updatesOn.Load() || !mygo.Updater.Enabled() {
		return nil
	}
	prefs := currentUpdatePrefs()
	rows := []func(*ui.Context){func(c *ui.Context) {
		macSettingRow(c, tr("自动安装更新"), tr("没有人在远控时才安装"), func() {
			on := !prefs.ManualInstall
			if macSwitch(c.Key("pref-update-install"), &on).Label(tr("自动安装更新")).Changed() {
				setUpdatePrefs(func(p *updatePrefs) { p.ManualInstall = !on })
			}
		})
	}}
	return append(rows, func(c *ui.Context) {
		macSettingRow(c, tr("抢先用测试版"), tr("新功能更早，但可能不稳定"), func() {
			on := prefs.Channel == channelCanary
			if macSwitch(c.Key("pref-update-channel"), &on).Label(tr("抢先用测试版")).Changed() {
				setUpdatePrefs(func(p *updatePrefs) {
					p.Channel = channelCanary
					if !on {
						p.Channel = channelStable
					}
				})
			}
		})
	})
}

// renderSidebarUpdateNotice shows a compact reminder card at the bottom-left of the sidebar
// whenever a newer version is available, so updates are visible without opening 设置.
func (a *App) renderSidebarUpdateNotice(c *ui.Context) {
	if !updatesOn.Load() || !mygo.Updater.Enabled() {
		return
	}
	a.watchUpdates()
	newer, _ := updateStatus()
	if newer == "" {
		return
	}
	t := c.Theme()
	accent := macAccent(t)
	title := fmt.Sprintf(tr("发现新版本 %s"), newer)
	ui.Box(c.Key("side-update-notice")).FillWidth().Shrink(0).Padding(4, sideInset, 6, sideInset).Children(func() {
		b := ui.ButtonBase(c.Key("side-update-btn")).FillWidth().Padding(8, 10).Gap(8).Radius(10).
			AlignItems(ui.Center).Label(title).Tooltip(tr("点击查看并更新")).FocusRing(false)
		bg := accent.Alpha(0.11)
		if b.Hovered() {
			bg = accent.Alpha(0.17)
		}
		b.Background(bg).Children(func() {
			ui.Box(c).Size(18, 18).Shrink(0).Center().Children(func() {
				sf(c, "arrow.down.circle.fill", svgRefresh, 15).Color(accent)
			})
			ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
				ui.Text(c, title).FontSize(12.5).FontWeight(600).TextColor(t.Text.Alpha(0.94)).SingleLine()
				ui.Text(c, tr("点击查看并更新")).FontSize(11).TextColor(t.TextMuted).SingleLine()
			})
		})
		if b.Clicked() {
			updater.CheckForUpdates()
		}
	})
}

// watchUpdates draws the settings again when a check finishes.
func (a *App) watchUpdates() {
	if a.updatesWatched {
		return
	}
	a.updatesWatched = true
	redraw := func() { a.runUI(func() {}) }
	updater.OnChange(redraw)
	checkMu.Lock()
	checkNotify = redraw
	checkMu.Unlock()
	// Relative times ("3 分钟前") move on while the page stays open.
	go func() {
		for range time.Tick(time.Minute) {
			a.runUI(func() {})
		}
	}()
}
