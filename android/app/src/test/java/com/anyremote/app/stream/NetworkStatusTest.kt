package com.anyremote.app.stream

import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import org.junit.Assert.assertEquals
import org.junit.Test

class NetworkStatusTest {
    private fun NetworkStatus.texts() = groups.flatten().map { "${it.name}=${it.value}" }

    @Test fun panelStaysInsideThePane() {
        val at = Offset(0.5f, 0.75f)
        assertEquals(IntOffset(100, 300), networkPanelOffset(at, Offset.Zero, IntSize(200, 400)))
        assertEquals(IntOffset(200, 150), networkPanelOffset(at, Offset.Zero, IntSize(400, 200)))
        assertEquals(IntOffset(0, 200), networkPanelOffset(at, Offset(-500f, 500f), IntSize(400, 200)))
        assertEquals(IntOffset.Zero, networkPanelOffset(at, Offset(20f, 20f), IntSize.Zero))
    }

    @Test fun inputToFrameKeepsFrameTimeInDetails() {
        val n = NetworkStatus(StreamStats(frameMs = 25.0, responseMs = 68.0))
        assertEquals("操作约 68 ms", n.short.last().value)
        assertEquals(true, "帧延时=25 ms" in n.texts())
    }

    @Test fun dockOnlyWhenDraggedTowardAnEdge() {
        val travel = IntSize(400, 800)
        fun dock(dx: Float, dy: Float): NetworkPanelEdge? {
            val drag = Offset(dx, dy)
            val end = networkPanelOffset(Offset(0.5f, 0.5f), drag, travel)
            return networkPanelEdge(end, drag, travel, density = 2f)
        }
        assertEquals(NetworkPanelEdge.LEFT, dock(-184f, 0f))
        assertEquals(NetworkPanelEdge.RIGHT, dock(240f, 0f))
        assertEquals(NetworkPanelEdge.TOP, dock(0f, -400f))
        assertEquals(NetworkPanelEdge.BOTTOM, dock(0f, 384f))
        assertEquals(null, dock(-182f, 0f))
        assertEquals(NetworkPanelEdge.TOP, dock(220f, -420f))
        assertEquals(NetworkPanelEdge.LEFT, dock(-600f, 420f))
        assertEquals(null, networkPanelEdge(IntOffset(0, 300), Offset(0f, 100f), travel, 2f))
        assertEquals(null, networkPanelEdge(IntOffset.Zero, Offset(100f, 100f), IntSize.Zero, 2f))
    }

    @Test fun swipeInwardPullsOutEdgeStrip() {
        assertEquals(true, NetworkPanelEdge.LEFT.swipedIn(Offset(36f, 0f), density = 2f))
        assertEquals(false, NetworkPanelEdge.LEFT.swipedIn(Offset(34f, 0f), density = 2f))
        assertEquals(false, NetworkPanelEdge.LEFT.swipedIn(Offset(-40f, 0f), density = 2f))
        assertEquals(false, NetworkPanelEdge.LEFT.swipedIn(Offset(40f, 50f), density = 2f))
        assertEquals(true, NetworkPanelEdge.RIGHT.swipedIn(Offset(-36f, 10f), density = 2f))
        assertEquals(true, NetworkPanelEdge.TOP.swipedIn(Offset(10f, 36f), density = 2f))
        assertEquals(true, NetworkPanelEdge.BOTTOM.swipedIn(Offset(0f, -36f), density = 2f))
        assertEquals(IntOffset(20, 0), NetworkPanelEdge.LEFT.inwardOffset(Offset(20f, 30f), 24f))
        assertEquals(IntOffset(0, 0), NetworkPanelEdge.LEFT.inwardOffset(Offset(-20f, 0f), 24f))
        assertEquals(IntOffset(-24, 0), NetworkPanelEdge.RIGHT.inwardOffset(Offset(-80f, 0f), 24f))
    }

    @Test fun idleDimsPanelAndHandleUntilAlertOrDrag() {
        assertEquals(0.38f, networkPanelAlpha(idle = true, dragging = false, docked = false, worst = NetworkStatus.Level.FINE))
        assertEquals(0.45f, networkPanelAlpha(idle = true, dragging = false, docked = true, worst = NetworkStatus.Level.FINE))
        assertEquals(0.82f, networkPanelAlpha(idle = false, dragging = false, docked = false, worst = NetworkStatus.Level.FINE))
        assertEquals(1f, networkPanelAlpha(idle = true, dragging = true, docked = false, worst = NetworkStatus.Level.FINE))
        assertEquals(0.85f, networkPanelAlpha(idle = true, dragging = false, docked = false, worst = NetworkStatus.Level.SLOW))
        assertEquals(1f, networkPanelAlpha(idle = true, dragging = false, docked = true, worst = NetworkStatus.Level.BAD))
    }

    @Test fun webRTCChannel() {
        val n = NetworkStatus(StreamStats(via = "webrtc", route = "direct"))
        assertEquals("UDP P2P 直连", n.short.first().value)
    }

