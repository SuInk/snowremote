package mobilecore

import (
	"errors"

	"anyremote/internal/account"
	"anyremote/internal/accountsession"
)

// ---- Signing up with an email ----
//
// When AccountProvidersJSON has "email": true:
//
//  1. AccountEmailRegister(email, password) mails a verification link and answers
//     {"status":"verification-sent","email":…}: tell the person to open it, then sign in. No device is
//     signed in yet. AccountEmailResend mails it again.
//  2. AccountEmailSignIn(email, password) answers AccountStatus JSON like AccountSignIn once the link
//     was opened. AccountErrorKind tells its errors apart: "unverified" (offer AccountEmailResend),
//     "taken" (already signed up: sign in), "other_provider" (signed in with Apple/Google/GitHub/
//     Discord before), "wrong_password", "locked".
//  3. AccountEmailForgot mails a link to a page where a new password is chosen.
//
// The verification and new-password pages end on anyremote://auth/email: open the email sign-in then.

// AccountEmailRegister makes an account with an email and password and mails its verification link.
func (c *Core) AccountEmailRegister(serviceURL, email, password string) (string, error) {
	res, err := accountsession.EmailRegister(serviceURL, email, password)
	if err != nil {
		return "", err
	}
	return marshal(res)
}

// AccountEmailResend mails the verification link again.
func (c *Core) AccountEmailResend(serviceURL, email string) (string, error) {
	res, err := accountsession.EmailResend(serviceURL, email)
	if err != nil {
		return "", err
	}
	return marshal(res)
}

// AccountEmailSignIn signs this device in with a verified email and its password.
func (c *Core) AccountEmailSignIn(serviceURL, email, password string) (string, error) {
	return statusJSON(c.account().EmailSignIn(serviceURL, email, password))
}

// AccountEmailForgot mails a link to choose a new password.
func (c *Core) AccountEmailForgot(serviceURL, email string) error {
	return accountsession.EmailForgot(serviceURL, email)
}

// AccountErrorKind names an account error by its message (gomobile keeps only the message): see above;
// "" for any other.
func AccountErrorKind(message string) string {
	return accountErrorKind(errors.New(message))
}

func accountErrorKind(err error) string {
	for _, k := range []struct {
		err  error
		kind string
	}{
		{account.ErrEmailUnverified, "unverified"},
		{account.ErrEmailTaken, "taken"},
		{account.ErrEmailOtherProvider, "other_provider"},
		{account.ErrWrongEmailPassword, "wrong_password"},
		{account.ErrPasswordLocked, "locked"},
	} {
		if e, ok := k.err.(*account.Error); ok && e.Msg == err.Error() {
			return k.kind
		}
	}
	return ""
}
