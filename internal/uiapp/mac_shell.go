package uiapp

import (
	"fmt"
	"runtime"
	"strings"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/auth"
	"anyremote/internal/protocol"
)

// thisMacLabel names this computer on the sidebar row that lets a phone in.
func thisMacLabel() string {
	if runtime.GOOS == "darwin" {
		return tr("让手机连到这台 Mac")
	}
	return tr("让手机连到这台电脑")
}

// macSegment is a small segmented control; it returns the index clicked, or -1.
func macSegment(c *ui.Context, key string, labels []string, sel int, w float32) int {
	t := c.Theme()
	clicked := -1
	ui.Row(c.Key(key)).Padding(2).Gap(2).Radius(8).Background(t.Text.Alpha(0.07)).Shrink(0).Children(func() {
		for i, l := range labels {
			on := i == sel
			b := ui.ButtonBase(c.Key(fmt.Sprintf("%s-%d", key, i))).Width(w).Height(24).Radius(6).Center().Label(l).Selected(on).FocusRing(false)
			if on {
				b.Background(t.Text.Alpha(0.14))
			} else if b.Hovered() {
				b.Background(t.Text.Alpha(0.05))
			}
			b.Children(func() {
				col := t.Text.Alpha(0.7)
				if on {
					col = t.Text
				}
				txt := ui.Text(c, l).FontSize(12.5).TextColor(col).SingleLine()
				if on {
					txt.FontWeight(600)
				}
			})
			if b.Clicked() {
				clicked = i
			}
		}
	})
	return clicked
}

// macSelect is a drop-down of labels, showing the one at sel; it returns the index chosen, or -1.
// A width of 0 fills the row.
// Choices of a setting are drop-downs; macSegment stays for switching views.
func macSelect(c *ui.Context, key string, labels []string, sel int, w float32) int {
	t := c.Theme()
	cur := sel
	s := ui.SelectBase(c.Key(key), &cur)
	trig := s.Trigger
	if w > 0 {
		trig.Width(w)
	} else {
		trig.FillWidth()
	}
	trig.Height(26).Padding(0, 8, 0, 10).Radius(7).Gap(6).AlignItems(ui.Center).
		Background(t.Text.Alpha(0.08)).FocusRing(false)
	if trig.Hovered() || s.Open() {
		trig.Background(t.Text.Alpha(0.12))
	}
	shown := ""
	if sel >= 0 && sel < len(labels) {
		shown = labels[sel]
	}
	trig.Label(shown).Children(func() {
		ui.Text(c, shown).FontSize(12.5).SingleLine().Grow(1).MinWidth(0)
		sf(c, "chevron.down", svgChevronDown, 9.5).Color(t.TextMuted)
	})
	s.Popup(func(panel ui.Element) {
		bg := ui.Hex("#2C2C2F")
		if !t.Dark {
			bg = ui.Hex("#FFFFFF")
		}
		panel.MinWidth(w).Padding(4).Radius(8).Background(bg).Border(1, t.Text.Alpha(0.12)).Shadow(0, 6, 18, 0, ui.RGBA(0, 0, 0, 0.28))
		for i, l := range labels {
			it := s.Item(i).FillWidth().Height(26).Padding(0, 10, 0, 6).Radius(5).Gap(6).AlignItems(ui.Center)
			hi := it.Highlighted()
			if hi {
				it.Background(macAccent(t))
			}
			it.Children(func() {
				ui.Box(c).Size(12, 12).Shrink(0).Center().Children(func() {
					if i == sel {
						col := t.Text
						if hi {
							col = ui.RGB(255, 255, 255)
						}
						sf(c, "checkmark", svgCheck, 10).Color(col)
					}
				})
				col := t.Text
				if hi {
					col = ui.RGB(255, 255, 255)
				}
				ui.Text(c, l).FontSize(12.5).TextColor(col).SingleLine()
			})
		}
	})
	if cur != sel {
		return cur
	}
	return -1
}

