package discovery

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"anyremote/internal/protocol"
)

func TestSavedTailnetPortMigration(t *testing.T) {
	got := KnownEndpoints("100.64.1.2:7890,100.64.1.2:24946,100.66.1.3:54321,192.168.1.2:7890,0123456789abcdef.group.invalid:7890,0123456789abcdef.group.invalid:24946")
	want := []string{"100.64.1.2:24946", "100.64.1.2:7890", "100.66.1.3:54321", "192.168.1.2:7890"}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestKnownAddressIsFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(protocol.HostInfo{HostID: "mac", Hostname: "Mac"})
	}))
	defer srv.Close()
	ep := strings.TrimPrefix(srv.URL, "http://")
	s := NewScanner()
	s.SetKnown([]string{"127.0.0.1:1", ep})
	changes, stop := s.Subscribe()
	defer stop()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go s.pollKnown(ctx)
	select {
	case <-changes:
	case <-time.After(5 * time.Second):
		t.Fatal("a computer answering at a known address was not found")
	}
	l := s.List()
	if len(l) != 1 || l[0].Host.HostID != "mac" || l[0].Endpoint != ep || l[0].Source != "lan" {
		t.Fatalf("got %+v", l)
	}
}

func TestKnownLeavesAloneWhatIsFoundOtherwise(t *testing.T) {
	s := NewScanner()
	s.SetKnown([]string{"192.168.1.5:7777", "100.100.1.1:7777"})
	s.Upsert(DiscoveredHost{Host: protocol.HostInfo{HostID: "mac"}, Endpoint: "192.168.1.5:7777", Source: "lan"})
	if got := s.knownToAsk(time.Now()); !slices.Equal(got, []string{"100.100.1.1:7777"}) {
		t.Fatalf("asks %v", got)
	}
	if got := s.knownToAsk(time.Now().Add(time.Minute)); len(got) != 2 {
		t.Fatalf("gone from the network, asks %v", got)
	}
}

func TestAddressSource(t *testing.T) {
	for ep, want := range map[string]string{
		"100.101.2.3:7777": "tailscale", "[fd7a:115c:a1e0::1]:7777": "tailscale", "mac.tail1.ts.net:7777": "tailscale",
		"192.168.1.5:7777": "lan", "100.10.2.3:7777": "lan",
	} {
		if got := addressSource(ep); got != want {
			t.Errorf("%s: %s, want %s", ep, got, want)
		}
	}
}
