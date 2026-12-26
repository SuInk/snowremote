package uiapp

import (
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/permissionflow"
	"github.com/egoist/mygo/ui"
)

// MARK: - Shared pieces

// tabBarHeight is the floating glass tab bar's height; tabBarReserve is the room pages leave under
// their content so its last row can scroll clear of the bar.
const tabBarHeight = 58

func (a *App) tabBarBottom(bottomSafe float32) float32 {
	if bottomSafe > 0 {
		return max(bottomSafe-10, 10)
	}
	return 14
}

func (a *App) tabBarReserve(bottomSafe float32) float32 {
	if a.desktop {
		return 28 // no tab bar on desktop
	}
	return tabBarHeight + a.tabBarBottom(bottomSafe) + 12
}

// sectionHeader is the small muted label above a grouped card, with an optional trailing note.
func sectionHeader(c *ui.Context, title, note string) {
	t := c.Theme()
	if macStyle {
		ui.Row(c).FillWidth().Padding(0, 2).AlignItems(ui.Center).Children(func() {
			ui.Text(c, title).FontSize(13).FontWeight(600).Grow(1)
			if note != "" {
				ui.Text(c, note).FontSize(12).TextColor(t.TextMuted)
			}
		})
		return
	}
	ui.Row(c).FillWidth().Padding(0, 16).AlignItems(ui.Center).Children(func() {
		ui.Text(c, title).FontSize(13).TextColor(t.TextMuted).Grow(1)
		if note != "" {
			ui.Text(c, note).FontSize(13).TextColor(t.TextMuted)
		}
	})
}

// pillButton is the app's rounded button: primary is the solid ink capsule, otherwise a quiet fill.
func pillButton(c *ui.Context, label string, primary bool, height float32) ui.Element {
	if macStyle {
		return macButton(c, label, primary)
	}
	t := c.Theme()
	b := ui.ButtonBase(c).Height(height).Padding(0, 16).Radius(height / 2).Center().Shrink(0).Label(label)
	fg := t.Text
	if primary {
		fg = t.AccentText
		bg := t.Accent
		if b.Pressed() {
			bg = t.AccentPressed
		}
		b.Background(bg)
	} else {
		bg := secondaryFill(t)
		if b.Pressed() {
			bg = t.SurfacePressed
		}
		b.Background(bg)
	}
	b.Children(func() {
		ui.Text(c, label).FontSize(min(15, height*0.34)).Bold().TextColor(fg).SingleLine()
	})
	return b
}

func formatCountdown(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	s := int(d.Round(time.Second).Seconds())
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

func (a *App) deviceRow(c *ui.Context, key, sym string, ic *ui.SVG, title, sub string, trailing func()) {
	a.deviceRowFail(c, key, sym, ic, title, sub, false, trailing)
}

func (a *App) deviceRowFail(c *ui.Context, key, sym string, ic *ui.SVG, title, sub string, failed bool, trailing func()) {
	ui.Row(c.Key(key)).FillWidth().Children(func() {
		a.deviceRowContent(c, sym, ic, title, sub, failed, trailing)
	})
}

func (a *App) deviceRowBody(c *ui.Context, sym string, ic *ui.SVG, title, sub string, trailing func()) {
	a.deviceRowContent(c, sym, ic, title, sub, false, trailing)
}

// failureAt is why the last try at one of these addresses failed, or "".
func (a *App) failureAt(endpoints ...string) string {
	if a.failedEP == "" || a.connecting || a.conn != nil {
		return ""
	}
	for _, ep := range endpoints {
		if ep == a.failedEP {
			a.failShown = true
			return a.failedMsg
		}
	}
	return ""
}

// deviceRowContent is a row; failed shows sub as the reason it could not connect.
func (a *App) deviceRowContent(c *ui.Context, sym string, ic *ui.SVG, title, sub string, failed bool, trailing func()) {
	t := c.Theme()
	subColor := t.TextMuted
	if failed {
		subColor = t.Danger
	}
	if macStyle {
		ui.Row(c).FillWidth().MinHeight(44).Padding(7, 12).Gap(10).AlignItems(ui.Center).Children(func() {
			sf(c, sym, ic, 17).Color(t.TextMuted)
			ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
				ui.Text(c, title).FontSize(13).SingleLine()
				if sub != "" {
					ui.Text(c, sub).FontSize(11.5).TextColor(subColor).SingleLine()
				}
			})
			if trailing != nil {
				trailing()
			}
		})
		return
	}
	ui.Row(c).FillWidth().MinHeight(60).Padding(10, 16).Gap(14).AlignItems(ui.Center).Children(func() {
		sf(c, sym, ic, 21).Color(t.Text)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, title).FontSize(16).FontWeight(500).SingleLine()
			if sub != "" {
				ui.Text(c, sub).FontSize(12.5).TextColor(subColor).SingleLine()
			}
		})
		if trailing != nil {
			trailing()
		}
	})
}

