// Package securechan encrypts every message between a client and a host end to end, so a relay gateway
// in the middle forwards only ciphertext it can neither read nor alter.
//
// Handshake (inside the existing hello / challenge / auth exchange):
//
//  1. The client sends an ephemeral X25519 public key with its hello.
//  2. The host answers with its own ephemeral X25519 key, its Ed25519 identity key, and an Ed25519
//     signature over the transcript hash. The client checks that signature, and that the host ID is the
//     fingerprint of that identity key (and, for a relay endpoint /r/<ID>, the ID it dialled).
//  3. Both sides derive one AES-256-GCM key per direction with HKDF-SHA256 from the X25519 secret,
//     salted with the transcript hash. While pairing, the one-time pairing code is mixed in too, so a
//     man in the middle that does not know the code ends up with keys that do not match either side.
//  4. From then on every WebSocket message, the client's auth (its signature over the same transcript
//     hash, and the pairing code) included, travels as one sealed binary message.
//
// Post-quantum: the client also sends an ML-KEM-768 encapsulation key with its hello, and a host that
// speaks it answers with a ciphertext encapsulated to that key. Both are part of the transcript, so the
// host's signature covers them, and the ML-KEM shared secret is mixed into the key derivation next to
// the X25519 one (a hybrid, as TLS's X25519MLKEM768): the channel holds as long as either one does,
// and traffic recorded today can't be opened later by a quantum computer. Either side that has once
// seen the other use ML-KEM refuses a handshake without it from then on (see auth.Store.PQPinned), so
// stripping it off is noticed.
//
// Messages carry no explicit nonce: WebSocket delivery is ordered and reliable, so both sides count
// messages per direction and use the count as the GCM nonce. A dropped, replayed or reordered message
// fails to open and the connection closes.
package securechan

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/hkdf"
	"crypto/mlkem"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
)

const (
	label = "anyremote-e2e-v1"

	// Message kinds inside a sealed message; they match gorilla/websocket's TextMessage and BinaryMessage.
	KindText   = 1
	KindBinary = 2
)

var (
	ErrBadHostSignature = errors.New("host identity signature is invalid")
	ErrHostIDMismatch   = errors.New("host identity does not match the expected host ID")
	ErrCodeCommit       = errors.New("the computer changed its part of the approval code: someone may be in between")
	ErrOpen             = errors.New("secure channel: message failed authentication")
)

// Ephemeral is one side's per-connection X25519 key, and the client's ML-KEM-768 decapsulation key.
type Ephemeral struct {
	priv *ecdh.PrivateKey
	pq   *mlkem.DecapsulationKey768
}

func NewEphemeral() (*Ephemeral, error) {
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	pq, err := mlkem.GenerateKey768()
	if err != nil {
		return nil, err
	}
	return &Ephemeral{priv: priv, pq: pq}, nil
}

// PQPublicBase64 is the client's ML-KEM-768 encapsulation key, for its hello.
func (e *Ephemeral) PQPublicBase64() string {
	return base64.StdEncoding.EncodeToString(e.pq.EncapsulationKey().Bytes())
}

// Encapsulate is the host's side of ML-KEM: a shared secret and the ciphertext that carries it to
// the client that sent encapsulationKeyB64.
func Encapsulate(encapsulationKeyB64 string) (secret []byte, ciphertextB64 string, err error) {
	raw, err := base64.StdEncoding.DecodeString(encapsulationKeyB64)
	if err != nil {
		return nil, "", errors.New("invalid ml-kem key")
	}
	ek, err := mlkem.NewEncapsulationKey768(raw)
	if err != nil {
		return nil, "", errors.New("invalid ml-kem key")
	}
	secret, ct := ek.Encapsulate()
	return secret, base64.StdEncoding.EncodeToString(ct), nil
}

// Decapsulate is the client's side: the shared secret in the host's ciphertext.
func (e *Ephemeral) Decapsulate(ciphertextB64 string) ([]byte, error) {
	ct, err := base64.StdEncoding.DecodeString(ciphertextB64)
	if err != nil {
		return nil, errors.New("invalid ml-kem ciphertext")
	}
	return e.pq.Decapsulate(ct)
}

func (e *Ephemeral) PublicBase64() string {
	return base64.StdEncoding.EncodeToString(e.priv.PublicKey().Bytes())
}

