package uiapp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"

	"anyremote/internal/auth"
	"anyremote/internal/devname"
	"anyremote/internal/sshconn"
)

// MARK: - SSH servers
//
// Servers that don't run SnowRemote are reached over SSH, for a terminal, or over VNC and RDP, for
// their desktop (remote_desk_ui.go): they are listed with the computers, and a click opens them. This computer signs in with a key of its own, the user's
// keys in ~/.ssh and their ssh-agent, or a password asked for each time.

// sshTerm is a server's terminal, kept while the user looks at other pages.
type sshTerm struct {
	phase  string // "connecting", "password", "unknown", "changed", "failed", "open", "closed"
	msg    string
	fp     string // the fingerprint asked about, for "unknown" and "changed"
	pw     string // the password typed, kept in memory only until the fingerprint is answered
	sess   *sshconn.Link
	retry  int // which try to reconnect is under way while "open", 0 when connected
	widget *terminal.Terminal
	seq    int
	stats  *sshconn.Stats // the server's usage, every few seconds while open (ssh_stats_ui.go)
}

// sshForm is the 添加/编辑服务器 dialog's fields.
type sshForm struct {
	open                       bool
	id                         string // "" while adding
	kind                       int    // of serverKinds
	name, addr, port, user, pw string
	password                   bool
	err                        string
	hint                       string // about the ssh command pasted: which key it signs in with
}

// serverKinds are the dialog's choices of how a server is reached.
var serverKinds = []string{sshconn.KindSSH, sshconn.KindVNC, sshconn.KindRDP}

func (f *sshForm) proto() string { return serverKinds[f.kind] }

func (a *App) sshStore() *sshconn.Store {
	if a.sshSt != nil {
		return a.sshSt
	}
	dir := a.configDir
	if dir == "" {
		dir = auth.DefaultConfigDir()
	}
	st, err := sshconn.Open(filepath.Join(dir, "ssh"))
	if err != nil {
		return nil
	}
	a.sshSt = st
	return st
}

func (a *App) sshHosts() []sshconn.Host {
	if st := a.sshStore(); st != nil {
		return st.Hosts()
	}
	return nil
}

func (a *App) sshPublicKey() string {
	st := a.sshStore()
	if st == nil {
		return ""
	}
	line, _ := st.PublicKey("anyremote@" + devname.Get())
	return line
}

// openSSH shows the server's terminal, connecting when it has none.
func (a *App) openSSH(id string) {
	a.page, a.sshActive = navSSH, id
	if st := a.sshStore(); st != nil {
		if h, ok := st.Host(id); ok && isDeskHost(h) {
			if d := a.desks[id]; d != nil && (d.phase == "failed" || d.phase == "closed") {
				a.closeDesk(id) // the page dials again
			} else if d != nil {
				d.focus = true
			}
			return
		}
	}
	if t := a.sshTerms[id]; t != nil && (t.phase == "open" || t.phase == "connecting") {
		if t.sess != nil {
			t.sess.Wake() // the user is looking: a connection that died unnoticed is found now
		}
		return
	}
	a.dialSSH(id, "", "")
}

// dialSSH connects to the server, with a password or a fingerprint the user accepted.
func (a *App) dialSSH(id, password, trust string) {
	a.dialSSHRemember(id, password, trust, false)
}

// dialSSHRemember is dialSSH that keeps the password once it signs in, when remember.
func (a *App) dialSSHRemember(id, password, trust string, remember bool) {
	st := a.sshStore()
	if st == nil {
		return
	}
	h, ok := st.Host(id)
	if !ok {
		return
	}
	if a.sshTerms == nil {
		a.sshTerms = map[string]*sshTerm{}
	}
	old := a.sshTerms[id]
	seq := 1
	if old != nil {
		seq = old.seq + 1
		a.closeSSHTerm(old)
	}
	t := &sshTerm{phase: "connecting", seq: seq, pw: password}
	a.sshTerms[id] = t
	if _, saved := st.Password(h.ID); h.Auth == "password" && password == "" && !saved {
		t.phase, t.msg = "password", ""
		return
	}
	go func() {
		texts := sshconn.LinkTexts{Lost: tr("连接已断开，正在重新连接…"), Back: tr("已重新连接。当前为新建终端会话，此前运行的进程未保留。")}
		o := sshconn.Options{Password: password, Trust: trust, Remember: remember, Cols: 100, Rows: 30, UserKeys: true}
		s, err := st.DialLink(context.Background(), h, o, texts, func(ls sshconn.LinkState) {
			a.runUI(func() {
				if a.sshTerms[id] == t {
					a.sshLinkChanged(h, t, ls)
				}
			})
		})
		a.runUI(func() {
			if a.sshTerms[id] != t {
				if s != nil {
					_ = s.Close()
				}
				return
			}
			if err != nil {
				t.fail(h, err)
				return
			}
			w, werr := terminal.New(terminal.Options{Conn: s, DarkTheme: terminal.DarkTheme(), OptionAsAlt: true})
			if werr != nil {
				_ = s.Close()
				t.phase, t.msg = "failed", werr.Error()
				return
			}
			t.phase, t.sess, t.widget, t.pw = "open", s, w, ""
			a.pollSSHStats(id, t)
			select {
			case <-s.Done(): // ended before this
				t.phase = "closed"
			default:
			}
		})
	}()
}

