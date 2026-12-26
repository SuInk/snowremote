package uiapp

import (
	"context"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/host"
)

// MARK: - A device on the local network asks to connect
//
// With 允许局域网设备请求连接 on, a device on none of this computer's accounts may ask to control it from
// the same network. The window comes forward with the question and the six digits the device shows too.

// lanAsk is the question on screen.
type lanAsk struct {
	name, code string
	answer     chan bool // buffered: the first answer counts
	open       bool
	account    bool // on this computer's Tailscale account
	onAccount  bool // on this computer's AnyRemote account
}

func (q *lanAsk) say(ok bool) {
	select {
	case q.answer <- ok:
	default:
	}
}

// askLANDevice asks the person here whether to let a device in (host.PairingApprover, called by the host).
func (a *App) askLANDevice(ctx context.Context, req host.PairingRequest) bool {
	q := &lanAsk{name: askerName(req.DeviceName), code: req.Code, answer: make(chan bool, 1), open: true, account: req.SameAccount, onAccount: req.OnAccount}
	a.runUI(func() {
		a.lanAsk = q
		a.bringForward()
	})
	defer a.runUI(func() {
		if a.lanAsk == q {
			a.lanAsk = nil
		}
	})
	select {
	case ok := <-q.answer:
		return ok
	case <-ctx.Done(): // nobody answered, or the phone stopped waiting
		return false
	}
}

// askerName is the name a device gives itself, on one short line: a stranger wrote it.
func askerName(n string) string {
	n = strings.Join(strings.Fields(n), " ")
	if n == "" {
		return tr("未命名设备")
	}
	if r := []rune(n); len(r) > 32 {
		return string(r[:32]) + "…"
	}
	return n
}

func (a *App) renderLANAskSheet(c *ui.Context) {
	q := a.lanAsk
	if !q.open { // closed with Esc or a click beside it
		q.say(false)
		a.lanAsk = nil
		return
	}
	t := c.Theme()
	note := tr("它在同一个局域网里，但不在你的账号上。允许后，它能看到并操作这台电脑，以后不再询问。")
	switch {
	case q.onAccount:
		note = tr("它登录了你的 AnyRemote 账号，但还没在这台电脑上允许过。允许后，它能看到并操作这台电脑，以后不再询问。不是你的设备就点不允许，并到账号里把它移除。")
	case q.account:
		note = tr("它登录了和你一样的 Tailscale 账号，但不在你的 AnyRemote 账号里，也没在这台电脑上允许过。允许后，它能看到并操作这台电脑，以后不再询问。")
	}
	macDialog(c, &q.open, fmt.Sprintf(tr("允许“%s”控制这台电脑吗？"), q.name),
		note, func() {
			ui.Column(c).FillWidth().Gap(6).Padding(6, 0).AlignItems(ui.Center).Children(func() {
				ui.Text(c, q.code).FontSize(34).FontWeight(600)
				ui.Text(c, tr("先核对：对方设备上显示的也是这六个数字")).FontSize(12.5).TextColor(t.TextMuted)
			})
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Spacer(c)
				if macButton(c.Key("lanask-no"), tr("不允许"), false).Clicked() {
					q.say(false)
					a.lanAsk = nil
				}
				if macButton(c.Key("lanask-yes"), tr("允许"), true).Clicked() {
					q.say(true)
					a.lanAsk = nil
				}
			})
		})
}

// renderAskingSheet is the other side of it: this computer is the one asking, and shows the digits
// while the other computer's person decides.
func (a *App) renderAskingSheet(c *ui.Context) {
	t := c.Theme()
	open := true
	macDialog(c, &open, tr("等那台电脑点「允许」"),
		tr("第一次连接，要有人在那台电脑上点允许，才能看到并控制它。"), func() {
			ui.Column(c).FillWidth().Gap(6).Padding(6, 0).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.askingCode).FontSize(34).FontWeight(600)
				ui.Text(c, tr("那台电脑上显示的也应该是这六个数字")).FontSize(12.5).TextColor(t.TextMuted)
			})
			if !a.signedIn() {
				ui.Text(c, tr("登录 AnyRemote 账号就不用配对码，第一次仍要在那台电脑上点「允许」。")).FontSize(12.5).LineHeight(1.45).TextColor(t.TextMuted)
			}
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Spacer(c)
				if macButton(c.Key("asking-cancel"), tr("取消"), false).Clicked() {
					open = false
				}
				if !a.signedIn() && macButton(c.Key("asking-signin"), tr("登录"), true).Clicked() {
					a.openSignIn()
				}
			})
		})
	if !open { // canceled, closed with Esc or a click beside it
		a.disconnectRemote()
		a.page = navDevices
	}
}
