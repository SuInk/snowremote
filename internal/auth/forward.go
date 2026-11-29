package auth

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"time"
)

// Requests a device makes of a computer outside a connection — asking which other computers it
// reaches, or to be passed on to one of them — carry the device's signature, so a computer only
// does this for devices it already trusts (paired, or on its account).

const (
	HeaderDeviceID  = "X-AnyRemote-Device"
	HeaderPublicKey = "X-AnyRemote-Key"
	HeaderTime      = "X-AnyRemote-Time"
	HeaderSignature = "X-AnyRemote-Sig"
)

func forwardMessage(purpose string, unix int64) []byte {
	return []byte("anyremote-forward\n" + purpose + "\n" + strconv.FormatInt(unix, 10))
}

// SignRequest signs a request for purpose (such as "peers" or "forward:<host ID>").
func (id Identity) SignRequest(h http.Header, purpose string) {
	now := time.Now().Unix()
	h.Set(HeaderDeviceID, id.DeviceID)
	h.Set(HeaderPublicKey, id.PublicKeyBase64())
	h.Set(HeaderTime, strconv.FormatInt(now, 10))
	h.Set(HeaderSignature, base64.StdEncoding.EncodeToString(ed25519.Sign(id.PrivateKey, forwardMessage(purpose, now))))
}

// ErrNotTrusted: the request is signed, but by a device this computer doesn't trust.
var ErrNotTrusted = errors.New("device not trusted")

// VerifyRequest checks a signed request for purpose: a fresh signature by a device this computer
// trusts. It returns the device's ID.
func (s *Store) VerifyRequest(h http.Header, purpose string) (string, error) {
	deviceID, pubB64 := h.Get(HeaderDeviceID), h.Get(HeaderPublicKey)
	pub, err := base64.StdEncoding.DecodeString(pubB64)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return "", errors.New("invalid public key")
	}
	sum := sha256.Sum256(pub)
	if deviceID != hex.EncodeToString(sum[:8]) {
		return "", errors.New("device id does not match its key")
	}
	unix, err := strconv.ParseInt(h.Get(HeaderTime), 10, 64)
	if err != nil {
		return "", errors.New("missing time")
	}
	if d := time.Since(time.Unix(unix, 0)); d > 2*time.Minute || d < -2*time.Minute {
		return "", errors.New("request too old or from the future")
	}
	sig, err := base64.StdEncoding.DecodeString(h.Get(HeaderSignature))
	if err != nil || !ed25519.Verify(pub, forwardMessage(purpose, unix), sig) {
		return "", errors.New("bad signature")
	}
	if !s.IsTrusted(deviceID, pubB64) {
		return "", ErrNotTrusted
	}
	return deviceID, nil
}