// fail is what the page shows once the server couldn't be reached or didn't let this computer in.
func (t *sshTerm) fail(h sshconn.Host, err error) {
	var unknown *sshconn.UnknownHostError
	var changed *sshconn.HostKeyChangedError
	switch {
	case errors.Is(err, sshconn.ErrNeedPassword):
		t.phase = "password"
	case errors.Is(err, sshconn.ErrAuth) && h.Auth == "password":
		t.phase, t.msg = "password", tr("密码错误，请重试。")
	case errors.Is(err, sshconn.ErrAuth):
		t.phase, t.msg = "failed", tr("服务器拒绝了本机密钥。请将下方公钥添加到服务器的 ~/.ssh/authorized_keys，或改用密码登录。")
	case errors.As(err, &unknown):
		t.phase, t.fp = "unknown", unknown.Fingerprint
	case errors.As(err, &changed):
		t.phase, t.fp = "changed", changed.Now
	default:
		t.phase, t.msg = "failed", fmt.Sprintf(tr("无法连接 %s：%s"), h.Target(), err.Error())
	}
	if t.phase != "unknown" && t.phase != "changed" {
		t.pw = ""
	}
}

// sshLinkChanged follows an open terminal's connection: lost, back, or ended for good. One that
// didn't come back stays on screen with what it printed ("lost").
func (a *App) sshLinkChanged(h sshconn.Host, t *sshTerm, ls sshconn.LinkState) {
	switch ls.Phase {
	case sshconn.LinkReconnecting:
		t.retry, t.stats = ls.Attempt, nil
	case sshconn.LinkOpen:
		t.retry = 0
	case sshconn.LinkClosed:
		t.retry = 0
		if t.phase != "open" {
			return
		}
		if ls.Err == nil {
			t.phase = "closed"
			return
		}
		if t.fail(h, ls.Err); t.phase == "failed" && !errors.Is(ls.Err, sshconn.ErrAuth) {
			t.phase = "lost"
		}
	}
}

func (a *App) closeSSHTerm(t *sshTerm) {
	if t == nil {
		return
	}
	if t.widget != nil {
		_ = t.widget.Close()
		t.widget = nil
	}
	if t.sess != nil {
		_ = t.sess.Close()
		t.sess = nil
	}
}

// disconnectSSH ends the server's terminal.
func (a *App) disconnectSSH(id string) {
	if d := a.desks[id]; d != nil {
		a.closeDesk(id)
		a.desks[id] = &remoteDesk{phase: "closed"}
	}
	if t := a.sshTerms[id]; t != nil {
		a.closeSSHTerm(t)
		t.phase = "closed"
	}
}

func (a *App) sshOpen(id string) bool {
	if d := a.desks[id]; d != nil && d.phase == "open" {
		return true
	}
	t := a.sshTerms[id]
	return t != nil && t.phase == "open"
}

// editSSH opens the dialog for a server, or for a new one with id "".
func (a *App) editSSH(id string) {
	f := sshForm{open: true, port: "22", user: os.Getenv("USER")}
	if st := a.sshStore(); st != nil && id != "" {
		if h, ok := st.Host(id); ok {
			f = sshForm{open: true, id: id, name: h.Name, addr: h.Addr, user: h.User, password: h.Auth == "password", port: "22"}
			f.kind = max(slices.Index(serverKinds, h.Proto()), 0)
			f.port = strconv.Itoa(h.DefaultPort())
			if h.Port != 0 {
				f.port = strconv.Itoa(h.Port)
			}
		}
	}
	a.addOpen = false
	a.sshForm = f
}

