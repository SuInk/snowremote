package wgnet

import (
	"fmt"
	"io"
	"net/http"
	"testing"
	"time"
)

// Leave an HTTP keep-alive connection open, like a discovery probe does.
// The userspace network delivers traffic addressed to itself locally.
func TestCloseWithIdleProbe(t *testing.T) {
	priv, _ := NewKey()
	_, pub := NewKey()
	cfg := fmt.Sprintf("[Interface]\nPrivateKey=%s\nAddress=10.20.30.1/24\n[Peer]\nPublicKey=%s\nAllowedIPs=10.20.30.0/24\n", priv, pub)
	if err := Start(cfg); err != nil {
		t.Fatal(err)
	}
	defer Stop()
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := Owner(r.RemoteAddr); !ok {
			w.WriteHeader(403)
			return
		}
		w.WriteHeader(200)
	})
	stop := Serve(24946, h)
	defer func() { stop() }()
	transport := &http.Transport{DialContext: Dial}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 2 * time.Second}
	probe := func(want int) {
		t.Helper()
		resp, err := client.Get("http://10.20.30.1:24946/api/v1/info")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if _, err = io.Copy(io.Discard, resp.Body); err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != want {
			t.Fatalf("got %s, want %d", resp.Status, want)
		}
	}
	probe(http.StatusOK)
	stop()
	probe(http.StatusServiceUnavailable)
	stop = Serve(24946, h)
	probe(http.StatusOK)
	previous := stop
	stop = Serve(24946, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	previous() // A stale cleanup must not unregister the replacement.
	probe(http.StatusNoContent)
	Stop()
	if err := Start(cfg); err != nil {
		t.Fatal(err)
	}
	probe(http.StatusNoContent)
}
