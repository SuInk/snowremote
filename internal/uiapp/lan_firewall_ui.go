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

// MARK: - Windows 防火墙挡住局域网
//
// platform.LANAccess: with Windows Firewall in the way, devices on the same network can't connect and
// nobody is asked about a new one. The app offers the rule once; after that it is in 设置 while needed.

// Replaced in tests.
var (
	lanAccess = platform.LANAccess
	allowLAN  = platform.AllowLAN
)

type lanUI struct {
	state   platform.LANState
	read    time.Time
	reading bool
	busy    bool // Windows asks, or the rule is being added
	err     string
	ask     bool // the question of the first time is open, or waits for another
}

// AskLANAccess offers to let the local network through, once for each computer.
func (a *App) AskLANAccess() {
	if a.settings.LANFirewallAsked || a.settings.LANAskOff || a.settings.HostOff || !mygo.App.IsPackaged() || mygo.IsDev() {
		return
	}
	a.lan.ask = true
	a.readLAN()
}

// readLAN asks the system, which takes a moment. While the question is open it goes on: it may be
// answered in Windows' own window, or by turning on 控制管理员窗口.
func (a *App) readLAN() {
	if a.lan.reading {
		return
	}
	a.lan.reading = true
	go func() {
		st := lanAccess()
		a.runUI(func() {
			a.lan.reading, a.lan.state, a.lan.read = false, st, time.Now()
			if st == platform.LANOpen {
				a.lan.ask = false
			}
			if a.lan.ask {
				time.AfterFunc(adminEvery, func() { a.runUI(a.readLAN) })
			}
		})
	}()
}

// openLAN has Windows ask the person at this computer, and then adds the rule.
func (a *App) openLAN() {
	if a.lan.busy {
		return
	}
	a.lan.busy, a.lan.err = true, ""
	go func() {
		err := allowLAN()
		st := lanAccess()
		a.runUI(func() {
			a.lan.busy, a.lan.state, a.lan.read = false, st, time.Now()
			if err != nil && !errors.Is(err, platform.ErrAdminDeclined) {
				log.Printf("firewall: %v", err)
				a.lan.err = err.Error()
			}
		})
	}()
}

// lanRowShows is whether the firewall is in the way of what lanAskRow allows; asked while 设置 is open,
// it also keeps the state fresh.
func (a *App) lanRowShows() bool {
	if time.Since(a.lan.read) > adminEvery && !a.lan.busy {
		a.readLAN()
	}
	return a.lan.state != platform.LANOpen && !a.settings.LANAskOff
}

func (a *App) lanFirewallRow(c *ui.Context) {
	sub := tr("同一网络里的设备连不上这台电脑")
	switch {
	case a.lan.busy:
		sub = tr("在 Windows 弹出的窗口里点「是」…")
	case a.lan.err != "":
		sub = tr("没有设置成功，再试一次。") + " " + strconv.Quote(a.lan.err)
	}
	macSettingRow(c, tr("被 Windows 防火墙挡住了"), sub, func() {
		if macButton(c.Key("gen-lan-open"), tr("放行"), true).Clicked() {
			a.answerLANFirewall()
			a.openLAN()
		}
	})
}

func (a *App) answerLANFirewall() {
	a.lan.ask = false
	if !a.settings.LANFirewallAsked {
		a.settings.LANFirewallAsked = true
		a.saveSettings()
	}
}

// lanFirewallAskShows waits for the other sheets, and for 控制管理员窗口's question, which settles this
// one too when it is answered with yes.
func (a *App) lanFirewallAskShows() bool {
	return a.lan.ask && a.lan.state != platform.LANOpen && !a.admin.ask && !a.admin.busy && !a.admin.reading &&
		!a.announceOpen && !a.signInOpen && !a.pairDialogOpen && !a.addOpen && a.askingCode == "" && a.lanAsk == nil && !a.tn.askOpen
}

func (a *App) renderLANFirewallAsk(c *ui.Context) {
	open := true
	macDialog(c, &open, tr("让同一网络里的设备能连上这台电脑？"),
		tr("Windows 防火墙现在挡着它们。"), func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Spacer(c)
				if macButton(c.Key("lan-later"), tr("不放行"), false).Clicked() {
					open = false
				}
				if macButton(c.Key("lan-open"), tr("放行"), true).Clicked() {
					open = false
					a.openLAN()
				}
			})
		})
	if !open {
		a.answerLANFirewall()
	}
}
