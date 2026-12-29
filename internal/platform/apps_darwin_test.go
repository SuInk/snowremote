//go:build darwin && !ios

package platform

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Use a fresh process so Foundation sees the temporary home before it
// caches NSHomeDirectory. No installed menu bar app or permissions needed.
func TestMacMenuBarApps(t *testing.T) {
	const prefix = "test.anyremote.applist."
	if os.Getenv("ANYREMOTE_APP_LIST_CHILD") == "" {
		home := t.TempDir()
		for name, flags := range map[string]string{
			"Menu":       "<key>LSUIElement</key><true/>",
			"Background": "<key>LSBackgroundOnly</key><true/>",
			"Both":       "<key>LSUIElement</key><true/><key>LSBackgroundOnly</key><string>YES</string>",
		} {
			dir := filepath.Join(home, "Applications", name+".app", "Contents")
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			plist := `<plist version="1.0"><dict><key>CFBundleIdentifier</key><string>` + prefix + name + "</string>" + flags + "</dict></plist>"
			if err := os.WriteFile(filepath.Join(dir, "Info.plist"), []byte(plist), 0644); err != nil {
				t.Fatal(err)
			}
		}
		cmd := exec.Command(os.Args[0], "-test.run=^TestMacMenuBarApps$")
		cmd.Env = append(os.Environ(), "CFFIXED_USER_HOME="+home, "ANYREMOTE_APP_LIST_CHILD=1")
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("app list: %v\n%s", err, output)
		}
		return
	}
	p, err := NewProvider()
	if err != nil {
		t.Fatal(err)
	}
	apps, err := p.(AppLister).InstalledApps()
	if err != nil {
		t.Fatal(err)
	}
	var found []InstalledApp
	for _, a := range apps {
		if strings.HasPrefix(a.BundleID, prefix) {
			found = append(found, a)
		}
	}
	if len(found) != 1 || found[0].BundleID != prefix+"Menu" || found[0].Name != "Menu" {
		t.Fatalf("expected only the menu bar app, got %+v", found)
	}
}
