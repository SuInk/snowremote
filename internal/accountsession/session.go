// Package accountsession is a device's sign-in to the AnyRemote account service, shared by the phone
// core (mobilecore) and the desktop app (uiapp). Everything that signs with the device's key is here:
// registering, signing in, starting the account's device chain, approving devices, joining with the
// recovery code, removing devices, passwords. The device chain the account holds is kept in the device's
// auth.Store, so devices on the account need no pairing code: each is allowed once at a computer, then connects.
//
// The sign-in (Saved) is the app's to keep somewhere safe (Keychain / Keystore): OnSaved is called
// whenever it changes, and Restore takes it back on the next launch. Its refresh token works once, so
// the newest must always be kept. Calls are serialized: two refreshes racing would sign the device out.
package accountsession

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"anyremote/internal/account"
	"anyremote/internal/auth"
	"anyremote/internal/devicechain"
)

// Saved is the sign-in kept between launches.
type Saved struct {
	ServiceURL      string `json:"service_url"`
	AccountID       string `json:"account_id"`
	DeviceID        string `json:"device_id"`
	Username        string `json:"username,omitempty"`
	Provider        string `json:"provider,omitempty"` // the way this device signed in ("github", …); "" when not known
	RefreshToken    string `json:"refresh_token"`
	AccessToken     string `json:"access_token,omitempty"`
	AccessExpiresAt int64  `json:"access_expires_at,omitempty"`
}

// Status is the account as this device sees it.
type Status struct {
	AccountID    string   `json:"account_id"`
	DeviceID     string   `json:"device_id"`
	DeviceStatus string   `json:"device_status"`           // account.StatusActive or StatusPending
	ApprovalCode string   `json:"approval_code,omitempty"` // pending: the two digits both screens show
	RecoveryCode string   `json:"recovery_code,omitempty"` // only when this call made it: show it once
	Usernames    []string `json:"usernames"`
	// Identities are the ways to sign in to the account (password, GitHub, Google, Apple).
	Identities []account.IdentitySummary `json:"identities"`
	Devices    []account.AccountDevice   `json:"devices"`
	// Name is the account's nickname (or a name its sign-ins give); NameSet when it is not a fallback.
	Name    string `json:"name,omitempty"`
	NameSet bool   `json:"name_set,omitempty"`
	// AvatarURL is the account's picture: /v1/me/avatar?v=… on the service, or a provider's https URL.
	// Fetch it with Avatar.
	AvatarURL string `json:"avatar_url,omitempty"`
	// AdminPath is the service's admin console, when this account may use it.
	AdminPath string `json:"admin_path,omitempty"`
	// Provider is the way this device signed in ("" when not known: signed in by an older version).
	Provider string `json:"provider,omitempty"`
	// NewWay is set, and nothing else, when a sign-in's way has no account yet: this device is not
	// signed in. Ask the person, then call CreateNew, or UseExisting and sign in with the way they used
	// before; ForgetNewWay when they give up.
	NewWay *NewWay `json:"new_way,omitempty"`
	// Linked is the way UseExisting's sign-in added to the account; LinkError why it couldn't be (the
	// sign-in itself went through).
	Linked    string `json:"linked,omitempty"`
	LinkError string `json:"link_error,omitempty"`
	// Merge is set when a Link call found that the way to sign in is another account's: nothing was
	// added. Show what that account has, and call Merge when the person wants the two to be one.
	Merge *account.MergeOffer `json:"merge,omitempty"`
}

// NewWay is a way to sign in that no account has yet.
type NewWay struct {
	Provider string `json:"provider"`
	Label    string `json:"label,omitempty"` // whose it is: an address or a name
}

// newWay is a NewWay waiting for the person's answer.
type newWay struct {
	serviceURL, provider, ticket string
	link                         bool // UseExisting: add it to the account signed in to next
}

// ErrNotSignedIn means there is no sign-in to use.
var ErrNotSignedIn = errors.New("还没有登录账号")

