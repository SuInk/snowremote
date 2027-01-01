package uiapp

import (
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// A computer that can't be reached: 反馈 is one click away with optional logs, asks for no
// address, and says nothing of whose computer it is.
func TestFeedbackFromAFailure(t *testing.T) {
	for _, width := range []int{1280, 420} {
		received, service := feedbackService(t)
		dead, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		ep := dead.Addr().String()
		_ = dead.Close()
		a, err := New(Options{ConfigDir: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		defer a.cleanup()
		a.settings.AccountService = service
		tt := ui.NewTesterWith(a.View, width, 820, ui.TesterOptions{})
		tt.Frame()
		if tt.HasText("仍有问题？反馈给我们") {
			t.Fatal("offered with nothing wrong")
		}
		a.page = navDevices
		a.connectToEndpoint(ep)
		if !pump(t, tt, 10*time.Second, func() bool { return tt.HasText("仍有问题？反馈给我们") }) {
			t.Fatalf("width %v, not offered: %q %v", width, a.failedMsg, tt.Texts())
		}
		snap(t, tt, fmt.Sprintf("feedback_failed_%d.png", width))
		if err := tt.Click("仍有问题？反馈给我们"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		tt.Frame()
		if a.page != navPreferences || a.prefsSub != "feedback" || a.fbMessage != "" || a.fbWithReport || !tt.HasText("提交诊断日志") || !strings.Contains(a.fbReport, "SnowRemote 没在运行") || !tt.HasText("联系方式（选填）") {
			t.Fatalf("page %v %q, message %q, report %q, %v", a.page, a.prefsSub, a.fbMessage, a.fbReport, tt.Texts())
		}
		a.fbWithReport = true
		tt.Frame()
		if tt.HasText(a.fbReport) || strings.Contains(strings.Join(tt.Texts(), " "), "SnowRemote 没在运行") {
			t.Fatal("log preview visible")
		}
		a.fbMessage = "点连接后失败"
		snap(t, tt, fmt.Sprintf("feedback_report_%d.png", width))
		if err := tt.Click("提交反馈"); err != nil {
			t.Fatal(err)
		}
		if !pump(t, tt, 5*time.Second, func() bool { return tt.HasText("感谢你的反馈！") }) {
			t.Fatalf("not sent: %q", a.fbErr)
		}
		select {
		case f := <-received:
			if f.Category != "bug" || !strings.HasPrefix(f.Message, "点连接后失败\n\n—— 诊断日志 ——\n") || !strings.Contains(f.Message, "try=1") || strings.Contains(f.Message, "127.0.0.1") {
				t.Fatalf("arrived as %+v", f)
			}
		default:
			t.Fatal("feedback request missing")
		}
		if a.fbReport != "" {
			t.Fatal("the next feedback would carry this report")
		}
	}
}

// Left out with its switch, the report isn't sent; and one that says no says what to do, not 反馈.
func TestFeedbackReportIsTheirs(t *testing.T) {
	a, err := New(Options{ConfigDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer a.cleanup()
	a.fbMessage, a.fbReport, a.fbWithReport = "连不上", "还没连上", true
	if got := a.feedbackText(); !strings.HasPrefix(got, "连不上\n") || !strings.HasSuffix(got, "还没连上") {
		t.Fatalf("with it: %q", got)
	}
	a.fbWithReport = false
	if got := a.feedbackText(); got != "连不上" {
		t.Fatalf("without it: %q", got)
	}
	tt := ui.NewTesterWith(a.View, 1280, 820, ui.TesterOptions{})
	a.page, a.failedEP, a.failedMsg = navDevices, "192.168.1.2:7890", "电脑上拒绝了这台设备"
	tt.Frame()
	if tt.HasText("仍有问题？反馈给我们") {
		t.Fatal("offered for a refusal")
	}
}

// Connecting without end has no error to read: 反馈 comes up by itself after a while, unless the
// computer is asking its person.
func TestFeedbackWhenConnectingNeverEnds(t *testing.T) {
	deaf, err := net.Listen("tcp", "127.0.0.1:0") // takes the connection and never says a word
	if err != nil {
		t.Fatal(err)
	}
	defer deaf.Close()
	a, err := New(Options{ConfigDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer a.cleanup()
	tt := ui.NewTesterWith(a.View, 1280, 820, ui.TesterOptions{})
	a.page = navWindows
	a.connectToEndpoint(deaf.Addr().String())
	a.connectingSince = time.Now().Add(-time.Second)
	tt.Frame()
	if a.stuckConnecting() || tt.HasText("仍有问题？反馈给我们") {
		t.Fatal("offered at once")
	}
	a.trail.Backdate(connectStuck)
	tt.Frame()
	if !a.connecting || !tt.HasText("仍有问题？反馈给我们") {
		t.Fatalf("not offered, connecting %v: %v", a.connecting, tt.Texts())
	}
	snap(t, tt, "feedback_stuck.png")
	a.askingCode = "123456"
	if a.stuckConnecting() {
		t.Fatal("offered while the computer asks its person")
	}
	a.askingCode = ""
	a.openConnectionFeedback()
	if a.fbMessage != "" || a.fbWithReport || a.fbReport == "" {
		t.Fatalf("message %q, report %q", a.fbMessage, a.fbReport)
	}
}
