package host

import (
	"context"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/clientconn"
	"anyremote/internal/protocol"
)

func TestAdaptiveBitrateLadderTransitions(t *testing.T) {
	abr := newAdaptiveController(true)
	initOpts := abr.CurrentOptions(42, false)
	if initOpts.MaxFPS != 60 || initOpts.MaxWidth != 2880 {
		t.Fatalf("expected a sharp Tier 3 start (60fps 2880px), got %+v", initOpts)
	}

	// Simulate sudden cellular congestion (RTT spikes from 40 to 1500ms) after cooldown
	abr.ObserveAck(40, 0, 42, false)
	abr.lastTierChange = time.Now().Add(-time.Second)
	opts, changed := abr.ObserveAck(1500, 0, 42, false)
	if !changed || opts.MaxFPS != 12 || opts.MaxWidth != 960 || opts.Quality != 40 {
		t.Fatalf("expected rapid downgrade to Tier 0 (960px 12fps Q40), got changed=%v opts=%+v", changed, opts)
	}

	// Simulate sustained recovery on good Wi-Fi (10ms RTT over 15 frames)
	abr.smoothedRTTMs = 10
	abr.lastTierChange = time.Now().Add(-3 * time.Second)
	var upgraded bool
	for i := 0; i < 15; i++ {
		next, ok := abr.ObserveAck(10, 0, 42, false)
		if ok {
			upgraded = true
			if next.MaxWidth <= 960 {
				t.Fatalf("expected step-up from Tier 0, got %+v", next)
			}
			break
		}
	}
	if !upgraded {
		t.Fatal("expected ABR controller to step back up after sustained low RTT")
	}

	// On a LAN it keeps climbing to full Retina resolution.
	for i := 0; i < 200 && abr.tier < len(abrLadder)-1; i++ {
		abr.lastTierChange = time.Now().Add(-3 * time.Second)
		abr.ObserveAck(10, 0, 42, false)
	}
	if top := abr.CurrentOptions(42, false); top.MaxWidth != 3840 || top.Quality != 90 {
		t.Fatalf("expected full Retina top tier on a LAN, got %+v", top)
	}
}

// impairedProxy simulates a high-latency, bandwidth-throttled weak cellular link
// and supports severing all active TCP connections mid-session to test seamless recovery.
type impairedProxy struct {
	ln       net.Listener
	target   string
	latency  time.Duration
	bytesSec int
	mu       sync.Mutex
	conns    []net.Conn
}

func startImpairedProxy(t *testing.T, target string, latency time.Duration, bytesSec int) *impairedProxy {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen proxy: %v", err)
	}
	p := &impairedProxy{
		ln:       ln,
		target:   target,
		latency:  latency,
		bytesSec: bytesSec,
	}
	go func() {
		for {
			cConn, err := ln.Accept()
			if err != nil {
				return
			}
			sConn, err := net.Dial("tcp", target)
			if err != nil {
				_ = cConn.Close()
				continue
			}
			p.mu.Lock()
			p.conns = append(p.conns, cConn, sConn)
			p.mu.Unlock()

			go p.pipeImpaired(cConn, sConn)
			go p.pipeImpaired(sConn, cConn)
		}
	}()
	return p
}

func (p *impairedProxy) pipeImpaired(src, dst net.Conn) {
	defer src.Close()
	defer dst.Close()
	buf := make([]byte, 2048)
	for {
		n, err := src.Read(buf)
		if n > 0 {
			if p.latency > 0 {
				time.Sleep(p.latency)
			}
			if p.bytesSec > 0 {
				time.Sleep(time.Duration(float64(n) / float64(p.bytesSec) * float64(time.Second)))
			}
			if _, werr := dst.Write(buf[:n]); werr != nil {
				return
			}
		}
		if err != nil {
			if err != io.EOF {
				return
			}
			return
		}
	}
}

func (p *impairedProxy) severActiveConnections() {
	p.mu.Lock()
	list := p.conns
	p.conns = nil
	p.mu.Unlock()
	for _, c := range list {
		if tc, ok := c.(*net.TCPConn); ok {
			_ = tc.SetLinger(0)
		}
		_ = c.Close()
	}
}

