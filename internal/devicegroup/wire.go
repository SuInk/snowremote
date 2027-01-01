// Package devicegroup connects clients to a device directory and relay.
package devicegroup

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"

	"anyremote/internal/auth"
	"anyremote/internal/protocol"
)

const maxGroupSize = 64
const Path = "/v1/group/"
const DefaultService = "https://snowremote.com"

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
	ID       string   `json:"device_id"`
	Name     string   `json:"device_name"`
	Platform string   `json:"platform"`
	Key      string   `json:"public_key"`
	Online   bool     `json:"online,omitempty"`
	Host     bool     `json:"host,omitempty"`
	GUI      bool     `json:"has_gui,omitempty"`
	Self     bool     `json:"is_self,omitempty"`
	LANAddrs []string `json:"lan_addrs,omitempty"`
	// Hash of the verified legacy enrollment, assigned only by the database import.
	Legacy string `json:"legacy_enrollment,omitempty"`
}

// CleanLANAddrs retains up to 8 normalized RFC 1918 private IPv4 host:port endpoints.
func CleanLANAddrs(in []string) []string {
	var out []string
	for _, raw := range in {
		host, portStr, err := net.SplitHostPort(strings.TrimSpace(raw))
		if err != nil {
			continue
		}
		port, err := strconv.Atoi(portStr)
		if err != nil || port <= 0 || port > 65535 {
			continue
		}
		ip, err := netip.ParseAddr(host)
		if err != nil {
			continue
		}
		ip = ip.Unmap()
		if !ip.Is4() || !ip.IsPrivate() {
			continue
		}
		norm := net.JoinHostPort(ip.String(), strconv.Itoa(port))
		if !slices.Contains(out, norm) {
			out = append(out, norm)
			if len(out) >= 8 {
				break
			}
		}
	}
	return out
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
func sign(id auth.Identity, d Device, target, nonce, op string) proof {
	d.LANAddrs = nil // keep handshake proof byte-identical across older and newer coordinators
	p := proof{Device: d, Target: target}
	p.Signature = ed25519.Sign(id.PrivateKey, p.message(nonce, op))
	return p
}

type packet struct {
	Op      string
	Value   string   `json:",omitempty"`
	Name    string   `json:",omitempty"`
	Addrs   []string `json:",omitempty"`
	Devices []Device `json:",omitempty"`
}
