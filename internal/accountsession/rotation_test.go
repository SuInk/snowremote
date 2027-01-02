package accountsession

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"anyremote/internal/account"
	"anyremote/internal/auth"
)

func TestRefreshRecoveryAfterRestart(t *testing.T) {
	store, err := auth.LoadOrCreateStore(t.TempDir(), "phone")
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Token string          `json:"refresh_token"`
			Proof json.RawMessage `json:"proof"`
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || req.Token != "old" || len(req.Proof) < 10 || r.URL.Path != "/v1/token/refresh" {
			t.Error("missing signed refresh")
			w.WriteHeader(400)
			return
		}
		if calls.Add(1) == 1 {
			// Simulate a truncated response after the server has committed the rotation.
			w.Header().Set("Content-Length", "123")
			_, _ = w.Write([]byte("{"))
			return
		}
		_ = json.NewEncoder(w).Encode(account.RefreshResult{AccessToken: "pending", AccessExpiresAt: time.Now().Add(31 * 24 * time.Hour).Unix(), RefreshToken: "new"})
	}))
	defer srv.Close()
	saved := Saved{ServiceURL: srv.URL, AccountID: "example", RefreshToken: "old"}
	open := func() *Session {
		s := &Session{Store: store, OnSaved: func(next *Saved) {
			if next == nil {
				t.Fatal("lost session")
			}
			saved = *next
		}}
		if err := s.Restore(saved); err != nil {
			t.Fatal(err)
		}
		return s
	}
	if _, err := open().AccessToken(context.Background()); err == nil || saved.RefreshToken != "old" {
		t.Fatal("truncated response replaced credentials")
	}
	s := open()
	for range 3 {
		if _, err := s.AccessToken(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if calls.Load() != 2 || saved.RefreshToken != "new" {
		t.Fatalf("unexpected rotation count %d", calls.Load())
	}
}
