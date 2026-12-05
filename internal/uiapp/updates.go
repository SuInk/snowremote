package uiapp

import (
	"fmt"
	"runtime"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/plugins/updater/native"
	"github.com/egoist/mygo/ui"
)

// updatesOn is whether the updater plugin is used: only the desktop apps
// update themselves, from the signed builds of the releases repository
// (updates in mygo.json).
var updatesOn atomic.Bool

// UseUpdater turns on updates for the desktop apps. Call it before the app
// runs.
func UseUpdater() {
	if runtime.GOOS == "ios" || runtime.GOOS == "android" {
		return
	}
	mygo.Use(native.Plugin)
	updatesOn.Store(true)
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

// renderMacGeneralPrefs is the top of the 通用 tab: the language and updates.
func (a *App) renderMacGeneralPrefs(c *ui.Context) {
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		sectionHeader(c, tr("语言"), "")
		groupedCard(c, func() {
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
		})
	})

	ui.Column(c).FillWidth().Gap(8).Children(func() {
		sectionHeader(c, tr("更新"), "")
		groupedCard(c, func() {
			if !updatesOn.Load() || !mygo.Updater.Enabled() {
				macSettingRow(c, fmt.Sprintf(tr("版本 %s"), shownVersion()), tr("开发版本不会自动更新"), nil)
				return
			}
			a.watchUpdates()
			sub := tr("从未检查")
			if v := updater.AvailableVersion(); v != "" {
				sub = fmt.Sprintf(tr("有新版本 %s"), v)
			} else if last := updater.LastCheck(); !last.IsZero() {
				sub = tr("已是最新版本") + " · " + fmt.Sprintf(tr("上次检查：%s"), formatRelativeTime(last.Unix()))
			}
			macSettingRow(c, fmt.Sprintf(tr("版本 %s"), shownVersion()), sub, func() {
				if macButton(c.Key("pref-update-check"), tr("检查更新…"), updater.AvailableVersion() != "").Clicked() {
					updater.CheckForUpdates()
				}
			})
			macRowDivider(c)
			macSettingRow(c, tr("自动检查更新"), tr("AnyRemote 会在后台检查更新，有新版本时提醒你。"), func() {
				on := updater.AutomaticChecks()
				if ui.Switch(c.Key("pref-update-auto"), &on).Label(tr("自动检查更新")).Changed() {
					updater.SetAutomaticChecks(on)
				}
			})
		})
	})
}

// watchUpdates draws the settings again when a check finishes.
func (a *App) watchUpdates() {
	if a.updatesWatched {
		return
	}
	a.updatesWatched = true
	updater.OnChange(func() { a.runUI(func() {}) })
	// Relative times ("3 分钟前") move on while the page stays open.
	go func() {
		for range time.Tick(time.Minute) {
			a.runUI(func() {})
		}
	}()
}
