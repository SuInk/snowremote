package uiapp

import (
	"errors"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/clientconn"
)

// MARK: - 端口转发
//
// A port on this Mac's loopback whose connections come out at a port on the connected computer's
// (a dev server at its localhost:3000 opens here at 127.0.0.1:3000), as the phone does it
// (mobilecore/portforward.go). Each forward belongs to the computer it was made for and outlives
// reconnects to it; a connection while another computer is connected is refused, never carried to
// the wrong one. Ports listen on 127.0.0.1 only and close when the app quits.

type macForward struct {
	hostID, hostName string
	remotePort       int
	localPort        int
	conns            int
	lastErr          string
	ln               net.Listener
}

type macPortsState struct {
	fwdMu      sync.Mutex
	fwds       map[int]*macForward // by local port
	fwdRemote  string              // the form: the computer's port
	fwdLocal   string              // and this Mac's, empty for the same number
	fwdFormErr string
}

// forwardCount is how many ports are carried for the connected computer.
func (a *App) forwardCount() int {
	host := a.snapshot.Host.HostID
	a.fwdMu.Lock()
	defer a.fwdMu.Unlock()
	n := 0
	for _, f := range a.fwds {
		if f.hostID == host {
			n++
		}
	}
	return n
}

// forwardList is a copy of the forwards, by computer and port.
func (a *App) forwardList() []macForward {
	a.fwdMu.Lock()
	out := make([]macForward, 0, len(a.fwds))
	for _, f := range a.fwds {
		cp := *f
		cp.ln = nil
		out = append(out, cp)
	}
	a.fwdMu.Unlock()
	sort.Slice(out, func(i, j int) bool {
		if out[i].hostName != out[j].hostName {
			return out[i].hostName < out[j].hostName
		}
		return out[i].remotePort < out[j].remotePort
	})
	return out
}

// startForward carries localPort on this Mac (0: the same number as remotePort, or any free one if
// that is taken) to remotePort on the connected computer, and says which local port it got.
func (a *App) startForward(remotePort, localPort int) (int, error) {
	if remotePort < 1 || remotePort > 65535 {
		return 0, fmt.Errorf(tr("端口 %d 不对"), remotePort)
	}
	if localPort < 0 || localPort > 65535 {
		return 0, fmt.Errorf(tr("端口 %d 不对"), localPort)
	}
	host := a.snapshot.Host
	if a.conn == nil || host.HostID == "" {
		return 0, errors.New(tr("先连上一台电脑"))
	}
	a.fwdMu.Lock()
	defer a.fwdMu.Unlock()
	for _, f := range a.fwds {
		if f.hostID == host.HostID && f.remotePort == remotePort && (localPort == 0 || f.localPort == localPort) {
			return f.localPort, nil
		}
	}
	try := localPort
	if try == 0 {
		try = remotePort
	}
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(try)))
	if err != nil && localPort == 0 {
		ln, err = net.Listen("tcp", "127.0.0.1:0")
	}
	if err != nil {
		return 0, fmt.Errorf(tr("本机端口 %d 用不了：%v"), try, err)
	}
	f := &macForward{hostID: host.HostID, hostName: host.Hostname, remotePort: remotePort, localPort: ln.Addr().(*net.TCPAddr).Port, ln: ln}
	if a.fwds == nil {
		a.fwds = map[int]*macForward{}
	}
	a.fwds[f.localPort] = f
	go a.acceptForward(f)
	return f.localPort, nil
}

func (a *App) stopForward(localPort int) {
	a.fwdMu.Lock()
	f := a.fwds[localPort]
	delete(a.fwds, localPort)
	a.fwdMu.Unlock()
	if f != nil && f.ln != nil {
		_ = f.ln.Close()
	}
}

func (a *App) stopAllForwards() {
	a.fwdMu.Lock()
	all := a.fwds
	a.fwds = nil
	a.fwdMu.Unlock()
	for _, f := range all {
		if f.ln != nil {
			_ = f.ln.Close()
		}
	}
}

func (a *App) acceptForward(f *macForward) {
	for {
		nc, err := f.ln.Accept()
		if err != nil {
			return // stopped
		}
		go a.carryForward(f, nc)
	}
}

// carryForward takes one connection to the computer the forward belongs to, waiting out a reconnect.
func (a *App) carryForward(f *macForward, nc net.Conn) {
	cli, err := a.clientForHost(f.hostID)
	if err != nil {
		_ = nc.Close()
		a.noteForward(f, 0, err.Error())
		return
	}
	a.noteForward(f, 1, "")
	ended, err := cli.OpenPort(nc, f.remotePort)
	if err != nil {
		a.noteForward(f, -1, err.Error())
		return
	}
	<-ended
	a.noteForward(f, -1, "")
}

