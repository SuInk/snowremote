package catalog

import "testing"

func TestExtractXMLPlistString(t *testing.T) {
	xml := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleName</key>
	<string>AnyRemote</string>
	<key>CFBundleIdentifier</key>
	<string>com.google.antigravity</string>
</dict>
</plist>`
	if got := extractXMLPlistString(xml, "CFBundleIdentifier"); got != "com.google.antigravity" {
		t.Fatalf("got %q, want com.google.antigravity", got)
	}
	if got := extractXMLPlistString(xml, "MissingKey"); got != "" {
		t.Fatalf("expected empty for missing key, got %q", got)
	}
}
