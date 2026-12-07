// Package oauth is the apps' side of signing in to the account service with GitHub or Google: it opens
// the provider's page and brings back what the service checks (a GitHub code with its PKCE verifier, a
// Google ID token with its nonce). The service (internal/account) does the rest.
//
//   - GitHub: the browser goes to GitHub's authorize page; GitHub sends it to the service's callback,
//     which bounces it to anyremote://auth/github?code=…&state=… — a deep link the app hands to Finish.
//   - Google on a computer: a "Desktop app" client, answered on a loopback address (GoogleLoopback).
//   - Google on an iPhone: an "iOS" client in a web-auth session, answered to the reversed client ID
//     as a URL scheme (Begin, then Finish with the URL the session got).
//   - Google on Android: Credential Manager hands the ID token straight over; it only needs a nonce
//     (NewNonce).
package oauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var (
	// ErrCanceled means the sign-in was given up, on the provider's page or in the app.
	ErrCanceled = errors.New("已取消登录")
	// ErrMismatch means an answer came back that this sign-in didn't ask for.
	ErrMismatch = errors.New("登录回来的结果对不上，请重新登录")
)

// Endpoints of the providers; tests point them elsewhere.
var (
	GitHubAuthorizeURL  = "https://github.com/login/oauth/authorize"
	DiscordAuthorizeURL = "https://discord.com/oauth2/authorize"
	XAuthorizeURL       = "https://x.com/i/oauth2/authorize"
	VercelAuthorizeURL  = "https://vercel.com/oauth/authorize"
	GoogleAuthorizeURL  = "https://accounts.google.com/o/oauth2/v2/auth"
	GoogleTokenURL      = "https://oauth2.googleapis.com/token"
	AppleAuthorizeURL   = "https://appleid.apple.com/auth/authorize"
)

func random(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// Nonce is the raw nonce the service is sent and its SHA-256 (hex) the provider puts in the ID token.
type Nonce struct {
	Raw    string
	Hashed string
}

// NewNonce makes a nonce for one Google sign-in.
func NewNonce() Nonce {
	raw := random(32)
	sum := sha256.Sum256([]byte(raw))
	return Nonce{Raw: raw, Hashed: hex.EncodeToString(sum[:])}
}

// Flow is one sign-in on its way: what the page was opened with, to check the answer against.
type Flow struct {
	Provider    string // "github", "discord", "x", "vercel", "passkey" or "google"
	URL         string // the page to open
	RedirectURI string
	State       string
	Verifier    string // PKCE
	Nonce       Nonce  // Google
	clientID    string
	secret      string
}

func challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// BeginGitHub starts a GitHub sign-in with the OAuth app the service gave (/v1/auth/providers).
func BeginGitHub(clientID, redirectURI string) *Flow {
	f := &Flow{Provider: "github", RedirectURI: redirectURI, State: random(24), Verifier: random(48), clientID: clientID}
	q := url.Values{
		"client_id": {clientID}, "redirect_uri": {redirectURI}, "state": {f.State},
		"scope": {"read:user user:email"}, "allow_signup": {"true"},
		"code_challenge": {challenge(f.Verifier)}, "code_challenge_method": {"S256"},
		// The account picker every time, as Google's: the browser's GitHub account may not be the one meant.
		"prompt": {"select_account"},
	}
	f.URL = GitHubAuthorizeURL + "?" + q.Encode()
	return f
}

// BeginDiscord starts a Discord sign-in with the application the service gave (/v1/auth/providers).
// Like GitHub, Discord answers the service's callback, which bounces to anyremote://auth/discord.
func BeginDiscord(clientID, redirectURI string) *Flow {
	f := &Flow{Provider: "discord", RedirectURI: redirectURI, State: random(24), Verifier: random(48), clientID: clientID}
	q := url.Values{
		"response_type": {"code"}, "client_id": {clientID}, "redirect_uri": {redirectURI}, "state": {f.State},
		"scope": {"identify email"}, "code_challenge": {challenge(f.Verifier)}, "code_challenge_method": {"S256"},
	}
	f.URL = DiscordAuthorizeURL + "?" + q.Encode()
	return f
}

// BeginX starts a Sign in with X, answered like GitHub's (anyremote://auth/x).
func BeginX(clientID, redirectURI string) *Flow {
	return beginCode("x", XAuthorizeURL, clientID, redirectURI, "users.read tweet.read")
}

// BeginVercel starts a Sign in with Vercel, answered like GitHub's (anyremote://auth/vercel).
func BeginVercel(clientID, redirectURI string) *Flow {
	return beginCode("vercel", VercelAuthorizeURL, clientID, redirectURI, "openid email profile")
}

func beginCode(provider, authorize, clientID, redirectURI, scope string) *Flow {
	f := &Flow{Provider: provider, RedirectURI: redirectURI, State: random(24), Verifier: random(48), clientID: clientID}
	q := url.Values{
		"response_type": {"code"}, "client_id": {clientID}, "redirect_uri": {redirectURI}, "state": {f.State},
		"scope": {scope}, "code_challenge": {challenge(f.Verifier)}, "code_challenge_method": {"S256"},
	}
	f.URL = authorize + "?" + q.Encode()
	return f
}

// BeginPasskey starts a passkey sign-in on the account service's page at serviceURL (signup: the page
// opens on making a new account). It answers to anyremote://auth/passkey like GitHub's.
func BeginPasskey(serviceURL string, signup bool) *Flow {
	f := &Flow{Provider: "passkey", State: random(24), Verifier: random(48)}
	mode := "signin"
	if signup {
		mode = "signup"
	}
	q := url.Values{"mode": {mode}, "state": {f.State}, "code_challenge": {challenge(f.Verifier)}}
	f.URL = strings.TrimRight(serviceURL, "/") + "/v1/passkey?" + q.Encode()
	return f
}

// BeginGoogle starts a Google sign-in answered at redirectURI. secret is the client's when Google
// wants it (a "Desktop app" client), else "".
func BeginGoogle(clientID, secret, redirectURI string) *Flow {
	f := &Flow{Provider: "google", RedirectURI: redirectURI, State: random(24), Verifier: random(48), Nonce: NewNonce(),
		clientID: clientID, secret: secret}
	q := url.Values{
		"client_id": {clientID}, "redirect_uri": {redirectURI}, "response_type": {"code"},
		"scope": {"openid email profile"}, "state": {f.State}, "nonce": {f.Nonce.Hashed},
		"code_challenge": {challenge(f.Verifier)}, "code_challenge_method": {"S256"}, "prompt": {"select_account"},
	}
	f.URL = GoogleAuthorizeURL + "?" + q.Encode()
	return f
}

// BeginApple starts a Sign in with Apple on Apple's web page, for the apps that can't show the system
// sheet (the Mac app, Android), with the Services ID the service gave (/v1/auth/providers, apple_web).
// Apple posts its answer to the service's callback, which bounces it to anyremote://auth/apple with
// the identity token: AppleFromURL reads it.
func BeginApple(servicesID, redirectURI string) *Flow {
	f := &Flow{Provider: "apple", RedirectURI: redirectURI, State: random(24), Nonce: NewNonce(), clientID: servicesID}
	q := url.Values{
		"client_id": {servicesID}, "redirect_uri": {redirectURI}, "response_type": {"code id_token"},
		// Asking for the email makes Apple post the answer (form_post) rather than put it in the URL.
		"response_mode": {"form_post"}, "scope": {"name email"}, "state": {f.State}, "nonce": {f.Nonce.Hashed},
	}
	f.URL = AppleAuthorizeURL + "?" + q.Encode()
	return f
}

// AppleFromURL reads the identity token and code from the anyremote://auth/apple URL Apple's answer
// came back to, checking it is this sign-in's.
func (f *Flow) AppleFromURL(raw string) (idToken, code string, err error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", "", ErrMismatch
	}
	q := u.Query()
	if e := q.Get("error"); e != "" {
		if e == "user_cancelled_authorize" || e == "access_denied" {
			return "", "", ErrCanceled
		}
		return "", "", fmt.Errorf("登录没有完成：%s", e)
	}
	if q.Get("state") != f.State || q.Get("id_token") == "" {
		return "", "", ErrMismatch
	}
	return q.Get("id_token"), q.Get("code"), nil
}

