// Client-side account requests and the JSON types exchanged with the account service.
package account

import (
	"strings"
	"time"

	"anyremote/internal/devicechain"
)

const (
	ProviderApple    = "apple"
	ProviderGoogle   = "google"
	ProviderGitHub   = "github"
	ProviderPassword = "password" // Subject is the username
	ProviderDiscord  = "discord"
	ProviderPasskey  = "passkey" // Subject is the credential ID (base64url)
	ProviderEmail    = "email"   // Subject is the address in lower case; signs in once EmailVerified
	ProviderX        = "x"
	ProviderVercel   = "vercel"
	StatusActive     = "active"  // on the device chain
	StatusPending    = "pending" // signed in, waiting to be approved (or for the account's genesis)
)

func apiErr(status int, msg string) *Error { return &Error{Status: status, Msg: msg} }

var (
	ErrChainConflict      = apiErr(409, "账号的设备列表刚刚变了，请刷新后再试")
	ErrNoApproval         = apiErr(404, "没有找到这个加入请求，可能已经过期")
	ErrEmailTaken         = apiErr(409, "这个邮箱已经注册过了，请直接登录")
	ErrEmailOtherProvider = apiErr(409, "这个邮箱已经用 Apple、Google、GitHub 或 Discord 登录过，请用那种方式登录")
	ErrEmailUnverified    = apiErr(403, "邮箱还没有验证：请打开验证邮件里的链接，或重新发送验证邮件")
	ErrWrongEmailPassword = apiErr(401, "邮箱或密码不对")
	ErrBadUsername        = apiErr(400, "用户名需要 3 到 32 个字符，只能用小写字母、数字和 . _ -，并以字母或数字开头")
	ErrPasswordLocked     = apiErr(429, "密码错误次数太多，请 15 分钟后再试")
	ErrMergeExpired       = apiErr(410, "等得太久了，请重新绑定一次")
	ErrTicketExpired      = apiErr(410, "等得太久了，请重新登录一次")
)

