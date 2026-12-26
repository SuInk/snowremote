package com.anyremote.app.stream

import org.junit.Assert.assertEquals
import org.junit.Test

class NetworkStatusTest {
    private fun NetworkStatus.texts() = groups.flatten().map { "${it.name}=${it.value}" }

    @Test fun allTheNumbers() {
        val st = StreamStats(
            fps = 17.0, recvFps = 17.2, recvKBps = 166.0, frameMs = 26.0, width = 1920, height = 1080, via = "tailnet-udp", lossPct = 6.24, codec = "hevc",
            encoder = "hardware", encoderIs = "VideoToolbox", capture = "ScreenCaptureKit", appVersion = "0.2.6", system = "macOS 15.1 (arm64)",
            clientIp = "100.64.0.8", hostIp = "100.64.0.9", route = "tailnet-relay", sealed = true,
        )
        val n = NetworkStatus(st, rttMs = 23, hardwareDecoding = true, clientVersion = "0.2.6", clientSystem = "Android 16")
        assertEquals(
            listOf(
                "网络延时=23 ms", "帧延时=26 ms", "帧率=17 fps", "带宽占用=1.3 Mbps", "丢包率=6.2%",
                "加密通道=UDP Tailscale 中继", "被控端 IP=100.64.0.9", "控制端 IP=100.64.0.8", "被控端版本=0.2.6", "被控端系统=macOS 15.1 (arm64)",
                "客户端版本=0.2.6", "客户端系统=Android 16", "编解码器=硬编/硬解", "编码器=VideoToolbox", "编码模式=H265", "采集方式=ScreenCaptureKit", "分辨率=1920×1080",
            ),
            n.texts(),
        )
        assertEquals(listOf("丢包率"), n.groups.flatten().filter { it.level == NetworkStatus.Level.BAD }.map { it.name })
        assertEquals(listOf("UDP Tailscale 中继", "17 fps", "1.3 Mbps", "网络 23 ms", "画面 26 ms", "丢包 6.2%"), n.short.map { it.value })
    }

    /** An older computer tells less: what isn't known isn't there. */
    @Test fun olderComputer() {
        val n = NetworkStatus(StreamStats(fps = 5.0, kbPerFrame = 1.0, via = "websocket", route = "direct"), still = true)
        assertEquals(listOf("帧率=静止", "带宽占用=0.0 Mbps", "丢包率=TCP 不统计", "加密通道=TCP 直连（未加密）"), n.texts())
    }

    @Test fun yellowThenRed() {
        fun level(ms: Int) = NetworkStatus(null, rttMs = ms).short.first().level
        assertEquals(NetworkStatus.Level.FINE, level(100))
        assertEquals(NetworkStatus.Level.SLOW, level(101))
        assertEquals(NetworkStatus.Level.BAD, level(409))
    }

    @Test fun slowNumbersComeAndGoByThemselves() {
        val n = SlowNotice()
        val seen = listOf(true to 0L, false to 1L, true to 2L, true to 3L, true to 4L, false to 5L, true to 7L, false to 8L, false to 12L)
            .map { n.see(if (it.first) NetworkStatus.Level.SLOW else NetworkStatus.Level.FINE, it.second * 1000) != SlowNotice.Show.NOTHING }
        assertEquals(listOf(false, false, false, false, true, true, true, true, false), seen)
    }

    @Test fun slowNumbersAreSaidForAMomentThenADot() {
        val (fine, slow, bad) = NetworkStatus.Level.entries
        val (nothing, dot, numbers) = SlowNotice.Show.entries
        val n = SlowNotice()
        val seen = listOf(
            slow to 0L, slow to 2L, slow to 4L, slow to 5L,
            bad to 6L, bad to 9L, slow to 10L, bad to 11L, // worse: said again, once
            fine to 12L, fine to 16L, slow to 17L, slow to 19L,
        ).map { n.see(it.first, it.second * 1000) }
        assertEquals(listOf(nothing, numbers, numbers, dot, numbers, dot, dot, dot, dot, nothing, nothing, numbers), seen)
    }
}
