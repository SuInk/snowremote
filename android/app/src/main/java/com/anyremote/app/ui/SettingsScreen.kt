package com.anyremote.app.ui

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.pm.PackageManager
import android.widget.Toast
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.outlined.ChatBubbleOutline
import androidx.compose.material.icons.outlined.Lan
import androidx.compose.material.icons.outlined.Tune
import androidx.compose.material.icons.outlined.Visibility
import com.anyremote.app.stream.NetworkStatus
import com.anyremote.app.stream.PipMode
import com.anyremote.app.stream.StreamQuality
import java.net.Inet4Address
import java.net.NetworkInterface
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
import com.anyremote.app.core.ACCOUNT_SERVICE
import com.anyremote.app.core.AccountDevice
import com.anyremote.app.core.Computer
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
                    IconRow(Icons.Outlined.Tune, "画面与操作") { page = "display" }
                    Divider(56.dp)
                    IconRow(Icons.Outlined.Key, "凭证") { page = "keys" }
                }
            }
            item {
                Group("") {
                    IconRow(Icons.Outlined.ChatBubbleOutline, "反馈") { page = "feedback" }
                    Divider(56.dp)
                    IconRow(
                        Icons.Outlined.Info,
                        "关于 AnyRemote",
                        value = model.updater.available?.let { "有新版 v${it.version}" } ?: appVersion(),
                    ) { page = "about" }
                }
            }
        }
    }
    val back = { page = null }
    when (page) {
        "network" -> NetworkAccountsPage(model, back)
        "devices" -> MyDevicesPage(model, back)
        "display" -> DisplayPreferencesPage(back)
        "feedback" -> FeedbackPage(model, close = back)
        "own" -> OwnNetworksPage(model, back)
        "signin" -> SignInPage(model, back)
        "keys" -> Dialog(onDismissRequest = back, properties = DialogProperties(usePlatformDefaultWidth = false)) { SshCredentialsScreen(model, back) }
        "about" -> SubPage("关于", back) {
            item {
                val up = model.updater
                Group("") {
                    Row2("版本", "${appVersion()}（安卓版）")
                    Divider()
                    Row2(
                        "检查更新",
                        when {
                            up.checking -> "正在检查…"
                            up.downloading -> "正在下载…"
                            up.available != null -> "发现新版本 v${up.available!!.version}"
                            else -> "立即检查"
                        },
                        color = if (up.available != null) MaterialTheme.colorScheme.primary else Color.Unspecified,
                        onClick = {
                            if (up.available != null) up.openDialog() else up.check(manual = true)
                        },
                    )
                    Divider()
                    Row2("本机 ID", model.deviceId.take(12))
                }
                up.statusMessage?.let { Note(it) }
                Note("全程端到端加密")
                val uri = LocalUriHandler.current
                Group("") {
                    SwitchRow("匿名使用统计", "用随机安装标识统计活跃量，发送平台、版本和登录状态", model.anonymousActivity) {
                        model.changeAnonymousActivity(it)
                    }
                    Divider()
                    Row2("隐私政策", "查看", onClick = { uri.openUri("$ACCOUNT_SERVICE/privacy") })
                }
            }
        }
    }
}

