package platform

import (
	"testing"
	"unsafe"
)

func TestLoginInputAllowed(t *testing.T) {
	const size = int(unsafe.Sizeof(mouseINPUT{}))
	if int(unsafe.Sizeof(keybdINPUT{})) != size {
		t.Fatal("mismatched INPUT layout")
	}
	keys := make([]byte, 2*size)
	keys[size] = 1
	if !loginInputAllowed(keys) {
		t.Fatal("rejected mouse or keyboard")
	}
	keys[size] = 2
	for _, bad := range [][]byte{nil, keys, keys[:size-1], make([]byte, size*65)} {
		if loginInputAllowed(bad) {
			t.Fatal("accepted invalid login input")
		}
	}
}
