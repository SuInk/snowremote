package platform

import "unsafe"

var pGetSystemPowerStatus = kernel32.NewProc("GetSystemPowerStatus")

// ReadBattery is this computer's battery; false when it has none, or it can't be read.
func ReadBattery() (Battery, bool) {
	var s struct { // SYSTEM_POWER_STATUS
		acLine, flag, percent, saver byte
		lifeTime, fullLifeTime       uint32
	}
	if ok, _, _ := pGetSystemPowerStatus.Call(uintptr(unsafe.Pointer(&s))); ok == 0 {
		return Battery{}, false
	}
	const noBattery = 0x80 // in flag; 255 (unknown) has it too
	if s.flag&noBattery != 0 || s.percent > 100 {
		return Battery{}, false
	}
	return Battery{Percent: int(s.percent), OnBattery: s.acLine == 0}, true
}
