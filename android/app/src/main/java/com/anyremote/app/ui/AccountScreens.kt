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
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardCapitalization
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
import com.anyremote.app.core.PendingApproval

// 账号: sign in once and the computers on the same account connect without a pairing code.

/// 账号和网络 › AnyRemote 账号: signed in, or waiting to be let into the account.
@Composable
fun AccountGroup(model: AppModel) {
    val acct = model.account
    var recoveryJoin by remember { mutableStateOf(false) }
    var changePassword by remember { mutableStateOf(false) }
    var confirmDelete by remember { mutableStateOf(false) }
    var history by remember { mutableStateOf(false) }
    var confirmSignOut by remember { mutableStateOf(false) }
    val st = acct.status

    if (acct.pending) Group("") {
        Column(Modifier.fillMaxWidth().padding(16.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            Text("等另一台设备批准", fontWeight = FontWeight.SemiBold)
            Spacer(Modifier.height(6.dp))
            Text(
                "已登录 ${acct.username}。在账号下的任意一台电脑或手机上批准这台手机，核对两边显示的数字一致。",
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
        Row2("手边没有别的设备？用恢复码加入", "", color = MaterialTheme.colorScheme.primary) { recoveryJoin = true }
        Divider()
        Row2("退出登录", "", color = MaterialTheme.colorScheme.error) { acct.signOut() }
    }

    if (acct.signedIn && !acct.pending) {
        ProfileGroup(acct)
        SignInMethodsGroup(acct)
        AccountDevicesGroup(model)
        if (acct.profile.signIns.isNotEmpty()) Group("") { IconRow(Icons.Outlined.History, "登录记录") { history = true } }
        Group("安全") {
            Row2("生成新的恢复码", "") { acct.newRecoveryCode() }
            Divider()
            if (st?.identity("password") != null) {
                Row2("修改密码", "") { changePassword = true }
                Divider()
            }
            Row2("退出登录", "", color = MaterialTheme.colorScheme.error) { confirmSignOut = true }
            Divider()
            Row2("注销账号", "", color = MaterialTheme.colorScheme.error) { confirmDelete = true }
        }
    }
    acct.error?.takeIf { acct.mergeOffer == null && !recoveryJoin && !changePassword }?.let {
        Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(start = 16.dp, bottom = 16.dp))
    }

    if (history) SubPage("登录记录", { history = false }) { item { SignInHistoryGroup(acct) } }
    if (recoveryJoin) RecoveryJoinDialog(acct) { recoveryJoin = false }
    if (changePassword) ChangePasswordDialog(acct) { changePassword = false }
    if (confirmSignOut) {
        AlertDialog(
            onDismissRequest = { confirmSignOut = false },
            title = { Text("退出登录？") },
            text = { Text("以后连电脑需要重新登录，或在电脑上点允许。") },
            confirmButton = { TextButton(onClick = { confirmSignOut = false; acct.signOut() }) { Text("退出", color = MaterialTheme.colorScheme.error) } },
            dismissButton = { TextButton(onClick = { confirmSignOut = false }) { Text("取消") } },
        )
    }
    if (confirmDelete) {
        AlertDialog(
            onDismissRequest = { confirmDelete = false },
            title = { Text("注销账号？") },
            text = { Text("账号会立即删除，不能恢复。${maxOf(1, st?.devices?.size ?: 1)} 台设备都会退出登录。") },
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
                Text(bound?.detail ?: "未绑定", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1)
            }
            when {
                bound == null && acct.oauthInFlight == provider -> CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp)
                bound == null && available -> OutlinedButton(onClick = bind, enabled = !acct.working) { Text("绑定") }
                bound != null && only -> Text("唯一方式", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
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
            if (only) Text("唯一方式", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            else TextButton(onClick = { unlinking = i }, enabled = !acct.working) { Text("解绑", color = MaterialTheme.colorScheme.error) }
        }
    }

    // adding: the page of those not bound yet; else the bound ones, with a row to that page.
    val missing = mutableListOf<String>()
    Group(if (adding) "" else "登录方式") {
        val p = acct.providers
        val rows = buildList<@Composable () -> Unit> {
            fun add(provider: String, on: Boolean, bind: () -> Unit) {
                val bound = st?.identity(provider) != null
                if (!bound && on) missing += wayName(provider)
                if (if (adding) on && !bound else bound) add { method(provider, wayName(provider), on, bind) }
            }
            if (!adding && st?.identity("password") != null) add { method("password", "用户名和密码", false) {} }
            add("github", p?.gitHubOn == true) { acct.signInWithGitHub(context, link = true) }
            add("google", p?.googleWebClientId != null) { acct.signInWithGoogle(context, link = true) }
            add("apple", p?.appleOn == true) { acct.signInWithApple(context, link = true) }
            add("discord", p?.discordOn == true) { acct.signInWithDiscord(context, link = true) }
            add("vercel", p?.vercelOn == true) { acct.signInWithVercel(context, link = true) }
            if (!adding && st?.identity("email") != null) add { method("email", "邮箱", false) {} }
            val keys = st?.identities.orEmpty().filter { it.provider == "passkey" }
            if (!adding) keys.forEachIndexed { n, i -> add { boundRow(i, "Passkey ${n + 1}", "已添加") } }
            // After a merge the account can have two of a kind; the rows above show the first.
            if (!adding) st?.identities.orEmpty().filter { it.provider != "passkey" && st?.identity(it.provider)?.id != it.id }
                .forEach { i -> add { boundRow(i, wayName(i.provider), i.detail) } }
            if (p?.passkey == true) missing += "Passkey"
            if (!adding && missing.isNotEmpty()) add { IconRow(Icons.Outlined.Add, "绑定其他登录方式", missing.joinToString("、")) { more = true } }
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
        if (adding) "绑定后，用哪个登录都是这个账号" else "至少留一种",
        style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = Modifier.padding(start = 16.dp, end = 16.dp, bottom = 12.dp),
    )

    if (more) SubPage("绑定其他登录方式", { more = false }) { item { SignInMethodsGroup(acct, adding = true) } }
    unlinking?.let { i ->
        AlertDialog(
            onDismissRequest = { unlinking = null },
            title = { Text("解绑这个登录方式？") },
            text = { Text("以后可以重新绑定。") },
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

    Group("登录的设备") {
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
                        Text("踢出", color = MaterialTheme.colorScheme.error)
                    }
                }
            }
        }
    }
    Text(
        "踢出后，该设备会立即退出登录；下次连接需重新登录或在电脑上点允许。",
        style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = Modifier.padding(start = 16.dp, end = 16.dp, bottom = 12.dp),
    )

    kicking?.let { d ->
        AlertDialog(
            onDismissRequest = { kicking = null },
            title = { Text("踢出「${model.title(d).ifEmpty { "设备" }}」？") },
            text = { Text("该设备会立即退出 AnyRemote 账号，之后再连接需要重新登录。") },
            confirmButton = { TextButton(onClick = { kicking = null; acct.removeDevice(d) }) { Text("踢出登录", color = MaterialTheme.colorScheme.error) } },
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
            text = { Text("它会退出账号。没允许过这台手机的电脑，还要在那台电脑上移除它。") },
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
private fun RecoveryJoinDialog(acct: AccountModel, close: () -> Unit) {
    var code by remember { mutableStateOf("") }
    AlertDialog(
        onDismissRequest = { acct.error = null; close() },
        title = { Text("用恢复码加入") },
        text = {
            Column {
                Text("注册时给你的那串字符", style = MaterialTheme.typography.bodyMedium)
                Spacer(Modifier.height(12.dp))
                OutlinedTextField(
                    code, { code = it }, label = { Text("恢复码") }, singleLine = true, modifier = Modifier.fillMaxWidth(),
                    textStyle = MaterialTheme.typography.bodyLarge.copy(fontFamily = FontFamily.Monospace),
                    keyboardOptions = KeyboardOptions(capitalization = KeyboardCapitalization.Characters, autoCorrectEnabled = false),
                )
                acct.error?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(top = 6.dp)) }
            }
        },
        confirmButton = { TextButton(enabled = code.isNotBlank() && !acct.busy, onClick = { acct.joinWithRecoveryCode(code) { close() } }) { Text("加入") } },
        dismissButton = { TextButton(onClick = { acct.error = null; close() }) { Text("取消") } },
    )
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
                OutlinedTextField(old, { old = it }, label = { Text("现在的密码") }, singleLine = true, visualTransformation = PasswordVisualTransformation(),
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

/// Shown once: the only way back in if every device is lost.
@Composable
fun RecoveryCodeDialog(acct: AccountModel, code: String) {
    val clip = LocalClipboardManager.current
    var copied by remember { mutableStateOf(false) }
    AlertDialog(
        onDismissRequest = {},
        title = { Text("抄下你的恢复码") },
        text = {
            Column {
                Text("所有设备都丢了、或者忘了密码时，只能靠它找回账号。它只显示这一次。", style = MaterialTheme.typography.bodyMedium)
                Spacer(Modifier.height(14.dp))
                Surface(shape = RoundedCornerShape(12.dp), color = MaterialTheme.colorScheme.surfaceContainerHighest, modifier = Modifier.fillMaxWidth()) {
                    Text(code, fontFamily = FontFamily.Monospace, fontSize = 18.sp, fontWeight = FontWeight.SemiBold, textAlign = TextAlign.Center, modifier = Modifier.padding(14.dp))
                }
                TextButton(onClick = { clip.setText(AnnotatedString(code)); copied = true }) { Text(if (copied) "已复制" else "复制") }
            }
        },
        confirmButton = { TextButton(onClick = { acct.recoveryToShow = null }) { Text("我已抄好") } },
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
        title = { Text("「${a.name.ifEmpty { "新设备" }}」想加入你的账号") },
        text = {
            Column(horizontalAlignment = Alignment.CenterHorizontally, modifier = Modifier.fillMaxWidth()) {
                Text("先确认那台设备上显示的也是这个数字：", style = MaterialTheme.typography.bodyMedium)
                Spacer(Modifier.height(12.dp))
                Box(Modifier.background(MaterialTheme.colorScheme.surfaceContainerHighest, CircleShape).padding(horizontal = 22.dp, vertical = 6.dp)) {
                    Text(a.code, fontSize = 36.sp, fontWeight = FontWeight.Bold, fontFamily = FontFamily.Monospace, letterSpacing = 6.sp)
                }
                Spacer(Modifier.height(10.dp))
                Text("批准后，它就加入你的账号", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        },
        confirmButton = { TextButton(enabled = !acct.busy, onClick = { acct.approve(a) }) { Text("批准") } },
        dismissButton = { TextButton(enabled = !acct.busy, onClick = { acct.deny(a) }) { Text("拒绝", color = MaterialTheme.colorScheme.error) } },
    )
}

/// How an account signed in, as a person reads it.
/// After 以前用过: whether the new way was added to the account.
@Composable
fun LinkResultDialog(acct: AccountModel, r: AccountModel.LinkResult) {
    NoticeSheet("已登录", if (r.error.isEmpty()) "已绑定 ${wayName(r.provider)}，以后也可以用它登录。" else "没能绑定 ${wayName(r.provider)}：${r.error}") {
        acct.linkResult = null
    }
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
        title = { Text("合并到一起？") },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState())) {
                Text("这个 ${wayName(o.provider)} 以前单独登录过 AnyRemote，有自己的设备。合并后，两边的登录方式和设备会在一起。", style = MaterialTheme.typography.bodyMedium)
                list("一起过来的登录方式", o.identities.map { "${wayName(it.provider)}（${it.detail}）" })
                list("一起过来的设备", o.devices)
                Spacer(Modifier.height(14.dp))
                Text(
                    "合并后不能再分开。那边的恢复码会作废，这边的照常能用；装着旧版 App 的设备要重新登录一次。",
                    style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                acct.error?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(top = 6.dp)) }
            }
        },
        confirmButton = { TextButton(enabled = !acct.busy, onClick = { acct.merge() }) { Text(if (acct.busy) "正在合并…" else "合并") } },
        dismissButton = { TextButton(enabled = !acct.busy, onClick = close) { Text("取消") } },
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
