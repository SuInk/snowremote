package host

import (
	"context"
	"sync"
	"testing"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
)

// 连接记录: a phone's stay is recorded with how it came and when it left; coming back soon
// continues the record without a second notice; the log outlives the host.
func TestConnectionLog(t *testing.T) {
	dir := t.TempDir()
	srv, err := NewServer(Config{ListenAddr: "127.0.0.1:0", ConfigDir: dir, FixedPIN: "135793"})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var notes []ConnRecord
	srv.OnDeviceConnected(func(r ConnRecord) {
		mu.Lock()
		notes = append(notes, r)
		mu.Unlock()
	})
	phone, _ := auth.LoadOrCreateStore(t.TempDir(), "")
	ep := srv.ln.Addr().String()
	connect := func() *clientconn.Client {
		cli, _, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: ep, PIN: "135793", Store: phone, ForceTCP: true})
		if err != nil {
			t.Fatal(err)
		}
		return cli
	}
	waitFor := func(what string, cond func() bool) {
		t.Helper()
		end := time.Now().Add(3 * time.Second)
		for !cond() {
			if time.Now().After(end) {
				t.Fatalf("%s: %+v", what, srv.ConnectionLog())
			}
			time.Sleep(10 * time.Millisecond)
		}
	}

	cli := connect()
	log := srv.ConnectionLog()
	if len(log) != 1 || log[0].DeviceID != phone.Identity().DeviceID || log[0].Via != "local" || !log[0].End.IsZero() {
		t.Fatalf("after connecting: %+v", log)
	}
	_ = cli.Close()
	waitFor("ends when it leaves", func() bool { l := srv.ConnectionLog(); return len(l) == 1 && !l[0].End.IsZero() })

	cli = connect() // back at once: the same stay
	waitFor("continues", func() bool { l := srv.ConnectionLog(); return len(l) == 1 && l[0].End.IsZero() })
	mu.Lock()
	if len(notes) != 1 {
		t.Fatalf("notices: %d, want 1", len(notes))
	}
	mu.Unlock()
	_ = cli.Close()
	waitFor("ends again", func() bool { return !srv.ConnectionLog()[0].End.IsZero() })
	srv.Shutdown()

	// The next run reads it back.
	srv2, err := NewServer(Config{ListenAddr: "127.0.0.1:0", ConfigDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if l := srv2.ConnectionLog(); len(l) != 1 || l[0].End.IsZero() {
		t.Fatalf("after a restart: %+v", l)
	}
	srv2.ClearConnectionLog()
	if l := srv2.ConnectionLog(); len(l) != 0 {
		t.Fatalf("after clearing: %+v", l)
	}
}

func TestVia(t *testing.T) {
	for remote, want := range map[string]string{
		"100.71.61.107:5000": "tailscale", "192.168.3.9:5000": "lan", "127.0.0.1:1": "local", "8.8.8.8:443": "internet",
	} {
		if got, _ := via(remote); got != want {
			t.Errorf("%s: %s, want %s", remote, got, want)
		}
	}
}
