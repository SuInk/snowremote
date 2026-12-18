package mobilecore

import (
	"encoding/json"
	"testing"
)

func TestUnlockPasswordsList(t *testing.T) {
	c, err := NewCore(t.TempDir(), "iPhone", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := c.UnlockPasswordsJSON(); got != "[]" {
		t.Fatalf("empty: %s", got)
	}
	if err := c.store.SaveUnlockKey("h1", "Studio", "k", false); err != nil {
		t.Fatal(err)
	}
	c.SetAutoUnlockFor("h1", true)
	var list []SavedUnlock
	_ = json.Unmarshal([]byte(c.UnlockPasswordsJSON()), &list)
	if len(list) != 1 || list[0].HostID != "h1" || list[0].Hostname != "Studio" || !list[0].AutoUnlock {
		t.Fatalf("list: %+v", list)
	}
	c.ForgetUnlockFor("h1")
	if got := c.UnlockPasswordsJSON(); got != "[]" {
		t.Fatalf("after forget: %s", got)
	}
}
