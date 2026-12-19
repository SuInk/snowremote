package mobilecore

import (
	"net"
	"testing"
)

func TestParseInterfaces(t *testing.T) {
	got := parseInterfaces("wlan0 30 1500 true true false false true | 192.168.1.23/24 fe80::1%wlan0/64 2001:db8::5/64\n" +
		"lo 1 65536 true false true false false | 127.0.0.1/8\n" +
		"broken line\n")
	if len(got) != 2 {
		t.Fatalf("got %d interfaces, want 2", len(got))
	}
	w := got[0]
	if w.Name != "wlan0" || w.Index != 30 || w.MTU != 1500 {
		t.Fatalf("wlan0 = %+v", w.Interface)
	}
	if w.Flags&net.FlagUp == 0 || w.Flags&net.FlagMulticast == 0 || w.Flags&net.FlagLoopback != 0 {
		t.Fatalf("wlan0 flags = %v", w.Flags)
	}
	addrs, _ := w.Addrs()
	// fe80::1%wlan0 doesn't parse as a prefix with a zone and is skipped.
	if len(addrs) != 2 || addrs[0].String() != "192.168.1.23/24" || addrs[1].String() != "2001:db8::5/64" {
		t.Fatalf("wlan0 addrs = %v", addrs)
	}
	if !got[1].IsLoopback() {
		t.Fatal("lo not loopback")
	}
}