func (a *App) removeSSH(id string) {
	a.disconnectSSH(id)
	delete(a.sshTerms, id)
	delete(a.desks, id)
	if st := a.sshStore(); st != nil {
		_ = st.Remove(id)
	}
	if a.page == navSSH && a.sshActive == id {
		a.page, a.sshActive = navDevices, ""
	}
}

// sshBadge is a server's tile: a terminal or a screen on dark gray.
func sshBadge(c *ui.Context, h sshconn.Host, size float32) {
	sym, ic := "terminal", svgTerminal
	if isDeskHost(h) {
		sym, ic = "display", svgDisplay
	}
	ui.Box(c).Size(size, size).Radius(size * 0.26).Shrink(0).Center().Background(ui.Hex("#3A3A3F")).Children(func() {
		sf(c, sym, ic, size*0.58).Color(ui.RGB(255, 255, 255))
	})
}

func (a *App) buildSSHMenu(m *ui.Menu, id string) {
	if a.sshOpen(id) {
		if m.Item(tr("断开连接")).Chosen() {
			a.disconnectSSH(id)
		}
		if term := a.sshTerms[id]; term != nil && term.phase == "open" && term.sess != nil {
			if m.Item(tr("自动添加本机公钥到服务器")).Chosen() {
				a.installSSHPublicKey(term.sess)
			}
		}
	} else if m.Item(tr("连接")).Chosen() {
		a.openSSH(id)
	}
	if m.Item(tr("编辑…")).Chosen() {
		a.editSSH(id)
	}
	if m.Item(tr("凭证…")).Chosen() {
		a.openSSHCreds()
	}
	m.Separator()
	if m.Item(tr("删除")).Chosen() {
		a.removeSSH(id)
	}
}

func (a *App) installSSHPublicKey(link *sshconn.Link) {
	pub := a.sshPublicKey()
	if pub == "" {
		a.pendingToast = tr("无法读取本机公钥")
		return
	}
	go func() {
		res, err := link.InstallPublicKey(pub)
		a.runUI(func() {
			switch {
			case err != nil:
				a.pendingToast = err.Error()
			case res.AlreadyExists:
				if res.Path != "" {
					a.pendingToast = fmt.Sprintf(tr("服务器已存在本机公钥（%s）"), res.Path)
				} else {
					a.pendingToast = tr("服务器已存在本机公钥")
				}
			case res.Path != "":
				a.pendingToast = fmt.Sprintf(tr("已自动添加公钥到 %s"), res.Path)
			default:
				a.pendingToast = tr("已自动添加本机公钥到服务器")
			}
		})
	}()
}

// renderSSHTopBar is the bar's left for a server: SSH and how it is, its name, user@host, its menu.
func (a *App) renderSSHTopBar(c *ui.Context) {
	t := c.Theme()
	h, ok := a.sshStore().Host(a.sshActive)
	if !ok {
		return
	}
	phase := ""
	if d := a.desks[h.ID]; d != nil {
		phase = d.phase
	} else if term := a.sshTerms[h.ID]; term != nil {
		phase = term.phase
	}
	switch phase {
	case "open":
		if term := a.sshTerms[h.ID]; term != nil && term.retry > 0 {
			statusPill(c, serverKind(h), t.Warning)
		} else {
			statusPill(c, serverKind(h), t.Success)
		}
	case "connecting":
		statusPill(c, serverKind(h), t.Warning)
	default:
		statusPill(c, serverKind(h), t.TextMuted)
	}
	ui.Text(c, h.DisplayLabel()).FontSize(15).FontWeight(600).SingleLine().Shrink(1).MinWidth(0)
	if d := a.desks[h.ID]; d != nil && d.phase == "open" && d.readyForTools() {
		a.renderDeskTools(c, d)
	}
	more := ui.ButtonBase(c.Key("top-ssh-more")).Shrink(0).Size(24, 26).Radius(6).Center().Label(tr("更多")).FocusRing(false)
	if more.Hovered() {
		more.Background(t.Text.Alpha(0.07))
	}
	more.Children(func() { sf(c, "ellipsis", svgMore, 14).Color(t.Text.Alpha(0.8)) })
	id := h.ID
	more.Menu(func(m *ui.Menu) {
		if d := a.desks[id]; d != nil && d.phase == "open" {
			a.buildDeskMenu(m, d, func() string { return c.Services().ReadClipboard() })
		}
		a.buildSSHMenu(m, id)
	})
}

