package com.anyremote.app.ui

import com.anyremote.app.core.say

import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowForward
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.Key
import androidx.compose.material.icons.outlined.LockOpen
import androidx.compose.material.icons.outlined.Visibility
import androidx.compose.material.icons.outlined.VisibilityOff
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CheckboxDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.FilledIconButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.ListItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalSoftwareKeyboardController
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.input.VisualTransformation
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import com.anyremote.app.core.AppModel
import com.anyremote.app.core.UnlockStatus
import kotlinx.coroutines.delay

/// Shown once at the root: the password sheet whenever it's asked for, and lets an opened lock go.
@Composable
fun UnlockHost(model: AppModel) {
    LaunchedEffect(model.unlock.opening) {
        if (!model.unlock.opening) return@LaunchedEffect
        delay(LockMotion.HOLD)
        model.unlock.opening = false
    }
    LaunchedEffect(model.unlock.askAgain) {
        if (!model.unlock.askAgain) return@LaunchedEffect
        delay(LockMotion.SHAKE + 100L)
        model.unlock.askAgain = false
        if (model.unlock.status?.wrongPassword == true) model.unlock.sheet = true
    }
    if (model.unlock.sheet) UnlockSheet(model)
}

/// Asks for the computer's login password to unlock its screen, and whether to keep it for next time.
@Composable
fun UnlockSheet(model: AppModel) {
    val u = model.unlock
    val hostName = model.snapshot?.host?.hostname?.ifEmpty { null } ?: model.connection.host.hostname.ifEmpty { "电脑" }
    val user = u.settings.loginUser
    var password by remember { mutableStateOf("") }
    var save by remember { mutableStateOf(true) }
    var auto by remember { mutableStateOf(if (u.settings.saved) u.settings.auto || u.status?.wrongPassword == true else true) }
    var error by remember { mutableStateOf<String?>(null) }
    val focus = remember { FocusRequester() }
    var refused by remember { mutableIntStateOf(0) }
    LaunchedEffect(Unit) {
        runCatching { focus.requestFocus() }
    }

    fun submit() {
        if (password.isEmpty()) return
        val err = u.unlock(password, save, save && auto)
        if (err != null) { error = err; refused++; return }
        password = ""
        u.sheet = false
    }

    AlertDialog(
        onDismissRequest = { u.sheet = false },
        title = { Text("解锁电脑") },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text("$hostName 的登录密码", style = MaterialTheme.typography.labelLarge)
                OutlinedTextField(
                    value = password, onValueChange = { password = it }, singleLine = true,
                    label = { Text(if (user.isEmpty()) "登录密码" else "$user 的登录密码") },
                    visualTransformation = PasswordVisualTransformation(),
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password, imeAction = ImeAction.Done),
                    keyboardActions = KeyboardActions(onDone = { submit() }),
                    modifier = Modifier.fillMaxWidth().lockShake(refused).focusRequester(focus),
                )
                val note = error ?: if (u.status?.wrongPassword == true) "保存的密码不对了（可能在电脑上改过密码），请重新输入。" else null
                Text(
                    note ?: "加密后只发给这台电脑",
                    color = if (note != null) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
                    style = MaterialTheme.typography.bodySmall,
                )
                SwitchRow("记住密码", save, true) { save = it }
                SwitchRow("电脑锁屏时自动解锁", auto, save) { auto = it }
                Text(
                    "密码加密存在电脑上，手机只留钥匙",
                    color = MaterialTheme.colorScheme.onSurfaceVariant, style = MaterialTheme.typography.bodySmall,
                )
            }
        },
        confirmButton = { TextButton(onClick = { submit() }, enabled = password.isNotEmpty()) { Text("解锁") } },
        dismissButton = { TextButton(onClick = { u.sheet = false }) { Text("取消") } },
    )
}

