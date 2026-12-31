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

// Controllers only see a microphone when both the platform and the provider support it.
func TestMicrophoneAdvertisement(t *testing.T) {
	old := platform.OfferMicrophone
	defer func() { platform.OfferMicrophone = old }()
	platform.OfferMicrophone = false
	s, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "246801", Platform: &lockableMic{}})
	if err != nil {
		t.Fatal(err)
	}
	if s.HostInfo().Microphone {
		t.Fatal("reports a microphone while it is hidden")
	}
	platform.OfferMicrophone = true
	if !s.HostInfo().Microphone {
		t.Fatal("no microphone once it is offered")
	}
}
