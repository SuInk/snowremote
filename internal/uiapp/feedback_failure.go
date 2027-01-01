package uiapp

import (
	"runtime"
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
// reports nothing by itself: it opens an empty form with optional diagnostics.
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
	what := tr("连接未成功。")
	if !failed {
		what = tr("连接耗时较长，正在重试…")
	}
	ui.Row(c).FillWidth().Padding(0, 4).Gap(4).AlignItems(ui.Center).Children(func() {
		ui.Text(c, what).FontSize(12.5).TextColor(c.Theme().TextMuted)
		a.connectionFeedbackLink(c, "fb-failed")
	})
}

func (a *App) openConnectionFeedback() {
	a.fbWithReport = false
	a.fbSent, a.fbErr = false, ""
	a.fbReport = a.trail.Report(tr, tailnet.Current().State == tailnet.StateRunning)
	a.OpenPreferences()
	a.prefsSub = "feedback"
}

func (a *App) renderFeedbackReport(c *ui.Context) {
	ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
		label := tr("提交诊断日志")
		ui.Text(c, label).FontSize(12.5).FontWeight(500).Grow(1).MinWidth(0)
		macSwitch(c.Key("fb-report"), &a.fbWithReport).Label(label)
	})
}

// feedbackText is what is sent as the message: the person's words, then how the connection went.
func (a *App) feedbackText() string {
	if !a.fbWithReport {
		return a.fbMessage
	}
	report := a.fbReport
	if report == "" {
		report = a.trail.Report(tr, tailnet.Current().State == tailnet.StateRunning)
	}
	return a.fbMessage + "\n\n—— " + tr("诊断日志") + " ——\n" + runtime.GOOS + "/" + runtime.GOARCH + " " + runtime.Version() + "\n" + report
}
