package uiapp

import (
	"fmt"
	"testing"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/protocol"
)

// A phone on no account asks to connect: the window shows its digits, and 允许 lets it in, 不允许 doesn't.
func TestLANAskSheet(t *testing.T) {
	for _, allow := range []bool{true, false} {
		a, srv, tt := macApp(t)
		srv.SetAccess(true, false)
		srv.SetAccountOnly(true)
		srv.SetPairingApprover(a.askLANDevice)
		srv.SetLANAsking(true)
		store, err := auth.LoadOrCreateStore(t.TempDir(), "")
		if err != nil {
			t.Fatal(err)
		}
		store.SetDeviceName("小明的 iPhone")
		code, done := make(chan string, 1), make(chan error, 1)
		go func() {
			cli, _, err := clientconn.Connect(clientconn.ConnectOptions{Endpoint: fmt.Sprintf("127.0.0.1:%d", srv.Port()), Store: store,
				ForceTCP: true, AskApproval: true, OnApproval: func(c string, _ protocol.HostInfo) { code <- c }})
			if cli != nil {
				_ = cli.Close()
			}
			done <- err
		}()
		digits := <-code
		if !pump(t, tt, 3*time.Second, func() bool {
			return tt.HasText("允许“小明的 iPhone”控制这台电脑吗？") && tt.HasText(digits)
		}) {
			t.Fatalf("no question with %s; texts: %v", digits, tt.Texts())
		}
		snap(t, tt, "desktop_lan_ask.png")
		button := "不允许"
		if allow {
			button = "允许"
		}
		if err := tt.Click(button); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if err := <-done; (err == nil) != allow {
			t.Fatalf("%s: %v", button, err)
		}
		if !pump(t, tt, time.Second, func() bool { return !tt.HasText(digits) }) {
			t.Fatal("the question stayed up")
		}
	}
}

// This computer asks to be let in at another: its digits are up, with a way to sign in while on no account.
func TestAskingSheetOffersSignIn(t *testing.T) {
	a, _, tt := macApp(t)
	a.askingCode = "123456"
	const line = "登录 AnyRemote 账号就不用配对码，第一次仍要在那台电脑上点「允许」。"
	if !pump(t, tt, time.Second, func() bool { return tt.HasText("123456") && tt.HasText(line) }) {
		t.Fatalf("no digits or no word about the account; texts: %v", tt.Texts())
	}
	snap(t, tt, "desktop_asking.png")
	a.openSignIn() // what 登录 does
	if !pump(t, tt, time.Second, func() bool { return a.signInOpen && !tt.HasText("123456") }) {
		t.Fatal("the digits are over the sign-in")
	}
	a.signInOpen = false
	if !pump(t, tt, time.Second, func() bool { return tt.HasText("123456") }) {
		t.Fatal("still asked, but the digits didn't come back")
	}
}

func TestAskerName(t *testing.T) {
	if got := askerName(" a\n b "); got != "a b" {
		t.Errorf("%q", got)
	}
}
