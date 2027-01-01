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

/// Translates unlock status / error messages produced by mobilecore and the remote host.
internal fun unlockSay(msg: String): String {
    if (msg.contains("密码不正确") || msg.contains("密码错误")) {
        return say("密码错误，请重试", "Incorrect password. Try again.")
    }
    if (msg.contains("仍处于锁屏状态") || msg == "未能解锁，请重试") {
        return say("未能解锁，请重试", "Couldn't unlock. Try again.")
    }
    return when (msg) {
        "正在唤醒屏幕并解锁电脑…" -> say("正在唤醒屏幕并解锁电脑…", "Waking and unlocking the computer…")
        "正在核对电脑的登录密码…" -> say("正在核对电脑的登录密码…", "Verifying the computer's login password…")
        "没有连接电脑", "未连接" -> say("没有连接电脑", "Not connected to a computer")
        "请输入电脑的登录密码", "请输入登录密码" -> say("请输入电脑的登录密码", "Enter the computer's login password")
        "远端 Mac 已点亮屏幕，但尚未开启「辅助功能」权限，无法自动输入锁屏密码" ->
            say(msg, "The remote Mac woke up, but Accessibility access isn't enabled yet to enter the lock-screen password")
        "请在远程画面中的 Windows 登录界面解锁" ->
            say(msg, "Unlock directly on the Windows sign-in screen in the remote view")
        else -> msg
    }
}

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
    val hostName = model.snapshot?.host?.hostname?.ifEmpty { null } ?: model.connection.host.hostname.ifEmpty { say("电脑", "Computer") }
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
        title = { Text(say("解锁电脑", "Unlock Computer")) },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
                Text(say("$hostName 的登录密码", "Login password for $hostName"), style = MaterialTheme.typography.labelLarge)
                OutlinedTextField(
                    value = password, onValueChange = { password = it; if (it.isNotEmpty()) error = null }, singleLine = true,
                    label = { Text(if (user.isEmpty()) say("登录密码", "Login password") else say("$user 的登录密码", "$user's login password")) },
                    visualTransformation = PasswordVisualTransformation(),
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password, imeAction = ImeAction.Done),
                    keyboardActions = KeyboardActions(onDone = { submit() }),
                    modifier = Modifier.fillMaxWidth().lockShake(refused).focusRequester(focus),
                )
                val note = error?.let(::unlockSay) ?: if (u.status?.wrongPassword == true) say(
                    "已保存的密码验证未通过（电脑密码可能已更改），请重新输入。",
                    "The saved password didn't work (it may have changed on the computer). Enter it again.",
                ) else null
                Text(
                    note ?: say("密码经端到端加密后仅发送至该电脑", "Sent end-to-end encrypted only to this computer"),
                    color = if (note != null) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
                    style = MaterialTheme.typography.bodySmall,
                )
                SwitchRow(say("记住密码", "Remember password"), save, true) { save = it }
                SwitchRow(say("电脑锁屏时自动解锁", "Auto-unlock when locked"), auto, save) { auto = it }
                Text(
                    say("密码加密存储于远端电脑，本机仅保存解密密钥", "Encrypted on the computer; this device only stores the decryption key"),
                    color = MaterialTheme.colorScheme.onSurfaceVariant, style = MaterialTheme.typography.bodySmall,
                )
            }
        },
        confirmButton = { TextButton(onClick = { submit() }, enabled = password.isNotEmpty()) { Text(say("解锁", "Unlock")) } },
        dismissButton = { TextButton(onClick = { u.sheet = false }) { Text(say("取消", "Cancel")) } },
    )
}

@Composable
private fun SwitchRow(label: String, on: Boolean, enabled: Boolean, set: (Boolean) -> Unit) {
    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth()) {
        Text(label, modifier = Modifier.weight(1f))
        Switch(checked = on, onCheckedChange = set, enabled = enabled)
    }
}

