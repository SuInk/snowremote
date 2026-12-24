//go:build !ios && !js && !windows && !darwin && !linux

package ptymgr

func (u *unixPTY) Foreground() foreground { return foreground{} }