    @Test fun allTheNumbers() {
        val st = StreamStats(
            fps = 17.0, recvFps = 17.2, recvKBps = 166.0, frameMs = 26.0, mediaRttMs = 23, width = 1920, height = 1080, via = "tailnet-udp", lossPct = 6.24, codec = "hevc",
            encoder = "hardware", encoderIs = "VideoToolbox", capture = "ScreenCaptureKit", appVersion = "0.2.6", system = "macOS 15.1 (arm64)",
            clientIp = "100.64.0.8", hostIp = "100.64.0.9", route = "tailnet-relay", sealed = true,
        )
        val n = NetworkStatus(st, rttMs = 349, hardwareDecoding = true, clientVersion = "0.2.6", clientSystem = "Android 16")
        assertEquals(
            listOf(
                "网络延时=23 ms", "WebSocket 延时=349 ms", "帧延时=26 ms", "帧率=17 fps", "带宽占用=1.3 Mbps", "丢包率=6.2%",
                "加密通道=UDP Tailscale 中继", "被控端 IP=100.64.0.9", "控制端 IP=100.64.0.8", "被控端版本=0.2.6", "被控端系统=macOS 15.1 (arm64)",
                "客户端版本=0.2.6", "客户端系统=Android 16", "编解码器=硬编/硬解", "编码器=VideoToolbox", "编码模式=H265", "采集方式=ScreenCaptureKit", "分辨率=1920×1080",
            ),
            n.texts(),
        )
        assertEquals(listOf("丢包率"), n.groups.flatten().filter { it.level == NetworkStatus.Level.BAD }.map { it.name })
        assertEquals(listOf("UDP Tailscale 中继", "H265", "17 fps", "1.3 Mbps", "网络 23 ms", "画面 26 ms", "丢包 6.2%"), n.short.map { it.value })
    }

    @Test fun shortShowsCodecAndUULatencyColors() {
        val n = NetworkStatus(StreamStats(via = "webrtc", route = "direct", codec = "hevc444", mediaRttMs = 18, lossPct = 0.0))
        val byName = n.short.associateBy { it.name }
        assertEquals("H265 4:4:4", byName["编码方式"]?.value)
        assertEquals(false, byName["编码方式"]?.metric)
        assertEquals(NetworkStatus.UU_GREEN_DARK, byName["网络延时"]?.cornerColor())
        assertEquals(NetworkStatus.UU_GREEN_DARK, byName["丢包率"]?.cornerColor())
        assertEquals(true, NetworkStatus.Level.FINE.handleColor().alpha < 0.45f)
    }

    /** An older computer tells less: what isn't known isn't there. */
    @Test fun olderComputer() {
        val n = NetworkStatus(StreamStats(fps = 5.0, kbPerFrame = 1.0, via = "websocket", route = "direct"), still = true)
        assertEquals(listOf("帧率=静止", "带宽占用=0.0 Mbps", "丢包率=TCP 不统计", "加密通道=TCP 直连（未加密）"), n.texts())
    }

    @Test fun controlIsOnlyInDetailsOnDirectVideo() {
        val st = StreamStats(via = "webrtc")
        val missing = NetworkStatus(st, rttMs = 349)
        assertEquals(false, missing.short.any { it.name == "网络延时" })
        assertEquals(true, "WebSocket 延时=349 ms" in missing.texts())
        val direct = missing.copy(stats = st.copy(mediaRttMs = 28))
        assertEquals(NetworkStatus.Level.FINE, direct.worst)
        assertEquals("网络 28 ms", direct.short.last().value)
        val relay = direct.copy(stats = st.copy(via = "websocket", mediaRttMs = 28))
        assertEquals(listOf("网络 349 ms"), relay.slow.map { it.value })
    }

    @Test fun yellowThenRed() {
        fun level(ms: Int) = NetworkStatus(StreamStats(via = "websocket"), rttMs = ms).short.last().level
        assertEquals(NetworkStatus.Level.FINE, level(150))
        assertEquals(NetworkStatus.Level.SLOW, level(151))
        assertEquals(NetworkStatus.Level.SLOW, level(300))
        assertEquals(NetworkStatus.Level.BAD, level(301))
    }

    @Test fun slowNumbersComeAndGoByThemselves() {
        val n = SlowNotice()
        val seen = listOf(true to 0L, false to 1L, true to 2L, true to 3L, true to 4L, false to 5L, true to 7L, false to 8L, false to 12L)
            .map { n.see(if (it.first) NetworkStatus.Level.SLOW else NetworkStatus.Level.FINE, it.second * 1000) }
        assertEquals(listOf(false, false, false, false, true, true, false, false, false), seen)
    }

    @Test fun slowNumbersDisappearUntilWorse() {
        val (fine, slow, bad) = NetworkStatus.Level.entries
        val n = SlowNotice()
        val seen = listOf(
            slow to 0L, slow to 2L, slow to 4L, slow to 5L,
            bad to 6L, bad to 9L, slow to 10L, bad to 11L, // worse: said again, once
            fine to 12L, fine to 16L, slow to 17L, slow to 19L,
        ).map { n.see(it.first, it.second * 1000) }
        assertEquals(listOf(false, true, true, false, true, false, false, false, false, false, false, true), seen)
    }
}
