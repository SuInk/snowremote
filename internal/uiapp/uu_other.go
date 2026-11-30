//go:build !darwin || ios

package uiapp

// UU Remote on the Mac app comes from a Swift library (uu_darwin.go); elsewhere it isn't offered.

func uuAvailable() bool         { return false }
func uuStart()                  {}
func uuVersion() int64          { return 0 }
func uuStatusJSON() string      { return "" }
func uuSendCode(string)         {}
func uuLoginSMS(string, string) {}
func uuStartQR()                {}
func uuLogout()                 {}
func uuRefresh()                {}
