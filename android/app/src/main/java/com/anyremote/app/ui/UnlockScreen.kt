package com.anyremote.app.ui

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.Key
import androidx.compose.material.icons.outlined.LockOpen
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.Icon
import androidx.compose.material3.ListItem
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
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
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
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
                    note ?: "密码只为这台电脑加密后发过去，其他人都看不到。",
                    color = if (note != null) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
                    style = MaterialTheme.typography.bodySmall,
                )
                SwitchRow("记住密码", save, true) { save = it }
                SwitchRow("电脑锁屏时自动解锁", auto, save) { auto = it }
                Text(
                    "密码加密后存在电脑上，这台手机只留一把能打开它的钥匙，以后解锁只发钥匙，密码不再经过网络。开启自动解锁后，连上电脑时如果它锁着屏，手机会自动帮它解锁。",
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

/// The lock state where it matters: what's happening, and the way to unlock.
@Composable
fun LockBanner(model: AppModel, modifier: Modifier = Modifier) {
    val u = model.unlock
    val status = u.status
    val phase = LockPhase.of(model.snapshot?.host, status)
    Column(modifier.lockShake(u.failures), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        Row(verticalAlignment = Alignment.Top) {
            LockGlyph(phase, Modifier.size(24.dp))
            Spacer(Modifier.width(12.dp))
            Column {
                Text(phase.title, fontWeight = FontWeight.SemiBold)
                Text(
                    if (phase == LockPhase.OPENED) "可以看到和操作窗口了" else detail(model, status), style = MaterialTheme.typography.bodyMedium,
                    color = if (phase == LockPhase.LOCKED && status?.phase == "failed") MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
        }
        if (u.settings.canUnlock) {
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
    if (s != null && s.phase != "done" && s.message.isNotEmpty()) return s.message
    val st = model.unlock.settings
    if (st.saved) return if (st.auto) "已开启自动解锁，点「解锁」可以立即再试一次。" else "已保存这台电脑的密码，点「解锁」即可。"
    return "解锁后才能看到和操作窗口。"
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
            "电脑锁屏时，手机可以帮它解锁。密码加密存在电脑上，这台手机只留打开它的钥匙；在电脑上改了登录密码后，需要重新输入一次。",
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