/// 设置 › 我的设备: all devices on the account (or local/Tailscale computers) and local IP addresses.
@Composable
private fun MyDevicesPage(model: AppModel, close: () -> Unit) {
    val ctx = LocalContext.current
    val acct = model.account
    var editingComputer by remember { mutableStateOf<Computer?>(null) }
    var removing by remember { mutableStateOf<AccountDevice?>(null) }
    val accountDevices = if (acct.signedIn && !acct.pending) acct.status?.devices.orEmpty() else emptyList()
    val computersById = model.computers.first.associateBy { it.id }
    val onlineIds = model.computers.first.filter { it.found }.map { it.id }.toSet()
    val hasUnlock = model.unlock.savedIds

    val lanIps = remember {
        runCatching {
            NetworkInterface.getNetworkInterfaces()?.toList().orEmpty()
                .filter { it.isUp && !it.isLoopback }
                .flatMap { iface ->
                    iface.inetAddresses.toList()
                        .filterIsInstance<Inet4Address>()
                        .filter { !it.isLoopbackAddress && !it.isLinkLocalAddress }
                        .mapNotNull { addr -> addr.hostAddress?.let { iface.name to it } }
                }
        }.getOrDefault(emptyList())
    }
    val tailnetIps = model.tailnet.status.ips.orEmpty()
    val wgIps = model.wireguard.status.addresses.orEmpty()

    fun copyIp(ip: String) {
        val cm = ctx.getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager
        cm?.setPrimaryClip(ClipData.newPlainText("IP", ip))
        Toast.makeText(ctx, "已复制 $ip", Toast.LENGTH_SHORT).show()
    }

    fun deviceIps(comp: Computer?): String {
        val ep = comp?.nearby?.endpoint?.ifEmpty { comp.saved?.endpoints.orEmpty() }.orEmpty()
        return ep.split(",")
            .map { it.trim().substringBeforeLast(":") }
            .filter { it.isNotEmpty() && it != "127.0.0.1" }
            .distinct()
            .take(2)
            .joinToString(" · ")
    }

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
                        val ipSub = if (d.isSelf) {
                            (lanIps.map { it.second } + tailnetIps).distinct().take(2).joinToString(" · ")
                        } else deviceIps(comp)
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            modifier = Modifier
                                .fillMaxWidth()
                                .let { if (comp != null) it.clickable { editingComputer = comp } else it }
                                .padding(start = 16.dp, end = if (d.isSelf) 16.dp else 4.dp, top = 10.dp, bottom = 10.dp),
                        ) {
                            Icon(icon, null, tint = if (d.isSelf) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.size(22.dp))
                            Spacer(Modifier.width(14.dp))
                            Column(Modifier.weight(1f)) {
                                Text(title, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                if (ipSub.isNotEmpty()) {
                                    Text(ipSub, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                }
                            }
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
                        val ipSub = deviceIps(c)
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            modifier = Modifier.fillMaxWidth().clickable { editingComputer = c }.padding(horizontal = 16.dp, vertical = 12.dp),
                        ) {
                            Icon(Icons.Outlined.Laptop, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(22.dp))
                            Spacer(Modifier.width(14.dp))
                            Column(Modifier.weight(1f)) {
                                Text(c.name, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                if (ipSub.isNotEmpty()) {
                                    Text(ipSub, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                }
                            }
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

        // Local device IP addresses integrated directly into 我的设备 (tap to copy).
        item {
            Group("本机 IP") {
                var rowIdx = 0
                if (lanIps.isEmpty() && tailnetIps.isEmpty() && wgIps.isEmpty()) {
                    Row2("本机地址", "未连接网络")
                } else {
                    lanIps.forEach { (iface, ip) ->
                        if (rowIdx++ > 0) Divider()
                        Row2("局域网 ($iface)", ip, onClick = { copyIp(ip) })
                    }
                    tailnetIps.forEachIndexed { i, ip ->
                        if (rowIdx++ > 0) Divider()
                        val label = (model.tailnet.status.shown?.service ?: "Tailscale") + if (tailnetIps.size > 1) " ${i + 1}" else ""
                        Row2(label, ip, onClick = { copyIp(ip) })
                    }
                    wgIps.forEachIndexed { i, ip ->
                        if (rowIdx++ > 0) Divider()
                        val label = "WireGuard" + if (wgIps.size > 1) " ${i + 1}" else ""
                        Row2(label, ip, onClick = { copyIp(ip) })
                    }
                }
            }
            Note("轻点任意 IP 地址即可复制。")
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

/// 设置 › 画面与操作: global defaults for PiP, stream quality, and pinned network HUD.
@Composable
private fun DisplayPreferencesPage(close: () -> Unit) {
    val ctx = LocalContext.current
    val prefs = remember { ctx.getSharedPreferences("anyremote", Context.MODE_PRIVATE) }
    val pipSupported = remember { ctx.packageManager.hasSystemFeature(PackageManager.FEATURE_PICTURE_IN_PICTURE) }
    var pipMode by remember { mutableStateOf(PipMode.read(prefs)) }
    var quality by remember { mutableStateOf(StreamQuality.of(prefs.getString(StreamQuality.KEY, null))) }
    var pinned by remember { mutableStateOf(prefs.getBoolean(NetworkStatus.PINNED, false)) }

    SubPage("画面与操作", close) {
        item {
            Group("AnyRemote 远程画面") {
                PipMode.entries.forEachIndexed { i, m ->
                    if (i > 0) Divider()
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        modifier = Modifier
                            .fillMaxWidth()
                            .let {
                                if (pipSupported) it.clickable {
                                    pipMode = m
                                    PipMode.save(prefs, m)
                                } else it
                            }
                            .padding(horizontal = 16.dp, vertical = 14.dp),
                    ) {
                        Column(Modifier.weight(1f)) {
                            Text(m.title, color = if (pipSupported) Color.Unspecified else MaterialTheme.colorScheme.onSurfaceVariant)
                            Text(m.detail, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                        if (pipSupported && m == pipMode) {
                            Spacer(Modifier.width(12.dp))
                            Icon(Icons.Filled.Check, null, tint = MaterialTheme.colorScheme.primary)
                        }
                    }
                }
            }
            if (!pipSupported) Note("这台设备不支持画中画。")
        }
        item {
            Group("默认画质") {
                StreamQuality.entries.forEachIndexed { i, q ->
                    if (i > 0) Divider()
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        modifier = Modifier
                            .fillMaxWidth()
                            .clickable {
                                quality = q
                                prefs.edit().putString(StreamQuality.KEY, q.id).apply()
                            }
                            .padding(horizontal = 16.dp, vertical = 14.dp),
                    ) {
                        Column(Modifier.weight(1f)) {
                            Text(q.title)
                            Text(q.detail, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                        if (q == quality) {
                            Spacer(Modifier.width(12.dp))
                            Icon(Icons.Filled.Check, null, tint = MaterialTheme.colorScheme.primary)
                        }
                    }
                }
            }
            Note("单独设置过画质的电脑会沿用自己的设置。")
        }
        item {
            Group("") {
                SwitchRow("始终显示网络状态", "远程画面顶部常驻帧率与延迟胶囊", pinned, Icons.Outlined.Visibility) { on ->
                    pinned = on
                    prefs.edit().putBoolean(NetworkStatus.PINNED, on).apply()
                }
            }
        }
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
