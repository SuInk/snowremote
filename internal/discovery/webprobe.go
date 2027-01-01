package discovery

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"anyremote/internal/account"
	"anyremote/internal/devicegroup"
	"anyremote/internal/protocol"
	"anyremote/internal/securechan"
)

const (
	webNearbyPath         = "/v1/nearby"
	webAnnounceInterval   = 30 * time.Second
	webAnnounceCheckEvery = 10 * time.Second
	webPollInterval       = 8 * time.Second
	directLANProbeTimeout = 1200 * time.Millisecond
)

// NearbyService returns the official base URL used for public-IP assisted LAN discovery.
// Unit test binaries default to "" unless ANYREMOTE_NEARBY_URL is explicitly set.
func NearbyService() string {
	if raw, ok := os.LookupEnv("ANYREMOTE_NEARBY_URL"); ok {
		s := strings.TrimSpace(raw)
		switch strings.ToLower(s) {
		case "", "off", "none", "0", "false":
			return ""
		}
		return strings.TrimRight(s, "/")
	}
	if len(os.Args) > 0 {
		exe := strings.ToLower(os.Args[0])
		if strings.HasSuffix(exe, ".test") || strings.HasSuffix(exe, ".test.exe") {
			return ""
		}
	}
	return account.DefaultService
}

// newWebNearbyHTTPClient dials the official service directly (bypassing local HTTP proxies so the
// home router's real broadband IP is seen) and prefers IPv4 so dual-stack Windows and iOS devices
// on the same Wi-Fi NAT to the exact same public IPv4 address.
func newWebNearbyHTTPClient() *http.Client {
	dialer := &net.Dialer{Timeout: 4 * time.Second, KeepAlive: 30 * time.Second}
	tr := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if host, _, err := net.SplitHostPort(addr); err == nil {
				if ip, perr := netip.ParseAddr(host); perr == nil && ip.IsLoopback() {
					return dialer.DialContext(ctx, network, addr)
				}
			}
			v4Ctx, cancel := context.WithTimeout(ctx, 2500*time.Millisecond)
			conn, err := dialer.DialContext(v4Ctx, "tcp4", addr)
			cancel()
			if err == nil {
				return conn, nil
			}
			return dialer.DialContext(ctx, network, addr)
		},
		TLSHandshakeTimeout:   4 * time.Second,
		ResponseHeaderTimeout: 5 * time.Second,
		IdleConnTimeout:       45 * time.Second,
	}
	return &http.Client{
		Transport:     tr,
		Timeout:       6 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// newDirectLANProbeClient strictly dials only RFC 1918 private LAN IPv4 addresses (plus loopback in
// tests when allowLoopback is true), never using proxies or following redirects.
func newDirectLANProbeClient(allowLoopback bool) *http.Client {
	dialer := &net.Dialer{Timeout: directLANProbeTimeout}
	tr := &http.Transport{
		Proxy:             nil,
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, _, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ip, err := netip.ParseAddr(host)
			if err != nil {
				return nil, errors.New("refusing hostname in LAN probe")
			}
			ip = ip.Unmap()
			if !(IsPrivateLANIPv4(ip) || (allowLoopback && ip.IsLoopback())) {
				return nil, errors.New("refusing non-LAN IP in LAN probe")
			}
			return dialer.DialContext(ctx, "tcp4", net.JoinHostPort(ip.String(), strings.TrimPrefix(addr, host+":")))
		},
	}
	return &http.Client{
		Transport:     tr,
		Timeout:       directLANProbeTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// probeVerifiedLANHost queries GET http://<endpoint>/api/v1/info over the local network and verifies
// that PublicKey hashes to HostID (and matches expectedHostID when non-empty).
func probeVerifiedLANHost(ctx context.Context, client *http.Client, endpoint, expectedHostID string) (protocol.HostInfo, error) {
	cctx, cancel := context.WithTimeout(ctx, directLANProbeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, "http://"+endpoint+"/api/v1/info", nil)
	if err != nil {
		return protocol.HostInfo{}, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return protocol.HostInfo{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return protocol.HostInfo{}, fmt.Errorf("status %d", resp.StatusCode)
	}
	var info protocol.HostInfo
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&info); err != nil {
		return protocol.HostInfo{}, err
	}
	if info.HostID == "" || (expectedHostID != "" && info.HostID != expectedHostID) {
		return protocol.HostInfo{}, errors.New("host id mismatch")
	}
	derived, err := securechan.HostIDForKey(info.PublicKey)
	if err != nil || derived != info.HostID {
		return protocol.HostInfo{}, errors.New("unverified host public key")
	}
	return info, nil
}

// StartWebAdvertiser periodically registers this host's private RFC 1918 LAN IPv4:port endpoints
// with the official service under the caller's public IP bucket so controllers on the same Wi-Fi
// can discover and locally verify the host even when multicast/broadcast is blocked.
func StartWebAdvertiser(ctx context.Context, infoProvider func() protocol.HostInfo) {
	service := NearbyService()
	if service == "" {
		return
	}
	var nonce [16]byte
	_, _ = rand.Read(nonce[:])
	client := newWebNearbyHTTPClient()
	targetURL := service + webNearbyPath

	makeSlotID := func(hostID string) string {
		h := sha256.Sum256(append(nonce[:], []byte(hostID)...))
		return hex.EncodeToString(h[:16])
	}

	post := func(pctx context.Context, slotID string, eps []string) error {
		body, err := json.Marshal(map[string]any{"id": slotID, "endpoints": eps})
		if err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(pctx, http.MethodPost, targetURL, bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 16<<10))
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("http %d", resp.StatusCode)
		}
		return nil
	}

	go func() {
		var lastEps []string
		var lastSent time.Time
		var slotID string

		syncOnce := func(force bool) {
			info := infoProvider()
			port := info.Port
			if port <= 0 {
				port = protocol.DefaultPort
			}
			if slotID == "" && info.HostID != "" {
				slotID = makeSlotID(info.HostID)
			}
			if slotID == "" {
				return
			}
			eps := LANEndpoints(port)
			if len(eps) == 0 {
				return
			}
			if !force && slices.Equal(eps, lastEps) && time.Since(lastSent) < webAnnounceInterval {
				return
			}
			if post(ctx, slotID, eps) == nil {
				lastEps = eps
				lastSent = time.Now()
			}
		}

		syncOnce(true)
		ticker := time.NewTicker(webAnnounceCheckEvery)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				if slotID != "" && len(lastEps) > 0 {
					byeCtx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
					_ = post(byeCtx, slotID, []string{})
					cancel()
				}
				return
			case <-ticker.C:
				syncOnce(false)
			}
		}
	}()
}

