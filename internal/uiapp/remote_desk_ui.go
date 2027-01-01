package uiapp

import (
	"context"
	"errors"
	"fmt"
	"image"
	"math"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/protocol"
	"anyremote/internal/remotedesk"
	"anyremote/internal/sshconn"
)

// MARK: - VNC and RDP desktops
//
// Servers in the SSH list of kind "vnc" or "rdp" open their whole screen in place of a terminal, as
// the phones show them: the picture fills the page and takes the mouse and keys. They share the
// list, the dialog and the remembered passwords with the SSH servers (ssh_ui.go), and stay open
// while the user looks at other pages.

type deskAction struct {
	event    protocol.InputEvent
	password string
	submit   bool
}

// remoteDesk is a server's open desktop.
type remoteDesk struct {
	phase string // "connecting", "password", "failed", "open", "closed"
	msg   string
	sess  remotedesk.Session
	bmp   *ui.Bitmap
	shown *image.RGBA // the pixels bmp has, left alone until the next picture
	input chan deskAction

	zoom            float32
	panX, panY      float32
	asking, sending bool
	password        string

	button     int // held down on the picture: 1 + the button, 0 for none
	rx, ry     float64
	wheelX     float64 // scrolling not yet a whole notch
	wheelY     float64
	compose    string
	focus      bool
	dialedW, h int
}

const (
	deskFrameEvery = 33 * time.Millisecond // at most 30 pictures a second
	deskNotch      = 30.0                  // DIPs of scrolling to a wheel notch
)

func isDeskHost(h sshconn.Host) bool { return h.Proto() != sshconn.KindSSH }

// serverKind names how a server is reached: SSH, VNC or RDP.
func serverKind(h sshconn.Host) string {
	switch h.Proto() {
	case sshconn.KindVNC:
		return "VNC"
	case sshconn.KindRDP:
		return "RDP"
	}
	return "SSH"
}

// deskSize is the desktop an RDP server is asked for: the room there is, within what it takes.
func deskSize(w, h float32) (int, int) {
	fit := func(v float32, lo, hi int) int { return min(max(int(v), lo), hi) &^ 3 }
	return fit(w, 1024, 1920), fit(h, 700, 1200)
}

// dialDesk connects to a VNC or RDP server; the password "" is the one remembered.
func (a *App) dialDesk(h sshconn.Host, password string, remember bool, w, ht int) {
	st := a.sshStore()
	if st == nil {
		return
	}
	a.closeDesk(h.ID)
	if a.desks == nil {
		a.desks = map[string]*remoteDesk{}
	}
	d := &remoteDesk{phase: "connecting", focus: true, dialedW: w, h: ht}
	a.desks[h.ID] = d
	typed := password != ""
	if !typed {
		password, _ = st.Password(h.ID)
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		s, err := remotedesk.Dial(ctx, h, password, remotedesk.Options{Width: w, Height: ht, Name: hostDisplayName()})
		if err == nil && remember && password != "" {
			_ = st.SetPassword(h.ID, password)
		}
		a.runUI(func() {
			if a.desks[h.ID] != d {
				if s != nil {
					_ = s.Close()
				}
				return
			}
			if err != nil {
				switch {
				case errors.Is(err, remotedesk.ErrNeedPassword):
					d.phase = "password"
				case errors.Is(err, remotedesk.ErrAuth):
					d.phase, d.msg = "password", tr("用户名或密码错误，请重试。")
				case errors.Is(err, remotedesk.ErrNoSecurity):
					d.phase, d.msg = "failed", tr("暂不支持该服务器所要求的认证方式。")
				case errors.Is(err, remotedesk.ErrOldSecurity):
					d.phase, d.msg = "failed", tr("该 Windows 主机仅支持旧版 RDP 加密，请在其远程桌面设置中启用「要求使用网络级别身份验证」。")
				default:
					d.phase, d.msg = "failed", fmt.Sprintf(tr("无法连接 %s：%s"), h.Target(), err.Error())
				}
				return
			}
			d.phase, d.sess, d.input = "open", s, make(chan deskAction, 512)
			go func(in chan deskAction) { // off the UI thread: a slow network must not hold it
				for action := range in {
					if action.password == "" {
						s.Input(action.event)
						continue
					}
					ok := remotedesk.TypePassword(s, action.password, action.submit)
					a.runUI(func() {
						if a.desks[h.ID] == d && d.phase == "open" {
							d.sending = false
							if !ok {
								a.pendingToast = tr("密码发送失败")
							}
						}
					})
				}
			}(d.input)
			a.showDesk(h.ID, d)
		})
	}()
}

