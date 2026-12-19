package mobilecore

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"anyremote/internal/host"
)

// The phone's browser opens 127.0.0.1:<local> and gets the dev server running on the computer.
func TestForwardPortThroughCore(t *testing.T) {
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "11223344", Platform: &fakeMac{}})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()
	web := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "vite ready")
	}))
	defer web.Close()
	webPort := web.Listener.Addr().(*net.TCPAddr).Port

	r := &recorder{}
	c, err := NewCore(t.TempDir(), "iPhone", r)
	if err != nil {
		t.Fatal(err)
	}
	ep := fmt.Sprintf("127.0.0.1:%d", srv.Port())
	trustOn(t, c, ep, "11223344")
	c.Connect(ep)
	deadline := time.Now().Add(15 * time.Second)
	for r.last().Phase != PhaseConnected && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}

	var res ForwardResult
	if err := json.Unmarshal([]byte(c.ForwardPort(webPort)), &res); err != nil || res.Error != "" || res.LocalPort == 0 {
		t.Fatalf("ForwardPort: %+v %v", res, err)
	}
	var again ForwardResult
	_ = json.Unmarshal([]byte(c.ForwardPort(webPort)), &again)
	if again.LocalPort != res.LocalPort {
		t.Fatalf("second forward of the same port made another: %d vs %d", again.LocalPort, res.LocalPort)
	}

	get := func() (string, error) {
		hc := &http.Client{Timeout: 10 * time.Second}
		defer hc.CloseIdleConnections()
		resp, err := hc.Get(res.URL)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		return string(b), err
	}
	if body, err := get(); err != nil || body != "vite ready" {
		t.Fatalf("GET %s: %q %v", res.URL, body, err)
	}

	var list []Forward
	_ = json.Unmarshal([]byte(c.ForwardsJSON()), &list)
	if len(list) != 1 || list[0].RemotePort != webPort || list[0].HostID != srv.HostInfo().HostID {
		t.Fatalf("forwards: %+v", list)
	}

	// Disconnected: a new connection is refused once the wait runs out, not carried anywhere.
	c.Disconnect()
	start := time.Now()
	if _, err := get(); err == nil {
		t.Fatal("forward worked while disconnected")
	}
	if time.Since(start) < waitForConnection-time.Second {
		t.Fatalf("gave up after %v, before the reconnect wait", time.Since(start))
	}

	c.StopForward(res.LocalPort)
	if got := c.ForwardsJSON(); got != "[]" {
		t.Fatalf("after stop: %s", got)
	}
	if conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", res.LocalPort), time.Second); err == nil {
		_ = conn.Close()
		t.Fatal("stopped port still listening")
	}
}
