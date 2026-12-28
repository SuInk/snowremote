package host_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"anyremote/internal/auth"
	"anyremote/internal/host"
	"anyremote/internal/protocol"
	"anyremote/internal/securechan"
)

// A device that asks with the old approval code, or pretends to be that old, never reaches the person.
func TestOldApprovalCodeRefused(t *testing.T) {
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
	srv.SetPairingApprover(func(context.Context, host.PairingRequest) bool { t.Error("asked"); return true })
	s, _ := auth.LoadOrCreateStore(t.TempDir(), "")

	ws, _, err := websocket.DefaultDialer.Dial(fmt.Sprintf("ws://127.0.0.1:%d/ws", srv.Port()), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	id := s.Identity()
	env, _ := protocol.NewEnvelope(protocol.MsgHello, "1", protocol.HelloRequest{DeviceID: id.DeviceID, DeviceName: "old",
		PublicKey: id.PublicKeyBase64(), AskApproval: true})
	sec, err := securechan.Client(ws, s, srv.HostID(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(env)
	if err := sec.WriteMessage(websocket.TextMessage, raw); err != nil {
		t.Fatal(err)
	}
	var got protocol.Envelope
	var e protocol.ErrorPayload
	reply, err := sec.ReadHandshake()
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(reply, &got); err != nil {
		t.Fatal(err)
	}
	if _ = json.Unmarshal(got.Payload, &e); got.Type != protocol.MsgError || e.Code != protocol.ErrCodePairingDenied {
		t.Fatalf("%s %+v", got.Type, e)
	}
}
