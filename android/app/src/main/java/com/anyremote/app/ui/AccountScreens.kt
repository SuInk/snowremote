package com.anyremote.app.ui

import androidx.compose.material.icons.outlined.History
import androidx.compose.material.icons.outlined.Add
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.AccountCircle
import androidx.compose.material.icons.outlined.Laptop
import androidx.compose.material.icons.outlined.PhoneAndroid
import androidx.compose.material.icons.outlined.PhoneIphone
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.input.PasswordVisualTransformation
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.anyremote.app.core.AccountDevice
import com.anyremote.app.core.AccountIdentity
import com.anyremote.app.core.AccountModel
import com.anyremote.app.core.AppModel
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.compose.material.icons.outlined.Hub
import com.anyremote.app.core.MergeOffer
import com.anyremote.app.core.say
import com.anyremote.app.core.PendingApproval

// 账号: sign in once and the computers on the same account connect without a pairing code.

/// 账号和网络 › AnyRemote 账号: signed in, or waiting to be let into the account.
@Composable
fun AccountGroup(model: AppModel) {
    val acct = model.account
    var changePassword by remember { mutableStateOf(false) }
    var confirmDelete by remember { mutableStateOf(false) }
    var history by remember { mutableStateOf(false) }
    var confirmSignOut by remember { mutableStateOf(false) }
    val st = acct.status

    if (acct.pending) Group("") {
        Column(Modifier.fillMaxWidth().padding(16.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            Text("等待其他设备批准", fontWeight = FontWeight.SemiBold)
            Spacer(Modifier.height(6.dp))
            Text(
                "已登录 ${acct.username}。请在已登录该账号的其他设备上确认并核对下方验证码。",
                style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center,
            )
            Spacer(Modifier.height(14.dp))
            Text(st?.approvalCode.orEmpty().ifEmpty { "··" }, fontSize = 44.sp, fontWeight = FontWeight.Bold, fontFamily = FontFamily.Monospace, letterSpacing = 8.sp)
            Spacer(Modifier.height(10.dp))
            Row(verticalAlignment = Alignment.CenterVertically) {
                CircularProgressIndicator(Modifier.size(14.dp), strokeWidth = 2.dp)
                Spacer(Modifier.width(8.dp))
                Text("等待中…", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
        Divider()
        Row2("退出登录", "", color = MaterialTheme.colorScheme.error) { acct.signOut() }
    }

    if (acct.signedIn && !acct.pending) {
        ProfileGroup(acct)
        SignInMethodsGroup(acct)
        AccountDevicesGroup(model)
        if (acct.profile.signIns.isNotEmpty()) Group("") { IconRow(Icons.Outlined.History, "登录记录") { history = true } }
        Group("安全") {
            if (st?.identity("password") != null) {
                Row2("修改密码", "") { changePassword = true }
                Divider()
            }
            Row2("退出登录", "", color = MaterialTheme.colorScheme.error) { confirmSignOut = true }
            Divider()
            Row2("注销账号", "", color = MaterialTheme.colorScheme.error) { confirmDelete = true }
        }
    }
    acct.error?.takeIf { acct.mergeOffer == null && !changePassword }?.let {
        Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(start = 16.dp, bottom = 16.dp))
    }

    if (history) SubPage("登录记录", { history = false }) { item { SignInHistoryGroup(acct) } }
    if (changePassword) ChangePasswordDialog(acct) { changePassword = false }
    if (confirmSignOut) {
        AlertDialog(
            onDismissRequest = { confirmSignOut = false },
            title = { Text("退出登录？") },
            text = { Text("退出后仍可在同一 Wi-Fi 下通过电脑端「允许」弹窗直连。") },
            confirmButton = { TextButton(onClick = { confirmSignOut = false; acct.signOut() }) { Text("退出", color = MaterialTheme.colorScheme.error) } },
            dismissButton = { TextButton(onClick = { confirmSignOut = false }) { Text("取消") } },
        )
    }
    if (confirmDelete) {
        AlertDialog(
            onDismissRequest = { confirmDelete = false },
            title = { Text("注销账号？") },
            text = { Text("账号将立即注销且不可恢复。已登录的 ${maxOf(1, st?.devices?.size ?: 1)} 台设备均会退出登录，现有设备组将予以保留。") },
            confirmButton = { TextButton(onClick = { confirmDelete = false; acct.deleteAccount() }) { Text("注销", color = MaterialTheme.colorScheme.error) } },
            dismissButton = { TextButton(onClick = { confirmDelete = false }) { Text("取消") } },
        )
    }
}

/// The account's ways to sign in: each bound one can be unbound (not the last), each missing one bound.
@Composable
private fun SignInMethodsGroup(acct: AccountModel, adding: Boolean = false) {
    val context = LocalContext.current
    val st = acct.status
    val only = (st?.identities?.size ?: 0) <= 1
    var unlinking by remember { mutableStateOf<AccountIdentity?>(null) }
    var more by remember { mutableStateOf(false) }
    LaunchedEffect(Unit) { acct.loadProviders() }

    @Composable
    fun method(provider: String, title: String, available: Boolean, bind: () -> Unit) {
        val bound = st?.identity(provider)
        Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 10.dp)) {
            Column(Modifier.weight(1f)) {
                Text(title)
                Text(bound?.detail ?: say("未绑定", "Not linked"), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1)
            }
            when {
                bound == null && acct.oauthInFlight == provider -> CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp)
                bound == null && available -> OutlinedButton(onClick = bind, enabled = !acct.working) { Text(say("绑定", "Link")) }
                bound != null && only -> Text(say("唯一方式", "Only method"), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                bound != null -> TextButton(onClick = { unlinking = bound }, enabled = !acct.working) { Text("解绑", color = MaterialTheme.colorScheme.error) }
            }
        }
    }

    @Composable
    fun boundRow(i: AccountIdentity, title: String, sub: String) {
        Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 10.dp)) {
            Column(Modifier.weight(1f)) {
                Text(title)
                Text(sub, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1)
            }
            if (only) Text(say("唯一方式", "Only method"), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            else TextButton(onClick = { unlinking = i }, enabled = !acct.working) { Text("解绑", color = MaterialTheme.colorScheme.error) }
        }
    }

    // adding: the page of those not bound yet; else the bound ones, with a row to that page.
    val missing = mutableListOf<String>()
    Group(if (adding) "" else say("登录方式", "Sign-in methods")) {
        val p = acct.providers
        val rows = buildList<@Composable () -> Unit> {
            fun add(provider: String, on: Boolean, bind: () -> Unit) {
                val bound = st?.identity(provider) != null
                if (!bound && on) missing += wayName(provider)
                if (if (adding) on && !bound else bound) add { method(provider, wayName(provider), on, bind) }
            }
            if (!adding && st?.identity("password") != null) add { method("password", "用户名和密码", false) {} }
            add("github", p?.gitHubOn == true) { acct.signInWithGitHub(context, link = true) }
            add("google", p?.googleOn == true) { acct.signInWithGoogle(context, link = true) }
            if (adding && acct.canRetryGoogleInBrowser(link = true)) add {
                TextButton(onClick = { acct.retryGoogleInBrowser(context, link = true) }) {
                    Text(say("改用浏览器绑定 Google", "Link Google in your browser"))
                }
            }
            add("apple", p?.appleOn == true) { acct.signInWithApple(context, link = true) }
            add("discord", false) {}
            add("vercel", false) {}
            if (!adding && st?.identity("email") != null) add { method("email", "邮箱", false) {} }
            val keys = st?.identities.orEmpty().filter { it.provider == "passkey" }
            if (!adding) keys.forEachIndexed { n, i -> add { boundRow(i, "Passkey ${n + 1}", "已添加") } }
            // After a merge the account can have two of a kind; the rows above show the first.
            if (!adding) st?.identities.orEmpty().filter { it.provider != "passkey" && st?.identity(it.provider)?.id != it.id }
                .forEach { i -> add { boundRow(i, wayName(i.provider), i.detail) } }
            if (p?.passkey == true) missing += "Passkey"
            if (!adding && missing.isNotEmpty()) add { IconRow(Icons.Outlined.Add, say("绑定登录方式或合并账号", "Link or merge accounts"), missing.joinToString("、")) { more = true } }
            if (adding && p?.passkey == true) add {
                Row2(if (keys.isEmpty()) "添加 Passkey" else "再添加一个 Passkey", "", color = MaterialTheme.colorScheme.primary) { acct.addPasskey(context) }
            }
        }
        rows.forEachIndexed { i, row ->
            if (i > 0) Divider()
            row()
        }
    }
    Text(
        if (adding) say("绑定另一账号的登录方式，验证后可选择是否合并。", "Choose how you sign in to your other account. After verification, you can decide whether to merge.") else say("请至少保留一种登录方式。", "Keep at least one sign-in method."),
        style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = Modifier.padding(start = 16.dp, end = 16.dp, bottom = 12.dp),
    )

    if (more) SubPage(say("绑定登录方式或合并账号", "Link or merge accounts"), { more = false }) { item { SignInMethodsGroup(acct, adding = true) } }
    unlinking?.let { i ->
        AlertDialog(
            onDismissRequest = { unlinking = null },
            title = { Text("解绑此登录方式？") },
            text = { Text("解绑后仍可随时重新绑定。") },
            confirmButton = { TextButton(onClick = { unlinking = null; acct.unlink(i) }) { Text("解绑", color = MaterialTheme.colorScheme.error) } },
            dismissButton = { TextButton(onClick = { unlinking = null }) { Text("取消") } },
        )
    }
}

