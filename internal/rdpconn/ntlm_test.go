package rdpconn

import (
	"bytes"
	"encoding/hex"
	"testing"
)

func unhex(s string) []byte {
	b, err := hex.DecodeString(s)
	if err != nil {
		panic(err)
	}
	return b
}

// The NTLMv2 example in [MS-NLMP] 4.2.4.
func TestNTLMv2Vectors(t *testing.T) {
	key := ntowfv2("Password", "User", "Domain")
	if !bytes.Equal(key, unhex("0c868a403bfd7a93a3001ef22ef02e3f")) {
		t.Fatalf("NTOWFv2 %x", key)
	}
	var ti []byte
	ti = appendAV(ti, 2, utf16le("Domain"))
	ti = appendAV(ti, 1, utf16le("Server"))
	ti = appendAV(ti, avEOL, nil)
	var sc, cc [8]byte
	copy(sc[:], unhex("0123456789abcdef"))
	copy(cc[:], bytes.Repeat([]byte{0xaa}, 8))
	resp, base := ntlmv2Response(key, sc, cc, make([]byte, 8), ti)
	if !bytes.Equal(resp[:16], unhex("68cd0ab851e51c96aabc927bebef6a1c")) {
		t.Errorf("NTProofStr %x", resp[:16])
	}
	if !bytes.Equal(base, unhex("8de40ccadbc14a82f15cb0ad0de95ca3")) {
		t.Errorf("session base key %x", base)
	}
}

// Sealing "Plaintext" with the example's exported session key, [MS-NLMP] 4.2.4.4.
func TestNTLMSealVector(t *testing.T) {
	n := &ntlmClient{exported: bytes.Repeat([]byte{0x55}, 16)}
	n.setupKeys(true)
	out := n.seal(utf16le("Plaintext"))
	if !bytes.Equal(out[16:], unhex("54e50165bf1936dc996020c1811b0f06fb5f")) {
		t.Errorf("sealed %x", out[16:])
	}
	if !bytes.Equal(out[:16], unhex("010000007fb38ec5c55d497600000000")) {
		t.Errorf("signature %x", out[:16])
	}
	// The other side opens it.
	s := &ntlmClient{exported: n.exported}
	s.setupKeys(false)
	got, err := s.unseal(out)
	if err != nil || !bytes.Equal(got, utf16le("Plaintext")) {
		t.Fatalf("unseal %q %v", got, err)
	}
	if _, err := s.unseal(out); err == nil {
		t.Error("a replay unsealed")
	}
}

func TestTSRequestRoundTrip(t *testing.T) {
	in := tsRequest{version: 6, negoToken: bytes.Repeat([]byte{1}, 300), pubKeyAuth: []byte{2, 3}, nonce: bytes.Repeat([]byte{9}, 32)}
	out, err := parseTSRequest(in.marshal())
	if err != nil {
		t.Fatal(err)
	}
	if out.version != 6 || !bytes.Equal(out.negoToken, in.negoToken) || !bytes.Equal(out.pubKeyAuth, in.pubKeyAuth) || !bytes.Equal(out.nonce, in.nonce) {
		t.Fatalf("got %+v", out)
	}
	if r, _ := parseTSRequest(der(0x30, ctx(0, derInt(6)), ctx(4, derInt(-1073741715)))); r.errorCode != 0xC000006D {
		t.Errorf("error code %x", r.errorCode)
	}
}

func TestPlanarRLE(t *testing.T) {
	// 5×2, one plane: row 0 raw 10, 20 then a run of three; row 1 delta +2 then a run of four.
	plane := []byte{0x23, 10, 20, 0x14, 4}
	p, used, err := planarRLEPlane(plane, 5, 2)
	if err != nil || used != len(plane) {
		t.Fatal(err, used)
	}
	if !bytes.Equal(p, []byte{10, 20, 20, 20, 20, 12, 22, 22, 22, 22}) {
		t.Fatalf("plane %v", p)
	}
	// Long runs (control low nibble 1 or 2) and a negative delta (odd byte: -(b>>1)-1).
	p, _, err = planarRLEPlane([]byte{0x10, 7, 0x11, 0x10, 3, 0x11}, 18, 2)
	if err != nil {
		t.Fatal(err)
	}
	if p[0] != 7 || p[17] != 7 || p[18] != 5 || p[35] != 5 {
		t.Fatalf("plane %v", p)
	}
	// A whole bitmap, no alpha: R, G, B planes; the bottom row comes first.
	bmp := []byte{planarRLE | planarNoAlpha,
		0x10, 0xff, 0x10, 0x00, // R: row 0 (bottom) 255, row 1 0 delta
		0x10, 0x00, 0x10, 0x00,
		0x10, 0x00, 0x10, 0x00}
	px, err := planarDecode(bmp, 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	// Top-down BGRA: both rows red (delta 0 keeps 255).
	if !bytes.Equal(px, []byte{0, 0, 255, 255, 0, 0, 255, 255}) {
		t.Fatalf("pixels %v", px)
	}
}
