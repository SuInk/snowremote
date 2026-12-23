package discovery

import (
	"context"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"anyremote/internal/protocol"
)

// SetKnown gives the addresses computers were reached at before. They are asked too, as some are
// found no other way: over the system's own Tailscale or another VPN on a phone, or on a network that
// passes no broadcasts. Without this such a computer would look offline and still connect.
func (s *Scanner) SetKnown(endpoints []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.known = slices.Clone(endpoints)
}

// knownToAsk is the known addresses that no other way of looking found lately.
func (s *Scanner) knownToAsk(now time.Time) []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	found := map[string]bool{}
	for _, srcs := range s.bySource {
		for src, h := range srcs {
			if src == sourceKnown || now.Sub(h.LastSeen) > knownEvery*3/2 {
				continue
			}
			for _, a := range append([]string{h.Endpoint}, h.Others...) {
				found[a] = true
			}
		}
	}
	var out []string
	for _, ep := range s.known {
		if !found[ep] && !slices.Contains(out, ep) {
			out = append(out, ep)
		}
	}
	return out
}

const (
	sourceKnown = "known"
	knownEvery  = 8 * time.Second
)

func (s *Scanner) pollKnown(ctx context.Context) {
	var mu sync.Mutex
	asking := map[string]bool{}
	silent := map[string]silence{}
	type answer struct {
		info protocol.HostInfo
		at   time.Time
	}
	answers := map[string]answer{}

	ask := func(ep string) {
		info, err := probeHTTPInfo(ctx, ep, overlayProbeTimeout)
		mu.Lock()
		defer mu.Unlock()
		delete(asking, ep)
		if err != nil || info.HostID == "" {
			silent[ep] = silent[ep].again(time.Now())
			return
		}
		delete(silent, ep)
		now := time.Now()
		answers[ep] = answer{info, now}
		// Every address of it that answers, in the order they are known.
		var eps []string
		s.mu.RLock()
		known := s.known
		s.mu.RUnlock()
		for _, k := range known {
			if a, ok := answers[k]; ok && a.info.HostID == info.HostID && now.Sub(a.at) <= staleAfter {
				eps = append(eps, k)
			}
		}
		if len(eps) == 0 {
			return // forgotten meanwhile
		}
		s.Upsert(DiscoveredHost{Host: info, Endpoint: eps[0], Others: eps[1:], Source: sourceKnown})
	}
	poll := func() {
		now := time.Now()
		for _, ep := range s.knownToAsk(now) {
			mu.Lock()
			if !asking[ep] && !now.Before(silent[ep].until) {
				asking[ep] = true
				go ask(ep)
			}
			mu.Unlock()
		}
	}
	poll()
	t := time.NewTicker(knownEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			poll()
		}
	}
}

// addressSource is the way an address goes: Tailscale's have ranges of their own.
func addressSource(endpoint string) string {
	host, _, err := net.SplitHostPort(endpoint)
	if err != nil {
		host = endpoint
	}
	if strings.HasSuffix(host, ".ts.net") {
		return "tailscale"
	}
	if ip, err := netip.ParseAddr(host); err == nil && (tailscale4.Contains(ip) || tailscale6.Contains(ip)) {
		return "tailscale"
	}
	return "lan"
}

var (
	tailscale4 = netip.MustParsePrefix("100.64.0.0/10")
	tailscale6 = netip.MustParsePrefix("fd7a:115c:a1e0::/48")
)

// KnownEndpoints is a comma-separated list of addresses, each with a port and none of this device.
func KnownEndpoints(list string) []string {
	var out []string
	for _, ep := range strings.Split(list, ",") {
		ep = strings.TrimSpace(ep)
		if ep == "" {
			continue
		}
		if _, _, err := net.SplitHostPort(ep); err != nil {
			ep = net.JoinHostPort(strings.Trim(ep, "[]"), strconv.Itoa(protocol.DefaultPort))
		}
		if !strings.HasPrefix(ep, "127.") && !slices.Contains(out, ep) {
			out = append(out, ep)
		}
	}
	return out
}
