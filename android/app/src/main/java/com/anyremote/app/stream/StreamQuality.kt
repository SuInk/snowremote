package com.anyremote.app.stream

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.VolumeOff
import androidx.compose.material.icons.automirrored.outlined.VolumeUp
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.outlined.HighQuality
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import com.anyremote.app.core.AppModel

/// 画质: what the stream asks of the computer. The ids are the iPhone app's.
enum class StreamQuality(val id: String, val title: String, val detail: String, val fps: Long, val maxWidth: Long, val quality: Long, val adaptive: Boolean) {
    AUTO("auto", "自动", "按网络快慢自动调整", 60, 2880, 84, true),
    HD("hd", "最清晰", "小字也清楚，流量最多", 60, 3840, 90, false),
    SMOOTH("smooth", "流畅", "优先保证不卡", 60, 1920, 72, true),
    SAVER("saver", "省流量", "画面粗一些，流量最少", 15, 1280, 52, false);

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

/// 画质 in 操作.
@Composable
internal fun RowScope.QualityTile(now: StreamQuality, pick: (StreamQuality) -> Unit) {
    var menu by remember { mutableStateOf(false) }
    Box(Modifier.weight(1f)) {
        Row { PanelTile(Icons.Outlined.HighQuality, "画质", description = "画质：${now.title}") { menu = true } }
        QualityMenu(menu, now, { menu = false }, pick)
    }
}

/// 声音 in 操作: the computer's sound, on or off.
@Composable
internal fun RowScope.SoundTile(model: AppModel) {
    val sound = model.sound
    PanelTile(if (sound.on) Icons.AutoMirrored.Outlined.VolumeUp else Icons.AutoMirrored.Outlined.VolumeOff, "声音", on = sound.on) { sound.turn(!sound.on) }
}
