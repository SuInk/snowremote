package uiapp

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/account"
	"anyremote/internal/oauth"
)

func TestSignInBrowserFallback(t *testing.T) {
	a := newTestApp(t)
	a.simulateMobile = false
	a.page = navDevices
	a.oauth.providers = &account.Providers{GitHub: &account.GitHubProvider{
		ClientID: "gh-client", RedirectURI: "https://example.org/v1/auth/github/callback",
	}}
	a.oauth.providersAt = time.Now()
	tt := ui.NewTesterWith(a.View, 1120, 760, ui.TesterOptions{})
	a.openSignIn()
	see := func(s string) {
		t.Helper()
		if !pump(t, tt, time.Second, func() bool { return tt.HasText(s) }) {
			t.Fatalf("missing %q", s)
		}
	}
	click := func(s string) {
		t.Helper()
		see(s)
		if err := tt.Click(s); err != nil {
			t.Fatal(err)
		}
	}
	tt.SetClipboard("unchanged")
	tt.FailOpenURL(errors.New("could not open private-url"))
	click("使用 GitHub 登录")
	see("无法打开浏览器，请复制登录链接手动打开。")
	if strings.Contains(strings.Join(tt.Texts(), " "), "private-url") || tt.Clipboard() != "unchanged" {
		t.Fatal("showed the raw browser error or copied without a click")
	}
	snap(t, tt, "desktop_signin_browser_failed.png")
	flow := a.oauth.flow
	tt.FailClipboard(errors.New("busy"))
	click("复制登录链接")
	see("复制失败，请重试。")
	tt.FailClipboard(nil)
	click("复制登录链接")
	see("链接已复制，请在本机浏览器中打开。")
	if tt.Clipboard() != flow.URL {
		t.Fatal("copied the wrong sign-in URL")
	}
	tt.FailOpenURL(nil)
	click("重新打开")
	see("在浏览器里完成 GitHub 登录")
	see("复制登录链接")
	if urls := tt.OpenedURLs(); len(urls) != 2 || urls[1] != flow.URL || a.oauth.flow != flow {
		t.Fatal("retry must preserve the original authorization flow")
	}
	a.cancelOAuth()
	tt.Frame()
	if tt.HasText("复制登录链接") || a.oauth.page != nil || a.oauth.open != "" {
		t.Fatal("cancel left a pending login link")
	}
}

// githubStub is GitHub for one sign-in: a code the test hands out, bound to the PKCE verifier.
type githubStub struct {
	mu       sync.Mutex
	code     string
	verifier string
}