// showDesk shows the desktop's pictures as its screen changes, until it closes.
func (a *App) showDesk(id string, d *remoteDesk) {
	s := d.sess
	kick, done := make(chan struct{}, 1), make(chan struct{})
	go func() {
		var spare *image.RGBA
		for {
			select {
			case <-done:
				return
			case <-kick:
			}
			img := spare
			spare = nil
			s.Snapshot(func(fb *image.RGBA) {
				if img == nil || img.Rect != fb.Rect {
					img = image.NewRGBA(fb.Rect)
				}
				copy(img.Pix, fb.Pix)
			})
			if img.Rect.Dx() > 0 && img.Rect.Dy() > 0 {
				was := make(chan *image.RGBA, 1)
				a.runUI(func() {
					if a.desks[id] == d {
						if d.bmp == nil {
							d.bmp = ui.NewBitmap(img)
						} else {
							d.bmp.Update(img)
						}
						d.shown, img = img, d.shown
					}
					was <- img
				})
				select { // the pixels shown before are free for the next picture
				case spare = <-was:
				case <-done:
					return
				case <-time.After(time.Second): // the window is away: a new buffer next time
				}
			}
			time.Sleep(deskFrameEvery)
		}
	}()
	go func() {
		err := s.Run(func() {
			select {
			case kick <- struct{}{}:
			default:
			}
		})
		close(done)
		_ = s.Close()
		a.runUI(func() {
			if a.desks[id] == d && d.phase == "open" {
				d.phase = "closed"
				if err != nil {
					d.msg = err.Error()
				}
				d.endInput()
			}
		})
	}()
}

func (d *remoteDesk) endInput() {
	if d.input != nil {
		close(d.input)
		d.input = nil
	}
	d.button, d.compose = 0, ""
	d.asking, d.sending, d.password = false, false, ""
	d.zoom, d.panX, d.panY = 0, 0, 0
	d.wheelX, d.wheelY = 0, 0
}

// send hands ev to the server; when it can't keep up, moves are dropped but nothing else is.
func (d *remoteDesk) send(ev protocol.InputEvent) {
	if d.input == nil || d.sending || d.asking {
		return
	}
	if (ev.Kind == protocol.InputMouseMove || ev.Kind == protocol.InputMouseDrag) && len(d.input) > 8 {
		return
	}
	select {
	case d.input <- deskAction{event: ev}:
	default:
	}
}

func (a *App) closeDesk(id string) {
	d := a.desks[id]
	if d == nil {
		return
	}
	delete(a.desks, id)
	d.endInput()
	if d.sess != nil {
		go d.sess.Close()
	}
}

func (a *App) closeAllDesks() {
	for id := range a.desks {
		a.closeDesk(id)
	}
}

// renderRemoteDesk is the server's desktop, or what stands before it: connecting, a password, or
// what went wrong.
func (a *App) renderRemoteDesk(c *ui.Context, h sshconn.Host) {
	t := c.Theme()
	d := a.desks[h.ID]
	dial := func(password string, remember bool) {
		w, ht := c.Size()
		if !a.sideHidden && a.desktop {
			w -= a.sideWidth(w)
		}
		dw, dh := deskSize(w, ht-desktopBarH)
		a.dialDesk(h, password, remember, dw, dh)
	}
	if d == nil {
		dial("", false)
		d = a.desks[h.ID]
	}
	if d.phase == "open" && d.asking {
		serverCard(c, h, func(title, note func(string), buttons func(func())) {
			title(tr("输入锁屏密码"))
			note(tr("请先确认远端密码框已选中。密码仅发送一次，不会保存。"))
			field := macField(c, ui.TextInput(c.Key("desk-unlock-"+h.ID), &d.password).Password().
				Autocorrect(false).Capitalize(ui.CapitalizeNone).Placeholder(tr("密码")).Label(tr("密码"))).Height(30).FillWidth()
			field.AutoFocus()
			buttons(func() {
				cancel := macButton(c.Key("desk-cancel"), tr("取消"), false).Clicked()
				ui.Spacer(c)
				fill := macButton(c.Key("desk-fill"), tr("仅填入"), false).Clicked()
				submit := macButton(c.Key("desk-enter"), tr("填入并回车"), true).Clicked() || field.Submitted()
				if cancel {
					d.password, d.asking, d.focus = "", false, true
				} else if (fill || submit) && d.password != "" {
					select {
					case d.input <- deskAction{password: d.password, submit: submit}:
						d.password, d.asking, d.focus, d.sending = "", false, true, true
					default:
						a.pendingToast = tr("密码发送失败")
					}
				}
			})
		})
		return
	}
	if d.phase == "open" {
		a.renderDeskStage(c, h, d)
		return
	}
	serverCard(c, h, func(title, note func(string), buttons func(func())) {
		switch d.phase {
		case "connecting":
			ui.Row(c).Gap(10).AlignItems(ui.Center).Padding(6, 0).Children(func() {
				ui.Spinner(c).Size(16, 16)
				ui.Text(c, tr("正在连接…")).FontSize(13.5).TextColor(t.TextMuted)
			})
		case "password":
			a.renderServerPassword(c, h, d.msg, title, note, buttons, dial)
		default:
			title(map[bool]string{true: tr("连接已断开"), false: tr("连接失败")}[d.phase == "closed"])
			if d.msg != "" {
				ui.Text(c, d.msg).FontSize(12.5).LineHeight(1.45).TextColor(t.Danger).Selectable()
			}
			buttons(func() {
				again := tr("重试")
				if d.phase == "closed" {
					again = tr("重新连接")
				}
				if macButton(c.Key("desk-retry"), again, true).Clicked() {
					dial("", false)
				}
				if macButton(c.Key("desk-edit"), tr("编辑…"), false).Clicked() {
					a.editSSH(h.ID)
				}
			})
		}
	})
}

