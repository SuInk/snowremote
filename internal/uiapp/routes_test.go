package uiapp

import (
	"testing"

	"anyremote/internal/discovery"
	"anyremote/internal/protocol"
)

// A computer found on the network and over Tailscale is one row, reached on the network, whatever
// order the scan found it in.
func TestBestRoutesPrefersTheNetwork(t *testing.T) {
	lan := discovery.DiscoveredHost{Host: protocol.HostInfo{HostID: "miku"}, Endpoint: "192.168.1.5:7890", Source: "lan"}
	ts := discovery.DiscoveredHost{Host: protocol.HostInfo{HostID: "miku"}, Endpoint: "100.64.0.5:7890", Source: "tailscale"}
	other := discovery.DiscoveredHost{Host: protocol.HostInfo{HostID: "box"}, Endpoint: "100.64.0.9:7890", Source: "tailscale"}
	for _, found := range [][]discovery.DiscoveredHost{{lan, ts, other}, {ts, lan, other}, {ts, other, lan}} {
		got := bestRoutes(found)
		if len(got) != 2 {
			t.Fatalf("%d rows from %v", len(got), found)
		}
		for _, dh := range got {
			if dh.Host.HostID == "miku" && dh.Endpoint != lan.Endpoint {
				t.Fatalf("miku reached at %s, want the network's %s", dh.Endpoint, lan.Endpoint)
			}
		}
	}
}
