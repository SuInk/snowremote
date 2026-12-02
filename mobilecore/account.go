package mobilecore

import (
	"context"
	"encoding/json"
	"errors"
	"runtime"
	"time"

	"anyremote/internal/account"
	"anyremote/internal/devicechain"
)

// ---- The AnyRemote account: username and password ----
//
// Everything that signs with this device's key is here, so the apps only show screens:
//
//   - First run: AccountRegister (new account) or AccountSignIn. Both answer AccountStatus. A new account
//     answers its recovery_code once: show it and have the person write it down; it is the only way back
//     in (and to reset the password) if every device is lost.
//   - A device whose status is "pending" waits for a device on the account to approve it (both screens
//     show approval_code), or joins at once with AccountJoinWithRecoveryCode. AccountStatusJSON re-checks.
//   - A device on the account lists requests with AccountApprovalsJSON and approves (AccountApprove) or
//     denies (AccountDeny) them; removes devices with AccountRemoveDevice.
//   - The core keeps the account's device chain itself (SetAccountChain is called for you), so devices on
//     the account connect to each other with no pairing code.
//
// The sign-in (EventAccountSession) is the app's to keep, in the Keychain / Keystore: it is sent whenever
// it changes, and must be handed back with AccountRestore on the next launch. Its refresh token works
// once: always keep the newest. The event's payload is null after signing out.

// EventAccountSession carries AccountSession (null once signed out).
const EventAccountSession = "account_session"

// AccountSession is the sign-in the app keeps between launches.
type AccountSession struct {
	ServiceURL      string `json:"service_url"`
	AccountID       string `json:"account_id"`
	DeviceID        string `json:"device_id"`
	Username        string `json:"username,omitempty"`
	RefreshToken    string `json:"refresh_token"`
	AccessToken     string `json:"access_token,omitempty"`
	AccessExpiresAt int64  `json:"access_expires_at,omitempty"`
}

// AccountStatus is what the account calls answer.
type AccountStatus struct {
	AccountID    string                  `json:"account_id"`
	DeviceID     string                  `json:"device_id"`
	DeviceStatus string                  `json:"device_status"`           // "active" or "pending"
	ApprovalCode string                  `json:"approval_code,omitempty"` // pending: the two digits both screens show
	RecoveryCode string                  `json:"recovery_code,omitempty"` // only when this call made it: show it once
	Usernames    []string                `json:"usernames"`
	Devices      []account.AccountDevice `json:"devices"`
}

var errNotSignedIn = errors.New("还没有登录账号")

func accountPlatform() string {
	if runtime.GOOS == "darwin" {
		return "ios" // gomobile builds the iPhone as darwin
	}
	return runtime.GOOS
}

func (c *Core) signer() (*devicechain.Signer, error) {
	return devicechain.DeviceSigner(c.store.Identity().PrivateKey)
}

func (c *Core) proof() (account.DeviceProof, error) {
	s, err := c.signer()
	if err != nil {
		return account.DeviceProof{}, err
	}
	return account.SignDeviceProof(s, c.deviceName, accountPlatform(), time.Now())
}

func accountCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 30*time.Second)
}

// setSession keeps sess (nil: signed out) and hands it to the app to keep. Under acctMu.
func (c *Core) setSession(sess *AccountSession) {
	c.acct = sess
	if sess == nil {
		c.emit(EventAccountSession, nil)
		return
	}
	cp := *sess
	c.emit(EventAccountSession, cp)
}

// access is a working access token, refreshed when it is about to run out. Under acctMu, which also
// keeps two refreshes from racing (a refresh token used twice signs the device out).
func (c *Core) access(ctx context.Context) (*account.Client, string, error) {
	sess := c.acct
	if sess == nil {
		return nil, "", errNotSignedIn
	}
	cl := &account.Client{BaseURL: sess.ServiceURL}
	if sess.AccessToken != "" && time.Until(time.Unix(sess.AccessExpiresAt, 0)) > time.Minute {
		return cl, sess.AccessToken, nil
	}
	res, err := cl.Refresh(ctx, sess.RefreshToken)
	if err != nil {
		if account.IsUnauthorized(err) {
			c.store.ClearAccountChain()
			c.setSession(nil)
		}
		return nil, "", err
	}
	next := *sess
	next.RefreshToken, next.AccessToken, next.AccessExpiresAt = res.RefreshToken, res.AccessToken, res.AccessExpiresAt
	c.setSession(&next)
	return cl, next.AccessToken, nil
}