// Transcript holds everything both sides must agree on; its hash is signed by both identities and
// salts the key derivation, so a gateway that swaps any one of these values breaks the handshake.
type Transcript struct {
	ClientDeviceID  string
	ClientPublicKey string // base64 Ed25519
	ClientKex       string // base64 X25519
	Nonce           string // base64 host challenge
	HostPublicKey   string // base64 Ed25519
	HostKex         string // base64 X25519
	// The ML-KEM-768 exchange, when both sides speak it; empty in a classical handshake, which then
	// hashes exactly as before.
	ClientPQKex  string // base64 encapsulation key
	HostPQCipher string // base64 ciphertext
}

// PQ reports whether the handshake used ML-KEM.
func (t Transcript) PQ() bool { return t.ClientPQKex != "" && t.HostPQCipher != "" }

func (t Transcript) Hash() []byte {
	h := sha256.New()
	h.Write([]byte(label))
	fields := []string{t.ClientDeviceID, t.ClientPublicKey, t.ClientKex, t.Nonce, t.HostPublicKey, t.HostKex}
	if t.ClientPQKex != "" || t.HostPQCipher != "" {
		fields = append(fields, "mlkem768", t.ClientPQKex, t.HostPQCipher)
	}
	for _, f := range fields {
		var n [4]byte
		binary.BigEndian.PutUint32(n[:], uint32(len(f)))
		h.Write(n[:])
		h.Write([]byte(f))
	}
	return h.Sum(nil)
}

// HashBase64 is the transcript hash in the form auth.Identity.SignNonce and
// auth.Store.VerifyAndAuthenticate take as their challenge.
func (t Transcript) HashBase64() string {
	return base64.StdEncoding.EncodeToString(t.Hash())
}

// SignTranscript signs the transcript hash with a host's Ed25519 identity key.
func SignTranscript(priv ed25519.PrivateKey, t Transcript) string {
	return base64.StdEncoding.EncodeToString(ed25519.Sign(priv, t.Hash()))
}

// HostIDForKey is the host ID a given Ed25519 key must carry: the first 8 bytes of its SHA-256, in hex,
// the same fingerprint auth.LoadOrCreateStore uses for a device ID.
func HostIDForKey(pubB64 string) (string, error) {
	pub, err := base64.StdEncoding.DecodeString(pubB64)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return "", errors.New("invalid host ed25519 public key")
	}
	sum := sha256.Sum256(pub)
	return hex.EncodeToString(sum[:8]), nil
}

// The code a device and a computer both show while the person at the computer allows the device
// (HelloChallenge.Approval) must be the same on both screens only when nobody is in between. It is short,
// so it must not be computable before both ends are fixed: someone in between, who picks the keys and
// nonces of two handshakes, could otherwise try values offline until the two codes match. So each side
// adds a random value of its own, and the computer commits to its value first:
//
//	challenge:  the computer sends CodeCommit(transcript, its value)
//	auth:       the device sends its value (sealed)
//	hello_code: the computer sends its value (sealed); the device checks it against the commitment
//
// Towards the device, someone in between is bound by the commitment before learning the device's value;
// towards the computer, it has given its value before learning the computer's. What is left is guessing:
// one chance in a million for each question a person is asked.

// CodeNonceSize is how long each side's value is.
const CodeNonceSize = 32

// NewCodeNonce is one side's value, base64.
func NewCodeNonce() (string, error) {
	b := make([]byte, CodeNonceSize)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(b), nil
}

func codeNonce(b64 string) ([]byte, error) {
	b, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(b) != CodeNonceSize {
		return nil, errors.New("invalid approval code value")
	}
	return b, nil
}

// CodeCommit binds the computer to its value for this transcript.
func CodeCommit(t Transcript, hostNonceB64 string) (string, error) {
	n, err := codeNonce(hostNonceB64)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	h.Write([]byte(label + " approval commit\x00"))
	h.Write(t.Hash())
	h.Write(n)
	return base64.StdEncoding.EncodeToString(h.Sum(nil)), nil
}

// CheckCodeCommit is the device's check of the value the computer revealed.
func CheckCodeCommit(t Transcript, commit, hostNonceB64 string) error {
	want, err := CodeCommit(t, hostNonceB64)
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare([]byte(want), []byte(commit)) != 1 {
		return ErrCodeCommit
	}
	return nil
}

