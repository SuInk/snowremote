package mobilecore

import (
	"encoding/json"
	"errors"
	"runtime"

	"anyremote/internal/account"
	"anyremote/internal/accountsession"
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
	Provider        string `json:"provider,omitempty"` // the way this device signed in ("github", …)
	RefreshToken    string `json:"refresh_token"`
	AccessToken     string `json:"access_token,omitempty"`
	AccessExpiresAt int64  `json:"access_expires_at,omitempty"`
}

// AccountStatus is what the account calls answer.
type AccountStatus struct {
	AccountID    string   `json:"account_id"`
	DeviceID     string   `json:"device_id"`
	DeviceStatus string   `json:"device_status"`           // "active" or "pending"
	ApprovalCode string   `json:"approval_code,omitempty"` // pending: the two digits both screens show
	RecoveryCode string   `json:"recovery_code,omitempty"` // only when this call made it: show it once
	Usernames    []string `json:"usernames"`
	// Identities are the ways to sign in to the account: [{"id", "provider", "email", "username"}].
	Identities []account.IdentitySummary `json:"identities"`
	Devices    []account.AccountDevice   `json:"devices"`
	// Name is the account's nickname, or a name its sign-ins give; name_set when it isn't a fallback.
	Name    string `json:"name,omitempty"`
	NameSet bool   `json:"name_set,omitempty"`
	// AvatarURL names the account's picture; AccountAvatar downloads it.
	AvatarURL string `json:"avatar_url,omitempty"`
	// AdminPath is the service's admin console, when this account may use it; the computers' app opens it.
	AdminPath string `json:"admin_path,omitempty"`
	// Provider is the way this device signed in ("" when not known).
	Provider string `json:"provider,omitempty"`
	// NewWay ({"provider", "label"}) is set, and nothing else, when a sign-in's way has no account yet:
	// this device is not signed in. Ask the person whether they already have an account, then call
	// AccountCreateNew, or AccountUseExisting and sign in the way they used before (which also adds the
	// new way to that account); AccountForgetNewWay when they give up.
	NewWay *accountsession.NewWay `json:"new_way,omitempty"`
	// Linked is the way such a sign-in added; LinkError why it couldn't be (the sign-in went through).
	Linked    string `json:"linked,omitempty"`
	LinkError string `json:"link_error,omitempty"`
	// Merge ({"provider", "name", "identities", "devices": [names]}) is set when a Link call found that
	// the way to sign in is another account's: nothing was added. Ask, then call AccountMerge.
	Merge *account.MergeOffer `json:"merge,omitempty"`
}

func accountPlatform() string {
	if runtime.GOOS == "darwin" {
		return "ios" // gomobile builds the iPhone as darwin
	}
	return runtime.GOOS
}

// account is the core's sign-in (internal/accountsession), made on first use.
func (c *Core) account() *accountsession.Session {
	c.acctOnce.Do(func() {
		c.acctSess = &accountsession.Session{Store: c.store, DeviceName: c.deviceName, Platform: accountPlatform(),
			OnSaved: func(sv *accountsession.Saved) {
				if sv == nil {
					c.emit(EventAccountSession, nil)
					return
				}
				c.emit(EventAccountSession, AccountSession(*sv))
			}}
	})
	return c.acctSess
}

func statusJSON(st accountsession.Status, err error) (string, error) {
	if err != nil {
		return "", err
	}
	return marshal(AccountStatus(st))
}

// AccountRegister makes an account with a username and password, signs this device in and starts the
// account's device list with it. Answers AccountStatus JSON, with the new recovery_code.
func (c *Core) AccountRegister(serviceURL, username, password string) (string, error) {
	return statusJSON(c.account().Register(serviceURL, username, password))
}

// AccountSignIn signs this device in with a username and password. Answers AccountStatus JSON: "active"
// when it is already on the account, else "pending" until approved.
func (c *Core) AccountSignIn(serviceURL, username, password string) (string, error) {
	return statusJSON(c.account().SignIn(serviceURL, username, password))
}

// AccountCreateNew makes a new account for the way the last sign-in's new_way named, and signs in to it.
func (c *Core) AccountCreateNew() (string, error) {
	return statusJSON(c.account().CreateNew())
}

// AccountUseExisting says the person already has an account: the next sign-in also adds the way
// new_way named to it.
func (c *Core) AccountUseExisting() { c.account().UseExisting() }

// AccountForgetNewWay drops a new_way the person gave up on.
func (c *Core) AccountForgetNewWay() { c.account().ForgetNewWay() }

