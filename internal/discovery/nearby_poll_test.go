package discovery

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

type nearbyTransport func(*http.Request) (*http.Response, error)

func (f nearbyTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestLocalFirstNearby(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		s := NewScanner()
		calls := 0
		client := &http.Client{Transport: nearbyTransport(func(*http.Request) (*http.Response, error) {
			calls++
			return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader(""))}, nil
		})}
		go s.pollNearby(ctx, client, "https://example.invalid", make(chan []string))
		check := func(d time.Duration, want int) {
			t.Helper()
			time.Sleep(d)
			synctest.Wait()
			if calls != want {
				t.Fatalf("got %d requests, want %d", calls, want)
			}
		}
		check(2*time.Second, 0)
		s.Upsert(DiscoveredHost{Source: "lan", Endpoint: "192.0.2.12:24947"})
		check(10*time.Second, 0)
		// The local peer ages out. Even failed requests must respect the cooldown.
		check(8*time.Second, 1)
		check(58*time.Second, 1)
		check(2*time.Second, 2)
	})
}

func TestNearbyIgnoresSelfAndOverlay(t *testing.T) {
	s := NewScanner()
	for _, h := range []DiscoveredHost{
		{Source: "tailscale", Endpoint: "100.64.0.1:24947"},
		{Source: "lan", Endpoint: "127.0.0.1:24947"},
		{Source: "lan", Endpoint: "192.0.2.1:24947"},
	} {
		s.Upsert(h)
		if s.hasLANPeer(time.Now(), []string{"192.0.2.1"}) {
			t.Fatalf("unexpected peer %v", h)
		}
	}
}

func TestNearbyRefreshWithPersistentPeer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		s := NewScanner()
		updates := make(chan []string, 1)
		client := &http.Client{Transport: nearbyTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"endpoints":["192.168.2.3:24947"]}`))}, nil
		})}
		go s.pollNearby(ctx, client, "https://example.invalid", updates)
		for i := 0; i < 30; i++ {
			s.Upsert(DiscoveredHost{Source: "lan", Endpoint: "192.0.2.12:24947"})
			time.Sleep(10 * time.Second)
			synctest.Wait()
			if len(updates) > 0 {
				t.Fatal("unexpected public lookup while LAN discovery is working")
			}
		}
		time.Sleep(lanProbeInterval)
		synctest.Wait()
		select {
		case eps := <-updates:
			if len(eps) != 1 || eps[0] != "192.168.2.3:24947" {
				t.Fatalf("unexpected candidates: %v", eps)
			}
		default:
			t.Fatal("missing periodic refresh for mixed networks")
		}
	})
}