// clientForHost is the connection to hostID, waiting a little while one is being made. It runs off
// the UI thread, so it asks the UI thread for the connection.
func (a *App) clientForHost(hostID string) (*clientconn.Client, error) {
	deadline := time.Now().Add(10 * time.Second)
	for {
		type cur struct {
			cli  *clientconn.Client
			host string
		}
		ch := make(chan cur, 1)
		a.runUI(func() { ch <- cur{a.conn, a.snapshot.Host.HostID} })
		var got cur
		select {
		case got = <-ch:
		case <-time.After(2 * time.Second):
		}
		if got.cli != nil {
			if got.host != hostID {
				return nil, errors.New(tr("现在连着的是另一台电脑"))
			}
			return got.cli, nil
		}
		if time.Now().After(deadline) {
			return nil, errors.New(tr("没连上电脑"))
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func (a *App) noteForward(f *macForward, d int, why string) {
	a.fwdMu.Lock()
	f.conns = max(f.conns+d, 0)
	if why != "" {
		f.lastErr = why
	} else if d > 0 {
		f.lastErr = ""
	}
	a.fwdMu.Unlock()
	a.runUI(func() {})
}

func forwardURL(localPort int) string {
	return "http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(localPort))
}

// renderMacPorts is 端口转发: the forwarded ports, and a form for another.
func (a *App) renderMacPorts(c *ui.Context) {
	t := c.Theme()
	host := a.snapshot.Host.HostID
	macPage(c, func() {
		groupedCard(c, func() {
			ui.Column(c).FillWidth().Padding(14, 16, 16, 16).Gap(12).Children(func() {
				ui.Column(c).FillWidth().Gap(2).Children(func() {
					ui.Text(c, tr("转发一个端口")).FontSize(15).FontWeight(600)
					ui.Text(c, tr("把电脑本机（localhost）上的端口接到这台 Mac 的同一个端口，比如电脑上跑的 dev server。")).FontSize(12).TextColor(t.TextMuted)
				})
				ui.Row(c).FillWidth().Gap(10).AlignItems(ui.End).Children(func() {
					field := func(key, label, ph string, v *string) ui.Element {
						var in ui.Element
						ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(5).Children(func() {
							ui.Text(c, label).FontSize(12).TextColor(t.TextMuted)
							in = macField(c, ui.TextInput(c.Key(key), v).Placeholder(ph).Label(label).Font("monospace").Autocorrect(false)).Height(30).FillWidth()
						})
						return in
					}
					r := field("fwd-remote", tr("电脑端口"), "3000", &a.fwdRemote)
					ui.Text(c, "→").FontSize(14).TextColor(t.TextMuted).Margin(0, 0, 6, 0)
					l := field("fwd-local", tr("本机端口"), tr("同上"), &a.fwdLocal)
					go_ := macButton(c.Key("fwd-go"), tr("转发"), true).Clicked() || r.Submitted() || l.Submitted()
					if go_ {
						a.fwdFormErr = ""
						rp, err := strconv.Atoi(strings.TrimSpace(a.fwdRemote))
						lp := 0
						if s := strings.TrimSpace(a.fwdLocal); err == nil && s != "" {
							lp, err = strconv.Atoi(s)
						}
						switch {
						case err != nil:
							a.fwdFormErr = tr("端口要是数字")
						default:
							if got, err := a.startForward(rp, lp); err != nil {
								a.fwdFormErr = err.Error()
							} else {
								a.fwdRemote, a.fwdLocal = "", ""
								c.Toast(fmt.Sprintf(tr("已转发到 %s"), forwardURL(got)))
							}
						}
					}
				})
				if a.fwdFormErr != "" {
					ui.Text(c, a.fwdFormErr).FontSize(12).TextColor(t.Danger)
				}
			})
		})

		list := a.forwardList()
		ui.Column(c).FillWidth().Gap(10).Children(func() {
			ui.Text(c, tr("已转发")).FontSize(13).FontWeight(600).Padding(0, 4)
			if len(list) == 0 {
				groupedCard(c, func() {
					ui.Text(c, tr("还没有转发的端口。")).FontSize(12.5).TextColor(t.TextMuted).Padding(14, 16)
				})
				return
			}
			groupedCard(c, func() {
				for i, f := range list {
					f := f
					if i > 0 {
						macDivider(c)
					}
					ui.Row(c.Key(fmt.Sprintf("fwd-%d", f.localPort))).FillWidth().MinHeight(52).Padding(8, 14).Gap(10).AlignItems(ui.Center).Children(func() {
						dot := t.Success
						if f.hostID != host {
							dot = t.TextMuted
						}
						ui.Box(c).Size(7, 7).Radius(3.5).Shrink(0).Background(dot)
						ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
							ui.Text(c, fmt.Sprintf(tr("电脑 :%d → 本机 :%d"), f.remotePort, f.localPort)).FontSize(13).Font("monospace").SingleLine()
							sub := f.hostName
							switch {
							case f.lastErr != "":
								sub += " · " + f.lastErr
							case f.conns > 0:
								sub += fmt.Sprintf(tr(" · %d 个连接"), f.conns)
							case f.hostID != host:
								sub += tr(" · 连上它时才通")
							}
							col := t.TextMuted
							if f.lastErr != "" {
								col = t.Danger
							}
							ui.Text(c, sub).FontSize(11.5).TextColor(col).SingleLine()
						})
						if macButton(c.Key(fmt.Sprintf("fwd-open-%d", f.localPort)), tr("在浏览器打开"), false).Height(26).Clicked() {
							c.Services().OpenURL(forwardURL(f.localPort))
						}
						if macButton(c.Key(fmt.Sprintf("fwd-copy-%d", f.localPort)), tr("拷贝地址"), false).Height(26).Clicked() {
							c.WriteClipboard(forwardURL(f.localPort))
							c.Toast(tr("已拷贝"))
						}
						stop := ui.ButtonBase(c.Key(fmt.Sprintf("fwd-stop-%d", f.localPort))).Height(26).Padding(0, 12).Radius(999).Shrink(0).Center().Label(tr("停止")).FocusRing(false)
						stop.Background(map[bool]ui.Color{true: t.Danger.Alpha(0.2), false: t.Danger.Alpha(0.12)}[stop.Hovered()])
						stop.Children(func() { ui.Text(c, tr("停止")).FontSize(13).TextColor(t.Danger) })
						if stop.Clicked() {
							a.stopForward(f.localPort)
						}
					})
				}
			})
			ui.Text(c, tr("只能转发电脑本机上的端口，数据和画面走同一条端到端加密连接。本机端口只在 127.0.0.1 上，退出 AnyRemote 时全部关闭。")).FontSize(11.5).TextColor(t.TextMuted).Padding(0, 4)
		})
	})
}
