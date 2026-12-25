package uiapp

import (
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/tailnet"
)

// connectStuck is how long connecting goes on before it offers 反馈: there is no error to read then.
const connectStuck = 20 * time.Second

// stuckConnecting reports whether a computer has been connected to, or reconnected to, for so long
// that the person can only wonder. Not while its person is being asked: that takes as long as it takes.
func (a *App) stuckConnecting() bool {
	return (a.connecting || a.reconnecting) && a.conn == nil && a.askingCode == "" && a.trail.Waiting() >= connectStuck
}

// connectionFeedbackLink is the small way out under a connection that failed or never comes up. It
// reports nothing by itself: it opens 反馈 with how the connection went filled in, to read and send.
func (a *App) connectionFeedbackLink(c *ui.Context, key string) {
	if macLink(c, key, tr("仍有问题？反馈给我们")) {
		a.openConnectionFeedback()
	}
}

// renderFailedFeedback is that way out on a list whose row says why its computer couldn't be connected
// to, and in a narrow window also while one never comes up.
func (a *App) renderFailedFeedback(c *ui.Context) {
	failed := a.failedPuzzling && a.failedMsg != "" && !a.connecting && a.conn == nil
	if !failed && !a.stuckConnecting() {
		return
	}
	what := tr("刚才没连上。")
	if !failed {
		what = tr("比平时慢，还在试")
	}
	ui.Row(c).FillWidth().Padding(0, 4).Gap(4).AlignItems(ui.Center).Children(func() {
		ui.Text(c, what).FontSize(12.5).TextColor(c.Theme().TextMuted)
		a.connectionFeedbackLink(c, "fb-failed")
	})
}

func (a *App) openConnectionFeedback() {
	what := tr("连不上电脑。")
	if a.connecting || a.reconnecting {
		what = tr("一直在连接，连不上电脑。")
	}
	if a.fbMessage == "" {
		a.fbMessage = what
	}
	a.fbCategory, a.fbSent, a.fbErr = 0, false, ""
	a.fbReport = a.trail.Report(tr, tailnet.Current().State == tailnet.StateRunning)
	a.fbWithReport = a.fbReport != ""
	a.OpenPreferences()
	a.prefsSub = "feedback"
}

// renderFeedbackReport shows how the connection went as it is sent, and the switch that leaves it out.
func (a *App) renderFeedbackReport(c *ui.Context) {
	if a.fbReport == "" {
		return
	}
	t := c.Theme()
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tr("附上这次连接的经过")).FontSize(12.5).FontWeight(500).Grow(1).MinWidth(0)
			macSwitch(c.Key("fb-report"), &a.fbWithReport).Label(tr("附上这次连接的经过"))
		})
		if a.fbWithReport {
			ui.Column(c).FillWidth().Padding(10, 12).Radius(8).Background(t.Text.Alpha(0.05)).Children(func() {
				ui.Text(c, a.fbReport).FontSize(12).LineHeight(1.5).TextColor(t.TextMuted)
			})
		}
		ui.Text(c, tr("经过里没有电脑名和地址，屏幕上的内容也不会发送。")).FontSize(12).TextColor(t.TextMuted)
	})
}

// feedbackText is what is sent as the message: the person's words, then how the connection went.
func (a *App) feedbackText() string {
	if a.fbReport == "" || !a.fbWithReport {
		return a.fbMessage
	}
	return a.fbMessage + "\n\n—— " + tr("连接经过") + " ——\n" + a.fbReport
}