/// 账号和网络 › AnyRemote 账号: signed-in devices with online status and kick-out button.
@Composable
private fun AccountDevicesGroup(model: AppModel) {
    val acct = model.account
    var kicking by remember { mutableStateOf<AccountDevice?>(null) }
    val devices = acct.status?.devices.orEmpty()
    if (devices.isEmpty()) return

    val onlineIds = model.computers.first.filter { it.found }.map { it.id }.toSet()
    val nowSec = System.currentTimeMillis() / 1000L
    fun isOnline(d: AccountDevice): Boolean = d.isSelf || d.deviceId in onlineIds || (d.lastSeen > 0L && nowSec - d.lastSeen <= 180L)
    val sorted = devices.sortedWith(
        compareByDescending<AccountDevice> { it.isSelf }
            .thenByDescending { isOnline(it) }
            .thenByDescending { it.lastSeen }
            .thenBy { model.title(it) }
    )

    Group("已登录设备") {
        sorted.forEachIndexed { i, d ->
            if (i > 0) Divider(50.dp)
            val online = isOnline(d)
            val status = when {
                d.isSelf -> "本机 · 在线"
                online -> "在线"
                else -> "离线"
            }
            val icon: ImageVector = when (d.platform) {
                "ios" -> Icons.Outlined.PhoneIphone
                "android" -> Icons.Outlined.PhoneAndroid
                else -> Icons.Outlined.Laptop
            }
            Row(
                verticalAlignment = Alignment.CenterVertically,
                modifier = Modifier.fillMaxWidth().heightIn(min = 52.dp).padding(start = 16.dp, end = if (d.isSelf) 16.dp else 4.dp),
            ) {
                Icon(icon, null, tint = if (d.isSelf) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.size(22.dp))
                Spacer(Modifier.width(12.dp))
                Column(Modifier.weight(1f)) {
                    Text(model.title(d).ifEmpty { d.deviceId.take(8) }, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    Text(
                        status,
                        style = MaterialTheme.typography.bodySmall,
                        color = if (online) Color(0xFF30D158) else MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                if (!d.isSelf) {
                    TextButton(onClick = { kicking = d }, enabled = !acct.working) {
                        Text("移除", color = MaterialTheme.colorScheme.error)
                    }
                }
            }
        }
    }
    Text(
        "SnowRemote 账号用于设备自动互信；跨网连接请在「设备互联」使用内置 Tailscale 或 WireGuard。",
        style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = Modifier.padding(start = 16.dp, end = 16.dp, bottom = 12.dp),
    )

    kicking?.let { d ->
        AlertDialog(
            onDismissRequest = { kicking = null },
            title = { Text("移除「${model.title(d).ifEmpty { "设备" }}」？") },
            text = { Text("该设备会退出 SnowRemote 账号。重新登录同一账号后，仍可直接连接。") },
            confirmButton = { TextButton(onClick = { kicking = null; acct.removeDevice(d) }) { Text("移除设备", color = MaterialTheme.colorScheme.error) } },
            dismissButton = { TextButton(onClick = { kicking = null }) { Text("取消") } },
        )
    }
}

/// 设置 › 设备: what is on the AnyRemote account; without one, what is online on Tailscale.
@Composable
internal fun DevicesGroup(model: AppModel) {
    val acct = model.account
    var removing by remember { mutableStateOf<AccountDevice?>(null) }
    LaunchedEffect(acct.signedIn) { if (acct.signedIn) acct.refresh() }
    val devices = if (acct.signedIn && !acct.pending) acct.status?.devices.orEmpty() else emptyList()
    val tn = model.tailnet.status
    if (devices.isNotEmpty()) {
        val online = model.computers.first.filter { it.found }.map { it.id }.toSet()
        Group("设备") {
            devices.sortedWith(compareByDescending<AccountDevice> { it.isSelf }.thenBy { it.name }).forEachIndexed { i, d ->
                if (i > 0) Divider(50.dp)
                DeviceRow(d.platform, model.title(d).ifEmpty { d.deviceId.take(8) }, if (d.isSelf) "本机" else if (d.deviceId in online) "在线" else "", if (d.isSelf) null else ({ removing = d }))
            }
        }
    } else if (!acct.signedIn && tn.running && tn.onlinePeers.isNotEmpty()) {
        Group("在线的设备") {
            tn.onlinePeers.forEachIndexed { i, p ->
                if (i > 0) Divider(50.dp)
                DeviceRow(p.os.orEmpty().lowercase(), p.name, p.ips.firstOrNull().orEmpty(), null)
            }
        }
    }
    removing?.let { d ->
        AlertDialog(
            onDismissRequest = { removing = null },
            title = { Text("移除「${model.title(d)}」？") },
            text = { Text("该设备会退出账号。要撤销设备组连接，请同时在「我的设备」中移除它。") },
            confirmButton = { TextButton(onClick = { removing = null; acct.removeDevice(d) }) { Text("移除", color = MaterialTheme.colorScheme.error) } },
            dismissButton = { TextButton(onClick = { removing = null }) { Text("取消") } },
        )
    }
}

@Composable
private fun DeviceRow(platform: String, name: String, value: String, remove: (() -> Unit)?) {
    val icon: ImageVector = when (platform) {
        "ios" -> Icons.Outlined.PhoneIphone
        "android" -> Icons.Outlined.PhoneAndroid
        else -> Icons.Outlined.Laptop
    }
    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().heightIn(min = 52.dp).padding(start = 16.dp, end = if (remove == null) 16.dp else 4.dp)) {
        Icon(icon, null, tint = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.size(22.dp))
        Spacer(Modifier.width(12.dp))
        Text(name, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
        Small(value)
        if (remove != null) TextButton(onClick = remove) { Text("移除", color = MaterialTheme.colorScheme.error) }
    }
}

@Composable
private fun ChangePasswordDialog(acct: AccountModel, close: () -> Unit) {
    var old by remember { mutableStateOf("") }
    var new by remember { mutableStateOf("") }
    AlertDialog(
        onDismissRequest = { acct.error = null; close() },
        title = { Text("修改密码") },
        text = {
            Column {
                OutlinedTextField(old, { old = it }, label = { Text("当前密码") }, singleLine = true, visualTransformation = PasswordVisualTransformation(),
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password), modifier = Modifier.fillMaxWidth())
                Spacer(Modifier.height(8.dp))
                OutlinedTextField(new, { new = it }, label = { Text("新密码（至少 8 位）") }, singleLine = true, visualTransformation = PasswordVisualTransformation(),
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Password), modifier = Modifier.fillMaxWidth())
                acct.error?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(top = 6.dp)) }
            }
        },
        confirmButton = { TextButton(enabled = old.isNotEmpty() && new.length >= 8 && !acct.busy, onClick = { acct.changePassword(old, new) { close() } }) { Text("修改") } },
        dismissButton = { TextButton(onClick = { acct.error = null; close() }) { Text("取消") } },
    )
}

