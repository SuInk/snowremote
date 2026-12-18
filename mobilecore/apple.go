package mobilecore

import (
	"anyremote/internal/accountsession"
	"anyremote/internal/oauth"
)

// ---- Sign in with Apple ----
//
//   - iPhone: the system sheet (ASAuthorizationAppleIDProvider). Give the request AccountAppleNonce()
//     as its nonce, then hand the identity token and authorization code it gives to AccountAppleSignIn
//     (or AccountAppleLink, to add it to the signed-in account).
//   - Android: Apple's web page, when the service has a Services ID (AccountProvidersJSON: apple_web).
//     AccountAppleBegin answers the page to open in Custom Tabs; it ends on anyremote://auth/apple?…,
//     handed to AccountAppleFinish (or AccountAppleLinkFinish).
//
// Each answers AccountStatus JSON like AccountSignIn.

// AccountAppleNonce answers the nonce (SHA-256, hex) for the system sheet's request.
func (c *Core) AccountAppleNonce() string {
	n := oauth.NewNonce()
	c.oauth.mu.Lock()
	c.oauth.appleN = n
	c.oauth.mu.Unlock()
	return n.Hashed
}

func (c *Core) takeAppleNonce() (string, error) {
	c.oauth.mu.Lock()
	n := c.oauth.appleN
	c.oauth.appleN = oauth.Nonce{}
	c.oauth.mu.Unlock()
	if n.Raw == "" {
		return "", oauth.ErrMismatch
	}
	return n.Raw, nil
}

// AccountAppleSignIn signs in with what the system sheet gave for AccountAppleNonce.
func (c *Core) AccountAppleSignIn(serviceURL, identityToken, authCode string) (string, error) {
	raw, err := c.takeAppleNonce()
	if err != nil {
		return "", err
	}
	return statusJSON(c.account().AppleSignIn(serviceURL, identityToken, raw, authCode))
}

// AccountAppleLink adds the Apple ID the system sheet gave to the signed-in account.
func (c *Core) AccountAppleLink(identityToken, authCode string) (string, error) {
	raw, err := c.takeAppleNonce()
	if err != nil {
		return "", err
	}
	return statusJSON(c.account().LinkApple(identityToken, raw, authCode))
}

// AccountAppleBegin answers Apple's sign-in page to open (Android).
func (c *Core) AccountAppleBegin(serviceURL string) (string, error) {
	p, err := accountsession.Providers(serviceURL)
	if err != nil {
		return "", err
	}
	if p.AppleWeb == nil || p.AppleWeb.ClientID == "" {
		return "", errNoProvider
	}
	f := oauth.BeginApple(p.AppleWeb.ClientID, p.AppleWeb.RedirectURI)
	c.oauth.mu.Lock()
	c.oauth.apple = f
	c.oauth.mu.Unlock()
	return f.URL, nil
}

func (c *Core) takeApple(callbackURL string) (f *oauth.Flow, idToken, code string, err error) {
	c.oauth.mu.Lock()
	f = c.oauth.apple
	c.oauth.apple = nil
	c.oauth.mu.Unlock()
	if f == nil {
		return nil, "", "", oauth.ErrMismatch
	}
	idToken, code, err = f.AppleFromURL(callbackURL)
	return f, idToken, code, err
}

// AccountAppleFinish signs in with the anyremote://auth/apple URL Apple's page ended on.
func (c *Core) AccountAppleFinish(serviceURL, callbackURL string) (string, error) {
	f, tok, code, err := c.takeApple(callbackURL)
	if err != nil {
		return "", err
	}
	return statusJSON(c.account().AppleSignIn(serviceURL, tok, f.Nonce.Raw, code))
}

// AccountAppleLinkFinish adds the Apple ID Apple's page ended on to the signed-in account.
func (c *Core) AccountAppleLinkFinish(callbackURL string) (string, error) {
	f, tok, code, err := c.takeApple(callbackURL)
	if err != nil {
		return "", err
	}
	return statusJSON(c.account().LinkApple(tok, f.Nonce.Raw, code))
}
