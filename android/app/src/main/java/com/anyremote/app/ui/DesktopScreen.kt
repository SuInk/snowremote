package com.anyremote.app.ui

import android.content.Context
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectDragGestures
import androidx.compose.foundation.gestures.detectTapGestures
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
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.outlined.Key
import androidx.compose.material.icons.outlined.Keyboard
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
import androidx.compose.material3.TextField
import androidx.compose.material3.TextFieldDefaults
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
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.testTag
import kotlinx.coroutines.delay
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.dp
import com.anyremote.app.core.AppModel
import com.anyremote.app.core.DesktopSession
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray

/// A VNC or RDP server's whole screen on black: tap to click, hold for a right click, drag to drag,
/// and a row of keys with the keyboard for typing. Leaving it ends the connection.
@Composable
fun DesktopScreen(model: AppModel, s: DesktopSession) {
    BackHandler { model.ssh.close() }
    val h = s.host
    val ctx = LocalContext.current
    val prefs = remember(ctx) { ctx.getSharedPreferences("anyremote_ui", Context.MODE_PRIVATE) }
    val autoUnlockKey = "desktopAutoUnlock:${h.id}"
    var autoUnlock by remember(h.id) { mutableStateOf(prefs.getBoolean(autoUnlockKey, false)) }
    var showUnlockPrompt by remember { mutableStateOf(false) }
    var keyMenu by remember { mutableStateOf(false) }
    var passwordNotice by remember { mutableStateOf<String?>(null) }
    var typing by remember { mutableStateOf(false) }
    var text by remember { mutableStateOf("") }
    val focus = remember { FocusRequester() }
    var box by remember { mutableStateOf(IntSize.Zero) }

    fun fillPassword(submit: Boolean) {
        if (s.typePassword(submit)) {
            showUnlockPrompt = false
            passwordNotice = if (submit) "已输入密码并回车" else "已填入密码"
        }
    }

    LaunchedEffect(passwordNotice) {
        if (passwordNotice != null) {
            delay(2000)
            passwordNotice = null
        }
    }

    LaunchedEffect(s.phase, s.hasPassword) {
        if (s.phase != DesktopSession.Phase.CONNECTED) {
            showUnlockPrompt = false
        } else if (h.kind == "vnc" && s.hasPassword) {
            if (autoUnlock) {
                delay(500)
                if (s.phase == DesktopSession.Phase.CONNECTED) fillPassword(true)
            } else {
                showUnlockPrompt = true
                delay(10_000)
                showUnlockPrompt = false
            }
        }
    }

    fun send(kind: String, at: Offset? = null, button: Int = 0, key: String = "", mods: List<String> = emptyList(), txt: String = "", dy: Double = 0.0) {
        val bmp = s.frame
        val ev = buildJsonObject {
            put("kind", kind)
            if (at != null && bmp != null && box.width > 0 && box.height > 0) {
                // Where the picture sits in the box, fitted and centred.
                val scale = minOf(box.width.toFloat() / bmp.width, box.height.toFloat() / bmp.height)
                val w = bmp.width * scale
                val hh = bmp.height * scale
                val x0 = (box.width - w) / 2
                val y0 = (box.height - hh) / 2
                put("rx", ((at.x - x0) / w).coerceIn(0f, 1f).toDouble())
                put("ry", ((at.y - y0) / hh).coerceIn(0f, 1f).toDouble())
            }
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
                if (s.phase == DesktopSession.Phase.CONNECTED) {
                    if (s.hasPassword) {
                        Box {
                            IconButton(onClick = { keyMenu = true }) { Icon(Icons.Outlined.Key, "自动输入密码") }
                            DropdownMenu(expanded = keyMenu, onDismissRequest = { keyMenu = false }) {
                                DropdownMenuItem(
                                    text = { Text("填入密码并回车") },
                                    leadingIcon = { Icon(Icons.Outlined.Key, null) },
                                    onClick = { keyMenu = false; fillPassword(true) },
                                )
                                DropdownMenuItem(
                                    text = { Text("仅填入密码") },
                                    leadingIcon = { Icon(Icons.Outlined.Key, null) },
                                    onClick = { keyMenu = false; fillPassword(false) },
                                )
                                if (h.kind == "vnc") {
                                    HorizontalDivider()
                                    DropdownMenuItem(
                                        text = { Text("连接时自动解锁") },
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
                    IconButton(onClick = { typing = !typing }) { Icon(Icons.Outlined.Keyboard, "键盘") }
                }
            }

            Box(
                Modifier
                    .weight(1f)
                    .fillMaxWidth()
                    .testTag("desktop")
                    .onSizeChanged { box = it }
                    .pointerInput(s) {
                        detectTapGestures(
                            onTap = { send("mouse_down", it); send("mouse_up", it) },
                            onLongPress = { send("mouse_down", it, button = 1); send("mouse_up", it, button = 1) },
                        )
                    }
                    .pointerInput(s) {
                        var last = Offset.Zero
                        detectDragGestures(
                            onDragStart = { last = it; send("mouse_down", it) },
                            onDrag = { ch, d -> last += d; ch.consume(); send("mouse_drag", last) },
                            onDragEnd = { send("mouse_up", last) },
                            onDragCancel = { send("mouse_up", last) },
                        )
                    },
            ) {
                val bmp = s.frame
                if (bmp != null) {
                    // frameVersion: redraw on every picture.
                    key(s.frameVersion) {
                        Image(bmp.asImageBitmap(), "远程桌面", contentScale = ContentScale.Fit, modifier = Modifier.fillMaxSize())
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
                                            Text("点击输入密码解锁", style = MaterialTheme.typography.labelLarge, color = Color.White)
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
                if (typing) {
                    // What is typed goes to the desktop as it is typed: what was added as text, what
                    // was taken away as backspaces. The keyboard keeps its own copy of the field, so
                    // it is only emptied on Enter.
                    TextField(
                        text,
                        { v ->
                            val same = text.commonPrefixWith(v).length
                            repeat(text.length - same) { send("key_down", key = "backspace") }
                            if (v.length > same) send("ime_text", txt = v.substring(same))
                            text = v
                        },
                        placeholder = { Text("在这里打字") },
                        singleLine = true,
                        modifier = Modifier.fillMaxWidth().focusRequester(focus),
                        keyboardOptions = KeyboardOptions(imeAction = ImeAction.Send),
                        keyboardActions = KeyboardActions(onSend = { send("key_down", key = "enter"); text = "" }),
                        colors = TextFieldDefaults.colors(focusedContainerColor = Color(0xFF1C1C1E), unfocusedContainerColor = Color(0xFF1C1C1E)),
                    )
                }
                Row(
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                    modifier = Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(horizontal = 8.dp, vertical = 6.dp),
                ) {
                    @Composable fun k(label: String, onClick: () -> Unit) =
                        FilledTonalButton(onClick = onClick, contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 12.dp)) { Text(label) }
                    k("Esc") { send("key_down", key = "escape") }
                    k("Tab") { send("key_down", key = "tab") }
                    k("⌫") { send("key_down", key = "backspace") }
                    k("↵") { send("key_down", key = "enter") }
                    k("←") { send("key_down", key = "left") }
                    k("↑") { send("key_down", key = "up") }
                    k("↓") { send("key_down", key = "down") }
                    k("→") { send("key_down", key = "right") }
                    k("滚上") { send("mouse_scroll", dy = -3.0) }
                    k("滚下") { send("mouse_scroll", dy = 3.0) }
                    k("Ctrl+Alt+Del") { send("key_shortcut", key = "delete", mods = listOf("ctrl", "alt")) }
                }
            }
        }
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
