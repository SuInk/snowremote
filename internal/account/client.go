package account

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"anyremote/internal/devicechain"
)

const DefaultService = "https://snowremote.com"

// LegacyService identifies saved sessions and local inbox files from before
// the domain migration. It is not a network fallback.
const LegacyService = "https://anyremote.0oq.net"

// MigrateService changes only the old official origin. Custom servers, paths
// and ports must keep their own credentials.
func MigrateService(service string) string {
	if strings.EqualFold(strings.TrimRight(service, "/"), LegacyService) {
		return DefaultService
	}
	return service
}

// Client is the apps' side of the API.
type Client struct {
	BaseURL string // the service's URL, e.g. https://account.example.com
	HTTP    *http.Client
}

// ErrUnreachable means the service could not be reached at all.
var ErrUnreachable = errors.New("无法连接账号服务，请检查网络")

// IsUnauthorized reports whether err means the token no longer works (sign in again, or refresh).
func IsUnauthorized(err error) bool {
	var e *Error
	return errors.As(err, &e) && e.Status == http.StatusUnauthorized
}

func (c *Client) call(ctx context.Context, method, path, access string, body, out any) error {
	var rd *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(raw)
	} else {
		rd = bytes.NewReader(nil)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.BaseURL, "/")+path, rd)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if access != "" {
		req.Header.Set("Authorization", "Bearer "+access)
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 20 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return ErrUnreachable
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusOK {
		if out == nil {
			return nil
		}
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			return errors.New("无法解析账号服务响应，请检查应用更新")
		}
		return nil
	}
	var e struct {
		Error string      `json:"error"`
		Merge *MergeOffer `json:"merge"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&e)
	if e.Error == "" {
		e.Error = fmt.Sprintf("账号服务出错（HTTP %d）", resp.StatusCode)
	}
	return &Error{Status: resp.StatusCode, Msg: e.Error, Merge: e.Merge}
}

func (c *Client) AppleSignIn(ctx context.Context, identityToken, nonce, authCode string, proof DeviceProof) (SignInResult, error) {
	var out SignInResult
	err := c.call(ctx, http.MethodPost, "/v1/auth/apple", "", map[string]any{
		"identity_token": identityToken, "nonce": nonce, "authorization_code": authCode, "device": proof,
	}, &out)
	return out, err
}

// GoogleSignIn signs in with a Google ID token.
func (c *Client) GoogleSignIn(ctx context.Context, idToken, nonce string, proof DeviceProof) (SignInResult, error) {
	var out SignInResult
	err := c.call(ctx, http.MethodPost, "/v1/auth/google", "", map[string]any{"id_token": idToken, "nonce": nonce, "device": proof}, &out)
	return out, err
}

// PasswordRegister makes an account with a username and password and signs this device in to it.
func (c *Client) PasswordRegister(ctx context.Context, username, password string, proof DeviceProof) (SignInResult, error) {
	var out SignInResult
	err := c.call(ctx, http.MethodPost, "/v1/auth/password/register", "", map[string]any{"username": username, "password": password, "device": proof}, &out)
	return out, err
}

// PasswordSignIn signs in with a username and password.
func (c *Client) PasswordSignIn(ctx context.Context, username, password string, proof DeviceProof) (SignInResult, error) {
	var out SignInResult
	err := c.call(ctx, http.MethodPost, "/v1/auth/password", "", map[string]any{"username": username, "password": password, "device": proof}, &out)
	return out, err
}

// ChangePassword changes the account's password from a device on it.
func (c *Client) ChangePassword(ctx context.Context, access, oldPassword, newPassword string) error {
	return c.call(ctx, http.MethodPost, "/v1/account/password", access, map[string]string{"old_password": oldPassword, "new_password": newPassword}, nil)
}

// LinkPassword gives the account a username and password.
func (c *Client) LinkPassword(ctx context.Context, access, username, password string) error {
	return c.call(ctx, http.MethodPost, "/v1/identities/password", access, map[string]string{"username": username, "password": password}, nil)
}

// GitHubSignIn signs in with the code from GitHub's authorize page and the PKCE verifier.
func (c *Client) GitHubSignIn(ctx context.Context, code, verifier string, proof DeviceProof) (SignInResult, error) {
	var out SignInResult
	err := c.call(ctx, http.MethodPost, "/v1/auth/github", "", map[string]any{"code": code, "code_verifier": verifier, "device": proof}, &out)
	return out, err
}

// DiscordSignIn signs in with the code from Discord's authorize page and the PKCE verifier.
func (c *Client) DiscordSignIn(ctx context.Context, code, verifier string, proof DeviceProof) (SignInResult, error) {
	var out SignInResult
	err := c.call(ctx, http.MethodPost, "/v1/auth/discord", "", map[string]any{"code": code, "code_verifier": verifier, "device": proof}, &out)
	return out, err
}

// CodeSignIn signs in with a CodeProvider (X, Vercel): the code its page gave and the PKCE verifier.
func (c *Client) CodeSignIn(ctx context.Context, provider, code, verifier string, proof DeviceProof) (SignInResult, error) {
	var out SignInResult
	err := c.call(ctx, http.MethodPost, "/v1/auth/"+url.PathEscape(provider), "", map[string]any{"code": code, "code_verifier": verifier, "device": proof}, &out)
	return out, err
}

// LinkCode adds an account of a CodeProvider (X, Vercel) to the signed-in account.
func (c *Client) LinkCode(ctx context.Context, access, provider, code, verifier string) error {
	return c.call(ctx, http.MethodPost, "/v1/identities/"+url.PathEscape(provider), access, map[string]string{"code": code, "code_verifier": verifier}, nil)
}

// PasskeySignIn signs in with the code the passkey page sent the app (anyremote://auth/passkey) and
// the PKCE verifier the page was opened with.
func (c *Client) PasskeySignIn(ctx context.Context, code, verifier string, proof DeviceProof) (SignInResult, error) {
	var out SignInResult
	err := c.call(ctx, http.MethodPost, "/v1/auth/passkey", "", map[string]any{"code": code, "code_verifier": verifier, "device": proof}, &out)
	return out, err
}

// PasskeyTicket answers the page to open (in a browser) to add a passkey to the signed-in account.
func (c *Client) PasskeyTicket(ctx context.Context, access string) (string, error) {
	var out struct {
		URL string `json:"url"`
	}
	err := c.call(ctx, http.MethodPost, "/v1/passkey/ticket", access, map[string]string{}, &out)
	return out.URL, err
}

// LinkDiscord adds a Discord account to the account.
func (c *Client) LinkDiscord(ctx context.Context, access, code, verifier string) error {
	return c.call(ctx, http.MethodPost, "/v1/identities/discord", access, map[string]string{"code": code, "code_verifier": verifier}, nil)
}

// EmailRegister signs up with an email and password; the service mails a verification link, and
// EmailSignIn works once it is opened.
func (c *Client) EmailRegister(ctx context.Context, email, password string) (EmailSignUpResult, error) {
	var out EmailSignUpResult
	err := c.call(ctx, http.MethodPost, "/v1/auth/email/register", "", map[string]string{"email": email, "password": password}, &out)
	return out, err
}

// EmailResend mails the verification link again.
func (c *Client) EmailResend(ctx context.Context, email string) (EmailSignUpResult, error) {
	var out EmailSignUpResult
	err := c.call(ctx, http.MethodPost, "/v1/auth/email/resend", "", map[string]string{"email": email}, &out)
	return out, err
}

// EmailSignIn signs in with an email and password. Before the verification link is opened it fails
// with ErrEmailUnverified (errors.Is): offer EmailResend then.
func (c *Client) EmailSignIn(ctx context.Context, email, password string, proof DeviceProof) (SignInResult, error) {
	var out SignInResult
	err := c.call(ctx, http.MethodPost, "/v1/auth/email", "", map[string]any{"email": email, "password": password, "device": proof}, &out)
	return out, err
}

// EmailForgot mails a link to choose a new password.
func (c *Client) EmailForgot(ctx context.Context, email string) error {
	return c.call(ctx, http.MethodPost, "/v1/auth/email/forgot", "", map[string]string{"email": email}, nil)
}

// Providers lists the ways to sign in.
func (c *Client) Providers(ctx context.Context) (Providers, error) {
	var out Providers
	err := c.call(ctx, http.MethodGet, "/v1/auth/providers", "", nil, &out)
	return out, err
}

func (c *Client) Refresh(ctx context.Context, refreshToken string) (RefreshResult, error) {
	var out RefreshResult
	err := c.call(ctx, http.MethodPost, "/v1/token/refresh", "", map[string]any{"refresh_token": refreshToken, "follow_merge": true}, &out)
	return out, err
}

func (c *Client) SignOut(ctx context.Context, access string) error {
	return c.call(ctx, http.MethodPost, "/v1/auth/signout", access, map[string]any{}, nil)
}

func (c *Client) Me(ctx context.Context, access string) (Me, error) {
	var out Me
	err := c.call(ctx, http.MethodGet, "/v1/me", access, nil, &out)
	return out, err
}

// SignIns lists the account's latest sign-ins, newest first.
func (c *Client) SignIns(ctx context.Context, access string) ([]SignIn, error) {
	var out struct {
		SignIns []SignIn `json:"signins"`
	}
	err := c.call(ctx, http.MethodGet, "/v1/me/signins", access, nil, &out)
	return out.SignIns, err
}

func (c *Client) Chain(ctx context.Context, access string) ([]devicechain.Record, error) {
	var out struct {
		Records []devicechain.Record `json:"records"`
	}
	err := c.call(ctx, http.MethodGet, "/v1/chain", access, nil, &out)
	return out.Records, err
}

func (c *Client) AppendRecord(ctx context.Context, access string, r devicechain.Record) error {
	return c.call(ctx, http.MethodPost, "/v1/chain", access, map[string]any{"record": r}, nil)
}

func (c *Client) Approvals(ctx context.Context, access string) ([]PendingApproval, error) {
	var out struct {
		Approvals []PendingApproval `json:"approvals"`
	}
	err := c.call(ctx, http.MethodGet, "/v1/approvals", access, nil, &out)
	return out.Approvals, err
}

func (c *Client) DenyApproval(ctx context.Context, access, id string) error {
	return c.call(ctx, http.MethodPost, "/v1/approvals/deny", access, map[string]string{"id": id}, nil)
}

func (c *Client) RenameDevice(ctx context.Context, access, deviceID, name string) error {
	return c.call(ctx, http.MethodPost, "/v1/devices/rename", access, map[string]string{"device_id": deviceID, "name": name}, nil)
}

func (c *Client) LinkApple(ctx context.Context, access, identityToken, nonce, authCode string) error {
	return c.call(ctx, http.MethodPost, "/v1/identities/apple", access, map[string]string{
		"identity_token": identityToken, "nonce": nonce, "authorization_code": authCode,
	}, nil)
}

func (c *Client) LinkGoogle(ctx context.Context, access, idToken, nonce string) error {
	return c.call(ctx, http.MethodPost, "/v1/identities/google", access, map[string]string{"id_token": idToken, "nonce": nonce}, nil)
}

func (c *Client) LinkGitHub(ctx context.Context, access, code, verifier string) error {
	return c.call(ctx, http.MethodPost, "/v1/identities/github", access, map[string]string{"code": code, "code_verifier": verifier}, nil)
}

// UnlinkIdentity removes a way to sign in (IdentitySummary.ID) from the account.
func (c *Client) UnlinkIdentity(ctx context.Context, access, id string) error {
	return c.call(ctx, "POST", "/v1/identities/remove", access, map[string]string{"id": id}, nil)
}

func (c *Client) DeleteAccount(ctx context.Context, access string) error {
	return c.call(ctx, http.MethodPost, "/v1/account/delete", access, map[string]string{"confirm": "delete"}, nil)
}

// UpdateProfile changes the account's nickname or picture.
func (c *Client) UpdateProfile(ctx context.Context, access string, u ProfileUpdate) error {
	return c.call(ctx, http.MethodPost, "/v1/me/profile", access, u, nil)
}

// FetchAvatar downloads the picture Me.AvatarURL names: an uploaded one from the service (with the
// access token), or a provider's over https.
func (c *Client) FetchAvatar(ctx context.Context, access, avatarURL string) ([]byte, error) {
	target := avatarURL
	if strings.HasPrefix(avatarURL, "/") {
		target = strings.TrimRight(c.BaseURL, "/") + avatarURL
	} else if !strings.HasPrefix(avatarURL, "https://") {
		return nil, errors.New("头像地址不对")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(avatarURL, "/") && access != "" {
		req.Header.Set("Authorization", "Bearer "+access)
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 20 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, ErrUnreachable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, &Error{Status: resp.StatusCode, Msg: fmt.Sprintf("取头像失败（HTTP %d）", resp.StatusCode)}
	}
	return io.ReadAll(io.LimitReader(resp.Body, 4<<20))
}

// Announcements are the ones the app on platform (as in AnnouncementPlatforms) shows now, newest first.
func (c *Client) Announcements(ctx context.Context, platform string) ([]AnnouncementView, error) {
	var out struct {
		Announcements []AnnouncementView `json:"announcements"`
	}
	err := c.call(ctx, http.MethodGet, "/v1/announcements?platform="+url.QueryEscape(platform), "", nil, &out)
	return out.Announcements, err
}

// Messages combines matching public announcements with this installation's replies.
func (c *Client) Messages(ctx context.Context, platform, version string, features []string, token string) ([]AnnouncementView, error) {
	var out struct {
		Announcements []AnnouncementView `json:"announcements"`
	}
	q := url.Values{"platform": {platform}, "version": {version}, "features": {strings.Join(features, ",")}, "inbox": {"1"}}
	err := c.call(ctx, http.MethodGet, "/v1/announcements?"+q.Encode(), token, nil, &out)
	return out.Announcements, err
}

// SendFeedback submits user feedback. Works without authentication.
func (c *Client) SendFeedback(ctx context.Context, f FeedbackView) error {
	path := "/v1/feedback"
	if len(f.Attachments) > 0 {
		path += "/attachments"
	}
	return c.call(ctx, http.MethodPost, path, "", f, nil)
}

func (c *Client) CreateFromTicket(ctx context.Context, ticket string, proof DeviceProof) (SignInResult, error) {
	var out SignInResult
	err := c.call(ctx, http.MethodPost, "/v1/auth/new", "", map[string]any{"ticket": ticket, "device": proof}, &out)
	return out, err
}

func (c *Client) LinkTicket(ctx context.Context, access, ticket string) error {
	return c.call(ctx, http.MethodPost, "/v1/identities/ticket", access, map[string]string{"ticket": ticket}, nil)
}

func (c *Client) MergeAccount(ctx context.Context, access, ticket string) error {
	return c.call(ctx, http.MethodPost, "/v1/account/merge", access, map[string]string{"ticket": ticket}, nil)
}