// Session is a device's sign-in. Set the fields before the first call.
type Session struct {
	Store      *auth.Store // the device's identity; keeps the account chain
	DeviceName string
	Platform   string // "ios", "android", "mac", …
	// OnSaved gets the sign-in each time it changes (nil: signed out). Called with the session's lock
	// held: keep it, don't call back into the session.
	OnSaved func(*Saved)
	// OnChain is told when the chain kept in Store changed (nil records: cleared), e.g. to hand it to
	// this device's own host. Same rules as OnSaved.
	OnChain func(accountID string, recs []devicechain.Record)
	// OnLeft is called before OnChain("", nil) when the person left the account on this device, rather
	// than the service no longer knowing it.
	OnLeft func()
	// Timeout for each call; default 30 seconds.
	Timeout time.Duration

	mu  sync.Mutex
	cur *Saved
	// asked is the way to sign in that has no account yet, until the person says what to do with it.
	asked *newWay
	// merge is the ticket of the last Status.Merge.
	merge string
	// renewedAt is when AccessToken last swapped a token that wasn't active, so a device left waiting
	// asks the service at most every so often.
	renewedAt time.Time
}

func (s *Session) ctx() (context.Context, context.CancelFunc) {
	d := s.Timeout
	if d == 0 {
		d = 30 * time.Second
	}
	return context.WithTimeout(context.Background(), d)
}

func (s *Session) signer() (*devicechain.Signer, error) {
	return devicechain.DeviceSigner(s.Store.Identity().PrivateKey)
}

// Current is the sign-in held now, nil when signed out.
func (s *Session) Current() *Saved {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cur == nil {
		return nil
	}
	cp := *s.cur
	return &cp
}

// SignedIn reports whether there is a sign-in.
func (s *Session) SignedIn() bool { return s.Current() != nil }

func (s *Session) set(sv *Saved) {
	s.cur = sv
	if s.OnSaved == nil {
		return
	}
	if sv == nil {
		s.OnSaved(nil)
		return
	}
	cp := *sv
	s.OnSaved(&cp)
}

// clearChain forgets the chain: the person leaves the account on this device.
func (s *Session) clearChain() {
	s.Store.ClearAccountChain()
	if s.OnLeft != nil {
		s.OnLeft()
	}
	if s.OnChain != nil {
		s.OnChain("", nil)
	}
}

// loseChain forgets the chain when it wasn't the person here who left: any device on the account can
// take this one off, so a computer keeps the devices it let in (auth.LoseAccountChain).
func (s *Session) loseChain() {
	s.Store.LoseAccountChain()
	if s.OnChain != nil {
		s.OnChain("", nil)
	}
}

// signedOut drops the sign-in and the chain (the service no longer knows this device's sign-in).
func (s *Session) signedOut() {
	s.loseChain()
	s.set(nil)
}

// renew trades the refresh token for new tokens. The account may be another one now: this device's own
// was merged into it (account.MergeOffer). The next status joins that account's chain; until then the
// old one, whose devices are moving too, is kept. Under mu.
func (s *Session) renew(ctx context.Context) error {
	sv := s.cur
	res, err := (&account.Client{BaseURL: sv.ServiceURL}).Refresh(ctx, sv.RefreshToken)
	if err != nil {
		if account.IsUnauthorized(err) {
			s.signedOut()
		}
		return err
	}
	next := *sv
	next.RefreshToken, next.AccessToken, next.AccessExpiresAt = res.RefreshToken, res.AccessToken, res.AccessExpiresAt
	if res.AccountID != "" {
		next.AccountID = res.AccountID
	}
	s.set(&next)
	return nil
}

// access is a working access token, refreshed when about to run out. Under mu.
func (s *Session) access(ctx context.Context) (*account.Client, string, error) {
	sv := s.cur
	if sv == nil {
		return nil, "", ErrNotSignedIn
	}
	cl := &account.Client{BaseURL: sv.ServiceURL}
	if sv.AccessToken != "" && time.Until(time.Unix(sv.AccessExpiresAt, 0)) > time.Minute {
		return cl, sv.AccessToken, nil
	}
	if err := s.renew(ctx); err != nil {
		return nil, "", err
	}
	return cl, s.cur.AccessToken, nil
}

// AccessToken is a working access token, for a gateway that takes account sign-ins; refreshed when
// about to run out. ctx bounds the refresh.
//
// A gateway lets in only active devices: a token from while this device waited to be let in (or
// before its account's chain started) says pending for up to an hour, so it is swapped for a new one.
func (s *Session) AccessToken(ctx context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, tok, err := s.access(ctx)
	if err != nil || tokenStatus(tok) == account.StatusActive || time.Since(s.renewedAt) < 30*time.Second {
		return tok, err
	}
	s.renewedAt = time.Now()
	if err := s.renew(ctx); err != nil {
		return "", err
	}
	return s.cur.AccessToken, nil
}

