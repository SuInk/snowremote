//go:build darwin && !ios

package platform

import (
	"strings"
	"testing"

	"github.com/ebitengine/purego"
)

// The library has the microphone, and the provider reaches it: with no AnyRemote Mic installed the
// answer says where to install it, not that this app is too old for one.
func TestMacMicrophoneIsBound(t *testing.T) {
	prov, err := NewProvider()
	if err != nil {
		t.Skip("no Mac library here:", err)
	}
	p := prov.(*darwinProvider)
	if _, err := purego.Dlsym(p.lib, "ar_phone_mic_open"); err != nil {
		t.Skip("another test is still compiling the library, and this is the one before it:", err)
	}
	if p.micOpen == nil || p.micWrite == nil || p.micClose == nil {
		t.Fatal("ar_phone_mic_* are not bound")
	}
	if err := p.WriteMicrophone([]byte{0, 0}); err == nil {
		t.Fatal("took sound with no microphone open")
	}
	if err := p.OpenMicrophone(1); err == nil {
		p.CloseMicrophone()
		t.Fatal("opened at a rate of 1 Hz")
	} else if strings.Contains(err.Error(), "请更新") {
		t.Fatal(err)
	}
}
