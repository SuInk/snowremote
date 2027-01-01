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
enum class StreamQuality(val id: String, val title: String, val detail: String, val fps: Long, val maxWidth: Long, val quality: Long, val adaptive: Boolean) {
    AUTO("auto", say("自动", "Automatic"), say("按网络快慢自动调整", "Adjust to network speed"), 60, 2880, 84, true),
    HD("hd", say("最清晰", "High definition"), say("小字也清楚，流量最多", "Sharper text, highest data usage"), 60, 3840, 90, false),
    SMOOTH("smooth", say("流畅", "Smooth"), say("优先保证不卡", "Prioritize smooth playback"), 60, 1920, 72, true),
    SAVER("saver", say("省流量", "Data saver"), say("画面粗一些，流量最少", "Lower detail, lowest data usage"), 15, 1280, 52, false);

    companion object {
        const val KEY = "streamQuality"
        fun of(id: String?): StreamQuality = entries.firstOrNull { it.id == id } ?: AUTO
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