// AccountMerge merges the account the last status's merge named into the signed-in one: its ways to
// sign in and its devices move here, and it is gone. Answers AccountStatus JSON.
func (c *Core) AccountMerge() (string, error) { return statusJSON(c.account().Merge()) }

// AccountDelete deletes the signed-in account for good and signs this device out; ask first. The
// account's other devices are signed out too.
func (c *Core) AccountDelete() error { return c.account().DeleteAccount() }

// AccountRestore takes back the sign-in the app kept (EventAccountSession's payload) on launch.
func (c *Core) AccountRestore(sessionJSON string) error {
	var s AccountSession
	if err := json.Unmarshal([]byte(sessionJSON), &s); err != nil {
		return errors.New("保存的登录信息不完整")
	}
	return c.account().Restore(accountsession.Saved(s))
}

// AccountStatusJSON re-reads the account (AccountStatus JSON): whether this device was let in, the
// account's devices. Keeps the device chain fresh too.
func (c *Core) AccountStatusJSON() (string, error) {
	return statusJSON(c.account().Status())
}

// AccountApprovalsJSON lists devices asking to join: [{"id","device_id","device_name","platform","code",…}].
func (c *Core) AccountApprovalsJSON() (string, error) {
	aps, err := c.account().Approvals()
	if err != nil {
		return "", err
	}
	return marshal(aps)
}

// AccountSignInsJSON lists the account's latest sign-ins, newest first:
// [{"at","device_id","device_name","platform","provider","ip","location","this_device"}].
func (c *Core) AccountSignInsJSON() (string, error) {
	ins, err := c.account().SignIns()
	if err != nil {
		return "", err
	}
	return marshal(ins)
}

// AccountApprove lets a device that asked to join in (its id from AccountApprovalsJSON). Check first
// that both screens show the same code.
func (c *Core) AccountApprove(approvalID string) error { return c.account().Approve(approvalID) }

// AccountDeny turns down a device's request to join.
func (c *Core) AccountDeny(approvalID string) error { return c.account().Deny(approvalID) }

// AccountJoinWithRecoveryCode lets this (pending) device in with the account's recovery code, when no
// device on the account is at hand.
func (c *Core) AccountJoinWithRecoveryCode(code string) error {
	return c.account().JoinWithRecoveryCode(code)
}

// AccountRemoveDevice takes a device off the account: it stops connecting without a code, and is
// signed out of the account.
func (c *Core) AccountRemoveDevice(deviceID string) error { return c.account().RemoveDevice(deviceID) }

// AccountNewRecoveryCode replaces the account's recovery code; the old one stops working. Answers the
// new one, to show once.
func (c *Core) AccountNewRecoveryCode() (string, error) { return c.account().NewRecoveryCode() }

// AccountChangePassword changes the account's password from this device.
func (c *Core) AccountChangePassword(oldPassword, newPassword string) error {
	return c.account().ChangePassword(oldPassword, newPassword)
}

// AccountResetPassword sets a new password with the account's recovery code (no sign-in needed).
func (c *Core) AccountResetPassword(serviceURL, username, recoveryCode, newPassword string) error {
	return accountsession.ResetPassword(serviceURL, username, recoveryCode, newPassword)
}

// AccountSetName changes the account's nickname ("" clears it). Answers AccountStatus JSON.
func (c *Core) AccountSetName(name string) (string, error) {
	return statusJSON(c.account().SetName(name))
}

// AccountSetAvatar uploads a picture for the account (PNG, JPEG or GIF of any size: it is cropped
// square and shrunk). Answers AccountStatus JSON.
func (c *Core) AccountSetAvatar(image []byte) (string, error) {
	if len(image) == 0 {
		return "", errors.New("没有图片")
	}
	return statusJSON(c.account().SetAvatar(image))
}

// AccountRemoveAvatar removes the account's picture. Answers AccountStatus JSON.
func (c *Core) AccountRemoveAvatar() (string, error) {
	return statusJSON(c.account().SetAvatar(nil))
}

// AccountAvatar downloads the picture an AccountStatus's avatar_url names.
func (c *Core) AccountAvatar(avatarURL string) ([]byte, error) {
	return c.account().Avatar(avatarURL)
}

// AccountSignOut signs this device out: it leaves the account's device list (unless it is the last
// device on it, which would lock the account), its sign-in is revoked and the chain forgotten.
func (c *Core) AccountSignOut() error { return c.account().SignOut() }

func marshal(v any) (string, error) {
	b, err := json.Marshal(v)
	return string(b), err
}
