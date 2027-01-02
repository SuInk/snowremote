package oauth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestGitHubFlowChecksState(t *testing.T) {
	f := BeginGitHub("gh-client", "https://acct.example/v1/auth/github/callback")
	u, _ := url.Parse(f.URL)
	q := u.Query()
	if q.Get("client_id") != "gh-client" || q.Get("code_challenge_method") != "S256" || q.Get("state") != f.State {
		t.Fatalf("authorize URL %s", f.URL)
	}
	sum := sha256.Sum256([]byte(f.Verifier))
	if q.Get("code_challenge") != base64.RawURLEncoding.EncodeToString(sum[:]) {
		t.Fatal("challenge isn't the verifier's")
	}
	if _, err := f.CodeFromURL("anyremote://auth/github?code=abc&state=other"); err != ErrMismatch {
		t.Fatalf("someone else's state: %v", err)
	}
	if _, err := f.CodeFromURL("anyremote://auth/github?error=access_denied&state=" + f.State); err != ErrCanceled {
		t.Fatalf("denied: %v", err)
	}
	code, err := f.CodeFromURL("anyremote://auth/github?code=abc&state=" + url.QueryEscape(f.State))
	if err != nil || code != "abc" {
		t.Fatalf("code %q %v", code, err)
	}
}

func TestGoogleIOSRedirect(t *testing.T) {
	if got := GoogleIOSRedirect("123-abc.apps.googleusercontent.com"); got != "com.googleusercontent.apps.123-abc:/oauth2redirect" {
		t.Fatal(got)
	}
}

// The browser comes back to the loopback address with a code, which is traded for the ID token.
func TestGoogleLoopback(t *testing.T) {
	var gotForm url.Values
	token := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		gotForm = r.PostForm
		_ = json.NewEncoder(w).Encode(map[string]string{"id_token": "the-id-token"})
	}))
	defer token.Close()
	old := GoogleTokenURL
	GoogleTokenURL = token.URL
	defer func() { GoogleTokenURL = old }()

	var hashedNonce string
	browser := func(page string) error {
		u, _ := url.Parse(page)
		q := u.Query()
		hashedNonce = q.Get("nonce")
		// Google's answer, as the browser follows it.
		go func() {
			resp, err := http.Get(q.Get("redirect_uri") + "?code=g-code&state=" + url.QueryEscape(q.Get("state")))
			if err == nil {
				resp.Body.Close()
			}
		}()
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tok, raw, err := GoogleLoopback(ctx, "desk-client", "desk-secret", browser)
	if err != nil {
		t.Fatal(err)
	}
	if tok != "the-id-token" {
		t.Fatalf("token %q", tok)
	}
	sum := sha256.Sum256([]byte(raw))
	if hashedNonce == "" || hashedNonce != strings.ToLower(hexOf(sum[:])) {
		t.Fatal("the page wasn't given the nonce's hash")
	}
	if gotForm.Get("code") != "g-code" || gotForm.Get("client_secret") != "desk-secret" || gotForm.Get("code_verifier") == "" {
		t.Fatalf("token request %v", gotForm)
	}
}

func hexOf(b []byte) string {
	const digits = "0123456789abcdef"
	out := make([]byte, 0, len(b)*2)
	for _, c := range b {
		out = append(out, digits[c>>4], digits[c&15])
	}
	return string(out)
}

func TestGoogleLoopbackCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	_, _, err := GoogleLoopback(ctx, "c", "s", func(string) error { cancel(); return nil })
	if err != ErrCanceled {
		t.Fatalf("want canceled, got %v", err)
	}
}

func TestGitHubAsksForTheAccount(t *testing.T) {
	f := BeginGitHub("gh-client", "https://acct.example/v1/auth/github/callback")
	u, err := url.Parse(f.URL)
	if err != nil {
		t.Fatal(err)
	}
	if got := u.Query().Get("prompt"); got != "select_account" {
		t.Fatalf("prompt = %q, want select_account", got)
	}
}

func TestStartGoogleBounce(t *testing.T) {
	f, closer, err := StartGoogleBounce("desk-client", "desk-secret", "snowremote://auth/google")
	if err != nil {
		t.Fatal(err)
	}
	defer closer.Close()
	u, err := url.Parse(f.URL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	hc := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	bad, err := hc.Get(q.Get("redirect_uri") + "?code=wrong&state=wrong")
	if err != nil {
		t.Fatal(err)
	}
	bad.Body.Close()
	if bad.StatusCode != http.StatusBadRequest {
		t.Fatal("accepted wrong state")
	}
	resp, err := hc.Get(q.Get("redirect_uri") + "?code=bounce-code&state=" + url.QueryEscape(q.Get("state")))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != 200 || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatal("missing callback page")
	}
	match := regexp.MustCompile(`href="([^"]+)"`).FindSubmatch(body)
	if len(match) != 2 || !strings.Contains(string(body), "location.replace") {
		t.Fatal("missing callback links")
	}
	if html.UnescapeString(string(match[1])) != "snowremote://auth/google" || strings.Contains(string(body), "bounce-code") {
		t.Fatal("callback code exposed in the browser page")
	}
	loc := closer.TakeCallback()
	if loc == "" || closer.TakeCallback() != "" {
		t.Fatal("manual callback must be available once")
	}
	if !strings.HasPrefix(loc, "snowremote://auth/google?") {
		t.Fatal("wrong app link")
	}
	code, err := f.CodeFromURL(loc)
	if err != nil || code != "bounce-code" {
		t.Fatalf("CodeFromURL(%q) = %q, %v", loc, code, err)
	}
}

func TestGoogleLoopbackDoesNotClaimSuccessBeforeTokenExchange(t *testing.T) {
	token := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	defer token.Close()
	old := GoogleTokenURL
	GoogleTokenURL = token.URL
	defer func() { GoogleTokenURL = old }()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var page string
	tok, _, err := GoogleLoopback(ctx, "test", "test", func(raw string) error {
		u, _ := url.Parse(raw)
		q := u.Query()
		resp, e := http.Get(q.Get("redirect_uri") + "?code=test&state=" + url.QueryEscape(q.Get("state")))
		if e != nil {
			return e
		}
		defer resp.Body.Close()
		b, e := io.ReadAll(resp.Body)
		page = string(b)
		return e
	})
	if err == nil || tok != "" || strings.Contains(page, "已登录") || !strings.Contains(page, "Return to SnowRemote") {
		t.Fatal("incorrect callback status")
	}
}
