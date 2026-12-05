package com.anyremote.app.stream

import android.content.Context
import android.graphics.Bitmap
import android.view.SurfaceHolder
import android.view.SurfaceView
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.calculatePan
import androidx.compose.foundation.gestures.calculateZoom
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.requiredSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.ArrowUpward
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.outlined.StayCurrentPortrait
import androidx.compose.material.icons.outlined.SwapHoriz
import androidx.compose.material.icons.outlined.ViewColumn
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material.icons.outlined.Keyboard
import androidx.compose.material.icons.outlined.KeyboardHide
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.FilledIconButton
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.FilledTonalIconButton
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.positionChange
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.LocalViewConfiguration
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import com.anyremote.app.core.AppModel
import com.anyremote.app.core.StreamTarget
import com.anyremote.app.ui.permissionsMissing
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import kotlinx.coroutines.delay
import kotlin.math.abs

/// One window (or the whole screen) of the computer, full screen: tap to click, drag to scroll,
/// pinch to zoom, hold for a right click, and a row of keys with a keyboard for typing.
@Composable
fun StreamScreen(model: AppModel, target: StreamTarget) {
    val core = model.core
    val haptic = LocalHapticFeedback.current
    var videoSize by remember(target.windowId) { mutableStateOf(IntSize.Zero) }
    var jpeg by remember(target.windowId) { mutableStateOf<Bitmap?>(null) }
    var typing by remember { mutableStateOf(false) }
    var text by remember { mutableStateOf("") }
    val focus = remember { FocusRequester() }
    var scale by remember(target.windowId) { mutableFloatStateOf(1f) }
    var offset by remember(target.windowId) { mutableStateOf(Offset.Zero) }
    var boxSize by remember { mutableStateOf(IntSize.Zero) }
    val touchSlop = LocalViewConfiguration.current.touchSlop
    val density = LocalDensity.current
    val prefs = LocalContext.current.getSharedPreferences("anyremote", Context.MODE_PRIVATE)
    val isDesktop = target.appId.isEmpty()
    val modeKey = if (isDesktop) "desktopMode" else "portraitMode"
    var mode by remember(target.windowId) {
        val m = PortraitMode.of(prefs.getString(modeKey, null), if (isDesktop) PortraitMode.FIT_WIDTH else PortraitMode.REFLOW)
        mutableStateOf(if (isDesktop && m == PortraitMode.REFLOW) PortraitMode.FIT_WIDTH else m)
    }
    var modeMenu by remember { mutableStateOf(false) }
    // The space the picture has with the keyboard down: reflow shapes the window like it.
    var viewport by remember { mutableStateOf(IntSize.Zero) }
    var resized by remember(target.windowId) { mutableStateOf(false) }

    val decoder = remember(target.windowId) {
        VideoDecoder(
            onSize = { w, h -> if (w > 0 && h > 0) videoSize = IntSize(w, h) },
            onJpeg = { jpeg = it },
            onBroken = { core?.requestWindowKeyframe(target.windowId) },
        )
    }
    val input = remember(target.windowId) { InputSender(model, target.windowId) }

    DisposableEffect(target.windowId) {
        core?.setWindowSink(target.windowId, decoder)
        core?.setStreamCodec(VideoDecoder.preferredCodec())
        core?.startStream(target.windowId, 60, 2880, 84, true)
        onDispose {
            core?.setWindowSink(target.windowId, null)
            core?.stopStream()
            decoder.close()
        }
    }
    // Reflow resized the window on the computer: it goes back when the phone leaves it.
    DisposableEffect(target.windowId) {
        onDispose { if (resized) model.restoreWindow(target.windowId) }
    }
    // The computer went away: back to the list.
    LaunchedEffect(model.connection.phase) {
        if (model.connection.phase == "failed" || model.connection.phase == "idle") model.streaming = null
    }

    // Reflow: the window becomes 500 points wide and as tall as the phone's picture area in
    // proportion. Apps that won't go that narrow keep their width and get taller instead.
    LaunchedEffect(target.windowId, mode, viewport) {
        if (mode != PortraitMode.REFLOW) {
            if (resized) {
                model.restoreWindow(target.windowId)
                resized = false
            }
            return@LaunchedEffect
        }
        if (viewport.width <= 0 || viewport.height <= 0) return@LaunchedEffect
        val want = viewport.width.toDouble() / viewport.height
        val w = 500.0
        val h = (w / want).coerceIn(600.0, 1200.0)
        val before = model.liveWindow(target.windowId)?.bounds
        model.resize(target.windowId, w, Math.round(h).toDouble())
        resized = true
        for (d in listOf(150L, 450L)) { delay(d); core?.updateStream(target.windowId, 60, 2880, 84, true) }
        // Once the computer reports the new size, see whether the app let it go that narrow.
        repeat(6) {
            delay(800)
            val b = model.liveWindow(target.windowId)?.bounds ?: return@LaunchedEffect
            if (before != null && abs(b.width - before.width) < 2 && abs(b.height - before.height) < 2) {
                model.refreshState()
                return@repeat
            }
            if (b.width > 0 && b.height > 0 && b.width <= 1100 && b.width / b.height > want * 1.04) {
                model.resize(target.windowId, Math.round(b.width).toDouble(), Math.round(b.width / want).toDouble())
                for (d in listOf(150L, 450L)) { delay(d); core?.updateStream(target.windowId, 60, 2880, 84, true) }
            }
            return@LaunchedEffect
        }
    }

    // Where the picture sits before zooming, in pixels: what each mode makes of the screen.
    val base: IntSize = run {
        val vw = videoSize.width.takeIf { it > 0 } ?: 1600
        val vh = videoSize.height.takeIf { it > 0 } ?: 1000
        if (boxSize.width == 0 || boxSize.height == 0) return@run IntSize.Zero
        val bw = boxSize.width.toFloat()
        val bh = boxSize.height.toFloat()
        val fit = minOf(bw / vw, bh / vh)
        val k = when (mode) {
            PortraitMode.COLUMNS -> maxOf(fit, bh / vh)
            PortraitMode.FIT_WIDTH -> bw / vw
            // Shaped like the screen: fill it. Still another shape (a minimum width): show all.
            PortraitMode.REFLOW -> if (abs((vw.toFloat() / vh) / (bw / bh) - 1f) < 0.06f) maxOf(bw / vw, bh / vh) else fit
        }
        IntSize((vw * k).toInt(), (vh * k).toInt())
    }

    // Keeps the picture over the screen when it's bigger than it.
    fun clamp(o: Offset, s: Float): Offset {
        val mx = maxOf(0f, (base.width * s - boxSize.width) / 2f)
        val my = maxOf(0f, (base.height * s - boxSize.height) / 2f)
        return Offset(o.x.coerceIn(-mx, mx), o.y.coerceIn(-my, my))
    }

    // A new mode or picture shape: start from the whole, columns from the left edge.
    LaunchedEffect(mode, base) {
        scale = 1f
        offset = if (mode == PortraitMode.COLUMNS) clamp(Offset(Float.MAX_VALUE, 0f), 1f) else Offset.Zero
    }

    // Where a point of the screen box falls on the picture, 0–1 each way.
    fun relative(p: Offset): Offset? {
        if (base.width == 0 || boxSize.width == 0) return null
        val cx = boxSize.width / 2f
        val cy = boxSize.height / 2f
        val x = (p.x - cx - offset.x) / scale + base.width / 2f
        val y = (p.y - cy - offset.y) / scale + base.height / 2f
        val rx = x / base.width
        val ry = y / base.height
        return if (rx in 0f..1f && ry in 0f..1f) Offset(rx, ry) else null
    }

    Box(Modifier.fillMaxSize().background(Color.Black)) {
        Column(Modifier.fillMaxSize()) {
            model.snapshot?.host?.takeIf { permissionsMissing(it) }?.let {
                com.anyremote.app.ui.PermissionBanner(it, Modifier.statusBarsPadding().padding(start = 12.dp, end = 12.dp, top = 8.dp), compact = true)
            }
            // The picture.
            Box(
                contentAlignment = Alignment.Center,
                modifier = Modifier
                    .weight(1f)
                    .fillMaxWidth()
                    .statusBarsPadding()
                    .clipToBounds()
                    .onSizeChanged {
                        boxSize = it
                        if (!typing) {
                            val old = viewport
                            val changed = old.width == 0 || abs(it.height.toFloat() / it.width - old.height.toFloat() / old.width) / (old.height.toFloat() / old.width) > 0.03f
                            if (changed) viewport = it
                        }
                    }
                    .pointerInput(target.windowId) {
                        detectTapGestures(
                            onTap = { p -> relative(p)?.let { input.click(it, 0) } },
                            onLongPress = { p ->
                                relative(p)?.let {
                                    haptic.performHapticFeedback(HapticFeedbackType.LongPress)
                                    input.click(it, 1)
                                }
                            },
                        )
                    }
                    .pointerInput(target.windowId) {
                        // One finger scrolls the computer's window; two pinch and move the picture.
                        awaitEachGesture {
                            val down = awaitFirstDown(requireUnconsumed = false)
                            var moved = 0f
                            var scrolling = false
                            var panning = false
                            while (true) {
                                val ev = awaitPointerEvent()
                                val pressed = ev.changes.filter { it.pressed }
                                if (pressed.isEmpty()) break
                                if (pressed.size >= 2) {
                                    val z = ev.calculateZoom()
                                    val pan = ev.calculatePan()
                                    val ns = (scale * z).coerceIn(1f, 5f)
                                    scale = ns
                                    offset = clamp(offset + pan, ns)
                                    ev.changes.forEach { it.consume() }
                                    scrolling = false
                                } else {
                                    val ch = pressed[0]
                                    val d = ch.positionChange()
                                    moved += abs(d.x) + abs(d.y)
                                    if (!scrolling && !panning && moved > touchSlop) {
                                        // Sideways across a picture wider than the screen moves it;
                                        // anything else scrolls the window on the computer.
                                        val wide = base.width * scale > boxSize.width + 1
                                        val tall = base.height * scale > boxSize.height + 1
                                        val total = ch.position - down.position
                                        panning = (wide && abs(total.x) > abs(total.y) * 1.2f) || (scale > 1f && tall)
                                        scrolling = !panning
                                    }
                                    if (panning) {
                                        offset = clamp(offset + d, scale)
                                        ch.consume()
                                    }
                                    if (scrolling) {
                                        val at = relative(down.position) ?: Offset(0.5f, 0.5f)
                                        // Screen pixels to the window's points.
                                        val winH = (model.liveWindow(target.windowId)?.bounds?.height ?: target.bounds.height).toFloat()
                                        val ptsPerPx = if (base.height > 0 && winH > 0) winH / (base.height * scale) else 1f
                                        input.scroll(at, d.x * ptsPerPx, d.y * ptsPerPx)
                                        ch.consume()
                                    }
                                }
                            }
                        }
                    },
            ) {
                Box(
                    Modifier
                        .requiredSize(with(density) { base.width.toDp() }, with(density) { base.height.toDp() })
                        .graphicsLayer {
                            scaleX = scale
                            scaleY = scale
                            translationX = offset.x
                            translationY = offset.y
                        },
                ) {
                    AndroidView(
                        factory = { ctx ->
                            SurfaceView(ctx).apply {
                                holder.addCallback(object : SurfaceHolder.Callback {
                                    override fun surfaceCreated(h: SurfaceHolder) = decoder.attach(h.surface)
                                    override fun surfaceChanged(h: SurfaceHolder, f: Int, w: Int, hh: Int) {}
                                    override fun surfaceDestroyed(h: SurfaceHolder) = decoder.attach(null)
                                })
                            }
                        },
                        modifier = Modifier.fillMaxSize(),
                    )
                    jpeg?.let { Image(it.asImageBitmap(), null, Modifier.fillMaxSize()) }
                }
                // The window's name, small, over the top of the picture.
                Text(
                    target.title, color = Color.White.copy(alpha = 0.85f), maxLines = 1, overflow = TextOverflow.Ellipsis,
                    style = MaterialTheme.typography.labelMedium,
                    modifier = Modifier
                                .align(Alignment.TopCenter)
                                .padding(top = 6.dp)
                                .background(Color.Black.copy(alpha = 0.55f), RoundedCornerShape(50))
                                .padding(horizontal = 10.dp, vertical = 3.dp),
                )
                if (videoSize == IntSize.Zero && jpeg == null) {
                    CircularProgressIndicator(color = Color.White.copy(alpha = 0.7f))
                }
            }

            // Keys, typing, and leaving.
            Column(Modifier.fillMaxWidth().background(Color(0xFF111113)).navigationBarsPadding().imePadding()) {
                if (typing) {
                    LaunchedEffect(Unit) { focus.requestFocus() }
                    OutlinedTextField(
                        value = text,
                        onValueChange = { text = it },
                        placeholder = { Text("输入要发到电脑上的文字") },
                        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
                        keyboardActions = KeyboardActions(onSend = {
                            input.type(text, submit = true)
                            text = ""
                        }),
                        singleLine = false,
                        maxLines = 4,
                        modifier = Modifier.fillMaxWidth().padding(start = 12.dp, end = 12.dp, top = 8.dp).focusRequester(focus),
                    )
                }
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    modifier = Modifier.fillMaxWidth().padding(horizontal = 8.dp, vertical = 8.dp),
                ) {
                    FilledTonalIconButton(onClick = { model.streaming = null }) {
                        Icon(Icons.AutoMirrored.Filled.ArrowBack, if (resized) "返回并还原窗口" else "返回")
                    }
                    Box {
                        FilledTonalIconButton(onClick = { modeMenu = true }) {
                            Icon(
                                when (mode) {
                                    PortraitMode.REFLOW -> Icons.Outlined.StayCurrentPortrait
                                    PortraitMode.COLUMNS -> Icons.Outlined.ViewColumn
                                    PortraitMode.FIT_WIDTH -> Icons.Outlined.SwapHoriz
                                },
                                "显示方式：${mode.title}",
                            )
                        }
                        DropdownMenu(expanded = modeMenu, onDismissRequest = { modeMenu = false }) {
                            PortraitMode.entries.filter { !isDesktop || it != PortraitMode.REFLOW }.forEach { m ->
                                DropdownMenuItem(
                                    text = {
                                        Column {
                                            Text(m.title)
                                            Text(m.detail, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                        }
                                    },
                                    trailingIcon = { if (m == mode) Icon(Icons.Filled.Check, null) },
                                    onClick = {
                                        modeMenu = false
                                        mode = m
                                        prefs.edit().putString(modeKey, m.name).apply()
                                    },
                                )
                            }
                        }
                    }
                    Row(
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                        modifier = Modifier.weight(1f).horizontalScroll(rememberScrollState()).padding(horizontal = 6.dp),
                    ) {
                        KEYS.forEach { (label, key, mods) ->
                            FilledTonalButton(
                                onClick = {
                                    haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                    input.key(key, mods)
                                },
                                contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 12.dp),
                                modifier = Modifier.height(38.dp),
                            ) { Text(label) }
                        }
                    }
                    FilledTonalIconButton(onClick = { typing = !typing }) {
                        Icon(if (typing) Icons.Outlined.KeyboardHide else Icons.Outlined.Keyboard, if (typing) "收起键盘" else "打字")
                    }
                    FilledIconButton(onClick = {
                        if (typing && text.isNotEmpty()) {
                            input.type(text, submit = true)
                            text = ""
                        } else {
                            input.key("enter", emptyList())
                        }
                    }) { Icon(Icons.Filled.ArrowUpward, "回车") }
                }
            }
        }

    }
}

