package com.anyremote.app.ui

import android.content.SharedPreferences
import androidx.compose.foundation.layout.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Modifier
import androidx.compose.ui.Alignment
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import com.anyremote.app.core.DesktopSession
import com.anyremote.app.core.say
import com.anyremote.app.stream.DesktopShape
import com.anyremote.app.stream.PortraitMode
import com.anyremote.app.stream.ScreenRoom
import com.anyremote.app.stream.ScreenSize
import com.anyremote.app.stream.Segments
import com.anyremote.app.stream.SizeDialog
import kotlinx.coroutines.delay

internal class DesktopDisplay(val session: DesktopSession, private val prefs: SharedPreferences) {
    private val key = "desktopDisplay.${session.host.id}."
    var mode by mutableStateOf(PortraitMode.of(prefs.getString(key + "mode", null), PortraitMode.FIT_WIDTH))
    var room by mutableStateOf(ScreenRoom.of(prefs.getString(key + "room", null)))
    var size by mutableStateOf(ScreenSize.of(prefs.getString(key + "size", null)))
    var orientationPref by mutableStateOf(if (prefs.contains(key + "turned")) prefs.getBoolean(key + "turned", false) else null)
    var status by mutableStateOf("")
    var retry by mutableIntStateOf(0)
    val fallback get() = session.host.kind == "vnc" && mode == PortraitMode.REFLOW &&
        (status == "unsupported" || status == "denied" || status == "timeout")

    fun target(width: Int, height: Int): Pair<Int, Int> {
        val (w, h) = when (mode) {
            PortraitMode.FIT_WIDTH -> return 0 to 0
            PortraitMode.REFLOW -> room.screen(width, height)
            PortraitMode.CUSTOM -> size.width to size.height
        }
        return (if (session.host.kind == "rdp") w and -4 else w) to h
    }

    fun save() {
        val edit = prefs.edit().putString(key + "mode", mode.name).putString(key + "room", room.id)
            .putString(key + "size", size.saved)
        val orient = orientationPref
        if (orient != null) edit.putBoolean(key + "turned", orient)
        edit.apply()
    }
}

@Composable
internal fun rememberDisplay(s: DesktopSession, prefs: SharedPreferences, box: IntSize, obscured: Boolean): DesktopDisplay {
    val display = remember(s) { DesktopDisplay(s, prefs) }
    val config = LocalConfiguration.current
    val density = LocalDensity.current.density
    LaunchedEffect(s) {
        s.startOnce(display.target((config.screenWidthDp * density).toInt(), ((config.screenHeightDp - 60) * density).toInt()))
    }
    var shape by remember { mutableStateOf(DesktopShape()) }
    LaunchedEffect(box, obscured, s.phase) {
        if (!obscured && s.phase == DesktopSession.Phase.CONNECTED) shape = shape.next(box.width, box.height)
    }
    LaunchedEffect(s.phase, box.width, display.mode, display.room, display.size, shape, display.retry) {
        if (s.phase != DesktopSession.Phase.CONNECTED || box.width == 0) return@LaunchedEffect
        if (shape.width == 0 || shape.width != box.width && obscured) return@LaunchedEffect
        val target = display.target(shape.width, shape.height)
        s.requested = target
        display.save()
        display.status = "pending"
        delay(350)
        display.status = s.resize(target)
    }
    return display
}