@Composable
private fun SwitchRow(label: String, on: Boolean, enabled: Boolean, set: (Boolean) -> Unit) {
    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth()) {
        Text(label, modifier = Modifier.weight(1f))
        Switch(checked = on, onCheckedChange = set, enabled = enabled)
    }
}

private const val sessionHelp = "请稍候，登录界面可用后会自动显示。若一直未显示，请用原账号登录本机或重连 RDP，在 Windows 端 SnowRemote「设置 › 通用」中开启或更新「控制管理员窗口和锁屏」。"

/// The lock state where it matters: what's happening, and the way to unlock.
@Composable
fun LockBanner(model: AppModel, modifier: Modifier = Modifier) {
    val u = model.unlock
    val status = u.status
    val phase = LockPhase.of(model.snapshot?.host, status)
    val disconnected = model.snapshot?.host?.sessionDisconnected == true
    Column(modifier.lockShake(u.failures), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        Row(verticalAlignment = Alignment.Top) {
            LockGlyph(phase, Modifier.size(24.dp))
            Spacer(Modifier.width(12.dp))
            Column {
                Text(if (disconnected) "Windows 会话已断开" else phase.title, fontWeight = FontWeight.SemiBold)
                Text(
                    if (phase == LockPhase.OPENED) "可以看到和操作窗口了" else detail(model, status), style = MaterialTheme.typography.bodyMedium,
                    color = if (phase == LockPhase.LOCKED && status?.phase == "failed") MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
        if (!disconnected && u.settings.canUnlock) {
            // Opened: nothing left to press; the lock stays where it is.
            Row(Modifier.alpha(if (phase == LockPhase.OPENED) 0f else 1f), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                Button(onClick = { u.unlockNow() }, enabled = phase == LockPhase.LOCKED, modifier = Modifier.weight(1f)) {
                    Icon(Icons.Outlined.LockOpen, null, modifier = Modifier.size(18.dp))
                    Spacer(Modifier.width(6.dp))
                    Text(if (u.settings.saved) "解锁" else "输入密码解锁")
                }
                if (u.settings.saved) OutlinedButton(onClick = { u.sheet = true }) { Text("换个密码") }
            }
        }
    }
}

private fun detail(model: AppModel, s: UnlockStatus?): String {
    if (model.snapshot?.host?.sessionDisconnected == true) return sessionHelp
    if (s != null && s.phase != "done" && s.message.isNotEmpty()) return s.message
    val st = model.unlock.settings
    if (st.saved) return if (st.auto) "已开启自动解锁，点「解锁」可以立即再试一次。" else "已保存这台电脑的密码，点「解锁」即可。"
    return "解锁后才能看到和操作窗口。"
}

/// The lock over a remote screen, laid out as the desktop app's and the iPhone's (LockPage): the lock,
/// the computer's name, and the password typed right here; one button when it is saved.
@Composable
fun LockPage(model: AppModel, asks: Boolean) {
    val u = model.unlock
    val s = u.settings
    val status = u.status
    val host = model.snapshot?.host
    val phase = LockPhase.of(host, status)
    val opened = phase == LockPhase.OPENED
    val name = host?.hostname?.ifEmpty { null } ?: model.connection.host.hostname.ifEmpty { "电脑" }
    val disconnected = host?.sessionDisconnected == true
    val canUnlock = !disconnected && (s.canUnlock || host?.canUnlock == true)
    var password by remember { mutableStateOf("") }
    var shown by remember { mutableStateOf(false) }
    var keep by remember { mutableStateOf(true) }
    var changing by remember { mutableStateOf(false) }
    var error by remember { mutableStateOf<String?>(null) }
    val typed = !s.saved || changing || status?.wrongPassword == true
    val focus = remember { FocusRequester() }
    val keyboard = LocalSoftwareKeyboardController.current
    LaunchedEffect(asks, typed, canUnlock, u.failures) {
        if (asks && typed && canUnlock && phase != LockPhase.OPENED) runCatching { focus.requestFocus() }
    }
    LaunchedEffect(opened) { if (opened) { keyboard?.hide(); password = ""; changing = false } }

    fun submit() {
        if (password.isEmpty() || phase != LockPhase.LOCKED) return
        error = u.unlock(password, keep, keep)
        if (error == null) password = ""
    }

    val dim = Color.White.copy(alpha = 0.72f)
    Column(
        horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(10.dp),
        modifier = Modifier.verticalScroll(rememberScrollState()).padding(horizontal = 24.dp, vertical = 12.dp).widthIn(max = 320.dp),
    ) {
        Box(
            contentAlignment = Alignment.Center,
            modifier = Modifier.size(60.dp).background(Color.White.copy(alpha = 0.14f), CircleShape).border(1.dp, Color.White.copy(alpha = 0.22f), CircleShape),
        ) { LockGlyph(phase, Modifier.size(26.dp)) }
        Text(if (disconnected) "Windows 会话已断开" else if (opened) "$name 已解锁" else if (host?.os == "windows") say("Windows 锁屏或安全提示", "Windows lock or security prompt") else "$name 已锁屏", color = Color.White, style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.SemiBold, maxLines = 1)
        // Opened: nothing left to press, and the lock stays where it is.
        Column(
            horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(10.dp),
            modifier = Modifier.alpha(if (opened) 0f else 1f),
        ) {
            val failed = (error ?: status?.takeIf { it.phase == "failed" }?.message)?.ifEmpty { null }
            Text(
                when {
                    disconnected -> sessionHelp
                    phase == LockPhase.WORKING -> "正在解锁…"
                    failed != null -> failed
                    !canUnlock && host?.os == "windows" -> say("请在被控电脑上处理系统提示或解锁，然后在 SnowRemote 设置中开启「控制管理员窗口和锁屏」。",
                        "Unlock the PC or respond to the prompt locally, then enable “Control administrator windows and the lock screen” in SnowRemote settings.")
                    !canUnlock -> "在电脑上解锁后，才能看到和操作画面"
                    !typed -> "已保存登录密码，点一下就能解锁"
                    s.loginUser.isEmpty() -> "输入电脑的登录密码"
                    else -> "输入账户 ${s.loginUser} 的登录密码"
                },
                color = if (failed != null && phase == LockPhase.LOCKED) Color(0xFFFF8078) else dim,
                style = MaterialTheme.typography.bodyMedium, textAlign = TextAlign.Center,
            )
            if (canUnlock) {
                if (typed) {
                    OutlinedTextField(
                        value = password, onValueChange = { password = it }, singleLine = true, shape = CircleShape,
                        placeholder = { Text("输入密码…") },
                        visualTransformation = if (shown) VisualTransformation.None else PasswordVisualTransformation(),
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password, imeAction = ImeAction.Go),
                        keyboardActions = KeyboardActions(onGo = { submit() }),
                        colors = OutlinedTextFieldDefaults.colors(
                            focusedTextColor = Color.White, unfocusedTextColor = Color.White, cursorColor = Color.White,
                            focusedContainerColor = Color.White.copy(alpha = 0.2f), unfocusedContainerColor = Color.White.copy(alpha = 0.14f),
                            unfocusedBorderColor = Color.White.copy(alpha = 0.24f),
                            focusedPlaceholderColor = Color.White.copy(alpha = 0.5f), unfocusedPlaceholderColor = Color.White.copy(alpha = 0.5f),
                        ),
                        trailingIcon = {
                            Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(end = 4.dp)) {
                                if (password.isNotEmpty()) IconButton(onClick = { shown = !shown }) {
                                    Icon(if (shown) Icons.Outlined.VisibilityOff else Icons.Outlined.Visibility, if (shown) "隐藏密码" else "显示密码", tint = dim)
                                }
                                if (phase == LockPhase.WORKING) {
                                    Box(Modifier.size(48.dp), contentAlignment = Alignment.Center) { CircularProgressIndicator(Modifier.size(20.dp), color = Color.White, strokeWidth = 2.dp) }
                                } else {
                                    FilledIconButton(onClick = { submit() }, enabled = password.isNotEmpty()) { Icon(Icons.AutoMirrored.Filled.ArrowForward, "解锁") }
                                }
                            }
                        },
                        modifier = Modifier.fillMaxWidth().lockShake(u.failures).focusRequester(focus),
                    )
                } else {
                    Button(onClick = { u.unlockNow() }, enabled = phase == LockPhase.LOCKED, modifier = Modifier.fillMaxWidth().height(50.dp).lockShake(u.failures)) {
                        Icon(Icons.Outlined.LockOpen, null, modifier = Modifier.size(18.dp))
                        Spacer(Modifier.width(6.dp))
                        Text("解锁并进入")
                    }
                }
                val on = if (typed) keep else s.auto
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        modifier = Modifier.toggleable(on, role = Role.Checkbox) { if (typed) keep = it else u.setAuto(it) }.padding(end = 8.dp),
                    ) {
                        Checkbox(on, onCheckedChange = null, modifier = Modifier.padding(12.dp), colors = CheckboxDefaults.colors(uncheckedColor = dim))
                        Text(if (typed) "记住，下次自动解锁" else "自动解锁", color = dim, style = MaterialTheme.typography.bodySmall)
                    }
                    // The saved one doesn't work: nothing to go back to.
                    if (s.saved && status?.wrongPassword != true) TextButton(onClick = { password = ""; error = null; changing = !typed }) {
                        Text(if (typed) "取消" else "换个密码", color = dim, style = MaterialTheme.typography.bodySmall)
                    }
                }
            }
        }
    }
}