private fun sessionHelp() = say(
    "请稍候，登录界面可用后会自动显示。若一直未显示，请用原账号登录本机或重连 RDP，在 Windows 端 SnowRemote「设置 › 通用」中开启或更新「控制管理员窗口和锁屏」。",
    "Please wait — the sign-in screen will appear automatically once available. If it doesn't appear, sign in locally with the same account or reconnect RDP, then enable or update “Control administrator windows and the lock screen” in SnowRemote Settings › General on Windows.",
)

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
                Text(if (disconnected) say("Windows 会话已断开", "Windows session disconnected") else phase.title, fontWeight = FontWeight.SemiBold)
                Text(
                    if (phase == LockPhase.OPENED) say("已解锁，现在可查看并操作窗口", "Unlocked. You can now view and control windows.") else detail(model, status), style = MaterialTheme.typography.bodyMedium,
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
                    Text(if (u.settings.saved) say("解锁", "Unlock") else say("输入密码解锁", "Enter password to unlock"))
                }
                if (u.settings.saved) OutlinedButton(onClick = { u.sheet = true }) { Text(say("更换密码", "Change password")) }
            }
        }
    }
}

private fun detail(model: AppModel, s: UnlockStatus?): String {
    if (model.snapshot?.host?.sessionDisconnected == true) return sessionHelp()
    if (s != null && s.phase != "done" && s.message.isNotEmpty()) return unlockSay(s.message)
    val st = model.unlock.settings
    if (st.saved) return if (st.auto) say("已开启自动解锁，点击「解锁」可立即重试。", "Auto-unlock is enabled. Tap Unlock to try right away.") else say("已保存该电脑密码，点击「解锁」即可。", "Password saved for this computer. Tap Unlock to continue.")
    return say("解锁电脑后可查看并操作窗口。", "Unlock to view and control windows.")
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
    val name = host?.hostname?.ifEmpty { null } ?: model.connection.host.hostname.ifEmpty { say("电脑", "Computer") }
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
        Text(if (disconnected) say("Windows 会话已断开", "Windows session disconnected") else if (opened) say("$name 已解锁", "$name is unlocked") else if (host?.os == "windows") say("Windows 锁屏或安全提示", "Windows lock or security prompt") else say("$name 已锁屏", "$name is locked"), color = Color.White, style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.SemiBold, maxLines = 1)
        // Opened: nothing left to press, and the lock stays where it is.
        Column(
            horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(10.dp),
            modifier = Modifier.alpha(if (opened) 0f else 1f),
        ) {
            val failed = (error ?: status?.takeIf { it.phase == "failed" }?.message)?.ifEmpty { null }
            Text(
                when {
                    disconnected -> sessionHelp()
                    phase == LockPhase.WORKING -> say("正在解锁…", "Unlocking…")
                    failed != null -> unlockSay(failed)
                    !canUnlock && host?.os == "windows" -> say("请在被控电脑上处理系统提示或解锁，然后在 SnowRemote 设置中开启「控制管理员窗口和锁屏」。",
                        "Unlock the PC or respond to the prompt locally, then enable “Control administrator windows and the lock screen” in SnowRemote settings.")
                    !canUnlock -> say("需在远端电脑本地解锁后方可查看并操作画面", "Unlock directly on the computer to view and control the screen")
                    !typed -> say("已保存登录密码，点击下方按钮即可解锁", "Saved login password · tap below to unlock")
                    s.loginUser.isEmpty() -> say("输入电脑的登录密码", "Enter the computer's login password")
                    else -> say("输入账户 ${s.loginUser} 的登录密码", "Enter login password for ${s.loginUser}")
                },
                color = if (failed != null && phase == LockPhase.LOCKED) Color(0xFFFF8078) else dim,
                style = MaterialTheme.typography.bodyMedium, textAlign = TextAlign.Center,
            )
            if (canUnlock) {
                if (typed) {
                    OutlinedTextField(
                        value = password, onValueChange = { password = it; if (it.isNotEmpty()) error = null }, singleLine = true, shape = CircleShape,
                        placeholder = { Text(say("输入密码…", "Enter password…")) },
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
                                    Icon(if (shown) Icons.Outlined.VisibilityOff else Icons.Outlined.Visibility, if (shown) say("隐藏密码", "Hide password") else say("显示密码", "Show password"), tint = dim)
                                }
                                if (phase == LockPhase.WORKING) {
                                    Box(Modifier.size(48.dp), contentAlignment = Alignment.Center) { CircularProgressIndicator(Modifier.size(20.dp), color = Color.White, strokeWidth = 2.dp) }
                                } else {
                                    FilledIconButton(onClick = { submit() }, enabled = password.isNotEmpty()) { Icon(Icons.AutoMirrored.Filled.ArrowForward, say("解锁", "Unlock")) }
                                }
                            }
                        },
                        modifier = Modifier.fillMaxWidth().lockShake(u.failures).focusRequester(focus),
                    )
                } else {
                    Button(onClick = { u.unlockNow() }, enabled = phase == LockPhase.LOCKED, modifier = Modifier.fillMaxWidth().height(50.dp).lockShake(u.failures)) {
                        Icon(Icons.Outlined.LockOpen, null, modifier = Modifier.size(18.dp))
                        Spacer(Modifier.width(6.dp))
                        Text(say("解锁并进入", "Unlock & Enter"))
                    }
                }
                val on = if (typed) keep else s.auto
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        modifier = Modifier.toggleable(on, role = Role.Checkbox) { if (typed) keep = it else u.setAuto(it) }.padding(end = 8.dp),
                    ) {
                        Checkbox(on, onCheckedChange = null, modifier = Modifier.padding(12.dp), colors = CheckboxDefaults.colors(uncheckedColor = dim))
                        Text(if (typed) say("记住密码并自动解锁", "Remember & auto-unlock") else say("自动解锁", "Auto-unlock"), color = dim, style = MaterialTheme.typography.bodySmall)
                    }
                    // The saved one doesn't work: nothing to go back to.
                    if (s.saved && status?.wrongPassword != true) TextButton(onClick = { password = ""; error = null; changing = !typed }) {
                        Text(if (typed) say("取消", "Cancel") else say("更换密码", "Change password"), color = dim, style = MaterialTheme.typography.bodySmall)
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
            say("解锁 ${model.connection.host.hostname}", "Unlock ${model.connection.host.hostname}"), style = MaterialTheme.typography.labelLarge,
            color = MaterialTheme.colorScheme.primary, modifier = Modifier.padding(horizontal = 16.dp, vertical = 8.dp),
        )
        if (s.saved) {
            ListItem(
                leadingContent = { Icon(Icons.Outlined.LockOpen, null) },
                headlineContent = { Text(say("锁屏时自动解锁", "Auto-unlock when locked")) },
                trailingContent = { Switch(checked = s.auto, onCheckedChange = { u.setAuto(it) }) },
            )
            ListItem(
                leadingContent = { Icon(Icons.Outlined.Key, null) }, headlineContent = { Text(say("更换保存的密码", "Change saved password")) },
                modifier = Modifier.clickableRow { u.sheet = true },
            )
            ListItem(
                leadingContent = { Icon(Icons.Outlined.Delete, null, tint = MaterialTheme.colorScheme.error) },
                headlineContent = { Text(say("删除保存的密码", "Delete saved password"), color = MaterialTheme.colorScheme.error) },
                modifier = Modifier.clickableRow { confirmForget = true },
            )
        } else {
            ListItem(
                leadingContent = { Icon(Icons.Outlined.Key, null) }, headlineContent = { Text(say("保存登录密码用于远程解锁", "Save login password for remote unlock")) },
                modifier = Modifier.clickableRow { u.sheet = true },
            )
        }
        Text(
            say("密码加密存储于远端电脑，本机仅保存解密密钥", "Encrypted on the computer; this device only stores the decryption key"),
            style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.padding(horizontal = 16.dp, vertical = 4.dp),
        )
    }
    if (confirmForget) {
        AlertDialog(
            onDismissRequest = { confirmForget = false },
            text = { Text(say("删除后将无法自动解锁该电脑。", "This computer won't unlock automatically anymore.")) },
            confirmButton = {
                TextButton(onClick = { confirmForget = false; u.forget() }) { Text(say("删除保存的密码", "Delete saved password"), color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { confirmForget = false }) { Text(say("取消", "Cancel")) } },
        )
    }
}

private fun Modifier.clickableRow(f: () -> Unit) = this.clickable(onClick = f)
