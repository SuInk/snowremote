package com.anyremote.app.ui

import androidx.compose.material.icons.outlined.ChatBubbleOutline
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.consumeWindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.imePadding
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.TextButton
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.CenterAlignedTopAppBar
import androidx.compose.material3.TopAppBar
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.foundation.layout.size
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.AccountCircle
import androidx.compose.material.icons.outlined.Devices
import androidx.compose.material.icons.outlined.Hub
import androidx.compose.material.icons.outlined.Laptop
import androidx.compose.material.icons.outlined.PhoneAndroid
import androidx.compose.material.icons.outlined.PhoneIphone
import com.anyremote.app.core.AccountDevice
import com.anyremote.app.core.Computer
import com.anyremote.app.core.unlock
import androidx.compose.material.icons.outlined.Info
import androidx.compose.material.icons.outlined.Key
import androidx.compose.material3.Icon
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.anyremote.app.core.AppModel
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.runtime.remember
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.getValue
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.material3.TextButton

/// 设置: the account, then what goes for this phone whatever computer it is on. What is a computer's own
/// (how it shows, 画质, 声音…) is in its 编辑.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SettingsScreen(model: AppModel) {
    var page by remember { mutableStateOf<String?>(null) }
    val acct = model.account
    val deviceCount = when {
        acct.signedIn && !acct.pending && !acct.status?.devices.isNullOrEmpty() -> acct.status?.devices?.size ?: 0
        !acct.signedIn && model.tailnet.status.running && model.tailnet.status.onlinePeers.isNotEmpty() -> model.tailnet.status.onlinePeers.size
        else -> model.computers.first.size
    }
    Scaffold(topBar = { TopAppBar(title = { Text("设置", style = MaterialTheme.typography.headlineMedium, fontWeight = FontWeight.Bold) }) }) { inner ->
        LazyColumn(contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = inner.calculateTopPadding() + 8.dp, bottom = 24.dp)) {
            item {
                val shown = model.tailnet.status.shown
                val remoteOn = model.tailnet.status.running || model.wireguard.status.state == "running"
                Group("") {
                    AccountRow(
                        {
                            if (acct.signedIn) AccountAvatar(acct, 52.dp)
                            else if (model.onSomeAccount) TailnetAvatar(shown, 52.dp)
                            else Icon(Icons.Outlined.AccountCircle, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(52.dp))
                        },
                        if (acct.signedIn) acct.profile.name.ifEmpty { "已登录" } else shown?.title ?: "登录",
                        when {
                            acct.signedIn && model.tailnet.status.running && !acct.pending -> "2 个账号已连接"
                            acct.signedIn && !remoteOn && !acct.pending -> "${accountSub(model)} · 仅限同一 Wi‑Fi"
                            acct.signedIn -> accountSub(model)
                            model.onSomeAccount -> "${shown?.service ?: "Tailscale"} ${if (model.tailnet.status.running) "已连接" else "没连上"}"
                            else -> "登录后，在外面也能连电脑"
                        },
                    ) { page = if (model.onSomeAccount) "network" else "signin" }
                }
            }
            item {
                Group("") {
                    IconRow(Icons.Outlined.Devices, "我的设备", value = if (deviceCount > 0) "$deviceCount" else "") { page = "devices" }
                    Divider(56.dp)
                    if (!model.onSomeAccount) {
                        IconRow(Icons.Outlined.Hub, "自己的网络", "Headscale、WireGuard 等") { page = "own" }
                        Divider(56.dp)
                    }
                    IconRow(Icons.Outlined.Key, "凭证") { page = "keys" }
                }
            }
            item {
                Group("") {
                    IconRow(Icons.Outlined.ChatBubbleOutline, "反馈") { page = "feedback" }
                    Divider(56.dp)
                    IconRow(Icons.Outlined.Info, "关于 AnyRemote", value = appVersion()) { page = "about" }
                }
            }
        }
    }
    val back = { page = null }
    when (page) {
        "network" -> NetworkAccountsPage(model, back)
        "devices" -> MyDevicesPage(model, back)
        "feedback" -> FeedbackPage(model, close = back)
        "own" -> OwnNetworksPage(model, back)
        "signin" -> SignInPage(model, back)
        "keys" -> Dialog(onDismissRequest = back, properties = DialogProperties(usePlatformDefaultWidth = false)) { SshCredentialsScreen(model, back) }
        "about" -> SubPage("关于", back) {
            item {
                Group("") {
                    Row2("版本", "${appVersion()}（安卓预览版）")
                    Divider()
                    Row2("本机 ID", model.deviceId.take(12))
                }
                Note("全程端到端加密")
            }
        }
    }
}

