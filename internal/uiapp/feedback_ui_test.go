package uiapp

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/account"
)

func feedbackService(t *testing.T) (<-chan account.FeedbackView, string) {
	t.Helper()
	received := make(chan account.FeedbackView, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/feedback" {
			http.NotFound(w, r)
			return
		}
		var feedback account.FeedbackView
		if err := json.NewDecoder(r.Body).Decode(&feedback); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		select {
		case received <- feedback:
		default:
			t.Error("unexpected duplicate feedback")
		}
	}))
	t.Cleanup(srv.Close)
	return received, srv.URL
}

func TestFeedbackPage(t *testing.T) {
	received, service := feedbackService(t)
	app, err := New(Options{ConfigDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer app.cleanup()
	app.settings.AccountService = service
	app.page, app.prefsSub = navPreferences, "feedback"
	tt := ui.NewTesterWith(app.View, 1000, 700, ui.TesterOptions{})
	tt.Frame()
	snap(t, tt, "feedback_1_empty.png")

	app.fbMessage = " \n"
	if err := tt.Click("提交反馈"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !tt.HasText("请填写反馈内容") {
		t.Fatalf("a blank one: %v", tt.Texts())
	}
	for _, contact := range []string{"", "微信 abc", "a@b"} { // signed out, it takes an email address
		app.fbMessage, app.fbContact = "想要深色图标", contact
		if err := tt.Click("提交反馈"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if !tt.HasText("请填写正确的邮箱，方便我们回复你") || app.fbBusy {
			t.Fatalf("contact %q: %v", contact, tt.Texts())
		}
	}
	if !feedbackContactOK("", true) {
		t.Fatal("signed in, it may stay empty")
	}
	app.fbCategory, app.fbMessage, app.fbContact = 1, "想要深色图标", "a@example.com"
	if err := tt.Click("提交反馈"); err != nil {
		t.Fatal(err)
	}
	if !pump(t, tt, 3*time.Second, func() bool { return tt.HasText("感谢你的反馈！") }) {
		t.Fatalf("not sent: %v", tt.Texts())
	}
	snap(t, tt, "feedback_2_sent.png")
	select {
	case f := <-received:
		if f.Message != "想要深色图标" || f.Category != "feature" || f.Contact != "a@example.com" || f.DeviceID == "" || f.AccountID != "" {
			t.Fatalf("arrived as %+v", f)
		}
	default:
		t.Fatal("feedback request missing")
	}
	if app.fbMessage != "" {
		t.Fatalf("the form keeps %q", app.fbMessage)
	}
}

func TestFeedbackLogChoice(t *testing.T) {
	app, err := New(Options{ConfigDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer app.cleanup()
	defer english.Store(english.Load())
	app.page, app.prefsSub = navPreferences, "feedback"
	tt := ui.NewTesterWith(app.View, 420, 820, ui.TesterOptions{})
	for _, label := range []string{"提交诊断日志", "Include diagnostic logs"} {
		english.Store(label == "Include diagnostic logs")
		tt.Frame()
		if !tt.HasText(label) || !tt.HasText(tr("在 GitHub 提交公开 Issue")) || app.fbWithReport {
			t.Fatalf("missing or enabled %q: %v", label, tt.Texts())
		}
		app.fbWithReport = true
		app.fbMessage = "test"
		if app.feedbackText() == app.fbMessage {
			t.Fatal("missing runtime diagnostics")
		}
		app.prefsSub = ""
		tt.Frame()
		app.prefsSub = "feedback"
	}
}
