package host_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/host"
	"anyremote/internal/protocol"
)

type gestureMac struct {
	fitProvider
	received chan protocol.InputEvent
}

func (m *gestureMac) InjectInput(ev protocol.InputEvent) error {
	m.received <- ev
	return nil
}

func TestGesturesDuringDirectReconnect(t *testing.T) {
	mac := &gestureMac{received: make(chan protocol.InputEvent, 32)}
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "246810", Platform: mac})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()
	store, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	for round := range 2 {
		cli, _, err := clientconn.Connect(clientconn.ConnectOptions{
			Endpoint: fmt.Sprintf("127.0.0.1:%d", srv.Port()), PIN: "246810", Store: store,
		})
		if err != nil {
			t.Fatal(err)
		}
		defer cli.Close()
		// Exercise both startup and handoff from an established direct peer.
		if round == 1 {
			for until := time.Now().Add(4 * time.Second); !cli.IsRTCConnected() && time.Now().Before(until); {
				time.Sleep(20 * time.Millisecond)
			}
			if !cli.IsRTCConnected() {
				t.Log("WebRTC unavailable, exercising fallback during negotiation")
			}
		}
		for i, kind := range []protocol.InputEventKind{
			protocol.InputMouseDown, protocol.InputMouseUp, protocol.InputMouseDown,
			protocol.InputMouseDrag, protocol.InputMouseUp, protocol.InputMouseScroll,
		} {
			if i == 3 {
				cli.RestartDirect()
			}
			ev := protocol.InputEvent{WindowID: fakeDisplay, Kind: kind, RX: float64(i) / 10, RY: 0.5}
			if kind == protocol.InputMouseScroll {
				ev.DeltaY = 42
			}
			if err := cli.SendInput(ev); err != nil {
				t.Fatal(err)
			}
			select {
			case got := <-mac.received:
				if got.Kind != kind || got.WindowID != ev.WindowID || got.RX != ev.RX || got.DeltaY != ev.DeltaY {
					t.Fatalf("connection %d: got %+v, want %+v", round, got, ev)
				}
			case <-time.After(2 * time.Second):
				t.Fatalf("connection %d lost %s", round, kind)
			}
		}
		_ = cli.Close()
	}
}
