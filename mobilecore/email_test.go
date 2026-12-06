package mobilecore

import (
	"testing"

	"anyremote/internal/account"
)

func TestAccountErrorKind(t *testing.T) {
	for msg, want := range map[string]string{
		account.ErrEmailUnverified.Msg:    "unverified",
		account.ErrEmailTaken.Msg:         "taken",
		account.ErrEmailOtherProvider.Msg: "other_provider",
		account.ErrWrongEmailPassword.Msg: "wrong_password",
		account.ErrPasswordLocked.Msg:     "locked",
		"网络断了":                            "",
	} {
		if got := AccountErrorKind(msg); got != want {
			t.Errorf("%q: %q, want %q", msg, got, want)
		}
	}
}
