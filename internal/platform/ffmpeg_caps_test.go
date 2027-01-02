package platform

import "testing"

func TestParseFFmpegDecoders(t *testing.T) {
	fedoraFree := `Decoders:
 V..... = Video
 ------
 V....D libopenh264          OpenH264 H.264 / AVC / MPEG-4 AVC / MPEG-4 part 10 (codec h264)
 V....D libdav1d             dav1d AV1 decoder by VideoLAN (codec av1)
 A....D aac                  AAC (Advanced Audio Coding)
`
	h264, hevc := parseFFmpegDecoders(fedoraFree)
	if !h264 || hevc {
		t.Fatalf("fedora ffmpeg-free: got h264=%v hevc=%v, want true/false", h264, hevc)
	}

	fullFFmpeg := `Decoders:
 VFS..D h264                 H.264 / AVC / MPEG-4 AVC / MPEG-4 part 10
 VFS..D hevc                 HEVC (High Efficiency Video Coding)
`
	h264, hevc = parseFFmpegDecoders(fullFFmpeg)
	if !h264 || !hevc {
		t.Fatalf("full ffmpeg: got h264=%v hevc=%v, want true/true", h264, hevc)
	}

	h264, hevc = parseFFmpegDecoders("")
	if h264 || hevc {
		t.Fatalf("empty output: got h264=%v hevc=%v, want false/false", h264, hevc)
	}
}
