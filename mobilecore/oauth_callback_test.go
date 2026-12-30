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