// NormalizeUsername lower-cases and checks a username.
func NormalizeUsername(u string) (string, error) {
	u = strings.ToLower(strings.TrimSpace(u))
	if len(u) < 3 || len(u) > 32 {
		return "", ErrBadUsername
	}
	for i, r := range u {
		alnum := (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')
		if !alnum && (i == 0 || (r != '.' && r != '_' && r != '-')) {
			return "", ErrBadUsername
		}
	}
	return u, nil
}

type Claims struct {
	Issuer    string `json:"iss"`
	Audience  string `json:"aud"`
	AccountID string `json:"sub"`
	DeviceID  string `json:"dev"`
	Status    string `json:"st"`
	IssuedAt  int64  `json:"iat"`
	ExpiresAt int64  `json:"exp"`
}

type DeviceProof struct {
	DeviceID   string           `json:"device_id"`
	DeviceName string           `json:"device_name"`
	Platform   string           `json:"platform"`
	Keys       devicechain.Keys `json:"keys"`
	TS         int64            `json:"ts"`
	Sig        devicechain.Sig  `json:"sig"`
	// AskNew: the app asks the person before an account is made. Not part of what Sig signs.
	AskNew bool `json:"ask_new,omitempty"`
}

// SignDeviceProof makes the proof a device sends to sign in.
func SignDeviceProof(s *devicechain.Signer, name, platform string, now time.Time) (DeviceProof, error) {
	ts := now.Unix()
	sig, err := s.SignMessage(devicechain.SignInDomain, devicechain.SignInMessage(s.ID, ts))
	if err != nil {
		return DeviceProof{}, err
	}
	return DeviceProof{DeviceID: s.ID, DeviceName: name, Platform: platform, Keys: s.Keys(), TS: ts, Sig: sig}, nil
}

type SignInResult struct {
	AccountID       string `json:"account_id"`
	NewAccount      bool   `json:"new_account"`
	DeviceID        string `json:"device_id"`
	DeviceStatus    string `json:"device_status"`           // StatusActive or StatusPending
	NeedsGenesis    bool   `json:"needs_genesis,omitempty"` // the account has no devices yet: this one starts its chain
	ApprovalID      string `json:"approval_id,omitempty"`   // pending: the request other devices see
	ApprovalCode    string `json:"approval_code,omitempty"` // pending: the two digits to compare
	AccessToken     string `json:"access_token"`
	AccessExpiresAt int64  `json:"access_expires_at"`
	RefreshToken    string `json:"refresh_token"`
	// Ticket is set, and no token, when no account has this way to sign in yet and the app asked to be
	// told (DeviceProof.AskNew). NewWayLabel is whose it is, an address or a name.
	Ticket      string `json:"ticket,omitempty"`
	NewWayLabel string `json:"new_way_label,omitempty"`
}

type RefreshResult struct {
	// AccountID is the account the device is on: another one than before when its account was merged.
	AccountID       string `json:"account_id"`
	DeviceStatus    string `json:"device_status"`
	AccessToken     string `json:"access_token"`
	AccessExpiresAt int64  `json:"access_expires_at"`
	RefreshToken    string `json:"refresh_token"`
}

type AccountDevice struct {
	DeviceID string           `json:"device_id"`
	Name     string           `json:"device_name"`
	Platform string           `json:"platform"`
	Keys     devicechain.Keys `json:"keys"`
	AddedSeq uint64           `json:"added_seq"`
	LastSeen int64            `json:"last_seen,omitempty"`
	IsSelf   bool             `json:"is_self,omitempty"`
}

type IdentitySummary struct {
	ID       string `json:"id"` // what UnlinkIdentity takes
	Provider string `json:"provider"`
	Email    string `json:"email,omitempty"`
	Username string `json:"username,omitempty"` // ProviderPassword
}

type Me struct {
	AccountID    string            `json:"account_id"`
	DeviceID     string            `json:"device_id"`
	DeviceStatus string            `json:"device_status"`
	NeedsGenesis bool              `json:"needs_genesis,omitempty"`
	ApprovalID   string            `json:"approval_id,omitempty"`
	ApprovalCode string            `json:"approval_code,omitempty"`
	Identities   []IdentitySummary `json:"identities"`
	Devices      []AccountDevice   `json:"devices"` // the chain's active devices
	ChainSeq     uint64            `json:"chain_seq"`
	ChainHead    string            `json:"chain_head,omitempty"`
	// Name is the account's nickname, or else a name its sign-ins give (a username, an email's name).
	Name string `json:"name,omitempty"`
	// AvatarURL is the account's picture: an uploaded one at /v1/me/avatar (relative to the service,
	// with ?v= changing when it does), or the provider's. Empty for none.
	AvatarURL string `json:"avatar_url,omitempty"`
	// NameSet is whether Name is one the owner chose or a provider gave, rather than a fallback.
	NameSet bool `json:"name_set,omitempty"`
	// AdminPath is where the admin console opens, on the service, for an account whose GitHub sign-in may
	// use it; empty for everyone else. It only shows the way: the console checks who comes in itself.
	AdminPath string `json:"admin_path,omitempty"`
}

type PendingApproval struct {
	ID        string           `json:"id"`
	DeviceID  string           `json:"device_id"`
	Name      string           `json:"device_name"`
	Platform  string           `json:"platform"`
	Keys      devicechain.Keys `json:"keys"`
	Code      string           `json:"code"`
	CreatedAt int64            `json:"created_at"`
}

type ProfileUpdate struct {
	Name         *string `json:"name,omitempty"`
	Avatar       []byte  `json:"avatar,omitempty"` // base64 in JSON
	RemoveAvatar bool    `json:"remove_avatar,omitempty"`
}

type Providers struct {
	Apple bool `json:"apple"`
	// AppleWeb is what the Mac app and Android need to open Apple's sign-in page (nil: only the
	// iPhone's system sheet). Its redirect URI is the service's; the answer comes back to the app as
	// anyremote://auth/apple?id_token=…&code=…&state=….
	AppleWeb *GitHubProvider `json:"apple_web,omitempty"`
	Google   bool            `json:"google"`
	GitHub   *GitHubProvider `json:"github,omitempty"`
	Discord  *GitHubProvider `json:"discord,omitempty"` // the same fields: client ID and redirect URI
	X        *GitHubProvider `json:"x,omitempty"`
	Vercel   *GitHubProvider `json:"vercel,omitempty"`
	// Passkey is sign-in with a passkey on the service's page (/v1/passkey), back to the app as
	// anyremote://auth/passkey.
	Passkey  bool `json:"passkey"`
	Password bool `json:"password"`
	// Email is sign-up and sign-in with an email and password, verified by a mailed link.
	Email bool `json:"email"`
	// GoogleClients is what the apps need to start a Google sign-in (nil: Google is off, or only for
	// apps built with their client ID).
	GoogleClients *GoogleClients `json:"google_clients,omitempty"`
}

type GitHubProvider struct {
	ClientID    string `json:"client_id"`
	RedirectURI string `json:"redirect_uri"`
}

type GoogleClients struct {
	// A "Desktop app" client, for the Mac and PC app: it opens the browser and takes the answer on a
	// loopback address. Google's token endpoint wants this client's secret, which Google does not take
	// for a secret (every copy of the app has it); the PKCE verifier is what keeps a code safe.
	DesktopClientID     string `json:"desktop_client_id,omitempty"`
	DesktopClientSecret string `json:"desktop_client_secret,omitempty"`
	// An "iOS" client: the iPhone app opens Google in a web-auth session, which answers to the client's
	// reversed ID as a URL scheme.
	IOSClientID string `json:"ios_client_id,omitempty"`
	// SnowRemote uses a separate bundle ID. Keep ios_client_id for existing releases.
	SnowRemoteIOSClientID string `json:"snowremote_ios_client_id,omitempty"`
	// A "Web application" client: Android's Credential Manager issues ID tokens for it.
	WebClientID string `json:"web_client_id,omitempty"`
}

type EmailSignUpResult struct {
	Status string `json:"status"` // "verification-sent"
	Email  string `json:"email"`
}

type MergeOffer struct {
	Ticket     string            `json:"ticket,omitempty"`
	Provider   string            `json:"provider"` // the way that is that account's
	Name       string            `json:"name,omitempty"`
	Identities []IdentitySummary `json:"identities"` // its ways to sign in
	Devices    []string          `json:"devices"`    // the names of its devices
}

type SignIn struct {
	At         time.Time `json:"at"`
	DeviceID   string    `json:"device_id"`
	DeviceName string    `json:"device_name"`
	Platform   string    `json:"platform,omitempty"`
	Provider   string    `json:"provider,omitempty"`
	IP         string    `json:"ip,omitempty"`
	Location   string    `json:"location,omitempty"`
	// ThisDevice marks the sign-ins of the device asking.
	ThisDevice bool `json:"this_device,omitempty"`
}
