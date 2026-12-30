// Package securechan runs mutual TLS 1.3 between devices over a WebSocket
// byte stream. Even when a gateway terminates WSS, the inner TLS endpoints
// are the two devices. TLS authenticates keys, the host authorizes users.
package securechan

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"anyremote/internal/auth"
)

const (
	maxMessage = 64 << 20
	// Cap allocations before the device has been authorized.
	maxHandshake = 2 << 20

	// Wire TLS exporter labels: keep invariant across brand renames, and accept both
	// SnowRemote and AnyRemote approval labels so hosts remain interoperable.
	approvalCommitLabel    = "EXPORTER-" + "Snow" + "Remote-Approval-Commit"
	approvalCodeLabel      = "EXPORTER-" + "Snow" + "Remote-Approval-Code"
	altApprovalCommitLabel = "EXPORTER-" + "Any" + "Remote-Approval-Commit"
	altApprovalCodeLabel   = "EXPORTER-" + "Any" + "Remote-Approval-Code"
)

var (
	ErrHostIDMismatch = errors.New("host identity does not match the expected host ID")
	ErrCodeCommit     = errors.New("the computer changed its part of the approval code: someone may be in between")
	ErrOpen           = errors.New("invalid message inside TLS")
	ErrLegacy         = errors.New("对端不支持新版端到端加密，请更新两端的 SnowRemote")
)

type Channel struct {
	conn              *tls.Conn
	PeerID, PeerKey   string
	approvalAlt       bool
	pictureMu         sync.Mutex
	pictureGeneration uint64
	writeMu           sync.Mutex
}

type stream struct {
	net.Conn
	ws      *websocket.Conn
	reader  io.Reader
	timeout time.Duration
	first   bool
}

func (s *stream) Read(p []byte) (int, error) {
	for {
		if s.reader == nil {
			kind, r, err := s.ws.NextReader()
			if err != nil {
				return 0, err
			}
			if kind != websocket.BinaryMessage {
				if s.first {
					return 0, ErrLegacy
				}
				return 0, ErrOpen
			}
			s.first = false
			s.reader = r
		}
		n, err := s.reader.Read(p)
		if err != io.EOF {
			return n, err
		}
		s.reader = nil
		if n > 0 {
			return n, nil
		}
	}
}

func (s *stream) Write(p []byte) (int, error) {
	_ = s.ws.SetWriteDeadline(time.Now().Add(s.timeout))
	if err := s.ws.WriteMessage(websocket.BinaryMessage, p); err != nil {
		return 0, err
	}
	return len(p), nil
}

func Client(ws *websocket.Conn, store *auth.Store, expected string, timeout time.Duration) (*Channel, error) {
	return handshake(ws, store.Identity(), timeout, func(id, key string) bool {
		return (expected == "" || expected == id) && store.HostKeyMatches(id, key)
	})
}

func Server(ws *websocket.Conn, id auth.Identity, timeout time.Duration) (*Channel, error) {
	return handshake(ws, id, timeout, nil)
}

func handshake(ws *websocket.Conn, id auth.Identity, timeout time.Duration, checkHost func(string, string) bool) (*Channel, error) {
	// Use the existing device signing key so upgrading does not invalidate pins.
	now := time.Now()
	cert := &x509.Certificate{NotBefore: now.Add(-24 * time.Hour), NotAfter: now.Add(24 * time.Hour), KeyUsage: x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, id.PublicKey, id.PrivateKey)
	if err != nil {
		return nil, err
	}
	ch := new(Channel)
	cfg := &tls.Config{
		Certificates:           []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: id.PrivateKey}},
		MinVersion:             tls.VersionTLS13,
		CurvePreferences:       []tls.CurveID{tls.X25519MLKEM768},
		SessionTicketsDisabled: true,
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) != 1 || cs.CurveID != tls.X25519MLKEM768 {
				return ErrHostIDMismatch
			}
			leaf := cs.PeerCertificates[0]
			pub, ok := leaf.PublicKey.(ed25519.PublicKey)
			if !ok || now.Before(leaf.NotBefore) || now.After(leaf.NotAfter) || leaf.KeyUsage&x509.KeyUsageDigitalSignature == 0 || leaf.SignatureAlgorithm != x509.PureEd25519 || leaf.CheckSignature(leaf.SignatureAlgorithm, leaf.RawTBSCertificate, leaf.Signature) != nil {
				return ErrHostIDMismatch
			}
			ch.PeerKey = base64.StdEncoding.EncodeToString(pub)
			ch.PeerID, _ = HostIDForKey(ch.PeerKey)
			if checkHost != nil && !checkHost(ch.PeerID, ch.PeerKey) {
				return ErrHostIDMismatch
			}
			return nil
		},
	}
	ws.SetReadLimit(maxHandshake)
	s := &stream{Conn: ws.UnderlyingConn(), ws: ws, timeout: timeout, first: true}
	if checkHost != nil {
		// Self-signed device identities have no DNS name or public CA. VerifyConnection
		// checks the device key against the selected ID, account chain and local pins.
		cfg.InsecureSkipVerify = true
		ch.conn = tls.Client(s, cfg)
	} else {
		cfg.ClientAuth = tls.RequireAnyClientCert
		ch.conn = tls.Server(s, cfg)
	}
	if err = ch.conn.Handshake(); err != nil {
		if checkHost != nil && s.first && (errors.Is(err, io.EOF) || websocket.IsUnexpectedCloseError(err)) {
			return nil, fmt.Errorf("%w (%v)", ErrLegacy, err)
		}
		return nil, err
	}
	return ch, nil
}

