package uiapp

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/clientconn"
	"anyremote/internal/host"
	"anyremote/internal/protocol"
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
}

func (q *lanAsk) say(ok bool) {
	select {
	case q.answer <- ok:
	default:
	}
}

// askLANDevice asks the person here whether to let a device in (host.PairingApprover, called by the host).
func (a *App) askLANDevice(ctx context.Context, req host.PairingRequest) bool {
	q := &lanAsk{name: askerName(req.DeviceName), code: req.Code, answer: make(chan bool, 1), open: true, account: req.SameAccount}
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
	note := tr("允许后，该设备可查看并控制这台电脑。")
	if q.account {
		note = tr("该设备已登录同一 Tailscale 账号。允许后，可查看并控制这台电脑。")
	}
	macDialog(c, &q.open, fmt.Sprintf(tr("允许“%s”控制这台电脑吗？"), q.name),
		note, func() {
			ui.Column(c).FillWidth().Gap(6).Padding(6, 0).AlignItems(ui.Center).Children(func() {
				ui.Text(c, q.code).FontSize(34).FontWeight(600)
				ui.Text(c, tr("请先确认对方设备上显示的六位数字与此一致")).FontSize(12.5).TextColor(t.TextMuted)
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
	open := true
	macDialog(c, &open, tr("等待远端电脑确认连接"),
		tr("请求已发送。请核对两端数字，无需输入。"), func() {
			ui.Column(c).FillWidth().Gap(6).Padding(6, 0).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.askingCode).FontSize(34).FontWeight(600)
			})
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Spacer(c)
				if macButton(c.Key("asking-cancel"), tr("取消"), false).Clicked() {
					open = false
				}

			})
		})
	if !open { // canceled, closed with Esc or a click beside it
		a.disconnectRemote()
		a.page = navDevices
	}
}

const approvalGuidance = "请登录同一账号，或在同一局域网内请求电脑允许连接"

// approvalFailure maps typed authentication and pairing denial errors to localized UI text.
func approvalFailure(err error) string {
	if errors.Is(err, clientconn.ErrHandshakeSealed) {
		return tr("连接安全校验未通过，请确认两端已更新到最新版本后重试")
	}
	if errors.Is(err, clientconn.ErrPINRequired) {
		return tr(approvalGuidance)
	}
	var authErr *clientconn.ErrAuthFailed
	if errors.As(err, &authErr) {
		if authErr.Code == protocol.DenyReasonApprovalRequired || authErr.Message == "" {
			return tr(approvalGuidance)
		}
		return tr(authErr.Message)
	}
	var denied *clientconn.ErrPairingDenied
	if errors.As(err, &denied) {
		switch denied.Code {
		case protocol.DenyReasonVerifyFailed:
			return tr("连接安全校验未通过，请确认两端已更新到最新版本后重试")
		case protocol.DenyReasonApprovalRequired:
			if denied.Reason != "" {
				return tr(denied.Reason)
			}
			return tr(approvalGuidance)
		}
		if denied.Reason == "" {
			return tr(approvalGuidance)
		}
		return tr(denied.Reason)
	}
	return ""
}
