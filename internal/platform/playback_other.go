//go:build ios || android || (!darwin && !linux && !windows)

package platform

func CanPlayAudio() bool                                            { return false }
func SetAudioPlayback(on bool)                                      {}
func PlayAudioPacket(sampleRate, channels int, data []byte)         {}
func AudioPlaybackStats() (decoded int64, queued int, playing bool) { return 0, 0, false }
