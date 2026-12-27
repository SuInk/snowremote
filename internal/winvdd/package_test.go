package winvdd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckRejectsCorruptData(t *testing.T) {
	if err := Check("amd64", []byte("corrupt")); err == nil {
		t.Fatal("expected digest mismatch error")
	}
	if err := Check("arm64", []byte("corrupt")); err == nil {
		t.Fatal("expected digest mismatch error")
	}
	if _, err := AssetFor("386"); err == nil {
		t.Fatal("expected unsupported arch error")
	}
}

func TestDefaultSettingsXML(t *testing.T) {
	xml := DefaultSettingsXML()
	for _, want := range []string{"<count>1</count>", "<width>1200</width><height>2600</height>", "<width>1920</width><height>1080</height>"} {
		if !strings.Contains(xml, want) {
			t.Errorf("DefaultSettingsXML missing %q", want)
		}
	}
}

func TestStagedArchives(t *testing.T) {
	for _, a := range Assets {
		data, err := os.ReadFile(filepath.Join("bundle", a.Name))
		if os.IsNotExist(err) {
			t.Skip("run go run ./internal/winvdd/cmd/prepare to stage the driver")
		}
		if err != nil {
			t.Fatal(err)
		}
		dir, err := unpack(a.Arch, data)
		if err != nil {
			t.Fatalf("%s: %v", a.Name, err)
		}
		_ = os.RemoveAll(dir)
	}
}