/// Another device asks to join the account: both screens show the same two digits.
@Composable
fun ApprovalDialog(acct: AccountModel, a: PendingApproval) {
    val icon = when (a.platform) {
        "ios" -> Icons.Outlined.PhoneIphone
        "android" -> Icons.Outlined.PhoneAndroid
        else -> Icons.Outlined.Laptop
    }
    var dismissed by remember(a.id) { mutableStateOf(false) }
    if (dismissed) return
    AlertDialog(
        onDismissRequest = { dismissed = true },
        icon = { Icon(icon, null) },
        title = { Text("「${a.name.ifEmpty { "新设备" }}」请求登录此账号") },
        text = {
            Column(horizontalAlignment = Alignment.CenterHorizontally, modifier = Modifier.fillMaxWidth()) {
                Text("请核对该设备上显示的验证码是否一致：", style = MaterialTheme.typography.bodyMedium)
                Spacer(Modifier.height(12.dp))
                Box(Modifier.background(MaterialTheme.colorScheme.surfaceContainerHighest, CircleShape).padding(horizontal = 22.dp, vertical = 6.dp)) {
                    Text(a.code, fontSize = 36.sp, fontWeight = FontWeight.Bold, fontFamily = FontFamily.Monospace, letterSpacing = 6.sp)
                }
                Spacer(Modifier.height(10.dp))
                Text("批准后，该设备将登录到你的账号", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        },
        confirmButton = { TextButton(enabled = !acct.busy, onClick = { acct.approve(a) }) { Text("批准") } },
        dismissButton = { TextButton(enabled = !acct.busy, onClick = { acct.deny(a) }) { Text("拒绝", color = MaterialTheme.colorScheme.error) } },
    )
}

/// The way just bound was used with AnyRemote on its own: shows what comes along, and merges the two.
@Composable
fun MergeDialog(acct: AccountModel, o: MergeOffer) {
    val close = { if (!acct.busy) { acct.error = null; acct.mergeOffer = null } }

    @Composable
    fun list(title: String, items: List<String>) {
        if (items.isEmpty()) return
        Spacer(Modifier.height(14.dp))
        Text(title, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        items.forEach { Text(it, style = MaterialTheme.typography.bodyLarge) }
    }
    AlertDialog(
        onDismissRequest = close,
        title = { Text(say("合并账号？", "Merge accounts?")) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState())) {
                Text(say("此 ${wayName(o.provider)} 已关联另一个 SnowRemote 账号。合并后，以下登录方式和设备将转入当前账号。", "This ${wayName(o.provider)} sign-in belongs to another SnowRemote account. The following sign-in methods and devices will move to your current account."), style = MaterialTheme.typography.bodyMedium)
                list(say("将转入的登录方式", "Sign-in methods to transfer"), o.identities.map { "${wayName(it.provider)}（${it.detail}）" })
                list(say("将转入的设备", "Devices to transfer"), o.devices)
                Spacer(Modifier.height(14.dp))
                Text(
                    say("合并后无法撤销。使用旧版应用的设备需要重新登录。", "Merging is permanent. Devices running older versions will need to sign in again."),
                    style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                acct.error?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(top = 6.dp)) }
            }
        },
        confirmButton = { TextButton(enabled = !acct.busy, onClick = { acct.merge() }) { Text(if (acct.busy) say("正在合并…", "Merging…") else say("确认合并", "Merge accounts")) } },
        dismissButton = { TextButton(enabled = !acct.busy, onClick = close) { Text(say("取消", "Cancel")) } },
    )
}

internal fun wayName(provider: String): String = when (provider) {
    "password" -> "用户名密码"
    "email" -> "邮箱"
    "github" -> "GitHub"
    "google" -> "Google"
    "apple" -> "Apple"
    "discord" -> "Discord"
    "vercel" -> "Vercel"
    "passkey" -> "Passkey"
    else -> provider
}