// tokenStatus reads the device status an access token was issued with, without checking it: only to
// tell whether to ask for a fresh one.
func tokenStatus(tok string) string {
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		return ""
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ""
	}
	var c account.Claims
	if json.Unmarshal(raw, &c) != nil {
		return ""
	}
	return c.Status
}

// Register makes an account with a username and password, signs this device in and starts the
// account's device chain with it. The Status carries the new recovery code: show it once.
func (s *Session) Register(serviceURL, username, password string) (Status, error) {
	return s.passwordSignIn(serviceURL, username, password, true)
}

// SignIn signs this device in with a username and password: active when it is already on the account,
// else pending until a device on it approves (or AccountJoinWithRecoveryCode).
func (s *Session) SignIn(serviceURL, username, password string) (Status, error) {
	return s.passwordSignIn(serviceURL, username, password, false)
}

func (s *Session) passwordSignIn(serviceURL, username, password string, register bool) (Status, error) {
	u, _ := account.NormalizeUsername(username)
	return s.signIn(serviceURL, account.ProviderPassword, u, func(ctx context.Context, cl *account.Client, proof account.DeviceProof) (account.SignInResult, error) {
		if register {
			return cl.PasswordRegister(ctx, username, password, proof)
		}
		return cl.PasswordSignIn(ctx, username, password, proof)
	})
}

// GitHubSignIn signs this device in with the code GitHub's page gave and the PKCE verifier it was
// opened with (internal/oauth). A first sign-in is asked about first (Status.NewWay); CreateNew then
// makes the account, and its Status carries the recovery code.
func (s *Session) GitHubSignIn(serviceURL, code, verifier string) (Status, error) {
	return s.signIn(serviceURL, account.ProviderGitHub, "", func(ctx context.Context, cl *account.Client, proof account.DeviceProof) (account.SignInResult, error) {
		return cl.GitHubSignIn(ctx, code, verifier, proof)
	})
}

// DiscordSignIn is GitHubSignIn for Discord.
func (s *Session) DiscordSignIn(serviceURL, code, verifier string) (Status, error) {
	return s.signIn(serviceURL, account.ProviderDiscord, "", func(ctx context.Context, cl *account.Client, proof account.DeviceProof) (account.SignInResult, error) {
		return cl.DiscordSignIn(ctx, code, verifier, proof)
	})
}

// CodeSignIn is GitHubSignIn for the service's other OAuth providers ("x", "vercel").
func (s *Session) CodeSignIn(serviceURL, provider, code, verifier string) (Status, error) {
	return s.signIn(serviceURL, provider, "", func(ctx context.Context, cl *account.Client, proof account.DeviceProof) (account.SignInResult, error) {
		return cl.CodeSignIn(ctx, provider, code, verifier, proof)
	})
}

// PasskeySignIn signs this device in with the code the passkey page sent (anyremote://auth/passkey)
// and the verifier the page was opened with (oauth.BeginPasskey). A sign-up makes the account.
func (s *Session) PasskeySignIn(serviceURL, code, verifier string) (Status, error) {
	return s.signIn(serviceURL, account.ProviderPasskey, "", func(ctx context.Context, cl *account.Client, proof account.DeviceProof) (account.SignInResult, error) {
		return cl.PasskeySignIn(ctx, code, verifier, proof)
	})
}

// EmailSignIn signs this device in with an email whose link was opened and its password. Before the
// link is opened it fails with account.ErrEmailUnverified: offer EmailResend then.
func (s *Session) EmailSignIn(serviceURL, email, password string) (Status, error) {
	return s.signIn(serviceURL, account.ProviderEmail, "", func(ctx context.Context, cl *account.Client, proof account.DeviceProof) (account.SignInResult, error) {
		return cl.EmailSignIn(ctx, email, password, proof)
	})
}

// EmailRegister makes an account with an email and password and mails the link that verifies it; no
// device is signed in until the link is opened and EmailSignIn is called.
func EmailRegister(serviceURL, email, password string) (account.EmailSignUpResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return (&account.Client{BaseURL: serviceURL}).EmailRegister(ctx, email, password)
}

// EmailResend mails the verification link again.
func EmailResend(serviceURL, email string) (account.EmailSignUpResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return (&account.Client{BaseURL: serviceURL}).EmailResend(ctx, email)
}

// EmailForgot mails a link to a page where a new password is chosen.
func EmailForgot(serviceURL, email string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return (&account.Client{BaseURL: serviceURL}).EmailForgot(ctx, email)
}

