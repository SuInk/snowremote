package securechan

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"testing"
)

type side struct {
	pub  ed25519.PublicKey
	priv ed25519.PrivateKey
	b64  string
	id   string
}

func newSide(t *testing.T) side {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	b64 := base64.StdEncoding.EncodeToString(pub)
	id, err := HostIDForKey(b64)
	if err != nil {
		t.Fatal(err)
	}
	return side{pub, priv, b64, id}
}

func handshake(t *testing.T, clientCode, hostCode string) (*Channel, *Channel, Transcript, side) {
	t.Helper()
	cli, host := newSide(t), newSide(t)
	ce, _ := NewEphemeral()
	he, _ := NewEphemeral()
	tr := Transcript{
		ClientDeviceID: cli.id, ClientPublicKey: cli.b64, ClientKex: ce.PublicBase64(),
		Nonce: "bm9uY2Utbm9uY2Utbm9uY2Utbm9uY2U=", HostPublicKey: host.b64, HostKex: he.PublicBase64(),
	}
	hostPQ, ct, err := Encapsulate(ce.PQPublicBase64())
	if err != nil {
		t.Fatal(err)
	}
	tr.ClientPQKex, tr.HostPQCipher = ce.PQPublicBase64(), ct
	clientPQ, err := ce.Decapsulate(ct)
	if err != nil {
		t.Fatal(err)
	}
	cc, err := Derive(ce, he.PublicBase64(), clientPQ, tr, clientCode, false)
	if err != nil {
		t.Fatal(err)
	}
	hc, err := Derive(he, ce.PublicBase64(), hostPQ, tr, hostCode, true)
	if err != nil {
		t.Fatal(err)
	}
	return cc, hc, tr, host
}

func TestRoundTripBothDirections(t *testing.T) {
	cc, hc, _, _ := handshake(t, "", "")
	for i := 0; i < 3; i++ {
		kind, got, err := hc.Open(cc.Seal(KindText, []byte(`{"type":"ping"}`)))
		if err != nil || kind != KindText || string(got) != `{"type":"ping"}` {
			t.Fatalf("client->host %d: kind=%d got=%q err=%v", i, kind, got, err)
		}
		frame := bytes.Repeat([]byte{0xFF, 0xD8}, 4096)
		kind, got, err = cc.Open(hc.Seal(KindBinary, frame))
		if err != nil || kind != KindBinary || !bytes.Equal(got, frame) {
			t.Fatalf("host->client %d: kind=%d err=%v", i, kind, err)
		}
	}
}

func TestCiphertextHidesPlaintext(t *testing.T) {
	cc, _, _, _ := handshake(t, "", "")
	secret := []byte("rm -rf build && claude --resume")
	if bytes.Contains(cc.Seal(KindText, secret), secret) {
		t.Fatal("sealed message contains the plaintext")
	}
}

func TestTamperReplayAndReorderFail(t *testing.T) {
	cc, hc, _, _ := handshake(t, "", "")
	m0 := cc.Seal(KindText, []byte("first"))
	m1 := cc.Seal(KindText, []byte("second"))

	if _, _, err := hc.Open(m1); !errors.Is(err, ErrOpen) {
		t.Fatalf("reordered message opened: %v", err)
	}
	bad := append([]byte(nil), m0...)
	bad[len(bad)-1] ^= 1
	if _, _, err := hc.Open(bad); !errors.Is(err, ErrOpen) {
		t.Fatalf("tampered message opened: %v", err)
	}
	if _, _, err := hc.Open(m0); err != nil {
		t.Fatalf("genuine message failed: %v", err)
	}
	if _, _, err := hc.Open(m0); !errors.Is(err, ErrOpen) {
		t.Fatalf("replayed message opened: %v", err)
	}
}

