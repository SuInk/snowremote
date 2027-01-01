package com.anyremote.app.stream

import androidx.compose.foundation.layout.Column
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Check
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import com.anyremote.app.core.say

/// 画质: what the stream asks of the computer. The ids are the iPhone app's.
enum class StreamQuality(
    val id: String,
    val title: String,
    val detail: String,
    val fps: Long,
    val maxWidth: Long,
    val quality: Long,
    val adaptive: Boolean,
    val lockResolution: Boolean = false,
) {
    AUTO("auto", say("自动", "Auto"), say("匹配屏幕清晰度，随网络实时调节", "Matches screen clarity and adapts to network"), 60, 2880, 90, true),
    HD("hd", say("原画", "Original"), say("锁定原生最高分辨率，弱网优先降帧保清晰", "Locks native resolution; drops frame rate first when slow"), 60, 3840, 94, false, lockResolution = true),
    SMOOTH("smooth", say("流畅", "Smooth"), say("1080p 优先高帧率与低延迟响应", "1080p; prioritizes high frame rate and low latency"), 60, 1920, 74, true),
    SAVER("saver", say("省流量", "Data saver"), say("720p 低码率，适合移动热点与计费网络", "720p low bitrate for mobile hotspots"), 15, 1280, 52, false);

    companion object {
        const val KEY = "streamQuality"
        fun of(id: String?): StreamQuality = entries.firstOrNull { it.id == id } ?: AUTO
    }
}

enum class StreamCodecPref(val id: String, val title: String, val detail: String) {
    AUTO("auto", say("自动", "Auto"), say("优先 HEVC，兼容回退 H.264", "Prefers HEVC with H.264 fallback")),
    HEVC("hevc", "HEVC", say("同画质更省带宽", "Higher compression efficiency")),
    H264("h264", "H.264", say("兼容性最好，解码负担最低", "Broadest compatibility and lowest decode load"));

    fun resolved(): String = when (this) {
        H264 -> "h264"
        HEVC -> if (VideoDecoder.supportsHevc()) "hevc" else "h264"
        AUTO -> VideoDecoder.preferredCodec()
    }

    companion object {
        const val KEY = "streamCodec"
        fun of(id: String?): StreamCodecPref = entries.firstOrNull { it.id == id } ?: AUTO
        fun visibleEntries(): List<StreamCodecPref> = if (VideoDecoder.supportsHevc()) entries else listOf(AUTO, H264)
    }
}

enum class StreamFpsPref(val fps: Int, val title: String, val detail: String) {
    AUTO(0, say("自动", "Auto"), say("跟随画质档位与屏幕刷新率，弱网自动降帧", "Follows quality preset and display refresh rate")),
    FPS_30(30, say("30帧", "30 FPS"), say("省电省带宽", "Lower power and bandwidth usage")),
    FPS_60(60, say("60帧", "60 FPS"), say("标准流畅帧率", "Standard smooth frame rate")),
    FPS_120(120, say("120帧", "120 FPS"), say("高刷屏在带宽充裕时启用", "High refresh rate when bandwidth allows"));

    companion object {
        const val KEY = "streamFps"
        fun of(fps: Int): StreamFpsPref = entries.firstOrNull { it.fps == fps } ?: AUTO
    }
}

enum class StreamTitlePref(val id: String, val title: String, val detail: String) {
    AUTO("auto", say("自动", "Auto"), say("进入或切换画面时短暂提示，随后自动收起", "Shows briefly when entering or switching screens, then hides")),
    HIDDEN("hidden", say("隐藏", "Hide"), say("始终隐藏顶部显示器或窗口名称", "Always hides the top display or window title")),
    PINNED("pinned", say("常显", "Pin"), say("在画面顶部中间常驻显示名称", "Keeps the title pinned at the top center"));

    companion object {
        const val KEY = "streamTitleMode"
        fun of(id: String?): StreamTitlePref = entries.firstOrNull { it.id == id } ?: AUTO
    }
}

/// The choices of 画质, in a menu.
@Composable
fun QualityMenu(open: Boolean, now: StreamQuality, close: () -> Unit, pick: (StreamQuality) -> Unit) {
    DropdownMenu(expanded = open, onDismissRequest = close) {
        StreamQuality.entries.forEach { q ->
            DropdownMenuItem(
                text = {
                    Column {
                        Text(q.title)
                        Text(q.detail, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                },
                trailingIcon = { if (q == now) Icon(Icons.Filled.Check, null) },
                onClick = { close(); pick(q) },
            )
        }
    }
}
