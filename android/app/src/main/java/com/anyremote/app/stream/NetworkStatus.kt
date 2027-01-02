package com.anyremote.app.stream

import android.content.Context
import com.anyremote.app.core.say
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectDragGestures
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.offset
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Shadow
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import kotlin.math.abs
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.IntSize
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import android.os.SystemClock
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import kotlinx.coroutines.delay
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
    val decodedFps: Double = 0.0,
) {
    /// How much a number is felt: yellow, then red.
    enum class Level {
        FINE, SLOW, BAD;

        fun color(fine: Color) = when (this) { BAD -> Color(0xFFFF453A); SLOW -> Color(0xFFFFD60A); FINE -> fine }

        companion object {
            fun of(v: Double?, slow: Double, bad: Double) = (v ?: 0.0).let { if (it > bad) BAD else if (it > slow) SLOW else FINE }
        }
    }

    data class Row(val name: String, val value: String, val level: Level = Level.FINE)

    private val frameMs = stats?.frameMs?.takeIf { it > 0 }?.roundToInt()
    private val mbps = one(if (still || stats == null) 0.0 else stats.recvKBps * 8 / 1024) + " Mbps"
    private val fps = if (still) "静止" else "${(if (decodedFps > 0) decodedFps else (stats?.recvFps ?: 0.0)).roundToInt()} fps"

    private val network = Level.of(rttMs?.toDouble(), 100.0, 200.0)
    private val frames = Level.of(frameMs?.toDouble(), 150.0, 300.0)
    private val lossy = Level.of(stats?.lossPct, 2.0, 5.0)

    private val channel: String? = stats?.takeIf { it.via.isNotEmpty() }?.let { st ->
        val way = when (st.route) {
            "direct" -> if (st.via == "webrtc") "P2P 直连" else "直连"
            "tailnet-direct" -> "Tailscale 直连"
            "relay" -> "跨网中继"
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
        fun row(name: String, value: String?, level: Level = Level.FINE) = value?.takeIf { it.isNotEmpty() }?.let { Row(name, it, level) }
        val codec = when (stats?.codec) { "hevc" -> "H265"; "hevc444" -> "H265 4:4:4"; "h264" -> "H264"; "jpeg" -> "JPEG"; else -> stats?.codec }
        listOf(
            listOfNotNull(
                row("网络延时", rttMs?.let { "$it ms" }, network), row("帧延时", frameMs?.let { "$it ms" }, frames),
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
                row("编解码器", coders), row("编码器", stats?.encoderIs), row("编码模式", codec), row("采集方式", stats?.capture),
                row("分辨率", stats?.takeIf { it.width > 0 }?.let { "${it.width}×${it.height}" }),
            ),
        ).filter { it.isNotEmpty() }
    }

    /// The few to keep in sight, one short line each.
    val short: List<Row> = listOfNotNull(
        channel?.let { Row("通道", it) },
        stats?.let { Row("帧率", fps) },
        stats?.let { Row("带宽", mbps) },
        rttMs?.let { Row("网络延时", "网络 $it ms", network) },
        frameMs?.let { Row("帧延时", "画面 $it ms", frames) },
        stats?.lossPct?.let { Row("丢包率", "丢包 ${one(it)}%", lossy) },
    )

    /// Those that are slow now: they come over the picture by themselves (SlowNotice).
    val slow: List<Row> get() = short.filter { it.level != Level.FINE }
    val worst: Level get() = slow.maxOfOrNull { it.level } ?: Level.FINE

    companion object {
        const val PINNED = "networkStatusPinned"
        private fun one(v: Double) = String.format(Locale.US, "%.1f", v)
    }
}

/// When the slow numbers come over the picture by themselves: not for a moment's hitch, and not gone
/// again with the first good one. They are said for a moment, again when it gets worse, and are only a
/// dot in between: a corner of the picture is not to be covered for as long as the network is slow.
class SlowNotice {
    enum class Show { NOTHING, DOT, NUMBERS }

    private var shown = false
    private var since: Long? = null
    private var toldAt = 0L

    /// The worst it was since it is shown: the dot's color.
    var level = NetworkStatus.Level.FINE
        private set

    fun see(now: NetworkStatus.Level, ms: Long): Show {
        val slow = now != NetworkStatus.Level.FINE
        if (slow == shown) since = null else {
            val from = since ?: ms.also { since = it }
            if (ms - from >= (if (slow) 2000 else 4000)) { shown = slow; since = null; level = NetworkStatus.Level.FINE }
        }
        if (shown && now > level) { level = now; toldAt = ms }
        return if (!shown) Show.NOTHING else if (ms - toldAt < 3000) Show.NUMBERS else Show.DOT
    }
}

// Store a fraction of each axis so rotation and split screen cannot hide the panel.
internal fun networkPanelOffset(at: Offset, drag: Offset, travel: IntSize) = IntOffset(
    (at.x * travel.width + drag.x).roundToInt().coerceIn(0, travel.width),
    (at.y * travel.height + drag.y).roundToInt().coerceIn(0, travel.height),
)

internal enum class NetworkPanelEdge(val alignment: Alignment) {
    LEFT(Alignment.CenterStart), RIGHT(Alignment.CenterEnd), TOP(Alignment.TopCenter), BOTTOM(Alignment.BottomCenter);

    val vertical get() = this == LEFT || this == RIGHT
}

// Require motion toward the edge so sliding along it doesn't tuck the panel away.
internal fun networkPanelEdge(end: IntOffset, drag: Offset, travel: IntSize, density: Float): NetworkPanelEdge? {
    val near = 8 * density
    val move = 5 * density
    val horizontal = travel.width > 0 && (drag.x < -move && end.x <= near ||
        drag.x > move && travel.width - end.x <= near)
    val vertical = travel.height > 0 && (drag.y < -move && end.y <= near ||
        drag.y > move && travel.height - end.y <= near)
    if (horizontal && (!vertical || abs(drag.x) >= abs(drag.y))) {
        return if (drag.x < 0) NetworkPanelEdge.LEFT else NetworkPanelEdge.RIGHT
    }
    if (vertical) return if (drag.y < 0) NetworkPanelEdge.TOP else NetworkPanelEdge.BOTTOM
    return null
}

@Composable
private fun NetworkPanelHandle(edge: NetworkPanelEdge, level: NetworkStatus.Level, modifier: Modifier, expand: () -> Unit) {
    Box(modifier.clickable(role = Role.Button, onClick = expand)
        .semantics { contentDescription = say("展开网络状态浮窗", "Show network stats") }, contentAlignment = edge.alignment) {
        Box(Modifier.background(Color.Black.copy(alpha = 0.6f), RoundedCornerShape(6.dp)).padding(5.dp)
            .then(if (edge.vertical) Modifier.size(3.dp, 26.dp) else Modifier.size(26.dp, 3.dp))
            .background(level.color(Color.White), CircleShape))
    }
}

/// The corner: all the short numbers when they are to stay, else the slow ones for a moment, then a dot
/// while it is slow.
@Composable
fun NetworkStatusOverlay(status: NetworkStatus, pinned: Boolean, modifier: Modifier = Modifier, onDetails: () -> Unit) {
    val now by rememberUpdatedState(status)
    val notice = remember { SlowNotice() }
    var show by remember { mutableStateOf(SlowNotice.Show.NOTHING) }
    LaunchedEffect(Unit) {
        while (true) {
            show = notice.see(now.worst, SystemClock.elapsedRealtime())
            delay(1000)
        }
    }
    val rows = if (pinned) status.short else if (show == SlowNotice.Show.NUMBERS) status.slow else emptyList()
    val context = LocalContext.current
    val prefs = remember(context) { context.getSharedPreferences("anyremote", Context.MODE_PRIVATE) }
    var at by remember { mutableStateOf(Offset(prefs.getFloat("networkPanelX", 0f), prefs.getFloat("networkPanelY", 0f))) }
    var edge by remember {
        mutableStateOf(NetworkPanelEdge.entries.find { it.name == prefs.getString("networkPanelEdge", null) })
    }
    var panel by remember { mutableStateOf(IntSize.Zero) }
    val dock = edge.takeIf { pinned }
    if (dock == null && rows.isEmpty() && (pinned || show == SlowNotice.Show.NOTHING)) return
    BoxWithConstraints(modifier.fillMaxSize()) {
        val travel = IntSize((constraints.maxWidth - panel.width).coerceAtLeast(0), (constraints.maxHeight - panel.height).coerceAtLeast(0))
        if (dock != null) {
            val width = if (dock.vertical) 32.dp else 48.dp
            val height = if (dock.vertical) 48.dp else 32.dp
            val room = with(LocalDensity.current) {
                IntSize((constraints.maxWidth - width.roundToPx()).coerceAtLeast(0),
                    (constraints.maxHeight - height.roundToPx()).coerceAtLeast(0))
            }
            NetworkPanelHandle(dock, status.worst, Modifier.offset { networkPanelOffset(at, Offset.Zero, room) }.size(width, height)) {
                edge = null
                prefs.edit().remove("networkPanelEdge").apply()
            }
        } else if (rows.isEmpty()) {
            NetworkStatusDot(notice.level, Modifier.offset { networkPanelOffset(at, Offset.Zero, travel) })
        } else {
            var drag by remember { mutableStateOf(Offset.Zero) }
            val space by rememberUpdatedState(travel)
            NetworkStatusCorner(rows, Modifier
                .offset { networkPanelOffset(at, drag, travel) }
                .onSizeChanged { panel = it }
                .alpha(if (drag == Offset.Zero) 0.82f else 1f)
                .pointerInput(pinned) {
                    detectDragGestures(
                        onDragCancel = { drag = Offset.Zero },
                        onDragEnd = {
                            val end = networkPanelOffset(at, drag, space)
                            edge = if (pinned) networkPanelEdge(end, drag, space, density) else null
                            val position = Offset(
                                if (space.width > 0) end.x.toFloat() / space.width else at.x,
                                if (space.height > 0) end.y.toFloat() / space.height else at.y,
                            )
                            at = when (edge) {
                                NetworkPanelEdge.LEFT -> position.copy(x = 0f)
                                NetworkPanelEdge.RIGHT -> position.copy(x = 1f)
                                NetworkPanelEdge.TOP -> position.copy(y = 0f)
                                NetworkPanelEdge.BOTTOM -> position.copy(y = 1f)
                                null -> position
                            }
                            prefs.edit().putFloat("networkPanelX", at.x).putFloat("networkPanelY", at.y)
                                .putString("networkPanelEdge", edge?.name).apply()
                            drag = Offset.Zero
                        },
                    ) { change, delta ->
                        change.consume()
                        drag += delta
                    }
                }
                .clickable(onClickLabel = say("查看网络状态", "View network stats"), onClick = onDetails))
        }
    }
}

/// What is left of the slow numbers after a moment.
@Composable
fun NetworkStatusDot(level: NetworkStatus.Level, modifier: Modifier = Modifier) {
    val says = if (level == NetworkStatus.Level.BAD) "网络很慢" else "网络偏慢"
    Box(
        modifier.padding(6.dp).size(7.dp).background(level.color(Color.White), CircleShape)
            .border(1.dp, Color.Black.copy(alpha = 0.35f), CircleShape).semantics { contentDescription = says },
    )
}

/// A light panel with a text shadow to keep numbers readable over bright desktops.
@Composable
fun NetworkStatusCorner(rows: List<NetworkStatus.Row>, modifier: Modifier = Modifier) {
    Column(modifier.padding(6.dp).background(Color.Black.copy(alpha = 0.30f), RoundedCornerShape(7.dp)).padding(horizontal = 6.dp, vertical = 4.dp)) {
        rows.forEach {
            Text(it.value, color = it.level.color(Color.White.copy(alpha = 0.92f)), fontSize = 10.sp, lineHeight = 12.sp, maxLines = 1, style = TextStyle(shadow = Shadow(Color.Black, blurRadius = 3f)))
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
                    Text(say("一直显示在画面上", "Always show on screen"))
                    Text(say("轻点浮窗查看详情。常显时，拖到边缘松手即可收起，轻点边缘的短条展开。关闭常显后，仅在网络变慢时短暂显示。", "Tap the panel for details. When always visible, drag it to an edge to hide it. Tap the strip to bring it back. Otherwise, stats appear briefly when the network slows down."), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                Switch(pinned, onCheckedChange = null)
            }
            status.groups.forEach { rows ->
                HorizontalDivider(Modifier.padding(vertical = 6.dp))
                rows.forEach {
                    Row(Modifier.fillMaxWidth().padding(vertical = 5.dp)) {
                        Text(it.name, Modifier.width(104.dp), color = MaterialTheme.colorScheme.onSurfaceVariant, style = MaterialTheme.typography.bodyMedium)
                        Text(it.value, Modifier.weight(1f), color = it.level.color(MaterialTheme.colorScheme.onSurface), style = MaterialTheme.typography.bodyMedium)
                    }
                }
            }
        }
    }
}