func TestPairingCodeMismatchBreaksKeys(t *testing.T) {
	cc, hc, _, _ := handshake(t, "7KQXM29F", "WRONGCODE")
	if _, _, err := hc.Open(cc.Seal(KindText, []byte("hello"))); !errors.Is(err, ErrOpen) {
		t.Fatalf("message opened with mismatched pairing codes: %v", err)
	}
	cc, hc, _, _ = handshake(t, "7KQXM29F", "7KQXM29F")
	if _, _, err := hc.Open(cc.Seal(KindText, []byte("hello"))); err != nil {
		t.Fatalf("matching pairing codes failed: %v", err)
	}
}

func TestVerifyHost(t *testing.T) {
	_, _, tr, host := handshake(t, "", "")
	sig := SignTranscript(host.priv, tr)

	if err := VerifyHost(tr, sig, host.id, ""); err != nil {
		t.Fatalf("genuine host rejected: %v", err)
	}
	if err := VerifyHost(tr, sig, host.id, host.id); err != nil {
		t.Fatalf("genuine host rejected with expected ID: %v", err)
	}
	if err := VerifyHost(tr, sig, host.id, "0123456789abcdef"); !errors.Is(err, ErrHostIDMismatch) {
		t.Fatalf("wrong expected host ID accepted: %v", err)
	}
	if err := VerifyHost(tr, sig, "0123456789abcdef", ""); !errors.Is(err, ErrHostIDMismatch) {
		t.Fatalf("host ID that is not the key fingerprint accepted: %v", err)
	}

	// A gateway that swaps the host's ephemeral key cannot re-sign the transcript.
	swapped := tr
	other, _ := NewEphemeral()
	swapped.HostKex = other.PublicBase64()
	if err := VerifyHost(swapped, sig, host.id, ""); !errors.Is(err, ErrBadHostSignature) {
		t.Fatalf("swapped host key exchange accepted: %v", err)
	}

	// A gateway with its own identity signs validly but cannot match the dialled host ID.
	mitm := newSide(t)
	forged := tr
	forged.HostPublicKey = mitm.b64
	if err := VerifyHost(forged, SignTranscript(mitm.priv, forged), mitm.id, host.id); !errors.Is(err, ErrHostIDMismatch) {
		t.Fatalf("impostor host accepted: %v", err)
	}
}

