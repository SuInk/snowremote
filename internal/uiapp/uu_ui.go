package uiapp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/discovery"
	"anyremote/internal/protocol"
)

// UU Remote (网易UU远程) on the Mac app: sign in to a UU account, and AnyRemote computers that also
// run UU Remote are reached through UU's port mapping when nothing nearer answers. The account and
// the tunnels live in a Swift library (mac/uubridge, uu_darwin.go).

type uuDevice struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Online   bool   `json:"online"`
	Platform string `json:"platform"`
}

// uuHost is an AnyRemote computer behind a UU device; Endpoint is a tunnel on this Mac.
type uuHost struct {
	DeviceID string `json:"device_id"`
	HostID   string `json:"host_id"`
	Name     string `json:"name"`
	HasGUI   bool   `json:"has_gui"`
	Endpoint string `json:"endpoint"`
	Via      string `json:"via"`
}

type uuStatus struct {
	SignedIn bool       `json:"signed_in"`
	Nickname string     `json:"nickname"`
	Busy     bool       `json:"busy"`
	Error    string     `json:"error"`
	CodeSent bool       `json:"code_sent"`
	QRPNG    string     `json:"qr_png"`
	QRHint   string     `json:"qr_hint"`
	Devices  []uuDevice `json:"devices"`
	Hosts    []uuHost   `json:"hosts"`
}

// uuShown says whether to offer UU Remote (a test can show it without the library).
var uuShown = uuAvailable

type uuUI struct {
	status   uuStatus
	mobile   string
	code     string
	qrMode   bool
	qrBitmap *ui.Bitmap
	qrSrc    string
}

// watchUU starts the UU library and keeps a.uu.status current.
func (a *App) watchUU(ctx context.Context) {
	if !uuAvailable() {
		return
	}
	uuStart()
	var seen int64 = -1
	tick := time.NewTicker(700 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		v := uuVersion()
		if v == seen {
			continue
		}
		seen = v
		var s uuStatus
		if json.Unmarshal([]byte(uuStatusJSON()), &s) != nil {
			continue
		}
		a.runUI(func() { a.uu.status = s })
	}
}

// uuHostFor is the UU way to the AnyRemote computer with this host ID, if there is one.
func (a *App) uuHostFor(hostID string) (uuHost, bool) {
	for _, h := range a.uu.status.Hosts {
		if h.HostID == hostID {
			return h, true
		}
	}
	return uuHost{}, false
}

// allDiscovered is what discovery found, plus the computers reached only through UU Remote.
func (a *App) allDiscovered() []discovery.DiscoveredHost {
	if len(a.uu.status.Hosts) == 0 {
		return a.discovered
	}
	out := append([]discovery.DiscoveredHost(nil), a.discovered...)
	have := map[string]bool{}
	for _, dh := range out {
		have[dh.Host.HostID] = true
	}
	for _, h := range a.uu.status.Hosts {
		if have[h.HostID] {
			continue
		}
		out = append(out, discovery.DiscoveredHost{
			Host:     protocol.HostInfo{HostID: h.HostID, Hostname: h.Name, HasGUI: h.HasGUI},
			Endpoint: h.Endpoint,
			Source:   "uu",
		})
	}
	return out
}

func (a *App) uuQRBitmap() *ui.Bitmap {
	src := a.uu.status.QRPNG
	if src == "" {
		return nil
	}
	if src == a.uu.qrSrc && a.uu.qrBitmap != nil {
		return a.uu.qrBitmap
	}
	png, err := base64.StdEncoding.DecodeString(src)
	if err != nil {
		return nil
	}
	bmp, err := ui.DecodeBitmap(png)
	if err != nil {
		return nil
	}
	a.uu.qrBitmap, a.uu.qrSrc = bmp, src
	return bmp
}