// GoogleSignIn signs this device in with a Google ID token and the raw nonce whose hash it carries.
func (s *Session) GoogleSignIn(serviceURL, idToken, rawNonce string) (Status, error) {
	return s.signIn(serviceURL, account.ProviderGoogle, "", func(ctx context.Context, cl *account.Client, proof account.DeviceProof) (account.SignInResult, error) {
		return cl.GoogleSignIn(ctx, idToken, rawNonce, proof)
	})
}

// AppleSignIn signs this device in with an Apple identity token issued for the SHA-256 of rawNonce;
// authCode (may be "") lets the service revoke the Apple sign-in if the account is deleted.
func (s *Session) AppleSignIn(serviceURL, idToken, rawNonce, authCode string) (Status, error) {
	return s.signIn(serviceURL, account.ProviderApple, "", func(ctx context.Context, cl *account.Client, proof account.DeviceProof) (account.SignInResult, error) {
		return cl.AppleSignIn(ctx, idToken, rawNonce, authCode, proof)
	})
}

// Providers lists how the service at serviceURL can be signed in to.
func Providers(serviceURL string) (account.Providers, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	return (&account.Client{BaseURL: serviceURL}).Providers(ctx)
}

// signIn signs this device in with call, keeps the sign-in, and starts the account's chain when it has
// none yet. username is what the device was signed in as ("": the account's first, if any).
//
// provider is the way it signs in. When no account has it yet, nothing is signed in and the Status
// carries NewWay.
func (s *Session) signIn(serviceURL, provider, username string, call func(context.Context, *account.Client, account.DeviceProof) (account.SignInResult, error)) (Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx, cancel := s.ctx()
	defer cancel()
	me, err := s.signer()
	if err != nil {
		return Status{}, err
	}
	proof, err := account.SignDeviceProof(me, s.DeviceName, s.Platform, time.Now())
	if err != nil {
		return Status{}, err
	}
	proof.AskNew = true
	cl := &account.Client{BaseURL: serviceURL}
	res, err := call(ctx, cl, proof)
	if err != nil {
		return Status{}, err
	}
	if res.Ticket != "" {
		s.asked = &newWay{serviceURL: serviceURL, provider: provider, ticket: res.Ticket}
		return Status{NewWay: &NewWay{Provider: provider, Label: res.NewWayLabel}}, nil
	}
	asked := s.asked
	s.asked = nil
	if s.cur != nil && s.cur.AccountID != res.AccountID {
		s.clearChain() // leaving the account this device was on
	} else {
		s.loseChain()
	}
	s.set(&Saved{ServiceURL: serviceURL, AccountID: res.AccountID, DeviceID: res.DeviceID, Username: username, Provider: provider,
		RefreshToken: res.RefreshToken, AccessToken: res.AccessToken, AccessExpiresAt: res.AccessExpiresAt})

	recovery := ""
	if res.NeedsGenesis {
		if recovery, err = s.genesis(ctx, cl, res.AccessToken, res.AccountID); err != nil {
			return Status{}, err
		}
	}
	st, err := s.status(ctx)
	if err != nil {
		return Status{}, err
	}
	if asked != nil && asked.link && asked.serviceURL == serviceURL {
		linked, lerr := asked.provider, s.linkTicket(ctx, asked.ticket)
		if lerr == nil {
			if again, err := s.status(ctx); err == nil {
				st = again
			}
			st.Linked = linked
		} else {
			st.LinkError = lerr.Error()
		}
	}
	if username == "" && len(st.Usernames) > 0 && s.cur != nil {
		next := *s.cur
		next.Username = st.Usernames[0]
		s.set(&next)
	}
	st.RecoveryCode = recovery
	return st, nil
}

func (s *Session) linkTicket(ctx context.Context, ticket string) error {
	cl, access, err := s.access(ctx)
	if err != nil {
		return err
	}
	return cl.LinkTicket(ctx, access, ticket)
}

// CreateNew makes a new account for the way the last sign-in's NewWay named, and signs in to it.
func (s *Session) CreateNew() (Status, error) {
	s.mu.Lock()
	w := s.asked
	if w != nil {
		w.link = false
	}
	s.mu.Unlock()
	if w == nil {
		return Status{}, account.ErrTicketExpired
	}
	return s.signIn(w.serviceURL, w.provider, "", func(ctx context.Context, cl *account.Client, p account.DeviceProof) (account.SignInResult, error) {
		return cl.CreateFromTicket(ctx, w.ticket, p)
	})
}

