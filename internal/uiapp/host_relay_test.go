package uiapp

import "testing"

// The built-in gateway takes only devices signed in to the account: until then this Mac does not
// register there. A gateway of one's own (or the built-in one with a token) is used as set.
func TestHostRelayWaitsForTheSignInOnTheBuiltInGateway(t *testing.T) {
	if DefaultRelayURL == "" {
		t.Skip("no built-in gateway in this build")
	}
	a := &App{configDir: t.TempDir()}
	a.settings.RelayURL = DefaultRelayURL
	if got := a.hostRelayURL(); got != "" {
		t.Fatalf("signed out, built-in gateway: %q", got)
	}
	a.settings.RelayURL = ""
	if got := a.hostRelayURL(); got != "" {
		t.Fatalf("signed out, no gateway set: %q", got)
	}
	a.settings.RelayURL = "wss://relay.example.dev"
	if got := a.hostRelayURL(); got != "wss://relay.example.dev" {
		t.Fatalf("own gateway: %q", got)
	}
	a.settings.RelayURL, a.settings.RelayToken = DefaultRelayURL, "admin"
	if got := a.hostRelayURL(); got != DefaultRelayURL {
		t.Fatalf("built-in gateway with its token: %q", got)
	}
	a.settings.RelayToken, a.settings.HostRelayOff = "", true
	a.settings.RelayURL = "wss://relay.example.dev"
	if got := a.hostRelayURL(); got != "" {
		t.Fatalf("switched off: %q", got)
	}
}