@Composable
internal fun DesktopDisplayPanel(d: DesktopDisplay, scale: Float, fill: Float, zoom: (Float) -> Unit, close: () -> Unit) {
    var edit by remember { mutableStateOf(false) }
    var sizes by remember { mutableStateOf(false) }
    val rdp = d.session.host.kind == "rdp"
    if (edit) SizeDialog(d.size, { edit = false }) { d.size = it; edit = false }
    Row(verticalAlignment = Alignment.CenterVertically) {
        Text(say("屏幕", "Screen"), Modifier.weight(1f).padding(start = 6.dp), style = MaterialTheme.typography.titleMedium)
        TextButton(close) { Text(say("完成", "Done")) }
    }
    Segments(PortraitMode.entries, d.mode, {
        when (it) {
            PortraitMode.REFLOW -> say("跟随手机", "Phone")
            PortraitMode.FIT_WIDTH -> say("跟随被控端", "Host")
            PortraitMode.CUSTOM -> say("自定义", "Custom")
        }
    }) { d.mode = it }
    when (d.mode) {
        PortraitMode.REFLOW -> if (!d.fallback) Segments(ScreenRoom.entries, d.room, {
            say(it.title, listOf("Large", "Medium", "Wide")[it.ordinal])
        }) { d.room = it }
        PortraitMode.CUSTOM -> Row(verticalAlignment = Alignment.CenterVertically) {
            Text(say("分辨率", "Resolution"), Modifier.weight(1f).padding(start = 6.dp))
            Box {
                TextButton({ sizes = true }) { Text(d.size.title + "  ▾") }
                DropdownMenu(expanded = sizes, onDismissRequest = { sizes = false }) {
                    ScreenSize.COMMON.forEach { preset ->
                        DropdownMenuItem(text = { Text((if (d.size == preset) "✓  " else "") + preset.title) },
                            onClick = { d.size = preset; sizes = false })
                    }
                    DropdownMenuItem(text = { Text(say("输入宽高…", "Enter size…")) },
                        onClick = { sizes = false; edit = true })
                }
            }
        }
        PortraitMode.FIT_WIDTH -> Unit
    }
    val message = when (d.status) {
        "ok" -> if (d.mode == PortraitMode.FIT_WIDTH) {
            if (rdp) say("保留当前会话分辨率", "Keep the session resolution")
            else say("使用服务器的桌面大小", "Use the server desktop size")
        } else d.session.requested.let { (w, h) -> say("已应用", "Applied") + " · $w × $h" }
        "pending" -> say("正在调整分辨率…", "Adjusting resolution…")
        "unsupported" -> if (rdp) say("此服务器需重新连接才能调整分辨率。", "Reconnect to request the new size.")
            else say("此 VNC 桌面未提供分辨率调整。", "This VNC desktop does not offer resizing.")
        "denied" -> say("服务器未接受该分辨率。", "Resolution request declined.")
        "timeout" -> say("服务器未确认分辨率。", "Resolution not confirmed.")
        "invalid" -> say("尺寸超出范围。", "Size out of range.")
        else -> ""
    }
    Row(verticalAlignment = Alignment.CenterVertically) {
        val help = if (!d.fallback) "" else if (scale > 1.01f)
            say("仅在手机上放大，单指滑动查看边缘。", " Zoomed locally. Swipe to pan.")
        else say("可在下方选择铺满。", " Choose Fill below.")
        Text(message + help, Modifier.weight(1f).padding(horizontal = 6.dp),
            style = MaterialTheme.typography.bodySmall, color = Color.White.copy(alpha = 0.8f))
        if (d.status in listOf("unsupported", "denied", "timeout")) {
            if (rdp) TextButton({ close(); d.session.connect() }) { Text(say("重新连接并应用", "Reconnect and apply")) }
            else TextButton({ d.retry++ }) { Text(say("重试", "Retry")) }
        }
    }
    HorizontalDivider()
    val isLandscape = LocalConfiguration.current.run { screenWidthDp > screenHeightDp }
    val landscapeSelected = d.orientationPref ?: isLandscape
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        Text(say("方向", "Orientation"), Modifier.padding(start = 6.dp))
        Box(Modifier.weight(1f)) {
            Segments(listOf(false, true), landscapeSelected, {
                if (it) say("横", "Landscape") else say("竖", "Portrait")
            }) {
                if (it != landscapeSelected) {
                    d.orientationPref = it
                    d.save()
                }
            }
        }
    }
    Text(say("本地缩放", "Local zoom"), Modifier.padding(start = 6.dp))
    val levels = listOf(1f, fill, 1.5f, 2f)
    Segments(levels.indices.toList(), levels.indexOf(scale), {
        when (it) {
            0 -> say("适应", "Fit")
            1 -> say("铺满", "Fill")
            else -> "${(levels[it] * 100).toInt()}%"
        }
    }) { zoom(levels[it]); close() }
}