// renderSSHPage is a server's terminal, or what stands before it: connecting, a password, the
// fingerprint to check, or what went wrong.
func (a *App) renderSSHPage(c *ui.Context) {
	t := c.Theme()
	st := a.sshStore()
	if st == nil {
		return
	}
	h, ok := st.Host(a.sshActive)
	if !ok {
		a.page = navDevices
		return
	}
	if isDeskHost(h) {
		a.renderRemoteDesk(c, h)
		return
	}
	term := a.sshTerms[h.ID]
	if term == nil {
		a.dialSSH(h.ID, "", "")
		term = a.sshTerms[h.ID]
	}
	if (term.phase == "open" || term.phase == "lost") && term.widget != nil {
		if term.phase == "lost" || term.retry > 0 {
			a.renderSSHLinkStrip(c, h, term)
		} else {
			renderSSHStatsStrip(c, term.stats)
		}
		ui.Box(c).Grow(1).Basis(0).FillWidth().Padding(4, 8, 4, 8).Children(func() {
			terminal.View(c.Key("ssh-view-"+h.ID), term.widget).Fill()
		})
		return
	}
	serverCard(c, h, func(title, note func(string), buttons func(func())) {
		switch term.phase {
		case "connecting":
			ui.Row(c).Gap(10).AlignItems(ui.Center).Padding(6, 0).Children(func() {
				ui.Spinner(c).Size(16, 16)
				ui.Text(c, tr("正在连接…")).FontSize(13.5).TextColor(t.TextMuted)
			})
		case "password":
			a.renderServerPassword(c, h, term.msg, title, note, buttons, func(pw string, remember bool) {
				a.dialSSHRemember(h.ID, pw, "", remember)
			})
		case "unknown":
			title(tr("首次连接此服务器"))
			note(tr("请核对服务器指纹。可在服务器上运行 ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub 查看，确认一致后再信任。"))
			fingerprintBox(c, term.fp)
			buttons(func() {
				ui.Spacer(c)
				if macButton(c.Key("ssh-fp-cancel"), tr("取消"), false).Clicked() {
					term.phase, term.msg, term.pw = "failed", tr("未信任该服务器，已取消连接。"), ""
				}
				if macButton(c.Key("ssh-fp-ok"), tr("信任并连接"), true).Clicked() {
					a.dialSSH(h.ID, term.pw, term.fp)
				}
			})
		case "changed":
			ui.Text(c, tr("服务器指纹已变更")).FontSize(15).FontWeight(600).TextColor(t.Danger)
			note(tr("该服务器当前返回的指纹与之前信任的记录不一致。若服务器未曾重装，可能存在中间人风险，请勿继续连接。"))
			fingerprintBox(c, term.fp)
			buttons(func() {
				ui.Spacer(c)
				if macButton(c.Key("ssh-ch-forget"), tr("移除旧指纹并重连"), false).Clicked() {
					_ = st.Forget(h)
					a.dialSSH(h.ID, term.pw, "")
				}
			})
		case "closed":
			title(tr("连接已断开"))
			buttons(func() {
				if macButton(c.Key("ssh-re"), tr("重新连接"), true).Clicked() {
					a.dialSSH(h.ID, "", "")
				}
			})
		default:
			title(tr("连接失败"))
			if term.msg != "" {
				ui.Text(c, term.msg).FontSize(12.5).LineHeight(1.45).TextColor(t.Danger).Selectable()
			}
			if h.Auth != "password" {
				a.renderSSHPublicKey(c)
			}
			buttons(func() {
				if macButton(c.Key("ssh-retry"), tr("重试"), true).Clicked() {
					a.dialSSH(h.ID, "", "")
				}
				if macButton(c.Key("ssh-edit"), tr("编辑…"), false).Clicked() {
					a.editSSH(h.ID)
				}
			})
		}
	})
}

