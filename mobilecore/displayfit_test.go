package mobilecore

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"anyremote/internal/host"
	"anyremote/internal/platform"
	"anyremote/internal/protocol"
)

// fitMac records the display streams asked of it and the shapes they are reshaped to.
type fitMac struct {
	fakeMac
	mu     sync.Mutex
	starts []platform.StreamOptions
	fits   [][2]int
}

type fitStream struct{ m *fitMac }

func (fitStream) Update(platform.StreamOptions) {}
func (s fitStream) SetDisplayFit(w, h int, _ bool) {
	s.m.mu.Lock()
	s.m.fits = append(s.m.fits, [2]int{w, h})
	s.m.mu.Unlock()
}

func (m *fitMac) StartWindowStream(_ context.Context, o platform.StreamOptions, _ func(platform.CapturedFrame)) (platform.StreamController, error) {
	m.mu.Lock()
	m.starts = append(m.starts, o)
	m.mu.Unlock()
	return fitStream{m}, nil
}

func (m *fitMac) seen(done func() bool) bool {
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		m.mu.Lock()
		ok := done()
		m.mu.Unlock()
		if ok {
			return true
		}
	}
	return false
}

// The phone's picture area goes with a whole display's stream, and again when the phone turns.
func TestDisplayFitGoesWithTheStream(t *testing.T) {
	mac := &fitMac{}
	srv, err := host.NewServer(host.Config{ListenAddr: "127.0.0.1:0", ConfigDir: t.TempDir(), FixedPIN: "13572468", Platform: mac})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := srv.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer srv.Shutdown()
	r := &recorder{}
	c, err := NewCore(t.TempDir(), "iPhone", r)
	if err != nil {
		t.Fatal(err)
	}
	ep := fmt.Sprintf("127.0.0.1:%d", srv.Port())
	trustOn(t, c, ep, "13572468")
	c.Connect(ep)
	for deadline := time.Now().Add(10 * time.Second); r.last().Phase != PhaseConnected && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
	if s := r.last(); s.Phase != PhaseConnected {
		t.Fatalf("not connected: %+v", s)
	}

	display := int64(protocol.DisplayStreamFlag | 1)
	c.SetDisplayFit(393, 800)
	c.StartStream(display, 30, 1280, 70, false)
	if !mac.seen(func() bool {
		return len(mac.starts) == 1 && mac.starts[0].FitWidth == 393 && mac.starts[0].FitHeight == 800
	}) {
		t.Fatalf("start: %+v", mac.starts)
	}
	c.SetDisplayFit(852, 340)
	c.UpdateStream(display, 30, 1280, 70, false)
	if !mac.seen(func() bool { return len(mac.fits) == 1 && mac.fits[0] == [2]int{852, 340} }) {
		t.Fatalf("turned: %v", mac.fits)
	}
	c.SetDisplayFit(0, 0)
	c.StartStream(display, 30, 1280, 70, false)
	if !mac.seen(func() bool { return len(mac.starts) == 2 && mac.starts[1].FitWidth == 0 }) {
		t.Fatalf("as it is: %+v", mac.starts)
	}
	c.SetDisplaySize(1440, 900)
	c.StartStream(display, 30, 1280, 70, false)
	if !mac.seen(func() bool {
		return len(mac.starts) == 3 && mac.starts[2].FitWidth == 1440 && mac.starts[2].FitHeight == 900 && mac.starts[2].FitExact
	}) {
		t.Fatalf("a picked size: %+v", mac.starts)
	}
	c.SetDisplayFit(393, 800)
	c.StartStream(display, 30, 1280, 70, false)
	if !mac.seen(func() bool { return len(mac.starts) == 4 && mac.starts[3].FitWidth == 393 && !mac.starts[3].FitExact }) {
		t.Fatalf("a shape again: %+v", mac.starts)
	}
}