// UseExisting says the person already has an account: the next sign-in, with the way they used before,
// also adds the way NewWay named to it.
func (s *Session) UseExisting() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.asked != nil {
		s.asked.link = true
	}
}

// ForgetNewWay drops a NewWay the person gave up on.
func (s *Session) ForgetNewWay() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.asked = nil
}

// genesis starts the account's device chain with this device and a new recovery code.
func (s *Session) genesis(ctx context.Context, cl *account.Client, access, acct string) (string, error) {
	me, err := s.signer()
	if err != nil {
		return "", err
	}
	code := devicechain.NewRecoveryCode()
	rs, err := devicechain.RecoverySigner(code)
	if err != nil {
		return "", err
	}
	k, rk := me.Keys(), rs.Keys()
	rec, err := devicechain.NewState(acct).Next(me, devicechain.Record{Op: devicechain.OpGenesis, DeviceID: me.ID,
		DeviceName: s.DeviceName, Platform: s.Platform, DeviceKeys: &k, Recovery: &rk}, time.Now().Unix())
	if err != nil {
		return "", err
	}
	if err := cl.AppendRecord(ctx, access, rec); err != nil {
		if errors.Is(err, account.ErrChainConflict) {
			return "", nil // another device started it first: this one asks to join
		}
		return "", err
	}
	return code, nil
}

// status reads the account and keeps its chain when this device is on it. Under mu.
func (s *Session) status(ctx context.Context) (Status, error) {
	cl, access, err := s.access(ctx)
	if err != nil {
		return Status{}, err
	}
	me, err := cl.Me(ctx, access)
	if account.IsUnauthorized(err) {
		// Off the account, or the account was merged into another: the refresh token knows.
		if err := s.renew(ctx); err != nil {
			return Status{}, err
		}
		me, err = cl.Me(ctx, s.cur.AccessToken)
		access = s.cur.AccessToken
	}
	if err != nil {
		if account.IsUnauthorized(err) {
			s.signedOut()
		}
		return Status{}, err
	}
	out := Status{AccountID: me.AccountID, DeviceID: me.DeviceID, DeviceStatus: me.DeviceStatus, ApprovalCode: me.ApprovalCode,
		Usernames: []string{}, Identities: me.Identities, Devices: me.Devices, Name: me.Name, NameSet: me.NameSet, AvatarURL: me.AvatarURL, AdminPath: me.AdminPath}
	for _, i := range me.Identities {
		if i.Username != "" {
			out.Usernames = append(out.Usernames, i.Username)
		}
	}
	out.Provider = signedInWith(s.cur.Provider, me.Identities)
	if me.DeviceStatus == account.StatusPending && s.join(ctx) {
		return s.status(ctx) // joined: read the account as a device on it
	}
	if me.DeviceStatus == account.StatusActive {
		if err := s.syncChain(ctx, cl, access); err != nil {
			return Status{}, err
		}
	}
	return out, nil
}

// signedInWith is the way this device signed in, while the account still has it; not kept by an older
// version, it is known only when the account has just one.
func signedInWith(kept string, ids []account.IdentitySummary) string {
	for _, i := range ids {
		if i.Provider == kept {
			return kept
		}
	}
	if len(ids) == 1 {
		return ids[0].Provider
	}
	return ""
}

func (s *Session) syncChain(ctx context.Context, cl *account.Client, access string) error {
	recs, err := cl.Chain(ctx, access)
	if err != nil {
		return err
	}
	if err := s.Store.SetAccountChain(s.cur.AccountID, recs); err != nil {
		return err
	}
	if s.OnChain != nil {
		acct, kept := s.Store.AccountChain()
		s.OnChain(acct, kept)
	}
	return nil
}

// join adds this signed-in device to the account's chain on its own say, signed with its own keys: a
// device that signed in needs no other device's approval. False when it couldn't (the account has no
// chain yet, the service is older, offline): the device stays waiting and the next status tries again.
// Under mu.
func (s *Session) join(ctx context.Context) bool {
	me, err := s.signer()
	if err != nil {
		return false
	}
	cl, access, err := s.access(ctx)
	if err != nil {
		return false
	}
	if recs, err := cl.Chain(ctx, access); err != nil || len(recs) == 0 {
		return false
	}
	k := me.Keys()
	if err := s.appendRecord(ctx, me, devicechain.Record{Op: devicechain.OpAdd, DeviceID: me.ID, DeviceName: s.DeviceName, Platform: s.Platform, DeviceKeys: &k}); err != nil {
		return false
	}
	// The access token still says waiting: swap it for one that says active (a gateway reads it).
	_ = s.renew(ctx)
	return true
}