// macDialog is a sheet over the window: 440 wide, the window's own surface, a title and a note.
func macDialog(c *ui.Context, open *bool, title, note string, body func()) {
	macSheet(c, open, 440, func() {
		t := c.Theme()
		ui.Column(c).FillWidth().Gap(4).Children(func() {
			ui.Text(c, title).FontSize(15).FontWeight(600)
			if note != "" {
				ui.Text(c, note).FontSize(12.5).LineHeight(1.45).TextColor(t.TextMuted)
			}
		})
		body()
	})
}

// macSheet is macDialog's panel without a title: w wide, body inside.
func macSheet(c *ui.Context, open *bool, w float32, body func()) {
	t := c.Theme()
	ui.DialogBase(c, open, func(back, panel ui.Element) {
		back.Background(ui.RGBA(0, 0, 0, 0.42))
		bg := ui.Hex("#2A2A2D")
		if !t.Dark {
			bg = ui.Hex("#FFFFFF")
		}
		panel.Width(w).Padding(20, 20, 18, 20).Gap(14).Radius(14).Background(bg).
			Border(0.5, t.Text.Alpha(0.12)).Shadow(0, 24, 60, 0, ui.RGBA(0, 0, 0, 0.45))
		body()
	})
}

// renderMacDialogs shows 添加电脑, and the pairing code when a computer asks for one.
func (a *App) renderMacDialogs(c *ui.Context) {
	if a.pairAsk != nil {
		a.renderPairAskDialog(c)
		return
	}
	if a.pairWaitCode != "" {
		a.renderPairWaitDialog(c)
		return
	}
	if a.needPINPrompt {
		a.addOpen = false
		a.renderMacPairingDialog(c)
		return
	}
	if a.addOpen {
		a.renderMacAddDialog(c)
	}
	if a.sshForm.open {
		a.renderSSHDialog(c)
	}
	if a.signInOpen {
		a.renderMacSignInDialog(c)
	}
}

func (a *App) renderMacAddDialog(c *ui.Context) {
	t := c.Theme()
	macDialog(c, &a.addOpen, tr("添加电脑"), tr("选一台附近的电脑。那台电脑要开着 AnyRemote。"), func() {
		localEP := fmt.Sprintf("127.0.0.1:%d", protocol.DefaultPort)
		selfID := a.authStore.Identity().DeviceID
		n := 0
		ui.Column(c).FillWidth().Gap(2).Children(func() {
			for _, dh := range a.allDiscovered() {
				if dh.Endpoint == localEP || dh.Host.HostID == selfID || (a.localHost != nil && dh.Host.HostID == a.localHost.HostInfo().HostID) {
					continue
				}
				n++
				dh := dh
				via := tr("附近 · 局域网")
				switch dh.Source {
				case "tailscale":
					via = tr("附近 · Tailscale")
				case "uu":
					via = tr("经 UU 远程")
				}
				if f := a.failureAt(dh.Endpoint); f != "" {
					via = f
				}
				ui.Row(c.Key("add-"+dh.Endpoint)).FillWidth().MinHeight(46).Padding(4, 8).Gap(12).Radius(8).AlignItems(ui.Center).Children(func() {
					sf(c, "laptopcomputer", svgLaptop, 18).Color(t.Text.Alpha(0.85))
					ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
						ui.Text(c, dh.Host.Hostname).FontSize(13).SingleLine()
						ui.Text(c, via).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
					})
					if a.connecting && a.desiredEndpoint == dh.Endpoint {
						ui.Spinner(c).Size(14, 14)
					} else if macButton(c.Key("add-go-"+dh.Endpoint), tr("连接"), n == 1).Clicked() {
						a.addOpen = false
						a.selectedHostID = dh.Endpoint
						a.connectToEndpoint(dh.Endpoint, "")
						a.page = navWindows
					}
				})
			}
			ui.Row(c).Padding(6, 8).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Spinner(c).Size(12, 12)
				msg := tr("还在找…")
				if n == 0 {
					msg = tr("正在找附近的电脑…")
				}
				ui.Text(c, msg).FontSize(12).TextColor(t.TextMuted)
			})
		})
		ui.Box(c).FillWidth().Height(0.5).Background(t.Text.Alpha(0.12))
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			ui.Text(c, tr("不在列表里？输入它的地址")).FontSize(12.5).TextColor(t.TextMuted)
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				in := macField(c, ui.TextInput(c.Key("add-ep"), &a.endpointInput).
					Autocorrect(false).Capitalize(ui.CapitalizeNone).Font("monospace").
					Placeholder("192.168.1.20").Label(tr("电脑地址"))).Height(28).Grow(1).MinWidth(0)
				ep := strings.TrimSpace(a.endpointInput)
				if (macButton(c.Key("add-ep-go"), tr("连接"), false).Clicked() || in.Submitted()) && ep != "" {
					a.addOpen = false
					a.selectedHostID = ep
					a.pinInput = ""
					a.connectToEndpoint(ep, "")
					a.page = navWindows
				}
			})
			ui.Text(c, tr("地址在那台电脑的「")+thisMacLabel()+tr(" › 本机地址」里。")).FontSize(11.5).TextColor(t.TextMuted)
		})
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			sf(c, "terminal", svgTerminal, 13).Color(t.TextMuted)
			ui.Text(c, tr("没装 AnyRemote 的服务器？")).FontSize(12.5).TextColor(t.TextMuted).Margin(0, 0, 0, 6)
			if macLink(c, "add-ssh", tr("用 SSH 连接…")) {
				a.editSSH("")
			}
		})
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			if !a.signedIn() && macLink(c, "add-signin", tr("登录账号，以后不用配对")) {
				a.openSignIn()
			}
			ui.Spacer(c)
			if macButton(c.Key("add-cancel"), tr("取消"), false).Clicked() {
				a.addOpen = false
			}
		})
	})
}

