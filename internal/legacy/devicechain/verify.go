// Package devicechain is the read-only verifier from SnowRemote 0.2.23.
// Keep the original record encoding and both signature checks for upgrades.
// Nothing from the client is accepted as a source of membership.
package devicechain

import (
	"crypto/ed25519"
	"crypto/mldsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
)

// Record operations.
const (
	OpGenesis  = "genesis"  // the first device, optionally with a legacy recovery key
	OpAdd      = "add"      // a device joins
	OpRemove   = "remove"   // a device leaves
	OpRecovery = "recovery" // the recovery key is replaced
)

// SignerRecovery is Record.Signer when the recovery key signed it.
const SignerRecovery = "recovery"

const recordDomain = "anyremote-devicechain-v1"

var mldsaParams = mldsa.MLDSA65()

// Keys are a device's (or the recovery key's) two public keys, base64 (std).
type Keys struct {
	Ed25519 string `json:"ed25519"`
	MLDSA   string `json:"mldsa"`
}

// Sig is a hybrid signature: both halves over the same message, base64 (std).
type Sig struct {
	Ed25519 string `json:"ed25519"`
	MLDSA   string `json:"mldsa"`
}

// Record is one link of an account's device chain.
type Record struct {
	Seq        uint64 `json:"seq"`            // 1 for genesis, then one more each record
	Prev       string `json:"prev,omitempty"` // Hash of the record before; empty for genesis
	AccountID  string `json:"account_id"`
	Op         string `json:"op"`
	DeviceID   string `json:"device_id,omitempty"` // the device added or removed (genesis: the first one)
	DeviceName string `json:"device_name,omitempty"`
	Platform   string `json:"platform,omitempty"`    // "ios", "mac", …
	DeviceKeys *Keys  `json:"device_keys,omitempty"` // genesis and add
	Recovery   *Keys  `json:"recovery,omitempty"`    // genesis and recovery
	Signer     string `json:"signer"`                // a device ID on the chain, or SignerRecovery
	TS         int64  `json:"ts"`                    // Unix seconds, as the signer said
	Sig        Sig    `json:"sig"`
}

// signedBytes is what the signer signs (under recordDomain): the record without its signature.
func (r Record) signedBytes() []byte {
	r.Sig = Sig{}
	raw, err := json.Marshal(r)
	if err != nil {
		panic("devicechain: " + err.Error())
	}
	return raw
}

