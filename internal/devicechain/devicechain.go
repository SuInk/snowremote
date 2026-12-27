// Package devicechain is the signed list of an account's devices.
//
// An account's devices are not whatever the account service says they are: they are what a chain of
// signed records says. The first record (genesis) names the first device and, on legacy accounts, the recovery
// key; every later record adds a device, removes one or replaces the recovery key, and is signed by a
// device already on the chain or by the recovery key. The one exception: a device that signs in adds
// itself, signed with its own key. Each record carries the hash of the one before it, so the chain can't
// be reordered or forked without the signatures breaking.
//
// Every signature is a hybrid: Ed25519 and ML-DSA-65 over the same bytes, and a record counts only when
// both verify, so the chain stays sound as long as either scheme does.
//
// A device verifies the chain itself, pins its genesis and remembers the furthest record it has seen, so
// nobody can roll a removal back. But since a device adds itself, being on the chain only says that
// someone signed in to the account, or that the service made it up: whoever controls something for it
// (a computer) must have its person allow a device that added itself (auth/account_chain.go).
package devicechain

import (
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/mldsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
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

const (
	recordDomain = "anyremote-devicechain-v1"
	mldsaSeedTag = "anyremote-device-mldsa65-v1"
)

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

// Signer holds a device's (or the recovery key's) two private keys.
type Signer struct {
	ID string // the device ID, or SignerRecovery
	ed ed25519.PrivateKey
	ml *mldsa.PrivateKey
}

// DeviceSigner makes a device's signer from its Ed25519 identity key. Its ML-DSA-65 key is derived from
// the same seed, so a device keeps no second secret.
func DeviceSigner(edPriv ed25519.PrivateKey) (*Signer, error) {
	if len(edPriv) != ed25519.PrivateKeySize {
		return nil, errors.New("devicechain: bad Ed25519 private key")
	}
	ml, err := deriveMLDSA(edPriv.Seed(), mldsaSeedTag)
	if err != nil {
		return nil, err
	}
	id, _ := DeviceIDForKey(base64.StdEncoding.EncodeToString(edPriv.Public().(ed25519.PublicKey)))
	return &Signer{ID: id, ed: edPriv, ml: ml}, nil
}

func deriveMLDSA(secret []byte, tag string) (*mldsa.PrivateKey, error) {
	seed, err := hkdf.Key(sha256.New, secret, nil, tag, mldsa.PrivateKeySize)
	if err != nil {
		return nil, err
	}
	return mldsa.NewPrivateKey(mldsaParams, seed)
}

// Keys are the signer's public keys.
func (s *Signer) Keys() Keys {
	return Keys{
		Ed25519: base64.StdEncoding.EncodeToString(s.ed.Public().(ed25519.PublicKey)),
		MLDSA:   base64.StdEncoding.EncodeToString(s.ml.PublicKey().Bytes()),
	}
}

// SignMessage signs msg under a domain (a short label saying what the signature is for).
func (s *Signer) SignMessage(domain string, msg []byte) (Sig, error) {
	m := append([]byte(domain+"\n"), msg...)
	ml, err := s.ml.Sign(nil, m, &mldsa.Options{Context: domain})
	if err != nil {
		return Sig{}, err
	}
	return Sig{
		Ed25519: base64.StdEncoding.EncodeToString(ed25519.Sign(s.ed, m)),
		MLDSA:   base64.StdEncoding.EncodeToString(ml),
	}, nil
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

// Sign fills in r.Signer and r.Sig.
func (s *Signer) Sign(r *Record) error {
	r.Signer = s.ID
	sig, err := s.SignMessage(recordDomain, r.signedBytes())
	if err != nil {
		return err
	}
	r.Sig = sig
	return nil
}

func verifyRecordSig(k Keys, r Record) error {
	return VerifyMessage(k, recordDomain, r.signedBytes(), r.Sig)
}

// Device is a device on the chain.
type Device struct {
	ID       string `json:"device_id"`
	Name     string `json:"device_name"`
	Platform string `json:"platform"`
	Keys     Keys   `json:"keys"`
	AddedSeq uint64 `json:"added_seq"`
}

// State is where a verified chain leaves an account.
type State struct {
	AccountID string
	Seq       uint64 // the last record's
	Recovery  Keys
	Active    map[string]Device // keyed by device ID
	hashes    []string          // hashes[i] is record i+1's
}

// Head is the last record's hash ("" for an empty chain).
func (st *State) Head() string {
	if len(st.hashes) == 0 {
		return ""
	}
	return st.hashes[len(st.hashes)-1]
}

// Genesis is the first record's hash: what pins an account.
func (st *State) Genesis() string {
	if len(st.hashes) == 0 {
		return ""
	}
	return st.hashes[0]
}

// HashAt is record seq's hash, or "" when the chain is shorter.
func (st *State) HashAt(seq uint64) string {
	if seq == 0 || seq > uint64(len(st.hashes)) {
		return ""
	}
	return st.hashes[seq-1]
}

// ErrRollback means a chain does not reach a record already seen, or disagrees with it.
var ErrRollback = errors.New("devicechain: the chain is behind or forked from one already seen")

// Continues checks the chain against what a device remembers: the genesis it pinned and the furthest
// record it saw (seq and hash). A zero seq checks only the genesis.
func (st *State) Continues(genesis string, seq uint64, hash string) error {
	if genesis != "" && st.Genesis() != genesis {
		return ErrRollback
	}
	if seq > 0 && st.HashAt(seq) != hash {
		return ErrRollback
	}
	return nil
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
	if r.Seq != st.Seq+1 || r.Prev != st.Head() {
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
		st.Active[r.DeviceID] = Device{ID: r.DeviceID, Name: r.DeviceName, Platform: r.Platform, Keys: *r.DeviceKeys, AddedSeq: r.Seq}
	case OpAdd:
		if err := checkDevice(); err != nil {
			return err
		}
		if _, ok := st.Active[r.DeviceID]; ok {
			return fail("device already on the account")
		}
		st.Active[r.DeviceID] = Device{ID: r.DeviceID, Name: r.DeviceName, Platform: r.Platform, Keys: *r.DeviceKeys, AddedSeq: r.Seq}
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
	st.hashes = append(st.hashes, r.Hash())
	return nil
}

// ApprovalCode is the two digits both screens show while one device approves another: the new device's
// key and the request, so the person can tell the request they approve is the device in their hand.
func ApprovalCode(edPubB64, requestID string) string {
	sum := sha256.Sum256([]byte("anyremote-approval-code-v1\n" + edPubB64 + "\n" + requestID))
	n := (uint16(sum[0])<<8 | uint16(sum[1])) % 100
	return fmt.Sprintf("%02d", n)
}

// SignInMessage is what a device signs to prove it holds its keys when it signs in.
func SignInMessage(deviceID string, unix int64) []byte {
	return []byte(deviceID + "\n" + strconv.FormatInt(unix, 10))
}

// SignInDomain is the signing domain for SignInMessage.
const SignInDomain = "anyremote-account-signin-v1"

// UsesRecovery identifies legacy records. Verify can replay these from storage,
// but new submissions and peer-supplied extensions must reject them.
func (r Record) UsesRecovery() bool {
	return r.Signer == SignerRecovery || r.Op == OpRecovery || r.Recovery != nil
}

// NewState is the state of an account with no records yet, to sign its genesis from.
func NewState(accountID string) *State {
	return &State{AccountID: accountID, Active: map[string]Device{}}
}

// Next fills in the bookkeeping of r (account, sequence, previous hash, time) as the record after st,
// and signs it. It does not apply it: the service does, and the next Verify will.
func (st *State) Next(signer *Signer, r Record, unix int64) (Record, error) {
	r.AccountID, r.Seq, r.Prev, r.TS = st.AccountID, st.Seq+1, st.Head(), unix
	if err := signer.Sign(&r); err != nil {
		return Record{}, err
	}
	return r, nil
}

// Clone is an independent copy, to try records on without touching the original.
func (st *State) Clone() *State {
	c := *st
	c.Active = make(map[string]Device, len(st.Active))
	for k, v := range st.Active {
		c.Active[k] = v
	}
	c.hashes = append([]string(nil), st.hashes...)
	return &c
}
