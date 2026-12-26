package clientconn

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"anyremote/internal/protocol"
	"anyremote/internal/securechan"
	"anyremote/internal/tailnet"
)

// ErrOtherAccount: the computer isn't known to be on this device's account.
var ErrOtherAccount = errors.New("只收同一个账号的电脑发来的文件，没能确认两边是同一个账号")

// sameAccountWait is how long the computer may take to vouch for itself over Tailscale.
const sameAccountWait = 12 * time.Second

var dialOwn = tailnet.DialOwn // replaced in tests

// SameAccount returns nil when the computer is on this device's own account: listed with its very key
// on the AnyRemote account, or a device of the same Tailscale account. Names prove nothing. For
// Tailscale the device at one of the computer's tailnet addresses, which Tailscale says is the
// person's own, must give the key this connection was made with; so it works over any route.
func (c *Client) SameAccount(ctx context.Context) error {
	if c.store != nil && (c.store.IsChainPeer(c.host.HostID, c.hostKey) || c.store.IsAccountPeer(c.host.HostID, c.hostKey)) {
		return nil
	}
	if c.ownTailnet.Load() {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, sameAccountWait)
	defer cancel()
	h := c.host
	if at := c.offeredFrom.Load(); at != nil {
		h.Addresses = append(append([]string(nil), *at...), h.Addresses...)
	}
	addrs := tailnetAddrs(c.endpoint, h)
	got := make(chan bool, len(addrs))
	for _, a := range addrs {
		go func() { got <- c.hostKey != "" && keyAt(ctx, a) == c.hostKey }()
	}
	for range addrs {
		if <-got {
			c.ownTailnet.Store(true)
			return nil
		}
	}
	return ErrOtherAccount
}

// tailnetAddrs are the tailnet addresses the computer is, or says it is, at.
func tailnetAddrs(endpoint string, h protocol.HostInfo) []string {
	var out []string
	seen := map[string]bool{}
	add := func(host, port string) {
		a := net.JoinHostPort(host, port)
		if len(out) < 8 && tailnet.IsTailnetHost(host) && !seen[a] {
			seen[a] = true
			out = append(out, a)
		}
	}
	if host, port, err := net.SplitHostPort(endpoint); err == nil {
		add(host, port)
	}
	port := h.Port
	if port == 0 {
		port = protocol.DefaultPort
	}
	for _, a := range h.Addresses {
		if host, _, err := net.SplitHostPort(a); err == nil {
			a = host
		}
		add(a, strconv.Itoa(port))
	}
	return out
}

// keyAt asks the person's own device at addr for its AnyRemote key, "" when there is no answer.
func keyAt(ctx context.Context, addr string) string {
	return infoAt(ctx, addr, dialOwn).PublicKey
}

// infoAt is what the computer at addr says of itself, unproven; nothing when there is no answer.
func infoAt(ctx context.Context, addr string, dial func(ctx context.Context, addr string) (net.Conn, error)) (info protocol.HostInfo) {
	tr := &http.Transport{
		DialContext:       func(ctx context.Context, _, _ string) (net.Conn, error) { return dial(ctx, addr) },
		DisableKeepAlives: true,
	}
	hc := &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/api/v1/info", nil)
	if err != nil {
		return info
	}
	resp, err := hc.Do(req)
	if err != nil {
		return info
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&info) != nil {
		return protocol.HostInfo{}
	}
	return info
}

// strangerWait is how long a computer that refused may take to say which one it is.
const strangerWait = 3 * time.Second

// refusedByAnother says whether the computer at wsURL, which refused this device before proving who it
// is, says it is another one than expected: the address went to it, and its refusal says nothing of the
// computer meant. Its word is enough for that, as nothing is trusted on it.
func refusedByAnother(ctx context.Context, wsURL, expected string) bool {
	u, err := url.Parse(wsURL)
	if err != nil || u.Scheme != "ws" || !securechan.IsHostID(expected) {
		return false
	}
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, strangerWait)
	defer cancel()
	id := infoAt(ctx, u.Host, func(ctx context.Context, addr string) (net.Conn, error) {
		conn, _, err := tailnet.Dial(ctx, "tcp", addr)
		return conn, err
	}).HostID
	return securechan.IsHostID(id) && id != expected
}