// Restore takes back a sign-in kept from before (OnSaved's).
func (s *Session) Restore(sv Saved) error {
	if sv.ServiceURL == "" || sv.RefreshToken == "" {
		return errors.New("保存的登录信息不完整")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cur = &sv
	return nil
}

// Status re-reads the account: whether this device was let in, the account's devices. Keeps the device
// chain fresh too.
func (s *Session) Status() (Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx, cancel := s.ctx()
	defer cancel()
	return s.status(ctx)
}

// Approvals lists the devices asking to join.
func (s *Session) Approvals() ([]account.PendingApproval, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx, cancel := s.ctx()
	defer cancel()
	cl, access, err := s.access(ctx)
	if err != nil {
		return nil, err
	}
	aps, err := cl.Approvals(ctx, access)
	if aps == nil {
		aps = []account.PendingApproval{}
	}
	return aps, err
}

// SignIns lists the account's latest sign-ins, newest first: device, how, address and place.
func (s *Session) SignIns() ([]account.SignIn, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx, cancel := s.ctx()
	defer cancel()
	cl, access, err := s.access(ctx)
	if err != nil {
		return nil, err
	}
	out, err := cl.SignIns(ctx, access)
	if out == nil {
		out = []account.SignIn{}
	}
	return out, err
}

// appendRecord signs r as the chain's next record with signer and sends it, trying once more if another
// device changed the chain meanwhile; then keeps the new chain. Under mu.
func (s *Session) appendRecord(ctx context.Context, signer *devicechain.Signer, r devicechain.Record) error {
	cl, access, err := s.access(ctx)
	if err != nil {
		return err
	}
	acct := s.cur.AccountID
	for try := 0; ; try++ {
		recs, err := cl.Chain(ctx, access)
		if err != nil {
			return err
		}
		st := devicechain.NewState(acct)
		if len(recs) > 0 {
			if st, err = devicechain.Verify(acct, recs); err != nil {
				return err
			}
		}
		rec, err := st.Next(signer, r, time.Now().Unix())
		if err != nil {
			return err
		}
		err = cl.AppendRecord(ctx, access, rec)
		if errors.Is(err, account.ErrChainConflict) && try == 0 {
			continue
		}
		if err != nil {
			return err
		}
		if r.Op == devicechain.OpRemove && r.DeviceID == s.Store.Identity().DeviceID {
			return nil // left the account: the chain no longer has this device to keep it by
		}
		return s.syncChain(ctx, cl, access)
	}
}

// Approve lets in a device that asked to join. Check first that both screens show the same code.
func (s *Session) Approve(approvalID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx, cancel := s.ctx()
	defer cancel()
	cl, access, err := s.access(ctx)
	if err != nil {
		return err
	}
	aps, err := cl.Approvals(ctx, access)
	if err != nil {
		return err
	}
	for _, ap := range aps {
		if ap.ID == approvalID {
			me, err := s.signer()
			if err != nil {
				return err
			}
			k := ap.Keys
			return s.appendRecord(ctx, me, devicechain.Record{Op: devicechain.OpAdd, DeviceID: ap.DeviceID, DeviceName: ap.Name, Platform: ap.Platform, DeviceKeys: &k})
		}
	}
	return account.ErrNoApproval
}

// Deny turns down a device's request to join.
func (s *Session) Deny(approvalID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx, cancel := s.ctx()
	defer cancel()
	cl, access, err := s.access(ctx)
	if err != nil {
		return err
	}
	return cl.DenyApproval(ctx, access, approvalID)
}

// JoinWithRecoveryCode lets this (pending) device in with the account's recovery code.
func (s *Session) JoinWithRecoveryCode(code string) error {
	rs, err := devicechain.RecoverySigner(code)
	if err != nil {
		return err
	}
	me, err := s.signer()
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx, cancel := s.ctx()
	defer cancel()
	k := me.Keys()
	err = s.appendRecord(ctx, rs, devicechain.Record{Op: devicechain.OpAdd, DeviceID: me.ID, DeviceName: s.DeviceName, Platform: s.Platform, DeviceKeys: &k})
	var e *account.Error
	if errors.As(err, &e) && e.Status == 400 {
		return errors.New("恢复码不对")
	}
	return err
}

// RemoveDevice takes a device off the account: it stops connecting without a code and is signed out.
func (s *Session) RemoveDevice(deviceID string) error {
	me, err := s.signer()
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx, cancel := s.ctx()
	defer cancel()
	return s.appendRecord(ctx, me, devicechain.Record{Op: devicechain.OpRemove, DeviceID: deviceID})
}

// NewRecoveryCode replaces the account's recovery code (the old one stops working) and returns the new
// one, to show once.
func (s *Session) NewRecoveryCode() (string, error) {
	me, err := s.signer()
	if err != nil {
		return "", err
	}
	code := devicechain.NewRecoveryCode()
	rs, err := devicechain.RecoverySigner(code)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx, cancel := s.ctx()
	defer cancel()
	rk := rs.Keys()
	if err := s.appendRecord(ctx, me, devicechain.Record{Op: devicechain.OpRecovery, Recovery: &rk}); err != nil {
		return "", err
	}
	return code, nil
}

// LinkGitHub adds a GitHub account (the code its page gave and the PKCE verifier) to the signed-in
// account, and answers the account as it is now.
func (s *Session) LinkGitHub(code, verifier string) (Status, error) {
	return s.withAccount(func(ctx context.Context, cl *account.Client, access string) error {
		return cl.LinkGitHub(ctx, access, code, verifier)
	})
}

// LinkCode is LinkGitHub for the service's other OAuth providers ("x", "vercel").
func (s *Session) LinkCode(provider, code, verifier string) (Status, error) {
	return s.withAccount(func(ctx context.Context, cl *account.Client, access string) error {
		return cl.LinkCode(ctx, access, provider, code, verifier)
	})
}

// PasskeyAddURL answers the page to open in a browser to add a passkey to the signed-in account; it
// ends on anyremote://auth/passkey?linked=1.
func (s *Session) PasskeyAddURL() (string, error) {
	var u string
	_, err := s.withAccount(func(ctx context.Context, cl *account.Client, access string) (err error) {
		u, err = cl.PasskeyTicket(ctx, access)
		return err
	})
	return u, err
}

// LinkDiscord is LinkGitHub for Discord.
func (s *Session) LinkDiscord(code, verifier string) (Status, error) {
	return s.withAccount(func(ctx context.Context, cl *account.Client, access string) error {
		return cl.LinkDiscord(ctx, access, code, verifier)
	})
}

// LinkGoogle adds a Google account (an ID token and the raw nonce whose hash it carries) to the
// signed-in account.
func (s *Session) LinkGoogle(idToken, rawNonce string) (Status, error) {
	return s.withAccount(func(ctx context.Context, cl *account.Client, access string) error {
		return cl.LinkGoogle(ctx, access, idToken, rawNonce)
	})
}

// LinkApple adds an Apple ID to the account, as AppleSignIn's token.
func (s *Session) LinkApple(idToken, rawNonce, authCode string) (Status, error) {
	return s.withAccount(func(ctx context.Context, cl *account.Client, access string) error {
		return cl.LinkApple(ctx, access, idToken, rawNonce, authCode)
	})
}

// LinkPassword gives the account a username and password to sign in with.
func (s *Session) LinkPassword(username, password string) (Status, error) {
	return s.withAccount(func(ctx context.Context, cl *account.Client, access string) error {
		return cl.LinkPassword(ctx, access, username, password)
	})
}

// Unlink removes a way to sign in (an IdentitySummary.ID from Status.Identities) from the account.
func (s *Session) Unlink(id string) (Status, error) {
	return s.withAccount(func(ctx context.Context, cl *account.Client, access string) error {
		return cl.UnlinkIdentity(ctx, access, id)
	})
}

// SetName changes the account's nickname ("" clears it).
func (s *Session) SetName(name string) (Status, error) {
	return s.withAccount(func(ctx context.Context, cl *account.Client, access string) error {
		return cl.UpdateProfile(ctx, access, account.ProfileUpdate{Name: &name})
	})
}

// SetAvatar uploads a picture (PNG, JPEG or GIF, any size: it is cropped square and shrunk first);
// nil removes it.
func (s *Session) SetAvatar(img []byte) (Status, error) {
	u := account.ProfileUpdate{RemoveAvatar: img == nil}
	var small []byte
	if img != nil {
		var err error
		small, err = ShrinkAvatar(img)
		if err != nil {
			return Status{}, err
		}
		u.Avatar = small
	}
	st, err := s.withAccount(func(ctx context.Context, cl *account.Client, access string) error {
		return cl.UpdateProfile(ctx, access, u)
	})
	if err == nil && len(small) > 0 && st.AvatarURL != "" {
		WriteAvatarCache(s.avatarCacheDir(), st.AvatarURL, small)
	}
	return st, err
}

func (s *Session) avatarCacheDir() string {
	if s.Store == nil {
		return ""
	}
	dir := s.Store.Dir()
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, "avatars")
}

