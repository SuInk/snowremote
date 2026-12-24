package host

import "testing"

func TestHEVCFullColorIsToldFromTheParameterSet(t *testing.T) {
	sps := func(profile byte) []byte {
		return []byte{0, 0, 0, 1, 32 << 1, 1, 0x0c, 0, 0, 0, 1, 33 << 1, 1, 0x01, profile, 0x60, 0}
	}
	for _, x := range []struct {
		what        string
		data        []byte
		full, known bool
	}{
		{"Main", sps(1), false, true},
		{"4:4:4", sps(4), true, true},
		{"no parameter set", []byte{0, 0, 0, 1, 1 << 1, 1, 0xd0, 0, 0}, false, false},
	} {
		if full, known := hevcFullColor(x.data); full != x.full || known != x.known {
			t.Errorf("%s: %v %v", x.what, full, known)
		}
	}
}
