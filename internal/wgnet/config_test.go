package wgnet

import (
	"fmt"
	"strings"
	"testing"
)

const sampleFormat = `[Interface]
PrivateKey = %s
Address = 10.9.0.1/24
ListenPort = 51820

# miku
[Peer]
PublicKey = %s
AllowedIPs = 10.9.0.2/32
Endpoint = 127.0.0.1:51821
PersistentKeepalive = 25

[Peer]
# Name = phone
PublicKey = %s
AllowedIPs = 10.9.0.3/32, fd00::3/128
`

func TestParse(t *testing.T) {
	private, want := NewKey()
	_, peer1 := NewKey()
	_, peer2 := NewKey()
	c, err := Parse(fmt.Sprintf(sampleFormat, private, peer1, peer2))
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Peers) != 2 || c.Peers[0].Name != "miku" || c.Peers[1].Name != "phone" {
		t.Fatalf("peers %+v", c.Peers)
	}
	if c.ListenPort != 51820 || c.Addresses[0].String() != "10.9.0.1/24" || len(c.Peers[1].AllowedIPs) != 2 {
		t.Fatalf("config %+v", c)
	}
	if KeyString(publicKey(c.PrivateKey)) != want {
		t.Fatalf("public key %s", KeyString(publicKey(c.PrivateKey)))
	}
	if _, err := Parse("[Interface]\nAddress = 10.0.0.1\n"); err == nil {
		t.Fatal("no private key accepted")
	}
}

func TestUAPIEndpointAddressFamily(t *testing.T) {
	// wireguard-go picks its UDP socket using netip.Addr.Is6, which is
	// also true for an IPv4-mapped IPv6 address.
	for _, tc := range []struct{ endpoint, want string }{
		{"192.0.2.1:51820", "192.0.2.1:51820"},
		{"[::ffff:192.0.2.1]:51820", "192.0.2.1:51820"},
		{"[2001:db8::1]:51820", "[2001:db8::1]:51820"},
		{"[fe80::1%en1]:51820", "[fe80::1%en1]:51820"},
	} {
		t.Run(tc.endpoint, func(t *testing.T) {
			cfg := &Config{Peers: []PeerConfig{{Endpoint: tc.endpoint}}}
			uapi, err := uapiConfig(cfg)
			if err != nil {
				t.Fatal(err)
			}
			_, after, ok := strings.Cut(uapi, "\nendpoint=")
			got, _, _ := strings.Cut(after, "\n")
			if !ok || got != tc.want {
				t.Fatalf("endpoint = %q, want %q", got, tc.want)
			}
		})
	}
}