func fetchWebNearbyCandidates(ctx context.Context, client *http.Client, service string) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, service+webNearbyPath, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("http %d", resp.StatusCode)
	}
	var parsed struct {
		Endpoints []string `json:"endpoints"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 32<<10)).Decode(&parsed); err != nil {
		return nil, err
	}
	return parsed.Endpoints, nil
}

// probeCandidateBatch probes candidate private LAN endpoints concurrently (bounded) and upserts
// only hosts that answer locally with a cryptographically valid HostID.
func (s *Scanner) probeCandidateBatch(ctx context.Context, lanClient *http.Client, candidates []string, expectIDByEP map[string]string) {
	local := LocalLANPrefixes()
	ordered := PrioritizeLANEndpoints(candidates, local)
	if len(ordered) == 0 {
		return
	}
	// Omit our own local LAN endpoints on the same port when known.
	type hit struct {
		index int
		ep    string
		info  protocol.HostInfo
	}
	var mu sync.Mutex
	var hits []hit
	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	for idx, ep := range ordered {
		if ctx.Err() != nil {
			break
		}
		expect := ""
		if expectIDByEP != nil {
			expect = expectIDByEP[ep]
		}
		sem <- struct{}{}
		wg.Add(1)
		go func(i int, endpoint, wantID string) {
			defer wg.Done()
			defer func() { <-sem }()
			info, err := probeVerifiedLANHost(ctx, lanClient, endpoint, wantID)
			if err != nil || ctx.Err() != nil {
				return
			}
			mu.Lock()
			hits = append(hits, hit{index: i, ep: endpoint, info: info})
			mu.Unlock()
		}(idx, ep, expect)
	}
	wg.Wait()
	if len(hits) == 0 || ctx.Err() != nil {
		return
	}
	// Preserve PrioritizeLANEndpoints order for each discovered HostID.
	slices.SortFunc(hits, func(a, b hit) int { return a.index - b.index })
	byHost := map[string]*DiscoveredHost{}
	var hostOrder []string
	for _, h := range hits {
		dh := byHost[h.info.HostID]
		if dh == nil {
			entry := DiscoveredHost{Host: h.info, Endpoint: h.ep, Source: "lan"}
			byHost[h.info.HostID] = &entry
			hostOrder = append(hostOrder, h.info.HostID)
			continue
		}
		if dh.Endpoint != h.ep && !slices.Contains(dh.Others, h.ep) {
			dh.Others = append(dh.Others, h.ep)
		}
	}
	for _, id := range hostOrder {
		s.Upsert(*byHost[id])
	}
}

func (s *Scanner) groupLANToProbe() ([]string, map[string]string) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(s.groupDevices) == 0 {
		return nil, nil
	}
	var eps []string
	expect := map[string]string{}
	for _, d := range s.groupDevices {
		if d.Self || !d.Host || !d.Online || len(d.LANAddrs) == 0 {
			continue
		}
		for _, ep := range devicegroup.CleanLANAddrs(d.LANAddrs) {
			if !slices.Contains(eps, ep) {
				eps = append(eps, ep)
				expect[ep] = d.ID
			}
		}
	}
	return eps, expect
}

func (s *Scanner) pollWebAndGroupLAN(ctx context.Context) {
	service := NearbyService()
	var webClient *http.Client
	if service != "" {
		webClient = newWebNearbyHTTPClient()
	}
	lanClient := newDirectLANProbeClient(false)

	var lastWebEps []string
	var lastWebFetch time.Time

	probeAll := func(forceWeb bool) {
		var merged []string
		expect := map[string]string{}

		gEps, gExpect := s.groupLANToProbe()
		for _, ep := range gEps {
			merged = append(merged, ep)
			expect[ep] = gExpect[ep]
		}

		if webClient != nil {
			if forceWeb || time.Since(lastWebFetch) >= webPollInterval {
				if eps, err := fetchWebNearbyCandidates(ctx, webClient, service); err == nil {
					lastWebEps = eps
					lastWebFetch = time.Now()
				}
			}
			for _, ep := range lastWebEps {
				if !slices.Contains(merged, ep) {
					merged = append(merged, ep)
				}
			}
		}

		if len(merged) > 0 {
			s.probeCandidateBatch(ctx, lanClient, merged, expect)
		}
	}

	probeAll(true)
	// Second early poll catches a host that was opened at nearly the same moment.
	early := time.NewTimer(3 * time.Second)
	defer early.Stop()
	ticker := time.NewTicker(webPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-early.C:
			probeAll(true)
		case <-s.groupKickChan():
			probeAll(false)
		case <-ticker.C:
			probeAll(true)
		}
	}
}
