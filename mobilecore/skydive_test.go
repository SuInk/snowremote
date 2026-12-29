package mobilecore

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"anyremote/internal/clientconn"
	"anyremote/internal/host"
)

type composerMac struct {
	fakeMac
	calls chan [2]string
}

func (m *composerMac) HasSkydive() bool { return true }
func (m *composerMac) Skydive(action, text string) error {
	if text == "conflict" {
		return errors.New("已有草稿")
	}
	m.calls <- [2]string{action, text}
	return nil
}

// Exercise the mobile method, capability discovery and acknowledgements over
// a real client/host connection, without controlling an installed application.
func TestSkydiveRoundTrip(t *testing.T) {
	mac := &composerMac{calls: make(chan [2]string, 4)}
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "12345678", Platform: mac})
	if err != nil {
		t.Fatal(err)
	}
	if err := srv.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()
	c, err := NewCore(t.TempDir(), "iPhone", nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.Skydive("open", "") == nil {
		t.Fatal("accepted an offline request")
	}
	cli, snap, err := clientconn.Connect(clientconn.ConnectOptions{
		Endpoint: fmt.Sprintf("127.0.0.1:%d", srv.Port()), PIN: "12345678", Store: c.store, ForceTCP: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	if !snap.Host.Skydive {
		t.Fatal("missing Skydive capability")
	}
	c.mu.Lock()
	c.cli = cli
	c.mu.Unlock()
	for _, want := range [][2]string{{"open", ""}, {"send", "读一下这个表格"}, {"stop", ""}} {
		if err := c.Skydive(want[0], want[1]); err != nil {
			t.Fatal(err)
		}
		select {
		case got := <-mac.calls:
			if got != want {
				t.Fatalf("got %v, want %v", got, want)
			}
		default:
			t.Fatalf("missing %v", want)
		}
	}
	if err := c.Skydive("send", "conflict"); err == nil || err.Error() != "已有草稿" {
		t.Fatalf("host feedback: %v", err)
	}
	mac.mu.Lock()
	defer mac.mu.Unlock()
	if len(mac.inputs) != 0 {
		t.Fatal("unexpected desktop input")
	}
}
