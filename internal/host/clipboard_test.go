package host_test

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/host"
	"anyremote/internal/protocol"
)

// clipProvider is a computer with a clipboard of its own, so the test leaves the real one alone.
type clipProvider struct {
	mockLockableMacProvider
	mu   sync.Mutex
	text string
	chg  int64
}

func (p *clipProvider) ReadClipboard(last int64) (string, int64, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if last == p.chg || p.text == "" {
		return "", p.chg, false
	}
	return p.text, p.chg, true
}

func (p *clipProvider) WriteClipboard(text string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.text, p.chg = text, p.chg+1
	return nil
}

func (p *clipProvider) get() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.text
}

// Text copied on the phone lands on the computer's clipboard, the phone can ask for what the
// computer copied, too much text is turned away, and with sharing off nothing goes either way.
func TestClipboardBothWays(t *testing.T) {
	plat := &clipProvider{text: "从电脑复制", chg: 1}
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "246810", Platform: plat})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()

	got := make(chan string, 4)
	phone, _ := auth.LoadOrCreateStore(t.TempDir(), "")
	cli, _, err := clientconn.Connect(clientconn.ConnectOptions{
		Endpoint: "127.0.0.1:" + itoa(srv.Port()), PIN: "246810", Store: phone,
		Callbacks: clientconn.Callbacks{OnClipboard: func(s string) { got <- s }},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()

	_ = cli.RequestClipboard()
	select {
	case s := <-got:
		if s != "从电脑复制" {
			t.Fatalf("got %q", s)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no clipboard from the computer")
	}

	_ = cli.SyncClipboard("从手机复制")
	waitFor(t, func() bool { return plat.get() == "从手机复制" })

	if cli.SyncClipboard(strings.Repeat("x", protocol.MaxClipboardText+1)) == nil {
		t.Fatal("too much text was sent")
	}

	srv.SetClipboardSharing(false)
	_ = cli.SyncClipboard("关掉后")
	_ = cli.RequestClipboard()
	select {
	case s := <-got:
		t.Fatalf("sharing off, still got %q", s)
	case <-time.After(500 * time.Millisecond):
	}
	if plat.get() != "从手机复制" {
		t.Fatalf("sharing off, clipboard became %q", plat.get())
	}
}

// Text sent to a phone reaches it, and is what the phone gets when it asks, not what was copied here
// before; copying something here makes that the news again. What the phone sends is told of.
func TestSendText(t *testing.T) {
	plat := &clipProvider{text: "早先复制的", chg: 1}
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "246810", Platform: plat})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	told, online := make(chan string, 4), make(chan string, 4)
	srv.OnTextReceived(func(id, _, text string) { told <- id + " " + text })
	srv.OnDeviceOnline(func(id, _ string) { online <- id })
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()
	got := make(chan string, 4)
	next := func(ch chan string, want string) {
		t.Helper()
		select {
		case s := <-ch:
			if s != want {
				t.Fatalf("got %q, want %q", s, want)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("no %q", want)
		}
	}
	phone, _ := auth.LoadOrCreateStore(t.TempDir(), "")
	id := phone.Identity().DeviceID
	if srv.SendText(id, "x") == nil {
		t.Fatal("sent to a phone that isn't there")
	}
	cli, _, err := clientconn.Connect(clientconn.ConnectOptions{
		Endpoint: "127.0.0.1:" + itoa(srv.Port()), PIN: "246810", Store: phone,
		Callbacks: clientconn.Callbacks{OnClipboard: func(s string) { got <- s }},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()
	next(online, id)
	if err := srv.SendText(id, "发给手机"); err != nil {
		t.Fatal(err)
	}
	next(got, "发给手机")
	_ = cli.RequestClipboard()
	next(got, "发给手机")
	if plat.get() != "早先复制的" {
		t.Fatalf("this computer's clipboard became %q", plat.get())
	}
	_ = plat.WriteClipboard("新复制的")
	_ = cli.RequestClipboard()
	next(got, "新复制的")
	_ = cli.SyncClipboard("手机写的")
	next(told, id+" 手机写的")
	if srv.SendText(id, strings.Repeat("x", protocol.MaxClipboardText+1)) == nil {
		t.Fatal("too much text was sent")
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for i := 0; i < 60; i++ {
		if ok() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("timed out")
}