/// 设置 › 我的设备: all devices on the account (or local/Tailscale computers), tap a computer to edit.
@Composable
private fun MyDevicesPage(model: AppModel, close: () -> Unit) {
    val acct = model.account
    var editingComputer by remember { mutableStateOf<Computer?>(null) }
    var removing by remember { mutableStateOf<AccountDevice?>(null) }
    val accountDevices = if (acct.signedIn && !acct.pending) acct.status?.devices.orEmpty() else emptyList()
    val computersById = model.computers.first.associateBy { it.id }
    val onlineIds = model.computers.first.filter { it.found }.map { it.id }.toSet()
    val hasUnlock = model.unlock.savedIds

    SubPage("我的设备", close) {
        if (accountDevices.isNotEmpty()) {
            val sorted = accountDevices.sortedWith(compareByDescending<AccountDevice> { it.isSelf }.thenBy { model.title(it) })
            item {
                Group("") {
                    sorted.forEachIndexed { i, d ->
                        if (i > 0) Divider(56.dp)
                        val title = model.title(d).ifEmpty { "设备" }
                        val status = when {
                            d.isSelf -> "本机"
                            d.deviceId in onlineIds -> "在线"
                            else -> ""
                        }
                        val icon = when (d.platform) {
                            "ios" -> Icons.Outlined.PhoneIphone
                            "android" -> Icons.Outlined.PhoneAndroid
                            else -> Icons.Outlined.Laptop
                        }
                        val comp = if (!d.isPhone) computersById[d.deviceId] ?: Computer(id = d.deviceId, name = title, reach = Computer.Reach.OFFLINE, onAccount = true) else null
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            modifier = Modifier
                                .fillMaxWidth()
                                .let { if (comp != null) it.clickable { editingComputer = comp } else it }
                                .padding(start = 16.dp, end = if (d.isSelf) 16.dp else 4.dp, top = 10.dp, bottom = 10.dp),
                        ) {
                            Icon(icon, null, tint = if (d.isSelf) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.size(22.dp))
                            Spacer(Modifier.width(14.dp))
                            Text(title, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
                            if (!d.isPhone && d.deviceId in hasUnlock) {
                                Icon(Icons.Outlined.Key, "已保存开机密码", tint = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.size(16.dp))
                                Spacer(Modifier.width(6.dp))
                            }
                            if (status.isNotEmpty()) {
                                Text(status, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                            }
                            if (!d.isSelf) {
                                TextButton(onClick = { removing = d }) { Text("移除", color = MaterialTheme.colorScheme.error) }
                            }
                        }
                    }
                }
                Note("点击电脑可编辑名称、连接设置与开机密码。")
            }
        } else if (model.computers.first.isNotEmpty()) {
            item {
                Group("") {
                    model.computers.first.forEachIndexed { i, c ->
                        if (i > 0) Divider(56.dp)
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            modifier = Modifier.fillMaxWidth().clickable { editingComputer = c }.padding(horizontal = 16.dp, vertical = 12.dp),
                        ) {
                            Icon(Icons.Outlined.Laptop, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(22.dp))
                            Spacer(Modifier.width(14.dp))
                            Text(c.name, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
                            if (c.id in hasUnlock) {
                                Icon(Icons.Outlined.Key, "已保存开机密码", tint = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.size(16.dp))
                                Spacer(Modifier.width(6.dp))
                            }
                            if (c.found) {
                                Text("在线", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                            }
                        }
                    }
                }
                Note("点击电脑可编辑名称、连接设置与开机密码。")
            }
        } else {
            item { Note("还没有设备。在「电脑」页添加或登录账号即可显示。") }
        }
    }

    editingComputer?.let { c -> ComputerEditPage(model, c) { editingComputer = null } }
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

/// The one sign-in page, over whatever asked for it.
@Composable
internal fun SignInPage(model: AppModel, close: () -> Unit) {
    val done = { model.account.error = null; close() }
    Dialog(onDismissRequest = done, properties = DialogProperties(usePlatformDefaultWidth = false)) { SignInScreen(model, done) }
}

/// A full-screen page one level down in 设置, with 返回.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun SubPage(title: String, onClose: () -> Unit, back: String = "返回", action: @Composable () -> Unit = {}, content: androidx.compose.foundation.lazy.LazyListScope.() -> Unit) {
    Dialog(onDismissRequest = onClose, properties = DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false)) {
        PageStatusBar()
        BackHandler(onBack = onClose)
        Scaffold(topBar = {
            CenterAlignedTopAppBar(
                title = { Text(title) },
                navigationIcon = { TextButton(onClick = onClose) { Text(back) } },
                actions = { action() },
            )
        }) { inner ->
            LazyColumn(
                contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = inner.calculateTopPadding() + 8.dp, bottom = inner.calculateBottomPadding() + 24.dp),
                modifier = Modifier.consumeWindowInsets(inner).imePadding().fillMaxSize(),
                content = content,
            )
        }
    }
}

