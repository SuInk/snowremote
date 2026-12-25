//go:build windows

package winmic

import (
	"os"
	"path/filepath"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// This does not request elevation, launch setup or alter any audio device.
func TestBundledSetupSignature(t *testing.T) {
	if !Bundled() {
		t.Skip("driver not staged")
	}
	if unsafe.Sizeof(shellExecuteInfo{}) != 112 {
		t.Fatalf("wrong SHELLEXECUTEINFOW size: %d", unsafe.Sizeof(shellExecuteInfo{}))
	}
	data, err := payload.ReadFile("bundle/" + Name)
	if err != nil {
		t.Fatal(err)
	}
	dir, err := unpack(data)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	path, err := windows.UTF16PtrFromString(filepath.Join(dir, Installer))
	if err != nil {
		t.Fatal(err)
	}
	if err = verifySignature(path); err != nil {
		t.Fatal(err)
	}
}