// Hash identifies the record (signature included); the next record carries it as Prev.
func (r Record) Hash() string {
	raw, err := json.Marshal(r)
	if err != nil {
		panic("devicechain: " + err.Error())
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// DeviceIDForKey is the device ID an Ed25519 key carries: the first 8 bytes of its SHA-256, in hex,
// the same fingerprint auth uses for a device's identity.
func DeviceIDForKey(edPubB64 string) (string, error) {
	pub, err := base64.StdEncoding.DecodeString(edPubB64)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return "", errors.New("devicechain: bad Ed25519 key")
	}
	sum := sha256.Sum256(pub)
	return hex.EncodeToString(sum[:8]), nil
}

// VerifyMessage checks a signature SignMessage made; both halves must verify.
func VerifyMessage(k Keys, domain string, msg []byte, sig Sig) error {
	edPub, err := base64.StdEncoding.DecodeString(k.Ed25519)
	if err != nil || len(edPub) != ed25519.PublicKeySize {
		return errors.New("devicechain: bad Ed25519 key")
	}
	mlRaw, err := base64.StdEncoding.DecodeString(k.MLDSA)
	if err != nil {
		return errors.New("devicechain: bad ML-DSA key")
	}
	mlPub, err := mldsa.NewPublicKey(mldsaParams, mlRaw)
	if err != nil {
		return errors.New("devicechain: bad ML-DSA key")
	}
	edSig, err1 := base64.StdEncoding.DecodeString(sig.Ed25519)
	mlSig, err2 := base64.StdEncoding.DecodeString(sig.MLDSA)
	if err1 != nil || err2 != nil {
		return errors.New("devicechain: bad signature encoding")
	}
	m := append([]byte(domain+"\n"), msg...)
	if !ed25519.Verify(ed25519.PublicKey(edPub), m, edSig) {
		return errors.New("devicechain: Ed25519 signature does not verify")
	}
	if err := mldsa.Verify(mlPub, m, mlSig, &mldsa.Options{Context: domain}); err != nil {
		return errors.New("devicechain: ML-DSA signature does not verify")
	}
	return nil
}

func verifyRecordSig(k Keys, r Record) error {
	return VerifyMessage(k, recordDomain, r.signedBytes(), r.Sig)
}

// Device is a device on the chain.
type Device struct {
	ID        string `json:"device_id"`
	Name      string `json:"device_name"`
	Platform  string `json:"platform"`
	Keys      Keys   `json:"keys"`
	AddedSeq  uint64 `json:"added_seq"`
	AddedHash string `json:"-"` // identifies this enrollment, not a later re-add of the same key
}

// State is where a verified chain leaves an account.
type State struct {
	AccountID string
	Seq       uint64 // the last record's
	Recovery  Keys
	Active    map[string]Device // keyed by device ID
	head      string
}

// Verify checks a whole chain for accountID and returns where it leaves the account.
func Verify(accountID string, recs []Record) (*State, error) {
	st := &State{AccountID: accountID, Active: map[string]Device{}}
	for _, r := range recs {
		if err := st.Apply(r); err != nil {
			return nil, err
		}
	}
	if st.Seq == 0 {
		return nil, errors.New("devicechain: empty chain")
	}
	return st, nil
}

// Apply checks one more record against the state and applies it. The state is unchanged on error.
func (st *State) Apply(r Record) error {
	fail := func(format string, a ...any) error {
		return fmt.Errorf("devicechain: record %d: %s", r.Seq, fmt.Sprintf(format, a...))
	}
	if r.AccountID != st.AccountID {
		return fail("belongs to another account")
	}
	if r.Seq != st.Seq+1 || r.Prev != st.head {
		return fail("out of order")
	}
	if r.TS <= 0 {
		return fail("no time")
	}
	if st.Seq == 0 && r.Op != OpGenesis {
		return fail("the chain must start with genesis")
	}

	// The keys the signer must hold.
	var signer Keys
	switch {
	case r.Op == OpGenesis:
		if r.DeviceKeys == nil || r.Signer != r.DeviceID {
			return fail("genesis must be signed by its own device")
		}
		signer = *r.DeviceKeys
	case r.Op == OpAdd && r.Signer == r.DeviceID:
		// A device joining on its own say: whoever signed in to the account may join it (the service
		// lets only a signed-in device send this). Its own keys sign it, so it is still that device.
		if r.DeviceKeys == nil {
			return fail("no device keys")
		}
		signer = *r.DeviceKeys
	case r.Signer == SignerRecovery:
		if st.Recovery == (Keys{}) {
			return fail("recovery is disabled")
		}
		signer = st.Recovery
	default:
		d, ok := st.Active[r.Signer]
		if !ok {
			return fail("signed by %q, not a device on the account", r.Signer)
		}
		signer = d.Keys
	}
	if err := verifyRecordSig(signer, r); err != nil {
		return fail("%v", err)
	}

	checkDevice := func() error {
		if r.DeviceKeys == nil {
			return fail("no device keys")
		}
		id, err := DeviceIDForKey(r.DeviceKeys.Ed25519)
		if err != nil || id != r.DeviceID {
			return fail("device ID is not its key's")
		}
		if _, err := base64.StdEncoding.DecodeString(r.DeviceKeys.MLDSA); err != nil {
			return fail("bad ML-DSA key")
		}
		if len(r.DeviceName) > 64 || len(r.Platform) > 16 {
			return fail("name too long")
		}
		return nil
	}
	checkRecovery := func() error {
		if r.Recovery == nil || r.Recovery.Ed25519 == "" || r.Recovery.MLDSA == "" {
			return fail("no recovery key")
		}
		return nil
	}

	switch r.Op {
	case OpGenesis:
		if r.Seq != 1 {
			return fail("genesis after the start")
		}
		if err := checkDevice(); err != nil {
			return err
		}
		// New accounts omit the optional field. Previously signed records
		// keep their exact JSON representation and hash.
		if r.Recovery != nil {
			if err := checkRecovery(); err != nil {
				return err
			}
			st.Recovery = *r.Recovery
		}
		st.Active[r.DeviceID] = Device{ID: r.DeviceID, Name: r.DeviceName, Platform: r.Platform, Keys: *r.DeviceKeys, AddedSeq: r.Seq, AddedHash: r.Hash()}
	case OpAdd:
		if err := checkDevice(); err != nil {
			return err
		}
		if _, ok := st.Active[r.DeviceID]; ok {
			return fail("device already on the account")
		}
		st.Active[r.DeviceID] = Device{ID: r.DeviceID, Name: r.DeviceName, Platform: r.Platform, Keys: *r.DeviceKeys, AddedSeq: r.Seq, AddedHash: r.Hash()}
	case OpRemove:
		if _, ok := st.Active[r.DeviceID]; !ok {
			return fail("device not on the account")
		}
		delete(st.Active, r.DeviceID)
	case OpRecovery:
		if st.Recovery == (Keys{}) {
			return fail("recovery is disabled")
		}
		if err := checkRecovery(); err != nil {
			return err
		}
		st.Recovery = *r.Recovery
	default:
		return fail("unknown op %q", r.Op)
	}
	st.Seq = r.Seq
	st.head = r.Hash()
	return nil
}