// renderSSHLinkStrip stands where the usage does while the terminal has no connection.
func (a *App) renderSSHLinkStrip(c *ui.Context, h sshconn.Host, term *sshTerm) {
	t := c.Theme()
	link := func(key, text string) (clicked bool) {
		ui.Row(c).Shrink(0).Children(func() { clicked = macLink(c, key, text) }) // centered: a macLink alone sits at the top
		return clicked
	}
	ui.Row(c).FillWidth().Height(34).Shrink(0).Padding(0, 16).Gap(10).AlignItems(ui.Center).Children(func() {
		if term.phase == "lost" {
			ui.Text(c, tr("连接已断开")).FontSize(12).FontWeight(600).TextColor(t.Danger).Shrink(0)
			ui.Text(c, term.msg).FontSize(11.5).TextColor(t.TextMuted).SingleLine().Grow(1).MinWidth(0).Tooltip(term.msg)
			if link("ssh-lost-re", tr("重新连接")) {
				a.dialSSH(h.ID, "", "")
			}
			return
		}
		ui.Spinner(c).Size(13, 13)
		s := tr("连接已断开，正在重新连接…")
		if term.retry > 1 {
			s += fmt.Sprintf(tr("（第 %d 次）"), term.retry)
		}
		ui.Text(c, s).FontSize(12).TextColor(t.TextMuted).SingleLine().Grow(1).MinWidth(0)
		if link("ssh-retry-now", tr("立即重连")) {
			term.sess.Wake()
		}
		if link("ssh-retry-stop", tr("停止")) {
			a.disconnectSSH(h.ID)
		}
	})
}

// serverCard is the page of a server that isn't open: a card with its tile, name and user@host, and
// what body puts under them.
func serverCard(c *ui.Context, h sshconn.Host, body func(title, note func(string), buttons func(func()))) {
	t := c.Theme()
	ui.Column(c).Grow(1).Basis(0).FillWidth().AlignItems(ui.Center).Justify(ui.Center).Padding(0, 40, 64, 40).Children(func() {
		ui.Column(c).FillWidth().MaxWidth(440).Gap(12).Padding(22, 24, 20, 24).Radius(14).
			Background(macGroupFill(t)).Border(1, t.Text.Alpha(0.06)).Children(func() {
			// Which server this is: its tile, name and protocol/auth summary.
			ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Margin(0, 0, 6, 0).Children(func() {
				sshBadge(c, h, 40)
				ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
					ui.Text(c, h.DisplayLabel()).FontSize(15).FontWeight(600).SingleLine()
					ui.Text(c, tr(h.Summary())).FontSize(11.5).TextColor(t.TextMuted).SingleLine()
				})
			})
			ui.Box(c).FillWidth().Height(1).Background(t.Text.Alpha(0.07))
			title := func(s string) { ui.Text(c, s).FontSize(13.5).FontWeight(600).Margin(4, 0, 0, 0) }
			note := func(s string) { ui.Text(c, s).FontSize(12.5).LineHeight(1.45).TextColor(t.TextMuted) }
			buttons := func(fn func()) { ui.Row(c).FillWidth().Gap(8).Margin(4, 0, 0, 0).Children(fn) }
			body(title, note, buttons)
		})
	})
}

// renderServerPassword asks for a server's password in its card, and dials with it.
func (a *App) renderServerPassword(c *ui.Context, h sshconn.Host, msg string, title, note func(string), buttons func(func()), dial func(pw string, remember bool)) {
	t := c.Theme()
	title(tr("输入密码"))
	if msg != "" {
		ui.Text(c, msg).FontSize(12.5).TextColor(t.Danger)
	}
	in := macField(c, ui.TextInput(c.Key("ssh-pw-"+h.ID), &a.sshPassword).Password().
		Autocorrect(false).Capitalize(ui.CapitalizeNone).Placeholder(tr("密码")).Label(tr("密码"))).Height(30).FillWidth()
	in.AutoFocus()
	note(tr("密码仅保存在这台电脑上"))
	buttons(func() {
		macSwitch(c.Key("ssh-pw-remember"), &a.sshRemember).Label(tr("记住密码"))
		ui.Spacer(c)
		if (macButton(c.Key("ssh-pw-go"), tr("连接"), true).Clicked() || in.Submitted()) && a.sshPassword != "" {
			pw := a.sshPassword
			a.sshPassword = ""
			dial(pw, a.sshRemember)
		}
	})
}

func fingerprintBox(c *ui.Context, fp string) {
	t := c.Theme()
	ui.Box(c).FillWidth().Padding(10, 12).Radius(8).Background(t.Text.Alpha(0.06)).Children(func() {
		ui.Text(c, fp).Font("monospace").FontSize(12.5).Selectable()
	})
}

