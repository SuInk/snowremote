package mobilecore

import (
	"context"
	"errors"
	"sync"
	"time"

	"anyremote/internal/account"
	"anyremote/internal/accountsession"
	"anyremote/internal/oauth"
)

// ---- Signing in with GitHub or Google ----
//
// AccountProvidersJSON says which ways the service takes (account.Providers: "github" set, "google"
// true with "google_clients"). Then:
//
//   - GitHub (iPhone and Android): AccountGitHubBegin answers the page to open, in a web-auth session
//     (ASWebAuthenticationSession / Custom Tabs) waiting for the "anyremote" scheme. Hand the
//     anyremote://auth/github?… URL it ends on to AccountGitHubFinish.
//   - Google on an iPhone: AccountGoogleBegin answers {"url", "callback_scheme"}: open the url in a
//     web-auth session for that scheme, and hand the URL it ends on to AccountGoogleFinish.
//   - Google on Android: Credential Manager's GetSignInWithGoogleOption, with google_clients.web_client_id as
//     the server client ID and AccountGoogleNonce() as the nonce; hand the ID token it gives to
//     AccountGoogleSignIn.
//
// Each returns the signed-in account, including on the first sign-in. AccountOAuthCancel
// cancels an unfinished sign-in. oauth.ErrCanceled needs no alert.

type oauthPending struct {
	mu          sync.Mutex
	github      *oauth.Flow
	discord     *oauth.Flow
	code        *oauth.Flow // X, Vercel or a passkey
	google      *oauth.Flow
	googleClose *oauth.GoogleBounce // Android browser fallback loopback server
	nonce       oauth.Nonce         // Android's Google sign-in
	apple       *oauth.Flow         // Apple's web page (Android)
	appleN      oauth.Nonce         // the iPhone's system sheet
}

var errNoProvider = errors.New("账号服务当前未启用该登录方式")

// Keep the native sign-in button and the OAuth flow on the same client ID.
// Older servers only supply ios_client_id, which remains the fallback.
func mobileProviders(serviceURL string) (account.Providers, error) {
	p, err := accountsession.Providers(serviceURL)
	if gc := p.GoogleClients; gc != nil && gc.SnowRemoteIOSClientID != "" {
		gc.IOSClientID = gc.SnowRemoteIOSClientID
	}
	return p, err
}

// AccountProvidersJSON answers how the service at serviceURL can be signed in to (account.Providers).
func (c *Core) AccountProvidersJSON(serviceURL string) (string, error) {
	p, err := mobileProviders(serviceURL)
	if err != nil {
		return "", err
	}
	return marshal(p)
}

// AccountGitHubBegin answers GitHub's page to open for a sign-in.
func (c *Core) AccountGitHubBegin(serviceURL string) (string, error) {
	p, err := accountsession.Providers(serviceURL)
	if err != nil {
		return "", err
	}
	if p.GitHub == nil || p.GitHub.ClientID == "" {
		return "", errNoProvider
	}
	f := oauth.BeginGitHub(p.GitHub.ClientID, p.GitHub.RedirectURI)
	c.oauth.mu.Lock()
	c.oauth.github = f
	c.oauth.mu.Unlock()
	return f.URL, nil
}

// AccountGitHubFinish signs in with the anyremote://auth/github URL GitHub's page ended on.
func (c *Core) AccountGitHubFinish(serviceURL, callbackURL string) (string, error) {
	c.oauth.mu.Lock()
	f := c.oauth.github
	c.oauth.github = nil
	c.oauth.mu.Unlock()
	if f == nil {
		return "", oauth.ErrMismatch
	}
	code, err := f.CodeFromURL(callbackURL)
	if err != nil {
		return "", err
	}
	return statusJSON(c.account().GitHubSignIn(serviceURL, code, f.Verifier))
}

