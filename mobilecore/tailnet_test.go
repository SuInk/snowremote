package mobilecore

import (
	"encoding/json"
	"testing"

	"anyremote/internal/tailnet"
)

func TestTailnetEventNodeName(t *testing.T) {
	c := &Core{tailnets: &tailnet.Accounts{}}
	st := tailnet.Status{State: tailnet.StateRunning, Name: "snowremote-phone-a3f821", DNSName: "phone-2.example.ts.net"}
	b, err := json.Marshal(c.tailnetEvent(st))
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(b, &fields); err != nil {
		t.Fatal(err)
	}
	if fields["nodeName"] != "phone-2" || fields["name"] != st.Name || fields["dnsName"] != st.DNSName {
		t.Fatalf("unexpected mobile node fields: %s", b)
	}
}