func (p *impairedProxy) close() {
	p.severActiveConnections()
	_ = p.ln.Close()
}

func TestWeakNetworkThrottledDropAndSeamlessRebind(t *testing.T) {
	srv, err := NewServer(Config{
		ListenAddr: "127.0.0.1:0",
		ConfigDir:  t.TempDir(),
		FixedPIN:   "135790",
		Advertise:  false,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := srv.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	defer srv.Shutdown()

	// 90ms each way (~180ms RTT) + 48 KB/s throttled weak cellular link!
	proxy := startImpairedProxy(t, fmt.Sprintf("127.0.0.1:%d", srv.Port()), 90*time.Millisecond, 48*1024)
	defer proxy.close()

	store, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatalf("LoadOrCreateStore: %v", err)
	}

	snapCh := make(chan protocol.StateSnapshot, 4)
	disconnected := make(chan struct{}, 1)

	cli1, _, err := clientconn.Connect(clientconn.ConnectOptions{
		Endpoint: proxy.ln.Addr().String(),
		PIN:      "135790",
		Store:    store,
		Callbacks: clientconn.Callbacks{
			OnSnapshot: func(s protocol.StateSnapshot) {
				select {
				case snapCh <- s:
				default:
				}
			},
			OnDisconnect: func(err error) {
				select {
				case disconnected <- struct{}{}:
				default:
				}
			},
		},
	})
	if err != nil {
		t.Fatalf("Connect over weak network failed: %v", err)
	}

	if err := cli1.CreateTerm(protocol.TermCreateRequest{Command: "/bin/sh", Cols: 80, Rows: 24}); err != nil {
		t.Fatalf("CreateTerm: %v", err)
	}

	var sid string
	select {
	case s := <-snapCh:
		if len(s.Sessions) > 0 {
			sid = s.Sessions[0].SessionID
		}
	case <-time.After(6 * time.Second):
		t.Fatal("timed out waiting for PTY creation over impaired link")
	}

	termBridge := clientconn.NewResumableTermConn(sid, 80, 24)
	defer termBridge.Close()
	if err := termBridge.Rebind(cli1); err != nil {
		t.Fatalf("initial Rebind: %v", err)
	}

	_, _ = termBridge.Write([]byte("echo BEFORE_DROP_OK\n"))
	expectStreamContains(t, termBridge, "BEFORE_DROP_OK")

	// Violently sever all TCP connections mid-session (simulating elevator / Wi-Fi -> 5G drop)!
	proxy.severActiveConnections()
	select {
	case <-disconnected:
	case <-time.After(5 * time.Second):
		t.Fatal("client did not detect severed weak-network connection")
	}

	// Reconnect passwordlessly over the impaired link and hot-rebind the SAME live terminal pipe!
	cli2, _, err := clientconn.Connect(clientconn.ConnectOptions{
		Endpoint: proxy.ln.Addr().String(),
		Store:    store,
	})
	if err != nil {
		t.Fatalf("Seamless reconnect over weak network failed: %v", err)
	}
	defer cli2.Close()

	if err := termBridge.Rebind(cli2); err != nil {
		t.Fatalf("seamless Rebind to cli2 failed: %v", err)
	}

	_, _ = termBridge.Write([]byte("echo AFTER_SEAMLESS_REBIND_OK\n"))
	expectStreamContains(t, termBridge, "AFTER_SEAMLESS_REBIND_OK")
}

func expectStreamContains(t *testing.T, r io.Reader, needle string) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		var sb strings.Builder
		buf := make([]byte, 2048)
		for {
			n, err := r.Read(buf)
			if n > 0 {
				sb.Write(buf[:n])
				if strings.Contains(sb.String(), needle) {
					close(done)
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	select {
	case <-done:
	case <-time.After(8 * time.Second):
		t.Fatalf("timed out waiting for %q over weak-network stream", needle)
	}
}