// Use the same bounds for display, hit testing and the input method caret.
func (d *remoteDesk) picture(w, h float32, fw, fh int) ui.Rect {
	if d.zoom <= 1 || fw <= 0 || fh <= 0 || w <= 0 || h <= 0 {
		return ui.Rect{W: w, H: h}
	}
	scale := d.zoom * min(w/float32(fw), h/float32(fh))
	pw, ph := float32(fw)*scale, float32(fh)*scale
	mx, my := max(0, (pw-w)/2), max(0, (ph-h)/2)
	d.panX, d.panY = min(mx, max(-mx, d.panX)), min(my, max(-my, d.panY))
	return ui.Rect{X: (w-pw)/2 + d.panX, Y: (h-ph)/2 + d.panY, W: pw, H: ph}
}

func (a *App) renderDeskStage(c *ui.Context, h sshconn.Host, d *remoteDesk) {
	stage := ui.Box(c.Key("desk-stage-" + h.ID)).Grow(1).Basis(0).FillWidth().Clip().Background(ui.Hex("#111113")).
		Focusable().FocusRing(false).Label(tr("远程桌面"))
	if d.focus {
		stage.Focus()
		d.focus = false
	}
	b := stage.Bounds()
	var pic ui.Rect
	if d.bmp != nil {
		fw, fh := d.bmp.Size()
		pic = d.picture(b.W, b.H, fw, fh)
		cx, cy := unmapContainedCoords(d.rx, d.ry, pic.W, pic.H, fw, fh)
		cx, cy = cx+pic.X, cy+pic.Y
		stage.TextCaret(ui.Rect{X: cx, Y: cy, W: 1, H: 18})
		stage.HandleInput(func(ev ui.InputEvent) bool { return a.deskInput(d, ev, b.W, b.H, fw, fh) })
	}
	stage.Children(func() {
		if d.bmp == nil {
			ui.Column(c).Fill().Center().Gap(10).Children(func() {
				ui.Spinner(c)
				ui.Text(c, tr("正在接收画面…")).FontSize(12.5).TextColor(ui.RGB(180, 180, 185))
			})
			return
		}
		if d.zoom > 1 {
			ui.Image(c, d.bmp).Absolute().Left(pic.X).Top(pic.Y).Size(pic.W, pic.H).Fit(ui.Contain)
		} else {
			ui.Image(c, d.bmp).Fit(ui.Contain).Fill()
		}
		if d.compose != "" {
			ui.Row(c).Absolute().Left(16).Bottom(16).Padding(6, 10).Radius(8).
				Background(ui.RGBA(18, 18, 20, 0.88)).Border(1, ui.RGBA(255, 255, 255, 0.16)).Children(func() {
				ui.Text(c, d.compose).FontSize(14).TextColor(ui.RGB(240, 240, 245)).SingleLine()
			})
		}
	})
}

