package uiapp

import (
	_ "embed"
	"strings"
)

// default_relay.txt holds the gateway "从任何网络连接" uses when none is set, so the switch on the Mac is
// all it takes. It is empty in the repository; `make build-app RELAY_URL=wss://relay.example.dev` fills it.
//
//go:embed default_relay.txt
var defaultRelayFile string

// DefaultRelayURL is that gateway, or "" when the build has none.
var DefaultRelayURL = strings.TrimSpace(defaultRelayFile)