func (a *App) renderMacPairingDialog(c *ui.Context) {
	t := c.Theme()
	target := a.pinPromptHost
	if target == "" {
		target = tr("那台电脑")
	}
	open := true
	macDialog(c, &open, tr("第一次连接「")+target+"」", tr("在那台电脑上打开 AnyRemote › ")+thisMacLabel()+tr("，输入它显示的 8 位配对码。"), func() {
		in := ui.TextInput(c.Key("pair-code"), &a.pinInput).
			Placeholder("XXXX-XXXX").Capitalize(ui.CapitalizeCharacters).Autocorrect(false).
			Font("monospace").FontSize(22).MaxLength(16).Label(tr("配对码")).
			Height(48).Radius(10).Padding(0, 14).FillWidth().
			Background(t.Text.Alpha(0.06)).Border(1, t.Text.Alpha(0.16))
		in.Focus()
		if a.pinPromptErr != "" {
			ui.Text(c, a.pinPromptErr).FontSize(12.5).TextColor(t.Danger)
		}
		ui.Text(c, tr("不分大小写，可以直接粘贴。配对一次，以后连它不用再输。")).FontSize(11.5).TextColor(t.TextMuted)
		ui.Row(c).FillWidth().Gap(8).Children(func() {
			ui.Spacer(c)
			if macButton(c.Key("pair-back"), tr("返回"), false).Clicked() {
				a.needPINPrompt, a.pinPromptErr, a.pinInput = false, "", ""
				a.addOpen = true
			}
			ep := a.desiredEndpoint
			if ep == "" {
				ep = strings.TrimSpace(a.endpointInput)
			}
			go_ := macButton(c.Key("pair-go"), tr("连接"), true).Clicked() || in.Submitted()
			if go_ && ep != "" && strings.TrimSpace(a.pinInput) != "" {
				a.needPINPrompt = false
				a.selectedHostID = ep
				a.connectToEndpoint(ep, auth.NormalizePairingCode(a.pinInput))
				a.page = navWindows
			}
		})
	})
	if !open { // Escape or a click outside
		a.needPINPrompt, a.pinPromptErr, a.pinInput = false, "", ""
	}
}
