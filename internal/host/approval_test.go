package host_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/host"
	"anyremote/internal/protocol"
)

// A device that asks to be allowed gets in when the person at the computer says yes, with both screens
// showing the same digits, and is trusted from then on; a refusal answers ErrPairingDenied; a computer
// with nobody to ask still wants the code.
func TestPairingByApproval(t *testing.T) {
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()
	ep := fmt.Sprintf("127.0.0.1:%d", srv.Port())
	newClient := func() *auth.Store {
		s, err := auth.LoadOrCreateStore(t.TempDir(), "")
		if err != nil {
			t.Fatal(err)
		}
		return s
	}

	// Nobody to ask: the code is wanted, as before.
	if _, _, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: ep, Store: newClient(), AskApproval: true}); !errors.Is(err, clientconn.ErrPINRequired) {
		t.Fatalf("no approver: %v", err)
	}

	answer := true
	var asked host.PairingRequest
	srv.SetPairingApprover(func(_ context.Context, req host.PairingRequest) bool {
		asked = req
		return answer
	})
	phone := newClient()
	var shown string
	cli, _, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: ep, Store: phone, AskApproval: true,
		OnApproval: func(code string, _ protocol.HostInfo) { shown = code }})
	if err != nil {
		t.Fatalf("allowed: %v", err)
	}
	cli.Close()
	if len(shown) != 4 || shown != asked.Code || asked.DeviceID != phone.Identity().DeviceID {
		t.Fatalf("digits: phone %q, computer %+v", shown, asked)
	}
	// Trusted now: no asking, no code.
	asked = host.PairingRequest{}
	cli, _, err = clientconn.Connect(clientconn.ConnectOptions{Endpoint: ep, Store: phone})
	if err != nil || asked.Code != "" {
		t.Fatalf("reconnect: %v (asked %+v)", err, asked)
	}
	cli.Close()

	answer = false
	other := newClient()
	_, _, err = clientconn.Connect(clientconn.ConnectOptions{Endpoint: ep, Store: other, AskApproval: true})
	var denied *clientconn.ErrPairingDenied
	if !errors.As(err, &denied) {
		t.Fatalf("refused: %v", err)
	}
	// Refused lately: not asked again right away; the code is wanted instead.
	asked = host.PairingRequest{}
	if _, _, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: ep, Store: other, AskApproval: true}); !errors.Is(err, clientconn.ErrPINRequired) || asked.Code != "" {
		t.Fatalf("asking again right after a refusal: %v", err)
	}
}
