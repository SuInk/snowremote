package uiapp

import (
	"context"
	"fmt"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/host"
)

// MARK: - A phone asking this Mac to let it in (instead of a pairing code)

// pairAsk is a device's request on screen, answered on reply.
type pairAsk struct {
	req   host.PairingRequest
	reply chan bool
}

// approvePairing is the embedded host's PairingApprover: it shows the request and waits for 允许 or
// 拒绝 (or for the host to give up).
func (a *App) approvePairing(ctx context.Context, req host.PairingRequest) bool {
	ask := &pairAsk{req: req, reply: make(chan bool, 1)}
	a.runUI(func() {
		a.pairAsk = ask
		if a.win != nil {
			a.win.Show()
			a.win.Focus()
		}
	})
	select {
	case ok := <-ask.reply:
		return ok
	case <-ctx.Done():
		a.runUI(func() {
			if a.pairAsk == ask {
				a.pairAsk = nil
			}
		})
		return false
	}
}

func (a *App) answerPairing(ok bool) {
	if a.pairAsk == nil {
		return
	}
	a.pairAsk.reply <- ok
	a.pairAsk = nil
}

// renderPairAskDialog is 「iPhone 想连接这台 Mac」 with the digits both screens show.
func (a *App) renderPairAskDialog(c *ui.Context) {
	ask := a.pairAsk
	if ask == nil {
		return
	}
	t := c.Theme()
	open := true
	name := ask.req.DeviceName
	if name == "" {
		name = tr("一台设备")
	}
	macSheet(c, &open, 320, func() {
		ui.Column(c).FillWidth().Gap(10).Padding(4, 2, 0, 2).AlignItems(ui.Center).Children(func() {
			sf(c, "iphone.radiowaves.left.and.right", svgPhone, 30).Color(t.Accent)
			ui.Text(c, fmt.Sprintf(tr("%s 想连接这台 Mac"), name)).FontSize(15).Bold().TextAlign(ui.Center)
			ui.Text(c, tr("允许后，它可以看到并控制这台 Mac。先确认那台设备上显示的数字和这里一样。")).
				FontSize(12.5).LineHeight(1.45).TextColor(t.TextMuted).TextAlign(ui.Center)
			ui.Text(c, ask.req.Code).Font("monospace").FontSize(30).Bold().LetterSpacing(4)
		})
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			if macButton(c.Key("pair-ask-no"), tr("拒绝"), false).Grow(1).Clicked() {
				a.answerPairing(false)
			}
			if macButton(c.Key("pair-ask-ok"), tr("允许"), true).Grow(1).Clicked() {
				a.answerPairing(true)
			}
		})
	})
	if !open { // closed with Esc or a click outside
		a.answerPairing(false)
	}
}

// renderPairWaitDialog is this Mac waiting for the other computer's person to click 允许.
func (a *App) renderPairWaitDialog(c *ui.Context) {
	t := c.Theme()
	open := true
	macSheet(c, &open, 320, func() {
		ui.Column(c).FillWidth().Gap(10).Padding(4, 2, 0, 2).AlignItems(ui.Center).Children(func() {
			ui.Spinner(c).Size(22, 22)
			host := a.pinPromptHost
			if host == "" {
				host = tr("那台电脑")
			}
			ui.Text(c, fmt.Sprintf(tr("请在 %s 上点「允许」"), host)).FontSize(15).Bold().TextAlign(ui.Center)
			ui.Text(c, tr("那台电脑上会显示同样的数字，一样就说明连接没有被人从中间截获。")).
				FontSize(12.5).LineHeight(1.45).TextColor(t.TextMuted).TextAlign(ui.Center)
			ui.Text(c, a.pairWaitCode).Font("monospace").FontSize(30).Bold().LetterSpacing(4)
		})
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			if macButton(c.Key("pair-wait-cancel"), tr("取消"), false).Grow(1).Clicked() {
				open = false
			}
			if macButton(c.Key("pair-wait-code"), tr("改用配对码"), false).Grow(1).Clicked() {
				ep := a.desiredEndpoint
				a.pairWaitCode = ""
				a.disconnectRemote() // stop waiting for the other computer
				a.connecting, a.desiredEndpoint = false, ep
				a.needPINPrompt, a.pinPromptErr = true, ""
				return
			}
		})
	})
	if !open {
		a.pairWaitCode = ""
		a.disconnectRemote()
		a.connecting = false
	}
}
