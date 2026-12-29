package host_test

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"tailscale.com/net/memnet"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/host"
)

// Even a client that misses the disconnect notice must not silently come back.
// Use real WebSockets over an in-memory link so the test needs no open ports.
func TestDisconnectClientStopsAutomaticResume(t *testing.T) {
	srv, err := host.NewServer(host.Config{ConfigDir: t.TempDir(), FixedPIN: "246810", Platform: &fitProvider{}})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()
	const endpoint = "127.0.0.1:8090"
	ln := memnet.Listen(endpoint)
	hs := &http.Server{Handler: http.HandlerFunc(srv.ServeWS)}
	go func() { _ = hs.Serve(ln) }()
	defer hs.Close()

	device := func() clientconn.ConnectOptions {
		t.Helper()
		store, err := auth.LoadOrCreateStore(t.TempDir(), "")
		if err != nil {
			t.Fatal(err)
		}
		return clientconn.ConnectOptions{Store: store, Endpoint: endpoint, ForceTCP: true, PIN: "246810"}
	}
	dial := func(opts clientconn.ConnectOptions, want error) memnet.Conn {
		t.Helper()
		conn, err := ln.Dial(t.Context(), "tcp", endpoint)
		if err != nil {
			t.Fatal(err)
		}
		opts.PreDialedConn = conn
		cli, _, err := clientconn.Connect(opts)
		if cli != nil {
			t.Cleanup(func() { _ = cli.Close() })
		}
		if !errors.Is(err, want) {
			t.Fatalf("dial: %v, want %v", err, want)
		}
		return conn.(memnet.Conn)
	}
	phone, other := device(), device()
	lost := make(chan error, 2)
	phone.Callbacks.OnDisconnect = func(err error) { lost <- err }
	dial(phone, nil)
	phone.PIN = ""
	dial(phone, nil) // a second viewer with the same identity
	dial(other, nil)
	if got := srv.DisconnectClient(phone.Store.Identity().DeviceID); got != 2 {
		t.Fatalf("closed %d connections, want both of the phone's", got)
	}
	for range 2 {
		select {
		case err := <-lost:
			if !errors.Is(err, clientconn.ErrHostDisconnected) {
				t.Fatalf("manual disconnect reported as %v", err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("no disconnect notice")
		}
	}
	phone.Callbacks = clientconn.Callbacks{}
	dial(phone, clientconn.ErrHostDisconnected)
	phone.Peek, phone.UserInitiated = true, true
	dial(phone, clientconn.ErrHostDisconnected)
	waitUntil(t, "only the other device remains", func() bool {
		cl := srv.ActiveClients()
		return len(cl) == 1 && cl[0].DeviceID == other.Store.Identity().DeviceID
	})

	phone.Peek = false
	link := dial(phone, nil) // picked again, still trusted, no PIN
	_ = link.Close()
	phone.UserInitiated = false
	link = dial(phone, nil) // normal automatic reconnect works again

	// Block the pipe carrying the notice. The host must still end the session
	// promptly and refuse the next automatic attempt.
	if err := link.SetReadBlock(true); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	srv.DisconnectClient(phone.Store.Identity().DeviceID)
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("stalled viewer delayed disconnect by %s", elapsed)
	}
	dial(phone, clientconn.ErrHostDisconnected)

	// A notification action can also end the connection before its hello ack.
	srv.OnDeviceConnected(func(r host.ConnRecord) { srv.DisconnectClient(r.DeviceID) })
	newDevice := device()
	dial(newDevice, clientconn.ErrHostDisconnected)
	waitUntil(t, "connection log closed", func() bool {
		for _, r := range srv.ConnectionLog() {
			if r.DeviceID == newDevice.Store.Identity().DeviceID {
				return !r.End.IsZero()
			}
		}
		return false
	})
}
