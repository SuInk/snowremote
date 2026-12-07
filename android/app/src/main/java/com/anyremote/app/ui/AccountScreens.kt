package com.anyremote.app.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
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
import com.anyremote.app.core.PendingApproval

// 账号: sign in once and the computers on the same account connect without a pairing code.

/// The 账号 group at the top of 设置.
@Composable
fun AccountGroup(acct: AccountModel) {
    var signIn by remember { mutableStateOf(false) }
    var recoveryJoin by remember { mutableStateOf(false) }
    var changePassword by remember { mutableStateOf(false) }
    var confirmSignOut by remember { mutableStateOf(false) }
    var removing by remember { mutableStateOf<AccountDevice?>(null) }
    val st = acct.status

    Group("账号") {
        when {
            !acct.signedIn -> {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    modifier = Modifier.fillMaxWidth().clickable { signIn = true }.padding(16.dp),
                ) {
                    Icon(Icons.Outlined.AccountCircle, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(36.dp))
                    Spacer(Modifier.width(12.dp))
                    Column(Modifier.weight(1f)) {
                        Text("登录 AnyRemote 账号", fontWeight = FontWeight.SemiBold)
                        Text("同一账号下的电脑和手机互相连接，不用再输配对码", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                }
            }
            acct.pending -> {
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
            else -> {
                Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(16.dp)) {
                    Icon(Icons.Outlined.AccountCircle, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(36.dp))
                    Spacer(Modifier.width(12.dp))
                    Column(Modifier.weight(1f)) {
                        Text(acct.username.ifEmpty { "已登录" }, fontWeight = FontWeight.SemiBold)
                        Text("同账号的设备互连不用配对码", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                }
            }
        }
    }

    if (acct.signedIn && !acct.pending) {
        SignInMethodsGroup(acct)
        Group("账号下的设备") {
            val devices = st?.devices.orEmpty().sortedWith(compareByDescending<AccountDevice> { it.isSelf }.thenBy { it.name })
            if (devices.isEmpty()) {
                Row2(if (st == null) "正在读取…" else "还没有设备", "")
            }
            devices.forEachIndexed { i, d ->
                if (i > 0) Divider()
                DeviceRow(d) { removing = d }
            }
        }
        Group("安全") {
            Row2("生成新的恢复码", "") { acct.newRecoveryCode() }
            Divider()
            if (st?.identity("password") != null) {
                Row2("修改密码", "") { changePassword = true }
                Divider()
            }
            Row2("退出登录", "", color = MaterialTheme.colorScheme.error) { confirmSignOut = true }
        }
    }
    acct.error?.takeIf { !signIn && !recoveryJoin && !changePassword }?.let {
        Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(start = 16.dp, bottom = 16.dp))
    }

    if (signIn) SignInSheet(acct) { signIn = false }
    if (recoveryJoin) RecoveryJoinDialog(acct) { recoveryJoin = false }
    if (changePassword) ChangePasswordDialog(acct) { changePassword = false }
    if (confirmSignOut) {
        AlertDialog(
            onDismissRequest = { confirmSignOut = false },
            title = { Text("退出账号？") },
            text = { Text("这台手机会离开账号，连电脑时又要输配对码。") },
            confirmButton = { TextButton(onClick = { confirmSignOut = false; acct.signOut() }) { Text("退出", color = MaterialTheme.colorScheme.error) } },
            dismissButton = { TextButton(onClick = { confirmSignOut = false }) { Text("取消") } },
        )
    }
    removing?.let { d ->
        AlertDialog(
            onDismissRequest = { removing = null },
            title = { Text("移除「${d.name}」？") },
            text = { Text("它会被退出登录，之后连接要重新输配对码。") },
            confirmButton = { TextButton(onClick = { removing = null; acct.removeDevice(d) }) { Text("移除", color = MaterialTheme.colorScheme.error) } },
            dismissButton = { TextButton(onClick = { removing = null }) { Text("取消") } },
        )
    }
}

/// The account's ways to sign in: each bound one can be unbound (not the last), each missing one bound.
@Composable
private fun SignInMethodsGroup(acct: AccountModel) {
    val context = LocalContext.current
    val st = acct.status
    val only = (st?.identities?.size ?: 0) <= 1
    var unlinking by remember { mutableStateOf<AccountIdentity?>(null) }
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

    Group("登录方式") {
        val p = acct.providers
        if (st?.identity("password") != null) {
            method("password", "用户名和密码", false) {}
            Divider()
        }
        if (p?.gitHubOn == true || st?.identity("github") != null) {
            method("github", "GitHub", p?.gitHubOn == true) { acct.signInWithGitHub(context, link = true) }
        }
        if (p?.googleWebClientId != null || st?.identity("google") != null) {
            if (p?.gitHubOn == true || st?.identity("github") != null) Divider()
            method("google", "Google", p?.googleWebClientId != null) { acct.signInWithGoogle(context, link = true) }
        }
        if (p?.appleOn == true || st?.identity("apple") != null) {
            if (p?.gitHubOn == true || st?.identity("github") != null || p?.googleWebClientId != null || st?.identity("google") != null) Divider()
            method("apple", "Apple", p?.appleOn == true) { acct.signInWithApple(context, link = true) }
        }
    }
    Text(
        "用其中任何一种都能登录这个账号，至少要留一种。",
        style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = Modifier.padding(start = 16.dp, end = 16.dp, bottom = 12.dp),
    )

    unlinking?.let { i ->
        AlertDialog(
            onDismissRequest = { unlinking = null },
            title = { Text("解绑这个登录方式？") },
            text = { Text("解绑后不能再用它登录这个账号，以后可以重新绑定。") },
            confirmButton = { TextButton(onClick = { unlinking = null; acct.unlink(i) }) { Text("解绑", color = MaterialTheme.colorScheme.error) } },
            dismissButton = { TextButton(onClick = { unlinking = null }) { Text("取消") } },
        )
    }
}

@Composable
private fun DeviceRow(d: AccountDevice, onRemove: () -> Unit) {
    val icon: ImageVector = when (d.platform) {
        "ios" -> Icons.Outlined.PhoneIphone
        "android" -> Icons.Outlined.PhoneAndroid
        else -> Icons.Outlined.Laptop
    }
    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 12.dp)) {
        Icon(icon, null, tint = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.size(22.dp))
        Spacer(Modifier.width(12.dp))
        Text(d.name.ifEmpty { d.deviceId.take(8) }, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
        if (d.isSelf) {
            Text("本机", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        } else {
            TextButton(onClick = onRemove) { Text("移除", color = MaterialTheme.colorScheme.error) }
        }
    }
}

/// Sign in: GitHub, then Google; no username or password form.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun SignInSheet(acct: AccountModel, close: () -> Unit) {
    val state = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    val context = LocalContext.current
    LaunchedEffect(Unit) { acct.loadProviders() }
    // The answer comes back through the deep link, after the sheet handed off: close once on the account.
    LaunchedEffect(acct.signedIn) { if (acct.signedIn) close() }

    ModalBottomSheet(onDismissRequest = { acct.error = null; close() }, sheetState = state) {
        Column(Modifier.fillMaxWidth().padding(horizontal = 24.dp).navigationBarsPadding().padding(bottom = 16.dp)) {
            Text("登录 AnyRemote", style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.SemiBold)
            Spacer(Modifier.height(4.dp))
            Text("同一账号下的电脑和手机连接时不用配对码。", style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
            Spacer(Modifier.height(20.dp))
            val p = acct.providers
            when {
                p != null -> {
                    if (p.gitHubOn) {
                        ProviderButton("使用 GitHub 登录", spinning = acct.oauthInFlight == "github", enabled = !acct.working) { acct.signInWithGitHub(context) }
                        Spacer(Modifier.height(10.dp))
                    }
                    if (p.googleWebClientId != null) {
                        ProviderButton("使用 Google 登录", spinning = acct.oauthInFlight == "google", enabled = !acct.working) { acct.signInWithGoogle(context) }
                    }
                    if (p.appleOn) {
                        if (p.gitHubOn || p.googleWebClientId != null) Spacer(Modifier.height(10.dp))
                        ProviderButton("使用 Apple 登录", spinning = acct.oauthInFlight == "apple", enabled = !acct.working) { acct.signInWithApple(context) }
                    }
                }
                acct.providersFailed -> {
                    Text("连不上账号服务", fontWeight = FontWeight.SemiBold)
                    Text("检查一下网络，再试一次。", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    Spacer(Modifier.height(10.dp))
                    OutlinedButton(onClick = { acct.loadProviders() }, modifier = Modifier.fillMaxWidth().height(50.dp)) { Text("重试") }
                }
                else -> Row(Modifier.fillMaxWidth().height(110.dp), horizontalArrangement = Arrangement.Center, verticalAlignment = Alignment.CenterVertically) {
                    CircularProgressIndicator(Modifier.size(22.dp), strokeWidth = 2.dp)
                }
            }
            acct.error?.let {
                Spacer(Modifier.height(10.dp))
                Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodyMedium)
            }
        }
    }
}

/// A full-width outlined button for signing in another way; spins while its sign-in is under way.
@Composable
private fun ProviderButton(label: String, spinning: Boolean, enabled: Boolean, onClick: () -> Unit) {
    OutlinedButton(onClick = onClick, enabled = enabled, modifier = Modifier.fillMaxWidth().height(50.dp)) {
        if (spinning) CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp)
        else Text(label)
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
                Text("恢复码是注册时给你的那串字符。用它可以不经别的设备批准，直接让这台手机加入。", style = MaterialTheme.typography.bodyMedium)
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
                Text("批准后，它连你账号下的电脑不用配对码。", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        },
        confirmButton = { TextButton(enabled = !acct.busy, onClick = { acct.approve(a) }) { Text("批准") } },
        dismissButton = { TextButton(enabled = !acct.busy, onClick = { acct.deny(a) }) { Text("拒绝", color = MaterialTheme.colorScheme.error) } },
    )
}