func (g *githubStub) serve(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	switch {
	case r.URL.Path == "/login/oauth/access_token":
		_ = r.ParseForm()
		if r.PostForm.Get("code") != g.code || r.PostForm.Get("code_verifier") != g.verifier || g.code == "" {
			_ = json.NewEncoder(w).Encode(map[string]string{"error": "bad_verification_code"})
			return
		}
		g.code = ""
		_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "gho_test"})
	case r.URL.Path == "/user":
		_ = json.NewEncoder(w).Encode(map[string]any{"id": 4242, "login": "octo"})
	case r.URL.Path == "/user/emails":
		_ = json.NewEncoder(w).Encode([]map[string]any{{"email": "octo@example.com", "primary": true, "verified": true}})
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// 登录 › 使用 GitHub 登录 opens GitHub's page; the deep link GitHub's answer comes back as signs the
// Mac in, and a first sign-in makes the account.
func TestMacSignInWithGitHub(t *testing.T) {
	gh := &githubStub{}
	ghSrv := httptest.NewServer(http.HandlerFunc(gh.serve))
	t.Cleanup(ghSrv.Close)
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	svc := httptest.NewServer(nil)
	t.Cleanup(svc.Close)
	github, err := account.NewGitHub(account.GitHubConfig{ClientID: "gh-client", ClientSecret: "gh-secret",
		RedirectURI: svc.URL + "/v1/auth/github/callback", WebURL: ghSrv.URL, APIURL: ghSrv.URL})
	if err != nil {
		t.Fatal(err)
	}
	svc.Config.Handler = account.NewAPI(account.NewService(account.NewMemoryStore(), account.Config{Issuer: svc.URL, SigningKey: key, GitHub: github}))

	a := newTestApp(t)
	a.simulateMobile = false
	a.settings.AccountService = svc.URL
	a.page = navDevices
	tt := ui.NewTesterWith(a.View, 1120, 760, ui.TesterOptions{})
	tt.SetScale(2)
	a.openSignIn()
	if !pump(t, tt, 3*time.Second, func() bool { return tt.HasText("使用 GitHub 登录") }) {
		t.Fatalf("no GitHub button; texts: %v", tt.Texts())
	}
	if tt.HasText("使用 Google 登录") {
		t.Fatal("Google offered though the service doesn't take it")
	}
	snap(t, tt, "desktop_signin_oauth.png")
	if err := tt.Click("使用 GitHub 登录"); err != nil {
		t.Fatal(err)
	}
	pump(t, tt, time.Second, func() bool { return len(tt.OpenedURLs()) > 0 })
	opened := tt.OpenedURLs()
	if len(opened) != 1 || !strings.HasPrefix(opened[0], oauth.GitHubAuthorizeURL+"?") {
		t.Fatalf("opened %v", opened)
	}
	u, _ := url.Parse(opened[0])
	state := u.Query().Get("state")
	if u.Query().Get("client_id") != "gh-client" || state == "" {
		t.Fatalf("authorize URL %s", opened[0])
	}
	// The buttons stay put while the page is out; the foot says where to finish, with 重新打开.
	if !pump(t, tt, time.Second, func() bool { return tt.HasText("在浏览器里完成 GitHub 登录") && tt.HasText("重新打开") }) {
		t.Fatalf("no waiting note; texts: %v", tt.Texts())
	}
	if !tt.HasText("使用 GitHub 登录") {
		t.Fatalf("the button went away while waiting; texts: %v", tt.Texts())
	}
	snap(t, tt, "desktop_signin_waiting.png")
	// The ways are kept for the next start, whose sign-in shows them at once.
	if a.settings.SignInProviders == nil || a.settings.SignInProviders.GitHub == nil {
		t.Fatalf("providers not kept: %+v", a.settings.SignInProviders)
	}

	// A link with another state is not this sign-in's answer.
	gh.mu.Lock()
	gh.code, gh.verifier = "the-code", a.oauth.flow.Verifier
	gh.mu.Unlock()
	a.HandleOpenURL("anyremote://auth/github?code=the-code&state=forged")
	pump(t, tt, 300*time.Millisecond, func() bool { return a.acctErr != "" })
	if a.signedIn() || a.acctErr == "" {
		t.Fatalf("a forged answer: signed in %v, err %q", a.signedIn(), a.acctErr)
	}

	// Again, and GitHub answers.
	_ = tt.Click("使用 GitHub 登录")
	pump(t, tt, time.Second, func() bool { return a.oauth.flow != nil })
	gh.mu.Lock()
	gh.code, gh.verifier = "the-code", a.oauth.flow.Verifier
	gh.mu.Unlock()
	a.HandleOpenURL("anyremote://auth/github?code=the-code&state=" + url.QueryEscape(a.oauth.flow.State))
	// GitHub is new to the service: nothing is made before the person says so.
	if !pump(t, tt, 10*time.Second, func() bool { return tt.HasText("以前用过 SnowRemote 吗？") }) || a.signedIn() {
		t.Fatalf("not asked; signed in %v, err %q; texts: %v", a.signedIn(), a.acctErr, tt.Texts())
	}
	snap(t, tt, "desktop_newway_ask.png")
	if err := tt.Click("第一次用"); err != nil {
		t.Fatal(err)
	}
	if !pump(t, tt, 10*time.Second, func() bool { return a.signedIn() && !a.signInOpen && !tt.HasText("请抄下恢复码") }) {
		t.Fatalf("after GitHub: signed in %v, dialog %v, err %q; texts: %v", a.signedIn(), a.signInOpen, a.acctErr, tt.Texts())
	}
}
