package winmic

import (
	"archive/zip"
	"bytes"
	"debug/pe"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestRejectUntrustedPayload(t *testing.T) {
	if _, err := unpack([]byte("not a driver")); err == nil {
		t.Fatal("accepted unknown package")
	}
}
func TestOfficialPackage(t *testing.T) {
	p := filepath.Join("bundle", Name)
	data, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		t.Skip("run go run ./internal/winmic/cmd/prepare to stage the driver")
	}
	if err != nil {
		t.Fatal(err)
	}
	dir, err := unpack(data)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	archive, err := zip.OpenReader(p)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != len(archive.File) {
		t.Fatal("missing package files", err)
	}
	for _, e := range archive.File {
		r, err := e.Open()
		if err != nil {
			t.Fatal(err)
		}
		src, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			t.Fatal(err)
		}
		dst, err := os.ReadFile(filepath.Join(dir, e.Name))
		if err != nil || !bytes.Equal(src, dst) {
			t.Fatalf("modified %q: %v", e.Name, err)
		}
	}
	for name, arch := range map[string]uint16{Installer: pe.IMAGE_FILE_MACHINE_AMD64, "vbaudio_cable64_win10.sys": pe.IMAGE_FILE_MACHINE_AMD64, "vbaudio_cable64arm_win10.sys": pe.IMAGE_FILE_MACHINE_ARM64} {
		f, err := pe.Open(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if f.Machine != arch {
			t.Errorf("wrong machine for %s", name)
		}
		f.Close()
	}
	data[len(data)/2] ^= 1
	if _, err = unpack(data); err == nil {
		t.Fatal("accepted tampered archive")
	}
}
