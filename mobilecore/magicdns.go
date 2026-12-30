package mobilecore

import (
	"context"
	"encoding/json"
	"net/netip"
	"slices"
	"strings"
	"time"

	"anyremote/internal/clientconn"
	"anyremote/internal/discovery"
	"anyremote/internal/securechan"
	"anyremote/internal/tailnet"
)

type savedRoute struct {
	HostID          string
	Endpoints       string
	TailnetEndpoint string
	MagicDNS        string
}

func nodeEndpoint(ep string) bool {
	ap, err := netip.ParseAddrPort(ep)
	return err == nil && ap.Port() != 0 && tailnet.IsNodeIPv4(ap.Addr())
}

// SetSavedComputers imports only routing fields from the native address book.
// Names stay attached to device IDs and disappear when a computer is forgotten.
func (c *Core) SetSavedComputers(raw string) {
	var entries []savedRoute
	if json.Unmarshal([]byte(raw), &entries) != nil {
		return
	}
	var endpoints []string
	routes := make(map[string]savedRoute)
	names := make(map[string]discovery.KnownName)
	for _, entry := range entries {
		endpoints = append(endpoints, entry.Endpoints)
		if !nodeEndpoint(entry.TailnetEndpoint) {
			continue
		}
		endpoints = append(endpoints, entry.TailnetEndpoint)
		entry.MagicDNS = tailnet.MagicName(entry.MagicDNS)
		if !securechan.IsHostID(entry.HostID) || entry.MagicDNS == "" {
			continue
		}
		routes[entry.HostID] = entry
		names[entry.TailnetEndpoint] = discovery.KnownName{HostID: entry.HostID, Name: entry.MagicDNS}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.savedRoutes = routes
	if c.scanner == nil {
		c.scanner = discovery.NewScanner()
	}
	c.scanner.SetKnownNames(discovery.KnownEndpoints(strings.Join(endpoints, ",")), names)
}

// Only learn a name after the handshake. Never delay the connected event or
// change the host key pin just because a DNS answer has changed.
func (c *Core) learnMagicDNS(ctx context.Context, seq uint64, hostID, endpoint string) {
	addr, err := netip.ParseAddrPort(endpoint)
	if err != nil || !securechan.IsHostID(hostID) {
		return
	}
	name := tailnet.MagicDNSFor(ctx, addr.Addr())
	if name != "" && ctx.Err() == nil && c.current(seq) {
		c.emit(EventMagicDNS, map[string]string{"hostID": hostID, "endpoint": endpoint, "name": name})
	}
}

type resolveName func(context.Context, string, string) string

func (s savedRoute) candidates(ctx context.Context, cands []string, preferred string, resolve resolveName) ([]string, string) {
	if s.MagicDNS == "" {
		return cands, preferred
	}
	// A missing VPN mustn't make a local connection wait for a DNS timeout.
	for _, ep := range cands {
		if !nodeEndpoint(ep) {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(ctx, 120*time.Millisecond)
			defer cancel()
			break
		}
	}
	resolved := resolve(ctx, s.MagicDNS, s.TailnetEndpoint)
	if resolved == "" {
		if !slices.Contains(cands, s.TailnetEndpoint) {
			cands = append(cands, s.TailnetEndpoint)
		}
		return cands, preferred
	}
	// A failed or stale DNS result still leaves the last working address in the race.
	cands = clientconn.DedupeEndpoints(append(append([]string{resolved}, cands...), s.TailnetEndpoint))
	return cands, resolved
}
