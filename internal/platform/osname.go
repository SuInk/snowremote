package platform

import (
	"runtime"
	"sync"
)

// SystemName is this computer's system, its version and its kind of chip: "macOS 15.1 (arm64)".
var SystemName = sync.OnceValue(func() string {
	name := systemName()
	if name == "" {
		name = runtime.GOOS
	}
	return name + " (" + runtime.GOARCH + ")"
})
