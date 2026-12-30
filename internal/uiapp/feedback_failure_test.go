package uiapp

import (
	"net"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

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
	if a.fbMessage != "一直在连接，连不上电脑。" || a.fbReport == "" {
		t.Fatalf("message %q, report %q", a.fbMessage, a.fbReport)
	}
}
