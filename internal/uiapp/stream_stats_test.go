package uiapp

import (
	"testing"
	"time"

	"anyremote/internal/protocol"
)

func TestStreamStatRows(t *testing.T) {
	value := func(a *App, name string) string {
		for _, g := range a.streamStatRows() {
			for _, r := range g {
				if r.name == name {
					return r.value
				}
			}
		}
		return ""
	}
	loss := 1.24
	a := &App{lastFPS: 17, bitrateKBps: 166, fpsTick: time.Now(), lastFrameW: 1920, lastFrameH: 1080}
	a.decodeUs.Store(4000)
	a.noteStreamStats(protocol.StreamStats{FPS: 17, FrameMs: 22, ResponseMs: 68, Via: "webrtc", Route: "direct", LossPct: &loss, Codec: "jpeg",
		Encoder: "software", EncoderIs: "Microsoft", Capture: "GDI", AppVersion: "0.2.6", System: "Windows 11", HostIP: "192.0.2.1", ClientIP: "192.0.2.2"})
	if got := value(a, tr("操作延时（估算）")); got != "72 ms" {
		t.Errorf("response including decode: %q", got)
	}
	a.noteStreamStats(protocol.StreamStats{Via: "webrtc"}) // a still second keeps the last numbers
	for name, want := range map[string]string{
		"操作延时（估算）": "", "帧延时": "26 ms", "帧率": "17 fps", "带宽占用": "1.3 Mbps", "丢包率": "1.2%", "加密通道": "UDP 直连",
		"被控端 IP": "192.0.2.1", "控制端 IP": "192.0.2.2", "被控端版本": "0.2.6", "被控端系统": "Windows 11",
		"编解码器": "软编/软解", "编码器": "Microsoft", "编码模式": "JPEG", "采集方式": "GDI", "分辨率": "1920×1080",
	} {
		if got := value(a, tr(name)); got != tr(want) && got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}

	// An older computer: only what is known, and TCP has no loss to tell.
	a.streamStats = protocol.StreamStats{FPS: 5, Via: "websocket", Route: "tailnet-relay", Sealed: true}
	a.fpsTick = time.Now().Add(-time.Minute)
	for name, want := range map[string]string{
		"帧率": tr("静止"), "丢包率": tr("TCP 不统计"), "加密通道": "TCP " + tr("Tailscale 中继"), "采集方式": "", "编解码器": "", "编码器": "", "被控端版本": "",
	} {
		if got := value(a, tr(name)); got != want {
			t.Errorf("older computer, %s: %q, want %q", name, got, want)
		}
	}
}

func TestStreamRTTFollowsVideo(t *testing.T) {
	a := &App{rttMs: 349}
	for _, via := range []string{"webrtc", "tailnet-udp"} {
		a.noteStreamStats(protocol.StreamStats{Via: via, FPS: 30, MediaRTTMs: 28})
		if ms, ok := a.streamRTT(); !ok || ms != 28 {
			t.Fatal(via, ms)
		}
		a.noteStreamStats(protocol.StreamStats{Via: via})
		if _, ok := a.streamRTT(); ok {
			t.Fatal("stale media RTT or control fallback")
		}
	}
	a.noteStreamStats(protocol.StreamStats{Via: "websocket", FPS: 30})
	if ms, ok := a.streamRTT(); !ok || ms != 349 {
		t.Fatal(ms)
	}
}
