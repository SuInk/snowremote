//go:build ios || android || !(darwin || linux || windows)

package platform

// ReadBattery is for computers, which keep awake (保持唤醒).
func ReadBattery() (Battery, bool) { return Battery{}, false }