// AccountRegister makes an account with a username and password, signs this device in and starts the
// account's device list with it. Answers AccountStatus JSON, with the new recovery_code.
func (c *Core) AccountRegister(serviceURL, username, password string) (string, error) {
	return c.passwordSignIn(serviceURL, username, password, true)
}

// AccountSignIn signs this device in with a username and password. Answers AccountStatus JSON: "active"
// when it is already on the account, else "pending" until approved.
func (c *Core) AccountSignIn(serviceURL, username, password string) (string, error) {
	return c.passwordSignIn(serviceURL, username, password, false)
}

func (c *Core) passwordSignIn(serviceURL, username, password string, register bool) (string, error) {
	c.acctMu.Lock()
	defer c.acctMu.Unlock()
	ctx, cancel := accountCtx()
	defer cancel()
	proof, err := c.proof()
	if err != nil {
		return "", err
	}
	cl := &account.Client{BaseURL: serviceURL}
	var res account.SignInResult
	if register {
		res, err = cl.PasswordRegister(ctx, username, password, proof)
	} else {
		res, err = cl.PasswordSignIn(ctx, username, password, proof)
	}
	if err != nil {
		return "", err
	}
	u, _ := account.NormalizeUsername(username)
	c.store.ClearAccountChain() // whatever account this device was on before
	c.setSession(&AccountSession{ServiceURL: serviceURL, AccountID: res.AccountID, DeviceID: res.DeviceID, Username: u,
		RefreshToken: res.RefreshToken, AccessToken: res.AccessToken, AccessExpiresAt: res.AccessExpiresAt})

	recovery := ""
	if res.NeedsGenesis {
		if recovery, err = c.genesis(ctx, cl, res.AccessToken, res.AccountID); err != nil {
			return "", err
		}
	}
	st, err := c.status(ctx)
	if err != nil {
		return "", err
	}
	st.RecoveryCode = recovery
	return marshal(st)
}

// genesis starts the account's device list with this device and a new recovery code.
func (c *Core) genesis(ctx context.Context, cl *account.Client, access, acct string) (string, error) {
	me, err := c.signer()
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
		DeviceName: c.deviceName, Platform: accountPlatform(), DeviceKeys: &k, Recovery: &rk}, time.Now().Unix())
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

// status reads the account and keeps its chain when this device is on it. Under acctMu.
func (c *Core) status(ctx context.Context) (AccountStatus, error) {
	cl, access, err := c.access(ctx)
	if err != nil {
		return AccountStatus{}, err
	}
	me, err := cl.Me(ctx, access)
	if err != nil {
		if account.IsUnauthorized(err) {
			c.store.ClearAccountChain()
			c.setSession(nil)
		}
		return AccountStatus{}, err
	}
	out := AccountStatus{AccountID: me.AccountID, DeviceID: me.DeviceID, DeviceStatus: me.DeviceStatus, ApprovalCode: me.ApprovalCode,
		Usernames: []string{}, Devices: me.Devices}
	for _, i := range me.Identities {
		if i.Username != "" {
			out.Usernames = append(out.Usernames, i.Username)
		}
	}
	if me.DeviceStatus == account.StatusActive {
		if err := c.syncChain(ctx, cl, access); err != nil {
			return AccountStatus{}, err
		}
	}
	return out, nil
}

func (c *Core) syncChain(ctx context.Context, cl *account.Client, access string) error {
	recs, err := cl.Chain(ctx, access)
	if err != nil {
		return err
	}
	return c.store.SetAccountChain(c.acct.AccountID, recs)
}