// TLS provides an ordered stream. Preserve the application's message boundaries
// inside it, independently of TLS record and WebSocket fragmentation.
func (c *Channel) WriteMessage(kind int, data []byte) error {
	if (kind != websocket.TextMessage && kind != websocket.BinaryMessage) || len(data) > maxMessage {
		return ErrOpen
	}
	var header [5]byte
	header[0] = byte(kind)
	binary.BigEndian.PutUint32(header[1:], uint32(len(data)))
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if len(data) <= 16*1024-5 {
		_, err := c.conn.Write(append(header[:], data...))
		return err
	}
	if _, err := c.conn.Write(header[:]); err != nil {
		return err
	}
	_, err := c.conn.Write(data)
	return err
}

func (c *Channel) ReadMessage() (int, []byte, error) { return c.read(maxMessage) }

func (c *Channel) ReadHandshake() ([]byte, error) { return c.readText(maxHandshake) }

func (c *Channel) readText(limit uint32) ([]byte, error) {
	kind, data, err := c.read(limit)
	if err == nil && kind != websocket.TextMessage {
		return nil, ErrOpen
	}
	return data, err
}

func (c *Channel) read(limit uint32) (int, []byte, error) {
	var header [5]byte
	if _, err := io.ReadFull(c.conn, header[:]); err != nil {
		return 0, nil, err
	}
	kind, n := int(header[0]), binary.BigEndian.Uint32(header[1:])
	if (kind != websocket.TextMessage && kind != websocket.BinaryMessage) || n > limit {
		return 0, nil, ErrOpen
	}
	data := make([]byte, n)
	_, err := io.ReadFull(c.conn, data)
	return kind, data, err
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
//	challenge:  the computer sends CodeCommit(its value)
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

func (ch *Channel) codeCommitWith(label, hostNonceB64 string) (string, error) {
	n, err := codeNonce(hostNonceB64)
	if err != nil {
		return "", err
	}
	state := ch.conn.ConnectionState()
	commit, err := state.ExportKeyingMaterial(label, n, 32)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(commit), nil
}

// CodeCommit binds the computer to its value for this TLS session.
func (ch *Channel) CodeCommit(hostNonceB64 string) (string, error) {
	return ch.codeCommitWith(approvalCommitLabel, hostNonceB64)
}

// CheckCodeCommit is the device's check of the value the computer revealed.
func (ch *Channel) CheckCodeCommit(commit, hostNonceB64 string) error {
	want, err := ch.codeCommitWith(approvalCommitLabel, hostNonceB64)
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare([]byte(want), []byte(commit)) == 1 {
		ch.approvalAlt = false
		return nil
	}
	alt, err := ch.codeCommitWith(altApprovalCommitLabel, hostNonceB64)
	if err != nil {
		return err
	}
	if subtle.ConstantTimeCompare([]byte(alt), []byte(commit)) == 1 {
		ch.approvalAlt = true
		return nil
	}
	return ErrCodeCommit
}

// ApprovalCode is the six digits both screens show.
func (ch *Channel) ApprovalCode(clientNonceB64, hostNonceB64 string) (string, error) {
	c, err := codeNonce(clientNonceB64)
	if err != nil {
		return "", err
	}
	n, err := codeNonce(hostNonceB64)
	if err != nil {
		return "", err
	}
	label := approvalCodeLabel
	if ch.approvalAlt {
		label = altApprovalCodeLabel
	}
	state := ch.conn.ConnectionState()
	// Fixed-size client and host values, in wire order.
	code, err := state.ExportKeyingMaterial(label, append(c, n...), 8)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", binary.BigEndian.Uint64(code)%1_000_000), nil
}

// IsHostID reports whether id has the form HostIDForKey gives.
func IsHostID(id string) bool {
	b, err := hex.DecodeString(id)
	return err == nil && len(b) == 8
}
