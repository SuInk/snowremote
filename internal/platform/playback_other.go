//go:build !darwin || ios

package platform

// Playing another computer's sound is the Mac's only (the phones play it themselves).
func CanPlayAudio() bool                                            { return false }
func SetAudioPlayback(on bool)                                      {}
func PlayAudioPacket(sampleRate, channels int, data []byte)         {}
func AudioPlaybackStats() (decoded int64, queued int, playing bool) { return 0, 0, false }