// AccountRestore takes back the sign-in the app kept (EventAccountSession's payload) on launch.
func (c *Core) AccountRestore(sessionJSON string) error {
	var s AccountSession
	if err := json.Unmarshal([]byte(sessionJSON), &s); err != nil || s.ServiceURL == "" || s.RefreshToken == "" {
		return errors.New("保存的登录信息不完整")
	}
	c.acctMu.Lock()
	defer c.acctMu.Unlock()
	c.acct = &s
	return nil
}

// AccountStatusJSON re-reads the account (AccountStatus JSON): whether this device was let in, the
// account's devices. Keeps the device chain fresh too.
func (c *Core) AccountStatusJSON() (string, error) {
	c.acctMu.Lock()
	defer c.acctMu.Unlock()
	ctx, cancel := accountCtx()
	defer cancel()
	st, err := c.status(ctx)
	if err != nil {
		return "", err
	}
	return marshal(st)
}

// AccountApprovalsJSON lists devices asking to join: [{"id","device_id","device_name","platform","code",…}].
func (c *Core) AccountApprovalsJSON() (string, error) {
	c.acctMu.Lock()
	defer c.acctMu.Unlock()
	ctx, cancel := accountCtx()
	defer cancel()
	cl, access, err := c.access(ctx)
	if err != nil {
		return "", err
	}
	aps, err := cl.Approvals(ctx, access)
	if err != nil {
		return "", err
	}
	if aps == nil {
		aps = []account.PendingApproval{}
	}
	return marshal(aps)
}

// appendRecord signs r as the next record of the account's chain with s and sends it, trying again once
// if another device changed the chain meanwhile. Then keeps the new chain. Under acctMu.
func (c *Core) appendRecord(ctx context.Context, s *devicechain.Signer, r devicechain.Record) error {
	cl, access, err := c.access(ctx)
	if err != nil {
		return err
	}
	for try := 0; ; try++ {
		recs, err := cl.Chain(ctx, access)
		if err != nil {
			return err
		}
		st := devicechain.NewState(c.acct.AccountID)
		if len(recs) > 0 {
			if st, err = devicechain.Verify(c.acct.AccountID, recs); err != nil {
				return err
			}
		}
		rec, err := st.Next(s, r, time.Now().Unix())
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
		if s.ID == devicechain.SignerRecovery || r.Op != devicechain.OpRemove || r.DeviceID != s.ID {
			return c.syncChain(ctx, cl, access)
		}
		return nil
	}
}

// AccountApprove lets a device that asked to join in (its id from AccountApprovalsJSON). Check first
// that both screens show the same code.
func (c *Core) AccountApprove(approvalID string) error {
	c.acctMu.Lock()
	defer c.acctMu.Unlock()
	ctx, cancel := accountCtx()
	defer cancel()
	cl, access, err := c.access(ctx)
	if err != nil {
		return err
	}
	aps, err := cl.Approvals(ctx, access)
	if err != nil {
		return err
	}
	for _, ap := range aps {
		if ap.ID == approvalID {
			me, err := c.signer()
			if err != nil {
				return err
			}
			k := ap.Keys
			return c.appendRecord(ctx, me, devicechain.Record{Op: devicechain.OpAdd, DeviceID: ap.DeviceID, DeviceName: ap.Name, Platform: ap.Platform, DeviceKeys: &k})
		}
	}
	return account.ErrNoApproval
}

// AccountDeny turns down a device's request to join.
func (c *Core) AccountDeny(approvalID string) error {
	c.acctMu.Lock()
	defer c.acctMu.Unlock()
	ctx, cancel := accountCtx()
	defer cancel()
	cl, access, err := c.access(ctx)
	if err != nil {
		return err
	}
	return cl.DenyApproval(ctx, access, approvalID)
}

