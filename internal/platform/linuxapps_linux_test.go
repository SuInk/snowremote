//go:build linux && !android

package platform

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestSplitDesktopExec(t *testing.T) {
	got := splitDesktopExec(`"/usr/bin/google-chrome-stable" --new-window %U`)
	want := []string{"/usr/bin/google-chrome-stable", "--new-window"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	got2 := splitDesktopExec(`code --unity-launch %F`)
	want2 := []string{"code", "--unity-launch"}
	if !reflect.DeepEqual(got2, want2) {
		t.Fatalf("got %v, want %v", got2, want2)
	}
}

func TestParseDesktopEntryFile(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "firefox.desktop")
	content := `[Desktop Entry]
Type=Application
Name=Firefox
Name[zh_CN]=火狐浏览器
Exec=/usr/bin/firefox %u
Terminal=false
[Desktop Action new-window]
Name=New Window
Exec=/usr/bin/firefox --new-window
`
	if err := os.WriteFile(good, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	app, ok := parseDesktopEntryFile(good, "firefox")
	if !ok {
		t.Fatal("expected valid desktop entry")
	}
	if app.Name != "火狐浏览器" || app.BundleID != "firefox" || app.Exe != "firefox" || app.Path != good {
		t.Fatalf("unexpected app: %+v", app)
	}

	hidden := filepath.Join(dir, "hidden.desktop")
	if err := os.WriteFile(hidden, []byte("[Desktop Entry]\nType=Application\nName=Hidden\nExec=foo\nNoDisplay=true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, ok := parseDesktopEntryFile(hidden, "hidden"); ok {
		t.Fatal("expected NoDisplay=true entry to be skipped")
	}
}

func TestIsPNGBytes(t *testing.T) {
	if !isPNGBytes([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x00}) {
		t.Fatal("expected valid PNG header")
	}
	if isPNGBytes([]byte("not a png")) {
		t.Fatal("expected invalid PNG header to fail")
	}
}

func TestIsTextCursorName(t *testing.T) {
	for _, name := range []string{"xterm", "text", "ibeam", "Text", "vertical-text"} {
		if !isTextCursorName(name) {
			t.Fatalf("expected %q to be recognized as text cursor", name)
		}
	}
	for _, name := range []string{"", "left_ptr", "hand2", "pointer"} {
		if isTextCursorName(name) {
			t.Fatalf("did not expect %q to be recognized as text cursor", name)
		}
	}
}
