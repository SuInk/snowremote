package clientconn

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"anyremote/internal/auth"
	"anyremote/internal/devicegroup"
	"anyremote/internal/securechan"
)

func TestRaceTransportDNS(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	live := ln.Addr().String()
	const stale = "127.0.0.1:0"
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	opts := RaceOptions{ExpectedHostID: "0123456789abcdef"}
	stopped := make(chan struct{})
	opts.Resolve = func(ctx context.Context) string {
		defer close(stopped)
		<-ctx.Done()
		return ""
	}
	ep, pre := RaceTransport(ctx, []string{live}, opts)
	defer pre.Close()
	if ep != live || pre == nil || ctx.Err() != nil {
		t.Fatal("a slow DNS lookup blocked the known address")
	}
	select {
	case <-stopped:
	case <-ctx.Done():
		t.Fatal("lost lookup was never canceled")
	}
	opts.Resolve = func(context.Context) string { return live }
	ep, pre = RaceTransport(ctx, []string{stale}, opts)
	defer pre.Close()
	if ep != live || pre == nil {
		t.Fatal("updated address did not join the race")
	}
	opts.Resolve = func(context.Context) string { return "" }
	ep, pre = RaceTransport(ctx, []string{stale}, opts)
	defer pre.Close()
	if ep != stale || pre != nil {
		t.Fatalf("DNS miss displaced the saved address: %q", ep)
	}
}

func TestRaceTransportDirect(t *testing.T) {
	host, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	id := host.Identity().DeviceID
	store, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name      string
		target    string
		waitRelay bool
	}{
		{"fast direct avoids relay", id, false},
		{"failed relay leaves direct running", id, true},
		{"foreign relay ignored", "fedcba9876543210", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			var calls atomic.Int32
			started := make(chan struct{})
			group := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if calls.Add(1) == 1 {
					close(started)
				}
				w.WriteHeader(http.StatusServiceUnavailable)
			}))
			defer group.Close()
			t.Setenv("ANYREMOTE_GROUP_URL", group.URL)
			upgrader := websocket.Upgrader{}
			var upgrades atomic.Int32
			direct := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.waitRelay {
					select {
					case <-started:
					case <-ctx.Done():
						return
					}
				}
				upgrades.Add(1)
				ws, err := upgrader.Upgrade(w, r, nil)
				if err == nil {
					defer ws.Close()
					if tc.target == id {
						if sec, err := securechan.Server(ws, host.Identity(), time.Second); err == nil {
							_ = sec.WriteMessage(websocket.TextMessage, []byte("test"))
						}
					} else {
						_ = ws.WriteMessage(websocket.TextMessage, []byte("test"))
					}
				}
			}))
			defer direct.Close()
			addr := direct.Listener.Addr().String()
			began := time.Now()
			ep, p := RaceTransport(ctx, []string{addr, devicegroup.Endpoint(tc.target)}, RaceOptions{ExpectedHostID: id, Store: store})
			defer p.Close()
			if ep != addr || p == nil {
				t.Fatal("expected direct route", ep)
			}
			if err := p.open(ctx, store, 0, 0); err != nil {
				t.Fatal(err)
			}
			read := p.ws.ReadMessage
			if p.sec != nil {
				read = p.sec.ReadMessage
			}
			_, data, err := read()
			if err != nil || string(data) != "test" || upgrades.Load() != 1 {
				t.Fatalf("winning socket was closed or dialed again: %v, %d upgrades", err, upgrades.Load())
			}
			if tc.waitRelay && time.Since(began) < relayDelay {
				t.Fatal("relay started before direct head start elapsed")
			}
			if (calls.Load() != 0) != tc.waitRelay {
				t.Fatalf("unexpected relay calls: %d", calls.Load())
			}
		})
	}
}

func TestRaceCancelPendingUpgrades(t *testing.T) {
	const id = "0123456789abcdef"
	store, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	// Both listeners accept TCP, then stall before switching protocols.
	started, closed := make(chan struct{}, 2), make(chan struct{}, 2)
	stall := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		select {
		case <-r.Context().Done():
			closed <- struct{}{}
		case <-time.After(3 * time.Second):
		}
	})
	direct, group := httptest.NewServer(stall), httptest.NewServer(stall)
	defer direct.Close()
	defer group.Close()
	t.Setenv("ANYREMOTE_GROUP_URL", group.URL)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, p := RaceTransport(ctx, []string{direct.Listener.Addr().String(), devicegroup.Endpoint(id)}, RaceOptions{ExpectedHostID: id, Store: store})
		p.Close()
	}()
	for range 2 {
		select {
		case <-started:
		case <-time.After(2 * time.Second):
			t.Fatal("both upgrades should be pending")
		}
	}
	cancel()
	for _, ch := range []chan struct{}{done, closed, closed} {
		select {
		case <-ch:
		case <-time.After(time.Second):
			t.Fatal("a canceled dial kept a pending connection open")
		}
	}
}

// Each side waits for the other to start. The loser upgrades to WebSocket
// first, then stalls inside TLS. Only the verified winner should see Hello.
func TestRaceVerifiedRoutes(t *testing.T) {
	for _, winner := range []string{"direct", "relay"} {
		t.Run(winner, func(t *testing.T) {
			store, err := auth.LoadOrCreateStore(t.TempDir(), "")
			if err != nil {
				t.Fatal(err)
			}
			host, err := auth.LoadOrCreateStore(t.TempDir(), "")
			if err != nil {
				t.Fatal(err)
			}
			id := host.Identity().DeviceID
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			stalled, closed, hello := make(chan struct{}), make(chan struct{}), make(chan struct{})
			serve := func(route string) *httptest.Server {
				return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					up := websocket.Upgrader{}
					ws, err := up.Upgrade(w, r, nil)
					if err != nil {
						return
					}
					defer ws.Close()
					_ = ws.SetReadDeadline(time.Now().Add(3 * time.Second))
					if route == "relay" {
						var proof any
						if ws.WriteJSON("test nonce") != nil || ws.ReadJSON(&proof) != nil || ws.WriteJSON("ready") != nil {
							return
						}
					}
					if route != winner {
						if _, _, err := ws.ReadMessage(); err != nil {
							return
						}
						close(stalled)
						for {
							if _, _, err := ws.ReadMessage(); err != nil {
								close(closed)
								return
							}
						}
					}
					select {
					case <-ctx.Done():
						return
					case <-stalled:
					}
					sec, err := securechan.Server(ws, host.Identity(), time.Second)
					if err != nil {
						return
					}
					if _, err := sec.ReadHandshake(); err == nil {
						close(hello)
					}
				}))
			}
			direct, group := serve("direct"), serve("relay")
			defer direct.Close()
			defer group.Close()
			t.Setenv("ANYREMOTE_GROUP_URL", group.URL)
			addr, relay := direct.Listener.Addr().String(), devicegroup.Endpoint(id)
			ep, p := RaceTransport(ctx, []string{addr, relay}, RaceOptions{ExpectedHostID: id, Store: store})
			defer p.Close()
			if p == nil || p.sec == nil || (ep == relay) != (winner == "relay") {
				t.Fatalf("wrong route %q", ep)
			}
			select {
			case <-closed:
			case <-ctx.Done():
				t.Fatal("loser still open")
			}
			// The fake host stops after Hello. Repeating TLS here would fail.
			_, _, _ = Connect(ConnectOptions{Context: ctx, ExpectedHostID: id, Store: store, Endpoint: ep, Prepared: p})
			select {
			case <-hello:
			case <-ctx.Done():
				t.Fatal("winning TLS channel was not reused")
			}
		})
	}
}