// AccountDiscordBegin answers Discord's page to open for a sign-in; it ends on
// anyremote://auth/discord?…, handed to AccountDiscordFinish (or AccountDiscordLink).
func (c *Core) AccountDiscordBegin(serviceURL string) (string, error) {
	p, err := accountsession.Providers(serviceURL)
	if err != nil {
		return "", err
	}
	if p.Discord == nil || p.Discord.ClientID == "" {
		return "", errNoProvider
	}
	f := oauth.BeginDiscord(p.Discord.ClientID, p.Discord.RedirectURI)
	c.oauth.mu.Lock()
	c.oauth.discord = f
	c.oauth.mu.Unlock()
	return f.URL, nil
}

func (c *Core) takeDiscord(callbackURL string) (code, verifier string, err error) {
	c.oauth.mu.Lock()
	f := c.oauth.discord
	c.oauth.discord = nil
	c.oauth.mu.Unlock()
	if f == nil {
		return "", "", oauth.ErrMismatch
	}
	code, err = f.CodeFromURL(callbackURL)
	return code, f.Verifier, err
}

// AccountDiscordFinish signs in with the anyremote://auth/discord URL Discord's page ended on.
func (c *Core) AccountDiscordFinish(serviceURL, callbackURL string) (string, error) {
	code, verifier, err := c.takeDiscord(callbackURL)
	if err != nil {
		return "", err
	}
	return statusJSON(c.account().DiscordSignIn(serviceURL, code, verifier))
}

// AccountDiscordLink links the Discord account the anyremote://auth/discord URL stands for.
func (c *Core) AccountDiscordLink(callbackURL string) (string, error) {
	code, verifier, err := c.takeDiscord(callbackURL)
	if err != nil {
		return "", err
	}
	return statusJSON(c.account().LinkDiscord(code, verifier))
}

// AccountCodeBegin answers the page to open for a sign-in with "x" or "vercel" (AccountProvidersJSON
// says which are on); it ends on anyremote://auth/<provider>?…, handed to AccountCodeFinish (or
// AccountCodeLink).
func (c *Core) AccountCodeBegin(serviceURL, provider string) (string, error) {
	p, err := accountsession.Providers(serviceURL)
	if err != nil {
		return "", err
	}
	var f *oauth.Flow
	switch {
	case provider == "x" && p.X != nil && p.X.ClientID != "":
		f = oauth.BeginX(p.X.ClientID, p.X.RedirectURI)
	case provider == "vercel" && p.Vercel != nil && p.Vercel.ClientID != "":
		f = oauth.BeginVercel(p.Vercel.ClientID, p.Vercel.RedirectURI)
	default:
		return "", errNoProvider
	}
	c.oauth.mu.Lock()
	c.oauth.code = f
	c.oauth.mu.Unlock()
	return f.URL, nil
}

// AccountPasskeyBegin answers the account service's passkey page to open for a sign-in (signup: for
// making a new account with a passkey). It ends on anyremote://auth/passkey?…, handed to
// AccountCodeFinish.
func (c *Core) AccountPasskeyBegin(serviceURL string, signup bool) string {
	f := oauth.BeginPasskey(serviceURL, signup)
	c.oauth.mu.Lock()
	c.oauth.code = f
	c.oauth.mu.Unlock()
	return f.URL
}

func (c *Core) takeCode(callbackURL string) (*oauth.Flow, string, error) {
	c.oauth.mu.Lock()
	f := c.oauth.code
	c.oauth.code = nil
	c.oauth.mu.Unlock()
	if f == nil {
		return nil, "", oauth.ErrMismatch
	}
	code, err := f.CodeFromURL(callbackURL)
	return f, code, err
}

// AccountCodeFinish signs in with the URL an X, Vercel or passkey page ended on.
func (c *Core) AccountCodeFinish(serviceURL, callbackURL string) (string, error) {
	f, code, err := c.takeCode(callbackURL)
	if err != nil {
		return "", err
	}
	if f.Provider == "passkey" {
		return statusJSON(c.account().PasskeySignIn(serviceURL, code, f.Verifier))
	}
	return statusJSON(c.account().CodeSignIn(serviceURL, f.Provider, code, f.Verifier))
}