// deskInput sends the picture's input to the server; it reports whether it took ev. w×h is the
// picture's box, fw×fh the screen drawn in it (contained).
func (a *App) deskInput(d *remoteDesk, ev ui.InputEvent, w, h float32, fw, fh int) bool {
	if d.sending || d.asking {
		return true
	}
	pic := d.picture(w, h, fw, fh)
	rx, ry, inside := mapContainedCoords(ev.X-pic.X, ev.Y-pic.Y, pic.W, pic.H, fw, fh)
	switch ev.Kind {
	case ui.InputPointerDown:
		d.focus = true
		if inside {
			d.rx, d.ry, d.button = rx, ry, ev.Button+1
			d.send(protocol.InputEvent{Kind: protocol.InputMouseDown, RX: rx, RY: ry, Button: ev.Button, Modifiers: modNames(ev.Mods, a.settings.SwapCtrlCmd)})
		}
		return true
	case ui.InputPointerMove:
		if d.button == 0 && !inside {
			return false
		}
		if rx == d.rx && ry == d.ry {
			return true
		}
		d.rx, d.ry = rx, ry
		kind := protocol.InputMouseMove
		if d.button > 0 {
			kind = protocol.InputMouseDrag
		}
		d.send(protocol.InputEvent{Kind: kind, RX: rx, RY: ry})
		return true
	case ui.InputPointerUp:
		if d.button == 0 {
			return false
		}
		d.rx, d.ry = rx, ry
		d.send(protocol.InputEvent{Kind: protocol.InputMouseUp, RX: rx, RY: ry, Button: d.button - 1})
		d.button = 0
		return true
	case ui.InputZoom:
		if !inside || d.button != 0 || ev.Scale <= 0 || ev.Scale == 1 {
			return false
		}
		old := max(1, d.zoom)
		d.zoom = min(2, max(1, old*ev.Scale))
		// Keep the point under the pointer stationary until the picture hits an edge.
		ratio := d.zoom / old
		d.panX = d.panX*ratio + (ev.X-w/2)*(1-ratio)
		d.panY = d.panY*ratio + (ev.Y-h/2)*(1-ratio)
		if d.zoom == 1 {
			d.panX, d.panY = 0, 0
		}
		d.picture(w, h, fw, fh)
		d.wheelX, d.wheelY = 0, 0
		return true
	case ui.InputScroll:
		if d.zoom > 1 {
			dx, dy := ev.DX, ev.DY
			if ev.Mods&ui.Shift != 0 && dx == 0 {
				dx, dy = dy, 0
			}
			d.panX -= dx
			d.panY -= dy
			d.picture(w, h, fw, fh)
			return true
		}
		if !inside {
			return false
		}
		// remoteScroll counts up as positive; the wheel here counts down.
		dx, dy := remoteScroll(ev.DX, ev.DY, a.settings.ScrollSpeed, a.settings.InvertScroll)
		nx, ny := wheelNotches(&d.wheelX, -dx), wheelNotches(&d.wheelY, -dy)
		if nx != 0 || ny != 0 {
			d.send(protocol.InputEvent{Kind: protocol.InputMouseScroll, RX: rx, RY: ry, DeltaX: nx, DeltaY: ny})
		}
		return true
	case ui.InputKeyDown:
		if localOS == "darwin" && (ev.Key == ui.KeyBack || ev.Key == ui.KeyForward) {
			d.send(pageShortcut(ev.Key, true))
			return true
		}
		mods := modNames(ev.Mods, a.settings.SwapCtrlCmd)
		if name, ok := specialKeyName(ev.Key); ok {
			d.send(protocol.InputEvent{Kind: protocol.InputKeyShortcut, Key: name, Modifiers: mods})
			return true
		}
		if ev.Mods&(ui.Super|ui.Ctrl) == 0 {
			return false // it types: the text comes as InputText
		}
		name, ok := charKeyName(ev.Key)
		if ok {
			d.send(protocol.InputEvent{Kind: protocol.InputKeyShortcut, Key: name, Modifiers: mods})
		}
		return ok
	case ui.InputText:
		d.compose = ""
		if ev.Text != "" {
			d.send(protocol.InputEvent{Kind: protocol.InputIMEText, Text: ev.Text})
		}
		return true
	case ui.InputCompose:
		d.compose = ev.Text
		return true
	case ui.InputCommand:
		key, mods, ok := commandShortcut(ev.Text)
		if ok {
			d.send(protocol.InputEvent{Kind: protocol.InputKeyShortcut, Key: key, Modifiers: mods})
		}
		return ok
	}
	return false
}

// wheelNotches adds a scroll of px to what is left over in rest, and takes the whole notches out.
func wheelNotches(rest *float64, px float64) float64 {
	*rest += px
	n := math.Trunc(*rest / deskNotch)
	*rest -= n * deskNotch
	return n
}

// buildDeskMenu is what an open desktop's ⋯ menu has besides the server's own items.
func (a *App) buildDeskMenu(m *ui.Menu, d *remoteDesk, readClipboard func() string) {
	m.Submenu(tr("定制工具栏"), a.customizeDeskTools)
	if !d.readyForTools() {
		m.Separator()
		return
	}
	m.Submenu(tr("屏幕"), d.screenMenu)
	if m.Item(tr("输入锁屏密码")).Chosen() {
		d.asking, d.compose = true, ""
	}
	d.shortcutsMenu(m)
	if m.Item(tr("键入本机剪贴板文本")).Chosen() {
		if text := readClipboard(); text != "" {
			d.send(protocol.InputEvent{Kind: protocol.InputIMEText, Text: text})
		} else {
			a.pendingToast = tr("本机剪贴板无文本内容")
		}
		d.focus = true
	}
	m.Separator()
}
