package host_test

import (
	"testing"

	"anyremote/internal/host"
	"anyremote/internal/platform"
)

// lockableMic answers what HostInfo asks of a computer, and has a microphone.
type lockableMic struct {
	mockLockableMacProvider
	platform.MicrophoneOutput
}

func (*lockableMic) CloseMicrophone() {}

// Phones show 说话 only where the host reports a microphone, which it doesn't while that is hidden.
func TestMicrophoneIsHidden(t *testing.T) {
	s, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "246801", Platform: &lockableMic{}})
	if err != nil {
		t.Fatal(err)
	}
	if s.HostInfo().Microphone {
		t.Fatal("reports a microphone while it is hidden")
	}
	platform.OfferMicrophone = true
	defer func() { platform.OfferMicrophone = false }()
	if !s.HostInfo().Microphone {
		t.Fatal("no microphone once it is offered")
	}
}
