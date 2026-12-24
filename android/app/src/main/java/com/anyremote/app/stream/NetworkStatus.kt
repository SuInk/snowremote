package com.anyremote.app.stream

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import java.util.Locale
import kotlin.math.roundToInt

/// 网络状态: the picture's numbers, all of them on a page, and the short ones over the picture.
data class NetworkStatus(
    val stats: StreamStats?,
    val still: Boolean = false,
    val rttMs: Int? = null,
    val hardwareDecoding: Boolean? = null,
    val clientVersion: String = "",
    val clientSystem: String = "",
) {
    data class Row(val name: String, val value: String, val bad: Boolean = false)

    private val frameMs = stats?.frameMs?.takeIf { it > 0 }?.roundToInt()
    private val mbps = one(if (still || stats == null) 0.0 else stats.recvKBps * 8 / 1024) + " Mbps"
    private val fps = if (still) "静止" else "${(stats?.recvFps ?: 0.0).roundToInt()} fps"

    // From where it is felt.
    private val slowNetwork = (rttMs ?: 0) > 150
    private val slowFrames = (frameMs ?: 0) > 200
    private val lossy = (stats?.lossPct ?: 0.0) > 5

    private val channel: String? = stats?.takeIf { it.via.isNotEmpty() }?.let { st ->
        val way = when (st.route) {
            "direct" -> "直连"
            "tailnet-direct" -> "Tailscale 直连"
            "tailnet-relay" -> "Tailscale 中继"
            "tailnet" -> "Tailscale"
            "wireguard" -> "WireGuard"
            else -> ""
        }
        val open = if (st.sealed || st.via == "webrtc") "" else "（未加密）" // WebRTC encrypts by itself
        (if (st.via == "websocket") "TCP " else "UDP ") + way + open
    }

    private val coders: String? = stats?.takeIf { it.codec.isNotEmpty() }?.let { st ->
        val enc = when (st.encoder) { "hardware" -> "硬编"; "software" -> "软编"; else -> null }
        val dec = if (st.codec == "jpeg") "软解" else hardwareDecoding?.let { if (it) "硬解" else "软解" }
        listOfNotNull(enc, dec).joinToString("/")
    }

    /// In groups: how quick it is, what it goes through, how it is made. What an older computer
    /// doesn't tell is left out.
    val groups: List<List<Row>> = run {
        fun row(name: String, value: String?, bad: Boolean = false) = value?.takeIf { it.isNotEmpty() }?.let { Row(name, it, bad) }
        val codec = when (stats?.codec) { "hevc" -> "H265"; "hevc444" -> "H265 4:4:4"; "h264" -> "H264"; "jpeg" -> "JPEG"; else -> stats?.codec }
        listOf(
            listOfNotNull(
                row("网络延时", rttMs?.let { "$it ms" }, slowNetwork), row("帧延时", frameMs?.let { "$it ms" }, slowFrames),
                row("帧率", stats?.let { fps }), row("带宽占用", stats?.let { mbps }),
                // TCP sends lost packets again by itself and tells no one.
                row("丢包率", stats?.lossPct?.let { one(it) + "%" } ?: if (stats?.via == "websocket") "TCP 不统计" else null, lossy),
            ),
            listOfNotNull(
                row("加密通道", channel), row("被控端 IP", stats?.hostIp), row("控制端 IP", stats?.clientIp),
                row("被控端版本", stats?.appVersion), row("被控端系统", stats?.system),
                row("客户端版本", clientVersion), row("客户端系统", clientSystem),
            ),
            listOfNotNull(
                row("编解码器", coders), row("编码模式", codec), row("采集方式", stats?.capture),
                row("分辨率", stats?.takeIf { it.width > 0 }?.let { "${it.width}×${it.height}" }),
            ),
        ).filter { it.isNotEmpty() }
    }

    /// The few to keep in sight, one short line each.
    val short: List<Row> = listOfNotNull(
        channel?.let { Row("通道", it) },
        stats?.let { Row("帧率", fps) },
        stats?.let { Row("带宽", mbps) },
        rttMs?.let { Row("网络延时", "网络 $it ms", slowNetwork) },
        frameMs?.let { Row("帧延时", "画面 $it ms", slowFrames) },
        stats?.lossPct?.let { Row("丢包率", "丢包 ${one(it)}%", lossy) },
    )

    companion object {
        const val PINNED = "networkStatusPinned"
        private fun one(v: Double) = String.format(Locale.US, "%.1f", v)
    }
}

/// The short numbers in the picture's top left corner; touches go through to the picture.
@Composable
fun NetworkStatusCorner(status: NetworkStatus, modifier: Modifier = Modifier) {
    Column(modifier.padding(6.dp).background(Color.Black.copy(alpha = 0.5f), RoundedCornerShape(7.dp)).padding(horizontal = 7.dp, vertical = 5.dp)) {
        status.short.forEach {
            Text(it.value, color = if (it.bad) BAD else Color.White.copy(alpha = 0.92f), fontSize = 11.sp, lineHeight = 14.sp, maxLines = 1)
        }
    }
}

/// All the numbers, and whether the short ones stay over the picture.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun NetworkStatusSheet(status: NetworkStatus, pinned: Boolean, onPinned: (Boolean) -> Unit, onDismiss: () -> Unit) {
    ModalBottomSheet(onDismissRequest = onDismiss, sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)) {
        Column(Modifier.verticalScroll(rememberScrollState()).navigationBarsPadding().padding(horizontal = 20.dp).padding(bottom = 16.dp)) {
            Text("网络状态", style = MaterialTheme.typography.titleLarge)
            Row(
                Modifier.fillMaxWidth().toggleable(pinned, role = Role.Switch, onValueChange = onPinned).padding(vertical = 12.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                Column(Modifier.weight(1f)) {
                    Text("一直显示在画面上")
                    Text("在画面左上角显示一小列数字，不挡操作", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                Switch(pinned, onCheckedChange = null)
            }
            status.groups.forEach { rows ->
                HorizontalDivider(Modifier.padding(vertical = 6.dp))
                rows.forEach {
                    Row(Modifier.fillMaxWidth().padding(vertical = 5.dp)) {
                        Text(it.name, Modifier.width(104.dp), color = MaterialTheme.colorScheme.onSurfaceVariant, style = MaterialTheme.typography.bodyMedium)
                        Text(it.value, Modifier.weight(1f), color = if (it.bad) BAD else MaterialTheme.colorScheme.onSurface, style = MaterialTheme.typography.bodyMedium)
                    }
                }
            }
        }
    }
}

private val BAD = Color(0xFFFF453A)
