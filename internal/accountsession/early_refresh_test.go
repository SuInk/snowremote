package accountsession

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"anyremote/internal/account"
	"anyremote/internal/auth"
)

func sessionWithExpiry(t *testing.T, remaining time.Duration, handler http.HandlerFunc) *Session {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	store, err := auth.LoadOrCreateStore(t.TempDir(), "sample")
	if err != nil {
		t.Fatal(err)
	}
	s := &Session{Store: store}
	if err = s.Restore(Saved{ServiceURL: srv.URL, AccountID: "example", RefreshToken: "old", AccessToken: "valid", AccessExpiresAt: time.Now().Add(remaining).Unix()}); err != nil {
		t.Fatal(err)
	}
	return s
}

func writeRotation(w http.ResponseWriter) {
	_ = json.NewEncoder(w).Encode(account.RefreshResult{AccessToken: "updated", AccessExpiresAt: time.Now().Add(8 * time.Hour).Unix(), RefreshToken: "new"})
}

func TestEarlyRefreshBeforeExpiry(t *testing.T) {
	var calls atomic.Int32
	s := sessionWithExpiry(t, 11*time.Minute, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/token/refresh" {
			t.Error("wrong endpoint")
		}
		calls.Add(1)
		writeRotation(w)
	})
	s.RefreshIfDue(t.Context())
	if calls.Load() != 0 {
		t.Fatal("early outside window")
	}
	s.cur.AccessExpiresAt = time.Now().Add(10 * time.Minute).Unix()
	s.RefreshIfDue(t.Context())
	if calls.Load() != 1 || s.Current().RefreshToken != "new" {
		t.Fatal("idle device did not refresh before expiry")
	}
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			if token, err := s.AccessToken(t.Context()); err != nil || token != "updated" {
				t.Error("missing rotated token", err)
			}
		})
	}
	wg.Wait()
	if calls.Load() != 1 {
		t.Fatal("repeated refresh")
	}
}

func TestTemporaryRefreshFailureKeepsLogin(t *testing.T) {
	var calls atomic.Int32
	s := sessionWithExpiry(t, 9*time.Minute, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		writeRotation(w)
	})
	for range 3 {
		token, err := s.AccessToken(t.Context())
		if err != nil || token != "valid" || s.Current().RefreshToken != "old" {
			t.Fatal("temporary outage discarded a usable token", err)
		}
	}
	s.RefreshIfDue(t.Context())
	if calls.Load() != 1 {
		t.Fatal("retry storm")
	}
	s.retryAfter = time.Now().Add(-time.Second)
	s.RefreshIfDue(t.Context())
	if calls.Load() != 2 || s.Current().RefreshToken != "new" {
		t.Fatal("did not retry")
	}
}

func TestEarlyRevokeAndOfflineExpiry(t *testing.T) {
	for _, code := range []int{401, 503} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			s := sessionWithExpiry(t, time.Minute, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(code) })
			s.RefreshIfDue(context.Background())
			if code == 401 {
				if s.SignedIn() {
					t.Fatal("revoked credentials retained")
				}
				return
			}
			if !s.SignedIn() {
				t.Fatal("signed out offline")
			}
			s.cur.AccessExpiresAt = time.Now().Add(-time.Minute).Unix()
			token, err := s.AccessToken(t.Context())
			if token != "" || err == nil || !s.SignedIn() {
				t.Fatal("used expired token or lost sign-in")
			}
		})
	}
}

func TestMeRejectionDoesNotClearFreshRotation(t *testing.T) {
	s := sessionWithExpiry(t, time.Hour, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/token/refresh" {
			writeRotation(w)
			return
		}
		w.WriteHeader(401)
	})
	if _, err := s.Status(); err == nil || !s.SignedIn() || s.Current().RefreshToken != "new" {
		t.Fatal("access rejection erased refreshed credentials")
	}
}

func setLifetime(t *testing.T, s *Session, lifetime, elapsed time.Duration) {
	t.Helper()
	issued := time.Now().Add(-elapsed)
	saved := *s.Current()
	saved.AccessExpiresAt = issued.Add(lifetime).Unix()
	raw, err := json.Marshal(account.Claims{IssuedAt: issued.Unix(), ExpiresAt: saved.AccessExpiresAt, Status: account.StatusActive})
	if err != nil {
		t.Fatal(err)
	}
	saved.AccessToken = "x." + base64.RawURLEncoding.EncodeToString(raw) + ".y"
	if err := s.Restore(saved); err != nil {
		t.Fatal(err)
	}
}

func TestHalfLifeAfterRestore(t *testing.T) {
	for _, life := range []time.Duration{time.Hour, 8 * time.Hour, 31 * 24 * time.Hour} {
		t.Run(life.String(), func(t *testing.T) {
			var calls atomic.Int32
			s := sessionWithExpiry(t, life, func(w http.ResponseWriter, r *http.Request) { calls.Add(1); writeRotation(w) })
			setLifetime(t, s, life, life/2-time.Minute)
			s.RefreshIfDue(t.Context())
			if calls.Load() != 0 {
				t.Fatal("refreshed before halfway")
			}
			setLifetime(t, s, life, life/2)
			s.RefreshIfDue(t.Context())
			if calls.Load() != 1 || s.Current().RefreshToken != "new" {
				t.Fatal("missed halfway refresh")
			}
		})
	}
}

func TestHalfLifeRetryBackoff(t *testing.T) {
	s := sessionWithExpiry(t, 8*time.Hour, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) })
	setLifetime(t, s, 8*time.Hour, 4*time.Hour)
	for _, seconds := range []int{30, 60, 120, 240, 300, 300} {
		s.retryAfter = time.Time{}
		s.RefreshIfDue(t.Context())
		if s.retryDelay != time.Duration(seconds)*time.Second || !s.SignedIn() {
			t.Fatal("unexpected retry", s.retryDelay)
		}
	}
}

func TestNetworkAvailableRetriesWithoutWaitingForBackoff(t *testing.T) {
	var calls atomic.Int32
	s := sessionWithExpiry(t, 9*time.Minute, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		writeRotation(w)
	})
	saved := make(chan Saved, 1)
	s.OnSaved = func(sv *Saved) { saved <- *sv }

	s.RefreshIfDue(t.Context())
	s.RefreshIfDue(t.Context())
	if calls.Load() != 1 {
		t.Fatal("timer ignored backoff")
	}

	s.NetworkAvailable()
	s.NetworkAvailable()
	select {
	case sv := <-saved:
		if sv.RefreshToken != "new" || calls.Load() != 2 {
			t.Fatal("network recovery did not save exactly one refresh")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("network recovery did not retry before backoff elapsed")
	}
}