private val KEYS = listOf(
    Triple("esc", "escape", emptyList()),
    Triple("tab", "tab", emptyList()),
    Triple("⌫", "backspace", emptyList()),
    Triple("←", "left", emptyList()),
    Triple("↑", "up", emptyList()),
    Triple("↓", "down", emptyList()),
    Triple("→", "right", emptyList()),
    Triple("⌘↩", "enter", listOf("cmd")),
    Triple("⌘C", "c", listOf("cmd")),
    Triple("⌘V", "v", listOf("cmd")),
    Triple("⌘Z", "z", listOf("cmd")),
    Triple("⌘A", "a", listOf("cmd")),
    Triple("^C", "c", listOf("ctrl")),
)

/// Clicks, scrolls, keys and text for one window, as the core's input events.
private class InputSender(private val model: AppModel, private val windowId: Long) {
    private var lastClick = 0L
    private var lastPoint = Offset.Zero
    private var clicks = 0

    private fun send(ev: JsonObject) {
        val withId = JsonObject(ev + ("window_id" to JsonPrimitive(windowId)))
        model.core?.sendInput(withId.toString())
    }

    /// A click, counting quick repeats as double and triple clicks.
    fun click(p: Offset, button: Int) {
        val now = System.currentTimeMillis()
        clicks = if (button == 0 && now - lastClick < 350 && (p - lastPoint).getDistance() < 0.03f) minOf(clicks + 1, 3) else 1
        lastClick = now
        lastPoint = p
        for (kind in listOf("mouse_down", "mouse_up")) {
            send(buildJsonObject {
                put("kind", kind); put("rx", p.x); put("ry", p.y); put("button", button); put("click_count", clicks)
            })
        }
    }

    /// Finger moved by (dx, dy) window points: dragging down shows what's above.
    private var restX = 0f
    private var restY = 0f

    fun scroll(p: Offset, dx: Float, dy: Float) {
        // Whole points only; what's left over adds to the next move, so a slow drag still scrolls.
        restX += dx
        restY += dy
        val sx = Math.round(restX)
        val sy = Math.round(restY)
        if (sx == 0 && sy == 0) return
        restX -= sx
        restY -= sy
        send(buildJsonObject {
            put("kind", "mouse_scroll"); put("rx", p.x); put("ry", p.y)
            put("delta_x", sx.toDouble()); put("delta_y", sy.toDouble())
        })
    }

    fun key(name: String, modifiers: List<String>) {
        send(buildJsonObject {
            put("kind", "key_shortcut"); put("key", name)
            putJsonArray("modifiers") { modifiers.forEach { add(JsonPrimitive(it)) } }
        })
    }

    fun type(text: String, submit: Boolean) {
        val t = text.trimEnd('\n')
        if (t.isEmpty() && !submit) return
        send(buildJsonObject {
            put("kind", "ime_text"); put("text", t); put("submit", if (submit) "enter" else "")
        })
    }
}
