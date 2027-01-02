//go:build ios || android || (!darwin && !linux && !windows)

package platform

import "image"

type VideoPicture struct {
	W, H              int
	Y, UV             []byte
	YStride, UVStride int
	BT709             bool
}

func SetVideoFrameHint(w, h int)                                   {}
func CanDecodeVideo() bool                                         { return false }
func CanDecodeH264() bool                                          { return false }
func CanDecodeVideoRGBA() bool                                     { return false }
func CanDecodeHEVC() bool                                          { return false }
func PreferH264() bool                                             { return false }
func MaxVideoSize() (w, h int)                                     { return 0, 0 }
func VideoDecoderKind() string                                     { return "" }
func ScreenHz() int                                                { return 60 }
func ResetVideoDecoder()                                           {}
func DecodeVideo(data []byte, hevc bool, pic *VideoPicture) int    { return -1 }
func DecodeVideoRGBA(data []byte, hevc bool, out **image.RGBA) int { return -1 }