@Composable
internal fun Group(title: String, content: @Composable () -> Unit) {
    Column(Modifier.padding(bottom = 20.dp)) {
        if (title.isNotEmpty()) Text(title, style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(start = 16.dp, bottom = 6.dp))
        Surface(modifier = Modifier.fillMaxWidth(), shape = RoundedCornerShape(14.dp), color = MaterialTheme.colorScheme.surfaceContainer, contentColor = MaterialTheme.colorScheme.onSurface) {
            Column { content() }
        }
    }
}

/// Asked before something is deleted.
@Composable
internal fun ConfirmDialog(title: String, text: String, action: String, dismiss: () -> Unit, confirm: () -> Unit) = AlertDialog(
    onDismissRequest = dismiss,
    title = { Text(title) },
    text = { Text(text) },
    confirmButton = { TextButton(onClick = { dismiss(); confirm() }) { Text(action, color = MaterialTheme.colorScheme.error) } },
    dismissButton = { TextButton(onClick = dismiss) { Text("取消") } },
)

@Composable
internal fun Divider(start: Dp = 16.dp) = HorizontalDivider(Modifier.padding(start = start), color = MaterialTheme.colorScheme.outlineVariant)

@Composable
internal fun Row2(label: String, value: String, color: Color = Color.Unspecified, onClick: (() -> Unit)? = null) {
    Row(
        verticalAlignment = Alignment.CenterVertically,
        modifier = Modifier
            .fillMaxWidth()
            .let { if (onClick != null) it.clickable(onClick = onClick) else it }
            .padding(horizontal = 16.dp, vertical = 14.dp),
    ) {
        Text(label, color = color, modifier = Modifier.weight(1f))
        Spacer(Modifier.width(12.dp))
        Text(value, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
    }
}

/// The version this app was built as (build.gradle.kts).
@Composable
internal fun appVersion(): String {
    val ctx = androidx.compose.ui.platform.LocalContext.current
    return remember { ctx.packageManager.getPackageInfo(ctx.packageName, 0).versionName.orEmpty() }
}
