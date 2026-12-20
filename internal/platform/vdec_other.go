//go:build !darwin || ios

package platform

// A VideoPicture is a decoded frame in NV12 (the Mac app's only).
type VideoPicture struct {
	W, H              int
	Y, UV             []byte
	YStride, UVStride int
	BT709             bool
}

func CanDecodeVideo() bool                                      { return false }
func ResetVideoDecoder()                                        {}
func DecodeVideo(data []byte, hevc bool, pic *VideoPicture) int { return -1 }
