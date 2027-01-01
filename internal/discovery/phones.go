package discovery

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"

	"anyremote/internal/protocol"
	"anyremote/internal/securechan"
	"anyremote/internal/tailnet"
)

// A fixed nudge, with no host information, destination or port supplied by the sender.
const (
	phoneNotice       = BeaconMagic + " tailnet"
	legacyPhoneNotice = LegacyBeaconMagic + " tailnet"
	sourcePhone       = "system-tailnet"
)

func isValidPhoneNotice(msg string) bool {
	return msg == phoneNotice || msg == legacyPhoneNotice
}

// NotifyPhones reverses discovery for the system Tailscale apps on phones,
// which route traffic but don't give SnowRemote a peer list.
func NotifyPhones(ctx context.Context, system bool, skip func(netip.Addr) bool) {
	go tailnet.NotifyPhones(ctx, LegacyDiscoveryUDPPort, []byte(legacyPhoneNotice), system, skip)
	tailnet.NotifyPhones(ctx, DiscoveryUDPPort, []byte(phoneNotice), system, skip)
}

func (s *Scanner) listenForComputers(ctx context.Context) {
	// Best-effort legacy listener so older <=1.0.4 hosts still wake this phone over system Tailscale.
	if legacyConn, err := net.ListenUDP("udp4", &net.UDPAddr{Port: LegacyDiscoveryUDPPort}); err == nil {
		stopLegacy := context.AfterFunc(ctx, func() { _ = legacyConn.Close() })
		go func() {
			defer stopLegacy()
			defer legacyConn.Close()
			client := &http.Client{
				Transport:     &http.Transport{DisableKeepAlives: true},
				CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
			}
			s.receiveNotices(ctx, legacyConn, client)
		}()
	}
	// StopDiscovery and a refresh can overlap briefly while the old socket closes.
	var conn *net.UDPConn
	for ctx.Err() == nil {
		var err error
		conn, err = net.ListenUDP("udp4", &net.UDPAddr{Port: DiscoveryUDPPort})
		if err == nil {
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(2 * time.Second):
		}
	}
	if conn == nil {
		return
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	// Always ask via the system VPN that delivered the notice. No redirects,
	// proxy, or fallback through a different built-in Tailscale account.
	client := &http.Client{
		Transport:     &http.Transport{DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	s.receiveNotices(ctx, conn, client)
}

func (s *Scanner) receiveNotices(ctx context.Context, conn net.PacketConn, client *http.Client) {
	// Bound both the number of outstanding probes and the rate of new ones.
	var wg sync.WaitGroup
	defer wg.Wait()
	recent := make(map[netip.Addr]time.Time)
	slots := make(chan struct{}, 8)
	buf := make([]byte, max(len(phoneNotice), len(legacyPhoneNotice))+1)
	for {
		n, from, err := conn.ReadFrom(buf)
		if err != nil || ctx.Err() != nil {
			return
		}
		peer, ok := from.(*net.UDPAddr)
		if !ok || !isValidPhoneNotice(string(buf[:n])) {
			continue
		}
		ip := peer.AddrPort().Addr().Unmap()
		if !tailnet.IsNodeIPv4(ip) {
			continue
		}
		now := time.Now()
		if now.Before(recent[ip]) {
			continue
		}
		for addr, until := range recent {
			if !now.Before(until) {
				delete(recent, addr)
			}
		}
		if len(recent) >= 32 {
			continue
		}
		select {
		case slots <- struct{}{}:
		default:
			continue
		}
		// A burst helps phones that missed the first announcement. A phone
		// already probing the sender need not open another TCP connection.
		recent[ip] = now.Add(10 * time.Second)
		wg.Go(func() {
			defer func() { <-slots }()
			s.checkComputer(ctx, client, ip)
		})
	}
}

func (s *Scanner) checkComputer(ctx context.Context, client *http.Client, ip netip.Addr) {
	ctx, cancel := context.WithTimeout(ctx, overlayProbeTimeout)
	defer cancel()
	ep := net.JoinHostPort(ip.String(), strconv.Itoa(protocol.DefaultPort))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+ep+"/api/v1/info", nil)
	if err != nil {
		return
	}
	resp, err := client.Do(req)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	var info protocol.HostInfo
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&info) != nil {
		return
	}
	// A discovery result is a candidate only. Connecting still verifies the
	// expected ID in the handshake and applies the usual approval rules.
	id, err := securechan.HostIDForKey(info.PublicKey)
	if err != nil || id != info.HostID || ctx.Err() != nil {
		return
	}
	s.Upsert(DiscoveredHost{Host: info, Endpoint: ep, Source: sourcePhone})
}
