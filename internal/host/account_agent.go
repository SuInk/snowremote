package host

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"anyremote/internal/devicechain"
	"anyremote/internal/relay"
)

// accountRefreshEvery is how often a signed-in host re-reads its account's device list from the gateway.
const accountRefreshEvery = 30 * time.Second

type accountState struct {
	mu       sync.RWMutex
	cancel   context.CancelFunc
	wake     chan struct{}
	gateway  string
	token    string
	username string
	lastErr  string
	devices  []relay.AccountDeviceStatus
}

// SetAccount signs this host in to an account on a gateway (token from relay.SignIn or relay.SignUp), so
// the account's other devices connect without a pairing code. An empty token signs it out.
func (s *Server) SetAccount(gateway, token string) {
	st := &s.account
	st.mu.Lock()
	if st.cancel != nil {
		st.cancel()
		st.cancel = nil
	}
	st.gateway, st.token = strings.TrimSpace(gateway), strings.TrimSpace(token)
	st.username, st.lastErr, st.devices = "", "", nil
	s.auth.SetAccountPeers(nil)
	if st.gateway == "" || st.token == "" {
		st.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	st.cancel = cancel
	st.wake = make(chan struct{}, 1)
	gw, tok, wake := st.gateway, st.token, st.wake
	st.mu.Unlock()

	go s.maintainAccount(ctx, gw, tok, wake)
}

// RefreshAccount re-reads the account's devices now rather than at the next tick.
func (s *Server) RefreshAccount() {
	s.account.mu.RLock()
	wake := s.account.wake
	s.account.mu.RUnlock()
	if wake != nil {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
}

// AccountStatus reports the account this host is signed in to ("" when none or not yet read) and the last error.
func (s *Server) AccountStatus() (username, lastErr string) {
	s.account.mu.RLock()
	defer s.account.mu.RUnlock()
	return s.account.username, s.account.lastErr
}

func (s *Server) stopAccount() {
	s.account.mu.Lock()
	if s.account.cancel != nil {
		s.account.cancel()
		s.account.cancel = nil
	}
	s.account.mu.Unlock()
}

func (s *Server) maintainAccount(ctx context.Context, gateway, token string, wake chan struct{}) {
	tick := time.NewTicker(accountRefreshEvery)
	defer tick.Stop()
	for {
		s.refreshAccountOnce(ctx, gateway, token)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-wake:
		}
	}
}

func (s *Server) refreshAccountOnce(ctx context.Context, gateway, token string) {
	rctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	info, err := relay.FetchAccount(rctx, gateway, token)
	if ctx.Err() != nil {
		return
	}
	st := &s.account
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.token != token {
		return // signed in again or out meanwhile
	}
	switch {
	case err == nil:
		peers := make(map[string]string, len(info.Devices))
		for _, d := range info.Devices {
			if !d.IsSelf {
				peers[d.DeviceID] = d.PublicKey
			}
		}
		s.auth.SetAccountPeers(peers)
		st.username, st.lastErr, st.devices = info.Username, "", info.Devices
		s.dropUntrustedAccountClients()
	case errors.Is(err, relay.ErrNotSignedIn):
		// Signed out elsewhere, or this device was removed from the account: trust nobody through it.
		s.auth.SetAccountPeers(nil)
		st.username, st.lastErr, st.devices = "", err.Error(), nil
		s.dropUntrustedAccountClients()
	default:
		// The gateway is unreachable: keep the devices we last read so LAN connections keep working.
		st.lastErr = err.Error()
	}
}

// SetAccountChain gives this computer its account's device chain (from the account service, once the
// computer is let in): devices active on it connect without a pairing code. See auth.SetAccountChain.
func (s *Server) SetAccountChain(accountID string, recs []devicechain.Record) error {
	if err := s.auth.SetAccountChain(accountID, recs); err != nil {
		return err
	}
	s.dropUntrustedAccountClients()
	return nil
}

// IsAccountDevice reports whether a device is active on the account chain this computer holds.
func (s *Server) IsAccountDevice(deviceID string) bool {
	acct, recs := s.auth.AccountChain()
	if acct == "" {
		return false
	}
	st, err := devicechain.Verify(acct, recs)
	if err != nil {
		return false
	}
	_, ok := st.Active[deviceID]
	return ok
}

// ClearAccountChain forgets the account chain (signed out) and drops the devices let in through it.
func (s *Server) ClearAccountChain() {
	s.auth.ClearAccountChain()
	s.dropUntrustedAccountClients()
}

// dropUntrustedAccountClients disconnects clients that were let in through the account and no longer are on it.
func (s *Server) dropUntrustedAccountClients() {
	s.clientsMu.Lock()
	var drop []*clientConn
	for c := range s.clients {
		if c.authed && c.viaAccount && !s.auth.IsTrusted(c.deviceID, c.devicePub) {
			drop = append(drop, c)
		}
	}
	s.clientsMu.Unlock()
	for _, c := range drop {
		c.close()
	}
}
