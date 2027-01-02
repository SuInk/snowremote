package accountsession

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"anyremote/internal/auth"
)

func TestRefreshFailureSignOut(t *testing.T) {
	for _, code := range []int{http.StatusUnauthorized, http.StatusServiceUnavailable, http.StatusGatewayTimeout} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/token/refresh" {
					t.Errorf("unexpected request %s", r.URL.Path)
				}
				w.WriteHeader(code)
			}))
			defer srv.Close()
			store, err := auth.LoadOrCreateStore(t.TempDir(), "sample")
			if err != nil {
				t.Fatal(err)
			}
			cleared := false
			s := Session{Store: store, OnSaved: func(saved *Saved) { cleared = saved == nil }}
			if err := s.Restore(Saved{ServiceURL: srv.URL, AccountID: "example", RefreshToken: "sample"}); err != nil {
				t.Fatal(err)
			}
			if _, err := s.Status(); err == nil {
				t.Fatal("expected failure")
			}
			revoked := code == http.StatusUnauthorized
			if s.SignedIn() == revoked || cleared != revoked {
				t.Fatalf("signed in %t cleared %t", s.SignedIn(), cleared)
			}
		})
	}
}
