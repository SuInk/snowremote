package uiapp

import (
	"os"
	"runtime"
	"slices"
	"testing"
	"time"

	"anyremote/internal/platform"
)

// The rows of 隐私屏保 are those its look uses, and the look is kept across launches.
func TestPrivacyLookSetting(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("only a Mac's screens can be covered")
	}
	app, tt := adminApp(t)
	app.configDir = t.TempDir()
	app.OpenPreferences()
	app.prefsSub = "connections"
	if !pump(t, tt, 3*time.Second, func() bool { return tt.HasText("更新画面") }) {
		t.Fatalf("not offered: %v", tt.Texts())
	}
	words := func() bool { return slices.Contains(tt.Texts(), "文字") }
	if words() {
		t.Error("the updating screen has its own words")
	}
	app.settings.PrivacyStyle = platform.CurtainPicture
	app.settings.PrivacyText = " 正在远程使用 "
	if !pump(t, tt, 3*time.Second, func() bool { return words() && tt.HasText("选择…") }) {
		t.Fatalf("no picture and words to set: %v", tt.Texts())
	}
	snap(t, tt, "privacy-look.png")

	if err := app.setPrivacyPicture([]byte("one"), ".PNG"); err != nil {
		t.Fatal(err)
	}
	first := app.privacyLook().Picture
	if err := app.setPrivacyPicture([]byte("two"), ".jpg"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(first); !os.IsNotExist(err) {
		t.Error("the picture before is left behind")
	}
	again := &App{configDir: app.configDir, settings: loadUserSettings(app.configDir)}
	look := again.privacyLook()
	if look.Style != platform.CurtainPicture || look.Text != "正在远程使用" {
		t.Errorf("kept as %+v", look)
	}
	if raw, _ := os.ReadFile(look.Picture); string(raw) != "two" {
		t.Errorf("the picture is %q", raw)
	}
	again.settings.PrivacyStyle = "from a later version"
	if got := again.privacyLook(); got.Style != platform.CurtainUpdating || got.Picture != "" {
		t.Errorf("an unknown look is %+v", got)
	}
}
