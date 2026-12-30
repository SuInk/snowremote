package account

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Exercise the client methods that share a file with service code upstream.
func TestSignInTickets(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Ticket string      `json:"ticket"`
			Device DeviceProof `json:"device"`
		}
		if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&req) != nil {
			t.Error("expected a JSON POST")
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		auth := r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/v1/auth/new":
			if auth != "" || req.Ticket != "create" || req.Device.DeviceID != "phone" {
				t.Error("unexpected sign-up request")
			}
			_, _ = w.Write([]byte(`{"account_id":"alice","access_token":"session"}`))
		case "/v1/identities/ticket":
			if auth != "Bearer session" || req.Ticket != "link" {
				t.Error("unexpected link request")
			}
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"error":"already linked","merge":{"ticket":"merge","devices":["Phone"]}}`))
		case "/v1/account/merge":
			if auth != "Bearer session" || req.Ticket != "merge" {
				t.Error("unexpected merge request")
			}
			w.WriteHeader(http.StatusGone)
			_ = json.NewEncoder(w).Encode(map[string]string{"error": ErrMergeExpired.Msg})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := Client{BaseURL: srv.URL}
	st, err := c.CreateFromTicket(t.Context(), "create", DeviceProof{DeviceID: "phone"})
	if err != nil || st.AccountID != "alice" {
		t.Fatalf("create account: %v", err)
	}
	err = c.LinkTicket(t.Context(), st.AccessToken, "link")
	var api *Error
	if !errors.As(err, &api) || api.Status != http.StatusConflict || api.Merge == nil || len(api.Merge.Devices) != 1 {
		t.Fatalf("expected a merge offer: %v", err)
	}
	if err := c.MergeAccount(t.Context(), st.AccessToken, api.Merge.Ticket); !errors.Is(err, ErrMergeExpired) {
		t.Fatalf("expected expired ticket: %v", err)
	}
}