// A host that doesn't speak ML-KEM still gets the classical channel, hashed exactly as before.
func TestClassicalHandshakeStillWorks(t *testing.T) {
	cli, host := newSide(t), newSide(t)
	ce, _ := NewEphemeral()
	he, _ := NewEphemeral()
	tr := Transcript{ClientDeviceID: cli.id, ClientPublicKey: cli.b64, ClientKex: ce.PublicBase64(),
		Nonce: "bm9uY2U=", HostPublicKey: host.b64, HostKex: he.PublicBase64()}
	cc, err := Derive(ce, he.PublicBase64(), nil, tr, "", false)
	if err != nil {
		t.Fatal(err)
	}
	hc, err := Derive(he, ce.PublicBase64(), nil, tr, "", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, got, err := hc.Open(cc.Seal(KindText, []byte("hi"))); err != nil || string(got) != "hi" {
		t.Fatalf("classical channel: %q %v", got, err)
	}
	withPQ := tr
	withPQ.ClientPQKex, withPQ.HostPQCipher = "a", "b"
	if bytes.Equal(tr.Hash(), withPQ.Hash()) {
		t.Fatal("ML-KEM fields must change the transcript hash")
	}
}

// Different ML-KEM secrets on the two sides (a tampered ciphertext) give keys that don't match.
func TestPQSecretMismatchFails(t *testing.T) {
	cli, host := newSide(t), newSide(t)
	ce, _ := NewEphemeral()
	he, _ := NewEphemeral()
	tr := Transcript{ClientDeviceID: cli.id, ClientPublicKey: cli.b64, ClientKex: ce.PublicBase64(),
		Nonce: "bm9uY2U=", HostPublicKey: host.b64, HostKex: he.PublicBase64()}
	hostPQ, ct, _ := Encapsulate(ce.PQPublicBase64())
	tr.ClientPQKex, tr.HostPQCipher = ce.PQPublicBase64(), ct
	other, _ := NewEphemeral()
	_, ct2, _ := Encapsulate(other.PQPublicBase64())
	clientPQ, _ := ce.Decapsulate(ct2) // ML-KEM rejects implicitly: a different secret, no error
	cc, _ := Derive(ce, he.PublicBase64(), clientPQ, tr, "", false)
	hc, _ := Derive(he, ce.PublicBase64(), hostPQ, tr, "", true)
	if _, _, err := hc.Open(cc.Seal(KindText, []byte("x"))); !errors.Is(err, ErrOpen) {
		t.Fatal("mismatched ML-KEM secrets must not open")
	}
	if _, err := Derive(ce, he.PublicBase64(), nil, tr, "", false); err == nil {
		t.Fatal("a PQ transcript without a PQ secret must be refused")
	}
}

func TestDatagramsOpenInAnyOrderButOnce(t *testing.T) {
	cc, hc, _, _ := handshake(t, "", "")
	var sealed [][]byte
	for i := 0; i < 5; i++ {
		sealed = append(sealed, cc.SealDatagram([]byte{byte(i)}))
	}
	for _, i := range []int{3, 0, 4, 1, 2} { // out of order, as an unordered data channel delivers
		got, err := hc.OpenDatagram(sealed[i])
		if err != nil || !bytes.Equal(got, []byte{byte(i)}) {
			t.Fatalf("datagram %d: %v %v", i, got, err)
		}
	}
	if _, err := hc.OpenDatagram(sealed[2]); err == nil {
		t.Fatal("a replayed datagram opened")
	}
	tampered := append([]byte(nil), cc.SealDatagram([]byte("click"))...)
	tampered[len(tampered)-1] ^= 1
	if _, err := hc.OpenDatagram(tampered); err == nil {
		t.Fatal("a tampered datagram opened")
	}
	renumbered := cc.SealDatagram([]byte("click"))
	renumbered[7] ^= 0x40 // the number is authenticated too
	if _, err := hc.OpenDatagram(renumbered); err == nil {
		t.Fatal("a renumbered datagram opened")
	}
	if _, err := cc.OpenDatagram(cc.SealDatagram([]byte("x"))); err == nil {
		t.Fatal("a datagram opened in the direction it was sent")
	}
	// The stream and datagram keys differ: a WebSocket message is no datagram.
	if _, err := hc.OpenDatagram(cc.Seal(KindText, []byte("0123456789abcdefghijklmnop"))); err == nil {
		t.Fatal("a stream message opened as a datagram")
	}
}

func TestDatagramsTooOldAreRefused(t *testing.T) {
	cc, hc, _, _ := handshake(t, "", "")
	old := cc.SealDatagram([]byte("old"))
	for i := 0; i < replayWindowSize+10; i++ {
		_ = cc.SealDatagram(nil)
	}
	if _, err := hc.OpenDatagram(cc.SealDatagram([]byte("new"))); err != nil {
		t.Fatal(err)
	}
	if _, err := hc.OpenDatagram(old); err == nil {
		t.Fatal("a datagram older than the window opened")
	}
}

func TestReplayWindowSlides(t *testing.T) {
	var w replayWindow
	for _, s := range []uint64{0, 1, 5000, 4999, 9000} {
		if !w.fresh(s) {
			t.Fatalf("%d not fresh", s)
		}
		w.mark(s)
	}
	for _, s := range []uint64{5000, 4999, 9000, 1} {
		if w.fresh(s) {
			t.Fatalf("%d fresh again", s)
		}
	}
	if !w.fresh(8000) || !w.fresh(9001) {
		t.Fatal("unseen numbers in the window refused")
	}
}
