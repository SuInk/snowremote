// Package devicegroup coordinates device discovery and relays opaque WebSocket
// frames. Group membership never grants remote-control privileges.
package devicegroup

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/protocol"
)

const Path = "/v1/group/"
const DefaultService = "https://anyremote.0oq.net"
const lifetime = 5 * time.Minute

// Group addresses are routing labels. Keep recognizing labels saved before the port change.
var suffix = ".group.invalid:" + strconv.Itoa(protocol.DefaultPort)

func Service() string {
	if s := os.Getenv("ANYREMOTE_GROUP_URL"); s != "" {
		return strings.TrimRight(s, "/")
	}
	return DefaultService
}

func Endpoint(id string) string { return id + suffix }
func Target(ep string) string {
	id, ok := strings.CutSuffix(ep, suffix)
	if !ok {
		id, ok = strings.CutSuffix(ep, ".group.invalid:7890")
	}
	if ok && len(id) == 16 {
		return id
	}
	return ""
}

type Device struct {
	ID       string `json:"device_id"`
	Name     string `json:"device_name"`
	Platform string `json:"platform"`
	Key      string `json:"public_key"`
	Online   bool   `json:"online,omitempty"`
	Host     bool   `json:"host,omitempty"`
	GUI      bool   `json:"has_gui,omitempty"`
	Self     bool   `json:"is_self,omitempty"`
	// Hash of the verified legacy enrollment, assigned only by the database import.
	Legacy string `json:"legacy_enrollment,omitempty"`
}

func (d Device) valid() bool {
	key, err := base64.StdEncoding.DecodeString(d.Key)
	sum := sha256.Sum256(key)
	return err == nil && len(key) == ed25519.PublicKeySize && d.ID == fmt.Sprintf("%x", sum[:8]) && len(d.Name) <= 256 && len(d.Platform) <= 32
}

type proof struct {
	Device    Device
	Target    string
	Signature []byte
}

func (p proof) message(nonce, op string) []byte {
	b, _ := json.Marshal([]any{"anyremote/devicegroup/v1", op, nonce, p.Device, p.Target})
	return b
}
func (p proof) verify(nonce, op string) bool {
	pub, _ := base64.StdEncoding.DecodeString(p.Device.Key)
	return p.Device.valid() && ed25519.Verify(pub, p.message(nonce, op), p.Signature)
}
func sign(id auth.Identity, d Device, target, nonce, op string) proof {
	p := proof{Device: d, Target: target}
	p.Signature = ed25519.Sign(id.PrivateKey, p.message(nonce, op))
	return p
}
func token() string {
	var b [24]byte
	rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}

type packet struct {
	Op      string
	Value   string   `json:",omitempty"`
	Name    string   `json:",omitempty"`
	Devices []Device `json:",omitempty"`
}
