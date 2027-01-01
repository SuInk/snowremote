package mobilecore

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"anyremote/internal/account"
)

// The account API and the browser callback can have different origins. Each
// provider can move independently, including on clients installed before rollout.
func TestMobileWebCallbacks(t *testing.T) {
	for _, origin := range []string{"https://anyremote.0oq.net", "https://auth.snowremote.com"} {
		t.Run(origin, func(t *testing.T) {
			provider := func(name string) *account.GitHubProvider {
				return &account.GitHubProvider{ClientID: name, RedirectURI: origin + "/v1/auth/" + name + "/callback"}
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/v1/auth/providers" {
					http.NotFound(w, r)
					return
				}
				_ = json.NewEncoder(w).Encode(account.Providers{
					Apple: true, AppleWeb: provider("apple"), GitHub: provider("github"),
					Discord: provider("discord"), X: provider("x"), Vercel: provider("vercel"),
				})
			}))
			defer srv.Close()
			c := new(Core)
			for name, begin := range map[string]func(string) (string, error){
				"apple": c.AccountAppleBegin, "github": c.AccountGitHubBegin, "discord": c.AccountDiscordBegin,
				"x":      func(service string) (string, error) { return c.AccountCodeBegin(service, "x") },
				"vercel": func(service string) (string, error) { return c.AccountCodeBegin(service, "vercel") },
			} {
				page, err := begin(srv.URL)
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				u, err := url.Parse(page)
				if err != nil {
					t.Fatal(err)
				}
				if got := u.Query().Get("redirect_uri"); got != provider(name).RedirectURI {
					t.Errorf("%s redirect_uri %q", name, got)
				}
			}
		})
	}
}

func TestGoogleIOSRollout(t *testing.T) {
	const oldID = "legacy.apps.googleusercontent.com"
	const newID = "snow.apps.googleusercontent.com"
	for _, tc := range []struct{ name, old, new, want string }{
		{"old server", oldID, "", oldID}, {"both", oldID, newID, newID}, {"new only", "", newID, newID}, {"web only", "", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_ = json.NewEncoder(w).Encode(account.Providers{Google: true, GoogleClients: &account.GoogleClients{IOSClientID: tc.old, SnowRemoteIOSClientID: tc.new, WebClientID: "web"}})
			}))
			defer srv.Close()
			c := new(Core)
			raw, err := c.AccountProvidersJSON(srv.URL)
			if err != nil {
				t.Fatal(err)
			}
			var p account.Providers
			if err := json.Unmarshal([]byte(raw), &p); err != nil {
				t.Fatal(err)
			}
			if gc := p.GoogleClients; gc == nil || gc.IOSClientID != tc.want || gc.WebClientID != "web" {
				t.Fatal("unexpected native provider configuration")
			}
			page, err := c.AccountGoogleBegin(srv.URL)
			if tc.want == "" {
				if err != errNoProvider {
					t.Fatalf("web-only client: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			var start GoogleStart
			if err := json.Unmarshal([]byte(page), &start); err != nil {
				t.Fatal(err)
			}
			u, err := url.Parse(start.URL)
			if err != nil {
				t.Fatal(err)
			}
			scheme := "com.googleusercontent.apps.legacy"
			if tc.want == newID {
				scheme = "com.googleusercontent.apps.snow"
			}
			if u.Query().Get("client_id") != tc.want || start.CallbackScheme != scheme || u.Query().Get("redirect_uri") != scheme+":/oauth2redirect" {
				t.Fatal("OAuth request and callback scheme must use the same iOS client")
			}
		})
	}
}
