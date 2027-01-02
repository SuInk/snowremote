package host_test

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"math/rand"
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
	img  []byte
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
	p.text, p.img, p.chg = text, nil, p.chg+1
	return nil
}

func (p *clipProvider) ReadClipboardImage(last int64) ([]byte, int64, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if last == p.chg || len(p.img) == 0 {
		return nil, p.chg, false
	}
	return append([]byte(nil), p.img...), p.chg, true
}

func (p *clipProvider) WriteClipboardImage(pngData []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.text, p.img, p.chg = "", append([]byte(nil), pngData...), p.chg+1
	return nil
}

func (p *clipProvider) get() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.text
}

func (p *clipProvider) getImg() []byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]byte(nil), p.img...)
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
		Callbacks: clientconn.Callbacks{OnClipboard: func(s string, chat bool) {
			if chat {
				s = "chat:" + s
			}
			got <- s
		}},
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

	messages := make(chan bool, 4)
	srv.OnTextReceived(func(_, _, _ string, chat bool) { messages <- chat })
	for _, send := range []func(string) error{cli.SyncClipboard, cli.SyncClipboard, cli.SendChatText, cli.SendChatText} {
		if err := send("同一段文字"); err != nil {
			t.Fatal(err)
		}
	}
	for _, want := range []bool{false, true, true} {
		select {
		case chat := <-messages:
			if chat != want {
				t.Fatalf("chat = %v, want %v", chat, want)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("no text from phone")
		}
	}
	if _, change, _ := plat.ReadClipboard(-1); change != 2 {
		t.Fatalf("repeat text rewrote clipboard: change=%d", change)
	}
	srv.OnTextReceived(nil)
	_ = plat.WriteClipboard("新内容")
	_ = cli.SyncClipboard("同一段文字")
	waitFor(t, func() bool { return plat.get() == "同一段文字" })
	if err := srv.SendText(phone.Identity().DeviceID, "回信"); err != nil {
		t.Fatal(err)
	}
	_ = cli.RequestClipboard()
	for _, want := range []string{"chat:回信", "回信"} {
		select {
		case s := <-got:
			if s != want {
				t.Fatalf("got %q, want %q", s, want)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("no reply from computer")
		}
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

func TestClipboardImageBothWays(t *testing.T) {
	hostPNG := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 1, 2, 3, 4}
	clientPNG := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 9, 8, 7, 6}
	plat := &clipProvider{img: hostPNG, chg: 1}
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

	got := make(chan []byte, 4)
	phone, _ := auth.LoadOrCreateStore(t.TempDir(), "")
	cli, _, err := clientconn.Connect(clientconn.ConnectOptions{
		Endpoint: "127.0.0.1:" + itoa(srv.Port()), PIN: "246810", Store: phone,
		Callbacks: clientconn.Callbacks{OnClipboardImage: func(b []byte) { got <- b }},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()

	_ = cli.RequestClipboard()
	select {
	case b := <-got:
		if !bytes.Equal(b, hostPNG) {
			t.Fatalf("got image %x, want %x", b, hostPNG)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no clipboard image from the computer")
	}

	if err := cli.SyncClipboardImage(clientPNG); err != nil {
		t.Fatalf("SyncClipboardImage: %v", err)
	}
	waitFor(t, func() bool { return bytes.Equal(plat.getImg(), clientPNG) })

	_ = cli.SyncClipboardImage(clientPNG)
	_ = cli.RequestClipboard() // ordered after the repeat
	select {
	case <-got:
		if _, change, _ := plat.ReadClipboard(-1); change != 2 {
			t.Fatalf("repeat image rewrote clipboard: change=%d", change)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no reply after the second image")
	}
	if cli.SyncClipboardImage(make([]byte, protocol.MaxClipboardImage+1)) == nil {
		t.Fatal("oversized clipboard image was sent")
	}

	srv.SetClipboardSharing(false)
	_ = cli.SyncClipboardImage(hostPNG)
	_ = cli.RequestClipboard()
	select {
	case b := <-got:
		t.Fatalf("sharing off, still got image %x", b)
	case <-time.After(500 * time.Millisecond):
	}
	if !bytes.Equal(plat.getImg(), clientPNG) {
		t.Fatalf("sharing off, clipboard image changed to %x", plat.getImg())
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

func TestClipboardNegotiatedImages(t *testing.T) {
	im := image.NewNRGBA(image.Rect(0, 0, 320, 320))
	rng := rand.New(rand.NewSource(3))
	makePNG := func() []byte {
		rng.Read(im.Pix)
		var buf bytes.Buffer
		if err := png.Encode(&buf, im); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	hostPNG, clientPNG := makePNG(), makePNG()
	plat := &clipProvider{img: hostPNG, chg: 1}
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

	got := make(chan []byte, 4)
	phone, _ := auth.LoadOrCreateStore(t.TempDir(), "")
	cli, _, err := clientconn.Connect(clientconn.ConnectOptions{
		ClipboardImages: &clientconn.ClipboardImages{}, Endpoint: "127.0.0.1:" + itoa(srv.Port()), PIN: "246810", Store: phone,
		Callbacks: clientconn.Callbacks{OnClipboardImage: func(b []byte) { got <- b }},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer cli.Close()

	_ = cli.RequestClipboard()
	select {
	case b := <-got:
		if !bytes.Equal(b, hostPNG) {
			t.Fatal("wrong host image")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no clipboard image from the computer")
	}

	send := func(data []byte, want bool) {
		t.Helper()
		done := make(chan bool, 1)
		if err := cli.SendClipboardImage(data, func(ok bool) { done <- ok }); err != nil {
			t.Fatal(err)
		}
		select {
		case ok := <-done:
			if ok != want {
				t.Fatalf("received=%v want=%v", ok, want)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("missing acknowledgement")
		}
	}
	send(clientPNG, true)
	srv.SetClipboardSharing(false)
	send(hostPNG, false)
	if !bytes.Equal(plat.getImg(), clientPNG) {
		t.Fatal("wrong clipboard image")
	}
}
