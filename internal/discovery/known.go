package discovery

import (
	"context"
	"errors"
	"maps"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"anyremote/internal/devicegroup"
	"anyremote/internal/protocol"
	"anyremote/internal/securechan"
	"anyremote/internal/tailnet"
)

// SetKnown gives the addresses computers were reached at before. They are asked too, as some are
// found no other way: over the system's own Tailscale or another VPN on a phone, or on a network that
// passes no broadcasts. Without this such a computer would look offline and still connect.
func (s *Scanner) SetKnown(endpoints []string) {
	s.SetKnownNames(endpoints, nil)
}

type KnownName struct {
	HostID string
	Name   string
}

func (s *Scanner) SetKnownNames(endpoints []string, names map[string]KnownName) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.known = slices.Clone(endpoints)
	s.knownNames = maps.Clone(names)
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
		endpoint string
		info     protocol.HostInfo
		at       time.Time
	}
	answers := map[string]answer{}

	ask := func(ep string) {
		s.mu.RLock()
		name := s.knownNames[ep]
		s.mu.RUnlock()
		// Reuse a recently verified route while it keeps answering. Resolve
		// again on failure, on foreground entry and on every actual connection.
		mu.Lock()
		last := answers[ep]
		mu.Unlock()
		resolve := tailnet.ResolveMagicDNS
		if name.Name != "" && last.info.HostID == name.HostID && time.Since(last.at) <= knownEvery*3/2 {
			resolve = func(context.Context, string, string) string { return last.endpoint }
		}
		info, reached, err := probeKnown(ctx, ep, name, resolve, probeHTTPInfo)
		mu.Lock()
		defer mu.Unlock()
		delete(asking, ep)
		if err != nil || info.HostID == "" {
			delete(answers, ep)
			silent[ep] = silent[ep].again(time.Now())
			return
		}
		delete(silent, ep)
		now := time.Now()
		answers[ep] = answer{reached, info, now}
		// Every address of it that answers, in the order they are known.
		var eps []string
		s.mu.RLock()
		known := s.known
		s.mu.RUnlock()
		for _, k := range known {
			if a, ok := answers[k]; ok && a.info.HostID == info.HostID && now.Sub(a.at) <= staleAfter {
				if !slices.Contains(eps, a.endpoint) {
					eps = append(eps, a.endpoint)
				}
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
		if ep == "" || devicegroup.Target(ep) != "" {
			continue
		}
		// A saved system Tailscale peer may have upgraded since the last connection.
		// Try the new default during discovery only, preserving the original address.
		if host, port, err := net.SplitHostPort(ep); err == nil && port == "7890" && addressSource(ep) == "tailscale" {
			current := net.JoinHostPort(host, strconv.Itoa(protocol.DefaultPort))
			if !slices.Contains(out, current) {
				out = append(out, current)
			}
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

// A name is just a route hint. Don't publish another computer under the
// saved identity, or probe the same address twice when the IP hasn't changed.
func probeKnown(ctx context.Context, ep string, name KnownName,
	resolve func(context.Context, string, string) string,
	probe func(context.Context, string, time.Duration) (protocol.HostInfo, error),
) (protocol.HostInfo, string, error) {
	if name.Name == "" {
		info, err := probe(ctx, ep, overlayProbeTimeout)
		return info, ep, err
	}
	targets := []string{ep}
	if dst := resolve(ctx, name.Name, ep); dst != "" && dst != ep {
		targets = []string{dst, ep}
	}
	for _, dst := range targets {
		if ctx.Err() != nil {
			return protocol.HostInfo{}, "", ctx.Err()
		}
		info, err := probe(ctx, dst, overlayProbeTimeout)
		if err != nil || info.HostID != name.HostID {
			continue
		}
		if id, err := securechan.HostIDForKey(info.PublicKey); err == nil && id == name.HostID {
			return info, dst, nil
		}
	}
	return protocol.HostInfo{}, "", errors.New("saved computer did not answer")
}
