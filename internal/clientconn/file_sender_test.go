package clientconn

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"anyremote/internal/protocol"
)

// Files are taken without asking only from a computer on the same account. Over Tailscale it is the
// key given by the person's own device that counts: neither what the computer says of itself nor an
// own device with another key does.
func TestVerifyFileSenderGoesByTheKey(t *testing.T) {
	was := dialOwn
	defer func() { dialOwn = was }()
	own := map[string]string{ // the devices on this Tailscale account, and their keys
		"100.64.0.1:24946": "mac-key",
		"100.64.0.2:24946": "other-key",
		"100.64.0.3:24946": "", // one too old to say
	}
	dialOwn = func(ctx context.Context, addr string) (net.Conn, error) {
		key, ok := own[addr]
		if !ok {
			return nil, errors.New("not on this account")
		}
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(protocol.HostInfo{HostID: "mac", PublicKey: key})
		}))
		t.Cleanup(srv.Close)
		return net.Dial("tcp", strings.TrimPrefix(srv.URL, "http://"))
	}
	for _, tc := range []struct {
		name, endpoint, key string
		says, offer         []string
		same                bool
	}{
		{"over Tailscale", "100.64.0.1:24946", "mac-key", nil, nil, true},
		{"on the local network, by the address it says", "192.168.1.5:24946", "mac-key", []string{"192.168.1.5", "100.64.0.1"}, nil, true},
		{"its built-in Tailscale, told with the offer", "192.168.1.5:24946", "mac-key", nil, []string{"100.64.0.1"}, true},
		{"claims the address of one of ours", "192.168.1.9:24946", "stranger-key", []string{"100.64.0.1", "100.64.0.2"}, nil, false},
		{"another person's Tailscale", "100.99.0.9:24946", "stranger-key", nil, nil, false},
		{"only the local network", "192.168.1.5:24946", "mac-key", []string{"192.168.1.5"}, nil, false},
		{"no key on either side", "100.64.0.3:24946", "", nil, nil, false},
	} {
		c := &Client{endpoint: tc.endpoint, hostKey: tc.key, host: protocol.HostInfo{HostID: "mac", Addresses: tc.says}}
		c.offeredFrom.Store(&tc.offer)
		if err := c.VerifyFileSender(context.Background()); (err == nil) != tc.same {
			t.Errorf("%s: %v", tc.name, err)
		}
	}
}
