package mobilecore

import (
	"context"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"anyremote/internal/host"
)

// The computer refuses the phone on the local network and Tailscale doesn't get through: the phone asks
// there when the person picked the computer, and otherwise says why, never as a network failure that is
// tried again and again.
func TestRefusedThenNoTailscale(t *testing.T) {
	for _, tapped := range []bool{true, false} {
		t.Run(fmt.Sprintf("tapped %v", tapped), func(t *testing.T) {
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
			srv.SetAccess(true, false)
			srv.SetAccountOnly(true)
			srv.SetLANAsking(true)
			srv.SetPairingApprover(func(context.Context, host.PairingRequest) bool { return true })
			dead, err := net.Listen("tcp", "127.0.0.1:0") // answers nobody, like a tailnet that is down
			if err != nil {
				t.Fatal(err)
			}
			gone := dead.Addr().String()
			_ = dead.Close()

			r := &recorder{}
			c, err := NewCore(t.TempDir(), "iPhone", r)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Disconnect()
			c.SetAskToConnect(tapped)
			seq, dctx := c.begin()
			lan := fmt.Sprintf("127.0.0.1:%d", srv.Port())
			go c.dial(dctx, seq, gone, nil, "", lan, nil, false)
			for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
				if p := r.last().Phase; p == PhaseConnected || p == PhaseFailed {
					break
				}
			}
			s := r.last()
			if tapped && s.Phase != PhaseConnected {
				t.Fatalf("not asked at the computer: %+v", s)
			}
			if !tapped && (s.Phase != PhaseFailed || s.ErrorCode != ErrCodeDenied || s.Endpoint != lan || !strings.Contains(s.ErrorMessage, "Tailscale")) {
				t.Fatalf("want a refusal that says why: %+v", s)
			}
		})
	}
}

// The computer picked is restarting, and the address it once had on the local network is another
// computer's now, which refuses the phone: that says nothing of the one picked.
func TestRefusedByAnother(t *testing.T) {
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
	srv.SetAccess(true, false)
	srv.SetAccountOnly(true)
	srv.SetLANAsking(false)
	dead, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	restarting := dead.Addr().String()
	_ = dead.Close()
	there := fmt.Sprintf("127.0.0.1:%d", srv.Port())
	for _, tc := range []struct{ name, expect, addrs, want string }{
		{"another computer, and the picked one away", "0123456789abcdef", there + "," + restarting, ErrCodeNetwork},
		{"only another computer", "0123456789abcdef", there, ErrCodeWrongHost},
		{"the picked one itself", srv.HostInfo().HostID, there, ErrCodeNotOnAccount},
		{"an address typed in", "", there, ErrCodeNotOnAccount},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &recorder{}
			c, err := NewCore(t.TempDir(), "iPhone", r)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Disconnect()
			c.SetAskToConnect(true)
			c.SetExpectedHost(tc.expect)
			c.Connect(tc.addrs)
			for end := time.Now().Add(20 * time.Second); time.Now().Before(end) && r.last().Phase != PhaseFailed; time.Sleep(20 * time.Millisecond) {
			}
			if s := r.last(); s.Phase != PhaseFailed || s.ErrorCode != tc.want {
				t.Fatalf("got %+v, want %s", s, tc.want)
			}
		})
	}
}
