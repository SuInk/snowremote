//go:build linux && !android

package platform

// Linux has no decoder of its own that every system carries: ffmpeg decodes.

func nativeVideo() bool                                         { return false }
func nativeOnGPU() bool                                         { return false }
func nativeDecode(data []byte, w, h int, pic *VideoPicture) int { return -1 }
func nativeReset()                                              {}