/// The connected computer's unlock settings, for the settings page.
@Composable
fun UnlockSettingsSection(model: AppModel) {
    val u = model.unlock
    val s = u.settings
    if (!model.connection.connected || !s.canUnlock) return
    var confirmForget by remember { mutableStateOf(false) }
    Column {
        Text(
            "解锁 ${model.connection.host.hostname}", style = MaterialTheme.typography.labelLarge,
            color = MaterialTheme.colorScheme.primary, modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp),
        )
        if (s.saved) {
            ListItem(
                leadingContent = { Icon(Icons.Outlined.LockOpen, null) },
                headlineContent = { Text("锁屏时自动解锁") },
                trailingContent = { Switch(checked = s.auto, onCheckedChange = { u.setAuto(it) }) },
            )
            ListItem(
                leadingContent = { Icon(Icons.Outlined.Key, null) }, headlineContent = { Text("更换保存的密码") },
                modifier = Modifier.clickableRow { u.sheet = true },
            )
            ListItem(
                leadingContent = { Icon(Icons.Outlined.Delete, null, tint = MaterialTheme.colorScheme.error) },
                headlineContent = { Text("删除保存的密码", color = MaterialTheme.colorScheme.error) },
                modifier = Modifier.clickableRow { confirmForget = true },
            )
        } else {
            ListItem(
                leadingContent = { Icon(Icons.Outlined.Key, null) }, headlineContent = { Text("保存登录密码，用来解锁") },
                modifier = Modifier.clickableRow { u.sheet = true },
            )
        }
        Text(
            "密码加密存在电脑上，手机只留钥匙",
            style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.padding(horizontal = 16.dp, vertical = 4.dp),
        )
    }
    if (confirmForget) {
        AlertDialog(
            onDismissRequest = { confirmForget = false },
            text = { Text("删除后不能自动解锁这台电脑了。") },
            confirmButton = {
                TextButton(onClick = { confirmForget = false; u.forget() }) { Text("删除保存的密码", color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { confirmForget = false }) { Text("取消") } },
        )
    }
}

private fun Modifier.clickableRow(f: () -> Unit) = this.clickable(onClick = f)