// AccountJoinWithRecoveryCode lets this (pending) device in with the account's recovery code, when no
// device on the account is at hand.
func (c *Core) AccountJoinWithRecoveryCode(code string) error {
	rs, err := devicechain.RecoverySigner(code)
	if err != nil {
		return err
	}
	me, err := c.signer()
	if err != nil {
		return err
	}
	c.acctMu.Lock()
	defer c.acctMu.Unlock()
	ctx, cancel := accountCtx()
	defer cancel()
	k := me.Keys()
	err = c.appendRecord(ctx, rs, devicechain.Record{Op: devicechain.OpAdd, DeviceID: me.ID, DeviceName: c.deviceName, Platform: accountPlatform(), DeviceKeys: &k})
	var e *account.Error
	if errors.As(err, &e) && e.Status == 400 {
		return errors.New("恢复码不对")
	}
	return err
}

// AccountRemoveDevice takes a device off the account: it stops connecting without a code, and is
// signed out of the account.
func (c *Core) AccountRemoveDevice(deviceID string) error {
	me, err := c.signer()
	if err != nil {
		return err
	}
	c.acctMu.Lock()
	defer c.acctMu.Unlock()
	ctx, cancel := accountCtx()
	defer cancel()
	return c.appendRecord(ctx, me, devicechain.Record{Op: devicechain.OpRemove, DeviceID: deviceID})
}

// AccountNewRecoveryCode replaces the account's recovery code; the old one stops working. Answers the
// new one, to show once.
func (c *Core) AccountNewRecoveryCode() (string, error) {
	me, err := c.signer()
	if err != nil {
		return "", err
	}
	code := devicechain.NewRecoveryCode()
	rs, err := devicechain.RecoverySigner(code)
	if err != nil {
		return "", err
	}
	c.acctMu.Lock()
	defer c.acctMu.Unlock()
	ctx, cancel := accountCtx()
	defer cancel()
	rk := rs.Keys()
	if err := c.appendRecord(ctx, me, devicechain.Record{Op: devicechain.OpRecovery, Recovery: &rk}); err != nil {
		return "", err
	}
	return code, nil
}

// AccountChangePassword changes the account's password from this device.
func (c *Core) AccountChangePassword(oldPassword, newPassword string) error {
	c.acctMu.Lock()
	defer c.acctMu.Unlock()
	ctx, cancel := accountCtx()
	defer cancel()
	cl, access, err := c.access(ctx)
	if err != nil {
		return err
	}
	return cl.ChangePassword(ctx, access, oldPassword, newPassword)
}

// AccountResetPassword sets a new password with the account's recovery code (no sign-in needed).
func (c *Core) AccountResetPassword(serviceURL, username, recoveryCode, newPassword string) error {
	rs, err := devicechain.RecoverySigner(recoveryCode)
	if err != nil {
		return err
	}
	r, err := account.SignPasswordReset(rs, username, newPassword, time.Now())
	if err != nil {
		return err
	}
	ctx, cancel := accountCtx()
	defer cancel()
	return (&account.Client{BaseURL: serviceURL}).ResetPassword(ctx, r)
}

// AccountSignOut signs this device out: it leaves the account's device list (unless it is the last
// device on it, which would lock the account), its sign-in is revoked and the chain forgotten.
func (c *Core) AccountSignOut() error {
	c.acctMu.Lock()
	defer c.acctMu.Unlock()
	if c.acct == nil {
		c.store.ClearAccountChain()
		return nil
	}
	ctx, cancel := accountCtx()
	defer cancel()
	var err error
	if cl, access, aerr := c.access(ctx); aerr == nil {
		if me, serr := cl.Me(ctx, access); serr == nil && me.DeviceStatus == account.StatusActive && len(me.Devices) > 1 {
			if s, serr := c.signer(); serr == nil {
				err = c.appendRecord(ctx, s, devicechain.Record{Op: devicechain.OpRemove, DeviceID: s.ID})
			}
		}
		if e := cl.SignOut(ctx, access); err == nil && !account.IsUnauthorized(e) {
			err = e
		}
	}
	c.store.ClearAccountChain()
	c.setSession(nil)
	if errors.Is(err, account.ErrUnreachable) {
		return nil // signed out here; the service forgets the sign-in when it runs out
	}
	return err
}

func marshal(v any) (string, error) {
	b, err := json.Marshal(v)
	return string(b), err
}