// Avatar downloads the picture a Status's AvatarURL names, serving from the local disk cache when available.
func (s *Session) Avatar(avatarURL string) ([]byte, error) {
	if avatarURL == "" {
		return nil, errors.New("账号没有头像")
	}
	cacheDir := s.avatarCacheDir()
	if raw, ok := ReadAvatarCache(cacheDir, avatarURL); ok {
		return raw, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx, cancel := s.ctx()
	defer cancel()
	cl, access, err := s.access(ctx)
	if err != nil {
		return nil, err
	}
	raw, err := cl.FetchAvatar(ctx, access, avatarURL)
	if err != nil {
		return nil, err
	}
	WriteAvatarCache(cacheDir, avatarURL, raw)
	return raw, nil
}

// withAccount makes one call as the signed-in device, then re-reads the account.
func (s *Session) withAccount(call func(context.Context, *account.Client, string) error) (Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx, cancel := s.ctx()
	defer cancel()
	cl, access, err := s.access(ctx)
	if err != nil {
		return Status{}, err
	}
	if err := call(ctx, cl, access); err != nil {
		var e *account.Error
		if !errors.As(err, &e) || e.Merge == nil {
			return Status{}, err
		}
		st, serr := s.status(ctx)
		if serr != nil {
			return Status{}, err
		}
		offer := *e.Merge
		s.merge, offer.Ticket = offer.Ticket, ""
		st.Merge = &offer
		return st, nil
	}
	return s.status(ctx)
}

// Merge merges the account the last Status.Merge named into the signed-in one: its ways to sign in and
// its devices move here, and it is gone, with its recovery code.
func (s *Session) Merge() (Status, error) {
	return s.withAccount(func(ctx context.Context, cl *account.Client, access string) error {
		if s.merge == "" {
			return account.ErrMergeExpired
		}
		return cl.MergeAccount(ctx, access, s.merge)
	})
}

// DeleteAccount deletes the signed-in account for good, with its ways to sign in and its device list;
// every device on it is signed out.
func (s *Session) DeleteAccount() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx, cancel := s.ctx()
	defer cancel()
	cl, access, err := s.access(ctx)
	if err != nil {
		return err
	}
	if err := cl.DeleteAccount(ctx, access); err != nil {
		return err
	}
	s.clearChain()
	s.set(nil)
	return nil
}

