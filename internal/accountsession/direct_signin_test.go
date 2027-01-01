package accountsession

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"anyremote/internal/account"
	"anyremote/internal/auth"
	"anyremote/internal/devicechain"
)

// Even if an older service returns a creation ticket, one authorization must
// suffice to create the account and activate the first device.
func TestDirectSignIn(t *testing.T) {
	for _, mode := range []string{"direct", "ticket", "incomplete"} {
		t.Run(mode, func(t *testing.T) {
			store, err := auth.LoadOrCreateStore(t.TempDir(), "")
			if err != nil {
				t.Fatal(err)
			}
			s := &Session{Store: store, DeviceName: "Mac", Platform: "mac"}
			var mu sync.Mutex
			var exchanges, creations int
			var device string
			var genesis devicechain.Record
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				out := json.NewEncoder(w)
				switch r.Method + " " + r.URL.Path {
				case "POST /v1/auth/github", "POST /v1/auth/new":
					var req struct {
						Device account.DeviceProof
						Ticket string
					}
					if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Device.AskNew || req.Device.DeviceID == "" {
						t.Error("expected a device proof without a prompt request")
					}
					if r.URL.Path == "/v1/auth/github" {
						exchanges++
						device = req.Device.DeviceID
						if mode == "ticket" {
							_ = out.Encode(account.SignInResult{Ticket: "first"})
							return
						}
					} else {
						creations++
						if req.Ticket != "first" || req.Device.DeviceID != device {
							t.Error("wrong creation ticket or device")
						}
					}
					if mode == "incomplete" {
						_ = out.Encode(account.SignInResult{AccountID: "acct"})
						return
					}
					_ = out.Encode(account.SignInResult{AccountID: "acct", DeviceID: device, NewAccount: true, NeedsGenesis: true,
						AccessToken: "access", RefreshToken: "refresh", AccessExpiresAt: time.Now().Add(time.Hour).Unix()})
				case "POST /v1/chain":
					var req struct{ Record devicechain.Record }
					if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
						t.Error(err)
					}
					genesis = req.Record
					w.WriteHeader(http.StatusOK)
				case "POST /v1/devices/rename":
					var req map[string]string
					if json.NewDecoder(r.Body).Decode(&req) != nil || req["device_id"] != "studio" || (req["name"] != "Lab" && req["name"] != "Stale") {
						t.Error("invalid rename payload")
					}
					w.WriteHeader(http.StatusOK)
				case "GET /v1/me":
					_ = out.Encode(account.Me{AccountID: "acct", DeviceID: device, DeviceStatus: account.StatusActive,
						Devices:    []account.AccountDevice{{DeviceID: "studio", Name: "Lab"}},
						Identities: []account.IdentitySummary{{Provider: "github"}}})
				case "GET /v1/chain":
					_ = out.Encode(map[string]any{"records": []devicechain.Record{genesis}})
				default:
					t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			st, err := s.GitHubSignIn(srv.URL, "code", "verifier")
			if mode == "direct" {
				if _, err := s.RenameDevice("acct", "studio", "Lab"); err != nil {
					t.Fatal(err)
				}
				if _, err := s.RenameDevice("acct", "studio", "Stale"); err == nil {
					t.Fatal("accepted stale readback")
				}
				if _, err := s.RenameDevice("other", "studio", "Lab"); err == nil {
					t.Fatal("accepted a different account")
				}
			}
			mu.Lock()
			defer mu.Unlock()
			if exchanges != 1 || creations > 1 || (creations == 1) != (mode == "ticket") {
				t.Fatalf("exchanges %d, creations %d", exchanges, creations)
			}
			if mode == "incomplete" {
				if err == nil || s.SignedIn() {
					t.Fatal("accepted an incomplete session")
				}
				return
			}
			if err != nil || !s.SignedIn() || st.AccountID != "acct" || st.Provider != "github" || genesis.DeviceID != device {
				t.Fatalf("first sign-in failed: %v, account %q, provider %q", err, st.AccountID, st.Provider)
			}
		})
	}
}

func TestDeviceAliases(t *testing.T) {
	devices := []account.AccountDevice{{DeviceID: "one", Name: "Lab"}, {DeviceID: "two", Name: "Studio"}, {DeviceID: "three", Name: "Lab"}}
	records := []devicechain.Record{{Op: devicechain.OpGenesis, DeviceID: "one", DeviceName: "Studio"}, {Op: devicechain.OpAdd, DeviceID: "two", DeviceName: "Studio"}}
	if names := deviceAliases(devices, records); len(names) != 1 || names["one"] != "Lab" {
		t.Fatal(names)
	}
}
