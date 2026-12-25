//go:build !darwin || ios

package platform

import "image"

// A VideoDecoder decodes the stream of the app's window. Elsewhere than on a Mac every window that
// shows one is a process of its own (uiapp/viewer.go), so they are all the one decoder there is.
type VideoDecoder struct{}

func NewVideoDecoder() *VideoDecoder { return &VideoDecoder{} }

func (*VideoDecoder) Close()             {}
func (*VideoDecoder) FrameHint(w, h int) { SetVideoFrameHint(w, h) }
func (*VideoDecoder) Kind() string       { return VideoDecoderKind() }
func (*VideoDecoder) Reset()             { ResetVideoDecoder() }

func (*VideoDecoder) Decode(data []byte, hevc bool, pic *VideoPicture) int {
	return DecodeVideo(data, hevc, pic)
}

func (*VideoDecoder) DecodeRGBA(data []byte, hevc bool, out **image.RGBA) int {
	return DecodeVideoRGBA(data, hevc, out)
}
