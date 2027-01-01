package host_test

import (
	"errors"
	"strings"
	"testing"

	"anyremote/internal/clientconn"
	"anyremote/internal/devicegroup"
	"anyremote/internal/protocol"
)

// Only a refused, interactive request for the retired approval flow gets
// upgrade guidance. Current controllers still get the ordinary pairing error.
func TestLegacyUpdatePrompt(t *testing.T) {
	srv, ep := startTestHost(t, t.TempDir())
	srv.SetAccess(true, false)
	srv.SetAccountOnly(true)
	srv.SetGroup(devicegroup.State{}, nil)
	phone := newStore(t)
	dial := func(ask, peek bool) error {
		t.Helper()
		cli, _, err := clientconn.Connect(clientconn.ConnectOptions{
			Endpoint: ep, Store: phone, ForceTCP: true,
			AskApproval: ask, UserInitiated: !peek, Peek: peek,
			OnApproval: func(string, protocol.HostInfo) { t.Error("unexpected confirmation code") },
		})
		if cli != nil {
			cli.Close()
		}
		return err
	}
	var denied *clientconn.ErrPairingDenied
	if err := dial(true, false); !errors.As(err, &denied) || denied.Code != protocol.DenyReasonClientUpgrade || !strings.Contains(denied.Reason, "snowremote.com") || strings.Contains(denied.Reason, "TestFlight") || strings.Contains(denied.Reason, "AnyRemote") {
		t.Fatalf("missing upgrade message: %+v (%v)", denied, err)
	}
	for _, tc := range []struct{ ask, peek bool }{{false, false}, {true, true}} {
		var authErr *clientconn.ErrAuthFailed
		if err := dial(tc.ask, tc.peek); !errors.As(err, &authErr) || authErr.Code != protocol.DenyReasonApprovalRequired || strings.Contains(err.Error(), "TestFlight") {
			t.Fatalf("unexpected response to %+v: %v", tc, err)
		}
	}
	if len(srv.TrustedPeers()) != 0 {
		t.Fatal("a rejected request created trust")
	}
	id := phone.Identity()
	srv.SetGroup(devicegroup.State{Connected: true, Devices: []devicegroup.Device{{ID: id.DeviceID, Key: id.PublicKeyBase64()}}}, nil)
	if err := dial(true, false); err != nil {
		t.Fatalf("trusted client was blocked: %v", err)
	}
}