// ApprovalCode is the six digits both screens show.
func ApprovalCode(t Transcript, clientNonceB64, hostNonceB64 string) (string, error) {
	c, err := codeNonce(clientNonceB64)
	if err != nil {
		return "", err
	}
	n, err := codeNonce(hostNonceB64)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	h.Write([]byte(label + " approval code\x00"))
	h.Write(t.Hash())
	h.Write(c)
	h.Write(n)
	return fmt.Sprintf("%06d", binary.BigEndian.Uint64(h.Sum(nil))%1_000_000), nil
}

// IsHostID reports whether id has the form HostIDForKey gives.
func IsHostID(id string) bool {
	b, err := hex.DecodeString(id)
	return err == nil && len(b) == 8
}

// VerifyHost checks the host's transcript signature, that hostID is the fingerprint of the host's key,
// and, when expectedHostID is set, that it is the host the client meant to reach.
func VerifyHost(t Transcript, sigB64, hostID, expectedHostID string) error {
	pub, err := base64.StdEncoding.DecodeString(t.HostPublicKey)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return ErrBadHostSignature
	}
	sig, err := base64.StdEncoding.DecodeString(sigB64)
	if err != nil || len(sig) != ed25519.SignatureSize || !ed25519.Verify(ed25519.PublicKey(pub), t.Hash(), sig) {
		return ErrBadHostSignature
	}
	derived, err := HostIDForKey(t.HostPublicKey)
	if err != nil || derived != hostID {
		return ErrHostIDMismatch
	}
	if expectedHostID != "" && expectedHostID != derived {
		return fmt.Errorf("%w: dialled %s, got %s", ErrHostIDMismatch, expectedHostID, derived)
	}
	return nil
}

// Channel seals outgoing and opens incoming messages for one connection. Seal and Open may be called
// from different goroutines, but each must be called by one goroutine at a time, in wire order.
type Channel struct {
	sendMu  sync.Mutex
	send    cipher.AEAD
	sendSeq uint64
	recv    cipher.AEAD
	recvSeq uint64

	// Datagrams: WebRTC data channel messages, which may arrive out of order, get lost, or come
	// over a TURN relay someone else runs. They have keys of their own and carry their number.
	dgSend   cipher.AEAD
	dgSendMu sync.Mutex
	dgSeq    uint64
	dgRecv   cipher.AEAD
	dgMu     sync.Mutex
	dgReplay replayWindow
}

// Derive builds the channel from this side's ephemeral key and the peer's public one, and the ML-KEM
// shared secret when the handshake has one (nil otherwise). pairingCode is the normalized one-time
// code while pairing, empty otherwise; both sides must pass the same values.
func Derive(own *Ephemeral, peerKexB64 string, pqSecret []byte, t Transcript, pairingCode string, isHost bool) (*Channel, error) {
	if t.PQ() != (len(pqSecret) > 0) {
		return nil, errors.New("ml-kem secret and transcript disagree")
	}
	peerRaw, err := base64.StdEncoding.DecodeString(peerKexB64)
	if err != nil {
		return nil, errors.New("invalid peer x25519 key")
	}
	peer, err := ecdh.X25519().NewPublicKey(peerRaw)
	if err != nil {
		return nil, errors.New("invalid peer x25519 key")
	}
	secret, err := own.priv.ECDH(peer)
	if err != nil {
		return nil, err
	}
	ikm := append(append(secret, pqSecret...), []byte(pairingCode)...)
	salt := t.Hash()
	c2s, err := hkdf.Key(sha256.New, ikm, salt, label+" client->host", 32)
	if err != nil {
		return nil, err
	}
	s2c, err := hkdf.Key(sha256.New, ikm, salt, label+" host->client", 32)
	if err != nil {
		return nil, err
	}
	dc2s, err := hkdf.Key(sha256.New, ikm, salt, label+" datagram client->host", 32)
	if err != nil {
		return nil, err
	}
	ds2c, err := hkdf.Key(sha256.New, ikm, salt, label+" datagram host->client", 32)
	if err != nil {
		return nil, err
	}
	sendKey, recvKey := c2s, s2c
	dgSendKey, dgRecvKey := dc2s, ds2c
	if isHost {
		sendKey, recvKey = s2c, c2s
		dgSendKey, dgRecvKey = ds2c, dc2s
	}
	ch := &Channel{}
	for _, k := range []struct {
		dst *cipher.AEAD
		key []byte
	}{{&ch.send, sendKey}, {&ch.recv, recvKey}, {&ch.dgSend, dgSendKey}, {&ch.dgRecv, dgRecvKey}} {
		if *k.dst, err = newGCM(k.key); err != nil {
			return nil, err
		}
	}
	return ch, nil
}

