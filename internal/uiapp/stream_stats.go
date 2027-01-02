package uiapp

import (
	"fmt"
	"math"
	"time"

	"anyremote/internal/platform"
	"anyremote/internal/protocol"

	"github.com/egoist/mygo/ui"
)

// statRow is one line of the picture's numbers: what it is, and its value.
type statRow struct {
	name, value string
	bad         bool // shown in red
}

// The control socket times the video only when it also carries the picture.
func (a *App) streamRTT() (int64, bool) {
	switch a.streamStats.Via {
	case "websocket":
		return a.rttMs, a.rttMs > 0 || len(a.rttHistory) > 0
	case "webrtc", "tailnet-udp":
		return a.streamStats.MediaRTTMs, a.streamStats.MediaRTTMs > 0
	}
	return 0, false
}

// streamStatRows are the picture's numbers in three groups: how quick it is, what it goes through,
// and how it is made. What an older computer doesn't tell is left out.
func (a *App) streamStatRows() [3][]statRow {
	st := a.streamStats
	var g [3][]statRow
	add := func(i int, name, value string) {
		if value != "" {
			g[i] = append(g[i], statRow{name: name, value: value})
		}
	}
	if st.FrameMs > 0 {
		ms := st.FrameMs + float64(a.decodeUs.Load())/1000
		add(0, tr("帧延时"), fmt.Sprintf("%d ms", int(math.Round(ms))))
		g[0][0].bad = ms > 200
	}
	if st.ResponseMs > 0 {
		ms := st.ResponseMs + float64(a.decodeUs.Load())/1000
		add(0, tr("操作延时（估算）"), fmt.Sprintf("%d ms", int(math.Round(ms))))
		g[0][len(g[0])-1].bad = ms > 300
	}
	if st.Via != "websocket" && (a.rttMs > 0 || len(a.rttHistory) > 0) {
		add(0, tr("WebSocket 延时"), fmt.Sprintf("%d ms", a.rttMs))
	}
	still := a.lastFPS == 0 || time.Since(a.fpsTick) > 2500*time.Millisecond
	fps, mbps := tr("静止"), 0.0
	if !still {
		fps, mbps = fmt.Sprintf("%d fps", a.lastFPS), float64(a.bitrateKBps)*8/1024
	}
	add(0, tr("帧率"), fps)
	add(0, tr("带宽占用"), fmt.Sprintf("%.1f Mbps", mbps))
	add(0, tr("丢包率"), lossText(st))
	if st.LossPct != nil {
		g[0][len(g[0])-1].bad = *st.LossPct > 5
	}

	add(1, tr("加密通道"), channelText(st))
	add(1, tr("被控端 IP"), st.HostIP)
	add(1, tr("控制端 IP"), st.ClientIP)
	add(1, tr("被控端版本"), st.AppVersion)
	add(1, tr("被控端系统"), st.System)
	add(1, tr("客户端版本"), shownVersion())
	add(1, tr("客户端系统"), platform.SystemName())

	add(2, tr("编解码器"), coderText(st.Encoder, a.decoderKind(st.Codec)))
	add(2, tr("编码器"), st.EncoderIs)
	add(2, tr("编码模式"), codecText(st.Codec))
	add(2, tr("采集方式"), st.Capture)
	if a.lastFrameW > 0 {
		add(2, tr("分辨率"), fmt.Sprintf("%d×%d", a.lastFrameW, a.lastFrameH))
	}
	return g
}

// lossText: TCP sends lost packets again by itself and tells no one.
func lossText(st protocol.StreamStats) string {
	switch {
	case st.LossPct != nil:
		return fmt.Sprintf("%.1f%%", *st.LossPct)
	case st.Via == "websocket":
		return tr("TCP 不统计")
	}
	return ""
}

func channelText(st protocol.StreamStats) string {
	if st.Via == "" {
		return ""
	}
	proto := "UDP"
	if st.Via == "websocket" {
		proto = "TCP"
	}
	way := map[string]string{
		"relay": tr("跨网中继"), "direct": tr("直连"), "tailnet-direct": tr("Tailscale 直连"), "tailnet-relay": tr("Tailscale 中继"),
		"tailnet": "Tailscale", "wireguard": "WireGuard",
	}[st.Route]
	s := proto + " " + way
	if !st.Sealed && st.Via != "webrtc" { // WebRTC encrypts by itself
		s += tr("（未加密）")
	}
	return s
}

func coderText(enc, dec string) string {
	e := map[string]string{"hardware": tr("硬编"), "software": tr("软编")}[enc]
	d := map[string]string{"hardware": tr("硬解"), "software": tr("软解")}[dec]
	if e != "" && d != "" {
		return e + "/" + d
	}
	return e + d
}

func codecText(codec string) string {
	return map[string]string{"hevc": "H265", "hevc444": "H265 4:4:4", "h264": "H264", "jpeg": "JPEG"}[codec]
}

// decoderKind is what shows the pictures here: JPEG is always decoded in software.
func (a *App) decoderKind(codec string) string {
	switch codec {
	case "":
		return ""
	case "jpeg":
		return "software"
	}
	return a.vdec.Kind()
}

// noteStreamStats keeps the computer's numbers; of a still picture, those of the last one that moved.
func (a *App) noteStreamStats(st protocol.StreamStats) {
	if st.FPS > 0 || a.streamStats.Via == "" {
		a.streamStats = st
	} else {
		a.streamStats.ResponseMs = st.ResponseMs
		a.streamStats.MediaRTTMs = st.MediaRTTMs
	}
}

// renderStreamStats is the card with the picture's numbers in its top right corner, under the
// switch in the bar that shows it.
func (a *App) renderStreamStats(c *ui.Context) {
	dim, text, line := ui.RGBA(235, 235, 240, 0.6), ui.RGBA(245, 245, 248, 0.96), ui.RGBA(255, 255, 255, 0.12)
	bad, rtt := ui.RGB(255, 99, 90), text
	ms, known := a.streamRTT()
	if ms > 300 {
		rtt = bad
	} else if ms > 150 {
		rtt = ui.RGB(255, 214, 10)
	}
	ui.Column(c).Absolute().Right(10).Top(10).Width(322).Padding(10, 12).Gap(5).Radius(10).
		Background(ui.RGBA(18, 18, 20, 0.86)).Border(1, line).Children(func() {
		ui.Row(c).Gap(7).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(7, 7).Radius(4).Shrink(0).Background(c.Theme().Success)
			if known {
				ui.Textf(c, tr("网络延时：%d ms"), ms).FontSize(13).FontWeight(600).TextColor(rtt).FontFeatures("tnum").SingleLine()
			} else {
				ui.Text(c, tr("网络延时：—")).FontSize(13).TextColor(text)
			}
		})
		for _, rows := range a.streamStatRows() {
			if len(rows) == 0 {
				continue
			}
			ui.Box(c).Height(1).FillWidth().Background(line)
			for _, r := range rows {
				col := text
				if r.bad {
					col = bad
				}
				size := float32(12)
				if len(r.value) > 28 { // an IPv6 address
					size = 9.5
				}
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, r.name).Width(78).Shrink(0).FontSize(12).TextColor(dim).SingleLine()
					ui.Text(c, r.value).Grow(1).MinWidth(0).FontSize(size).TextColor(col).FontFeatures("tnum").SingleLine()
				})
			}
		}
	})
}