// renderUUSection is the UU Remote card on the account page.
func (a *App) renderUUSection(c *ui.Context) {
	if !uuShown() {
		return
	}
	t := c.Theme()
	s := a.uu.status
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		sectionHeader(c, "UU 远程", "")
		ui.Column(c).FillWidth().Padding(16).Gap(12).Radius(22).Background(t.Surface).Children(func() {
			if s.SignedIn {
				ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
					sf(c, "person.crop.circle", svgUser, 26).Color(t.Text)
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Text(c, s.Nickname).FontSize(16).Bold().SingleLine()
						ui.Text(c, "网易 UU 远程账号").FontSize(12.5).TextColor(t.TextMuted).SingleLine()
					})
					if pillButton(c.Key("uu-refresh"), "重新查找", false, 32).Clicked() {
						uuRefresh()
					}
					if pillButton(c.Key("uu-out"), "退出", false, 32).Clicked() {
						uuLogout()
					}
				})
				if s.Error != "" {
					ui.Text(c, s.Error).FontSize(12.5).Bold().TextColor(t.Danger)
				}
				return
			}
			ui.Text(c, "登录 UU 远程").FontSize(17).Bold()
			if a.uu.qrMode {
				ui.Box(c).Size(200, 200).Padding(12).Radius(16).Background(ui.RGB(255, 255, 255)).AlignSelf(ui.Center).Center().Children(func() {
					if bmp := a.uuQRBitmap(); bmp != nil {
						ui.Image(c, bmp).Fit(ui.Contain).Fill().Label("UU 远程登录二维码")
					} else {
						ui.Text(c, "正在生成二维码…").FontSize(12.5).TextColor(ui.RGB(90, 90, 98))
					}
				})
				hint := s.QRHint
				if hint == "" {
					hint = "用已登录 UU 远程的手机，在 UU 远程 App 里扫码确认"
				}
				ui.Text(c, hint).FontSize(13).TextColor(t.TextMuted).AlignSelf(ui.Center)
				if pillButton(c.Key("uu-qr-again"), "刷新二维码", false, 36).FillWidth().Clicked() {
					uuStartQR()
				}
			} else {
				ui.Text(c, "手机号（+86）").FontSize(13).TextColor(t.TextMuted)
				ui.TextInput(c.Key("uu-mobile"), &a.uu.mobile).Keyboard(ui.KeyboardNumber).
					Height(46).Radius(14).Background(t.Background).Placeholder("UU 远程账号绑定的手机号").Label("手机号")
				label := "发送验证码"
				if s.CodeSent {
					label = "重新发送"
				}
				if pillButton(c.Key("uu-send"), label, false, 36).FillWidth().Clicked() && !s.Busy {
					uuSendCode(a.uu.mobile)
				}
				ui.Text(c, "验证码").FontSize(13).TextColor(t.TextMuted)
				in := ui.TextInput(c.Key("uu-code"), &a.uu.code).Keyboard(ui.KeyboardNumber).ReturnKey(ui.ReturnDone).
					Height(46).Radius(14).Background(t.Background).Placeholder("短信里的验证码").Label("验证码")
				submit := "登录"
				if s.Busy {
					submit = "请稍候…"
				}
				if (pillButton(c.Key("uu-login"), submit, true, 48).FillWidth().Clicked() || in.Submitted()) && !s.Busy {
					uuLoginSMS(a.uu.mobile, a.uu.code)
				}
			}
			if s.Error != "" {
				ui.Text(c, s.Error).FontSize(12.5).Bold().TextColor(t.Danger)
			}
			switchLabel := "改用扫码登录"
			if a.uu.qrMode {
				switchLabel = "改用短信验证码"
			}
			if pillButton(c.Key("uu-mode"), switchLabel, false, 36).FillWidth().Clicked() {
				a.uu.qrMode = !a.uu.qrMode
				if a.uu.qrMode {
					uuStartQR()
				}
			}
		})
		if s.SignedIn {
			groupedCard(c, func() {
				if len(s.Devices) == 0 {
					ui.Row(c).FillWidth().Padding(18, 16).Children(func() {
						ui.Text(c, "这个 UU 账号下还没有电脑").FontSize(13).TextColor(t.TextMuted)
					})
					return
				}
				for i, d := range s.Devices {
					if i > 0 {
						ui.Divider(c).Margin(0, 0, 0, 52)
					}
					sub := d.Platform
					if d.Online {
						sub += " · 在线"
					} else {
						sub += " · 离线"
					}
					for _, h := range s.Hosts {
						if h.DeviceID == d.ID {
							sub += " · 装了 AnyRemote"
						}
					}
					opacity := float32(1)
					if !d.Online {
						opacity = 0.5
					}
					ui.Box(c.Key("uu-dev-" + d.ID)).FillWidth().Opacity(opacity).Children(func() {
						a.deviceRowBody(c, "laptopcomputer", svgLaptop, d.Name, sub, nil)
					})
				}
			})
		}
		ui.Text(c, "装了 AnyRemote 和网易 UU 远程的电脑，登录同一个 UU 账号后，不在同一网络时也能经 UU 远程的线路连上。AnyRemote 的连接是端到端加密的，UU 只转发读不懂的数据。").
			FontSize(12.5).LineHeight(1.45).TextColor(t.TextMuted).Padding(0, 4)
	})
}
