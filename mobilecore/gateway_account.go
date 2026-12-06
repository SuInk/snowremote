package mobilecore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"anyremote/internal/relay"
)

// DefaultGateway is the built-in gateway: it lets in the devices signed in to the account service, so
// computers on the account can be reached from any network with nothing to set up.
const DefaultGateway = "wss://relay.anyremote.0oq.net"

// AccountGatewayHostsJSON lists this account's computers on a gateway that takes account sign-ins
// (DefaultGateway when gateway is ""), as a JSON list of relay.HostStatus. Connect to one with
// RelayEndpoint(gateway, host_id).
func (c *Core) AccountGatewayHostsJSON(gateway string) (string, error) {
	if strings.TrimSpace(gateway) == "" {
		gateway = DefaultGateway
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	tok, err := c.account().AccessToken(ctx)
	if err != nil {
		return "", err
	}
	if tok == "" {
		return "", errors.New("not signed in")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, gatewayHTTPBase(gateway)+"/api/v1/me/hosts", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set(relay.AccessTokenHeader, tok)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("gateway: HTTP %d", resp.StatusCode)
	}
	var body struct {
		Hosts []relay.HostStatus `json:"hosts"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return "", err
	}
	if body.Hosts == nil {
		body.Hosts = []relay.HostStatus{}
	}
	return marshal(body.Hosts)
}

// gatewayHTTPBase is a gateway's address for its HTTP API: wss:// becomes https://, ws:// http://.
func gatewayHTTPBase(gw string) string {
	s := strings.TrimRight(strings.TrimSpace(gw), "/")
	switch {
	case strings.HasPrefix(s, "wss://"):
		return "https://" + strings.TrimPrefix(s, "wss://")
	case strings.HasPrefix(s, "ws://"):
		return "http://" + strings.TrimPrefix(s, "ws://")
	case strings.HasPrefix(s, "http://"), strings.HasPrefix(s, "https://"):
		return s
	}
	return "https://" + s
}
