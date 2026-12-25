package uiapp

import (
	"errors"
	"log"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"anyremote/internal/platform"
)

// MARK: - 控制管理员窗口和锁屏 (Windows)
//
// platform.AdminControl: a service that reaches the windows Windows keeps from ordinary apps. The app
// asks about it once, the first time it opens; after that it is in 设置.

// Replaced in tests.
var (
	adminControl    = platform.AdminControl
	setAdminControl = platform.SetAdminControl
)

const adminEvery = 3 * time.Second // how old what the row shows may be

// adminUI is what the app knows of it, and what it is doing about it.
type adminUI struct {
	state   platform.AdminState
	read    time.Time
	reading bool
	busy    bool // Windows asks, or the service is being put in place
	turning bool // busy to turn it on
	err     string
	ask     bool // the question of the first time is open
}

// AskAdminControl asks whether to turn it on, once for each computer.
func (a *App) AskAdminControl() {
	if a.settings.AdminAsked || !mygo.App.IsPackaged() || mygo.IsDev() {
		return
	}
	a.readAdmin(func() { a.admin.ask = a.admin.state == platform.AdminOff })
}

// readAdmin asks the system for the state, which takes a moment, and then has then run.
func (a *App) readAdmin(then func()) {
	if a.admin.reading {
		return
	}
	a.admin.reading = true
	go func() {
		st := adminControl()
		a.runUI(func() {
			a.admin.reading, a.admin.state, a.admin.read = false, st, time.Now()
			if then != nil {
				then()
			}
		})
	}()
}

// turnAdmin has Windows ask the person at this computer, and then turns it on or off.
func (a *App) turnAdmin(on bool) {
	if a.admin.busy {
		return
	}
	a.admin.busy, a.admin.turning, a.admin.err = true, on, ""
	go func() {
		err := setAdminControl(on)
		st := adminControl()
		a.runUI(func() {
			a.admin.busy, a.admin.state, a.admin.read = false, st, time.Now()
			if err != nil && !errors.Is(err, platform.ErrAdminDeclined) {
				log.Printf("admin control: %v", err)
				a.admin.err = err.Error()
			}
		})
	}()
}

func (a *App) adminSubtitle() string {
	switch {
	case a.admin.busy:
		return tr("在 Windows 弹出的窗口里点「是」…")
	case a.admin.err != "":
		return tr("没有设置成功，再试一次。") + " " + strconv.Quote(a.admin.err)
	case a.admin.state == platform.AdminBroken:
		return tr("没有生效。再打开一次，重新授权。")
	}
	return tr("连上的设备也能操作以管理员身份运行的程序、Windows 的确认框和锁屏")
}

// adminRowShows is whether there is such a thing here; asked while 设置 is open, it also keeps the
// state fresh.
func (a *App) adminRowShows() bool {
	if time.Since(a.admin.read) > adminEvery && !a.admin.busy {
		a.readAdmin(nil)
	}
	return a.admin.state != platform.AdminUnsupported
}

func (a *App) adminRow(c *ui.Context) {
	title := tr("控制管理员窗口和锁屏")
	macSettingRow(c, title, a.adminSubtitle(), func() {
		on := a.admin.state == platform.AdminOn
		if a.admin.busy {
			on = a.admin.turning
		}
		if macSwitch(c.Key("gen-admin"), &on).Label(title).Changed() {
			a.answerAdminAsk()
			a.turnAdmin(on)
		}
	})
}

// answerAdminAsk closes the question for good, however it was answered.
func (a *App) answerAdminAsk() {
	a.admin.ask = false
	if !a.settings.AdminAsked {
		a.settings.AdminAsked = true
		a.saveSettings()
	}
}

// adminAskShows waits for the other sheets: this one can.
func (a *App) adminAskShows() bool {
	return a.admin.ask && !a.announceOpen && !a.signInOpen && !a.addOpen && a.askingCode == "" && a.lanAsk == nil && !a.tn.askOpen
}

func (a *App) renderAdminAsk(c *ui.Context) {
	open := true
	macDialog(c, &open, tr("要让远程也能操作管理员窗口吗？"),
		tr("有些程序以管理员身份运行，Windows 平时不让 AnyRemote 操作它们。打开后，连上这台电脑的设备也能操作这些程序、Windows 的确认框和锁屏。"), func() {
			ui.Text(c, tr("点「开启」后，Windows 会问一次，点「是」就好。以后可以在设置里关掉。")).
				FontSize(12.5).LineHeight(1.45).TextColor(c.Theme().TextMuted)
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Spacer(c)
				if macButton(c.Key("admin-later"), tr("不开启"), false).Clicked() {
					open = false
				}
				if macButton(c.Key("admin-on"), tr("开启"), true).Clicked() {
					open = false
					a.turnAdmin(true)
				}
			})
		})
	if !open {
		a.answerAdminAsk()
	}
}
