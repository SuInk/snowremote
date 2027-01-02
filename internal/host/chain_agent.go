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
	ServiceURL   string // e.g. https://snowremote.com
	AccountID    string
	RefreshToken string
	// SaveRefreshToken keeps the rotated refresh token (in the Keychain); called on every refresh.
	// The old one stops working at once, so it must be kept before the next refresh.
	SaveRefreshToken func(token string)
}

type chainAgent struct {
	mu       sync.Mutex
	cancel   context.CancelFunc
	wake     chan struct{}
	lastErr  string
	lastOK   time.Time
	refresh  func()    // SetChainRefresh
	caughtUp time.Time // when a connecting device last had the chain read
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
	cl := &account.Client{BaseURL: account.MigrateService(sess.ServiceURL)}
	refresh := sess.RefreshToken
	tick := time.NewTicker(chainRefreshEvery)
	defer tick.Stop()
	for {
		err := func() error {
			rctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			// A fresh access token each time: refreshing is what tells us we were signed out.
			signer, err := devicechain.DeviceSigner(s.auth.Identity().PrivateKey)
			if err != nil {
				return err
			}
			res, err := cl.RefreshSigned(rctx, refresh, signer)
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
				// Taken off the account, or the account is gone. Any device on it can do that, so the
				// ones let in here stay; no new one can ask through it.
				log.Printf("account: signed out of the account service (%v); dropping the account chain", err)
				s.LoseAccountChain()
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

// RestoreAccountAccess runs before the embedded host starts listening.
// The TLS handshake still proves ownership of each saved device key.
func (s *Server) RestoreAccountAccess(accountID, deviceID string) {
	if s.auth.RestoreAccountAccess(accountID, deviceID) {
		s.accountReady.Store(true)
	}
}

// SetAccountChain updates the verified device list from the account service.
// Active devices can connect automatically when account access is enabled.
func (s *Server) SetAccountChain(accountID string, recs []devicechain.Record) error {
	s.auth.KeepAccess()
	if err := s.auth.SetAccountChain(accountID, recs); err != nil {
		return err
	}
	s.accountReady.Store(true)
	s.dropUntrustedAccountClients()
	return nil
}

// SetChainRefresh sets what reads the account's chain anew from the service, in the background, and hands
// it to SetAccountChain: used when a device connects that knows of records this computer lacks. Without it
// the computer's own sign-in (SetAccountSession) does.
func (s *Server) SetChainRefresh(fn func()) {
	s.chainAgent.mu.Lock()
	s.chainAgent.refresh = fn
	s.chainAgent.mu.Unlock()
}

const (
	chainCatchUpWait  = 4 * time.Second  // how long a connecting device waits for the newer chain
	chainCatchUpEvery = 10 * time.Second // anyone can say they know more: the service isn't asked more often
)

// catchUpChain has the chain read from the service, and waits until this computer is no longer behind
// (seq, head) or that takes too long.
func (s *Server) catchUpChain(seq uint64, head string) {
	a := &s.chainAgent
	a.mu.Lock()
	refresh, own := a.refresh, a.wake != nil
	due := time.Since(a.caughtUp) >= chainCatchUpEvery
	if (refresh != nil || own) && due {
		a.caughtUp = time.Now()
	}
	a.mu.Unlock()
	if refresh == nil && !own {
		return
	}
	if due {
		if refresh != nil {
			refresh()
		} else {
			s.RefreshAccountChain()
		}
	}
	for end := time.Now().Add(chainCatchUpWait); s.auth.ChainWants(seq, head) && time.Now().Before(end); {
		time.Sleep(50 * time.Millisecond)
	}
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

// LoseAccountChain forgets the account chain when the account service no longer knows this computer's
// sign-in: the devices let in here stay in (auth.LoseAccountChain).
func (s *Server) LoseAccountChain() {
	s.auth.LoseAccountChain()
	s.dropUntrustedAccountClients()
}

// ClearAccountChain forgets the account chain (the person signed out here) and drops the devices let in through it.
func (s *Server) ClearAccountChain() {
	s.accountReady.Store(false)
	s.auth.ClearAccountChain()
	s.dropUntrustedAccountClients()
}

// dropUntrustedAccountClients disconnects clients that were let in through the account and no longer are,
// or that a removal from it shut out.
func (s *Server) dropUntrustedAccountClients() {
	s.clientsMu.Lock()
	var drop []*clientConn
	for c := range s.clients {
		if c.authed && (c.viaAccount || s.auth.RemovedFromAccount(c.deviceID)) && !s.trustedNow(c.deviceID, c.devicePub) {
			drop = append(drop, c)
		}
	}
	s.clientsMu.Unlock()
	for _, c := range drop {
		c.close()
	}
}
