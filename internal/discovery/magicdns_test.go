package discovery

import (
	"context"
	"slices"
	"testing"
	"time"

	"anyremote/internal/auth"
	"anyremote/internal/protocol"
)

func TestMagicDNSProbe(t *testing.T) {
	store, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	id := store.Identity()
	name := KnownName{HostID: id.DeviceID, Name: "desk.home.ts.net"}
	const old = "100.70.1.2:24946"
	const updated = "100.70.1.9:24946"
	for _, tc := range []struct {
		resolved, valid string
		want            []string
	}{
		{updated, updated, []string{updated}},
		{updated, old, []string{updated, old}},
		{old, old, []string{old}},
		{"", old, []string{old}},
		{updated, "", []string{updated, old}},
	} {
		var tried []string
		resolve := func(context.Context, string, string) string { return tc.resolved }
		probe := func(_ context.Context, ep string, _ time.Duration) (protocol.HostInfo, error) {
			tried = append(tried, ep)
			info := protocol.HostInfo{HostID: id.DeviceID, Hostname: "Desk", PublicKey: "wrong"}
			if ep == tc.valid {
				info.PublicKey = id.PublicKeyBase64()
			}
			return info, nil
		}
		_, reached, err := probeKnown(t.Context(), old, name, resolve, probe)
		if reached != tc.valid || (err == nil) != (tc.valid != "") || !slices.Equal(tried, tc.want) {
			t.Fatalf("%+v: %v %s %v", tc, tried, reached, err)
		}
	}
}
