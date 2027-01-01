package uiapp

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"anyremote/internal/account"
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
	func() {
		defer english.Store(english.Swap(true))
		see("Finish signing in with GitHub in your browser")
		if strings.Contains(strings.Join(tt.Texts(), " "), "%!") {
			t.Fatal("GitHub sign-in showed a formatting error")
		}
	}()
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

func TestSignInCallbackLinks(t *testing.T) {
	for _, scheme := range []string{"snowremote", "anyremote"} {
		for _, provider := range []string{"apple", "github", "discord", "vercel", "x", "passkey"} {
			link := scheme + "://auth/" + provider + "?state=abc&code=123"
			if oauthCallback(link) != provider || isEmailLink(link) {
				t.Errorf("wrong route for %s", link)
			}
		}
		if !isEmailLink(scheme + "://auth/email?verified=1") {
			t.Errorf("missing email link for %s", scheme)
		}
	}
	for _, link := range []string{
		"https://auth/apple", "snowremote://other/apple", "snowremote://user@auth/apple",
		"anyremote://auth:8080/github", "anyremote://auth/github2", "snowremote://auth/apple/more",
		"anyremote://auth/email-other", "snowremote://auth/email%2Fmore",
	} {
		if oauthCallback(link) != "" || isEmailLink(link) {
			t.Errorf("unexpected sign-in link %s", link)
		}
	}
}

func TestSignInBrowserTargets(t *testing.T) {
	for _, raw := range []string{"https://example.org/login?state=a%2Fb&prompt=select_account", "http://127.0.0.1:8888/login"} {
		if !validSignInURL(raw) {
			t.Errorf("rejected %q", raw)
		}
	}
	for _, raw := range []string{"", "file:///C:/test", "custom:open", "https:///abc", "https://user@example.org", "https://example.org/\x00", "https://example.org/\"arg"} {
		if validSignInURL(raw) {
			t.Errorf("accepted %q", raw)
		}
	}
}
