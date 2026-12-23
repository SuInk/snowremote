package tailnet

import (
	"reflect"
	"time"
	"unsafe"

	"github.com/tailscale/wireguard-go/device"
	"go4.org/mem"
	"tailscale.com/types/key"
	"tailscale.com/wgengine"
)

// A WireGuard session lasts 3 minutes. Back from a longer time in the background, the node starts a
// new handshake at once, before the app can say that its sockets are gone (Resume): it is lost, and
// WireGuard tries again only after 5 seconds. Where the clock stood still while the phone slept it
// is worse, as the node still takes the session for good and the computer no longer does.

// sessionEnd is the age from which a session isn't trusted: a little under WireGuard's 180 seconds,
// so that it doesn't end in the middle of a dial.
const sessionEnd = 165 * time.Second

// restartHandshakes forgets the sessions that are over, and the handshakes under way for them, so
// that the next packet to such a peer starts a new one at once. It returns how many there were.
func restartHandshakes(eng wgengine.Engine, now time.Time) int {
	dev := wgDevice(eng)
	if dev == nil {
		return 0
	}
	var keys []device.NoisePublicKey
	dev.RemoveMatchingPeers(func(k device.NoisePublicKey) bool { // removes none: there is no other list
		keys = append(keys, k)
		return false
	})
	restarted := 0
	for _, k := range keys {
		st, ok := eng.PeerByKey(key.NodePublicFromRaw32(mem.B(k[:])))
		if !ok || !sessionOver(st.LastHandshake(), now) {
			continue
		}
		if p, ok := dev.LookupActivePeer(k); ok {
			p.ExpireCurrentKeypairs()
			restarted++
		}
	}
	return restarted
}

// sessionOver goes by the clock on the wall: the other one may stand still while the phone sleeps.
func sessionOver(handshake, now time.Time) bool {
	return handshake.IsZero() || now.Round(0).Sub(handshake.Round(0)) >= sessionEnd
}

// wgDevice is the engine's WireGuard device. The engine has no call that starts a handshake anew
// within those 5 seconds, so this reaches into it; nil when a new version of Tailscale looks
// different (TestWGDevice), and resuming is as slow as it was.
func wgDevice(eng wgengine.Engine) *device.Device {
	v := reflect.ValueOf(eng)
	if v.Kind() != reflect.Pointer || v.IsNil() || v.Elem().Kind() != reflect.Struct {
		return nil
	}
	f := v.Elem().FieldByName("wgdev")
	if !f.IsValid() || f.Type() != reflect.TypeFor[*device.Device]() {
		return nil
	}
	return *(**device.Device)(unsafe.Pointer(f.UnsafeAddr()))
}
