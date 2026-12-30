package uiapp

import (
	"net/http/httptest"
	"testing"
	"time"

	"crypto/ed25519"
	"crypto/rand"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/account"
)

func TestFeedbackPage(t *testing.T) {
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	store := account.NewMemoryStore()
	srv := httptest.NewServer(account.NewAPI(account.NewService(store, account.Config{Issuer: "https://a.example", SigningKey: priv})))
	defer srv.Close()
	app, err := New(Options{ConfigDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	defer app.cleanup()
	app.settings.AccountService = srv.URL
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
	list, _ := store.ListFeedback(t.Context(), "", 10)
	if len(list) != 1 || list[0].Message != "想要深色图标" || list[0].Category != "feature" || list[0].Contact != "a@example.com" || list[0].DeviceID == "" {
		t.Fatalf("arrived as %+v", list)
	}
	if app.fbMessage != "" {
		t.Fatalf("the form keeps %q", app.fbMessage)
	}
}