// GoogleIOSRedirect is where Google answers an iOS client: its reversed ID as a URL scheme.
func GoogleIOSRedirect(clientID string) string {
	parts := strings.Split(clientID, ".")
	for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
		parts[i], parts[j] = parts[j], parts[i]
	}
	return strings.Join(parts, ".") + ":/oauth2redirect"
}

// Code takes the provider's answer (the redirect's query) and checks it is for this flow.
func (f *Flow) Code(q url.Values) (string, error) {
	if e := q.Get("error"); e != "" {
		if e == "access_denied" {
			return "", ErrCanceled
		}
		if d := q.Get("error_description"); d != "" {
			e = d
		}
		return "", fmt.Errorf("登录没有完成：%s", e)
	}
	if q.Get("state") != f.State {
		return "", ErrMismatch
	}
	code := q.Get("code")
	if code == "" {
		return "", ErrMismatch
	}
	return code, nil
}

// CodeFromURL is Code for the whole URL the answer came to.
func (f *Flow) CodeFromURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", ErrMismatch
	}
	return f.Code(u.Query())
}

// GoogleIDToken trades a Google code for the ID token.
func (f *Flow) GoogleIDToken(ctx context.Context, code string) (string, error) {
	form := url.Values{
		"client_id": {f.clientID}, "code": {code}, "code_verifier": {f.Verifier},
		"grant_type": {"authorization_code"}, "redirect_uri": {f.RedirectURI},
	}
	if f.secret != "" {
		form.Set("client_secret", f.secret)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, GoogleTokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return "", errors.New("暂时连不上 Google，请稍后再试")
	}
	defer resp.Body.Close()
	var out struct {
		IDToken string `json:"id_token"`
		Error   string `json:"error"`
		Desc    string `json:"error_description"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	if out.IDToken == "" {
		msg := out.Desc
		if msg == "" {
			msg = out.Error
		}
		if msg == "" {
			msg = fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return "", fmt.Errorf("Google 登录没有完成：%s", msg)
	}
	return out.IDToken, nil
}
