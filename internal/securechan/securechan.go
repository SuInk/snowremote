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
	"crypto/rand"
	"crypto/sha256"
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
	ErrOpen             = errors.New("secure channel: message failed authentication")
)

// Ephemeral is one side's per-connection X25519 key.
type Ephemeral struct {
	priv *ecdh.PrivateKey
}

func NewEphemeral() (*Ephemeral, error) {
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	return &Ephemeral{priv: priv}, nil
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
}

func (t Transcript) Hash() []byte {
	h := sha256.New()
	h.Write([]byte(label))
	for _, f := range []string{t.ClientDeviceID, t.ClientPublicKey, t.ClientKex, t.Nonce, t.HostPublicKey, t.HostKex} {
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
}

// Derive builds the channel from this side's ephemeral key and the peer's public one. pairingCode is
// the normalized one-time code while pairing, empty otherwise; both sides must pass the same value.
func Derive(own *Ephemeral, peerKexB64 string, t Transcript, pairingCode string, isHost bool) (*Channel, error) {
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
	ikm := append(secret, []byte(pairingCode)...)
	salt := t.Hash()
	c2s, err := hkdf.Key(sha256.New, ikm, salt, label+" client->host", 32)
	if err != nil {
		return nil, err
	}
	s2c, err := hkdf.Key(sha256.New, ikm, salt, label+" host->client", 32)
	if err != nil {
		return nil, err
	}
	sendKey, recvKey := c2s, s2c
	if isHost {
		sendKey, recvKey = s2c, c2s
	}
	send, err := newGCM(sendKey)
	if err != nil {
		return nil, err
	}
	recv, err := newGCM(recvKey)
	if err != nil {
		return nil, err
	}
	return &Channel{send: send, recv: recv}, nil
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
