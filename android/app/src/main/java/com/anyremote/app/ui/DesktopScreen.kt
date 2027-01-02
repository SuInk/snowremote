package com.anyremote.app.ui

import android.content.Context
import androidx.activity.compose.BackHandler
import androidx.lifecycle.compose.LifecycleResumeEffect
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.focusable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.graphics.graphicsLayer
import com.anyremote.app.core.say
import com.anyremote.app.stream.PictureTransform
import com.anyremote.app.stream.ScrollRest
import com.anyremote.app.stream.TwoFingers
import com.anyremote.app.stream.TwoTouches
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.outlined.Key
import androidx.compose.material.icons.outlined.LockOpen
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.key
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.testTag
import kotlinx.coroutines.delay
import com.anyremote.app.stream.NoExtractIme
import com.anyremote.app.stream.PhysicalKeyState
import com.anyremote.app.stream.PictureAndBar
import com.anyremote.app.stream.SyncStreamSystemBars
import com.anyremote.app.stream.findActivity
import com.anyremote.app.stream.landscapeSafeArea
import com.anyremote.app.stream.SyncStreamOrientation
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.TextFieldValue
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import com.anyremote.app.core.AppModel
import com.anyremote.app.core.DesktopSession
import com.anyremote.app.stream.CaretPad
import com.anyremote.app.stream.ControlMode
import com.anyremote.app.stream.JoystickAction
import com.anyremote.app.stream.JoystickOverlay
import com.anyremote.app.stream.JoystickSpeed
import com.anyremote.app.stream.LeftStickKeys
import com.anyremote.app.stream.ScreenDrag
import com.anyremote.app.stream.Segments
import com.anyremote.app.stream.StreamKey
import androidx.compose.foundation.Canvas
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.translate
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray

private enum class DesktopPanel { MOUSE, KEYS }

/// A VNC or RDP server's whole screen on black: tap to click, hold for a right click,
/// swipe to pan when magnified (hold first to drag remotely),
/// and a row of keys with the keyboard for typing. Leaving it ends the connection.
@Composable
fun DesktopScreen(model: AppModel, s: DesktopSession) {
    // Never carry an IME composition, pressed modifier or viewport into a reconnect.
    key(s.attempt) { DesktopContent(model, s) }
}

