package uiapp

import (
	"github.com/egoist/mygo/ui"
)

// CycleMobilePreview rotates between Portrait Phone (420×868) and Landscape Phone (868×420) on desktop.
func (a *App) CycleMobilePreview() {
	if a.win == nil {
		return
	}
	a.mobilePreviewMode = (a.mobilePreviewMode + 1) % 2
	if a.mobilePreviewMode == 1 {
		a.win.SetContentSize(868, 420)
	} else {
		a.win.SetContentSize(420, 868)
	}
}

func pillActionBtn(c *ui.Context, label string, active bool) bool {
	t := c.Theme()
	b := ui.ButtonBase(c).Height(29).Padding(0, 11.5).Radius(14.5).Shrink(0).Center()
	if active {
		b.Background(t.Accent.Alpha(0.16)).Border(1, t.Accent.Alpha(0.38))
	} else if b.Hovered() {
		b.Background(t.SurfaceHover)
	} else {
		b.Background(secondaryFill(t))
	}
	fg := t.Text
	if active {
		fg = t.Accent
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(12).Bold().TextColor(fg).SingleLine()
	})
	return b.Clicked()
}

// renderMobileTerminalBar provides Esc, Tab, Ctrl+C, Arrow keys, and a reliable line-input bar for mobile SSH/PTY.
func (a *App) renderMobileTerminalBar(c *ui.Context, bottomSafe float32) {
	t := c.Theme()
	if a.termConn == nil {
		return
	}
	kbdOpen := bottomSafe > 100
	ui.Divider(c)
	ui.Column(c).FillWidth().Padding(8, 10, 8, 10).Gap(8).Background(t.Surface).Shrink(0).Children(func() {
		ui.ScrollHorizontal(c).FillWidth().Gap(6).Children(func() {
			kbdLbl := tr("弹起键盘")
			if kbdOpen {
				kbdLbl = tr("收起键盘")
			}
			if pillActionBtn(c.Key("mtk-kbd"), kbdLbl, kbdOpen) {
				if kbdOpen {
					a.dismissKeyboard()
				} else {
					a.requestInputFocus("mterm")
				}
			}

			sendRaw := func(lbl string, seq []byte) {
				if pillActionBtn(c.Key("mtk-"+lbl), lbl, false) && a.termConn != nil {
					_, _ = a.termConn.Write(seq)
				}
			}
			sendRaw("Esc", []byte{0x1b})
			sendRaw("Tab", []byte{'\t'})
			sendRaw("Ctrl+C", []byte{0x03})
			sendRaw("Ctrl+D", []byte{0x04})
			sendRaw("Ctrl+L", []byte{0x0c})
			sendRaw("↑", []byte{0x1b, '[', 'A'})
			sendRaw("↓", []byte{0x1b, '[', 'B'})
			sendRaw("←", []byte{0x1b, '[', 'D'})
			sendRaw("→", []byte{0x1b, '[', 'C'})
		})

		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			in := ui.TextInput(c.Key(a.inputKey("mterm-in")), &a.termDraft).
				Radius(18).
				Autocorrect(false).Capitalize(ui.CapitalizeNone).
				Placeholder(tr("输入终端命令或听写后执行…")).ReturnKey(ui.ReturnSend).Grow(1).
				OnTextKey(func(k ui.TextKey) bool {
					if k.Key == ui.KeyBackspace && k.Mods == 0 && k.Text() == "" && a.termConn != nil {
						_, _ = a.termConn.Write([]byte{0x7f})
						return true
					}
					return false
				})
			a.consumeInputFocus("mterm", in)
			execCmd := func() {
				if a.termConn == nil {
					return
				}
				// The Enter key is \r: a Unix terminal takes \n as well, but PowerShell only starts a new line.
				_, _ = a.termConn.Write([]byte(a.termDraft + "\r"))
				a.termDraft = ""
			}
			if in.Submitted() {
				execCmd()
			}
			runBtn := ui.ButtonBase(c.Key("mterm-run")).Height(34).Padding(0, 15).Radius(17).Shrink(0).Center().Background(t.Accent)
			if runBtn.Hovered() {
				runBtn.Background(t.AccentHover)
			}
			runBtn.Children(func() {
				ui.Text(c, tr("执行")).FontSize(12.5).Bold().TextColor(t.AccentText).SingleLine()
			})
			if runBtn.Clicked() {
				execCmd()
			}
		})
	})
}
