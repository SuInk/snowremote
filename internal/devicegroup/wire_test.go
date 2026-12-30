package devicegroup

import "testing"

func TestGroupEndpointPorts(t *testing.T) {
	const id = "0123456789abcdef"
	if ep := Endpoint(id); ep != id+".group.invalid:24946" || Target(ep) != id {
		t.Fatalf("unexpected group endpoint %q", ep)
	}
	if Target(id+".group.invalid:7890") != id {
		t.Fatal("saved group endpoint no longer recognized")
	}
	if Target(id+".group.invalid:1234") != "" {
		t.Fatal("unexpected port accepted as group endpoint")
	}
}
