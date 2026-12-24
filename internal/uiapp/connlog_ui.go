package uiapp

import (
	"fmt"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"anyremote/internal/host"
)

// 连接记录 on the Mac: a notification when a device connects, and the list of who connected, when,
// how and for how long under 设置.

func viaLabel(v string) string {
	switch v {
	case "tailscale":
		return "Tailscale"
	case "lan":
		return tr("局域网")
	case "local":
		return tr("本机")
	}
	return tr("互联网")
}

// noteDeviceConnected shows a notification for a device that has just connected (called by the host).
func (a *App) noteDeviceConnected(r host.ConnRecord) {
	if a.settings.ConnectNotifyOff || a.win == nil { // a test has no window
		return
	}
	name := r.DeviceName
	if name == "" {
		name = tr("未命名设备")
	}
	n := mygo.NewNotification(mygo.NotificationOptions{
		ID:    "connect-" + r.DeviceID,
		Title: fmt.Sprintf(tr("%s 连上了这台 Mac"), name),
		Body:  fmt.Sprintf(tr("通过 %s · %s"), viaLabel(r.Via), r.Addr),
		Group: "connections",
	})
	go func() { _ = n.Show() }()
}

// connLogSummary is the 连接记录 row's value: when the last device came.
func (a *App) connLogSummary() string {
	if a.localHost == nil {
		return ""
	}
	for _, r := range a.localHost.ConnectionLog() {
		if r.End.IsZero() {
			return tr("正在连接")
		}
		return shortWhen(r.Start)
	}
	return ""
}

// shortWhen is 今天 15:04, 昨天 15:04 or 1月2日 15:04.
func shortWhen(t time.Time) string {
	now := time.Now()
	y1, m1, d1 := now.Date()
	y2, m2, d2 := t.Date()
	switch {
	case y1 == y2 && m1 == m2 && d1 == d2:
		return tr("今天") + " " + t.Format("15:04")
	case now.AddDate(0, 0, -1).Format("20060102") == t.Format("20060102"):
		return tr("昨天") + " " + t.Format("15:04")
	}
	return fmt.Sprintf(tr("%d月%d日"), int(m2), d2) + " " + t.Format("15:04")
}

// stayLength is how long a stay lasted: 不到 1 分钟, 25 分钟, 2 小时 5 分钟.
func stayLength(d time.Duration) string {
	m := int(d.Minutes())
	switch {
	case m < 1:
		return tr("不到 1 分钟")
	case m < 60:
		return fmt.Sprintf(tr("%d 分钟"), m)
	case m%60 == 0:
		return fmt.Sprintf(tr("%d 小时"), m/60)
	}
	return fmt.Sprintf(tr("%d 小时 %d 分钟"), m/60, m%60)
}

func (a *App) renderConnectionLog(c *ui.Context) {
	t := c.Theme()
	if a.localHost == nil {
		ui.Text(c, tr("这台 Mac 还没开始接受连接。")).FontSize(13).TextColor(t.TextMuted)
		return
	}
	log := a.localHost.ConnectionLog()
	if len(log) == 0 {
		groupedCard(c, func() {
			macSettingRow(c, tr("还没有设备连过这台 Mac"), tr("手机或别的电脑连上后，会在这里留下记录。"), nil)
		})
		return
	}
	ui.Text(c, tr("最近连过这台 Mac 的设备，最新的在前。")).FontSize(12).TextColor(t.TextMuted).Padding(0, 2)
	groupedCard(c, func() {
		for i, r := range log {
			if i > 0 {
				macRowDivider(c)
			}
			name := r.DeviceName
			if name == "" {
				name = tr("未命名设备")
			}
			var when string
			if r.End.IsZero() {
				when = shortWhen(r.Start) + " · " + tr("正在连接")
			} else {
				when = shortWhen(r.Start) + " · " + stayLength(r.End.Sub(r.Start))
			}
			sub := when + " · " + viaLabel(r.Via)
			if r.Addr != "" {
				sub += " " + r.Addr
			}
			ui.Row(c.Key(fmt.Sprintf("connlog-%d", i))).FillWidth().MinHeight(44).Padding(8, 16).Gap(10).AlignItems(ui.Center).Children(func() {
				col := t.TextMuted
				if r.End.IsZero() {
					col = t.Success
				}
				ui.Box(c).Width(8).Height(8).Radius(4).Background(col)
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(c, name).FontSize(13)
					ui.Text(c, sub).FontSize(11.5).TextColor(t.TextMuted)
				})
			})
		}
	})
	ui.Row(c).FillWidth().Children(func() {
		ui.Spacer(c)
		if macButton(c.Key("connlog-clear"), tr("清除记录"), false).Clicked() {
			a.localHost.ClearConnectionLog()
		}
	})
}