@Composable
private fun DesktopContent(model: AppModel, s: DesktopSession) {
    BackHandler { model.ssh.close() }
    val attempt = s.attempt
    var manualUnlock by remember { mutableStateOf(false) }
    LifecycleResumeEffect(attempt) {
        attempt.resume()
        onPauseOrDispose {
            attempt.pause()
            manualUnlock = false
        }
    }
    val h = s.host
    val ctx = LocalContext.current
    val prefs = remember(ctx) { ctx.getSharedPreferences("anyremote_ui", Context.MODE_PRIVATE) }
    val autoUnlockKey = "desktopAutoUnlock:${h.id}"
    var autoUnlock by remember(h.id) { mutableStateOf(prefs.getBoolean(autoUnlockKey, false)) }
    var dragging by remember(s) { mutableStateOf(false) }
    var showUnlockPrompt by remember(s) { mutableStateOf(false) }
    var keyMenu by remember { mutableStateOf(false) }
    var passwordNotice by remember { mutableStateOf<String?>(null) }
    var typing by remember(attempt) { mutableStateOf(false) }
    var bar by remember { mutableStateOf(DeskTool.layout(prefs.getString(DeskTool.KEY, "").orEmpty())) }
    var panel by remember { mutableStateOf<DesktopPanel?>(null) }
    var command by remember { mutableStateOf(false) }
    var controlMode by remember { mutableStateOf(ControlMode.loadRemoteDesktop(prefs)) }
    var joystickAction by remember { mutableStateOf(JoystickAction.load(prefs)) }
    var leftStickKeys by remember { mutableStateOf(LeftStickKeys.load(prefs)) }
    var joystickSpeed by remember { mutableStateOf(JoystickSpeed.load(prefs)) }
    var cursor by remember(s) { mutableStateOf(Offset(0.5f, 0.5f)) }
    var lastCursor by remember(s) { mutableStateOf<Offset?>(null) }
    val scrollWheel = remember(s) { ScrollRest() }
    val blank = remember { TextFieldValue(CaretPad.blank, TextRange(CaretPad.SIDE)) }
    var field by remember { mutableStateOf(blank) }
    val text = remember(field.text) { CaretPad.strip(field.text) }
    val focus = remember { FocusRequester() }
    val screenFocus = remember { FocusRequester() }
    val physicalKeys = remember { PhysicalKeyState() }
    val ime = WindowInsets.ime
    val screenDensity = LocalDensity.current
    val imeUp by remember(ime, screenDensity) { derivedStateOf { ime.getBottom(screenDensity) > 0 } }
    var box by remember { mutableStateOf(IntSize.Zero) }
    val display = rememberDisplay(s, prefs, box, imeUp || panel != null)
    SyncStreamOrientation(display.orientationPref)
    val isLandscape = LocalConfiguration.current.run { screenWidthDp > screenHeightDp }
    val inMultiWindow = ctx.findActivity()?.isInMultiWindowMode == true
    SyncStreamSystemBars(isLandscape && !inMultiWindow)
    val sideBar = isLandscape && s.phase == DesktopSession.Phase.CONNECTED && !imeUp && panel == null
    val frame = s.frame
    val dimensions = frame?.let { IntSize(it.width, it.height) } ?: IntSize.Zero
    val picture = PictureTransform.fit(box, dimensions)
    var transform by remember(s, dimensions) { mutableStateOf(PictureTransform()) }
    val fill = PictureTransform.fillScale(box, picture)
    // Only the phone view changes on fixed-size VNC servers. Keep manual pinch
    // and zoom until the next mode change, rotation or new framebuffer.
    LaunchedEffect(display.mode, display.fallback, dimensions, box.width) {
        if (display.fallback) transform = PictureTransform(fill)
        else if (display.status != "pending") transform = PictureTransform()
    }
    // Opening the keyboard or a toolbar changes the available height, not the remote frame.
    LaunchedEffect(box, dimensions) {
        transform = transform.change(box, picture, Offset.Zero, Offset.Zero, 1f)
    }
    val desktopOS = remember(h.kind, h.user) {
        if (h.kind == "rdp") "windows" else if (h.user.isEmpty()) "linux" else "darwin"
    }
    fun mapMods(mods: List<String>): List<String> =
        mods.map { if (it == "cmd" && StreamKey.pc(desktopOS)) "ctrl" else it }

    LaunchedEffect(typing) { if (typing) panel = null }
    LaunchedEffect(panel, typing) { if (panel != DesktopPanel.KEYS && !typing) command = false }

    fun fillPassword(submit: Boolean, automatic: Boolean = false, manual: String? = null) {
        if (dragging || !attempt.beginPassword(automatic)) return
        showUnlockPrompt = false
        s.typePassword(submit, manual) { sent ->
            passwordNotice = when {
                !sent -> say("密码发送失败", "Could not send password")
                submit -> say("已发送密码和回车", "Sent password and Enter")
                else -> say("已发送密码", "Sent password")
            }
        }
    }

    LaunchedEffect(passwordNotice) {
        if (passwordNotice != null) {
            delay(2000)
            passwordNotice = null
        }
    }

    LaunchedEffect(s, s.phase, s.hasPassword, frame != null) {
        if (s.phase != DesktopSession.Phase.CONNECTED || frame == null) {
            showUnlockPrompt = false
        } else if (h.kind == "vnc" && s.hasPassword) {
            if (autoUnlock) {
                delay(1200)
                if (autoUnlock && s.phase == DesktopSession.Phase.CONNECTED) fillPassword(true, automatic = true)
            } else {
                showUnlockPrompt = true
                delay(10_000)
                showUnlockPrompt = false
            }
        }
    }

    fun send(kind: String, at: Offset? = null, button: Int = 0, key: String = "", mods: List<String> = emptyList(), txt: String = "", dx: Double = 0.0, dy: Double = 0.0, repeat: Boolean? = null) {
        if (attempt !== s.attempt) return
        attempt.cancelAutoUnlock()
        if (at != null && kind != "mouse_scroll") {
            lastCursor = at
            cursor = at
        }
        val effectiveMods = if (mods.isNotEmpty()) mods else if (kind == "mouse_down" || kind == "mouse_scroll") physicalKeys.activeModifiers() else emptyList()
        val ev = buildJsonObject {
            put("kind", kind)
            if (at != null) {
                put("rx", at.x.toDouble())
                put("ry", at.y.toDouble())
            }
            if (dx != 0.0) put("delta_x", dx)
            if (button != 0) put("button", button)
            if (key.isNotEmpty()) put("key", key)
            if (repeat != null) put("repeat", repeat)
            if (effectiveMods.isNotEmpty()) putJsonArray("modifiers") { effectiveMods.forEach { add(kotlinx.serialization.json.JsonPrimitive(it)) } }
            if (txt.isNotEmpty()) put("text", txt)
            if (dy != 0.0) put("delta_y", dy)
        }
        s.input(ev.toString())
    }

    fun sendDesktopKey(name: String, mods: List<String> = emptyList()) {
        val m = if (command) StreamKey.held(mods) else mods
        if (command) command = false
        send("key_shortcut", key = name, mods = mapMods(m))
    }

    fun sendDesktopKeyHold(name: String, down: Boolean, isRepeat: Boolean = false) {
        send(if (down) "key_down" else "key_up", key = name, repeat = if (down) isRepeat else null)
    }

    DisposableEffect(s) {
        onDispose { physicalKeys.releaseAll(::sendDesktopKeyHold) }
    }
    LaunchedEffect(model.active, s.phase) {
        if (!model.active || s.phase != DesktopSession.Phase.CONNECTED) {
            physicalKeys.releaseAll(::sendDesktopKeyHold)
        }
    }
    LaunchedEffect(typing, panel, s.phase) {
        if (typing && s.phase == DesktopSession.Phase.CONNECTED) runCatching { focus.requestFocus() }
        else if (!typing && panel == null && s.phase == DesktopSession.Phase.CONNECTED) runCatching { screenFocus.requestFocus() }
    }
    fun handlePhysicalKey(e: androidx.compose.ui.input.key.KeyEvent): Boolean {
        if (s.phase != DesktopSession.Phase.CONNECTED) return false
        return physicalKeys.handle(
            key = e.key,
            type = e.type,
            typing = typing,
            hasComposingText = text.isNotEmpty(),
            onKeyHold = ::sendDesktopKeyHold,
            onShortcut = ::sendDesktopKey,
        )
    }

    CompositionLocalProvider(LocalContentColor provides Color.White) {
        Box(
            Modifier
                .fillMaxSize()
                .background(Color.Black)
                .landscapeSafeArea(isLandscape, includeStatusBars = inMultiWindow)
                .then(if (isLandscape) Modifier else Modifier.statusBarsPadding())
                .navigationBarsPadding()
                .imePadding()
                .focusRequester(screenFocus)
                .focusable()
                .onPreviewKeyEvent(::handlePhysicalKey),
        ) {
            if (typing && s.phase == DesktopSession.Phase.CONNECTED) {
                // Direct typing matching iOS DesktopControls + DirectTyping: decoupled from the
                // bottom bar so external physical keyboards keep the landscape sideBar.
                NoExtractIme {
                    BasicTextField(
                        value = field,
                        onValueChange = { v ->
                            val now = CaretPad.strip(v.text)
                            val held = if (command && text.isEmpty()) StreamKey.typed(now) else null
                            when {
                                held != null -> {
                                    sendDesktopKey(held.name, held.modifiers)
                                    field = blank
                                }
                                now.isNotEmpty() && v.composition != null -> field = v
                                now.isNotEmpty() -> {
                                    val submit = now.endsWith("\n")
                                    val body = now.trimEnd('\n')
                                    if (body.isNotEmpty()) send("ime_text", txt = body)
                                    if (submit) sendDesktopKey("enter")
                                    field = blank
                                }
                                text.isNotEmpty() -> field = blank
                                else -> {
                                    if (v.selection.collapsed) CaretPad.keys(field.text.length, field.selection.start, v.text.length, v.selection.start)
                                        .forEach { sendDesktopKey(it) }
                                    field = if (v.text.length != blank.text.length) blank else v
                                }
                            }
                        },
                        keyboardOptions = KeyboardOptions(autoCorrectEnabled = false, imeAction = ImeAction.Send),
                        keyboardActions = KeyboardActions(onSend = {
                            if (text.isNotEmpty()) send("ime_text", txt = text)
                            sendDesktopKey("enter")
                            field = blank
                        }),
                        singleLine = true,
                        modifier = Modifier
                            .size(1.dp)
                            .alpha(0f)
                            .focusRequester(focus)
                            .onPreviewKeyEvent(::handlePhysicalKey),
                    )
                }
            }
            Column(Modifier.fillMaxSize()) {
            if (s.phase != DesktopSession.Phase.CONNECTED) {
                Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(end = 12.dp, top = 2.dp, bottom = 2.dp)) {
                    IconButton(onClick = { model.ssh.close() }) { Icon(Icons.AutoMirrored.Filled.ArrowBack, "返回") }
                    Column(Modifier.weight(1f)) {
                        Text(h.displayTitle, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        val sub = when (s.phase) {
                            DesktopSession.Phase.CONNECTING, DesktopSession.Phase.CONNECTED -> h.summaryText
                            DesktopSession.Phase.CLOSED -> "连接已断开"
                            DesktopSession.Phase.FAILED -> "连接失败"
                        }
                        Text(sub, style = MaterialTheme.typography.bodySmall, color = Color(0xFFAAAAAA), maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                }
            }

            PictureAndBar(side = sideBar, over = false, modifier = Modifier.weight(1f).fillMaxWidth(), picture = {
            Box(
                Modifier
                    .fillMaxSize()
                    .testTag("desktop")
                    .clipToBounds()
                    .onSizeChanged { box = it },
            ) {
                if (frame != null) {
                    key(s.frameVersion) {
                        Image(frame.asImageBitmap(), say("远程桌面", "Remote desktop"), contentScale = ContentScale.Fit,
                            modifier = Modifier.fillMaxSize().graphicsLayer {
                                scaleX = transform.scale
                                scaleY = transform.scale
                                translationX = transform.offset.x
                                translationY = transform.offset.y
                            })
                    }
                }
                // Sibling gesture surface under overlays so two-thumb WASD wheel + right-hand trackpad
                // work simultaneously without pointer cross-talk.
                Box(
                    Modifier
                        .fillMaxSize()
                        .pointerInput(s, box, dimensions, controlMode, joystickAction) {
                            if (picture.width <= 0 || picture.height <= 0) return@pointerInput
                            val pointerMode = controlMode == ControlMode.MOUSE ||
                                (controlMode == ControlMode.JOYSTICK && joystickAction.usesTrackpadScreen)
                            val followMargin = 36.dp.toPx()
                            fun movePointer(next: Offset, isDragging: Boolean) {
                                cursor = next
                                lastCursor = next
                                send(if (isDragging) "mouse_drag" else "mouse_move", next)
                                transform = transform.followCursor(box, picture, next, followMargin)
                            }
                            fun click(point: Offset, button: Int) {
                                val at = if (pointerMode) cursor else (transform.relative(box, picture, point) ?: return)
                                send("mouse_down", at, button)
                                send("mouse_up", at, button)
                            }
                            awaitEachGesture {
                                val down = awaitFirstDown(requireUnconsumed = false)
                                if (down.isConsumed) return@awaitEachGesture
                                down.consume()
                                attempt.cancelAutoUnlock()
                                if (s.sendingPassword) return@awaitEachGesture
                                var panFrom: Offset? = null
                                var trackFrom: Offset? = if (pointerMode) down.position else null
                                var trackTime = down.uptimeMillis
                                var trackMoved = false
                                var drag: Offset? = null
                                var pair: TwoTouches? = null
                                var twoTap = true
                                val wheel = ScrollRest()
                                try {
                                    while (true) {
                                        val event = awaitPointerEvent()
                                        val pressed = event.changes.filter { it.pressed }
                                        event.changes.forEach { it.consume() }
                                        if (pressed.isEmpty()) {
                                            val elapsed = event.changes.first().uptimeMillis - down.uptimeMillis
                                            val two = pair
                                            if (two == null && drag == null && panFrom == null && !trackMoved) {
                                                click(down.position, if (elapsed >= viewConfiguration.longPressTimeoutMillis) 1 else 0)
                                            } else if (two != null && twoTap && elapsed < 500L) {
                                                click(two.middle, 1)
                                            }
                                            break
                                        }
                                        if (pressed.size >= 2) {
                                            drag?.let {
                                                send("mouse_up", it)
                                                dragging = false
                                                twoTap = false
                                                drag = null
                                            }
                                            if (panFrom != null || trackMoved || pressed.size > 2) twoTap = false
                                            panFrom = null
                                            trackFrom = null
                                            val two = pair?.takeIf { it.holds(pressed) }
                                                ?: TwoTouches(pressed, density).also { pair = it }
                                            two.feed(pressed)
                                            if (two.kind == null) continue
                                            twoTap = false
                                            if (two.kind == TwoFingers.Kind.PINCH || (!controlMode.scrollsAtCursor && transform.scale > 1.01f)) {
                                                transform = transform.change(box, picture, two.focus, two.pan, two.zoom)
                                            } else {
                                                val at = if (controlMode.scrollsAtCursor) cursor else (transform.relative(box, picture, two.middle) ?: continue)
                                                val motion = two.along(two.pan)
                                                val (x, y) = wheel.take(-motion.x / (48f * density), -motion.y / (48f * density))
                                                if (x != 0 || y != 0) send("mouse_scroll", at, dx = x.toDouble(), dy = y.toDouble())
                                            }
                                        } else if (pair != null) {
                                            val pos = pressed.first().position
                                            val previous = panFrom
                                            if (previous == null) {
                                                panFrom = pos
                                            } else if (!twoTap || (pos - previous).getDistance() > viewConfiguration.touchSlop) {
                                                twoTap = false
                                                transform = transform.continuePan(box, picture, previous, pos)
                                                panFrom = pos
                                            }
                                        } else if (pointerMode) {
                                            val finger = pressed.first()
                                            val pos = finger.position
                                            val prev = trackFrom ?: pos.also { trackFrom = it }
                                            if (!trackMoved && drag == null) {
                                                val held = finger.uptimeMillis - down.uptimeMillis >= viewConfiguration.longPressTimeoutMillis
                                                val dist = (pos - down.position).getDistance()
                                                if (dist <= viewConfiguration.touchSlop) {
                                                    if (held) {
                                                        dragging = true
                                                        drag = cursor
                                                        send("mouse_down", cursor)
                                                    }
                                                    continue
                                                }
                                                trackMoved = true
                                            }
                                            val dt = maxOf(1L, finger.uptimeMillis - trackTime) / 1000f
                                            val delta = pos - prev
                                            val speedDp = (delta.getDistance() / density) / dt
                                            trackFrom = pos
                                            trackTime = finger.uptimeMillis
                                            val next = Offset(
                                                ScreenDrag.trackpad(cursor.x, delta.x, picture.width * transform.scale, speedDp, transform.scale),
                                                ScreenDrag.trackpad(cursor.y, delta.y, picture.height * transform.scale, speedDp, transform.scale),
                                            )
                                            if (drag != null) drag = next
                                            movePointer(next, drag != null)
                                        } else {
                                            val finger = pressed.first()
                                            val pos = finger.position
                                            if (drag == null && panFrom == null) {
                                                if ((pos - down.position).getDistance() <= viewConfiguration.touchSlop) continue
                                                val held = finger.uptimeMillis - down.uptimeMillis >= viewConfiguration.longPressTimeoutMillis
                                                if (transform.panOnSwipe(held)) panFrom = down.position
                                            }
                                            val previous = panFrom
                                            if (previous != null) {
                                                transform = transform.continuePan(box, picture, previous, pos)
                                                panFrom = pos
                                                continue
                                            }
                                            if (drag == null) {
                                                val start = transform.relative(box, picture, down.position) ?: continue
                                                dragging = true
                                                send("mouse_down", start)
                                            }
                                            drag = transform.relative(box, picture, pos, clamp = true)
                                            send("mouse_drag", drag)
                                        }
                                    }
                                } finally {
                                    drag?.let { send("mouse_up", it) }
                                    dragging = false
                                }
                            }
                        },
                )
                if (frame != null) {
                    val showCursor = controlMode.scrollsAtCursor
                    if (showCursor && picture.width > 0f && picture.height > 0f) {
                        val p = transform.screenPoint(box, picture, cursor)
                        val densityVal = androidx.compose.ui.platform.LocalDensity.current.density
                        Canvas(Modifier.fillMaxSize()) {
                            val u = densityVal
                            val arrow = Path().apply {
                                moveTo(0f, 0f); lineTo(0f, 17f * u); lineTo(4.5f * u, 12.5f * u); lineTo(7.5f * u, 19f * u)
                                lineTo(10f * u, 18f * u); lineTo(7f * u, 11.5f * u); lineTo(13f * u, 11.5f * u); close()
                            }
                            translate(p.x, p.y) {
                                drawPath(arrow, Color.White)
                                drawPath(arrow, Color.Black, style = Stroke(width = 1.2f * u))
                            }
                        }
                    }
                }
                if (s.phase == DesktopSession.Phase.CONNECTED && frame != null && controlMode == ControlMode.JOYSTICK) {
                    val aspect = if (dimensions.width > 0 && dimensions.height > 0) dimensions.width.toFloat() / dimensions.height else 1f
                    val followMargin = with(androidx.compose.ui.platform.LocalDensity.current) { 36.dp.toPx() }
                    JoystickOverlay(
                        prefs = prefs,
                        action = joystickAction,
                        leftStickKeys = leftStickKeys,
                        onLeftStickKeysChange = {
                            leftStickKeys = it
                            it.save(prefs)
                        },
                        speed = joystickSpeed,
                        aspect = aspect,
                        zoom = transform.scale,
                        cursor = { cursor },
                        onCursorMove = { next, isDragging ->
                            cursor = next
                            lastCursor = next
                            send(if (isDragging) "mouse_drag" else "mouse_move", next)
                            transform = transform.followCursor(box, picture, next, followMargin)
                        },
                        onLeftClick = {
                            send("mouse_down", cursor, button = 0)
                            send("mouse_up", cursor, button = 0)
                        },
                        onRightClick = {
                            send("mouse_down", cursor, button = 1)
                            send("mouse_up", cursor, button = 1)
                        },
                        onDragBegin = { send("mouse_down", it, button = 0) },
                        onDragEnd = { send("mouse_up", it, button = 0) },
                        onScroll = { dyDp ->
                            val (_, ny) = scrollWheel.take(0f, -dyDp / 32f)
                            if (ny != 0) send("mouse_scroll", cursor, dy = ny.toDouble())
                        },
                        onKeyDown = { k, rep -> send("key_down", key = k, repeat = rep) },
                        onKeyUp = { k -> send("key_up", key = k) },
                    )
                }
                when (s.phase) {
                    DesktopSession.Phase.CONNECTING -> CircularProgressIndicator(Modifier.align(Alignment.Center))
                    DesktopSession.Phase.CLOSED -> DeskNotice(Modifier.align(Alignment.BottomCenter), "连接已断开", s.failure) {
                        Button(onClick = { s.connect() }) { Text("重新连接") }
                    }
                    DesktopSession.Phase.FAILED -> if (s.askPassword == null) DeskNotice(Modifier.align(Alignment.Center), "无法连接 ${h.displayTitle}", s.failure) {
                        Button(onClick = { s.connect() }) { Text("重试") }
                    }
                    DesktopSession.Phase.CONNECTED -> {
                        Column(
                            horizontalAlignment = Alignment.CenterHorizontally,
                            verticalArrangement = Arrangement.spacedBy(8.dp),
                            modifier = Modifier.align(Alignment.TopCenter).padding(top = 10.dp),
                        ) {
                            if (showUnlockPrompt && s.hasPassword) {
                                Surface(
                                    shape = RoundedCornerShape(50),
                                    color = Color(0xCC1C1C1E),
                                    border = BorderStroke(0.5.dp, Color.White.copy(alpha = 0.2f)),
                                ) {
                                    Row(
                                        verticalAlignment = Alignment.CenterVertically,
                                        modifier = Modifier.padding(start = 14.dp, end = 6.dp, top = 6.dp, bottom = 6.dp),
                                    ) {
                                        Row(
                                            verticalAlignment = Alignment.CenterVertically,
                                            modifier = Modifier.clickable { fillPassword(true) },
                                        ) {
                                            Icon(Icons.Outlined.Key, null, tint = Color.White, modifier = Modifier.size(16.dp))
                                            Spacer(Modifier.width(6.dp))
                                            Text(say("请先点击远端密码框，再点此解锁", "Focus password field, then tap here"), style = MaterialTheme.typography.labelLarge, color = Color.White)
                                        }
                                        Spacer(Modifier.width(6.dp))
                                        IconButton(onClick = { showUnlockPrompt = false }, modifier = Modifier.size(24.dp)) {
                                            Icon(Icons.Filled.Close, "关闭解锁提示", tint = Color.White.copy(alpha = 0.75f), modifier = Modifier.size(15.dp))
                                        }
                                    }
                                }
                            }
                            passwordNotice?.let { notice ->
                                Surface(shape = RoundedCornerShape(50), color = Color(0xCC1C1C1E)) {
                                    Text(
                                        notice,
                                        style = MaterialTheme.typography.labelMedium,
                                        color = Color.White,
                                        modifier = Modifier.padding(horizontal = 12.dp, vertical = 6.dp),
                                    )
                                }
                            }
                        }
                    }
                }
            }
            }) {
            if (s.phase == DesktopSession.Phase.CONNECTED) Column {
                fun sendKey(name: String, mods: List<String> = emptyList()) = sendDesktopKey(name, mods)

                // Expandable panel above the bottom bar (matching iOS DesktopControls / StreamToolbar).
                when (panel) {
                    DesktopPanel.MOUSE -> {
                        Surface(
                            shape = RoundedCornerShape(16.dp),
                            color = Color(0xFF1C1C1E),
                            modifier = Modifier.fillMaxWidth().padding(horizontal = 10.dp, vertical = 6.dp),
                        ) {
                            Column(
                                verticalArrangement = Arrangement.spacedBy(8.dp),
                                modifier = Modifier.fillMaxWidth().padding(horizontal = 12.dp, vertical = 10.dp),
                            ) {
                                Segments(ControlMode.entries, controlMode, { it.title }) {
                                    controlMode = it
                                    it.saveRemoteDesktop(prefs)
                                }
                                if (controlMode == ControlMode.JOYSTICK) {
                                    Segments(JoystickAction.entries, joystickAction, { it.title }) {
                                        joystickAction = it
                                        it.save(prefs)
                                    }
                                    if (joystickAction == JoystickAction.DUAL) {
                                        Segments(LeftStickKeys.entries, leftStickKeys, { it.title }) {
                                            leftStickKeys = it
                                            it.save(prefs)
                                        }
                                    }
                                    if (joystickAction.hasRightStick) {
                                        Segments(JoystickSpeed.entries, joystickSpeed, { it.title }) {
                                            joystickSpeed = it
                                            it.save(prefs)
                                        }
                                    }
                                }
                                Row(
                                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                                    modifier = Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()),
                                ) {
                                    val clickAt = if (controlMode == ControlMode.TOUCH) lastCursor else cursor
                                    FilledTonalButton(onClick = { send("mouse_down", clickAt, button = 1); send("mouse_up", clickAt, button = 1) }) { Text(say("右键", "Right click")) }
                                    FilledTonalButton(onClick = { repeat(2) { send("mouse_down", clickAt); send("mouse_up", clickAt) } }) { Text(say("双击", "Double click")) }
                                    FilledTonalButton(onClick = { send("mouse_scroll", dy = -3.0) }) { Text(say("上滚", "Scroll up")) }
                                    FilledTonalButton(onClick = { send("mouse_scroll", dy = 3.0) }) { Text(say("下滚", "Scroll down")) }
                                }
                                Text(
                                    controlMode.hint(joystickAction),
                                    style = MaterialTheme.typography.bodySmall,
                                    color = Color.White.copy(alpha = 0.65f),
                                )
                            }
                        }
                    }
                    DesktopPanel.KEYS -> {
                        Surface(
                            shape = RoundedCornerShape(16.dp),
                            color = Color(0xFF1C1C1E),
                            modifier = Modifier.fillMaxWidth().padding(horizontal = 10.dp, vertical = 6.dp),
                        ) {
                            Row(
                                horizontalArrangement = Arrangement.spacedBy(6.dp),
                                modifier = Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = 10.dp, vertical = 8.dp),
                            ) {
                                StreamKey.all(desktopOS).forEach { k ->
                                    val on = k.isCommand && command
                                    Surface(
                                        shape = RoundedCornerShape(10.dp),
                                        color = if (on) MaterialTheme.colorScheme.primary else Color(0xFF2C2C2E),
                                        modifier = Modifier.clickable {
                                            if (k.isCommand) command = !command
                                            else sendKey(k.name, k.modifiers)
                                        },
                                    ) {
                                        Text(
                                            k.label,
                                            color = if (on) MaterialTheme.colorScheme.onPrimary else Color.White,
                                            style = MaterialTheme.typography.labelLarge,
                                            modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp),
                                        )
                                    }
                                }
                                Surface(
                                    shape = RoundedCornerShape(10.dp),
                                    color = Color(0xFF2C2C2E),
                                    modifier = Modifier.clickable { send("key_shortcut", key = "delete", mods = listOf("ctrl", "alt")) },
                                ) {
                                    Text("Ctrl+Alt+Del", color = Color.White, style = MaterialTheme.typography.labelLarge, modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp))
                                }
                            }
                        }
                    }
                    null -> Unit
                }

                DesktopToolbar(
                    layout = bar, save = {
                        bar = it
                        prefs.edit().putString(DeskTool.KEY, it.saved).apply()
                    },
                    typing = typing, active = when {
                        keyMenu || s.sendingPassword -> DeskTool.PASSWORD
                        panel == DesktopPanel.MOUSE -> DeskTool.MOUSE
                        panel == DesktopPanel.KEYS || command -> DeskTool.KEYS
                        else -> null
                    },
                    ready = frame != null, scale = transform.scale, fill = fill, display = display,
                    zoom = { transform = PictureTransform(it) },
                    vertical = sideBar,
                    mouseIcon = controlMode.icon,
                    mouseTitle = controlMode.title,
                    back = { model.ssh.close() }, interact = { attempt.cancelAutoUnlock() },
                    perform = { tool ->
                        when (tool) {
                            DeskTool.MOUSE -> panel = if (panel == DesktopPanel.MOUSE) null else DesktopPanel.MOUSE
                            DeskTool.KEYS -> panel = if (panel == DesktopPanel.KEYS) null else DesktopPanel.KEYS
                            DeskTool.KEYBOARD -> typing = !typing
                            DeskTool.ENTER -> sendKey("enter")
                            DeskTool.RIGHT, DeskTool.DOUBLE -> {
                                val button = if (tool == DeskTool.RIGHT) 1 else 0
                                val clickAt = if (controlMode == ControlMode.TOUCH) lastCursor else cursor
                                repeat(if (button == 0) 2 else 1) {
                                    send("mouse_down", clickAt, button)
                                    send("mouse_up", clickAt, button)
                                }
                            }
                            DeskTool.PASSWORD -> if (frame != null && !s.sendingPassword && !dragging) {
                                if (s.hasPassword) keyMenu = true else manualUnlock = true
                            }
                            DeskTool.SCREEN -> Unit
                        }
                    },
                ) {
                    DropdownMenu(expanded = keyMenu, onDismissRequest = { keyMenu = false }) {
                        DropdownMenuItem(
                            text = { Text(say("填入密码并回车", "Send password and Enter")) },
                            leadingIcon = { Icon(Icons.Outlined.Key, null) },
                            onClick = { keyMenu = false; fillPassword(true) },
                        )
                        DropdownMenuItem(
                            text = { Text(say("仅填入密码", "Send password only")) },
                            leadingIcon = { Icon(Icons.Outlined.Key, null) },
                            onClick = { keyMenu = false; fillPassword(false) },
                        )
                        DropdownMenuItem(
                            text = { Text(say("手动输入锁屏密码", "Enter lock screen password")) },
                            leadingIcon = { Icon(Icons.Outlined.LockOpen, null) },
                            onClick = { keyMenu = false; manualUnlock = true },
                        )
                        if (h.kind == "vnc") {
                            HorizontalDivider()
                            DropdownMenuItem(
                                text = { Text(say("连接时自动解锁", "Auto-unlock on connect")) },
                                leadingIcon = { Icon(Icons.Outlined.LockOpen, null) },
                                trailingIcon = { if (autoUnlock) Icon(Icons.Filled.Check, null, tint = MaterialTheme.colorScheme.primary) },
                                onClick = {
                                    keyMenu = false
                                    autoUnlock = !autoUnlock
                                    prefs.edit().putBoolean(autoUnlockKey, autoUnlock).apply()
                                },
                            )
                        }
                    }
                }
            }
            }
            }
        }
    }

    if (manualUnlock && s.phase == DesktopSession.Phase.CONNECTED) {
        var password by remember { mutableStateOf("") }
        fun sendManual(submit: Boolean) {
            if (password.isEmpty()) return
            fillPassword(submit, manual = password)
            manualUnlock = false
        }
        AlertDialog(
            onDismissRequest = { manualUnlock = false },
            title = { Text(say("输入锁屏密码", "Enter lock screen password")) },
            text = {
                Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                    Text(say("请先确认远端密码框已选中。密码仅发送一次，不会保存。",
                        "Focus the remote password field first. The password is sent once and never saved."))
                    OutlinedTextField(
                        password, { password = it }, singleLine = true, modifier = Modifier.fillMaxWidth(),
                        label = { Text(say("密码", "Password")) },
                        visualTransformation = PasswordVisualTransformation(),
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password, imeAction = ImeAction.Go),
                        keyboardActions = KeyboardActions(onGo = { sendManual(true) }),
                    )
                }
            },
            confirmButton = {
                Row {
                    TextButton(onClick = { sendManual(false) }, enabled = password.isNotEmpty()) { Text(say("仅填入", "Fill only")) }
                    TextButton(onClick = { sendManual(true) }, enabled = password.isNotEmpty()) { Text(say("填入并回车", "Fill and press Enter")) }
                }
            },
            dismissButton = { TextButton(onClick = { manualUnlock = false }) { Text(say("取消", "Cancel")) } },
        )
    }

    s.askPassword?.let { msg ->
        PasswordDialog(msg, s.rememberPw, onCancel = { model.ssh.close() }, onSubmit = s::connect)
    }
}

@Composable
private fun DeskNotice(modifier: Modifier, title: String, message: String?, actions: @Composable () -> Unit) {
    Surface(shape = RoundedCornerShape(16.dp), color = Color(0xFF2C2C2E), modifier = modifier.padding(20.dp)) {
        Column(horizontalAlignment = Alignment.CenterHorizontally, modifier = Modifier.padding(20.dp)) {
            Text(title, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.SemiBold, textAlign = TextAlign.Center)
            if (!message.isNullOrEmpty()) {
                Spacer(Modifier.height(6.dp))
                Text(message, color = Color(0xFFAAAAAA), textAlign = TextAlign.Center, style = MaterialTheme.typography.bodyMedium)
            }
            Spacer(Modifier.height(14.dp))
            Row(horizontalArrangement = Arrangement.Center, verticalAlignment = Alignment.CenterVertically) { actions() }
        }
    }
}
