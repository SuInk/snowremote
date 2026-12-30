package devicechain

import (
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"errors"
	"strings"
)

// The recovery code: 120 random bits, written as 24 characters of Crockford's base32 in groups of four
// (ABCD-EFGH-…). It is the account's last way in when no device on it is at hand: both its signing keys
// are derived from it, so whoever types it can sign a record as SignerRecovery. The service only ever
// sees its public keys.

const recoveryBytes = 15

var crockford = base32.NewEncoding("0123456789ABCDEFGHJKMNPQRSTVWXYZ").WithPadding(base32.NoPadding)

// ErrBadRecoveryCode means the text is not a recovery code (wrong length or characters).
var ErrBadRecoveryCode = errors.New("恢复码格式不对")

// NewRecoveryCode makes a fresh recovery code.
func NewRecoveryCode() string {
	raw := make([]byte, recoveryBytes)
	if _, err := rand.Read(raw); err != nil {
		panic("devicechain: " + err.Error())
	}
	s := crockford.EncodeToString(raw)
	var groups []string
	for i := 0; i < len(s); i += 4 {
		groups = append(groups, s[i:i+4])
	}
	return strings.Join(groups, "-")
}

// RecoverySigner makes the signer a recovery code stands for.
func RecoverySigner(code string) (*Signer, error) {
	norm := normalizeRecoveryCode(code)
	raw, err := crockford.DecodeString(norm)
	if err != nil || len(raw) != recoveryBytes {
		return nil, ErrBadRecoveryCode
	}
	edSeed, err := hkdf.Key(sha256.New, raw, nil, "anyremote-recovery-ed25519-v1", ed25519.SeedSize)
	if err != nil {
		return nil, err
	}
	ml, err := deriveMLDSA(raw, "anyremote-recovery-mldsa65-v1")
	if err != nil {
		return nil, err
	}
	return &Signer{ID: SignerRecovery, ed: ed25519.NewKeyFromSeed(edSeed), ml: ml}, nil
}

// normalizeRecoveryCode upper-cases a recovery code, drops separators and reads the look-alikes
// (O as 0, I and L as 1), as Crockford's base32 does.
func normalizeRecoveryCode(code string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(code) {
		switch {
		case r == 'O':
			b.WriteByte('0')
		case r == 'I' || r == 'L':
			b.WriteByte('1')
		case r == ' ' || r == '-' || r == '\t' || r == '\n':
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