// AccountCodeLink links the X or Vercel account the URL its page ended on stands for.
func (c *Core) AccountCodeLink(callbackURL string) (string, error) {
	f, code, err := c.takeCode(callbackURL)
	if err != nil {
		return "", err
	}
	if f.Provider == "passkey" {
		return "", oauth.ErrMismatch
	}
	return statusJSON(c.account().LinkCode(f.Provider, code, f.Verifier))
}

// AccountPasskeyAddURL answers the page that adds a passkey to the signed-in account. It ends on
// anyremote://auth/passkey?linked=1: read AccountStatusJSON again then.
func (c *Core) AccountPasskeyAddURL() (string, error) {
	return c.account().PasskeyAddURL()
}

// GoogleStart is AccountGoogleBegin's answer.
type GoogleStart struct {
	URL            string `json:"url"`
	CallbackScheme string `json:"callback_scheme"`
}

// AccountGoogleBegin answers Google's page for an iPhone sign-in, and the scheme it answers to
// (GoogleStart JSON).
func (c *Core) AccountGoogleBegin(serviceURL string) (string, error) {
	p, err := mobileProviders(serviceURL)
	if err != nil {
		return "", err
	}
	if !p.Google || p.GoogleClients == nil || p.GoogleClients.IOSClientID == "" {
		return "", errNoProvider
	}
	redirect := oauth.GoogleIOSRedirect(p.GoogleClients.IOSClientID)
	f := oauth.BeginGoogle(p.GoogleClients.IOSClientID, "", redirect)
	c.oauth.mu.Lock()
	old := c.oauth.googleClose
	c.oauth.googleClose = nil
	c.oauth.google = f
	c.oauth.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	scheme := redirect[:len(redirect)-len(":/oauth2redirect")]
	return marshal(GoogleStart{URL: f.URL, CallbackScheme: scheme})
}

// AccountGoogleWebBegin starts a browser-based Google sign-in via a local loopback bounce onto
// snowremote://auth/google, used on Android when Google Play Services Credential Manager fails.
func (c *Core) AccountGoogleWebBegin(serviceURL string) (string, error) {
	p, err := accountsession.Providers(serviceURL)
	if err != nil {
		return "", err
	}
	if !p.Google || p.GoogleClients == nil || p.GoogleClients.DesktopClientID == "" {
		return "", errNoProvider
	}
	f, closer, err := oauth.StartGoogleBounce(p.GoogleClients.DesktopClientID, p.GoogleClients.DesktopClientSecret, "snowremote://auth/google")
	if err != nil {
		return "", err
	}
	c.oauth.mu.Lock()
	old := c.oauth.googleClose
	c.oauth.google = f
	c.oauth.googleClose = closer
	c.oauth.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	return f.URL, nil
}

// AccountGoogleBrowserCallback returns a pending Android callback on manual resume.
func (c *Core) AccountGoogleBrowserCallback() string {
	c.oauth.mu.Lock()
	defer c.oauth.mu.Unlock()
	if c.oauth.googleClose == nil {
		return ""
	}
	return c.oauth.googleClose.TakeCallback()
}

// AccountGoogleFinish signs in with the URL Google's page ended on (AccountGoogleBegin or AccountGoogleWebBegin).
func (c *Core) AccountGoogleFinish(serviceURL, callbackURL string) (string, error) {
	c.oauth.mu.Lock()
	f := c.oauth.google
	old := c.oauth.googleClose
	c.oauth.google = nil
	c.oauth.googleClose = nil
	c.oauth.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	if f == nil {
		return "", oauth.ErrMismatch
	}
	code, err := f.CodeFromURL(callbackURL)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	tok, err := f.GoogleIDToken(ctx, code)
	if err != nil {
		return "", err
	}
	return statusJSON(c.account().GoogleSignIn(serviceURL, tok, f.Nonce.Raw))
}

