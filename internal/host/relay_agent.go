package host

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/websocket"

	"anyremote/internal/protocol"
	"anyremote/internal/relay"
)

// errRelayPending means the gateway has this Mac's key on its pending list and waits for its admin.
var errRelayPending = errors.New("waiting for the gateway admin to approve this computer")

type relayCtrlNotice struct {
	Type       string               `json:"type"`
	SessionID  string               `json:"session_id"`
	ICEServers []protocol.ICEServer `json:"ice_servers"`
}

// gatewayICE are the STUN/TURN servers, with credentials, that the gateway lent this computer.
func (s *Server) gatewayICE() []protocol.ICEServer {
	s.relayMu.RLock()
	defer s.relayMu.RUnlock()
	return append([]protocol.ICEServer(nil), s.relayICE...)
}

// iceServers are the servers this computer's WebRTC uses: the gateway's first, then its own.
func (s *Server) iceServers() []protocol.ICEServer {
	return append(s.gatewayICE(), protocol.ICEServersFromURLs(s.cfg.ICEServers)...)
}

func normalizeRelayBaseWS(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	if strings.HasPrefix(s, "http://") {
		s = "ws://" + strings.TrimPrefix(s, "http://")
	} else if strings.HasPrefix(s, "https://") {
		s = "wss://" + strings.TrimPrefix(s, "https://")
	} else if !strings.HasPrefix(s, "ws://") && !strings.HasPrefix(s, "wss://") {
		s = "ws://" + s
	}
	u, err := url.Parse(s)
	if err != nil {
		return "", err
	}
	u.Path = strings.TrimRight(u.Path, "/")
	u.RawQuery = ""
	return u.String(), nil
}