// DatagramOverhead is how many bytes SealDatagram adds.
const DatagramOverhead = 8 + 16

// SealDatagram encrypts one data channel message under the same handshake as the WebSocket (so it
// is as post-quantum as the handshake was; DTLS under it is not). The message carries its number,
// which is never reused: it keeps counting across WebRTC reconnects within the connection.
func (c *Channel) SealDatagram(data []byte) []byte {
	c.dgSendMu.Lock()
	seq := c.dgSeq
	c.dgSeq++
	c.dgSendMu.Unlock()
	out := make([]byte, 8, DatagramOverhead+len(data))
	binary.BigEndian.PutUint64(out, seq)
	return c.dgSend.Seal(out, seqNonce(seq), data, out[:8])
}

// OpenDatagram decrypts a message from SealDatagram. Messages may come in any order; one seen
// before, or one too far behind the newest to tell, fails (a replayed click is not clicked twice).
func (c *Channel) OpenDatagram(sealed []byte) ([]byte, error) {
	if len(sealed) < DatagramOverhead {
		return nil, ErrOpen
	}
	seq := binary.BigEndian.Uint64(sealed[:8])
	c.dgMu.Lock()
	defer c.dgMu.Unlock()
	if !c.dgReplay.fresh(seq) {
		return nil, ErrOpen
	}
	plain, err := c.dgRecv.Open(nil, seqNonce(seq), sealed[8:], sealed[:8])
	if err != nil {
		return nil, ErrOpen
	}
	c.dgReplay.mark(seq)
	return plain, nil
}

// replayWindow remembers which of the last replayWindowSize message numbers arrived.
const replayWindowSize = 4096

type replayWindow struct {
	top  uint64 // highest number seen, plus one (0: none yet)
	bits [replayWindowSize / 64]uint64
}

func (w *replayWindow) fresh(seq uint64) bool {
	if seq+1 > w.top {
		return true
	}
	if w.top-1-seq >= replayWindowSize {
		return false // too old to tell
	}
	return w.bits[(seq/64)%uint64(len(w.bits))]&(1<<(seq%64)) == 0
}

func (w *replayWindow) mark(seq uint64) {
	if seq+1 > w.top {
		// Forget the numbers that fall out of the window as it moves up.
		for s := w.top; s < seq+1 && s < w.top+replayWindowSize; s++ {
			w.bits[(s/64)%uint64(len(w.bits))] &^= 1 << (s % 64)
		}
		if seq+1-w.top >= replayWindowSize {
			w.bits = [replayWindowSize / 64]uint64{}
		}
		w.top = seq + 1
	}
	w.bits[(seq/64)%uint64(len(w.bits))] |= 1 << (seq % 64)
}

func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func seqNonce(seq uint64) []byte {
	n := make([]byte, 12)
	binary.BigEndian.PutUint64(n[4:], seq)
	return n
}

// Seal encrypts one message of the given kind; the result goes out as one binary WebSocket message.
// Callers that write from several goroutines must seal and write under the same lock, so the wire
// order matches the sequence numbers.
func (c *Channel) Seal(kind int, data []byte) []byte {
	c.sendMu.Lock()
	defer c.sendMu.Unlock()
	plain := make([]byte, 1+len(data))
	plain[0] = byte(kind)
	copy(plain[1:], data)
	out := c.send.Seal(nil, seqNonce(c.sendSeq), plain, nil)
	c.sendSeq++
	return out
}

// Open decrypts the next incoming message and returns its kind and payload.
func (c *Channel) Open(sealed []byte) (int, []byte, error) {
	plain, err := c.recv.Open(nil, seqNonce(c.recvSeq), sealed, nil)
	if err != nil || len(plain) == 0 {
		return 0, nil, ErrOpen
	}
	c.recvSeq++
	kind := int(plain[0])
	if kind != KindText && kind != KindBinary {
		return 0, nil, ErrOpen
	}
	return kind, plain[1:], nil
}
