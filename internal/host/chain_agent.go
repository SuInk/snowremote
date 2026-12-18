package host

import (
	"anyremote/internal/devicechain"
	"context"
	"errors"
	"log"
	"sync"
	"time"

	"anyremote/internal/account"
)

// The computer keeps its account's device chain fresh from the account service, so a device removed
// elsewhere stops getting in even if no other device brings the news. The chain is still checked here
// (auth.SetAccountChain): the service only carries it. While the service can't be reached, the chain
// held stays in force, so devices on the account keep connecting offline.

// chainRefreshEvery is how often a signed-in computer re-reads its account's chain.
const chainRefreshEvery = 5 * time.Minute

// AccountSession is this computer's sign-in to the account service.
type AccountSession struct {
	ServiceURL   string // e.g. https://anyremote.0oq.net
	AccountID    string
	RefreshToken string
	// SaveRefreshToken keeps the rotated refresh token (in the Keychain); called on every refresh.
	// The old one stops working at once, so it must be kept before the next refresh.
	SaveRefreshToken func(token string)
}

type chainAgent struct {
	mu      sync.Mutex
	cancel  context.CancelFunc
	wake    chan struct{}
	lastErr string
	lastOK  time.Time
}

// SetAccountSession starts keeping the account chain fresh with this sign-in, replacing any before;
// nil stops (the chain held stays until ClearAccountChain).
func (s *Server) SetAccountSession(sess *AccountSession) {
	a := &s.chainAgent
	a.mu.Lock()
	if a.cancel != nil {
		a.cancel()
		a.cancel = nil
	}
	a.lastErr, a.lastOK = "", time.Time{}
	if sess == nil || sess.ServiceURL == "" || sess.RefreshToken == "" {
		a.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	a.wake = make(chan struct{}, 1)
	wake := a.wake
	a.mu.Unlock()
	go s.keepChainFresh(ctx, *sess, wake)
}

// RefreshAccountChain re-reads the chain now rather than at the next tick (after approving a device).
func (s *Server) RefreshAccountChain() {
	s.chainAgent.mu.Lock()
	wake := s.chainAgent.wake
	s.chainAgent.mu.Unlock()
	if wake != nil {
		select {
		case wake <- struct{}{}:
		default:
		}
	}
}

// AccountChainStatus reports when the chain was last read from the service, and the last error.
func (s *Server) AccountChainStatus() (lastOK time.Time, lastErr string) {
	s.chainAgent.mu.Lock()
	defer s.chainAgent.mu.Unlock()
	return s.chainAgent.lastOK, s.chainAgent.lastErr
}

func (s *Server) keepChainFresh(ctx context.Context, sess AccountSession, wake chan struct{}) {
	cl := &account.Client{BaseURL: sess.ServiceURL}
	refresh := sess.RefreshToken
	tick := time.NewTicker(chainRefreshEvery)
	defer tick.Stop()
	for {
		err := func() error {
			rctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			// A fresh access token each time: refreshing is what tells us we were signed out.
			res, err := cl.Refresh(rctx, refresh)
			if err != nil {
				return err
			}
			refresh = res.RefreshToken
			if sess.SaveRefreshToken != nil {
				sess.SaveRefreshToken(refresh)
			}
			recs, err := cl.Chain(rctx, res.AccessToken)
			if err != nil {
				return err
			}
			if err := s.SetAccountChain(sess.AccountID, recs); err != nil {
				return err
			}
			return nil
		}()
		if ctx.Err() != nil {
			return
		}
		s.chainAgent.mu.Lock()
		if err == nil {
			s.chainAgent.lastOK, s.chainAgent.lastErr = time.Now(), ""
		} else {
			s.chainAgent.lastErr = err.Error()
		}
		s.chainAgent.mu.Unlock()
		if err != nil {
			if account.IsUnauthorized(err) {
				// Signed out, or taken off the account: trust nobody through it, and stop.
				log.Printf("account: signed out of the account service (%v); dropping the account chain", err)
				s.ClearAccountChain()
				return
			}
			if !errors.Is(err, account.ErrUnreachable) {
				log.Printf("account: reading the device chain: %v", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-wake:
		}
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
