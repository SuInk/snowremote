// Package wgnet is a WireGuard network inside the process: the computer and the phone join the
// user's own WireGuard network from a wg-quick configuration, without the WireGuard app or a VPN
// permission, as internal/tailnet does for Tailscale. Peers listed in the configuration are the
// user's own devices: a computer lets them in without a pairing code.
package wgnet

import (
	"bufio"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"

	"golang.org/x/crypto/curve25519"
)

// Config is a wg-quick configuration: [Interface] and its [Peer]s.
type Config struct {
	PrivateKey [32]byte
	Addresses  []netip.Prefix
	ListenPort int
	MTU        int
	Peers      []PeerConfig
}

// PeerConfig is one [Peer].
type PeerConfig struct {
	// Name is the comment above the [Peer] line, or a "# Name = …" line in it, when there is one.
	Name         string
	PublicKey    [32]byte
	PresharedKey [32]byte
	HasPSK       bool
	Endpoint     string // host:port, may be empty
	AllowedIPs   []netip.Prefix
	Keepalive    int
}

// Parse reads a wg-quick configuration. wg-quick's own settings (DNS, Table, PostUp…) are
// ignored: there is no system interface to apply them to.
func Parse(text string) (*Config, error) {
	c := &Config{MTU: 1420}
	var peer *PeerConfig
	section := ""
	comment := ""
	sc := bufio.NewScanner(strings.NewReader(text))
	line := 0
	for sc.Scan() {
		line++
		raw := strings.TrimSpace(sc.Text())
		if raw == "" {
			continue
		}
		if strings.HasPrefix(raw, "#") || strings.HasPrefix(raw, ";") {
			comment = strings.TrimSpace(strings.TrimLeft(raw, "#;"))
			if peer != nil && peer.Name == "" {
				if k, v, ok := strings.Cut(comment, "="); ok && strings.EqualFold(strings.TrimSpace(k), "name") {
					peer.Name = strings.TrimSpace(v)
				}
			}
			continue
		}
		if i := strings.IndexAny(raw, "#"); i >= 0 {
			raw = strings.TrimSpace(raw[:i])
		}
		if strings.HasPrefix(raw, "[") && strings.HasSuffix(raw, "]") {
			section = strings.ToLower(strings.Trim(raw, "[] "))
			switch section {
			case "interface":
			case "peer":
				c.Peers = append(c.Peers, PeerConfig{})
				peer = &c.Peers[len(c.Peers)-1]
				if comment != "" && !strings.Contains(comment, "=") {
					peer.Name = comment
				}
			default:
				return nil, fmt.Errorf("第 %d 行：未知配置段 [%s]", line, section)
			}
			comment = ""
			continue
		}
		k, v, ok := strings.Cut(raw, "=")
		if !ok {
			return nil, fmt.Errorf("第 %d 行：格式应为「键 = 值」", line)
		}
		k, v = strings.ToLower(strings.TrimSpace(k)), strings.TrimSpace(v)
		var err error
		switch section {
		case "interface":
			switch k {
			case "privatekey":
				c.PrivateKey, err = parseKey(v)
			case "address":
				for _, a := range splitList(v) {
					p, e := parsePrefix(a)
					if e != nil {
						err = e
						break
					}
					c.Addresses = append(c.Addresses, p)
				}
			case "listenport":
				c.ListenPort, err = strconv.Atoi(v)
			case "mtu":
				c.MTU, err = strconv.Atoi(v)
			}
		case "peer":
			switch k {
			case "publickey":
				peer.PublicKey, err = parseKey(v)
			case "presharedkey":
				peer.PresharedKey, err = parseKey(v)
				peer.HasPSK = err == nil
			case "endpoint":
				peer.Endpoint = v
			case "allowedips":
				for _, a := range splitList(v) {
					p, e := netip.ParsePrefix(a)
					if e != nil {
						err = e
						break
					}
					peer.AllowedIPs = append(peer.AllowedIPs, p.Masked())
				}
			case "persistentkeepalive":
				if v != "off" {
					peer.Keepalive, err = strconv.Atoi(v)
				}
			}
		default:
			return nil, fmt.Errorf("第 %d 行：在 [Interface] 或 [Peer] 之外", line)
		}
		if err != nil {
			return nil, fmt.Errorf("第 %d 行 %s：%v", line, k, err)
		}
	}
	if c.PrivateKey == ([32]byte{}) {
		return nil, errors.New("缺少 [Interface] 的 PrivateKey")
	}
	if len(c.Addresses) == 0 {
		return nil, errors.New("缺少 [Interface] 的 Address")
	}
	if len(c.Peers) == 0 {
		return nil, errors.New("缺少 [Peer] 配置段")
	}
	for i, p := range c.Peers {
		if p.PublicKey == ([32]byte{}) {
			return nil, fmt.Errorf("第 %d 个 [Peer] 缺少 PublicKey", i+1)
		}
	}
	return c, nil
}

func parseKey(s string) ([32]byte, error) {
	var k [32]byte
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(b) != 32 {
		return k, errors.New("密钥格式无效（须为 44 位 Base64 字符串）")
	}
	copy(k[:], b)
	return k, nil
}

// An interface address may be written without its prefix length.
func parsePrefix(s string) (netip.Prefix, error) {
	if strings.Contains(s, "/") {
		return netip.ParsePrefix(s)
	}
	a, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Prefix{}, err
	}
	return netip.PrefixFrom(a, a.BitLen()), nil
}

func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func hexKey(k [32]byte) string { return hex.EncodeToString(k[:]) }

// KeyString is a key as wg-quick writes it.
func KeyString(k [32]byte) string { return base64.StdEncoding.EncodeToString(k[:]) }

// label is how a peer is named to people: its name, else the start of its key.
func (p PeerConfig) label() string {
	if p.Name != "" {
		return p.Name
	}
	return KeyString(p.PublicKey)[:8]
}

// publicKey is the public key of a private one.
func publicKey(priv [32]byte) [32]byte {
	var pub [32]byte
	curve25519.ScalarBaseMult(&pub, &priv)
	return pub
}

// NewKey is a fresh private key and its public key, as wg-quick writes them.
func NewKey() (private, public string) {
	var k [32]byte
	if _, err := rand.Read(k[:]); err != nil {
		panic(err)
	}
	k[0] &= 248
	k[31] = (k[31] & 127) | 64
	return KeyString(k), KeyString(publicKey(k))
}