// SetRelay dynamically starts, updates, or stops the outbound persistent tunnel to a Relay Gateway.
func (s *Server) SetRelay(relayURL, relayToken string) {
	s.relayMu.Lock()
	if s.relayCancel != nil {
		s.relayCancel()
		s.relayCancel = nil
	}
	s.relayOnline = false
	s.relayPending = false
	s.relayURL = strings.TrimSpace(relayURL)
	s.relayToken = strings.TrimSpace(relayToken)
	s.relayLastErr = ""
	s.relayICE = nil
	if s.relayURL == "" {
		s.relayMu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.relayCancel = cancel
	targetURL := s.relayURL
	token := s.relayToken
	s.relayMu.Unlock()

	go s.maintainRelayTunnel(ctx, targetURL, token)
}

// SetRelayAccess sets where registrations get an access token from the account service; nil: none.
// It applies from the next registration (the tunnel re-registers whenever it reconnects).
func (s *Server) SetRelayAccess(access func(context.Context) (string, error)) {
	s.relayMu.Lock()
	s.relayAccess = access
	s.relayMu.Unlock()
}

func (s *Server) RelayStatus() (online bool, relayURL string, lastErr string) {
	s.relayMu.RLock()
	defer s.relayMu.RUnlock()
	return s.relayOnline, s.relayURL, s.relayLastErr
}

// RelayAwaitingApproval reports whether the gateway holds this host on its pending list.
func (s *Server) RelayAwaitingApproval() bool {
	s.relayMu.RLock()
	defer s.relayMu.RUnlock()
	return s.relayPending
}

func (s *Server) stopRelay() {
	s.relayMu.Lock()
	cancel := s.relayCancel
	s.relayCancel = nil
	s.relayOnline = false
	s.relayMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *Server) maintainRelayTunnel(ctx context.Context, rawRelayURL, token string) {
	baseWS, err := normalizeRelayBaseWS(rawRelayURL)
	if err != nil || baseWS == "" {
		s.relayMu.Lock()
		if err != nil {
			s.relayLastErr = err.Error()
		}
		s.relayMu.Unlock()
		return
	}

	backoff := 800 * time.Millisecond
	for {
		if ctx.Err() != nil {
			return
		}
		err := s.runSingleRelaySession(ctx, baseWS, token)
		s.relayMu.Lock()
		s.relayOnline = false
		s.relayPending = errors.Is(err, errRelayPending)
		if err != nil && ctx.Err() == nil {
			s.relayLastErr = err.Error()
		}
		if s.relayPending {
			s.relayLastErr = ""
		}
		s.relayMu.Unlock()
		if s.relayPending {
			// Approval usually comes while someone watches the console: retry soon, without growing.
			backoff = 3 * time.Second
		}

		select {
		case <-ctx.Done():
			return
		case <-time.After(relayRetryAfter(err, backoff)):
			if backoff < 6*time.Second {
				backoff *= 2
			}
		}
	}
}

func (s *Server) runSingleRelaySession(ctx context.Context, baseWS, token string) error {
	info := s.HostInfo()
	regURL := baseWS + "/tunnel/register?host_id=" + url.QueryEscape(info.HostID) + "&hostname=" + url.QueryEscape(info.Hostname) + "&gui=" + boolParam(info.HasGUI)
	// Always sign with the device key, so a gateway without our token can still admit us by approval.
	id := s.auth.Identity()
	if len(id.PrivateKey) == ed25519.PrivateKeySize {
		ts := time.Now().Unix()
		sig := ed25519.Sign(id.PrivateKey, relay.RegistrationMessage(info.HostID, ts))
		regURL += "&pubkey=" + base64.RawURLEncoding.EncodeToString(id.PublicKey) +
			"&ts=" + strconv.FormatInt(ts, 10) + "&sig=" + base64.RawURLEncoding.EncodeToString(sig)
	}
	hdr := http.Header{}
	if token != "" {
		hdr.Set("X-Relay-Token", token)
	}
	s.relayMu.RLock()
	access := s.relayAccess
	s.relayMu.RUnlock()
	if access != nil {
		actx, cancel := context.WithTimeout(ctx, 15*time.Second)
		if tok, err := access(actx); err == nil && tok != "" {
			hdr.Set(relay.AccessTokenHeader, tok)
		}
		cancel()
	}

	dialer := websocket.Dialer{
		HandshakeTimeout:  12 * time.Second,
		EnableCompression: true,
	}
	ctrlWS, resp, err := dialer.DialContext(ctx, regURL, hdr)
	if err != nil {
		if resp != nil && resp.StatusCode == http.StatusTooManyRequests {
			// Over the account's quota on this gateway: say why, in the gateway's words.
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
			_ = resp.Body.Close()
			return relayQuotaError(strings.TrimSpace(string(body)))
		}
		if resp != nil && resp.StatusCode == http.StatusForbidden {
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 256))
			_ = resp.Body.Close()
			if strings.Contains(string(body), relay.PendingApprovalBody) {
				return errRelayPending
			}
		}
		return err
	}
	defer ctrlWS.Close()

	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = ctrlWS.Close()
		case <-done:
		}
	}()

	s.relayMu.Lock()
	s.relayOnline = true
	s.relayLastErr = ""
	s.relayMu.Unlock()

	ctrlWS.SetPingHandler(func(appData string) error {
		_ = ctrlWS.SetReadDeadline(time.Now().Add(45 * time.Second))
		return ctrlWS.WriteControl(websocket.PongMessage, []byte(appData), time.Now().Add(8*time.Second))
	})
	_ = ctrlWS.SetReadDeadline(time.Now().Add(45 * time.Second))

	for {
		_, raw, err := ctrlWS.ReadMessage()
		if err != nil {
			return err
		}
		_ = ctrlWS.SetReadDeadline(time.Now().Add(45 * time.Second))

		var msg relayCtrlNotice
		if json.Unmarshal(raw, &msg) != nil {
			continue
		}
		switch {
		case msg.Type == "open_pipe" && msg.SessionID != "":
			go s.openRelayDataPipe(ctx, baseWS, token, info.HostID, msg.SessionID)
		case msg.Type == "ice":
			// Kept after the control connection drops: the credentials last hours, and clients
			// connecting over the LAN meanwhile can still use the gateway's TURN.
			s.relayMu.Lock()
			s.relayICE = msg.ICEServers
			s.relayMu.Unlock()
		}
	}
}

func (s *Server) openRelayDataPipe(ctx context.Context, baseWS, token, hostID, sessionID string) {
	pipeURL := baseWS + "/tunnel/pipe?host_id=" + url.QueryEscape(hostID) + "&session_id=" + url.QueryEscape(sessionID)
	hdr := http.Header{}
	if token != "" {
		hdr.Set("X-Relay-Token", token)
	}
	dialer := websocket.Dialer{
		HandshakeTimeout:  10 * time.Second,
		EnableCompression: true,
	}
	pipeWS, _, err := dialer.DialContext(ctx, pipeURL, hdr)
	if err != nil {
		return
	}
	s.serveWSConn(pipeWS)
}

// relayRetryAfter is how long to wait before registering again after err.
func relayRetryAfter(err error, backoff time.Duration) time.Duration {
	var quota relayQuotaError
	if errors.As(err, &quota) {
		// Quotas free up when a session ends or the day turns: no point asking every few seconds.
		return time.Minute
	}
	return backoff
}

// relayQuotaError is the gateway turning us away for the account's quota, in its words.
type relayQuotaError string

func (e relayQuotaError) Error() string {
	if e == "" {
		return "网关上这个账号的额度用完了"
	}
	return string(e)
}

func boolParam(b bool) string {
	if b {
		return "1"
	}
	return "0"
}
