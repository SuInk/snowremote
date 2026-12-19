package host

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
)

// The phone opens a web page the computer serves to itself on localhost, and gets the computer's
// STUN servers inside the encrypted handshake along with its own.
func TestPortForwarding(t *testing.T) {
	srv, err := NewServer(Config{
		ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "135790",
		ICEServers: []string{"stun:stun.example.invalid:3478"},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()

	// The dev server, on the computer's loopback only.
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "dev server says hi: "+r.URL.Path)
	}))
	defer web.Close()
	webPort := web.Listener.Addr().(*net.TCPAddr).Port

	phone, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	cli, _, err := clientconn.Connect(clientconn.ConnectOptions{
		Endpoint: srv.ln.Addr().String(),
		PIN:      "135790", Store: phone, ForceTCP: true,
		ICEServers: []string{"stun:phone.example.invalid:3478"},
	})
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	defer cli.Close()

	ice := cli.ICEServers()
	if len(ice) != 2 || ice[0].URLs[0] != "stun:stun.example.invalid:3478" {
		t.Fatalf("phone's ICE servers: %+v", ice)
	}
	if ice[1].URLs[0] != "stun:phone.example.invalid:3478" {
		t.Fatalf("phone's own STUN server dropped: %+v", ice)
	}

	// A browser on the phone fetching through a local listener, as mobilecore sets up.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() { _, _ = cli.OpenPort(conn, webPort) }()
		}
	}()
	httpc := &http.Client{Timeout: 10 * time.Second}
	for i := 0; i < 3; i++ { // new connections each time
		resp, err := httpc.Get("http://" + ln.Addr().String() + "/page")
		if err != nil {
			t.Fatalf("GET through the forward: %v", err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if string(body) != "dev server says hi: /page" {
			t.Fatalf("body %q", body)
		}
		httpc.CloseIdleConnections()
	}

	// A port nothing listens on fails with a reason, and nothing is left open.
	dead, _ := net.Listen("tcp", "127.0.0.1:0")
	deadPort := dead.Addr().(*net.TCPAddr).Port
	_ = dead.Close()
	a, b := net.Pipe()
	defer a.Close()
	if _, err := cli.OpenPort(b, deadPort); err == nil {
		t.Fatal("forwarded to a closed port")
	}
}

// The direct path comes up on its own, and comes back after it was taken down.
func TestDirectPathComesBack(t *testing.T) {
	srv, err := NewServer(Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "246801"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()
	phone, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	cli, _, err := clientconn.Connect(clientconn.ConnectOptions{
		Endpoint: net.JoinHostPort("127.0.0.1", strconv.Itoa(srv.Port())), PIN: "246801", Store: phone,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()

	waitRTC := func(what string, want bool) {
		t.Helper()
		deadline := time.Now().Add(20 * time.Second)
		for cli.IsRTCConnected() != want {
			if time.Now().After(deadline) {
				t.Fatalf("%s: direct path connected=%v", what, !want)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	waitRTC("first", true)
	if !cli.IsRTCSealed() {
		t.Fatal("direct path not sealed with the end-to-end keys")
	}
	cli.SetForceTCP(true)
	waitRTC("forced off", false)
	cli.SetForceTCP(false)
	waitRTC("back", true)
	if !cli.IsRTCSealed() {
		t.Fatal("new direct path not sealed")
	}
}
