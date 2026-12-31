package devicegroup

import (
	"context"
	"testing"

	"anyremote/internal/auth"
)

func TestRetiredMatchingMessagesAreIgnored(t *testing.T) {
	store, err := auth.LoadOrCreateStore(t.TempDir(), "")
	if err != nil {
		t.Fatal(err)
	}
	c := New(store, "test")
	c.Changed = func(State, []string) { t.Error("unexpected change from retired command") }
	for _, op := range []string{"code", "request", "waiting", "ok", "expired"} {
		c.receive(context.Background(), packet{Op: op, Value: "123456"})
	}
	if len(c.send) != 0 || len(c.State().Devices) != 0 {
		t.Fatal("retired request sent a response or granted access")
	}
}
