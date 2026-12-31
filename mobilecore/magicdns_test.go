package mobilecore

import (
	"context"
	"slices"
	"testing"
)

func TestMagicDNSSavedRoutes(t *testing.T) {
	const old = "100.70.1.2:42020"
	const updated = "100.70.1.8:42020"
	const lan = "192.168.1.100:42020"
	const id = "0011223344556677"
	c := new(Core)
	for _, key := range []string{"hostID", "hostId"} {
		c.SetSavedComputers(`[{"` + key + `":"` + id + `","endpoints":"` + lan + `","tailnetEndpoint":"` + old + `","magicDNS":"desk.home.ts.net"}]`)
		route := c.savedRoutes[id]
		resolve := func(_ context.Context, name, ep string) string {
			if name != "desk.home.ts.net" || ep != old {
				t.Fatalf("wrong route %q %q", name, ep)
			}
			return updated
		}
		got, lookup := route.candidates([]string{lan, old}, resolve)
		if !slices.Equal(got, []string{lan, old}) || lookup(t.Context()) != updated {
			t.Fatal(got)
		}
		got, lookup = route.candidates([]string{lan}, func(context.Context, string, string) string { return "" })
		if !slices.Equal(got, []string{lan, old}) || lookup(t.Context()) != "" {
			t.Fatal(got)
		}
	}
	c.SetSavedComputers("[]")
	if len(c.savedRoutes) != 0 {
		t.Fatal("forgotten device retained")
	}
	c.SetSavedComputers(`[{"hostId":"` + id + `","endpoints":"` + old + `"}]`)
	got, lookup := c.savedRoutes[id].candidates([]string{old}, nil)
	if !slices.Equal(got, []string{old}) || lookup != nil {
		t.Fatal("old record changed")
	}
}