// MARK: - 本机被控 (this Mac as a host)

func (a *App) renderHostSharingPage(c *ui.Context) {
	t := c.Theme()
	_, _, bottomSafe, _ := c.SafeArea()
	if macStyle {
		a.page = navDevices // the Mac has no page of its own for this
		return
	}

	ui.Scroll(c).Grow(1).Basis(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Padding(8, 16, a.tabBarReserve(bottomSafe), 16).Children(func() {
			ui.Column(c).FillWidth().MaxWidth(980).Gap(22).Children(func() {
				if a.localHostErr != "" && a.localHost == nil {
					ui.Text(c, a.localHostErr).FontSize(13).TextColor(t.Danger).Padding(0, 4)
				}
				if a.localHost == nil {
					return
				}

				a.renderActiveClientsSection(c)
				a.renderPhonesSection(c)
				a.renderHostPermissionsSection(c)
			})
		})
	})
}

func (a *App) renderActiveClientsSection(c *ui.Context) {
	t := c.Theme()
	clients := a.localHost.ActiveClients()
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		sectionHeader(c, tr("当前连接"), "")
		groupedCard(c, func() {
			if len(clients) == 0 {
				ui.Row(c).FillWidth().Padding(18, 16).Children(func() {
					ui.Text(c, tr("现在没有手机连着这台电脑")).FontSize(13).TextColor(t.TextMuted)
				})
				return
			}
			for i, cl := range clients {
				cl := cl
				if i > 0 {
					ui.Divider(c).Margin(0, 0, 0, 52)
				}
				name := cl.DeviceName
				if name == "" {
					name = tr("未命名设备")
				}
				var parts []string
				if cl.StreamingWindowID != 0 {
					parts = append(parts, tr("正在查看窗口"))
				} else {
					parts = append(parts, tr("已连接"))
				}
				if cl.Tailnet {
					parts = append(parts, "Tailscale")
				} else if cl.P2P {
					parts = append(parts, "P2P")
				} else {
					parts = append(parts, "TCP")
				}
				parts = append(parts, formatRelativeTime(cl.ConnectedAt.Unix())+tr("连接"))
				a.deviceRow(c, "cl-"+cl.DeviceID, "iphone", svgPhone, name, strings.Join(parts, " · "), func() {
					if pillButton(c.Key("cl-send-"+cl.DeviceID), tr("发送文件"), false, 32).Clicked() {
						a.pickAndSendFiles(a.phoneChat(myPhone{id: cl.DeviceID, name: name}))
					}
					if pillButton(c.Key("cl-off-"+cl.DeviceID), tr("断开"), false, 32).Clicked() {
						a.localHost.DisconnectClient(cl.DeviceID)
						c.Toast(tr("已断开 ") + name)
					}
				})
			}
		})
	})
}

func (a *App) renderHostPermissionsSection(c *ui.Context) {
	if runtime.GOOS != "darwin" {
		return
	}
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		sectionHeader(c, tr("系统权限"), "")
		groupedCard(c, func() {
			a.renderPermStatusRow(c, screenRecordingTitle(), tr("只采集手机选中的那个窗口"), a.permScreenOK, permissionflow.ScreenRecording, true)
			ui.Divider(c)
			a.renderPermStatusRow(c, accessibilityTitle(), tr("把手机上的点按、滚动和键盘输入送到窗口"), a.permAccessOK, permissionflow.Accessibility, false)
		})
	})
}

// formatRelativeTime says how long ago a moment was: 刚刚, N分钟前, N小时前, or the date.
func formatRelativeTime(unixSec int64) string {
	if unixSec <= 0 {
		return ""
	}
	d := time.Since(time.Unix(unixSec, 0))
	if d < 45*time.Second {
		return tr("刚刚")
	}
	if d < time.Hour {
		return fmt.Sprintf(tr("%d分钟前"), int(d.Minutes()))
	}
	if d < 24*time.Hour {
		return fmt.Sprintf(tr("%d小时前"), int(d.Hours()))
	}
	return time.Unix(unixSec, 0).Format("01-02 15:04")
}