// ChangePassword changes the account's password from this device.
func (s *Session) ChangePassword(oldPassword, newPassword string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ctx, cancel := s.ctx()
	defer cancel()
	cl, access, err := s.access(ctx)
	if err != nil {
		return err
	}
	return cl.ChangePassword(ctx, access, oldPassword, newPassword)
}

// ResetPassword sets a new password with the account's recovery code (no sign-in needed).
func ResetPassword(serviceURL, username, recoveryCode, newPassword string) error {
	rs, err := devicechain.RecoverySigner(recoveryCode)
	if err != nil {
		return err
	}
	r, err := account.SignPasswordReset(rs, username, newPassword, time.Now())
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return (&account.Client{BaseURL: serviceURL}).ResetPassword(ctx, r)
}

// SignOut signs this device out: it leaves the account's device chain (unless it is the last device on
// it, which would lock the account), its sign-in is revoked and the chain forgotten. Signed out here
// even when the service can't be reached.
func (s *Session) SignOut() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cur == nil {
		s.clearChain()
		return nil
	}
	ctx, cancel := s.ctx()
	defer cancel()
	var err error
	if cl, access, aerr := s.access(ctx); aerr == nil {
		if me, merr := cl.Me(ctx, access); merr == nil && me.DeviceStatus == account.StatusActive && len(me.Devices) > 1 {
			if sg, serr := s.signer(); serr == nil {
				err = s.appendRecord(ctx, sg, devicechain.Record{Op: devicechain.OpRemove, DeviceID: sg.ID})
			}
		}
		if e := cl.SignOut(ctx, access); err == nil && !account.IsUnauthorized(e) {
			err = e
		}
	}
	s.clearChain()
	s.set(nil)
	if errors.Is(err, account.ErrUnreachable) {
		return nil
	}
	return err
}