// AccountGoogleNonce answers the nonce to give Android's Credential Manager for a Google sign-in.
func (c *Core) AccountGoogleNonce() string {
	n := oauth.NewNonce()
	c.oauth.mu.Lock()
	c.oauth.nonce = n
	c.oauth.mu.Unlock()
	return n.Hashed
}

// AccountGoogleSignIn signs in with the ID token Credential Manager gave for AccountGoogleNonce.
func (c *Core) AccountGoogleSignIn(serviceURL, idToken string) (string, error) {
	c.oauth.mu.Lock()
	n := c.oauth.nonce
	c.oauth.nonce = oauth.Nonce{}
	c.oauth.mu.Unlock()
	if n.Raw == "" {
		return "", oauth.ErrMismatch
	}
	return statusJSON(c.account().GoogleSignIn(serviceURL, idToken, n.Raw))
}

// ---- Linking GitHub or Google to the signed-in account ----
//
// The same pages as signing in (AccountGitHubBegin, AccountGoogleBegin, AccountGoogleNonce), finished
// with the Link calls below instead: the GitHub or Google account becomes another way to sign in to the
// account this device is on. AccountUnlink removes one (an id from AccountStatus.identities); the last
// way to sign in can't be removed. Each answers AccountStatus JSON.

// AccountGitHubLink links the GitHub account the anyremote://auth/github URL stands for.
func (c *Core) AccountGitHubLink(callbackURL string) (string, error) {
	c.oauth.mu.Lock()
	f := c.oauth.github
	c.oauth.github = nil
	c.oauth.mu.Unlock()
	if f == nil {
		return "", oauth.ErrMismatch
	}
	code, err := f.CodeFromURL(callbackURL)
	if err != nil {
		return "", err
	}
	return statusJSON(c.account().LinkGitHub(code, f.Verifier))
}

// AccountGoogleLinkFinish links the Google account Google's page ended on (iPhone, AccountGoogleBegin).
func (c *Core) AccountGoogleLinkFinish(callbackURL string) (string, error) {
	c.oauth.mu.Lock()
	f := c.oauth.google
	old := c.oauth.googleClose
	c.oauth.google = nil
	c.oauth.googleClose = nil
	c.oauth.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	if f == nil {
		return "", oauth.ErrMismatch
	}
	code, err := f.CodeFromURL(callbackURL)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	tok, err := f.GoogleIDToken(ctx, code)
	if err != nil {
		return "", err
	}
	return statusJSON(c.account().LinkGoogle(tok, f.Nonce.Raw))
}

// AccountGoogleLink links the Google account of the ID token Credential Manager gave (Android,
// AccountGoogleNonce).
func (c *Core) AccountGoogleLink(idToken string) (string, error) {
	c.oauth.mu.Lock()
	n := c.oauth.nonce
	c.oauth.nonce = oauth.Nonce{}
	c.oauth.mu.Unlock()
	if n.Raw == "" {
		return "", oauth.ErrMismatch
	}
	return statusJSON(c.account().LinkGoogle(idToken, n.Raw))
}

// AccountLinkPassword gives the account (made with GitHub or Google) a username and password too.
func (c *Core) AccountLinkPassword(username, password string) (string, error) {
	return statusJSON(c.account().LinkPassword(username, password))
}

// AccountUnlink removes a way to sign in from the account.
func (c *Core) AccountUnlink(id string) (string, error) {
	return statusJSON(c.account().Unlink(id))
}

// AccountOAuthCancel forgets a GitHub, Discord or Google sign-in that was given up on.
func (c *Core) AccountOAuthCancel() {
	c.oauth.mu.Lock()
	old := c.oauth.googleClose
	c.oauth.googleClose = nil
	c.oauth.github, c.oauth.discord, c.oauth.code, c.oauth.google, c.oauth.nonce = nil, nil, nil, nil, oauth.Nonce{}
	c.oauth.apple, c.oauth.appleN = nil, oauth.Nonce{}
	c.oauth.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
}
