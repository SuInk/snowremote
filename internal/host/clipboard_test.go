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
