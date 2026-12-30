package wgnet

import (
	"fmt"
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
