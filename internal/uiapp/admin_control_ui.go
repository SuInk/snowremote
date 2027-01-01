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
	state    platform.AdminState
	read     time.Time
	reading  bool
	busy     bool // Windows asks, or the service is being put in place
	turning  bool // busy to turn it on
	err      string
	reminder bool // an explicit control attempt needs help
	ask      bool // the question of the first time is open
}

// A reminder never grants access or starts UAC. Leave the active window alone.
// Clicking the Windows notification only opens the local confirmation dialog.
func (a *App) noteBlockedInput() {
	a.runUI(func() {
		if a.admin.busy {
			return
		}
		a.admin.reminder = true
		a.readAdmin(nil)
		if a.win == nil || a.win.IsFocused() {
			return
		}
		n := mygo.NewNotification(mygo.NotificationOptions{
			ID: "admin-input", Title: tr("Windows 阻止了远程操作"),
			Body: tr("点击查看权限设置。请只为信任的设备开启管理员窗口控制。"),
		})
		n.OnClick(func() {
			a.runUI(func() {
				a.bringForward()
				if !a.admin.busy {
					a.admin.reminder = true
					a.readAdmin(nil)
				}
			})
		})
		go func() { _ = n.Show() }()
	})
}

// AskAdminControl asks whether to turn it on, once for each computer.
func (a *App) AskAdminControl() {
	if !mygo.App.IsPackaged() || mygo.IsDev() {
		return
	}
	a.readAdmin(a.offerAdminControl)
}

func (a *App) offerAdminControl() {
	a.admin.ask = (a.admin.state == platform.AdminOff && !a.settings.AdminAsked) ||
		(a.admin.state == platform.AdminUpdate && !a.settings.AdminRDPUpdateAsked)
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
			if a.admin.reminder {
				a.admin.ask = st != platform.AdminUnsupported && !a.admin.busy
				if !a.admin.ask {
					a.admin.reminder = false
				}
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
				a.pendingToast = tr("设置未成功，请重试。")
			}
		})
	}()
}

func (a *App) adminSubtitle() string {
	switch {
	case a.admin.busy:
		return tr("请在 Windows 弹出的安全提示中点击「是」…")
	case a.admin.err != "":
		return tr("设置未成功，请重试。") + " " + strconv.Quote(a.admin.err)
	case a.admin.state == platform.AdminUpdate:
		return tr("更新服务后，RDP 断开时可在 Windows 登录界面远程解锁。")
	case a.admin.state == platform.AdminBroken:
		return tr("授权未生效，请重新开启并确认授权。")
	}
	return tr("允许操作管理员窗口和锁屏。RDP 断开后可在 Windows 登录界面远程解锁。")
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
		if a.admin.state == platform.AdminUpdate && !a.admin.busy {
			if macButton(c.Key("gen-admin-update"), tr("更新服务"), false).Clicked() {
				a.turnAdmin(true)
			}
		}
		on := a.admin.state == platform.AdminOn || a.admin.state == platform.AdminUpdate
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
	a.admin.reminder = false
	if a.admin.state == platform.AdminUpdate && !a.settings.AdminRDPUpdateAsked {
		a.settings.AdminRDPUpdateAsked = true
		a.saveSettings()
	} else if !a.settings.AdminAsked {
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
	title, later, accept := tr("允许远程控制管理员窗口与锁屏？"), tr("不开启"), tr("开启")
	if a.admin.state == platform.AdminUpdate {
		title, later, accept = tr("更新服务以便 RDP 断开后自动切回登录界面？"), tr("暂不更新"), tr("更新服务")
	}
	if a.admin.reminder {
		title, later = tr("Windows 阻止了远程操作"), tr("稍后")
		if a.admin.state == platform.AdminBroken || a.admin.state == platform.AdminOn {
			accept = tr("重新授权")
		}
	}
	macDialog(c, &open, title,
		tr("授权后，已连接设备可操作管理员权限程序、系统安全提示及锁屏界面；RDP 断开后还可在本地登录界面输入密码。解锁后，电脑旁的人员也可查看和操作桌面。"), func() {
			ui.Text(c, tr("请只为信任的设备开启此权限，并在本机确认 Windows 授权。")).
				FontSize(12.5).LineHeight(1.45).TextColor(c.Theme().TextMuted)
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Spacer(c)
				if macButton(c.Key("admin-later"), later, false).Clicked() {
					open = false
				}
				if macButton(c.Key("admin-on"), accept, true).Clicked() {
					open = false
					a.turnAdmin(true)
				}
			})
		})
	if !open {
		a.answerAdminAsk()
	}
}
