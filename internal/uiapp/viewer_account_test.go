package uiapp

import (
	"anyremote/internal/accountsession"
	"anyremote/internal/auth"
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
)

func TestViewerLeavesRefreshToMainWindow(t *testing.T) {
	dir := t.TempDir()
	store, err := auth.LoadOrCreateStore(dir, "example")
	if err != nil {
		t.Fatal(err)
	}
	saved := accountsession.Saved{AccountID: "sample", DeviceID: store.Identity().DeviceID, ServiceURL: "https://example.invalid", RefreshToken: "once"}
	raw, _ := json.Marshal(saved)
	vault := newSessionVault(dir)
	vault.Save(string(raw))
	main := &App{authStore: store, configDir: dir}
	main.setupAccount()
	if !main.signedIn() {
		t.Fatal("main session missing")
	}
	var wg sync.WaitGroup
	for _, beside := range []bool{false, true} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v := &App{viewer: true, beside: beside, authStore: store, configDir: dir}
			v.setupAccount()
			v.refreshAccount()
			if v.initialRelayAccount() != "sample" || v.signedIn() || v.acctLoading {
				t.Error("viewer must only restore the relay account")
			}
			if _, err := v.relayAccessToken(context.Background()); !errors.Is(err, accountsession.ErrNotSignedIn) {
				t.Error("viewer has a refreshable session")
			}
		}()
	}
	wg.Wait()
	if vault.Load() != string(raw) {
		t.Fatal("viewer modified credentials")
	}
	saved.DeviceID = "other"
	raw, _ = json.Marshal(saved)
	vault.Save(string(raw))
	if (&App{viewer: true, authStore: store, configDir: dir}).initialRelayAccount() != "" {
		t.Fatal("foreign device session")
	}
}