// renderSSHPublicKey is this computer's key, to put on a server, with a button that copies it.
func (a *App) renderSSHPublicKey(c *ui.Context) {
	t := c.Theme()
	key := a.sshPublicKey()
	if key == "" {
		return
	}
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
			ui.Text(c, tr("这台电脑的公钥")).FontSize(12).TextColor(t.TextMuted).Grow(1)
			if macLink(c, "ssh-key-copy", tr("复制")) {
				c.WriteClipboard(key)
				c.Toast(tr("已复制公钥"))
			}
		})
		ui.Box(c).FillWidth().Padding(8, 10).Radius(8).Background(t.Text.Alpha(0.06)).Children(func() {
			ui.Text(c, key).Font("monospace").FontSize(11).TextColor(t.Text.Alpha(0.85)).Selectable()
		})
		ui.Text(c, tr("将以上公钥添加到服务器的 ~/.ssh/authorized_keys")).FontSize(11.5).TextColor(t.TextMuted)
	})
}

// renderSSHDialog adds or changes a server.
func (a *App) renderSSHDialog(c *ui.Context) {
	f := &a.sshForm
	title := tr("添加服务器")
	if f.id != "" {
		title = tr("编辑服务器")
	}
	macDialog(c, &f.open, title, tr("无需在目标主机安装 SnowRemote。"), func() {
		t := c.Theme()
		// The input is made inside its column, after the label: made as an argument, it would land
		// in the row around.
		field := func(label string, el func() ui.Element) {
			ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(4).Children(func() {
				ui.Text(c, label).FontSize(12).TextColor(t.TextMuted)
				macField(c, el()).Height(28).FillWidth()
			})
		}
		plain := func(in ui.Element) ui.Element {
			return in.Autocorrect(false).Capitalize(ui.CapitalizeNone)
		}
		kind := f.kind
		if ui.Segmented(c.Key("ssh-f-kind"), &kind, tr("SSH 终端"), tr("VNC 桌面"), tr("RDP 桌面")).FillEqually().FillWidth().Label(tr("连接方式")).Changed() && kind != f.kind {
			if p := strings.TrimSpace(f.port); p == "" || p == strconv.Itoa(sshconn.Host{Kind: f.proto()}.DefaultPort()) {
				f.port = strconv.Itoa(sshconn.Host{Kind: serverKinds[kind]}.DefaultPort())
			}
			if kind != 0 && f.id == "" && f.user == os.Getenv("USER") {
				f.user = "" // this computer's user name is a guess for SSH only
			}
			f.kind = kind
		}
		switch f.proto() {
		case sshconn.KindVNC:
			ui.Text(c, tr("连接 Mac 屏幕共享时需填写系统用户名")).FontSize(11.5).TextColor(t.TextMuted)
		case sshconn.KindRDP:
			ui.Text(c, tr("连接 Windows 远程桌面（默认端口 3389）。")).FontSize(11.5).TextColor(t.TextMuted)
		}
		ui.Row(c).FillWidth().Gap(10).Children(func() {
			field(tr("地址"), func() ui.Element {
				was := f.addr
				in := plain(ui.TextInput(c.Key("ssh-f-addr"), &f.addr)).Font("monospace").Placeholder("192.168.1.10").Label(tr("地址"))
				if len(f.addr) > len(was)+3 { // pasted, not typed
					f.takeCommand()
				}
				return in
			})
			ui.Column(c).Width(80).Shrink(0).Gap(4).Children(func() {
				ui.Text(c, tr("端口")).FontSize(12).TextColor(t.TextMuted)
				macField(c, plain(ui.TextInput(c.Key("ssh-f-port"), &f.port)).Font("monospace").Placeholder(strconv.Itoa(sshconn.Host{Kind: f.proto()}.DefaultPort())).Label(tr("端口"))).Height(28).FillWidth()
			})
		})
		ui.Row(c).FillWidth().Gap(10).Children(func() {
			field(tr("用户名"), func() ui.Element {
				return plain(ui.TextInput(c.Key("ssh-f-user"), &f.user)).Font("monospace").Placeholder("root").Label(tr("用户名"))
			})
			field(tr("名称（可选）"), func() ui.Element {
				return ui.TextInput(c.Key("ssh-f-name"), &f.name).Placeholder(tr("例如：家里的 NAS")).Label(tr("名称"))
			})
		})
		if f.hint != "" {
			ui.Text(c, f.hint).FontSize(11.5).TextColor(t.Warning)
		} else if f.kind == 0 && f.id == "" {
			ui.Text(c, tr("可以直接粘贴整条 ssh 命令")).FontSize(11.5).TextColor(t.TextMuted)
		}
		if f.kind == 0 {
			ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, tr("登录方式")).FontSize(12.5).Grow(1)
				sel := 0
				if f.password {
					sel = 1
				}
				if i := macSelect(c, "ssh-f-auth", []string{tr("密钥"), tr("密码")}, sel, 120); i >= 0 {
					f.password = i == 1
				}
			})
		}
		if f.password || f.kind != 0 {
			ui.Text(c, tr("密码在连接时输入，可以选择记住。")).FontSize(11.5).TextColor(t.TextMuted)
		} else {
			a.renderSSHPublicKey(c)
		}
		if f.err != "" {
			ui.Text(c, f.err).FontSize(12.5).TextColor(t.Danger)
		}
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			if f.id != "" && macLink(c, "ssh-f-del", tr("删除这台服务器")) {
				a.removeSSH(f.id)
				f.open = false
			}
			ui.Spacer(c)
			if macButton(c.Key("ssh-f-cancel"), tr("取消"), false).Clicked() {
				f.open = false
			}
			if macButton(c.Key("ssh-f-save"), tr("保存"), true).Clicked() {
				a.saveSSHForm()
			}
		})
	})
}

