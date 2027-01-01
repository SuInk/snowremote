package uiapp

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/platform"
)

// fakeAdmin stands in for the system: its state, and what Windows' prompt is answered with.
type fakeAdmin struct {
	state atomic.Int32
	fail  atomic.Value // error
	calls atomic.Int32
}

func (f *fakeAdmin) install(t *testing.T) {
	was, wasSet := adminControl, setAdminControl
	t.Cleanup(func() { adminControl, setAdminControl = was, wasSet })
	adminControl = func() platform.AdminState { return platform.AdminState(f.state.Load()) }
	setAdminControl = func(on bool) error {
		f.calls.Add(1)
		if err, _ := f.fail.Load().(error); err != nil {
			return err
		}
		f.state.Store(int32(platform.AdminOff))
		if on {
			f.state.Store(int32(platform.AdminOn))
		}
		return nil
	}
}

func adminApp(t *testing.T) (*App, *ui.Tester) {
	app, err := New(Options{ConfigDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.cleanup)
	return app, ui.NewTesterWith(app.View, 1100, 720, ui.TesterOptions{Dark: true})
}

// TestAdminAsk: the question of the first time turns it on, or is closed, and doesn't come back.
func TestAdminAsk(t *testing.T) {
	const asks = "允许远程控制管理员窗口与锁屏？"
	for _, yes := range []bool{true, false} {
		f := &fakeAdmin{}
		f.state.Store(int32(platform.AdminOff))
		f.install(t)
		app, tt := adminApp(t)
		app.admin.ask = true
		if !pump(t, tt, 3*time.Second, func() bool { return tt.HasText(asks) }) {
			t.Fatal("not asked")
		}
		snap(t, tt, "admin-ask.png")
		button := "不开启"
		if yes {
			button = "开启"
		}
		if err := tt.Click(button); err != nil {
			t.Fatal(err)
		}
		if !pump(t, tt, 3*time.Second, func() bool { return !tt.HasText(asks) && (app.admin.state == platform.AdminOn) == yes }) {
			t.Fatalf("yes=%v: still asked, or state %v", yes, app.admin.state)
		}
		if !app.settings.AdminAsked || (f.calls.Load() == 1) != yes {
			t.Errorf("yes=%v: answered %v, asked Windows %d times", yes, app.settings.AdminAsked, f.calls.Load())
		}
	}
}

// TestAdminSetting: the switch follows the system, says when it broke, and isn't there without it.
func TestAdminSetting(t *testing.T) {
	const title = "控制管理员窗口和锁屏"
	f := &fakeAdmin{}
	f.state.Store(int32(platform.AdminOff))
	f.install(t)
	app, tt := adminApp(t)
	app.OpenPreferences()
	app.prefsSub = "host"
	if !pump(t, tt, 3*time.Second, func() bool { return tt.HasText(title) }) {
		t.Fatalf("no switch: %v", tt.Texts())
	}
	snap(t, tt, "admin-setting.png")
	f.fail.Store(platform.ErrAdminDeclined)
	app.turnAdmin(true)
	if !pump(t, tt, 3*time.Second, func() bool { return f.calls.Load() == 1 && !app.admin.busy }) || app.admin.err != "" || app.admin.state != platform.AdminOff {
		t.Errorf("declined: %+v", app.admin)
	}
	f.state.Store(int32(platform.AdminBroken))
	app.admin.read = time.Time{}
	if !pump(t, tt, 3*time.Second, func() bool { return tt.HasText("授权未生效，请重新开启并确认授权。") }) {
		t.Error("it doesn't say that it broke")
	}
	f.state.Store(int32(platform.AdminUnsupported))
	app.admin.read = time.Time{}
	if !pump(t, tt, 3*time.Second, func() bool { return !tt.HasText(title) }) {
		t.Error("a switch on a system without it")
	}
}

func TestAdminServiceUpdateForConsoleLogin(t *testing.T) {
	f := &fakeAdmin{}
	f.state.Store(int32(platform.AdminUpdate))
	f.install(t)
	app, tt := adminApp(t)
	app.OpenPreferences()
	app.prefsSub = "host"
	const update = "更新服务"
	if !pump(t, tt, 3*time.Second, func() bool { return tt.HasText(update) }) || f.calls.Load() != 0 {
		t.Fatal("upgrade must be visible and wait for authorization")
	}
	snap(t, tt, "console-upgrade.png")
	if err := tt.Click(update); err != nil {
		t.Fatal(err)
	}
	if !pump(t, tt, 3*time.Second, func() bool { return app.admin.state == platform.AdminOn && !tt.HasText(update) }) || f.calls.Load() != 1 {
		t.Fatalf("update: %+v", app.admin)
	}
}

func TestAdminOfferRDPUpgradeOnce(t *testing.T) {
	for _, accept := range []bool{false, true} {
		f := &fakeAdmin{}
		f.state.Store(int32(platform.AdminUpdate))
		f.install(t)
		app, tt := adminApp(t)
		app.settings.AdminAsked = true
		app.admin.state = platform.AdminUpdate
		app.offerAdminControl()
		button := "暂不更新"
		if accept {
			button = "更新服务"
		}
		if !pump(t, tt, 3*time.Second, func() bool { return tt.HasText(button) }) || f.calls.Load() != 0 {
			t.Fatal("expected an explicit service update offer")
		}
		if err := tt.Click(button); err != nil {
			t.Fatal(err)
		}
		if !pump(t, tt, 3*time.Second, func() bool { return !app.admin.ask && !app.admin.busy }) ||
			!app.settings.AdminRDPUpdateAsked || (f.calls.Load() == 1) != accept {
			t.Fatalf("accept=%v: %+v, calls=%d", accept, app.admin, f.calls.Load())
		}
		app.offerAdminControl()
		if app.admin.ask {
			t.Fatal("repeated service update offer")
		}
	}
}

func TestBlockedInputOffersLocalRepairAfterFirstRun(t *testing.T) {
	f := &fakeAdmin{}
	f.state.Store(int32(platform.AdminBroken))
	f.install(t)
	app, tt := adminApp(t)
	app.settings.AdminAsked = true
	for _, action := range []string{"稍后", "重新授权"} {
		app.noteBlockedInput()
		if !pump(t, tt, 3*time.Second, func() bool { return tt.HasText("Windows 阻止了远程操作") && tt.HasText("重新授权") }) {
			t.Fatal("missing local repair prompt")
		}
		if f.calls.Load() != 0 {
			t.Fatal("a reminder must not start elevation")
		}
		if err := tt.Click(action); err != nil {
			t.Fatal(err)
		}
		if !pump(t, tt, 3*time.Second, func() bool { return !app.admin.busy && !app.admin.ask && !app.admin.reminder }) {
			t.Fatal("dialog did not close")
		}
	}
	if f.calls.Load() != 1 || app.admin.state != platform.AdminOn {
		t.Fatal("local confirmation should repair once")
	}
}
