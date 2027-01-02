package platform

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

// parseFFmpegDecoders inspects `ffmpeg -hide_banner -decoders` output and reports whether H.264
// and HEVC video decoders are available (e.g. Fedora's ffmpeg-free ships libopenh264 without HEVC).
func parseFFmpegDecoders(out string) (h264, hevc bool) {
	for _, line := range strings.Split(out, "\n") {
		s := strings.TrimSpace(line)
		if len(s) < 8 || s[0] != 'V' {
			continue
		}
		fields := strings.Fields(s)
		if len(fields) < 2 || len(fields[0]) != 6 {
			continue
		}
		name := strings.ToLower(fields[1])
		desc := strings.ToLower(s)
		if name == "h264" || name == "libopenh264" || strings.HasPrefix(name, "h264_") || strings.Contains(desc, "(codec h264)") {
			h264 = true
		}
		if name == "hevc" || strings.HasPrefix(name, "hevc_") || strings.Contains(desc, "(codec hevc)") {
			hevc = true
		}
	}
	return h264, hevc
}

func probeFFmpegDecoders(bin string) (h264, hevc bool) {
	if bin == "" {
		return false, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, bin, "-hide_banner", "-decoders").Output()
	if err != nil {
		return false, false
	}
	return parseFFmpegDecoders(string(out))
}
