//go:build linux && !android

package platform

// ReadBattery is this computer's battery; false when it has none, or it can't be read.
func ReadBattery() (Battery, bool) { return readSysBattery("/sys/class/power_supply") }
