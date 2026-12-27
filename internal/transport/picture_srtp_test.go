package transport

import (
	"bytes"
	"crypto/rand"
	"testing"
)

func TestPictureSRTP(t *testing.T) {
	params := make([]byte, 2*pictureParamsSize)
	_, _ = rand.Read(params)
	sender, err := newPictureSRTP(params, true)
	if err != nil {
		t.Fatal(err)
	}
	receiver, err := newPictureSRTP(params, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := newPictureSRTP(nil, false); err == nil {
		t.Fatal("missing key accepted")
	}
	sender.seq = 65534
	payload := bytes.Repeat([]byte("private screen"), 40)
	var packets [][]byte
	for i := 0; i < 4; i++ {
		p, err := sender.protect(payload)
		if err != nil || bytes.Contains(p, payload) {
			t.Fatalf("protect: %v", err)
		}
		packets = append(packets, p)
	}
	for _, i := range []int{0, 2, 1, 3} {
		pkt := packets[i]
		bad := bytes.Clone(pkt)
		bad[len(bad)-1] ^= 1
		if _, err := receiver.unprotect(bad); err == nil {
			t.Fatal("modified packet accepted")
		}
		if _, err := sender.unprotect(pkt); err == nil {
			t.Fatal("wrong direction accepted")
		}
		got, err := receiver.unprotect(pkt)
		if err != nil || !bytes.Equal(got, payload) {
			t.Fatalf("reordered packet %d: %v", i, err)
		}
		if _, err = receiver.unprotect(pkt); err == nil {
			t.Fatal("duplicate accepted")
		}
	}
	keepalive, err := receiver.protect(nil)
	if err != nil {
		t.Fatal(err)
	}
	if msg, err := sender.unprotect(keepalive); err != nil || len(msg) != 0 {
		t.Fatalf("keepalive: %v", err)
	}
}