// takeCommand fills the form from an ssh command, or user@host:port, in its address.
func (f *sshForm) takeCommand() {
	if f.kind != 0 {
		return
	}
	t, err := sshconn.ParseTarget(f.addr)
	if errors.Is(err, sshconn.ErrJump) {
		f.err = tr("暂不支持包含跳板机（ProxyJump）的 SSH 命令")
	}
	if err != nil {
		return
	}
	f.addr, f.err, f.hint = t.Addr, "", ""
	if t.Port != 0 {
		f.port = strconv.Itoa(t.Port)
	} else if t.Command {
		f.port = "22"
	}
	if t.User != "" {
		f.user = t.User
	}
	if t.KeyFile != "" {
		f.password = false
		f.hint = fmt.Sprintf(tr("该命令指定了密钥 %s；若无法连接，请先在「密钥和密码」中导入该私钥。"), t.KeyFile)
	}
}

func (a *App) saveSSHForm() {
	f := &a.sshForm
	f.err = ""
	if f.takeCommand(); f.err != "" { // typed rather than pasted
		return
	}
	port := sshconn.Host{Kind: f.proto()}.DefaultPort()
	if p := strings.TrimSpace(f.port); p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n <= 0 || n > 65535 {
			f.err = tr("端口号须为 1–65535 之间的数字")
			return
		}
		port = n
	}
	addr, user := strings.TrimSpace(f.addr), strings.TrimSpace(f.user)
	// user@host typed into the address
	if i := strings.LastIndex(addr, "@"); i > 0 && user == "" {
		user, addr = addr[:i], addr[i+1:]
	}
	switch {
	case addr == "":
		f.err = tr("请输入服务器地址")
		return
	case user == "" && f.proto() != sshconn.KindVNC:
		f.err = tr("请输入用户名")
		return
	}
	auth := "key"
	if f.password {
		auth = "password"
	}
	st := a.sshStore()
	if st == nil {
		f.err = tr("无法保存服务器列表")
		return
	}
	adding := f.id == ""
	h, err := st.Save(sshconn.Host{ID: f.id, Name: f.name, Addr: addr, Port: port, User: user, Auth: auth, Kind: f.proto()})
	if errors.Is(err, sshconn.ErrBadAddr) {
		f.err = tr("地址格式无效。IPv6 携带端口时请使用 [2001:db8::1]:2222 格式")
		return
	}
	if err != nil {
		f.err = err.Error()
		return
	}
	f.open = false
	if a.desks[h.ID] != nil {
		a.closeDesk(h.ID) // changed: the page dials again
	}
	if adding {
		a.openSSH(h.ID)
	} else if t := a.sshTerms[h.ID]; t != nil && t.phase != "open" {
		a.dialSSH(h.ID, "", "")
	}
}

// renderAllDevicesSSH is 全部设备's 服务器 section, once there is a server: click one to open it, right click
// for the rest. The first is added from 添加电脑.
