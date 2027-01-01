package com.anyremote.app.ui

import android.content.Context
import androidx.activity.compose.BackHandler
import androidx.lifecycle.compose.LifecycleResumeEffect
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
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
import androidx.compose.material.icons.outlined.AdsClick
import androidx.compose.material.icons.outlined.Key
import androidx.compose.material.icons.outlined.Keyboard
import androidx.compose.material.icons.outlined.KeyboardHide
import androidx.compose.material.icons.outlined.LockOpen
import androidx.compose.material.icons.outlined.Tune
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
import androidx.compose.runtime.LaunchedEffect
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
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import kotlinx.coroutines.delay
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
import com.anyremote.app.stream.StreamKey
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
    var typing by remember { mutableStateOf(false) }
    var panel by remember { mutableStateOf<DesktopPanel?>(null) }
    var command by remember { mutableStateOf(false) }
    var lastCursor by remember(s) { mutableStateOf<Offset?>(null) }
    val blank = remember { TextFieldValue(CaretPad.blank, TextRange(CaretPad.SIDE)) }
    var field by remember { mutableStateOf(blank) }
    val text = remember(field.text) { CaretPad.strip(field.text) }
    val focus = remember { FocusRequester() }
    var box by remember { mutableStateOf(IntSize.Zero) }
    val frame = s.frame
    val dimensions = frame?.let { IntSize(it.width, it.height) } ?: IntSize.Zero
    val picture = PictureTransform.fit(box, dimensions)
    var transform by remember(s, dimensions) { mutableStateOf(PictureTransform()) }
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

    fun send(kind: String, at: Offset? = null, button: Int = 0, key: String = "", mods: List<String> = emptyList(), txt: String = "", dx: Double = 0.0, dy: Double = 0.0) {
        if (attempt !== s.attempt) return
        attempt.cancelAutoUnlock()
        if (at != null && kind != "mouse_scroll") lastCursor = at
        val ev = buildJsonObject {
            put("kind", kind)
            if (at != null) {
                put("rx", at.x.toDouble())
                put("ry", at.y.toDouble())
            }
            if (dx != 0.0) put("delta_x", dx)
            if (button != 0) put("button", button)
            if (key.isNotEmpty()) put("key", key)
            if (mods.isNotEmpty()) putJsonArray("modifiers") { mods.forEach { add(kotlinx.serialization.json.JsonPrimitive(it)) } }
            if (txt.isNotEmpty()) put("text", txt)
            if (dy != 0.0) put("delta_y", dy)
        }
        s.input(ev.toString())
    }

    LaunchedEffect(typing) { if (typing) runCatching { focus.requestFocus() } }

    CompositionLocalProvider(LocalContentColor provides Color.White) {
        Column(Modifier.fillMaxSize().background(Color.Black).statusBarsPadding().navigationBarsPadding().imePadding()) {
            if (s.phase != DesktopSession.Phase.CONNECTED) {
                Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(end = 12.dp, top = 2.dp, bottom = 2.dp)) {
                    IconButton(onClick = { model.ssh.close() }) { Icon(Icons.AutoMirrored.Filled.ArrowBack, "返回") }
                    Column(Modifier.weight(1f)) {
                        Text(h.displayTitle, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        val sub = when (s.phase) {
                            DesktopSession.Phase.CONNECTING, DesktopSession.Phase.CONNECTED -> h.summaryText
                            DesktopSession.Phase.CLOSED -> "连接已断开"
                            DesktopSession.Phase.FAILED -> "没有连上"
                        }
                        Text(sub, style = MaterialTheme.typography.bodySmall, color = Color(0xFFAAAAAA), maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                }
            }

            Box(
                Modifier
                    .weight(1f)
                    .fillMaxWidth()
                    .testTag("desktop")
                    .clipToBounds()
                    .onSizeChanged { box = it }
                    .pointerInput(s, box, dimensions) {
                        if (picture.width <= 0 || picture.height <= 0) return@pointerInput
                        fun click(point: Offset, button: Int) {
                            val at = transform.relative(box, picture, point) ?: return
                            send("mouse_down", at, button)
                            send("mouse_up", at, button)
                        }
                        awaitEachGesture {
                            val down = awaitFirstDown()
                            down.consume()
                            attempt.cancelAutoUnlock()
                            if (s.sendingPassword) return@awaitEachGesture
                            var panFrom: Offset? = null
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
                                        if (two == null && drag == null && panFrom == null) {
                                            click(down.position, if (elapsed >= viewConfiguration.longPressTimeoutMillis) 1 else 0)
                                        } else if (two != null && twoTap && elapsed < 500L) {
                                            click(two.middle, 1)
                                        }
                                        break
                                    }
                                    if (pressed.size >= 2) {
                                        // Never leave the remote button held when a drag becomes a pinch.
                                        drag?.let {
                                            send("mouse_up", it)
                                            dragging = false
                                            twoTap = false
                                            drag = null
                                        }
                                        if (panFrom != null || pressed.size > 2) twoTap = false
                                        panFrom = null
                                        val two = pair?.takeIf { it.holds(pressed) }
                                            ?: TwoTouches(pressed, density).also { pair = it }
                                        two.feed(pressed)
                                        if (two.kind == null) continue
                                        twoTap = false
                                        if (two.kind == TwoFingers.Kind.PINCH || transform.scale > 1.01f) {
                                            transform = transform.change(box, picture, two.focus, two.pan, two.zoom)
                                        } else {
                                            val at = transform.relative(box, picture, two.middle) ?: continue
                                            val motion = two.along(two.pan)
                                            val (x, y) = wheel.take(-motion.x / (48f * density), -motion.y / (48f * density))
                                            if (x != 0 || y != 0) send("mouse_scroll", at, dx = x.toDouble(), dy = y.toDouble())
                                        }
                                    } else if (pair != null) {
                                        // The remaining finger starts from its own position, never the old midpoint.
                                        val pos = pressed.first().position
                                        val previous = panFrom
                                        if (previous == null) {
                                            panFrom = pos
                                        } else if (!twoTap || (pos - previous).getDistance() > viewConfiguration.touchSlop) {
                                            twoTap = false
                                            transform = transform.continuePan(box, picture, previous, pos)
                                            panFrom = pos
                                        }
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
                when (s.phase) {
                    DesktopSession.Phase.CONNECTING -> CircularProgressIndicator(Modifier.align(Alignment.Center))
                    DesktopSession.Phase.CLOSED -> DeskNotice(Modifier.align(Alignment.BottomCenter), "连接已断开", s.failure) {
                        Button(onClick = { s.connect() }) { Text("重新连接") }
                    }
                    DesktopSession.Phase.FAILED -> if (s.askPassword == null) DeskNotice(Modifier.align(Alignment.Center), "没有连上 ${h.displayTitle}", s.failure) {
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
                                            Text(say("先点密码框，再点此解锁", "Focus password field, then tap here"), style = MaterialTheme.typography.labelLarge, color = Color.White)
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

            if (s.phase == DesktopSession.Phase.CONNECTED) {
                fun sendKey(name: String, mods: List<String> = emptyList()) {
                    val m = if (command) StreamKey.held(mods) else mods
                    if (command) command = false
                    send("key_shortcut", key = name, mods = mapMods(m))
                }
                if (typing) {
                    // Direct typing matching iOS DesktopControls + DirectTyping: invisible 1dp field
                    // sending committed IME text, Backspace, Enter and spacebar-slide arrows straight to VNC/RDP.
                    BasicTextField(
                        value = field,
                        onValueChange = { v ->
                            val now = CaretPad.strip(v.text)
                            val held = if (command && text.isEmpty()) StreamKey.typed(now) else null
                            when {
                                held != null -> {
                                    sendKey(held.name, held.modifiers)
                                    field = blank
                                }
                                now.isNotEmpty() && v.composition != null -> field = v
                                now.isNotEmpty() -> {
                                    val submit = now.endsWith("\n")
                                    val body = now.trimEnd('\n')
                                    if (body.isNotEmpty()) send("ime_text", txt = body)
                                    if (submit) sendKey("enter")
                                    field = blank
                                }
                                text.isNotEmpty() -> field = blank
                                else -> {
                                    if (v.selection.collapsed) CaretPad.keys(field.text.length, field.selection.start, v.text.length, v.selection.start)
                                        .forEach { sendKey(it) }
                                    field = if (v.text.length != blank.text.length) blank else v
                                }
                            }
                        },
                        keyboardOptions = KeyboardOptions(autoCorrectEnabled = false, imeAction = ImeAction.Send),
                        keyboardActions = KeyboardActions(onSend = {
                            if (text.isNotEmpty()) send("ime_text", txt = text)
                            sendKey("enter")
                            field = blank
                        }),
                        singleLine = true,
                        modifier = Modifier.size(1.dp).alpha(0f).focusRequester(focus),
                    )
                }

                // Expandable panel above the bottom bar (matching iOS DesktopControls / StreamToolbar).
                when (panel) {
                    DesktopPanel.MOUSE -> {
                        Surface(
                            shape = RoundedCornerShape(16.dp),
                            color = Color(0xFF1C1C1E),
                            modifier = Modifier.fillMaxWidth().padding(horizontal = 10.dp, vertical = 6.dp),
                        ) {
                            Row(
                                horizontalArrangement = Arrangement.spacedBy(8.dp),
                                modifier = Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = 10.dp, vertical = 8.dp),
                            ) {
                                val clickAt = lastCursor
                                FilledTonalButton(onClick = { send("mouse_down", clickAt, button = 1); send("mouse_up", clickAt, button = 1) }) { Text("右键") }
                                FilledTonalButton(onClick = { repeat(2) { send("mouse_down", clickAt); send("mouse_up", clickAt) } }) { Text("双击") }
                                FilledTonalButton(onClick = { send("mouse_scroll", dy = -3.0) }) { Text("上滚") }
                                FilledTonalButton(onClick = { send("mouse_scroll", dy = 3.0) }) { Text("下滚") }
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

                // Bottom control bar matching iOS DesktopControls & Android StreamScreen.
                Row(
                    horizontalArrangement = Arrangement.SpaceEvenly,
                    verticalAlignment = Alignment.CenterVertically,
                    modifier = Modifier.fillMaxWidth().background(Color(0xFF141416)).padding(horizontal = 8.dp, vertical = 6.dp),
                ) {
                    DeskBarItem(Icons.AutoMirrored.Filled.ArrowBack, "返回", false) { model.ssh.close() }
                    DeskBarItem(Icons.Outlined.AdsClick, "鼠标", panel == DesktopPanel.MOUSE) {
                        attempt.cancelAutoUnlock()
                        panel = if (panel == DesktopPanel.MOUSE) null else DesktopPanel.MOUSE
                    }
                    DeskBarItem(Icons.Outlined.Tune, "快捷键", panel == DesktopPanel.KEYS || command) {
                        attempt.cancelAutoUnlock()
                        panel = if (panel == DesktopPanel.KEYS) null else DesktopPanel.KEYS
                    }
                    if (frame != null) {
                        Box {
                            DeskBarItem(Icons.Outlined.Key, say("密码", "Password"), keyMenu || s.sendingPassword) {
                                attempt.cancelAutoUnlock()
                                if (!s.sendingPassword && !dragging) {
                                    if (s.hasPassword) keyMenu = true else manualUnlock = true
                                }
                            }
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
                    DeskBarItem(if (typing) Icons.Outlined.KeyboardHide else Icons.Outlined.Keyboard, if (typing) "收起" else "键盘", typing) {
                        attempt.cancelAutoUnlock()
                        typing = !typing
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
        var pw by remember { mutableStateOf("") }
        AlertDialog(
            onDismissRequest = {},
            title = { Text("输入密码") },
            text = {
                Column {
                    Text(msg)
                    Spacer(Modifier.height(12.dp))
                    OutlinedTextField(
                        pw, { pw = it }, label = { Text("密码") }, singleLine = true, modifier = Modifier.fillMaxWidth(),
                        visualTransformation = PasswordVisualTransformation(),
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password, imeAction = ImeAction.Go),
                        keyboardActions = KeyboardActions(onGo = { if (pw.isNotEmpty()) s.connect(pw) }),
                    )
                    Spacer(Modifier.height(6.dp))
                    Text("密码只存在这台手机上", style = MaterialTheme.typography.bodySmall)
                }
            },
            confirmButton = {
                Row {
                    TextButton(onClick = { s.connect(pw) }, enabled = pw.isNotEmpty()) { Text("连接") }
                    TextButton(onClick = { s.connect(pw, remember = true) }, enabled = pw.isNotEmpty()) { Text("连接并记住") }
                }
            },
            dismissButton = { TextButton(onClick = { model.ssh.close() }) { Text("取消") } },
        )
    }
}

@Composable
private fun DeskBarItem(icon: ImageVector, label: String, on: Boolean, onClick: () -> Unit) {
    val bg = if (on) MaterialTheme.colorScheme.primary.copy(alpha = 0.22f) else Color.Transparent
    val fg = if (on) MaterialTheme.colorScheme.primary else Color.White
    Column(
        horizontalAlignment = Alignment.CenterHorizontally,
        modifier = Modifier
            .background(bg, RoundedCornerShape(12.dp))
            .clickable(onClick = onClick)
            .padding(horizontal = 12.dp, vertical = 6.dp),
    ) {
        Icon(icon, label, tint = fg, modifier = Modifier.size(20.dp))
        Spacer(Modifier.height(2.dp))
        Text(label, color = fg, style = MaterialTheme.typography.labelSmall, maxLines = 1)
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
