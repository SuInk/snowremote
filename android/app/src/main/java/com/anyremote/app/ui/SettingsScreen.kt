package com.anyremote.app.ui

import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.pm.PackageManager
import android.widget.Toast
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.outlined.Notifications
import androidx.compose.material.icons.outlined.ChatBubbleOutline
import androidx.compose.material.icons.outlined.ContentCopy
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
import androidx.compose.runtime.LaunchedEffect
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
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.foundation.layout.size
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.AccountCircle
import androidx.compose.material.icons.outlined.Devices
import androidx.compose.material.icons.filled.MoreVert
import androidx.compose.material.icons.outlined.DesktopWindows
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.IconButton
import com.anyremote.app.core.orderedDevices
import androidx.compose.material.icons.outlined.Hub
import androidx.compose.material.icons.outlined.Laptop
import androidx.compose.material.icons.outlined.PhoneAndroid
import androidx.compose.material.icons.outlined.PhoneIphone
import com.anyremote.app.core.ACCOUNT_SERVICE
import com.anyremote.app.core.GroupDevice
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
import androidx.compose.runtime.LaunchedEffect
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
    val devices = model.linkedDevices
    val deviceCount = 1 + if (devices.isEmpty()) model.computers.first.size else devices.count { !it.isSelf }
    LaunchedEffect(model.account.signedIn) {
        if (!model.account.signedIn && page == "account") page = null
    }
    LaunchedEffect(model.openDevicesPage) {
        if (model.openDevicesPage) {
            page = "devices"
            model.openDevicesPage = false
        }
    }
    LaunchedEffect(model.openAccountPage) {
        if (model.openAccountPage) {
            page = if (model.account.signedIn) "account" else "signin"
            model.openAccountPage = false
        }
    }
    Scaffold(topBar = { TopAppBar(title = { Text("设置", style = MaterialTheme.typography.headlineMedium, fontWeight = FontWeight.Bold) }) }) { inner ->
        LazyColumn(contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = inner.calculateTopPadding() + 8.dp, bottom = 24.dp)) {
            item {
                Group("") {
                    val acct = model.account
                    AccountRow(
                        { AccountAvatar(acct, 40.dp) },
                        if (acct.signedIn) acct.profile.name.ifEmpty { "SnowRemote 账号" } else "登录 SnowRemote",
                        if (acct.signedIn) accountSub(model) else "可选，也可以直接用匹配码关联设备",
                    ) { page = if (acct.signedIn) "account" else "signin" }
                    Divider(56.dp)
                    IconRow(Icons.Outlined.Devices, "设备互联", "设备组、Tailscale、WireGuard", value = if (deviceCount > 0) "$deviceCount" else "") { page = "devices" }
                    Divider(56.dp)
                    IconRow(Icons.Outlined.Hub, "关联新设备", "生成或输入 6 位匹配码") { page = "pair" }
                    Divider(56.dp)
                    IconRow(Icons.Outlined.Tune, "画面与操作") { page = "display" }
                    Divider(56.dp)
                    IconRow(Icons.Outlined.Key, "凭证") { page = "keys" }
                }
            }
            item {
                Group("") {
                    val count = model.announcements.unread
                    IconRow(Icons.Outlined.Notifications, "消息中心", value = if (count > 0) "$count 条未读" else "") { page = "messages" }
                    Divider(56.dp)
                    IconRow(Icons.Outlined.ChatBubbleOutline, "反馈") { page = "feedback" }
                    Divider(56.dp)
                    IconRow(
                        Icons.Outlined.Info,
                        "关于 SnowRemote",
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
        "messages" -> MessageCenter(model, back)
        "feedback" -> FeedbackPage(model, close = back)
        "own" -> OwnNetworksPage(model, back)
        "account" -> {
            var editingProfile by remember { mutableStateOf(false) }
            val canEdit = model.account.signedIn && !model.account.pending && model.account.status?.active == true
            SubPage(
                "SnowRemote 账号",
                back,
                action = {
                    if (canEdit) TextButton(onClick = { editingProfile = true }) { Text("编辑") }
                },
            ) { item { AccountGroup(model) } }
            if (editingProfile) ProfileEditPage(model.account) { editingProfile = false }
        }
        "signin" -> SignInPage(model, back)
        "pair" -> PairPage(model, back)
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
                    Row2("官方网站", "snowremote.com", onClick = { uri.openUri("https://snowremote.com") })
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
    val acct = model.group
    var editingComputer by remember { mutableStateOf<Computer?>(null) }
    var removing by remember { mutableStateOf<GroupDevice?>(null) }
    var pairing by remember { mutableStateOf(false) }
    val local = GroupDevice(model.deviceId, model.deviceName(), "android", isSelf = true, online = true)
    val computersById = model.computers.first.associateBy { it.id }
    val baseLinked = model.linkedDevices
    val allDevices = if (baseLinked.isEmpty()) {
        computersById.values.map { GroupDevice(it.id, it.name, "desktop", online = it.found) }
    } else {
        val known = baseLinked.map { it.deviceId }.toSet()
        baseLinked + computersById.values.filter { it.id !in known }.map { GroupDevice(it.id, it.name, "desktop", online = it.found) }
    }
    val devices = orderedDevices(allDevices, local)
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

    fun deviceIps(comp: Computer?): List<String> {
        val ep = comp?.nearby?.endpoint?.takeIf { it.isNotBlank() } ?: comp?.saved?.endpoints.orEmpty()
        return ep.split(",")
            .map { it.trim().substringBeforeLast(":") }
            .filter { it.isNotEmpty() && it != "127.0.0.1" && !it.endsWith(".group.invalid") }
            .distinct()
    }

    var netSubPage by remember { mutableStateOf<String?>(null) }
    val tn = model.tailnet
    val st = tn.status

    SubPage("设备互联", close) {
        item {
            Group("设备组") {
                devices.forEachIndexed { idx, d ->
                    if (idx > 0) Divider(56.dp)
                    androidx.compose.runtime.key(d.deviceId) {
                        val title = model.title(d).ifEmpty { "设备" }
                        val pc = if (d.isPhone || d.isSelf) null else computersById[d.deviceId]
                            ?: Computer(id = d.deviceId, name = title, reach = Computer.Reach.OFFLINE, onAccount = acct.joined)
                        val current = model.connection.connected && model.connection.host.hostId == d.deviceId
                        val connected = current || model.retainedHost(d.deviceId)
                        val ips = if (d.isSelf) (lanIps.map { it.second } + tailnetIps + wgIps).distinct() else deviceIps(pc)
                        val status = when {
                            d.isSelf -> "本机"
                            connected -> "已连接"
                            d.online || pc?.found == true -> "在线"
                            else -> "离线"
                        }
                        var menu by remember { mutableStateOf(false) }
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            modifier = Modifier.fillMaxWidth().heightIn(min = 72.dp)
                                .clickable { if (pc != null) editingComputer = pc else menu = true }
                                .padding(start = 16.dp, top = 8.dp, bottom = 8.dp),
                        ) {
                            val icon = when (d.platform) {
                                "ios" -> Icons.Outlined.PhoneIphone
                                "android" -> Icons.Outlined.PhoneAndroid
                                else -> Icons.Outlined.DesktopWindows
                            }
                            Icon(icon, null, tint = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.size(30.dp))
                            Spacer(Modifier.width(14.dp))
                            Column(Modifier.weight(1f).padding(end = 6.dp)) {
                                Text(title, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                Row(verticalAlignment = Alignment.CenterVertically) {
                                    Text(if (!d.isPhone && model.upgradeForPairing(d.deviceId)) "$status · 升级电脑端可用匹配码" else status, style = MaterialTheme.typography.bodySmall,
                                        color = if (connected) PairGreen else MaterialTheme.colorScheme.onSurfaceVariant)
                                    if (d.deviceId in hasUnlock) {
                                        Spacer(Modifier.width(4.dp))
                                        Icon(Icons.Outlined.Key, "已保存开机密码", modifier = Modifier.size(14.dp))
                                    }
                                }
                            }
                            if (d.isSelf) {
                                Button(
                                    onClick = {
                                        if (acct.state?.request.isNullOrEmpty() && acct.state?.code.isNullOrEmpty()) acct.command("create")
                                        pairing = true
                                    },
                                    colors = ButtonDefaults.buttonColors(containerColor = PairGreen, contentColor = Color.White),
                                    contentPadding = PaddingValues(horizontal = 12.dp, vertical = 6.dp),
                                ) { Text("查看匹配码", style = MaterialTheme.typography.labelLarge) }
                            }
                            Box {
                                IconButton(onClick = { menu = true }) { Icon(Icons.Filled.MoreVert, "$title 的更多操作", tint = MaterialTheme.colorScheme.onSurfaceVariant) }
                                DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                                    if (pc != null) DropdownMenuItem(text = { Text("编辑") }, onClick = { menu = false; editingComputer = pc })
                                    ips.forEach { ip ->
                                        DropdownMenuItem(text = { Text("复制 $ip") }, onClick = { menu = false; copyIp(ip) })
                                    }
                                    if (d.deviceId.isNotEmpty()) DropdownMenuItem(text = { Text("复制设备编号") }, onClick = {
                                        menu = false
                                        val clip = ctx.getSystemService(Context.CLIPBOARD_SERVICE) as? ClipboardManager
                                        clip?.setPrimaryClip(ClipData.newPlainText("设备编号", d.deviceId))
                                    })
                                    if (connected) DropdownMenuItem(text = { Text("断开连接") }, onClick = {
                                        menu = false
                                        if (current) model.disconnect() else model.core?.disconnectRetained(d.deviceId)
                                    })
                                    if (model.canRemoveDevice(d.deviceId, isSelf = d.isSelf)) DropdownMenuItem(
                                        text = { Text(if (d.isSelf) "退出设备组" else "移除设备", color = MaterialTheme.colorScheme.error) },
                                        onClick = { menu = false; removing = d },
                                    )
                                }
                            }
                        }
                    }
                }
                Divider(56.dp)
                IconRow(Icons.Outlined.Hub, "关联新设备…", "输入对方的 6 位匹配码一步直连") { pairing = true }
            }
            Note("在一台设备上查看匹配码，在另一台设备上输入 6 位数字即可一步直连。")
        }

        item {
            Group("电脑端下载") {
                IconRow(Icons.Outlined.DesktopWindows, "发送电脑端下载链接", "发到微信文件传输助手或电脑打开") {
                    val send = android.content.Intent(android.content.Intent.ACTION_SEND).apply {
                        type = "text/plain"
                        putExtra(android.content.Intent.EXTRA_TEXT, "在电脑打开下载 SnowRemote：https://snowremote.com")
                    }
                    runCatching { ctx.startActivity(android.content.Intent.createChooser(send, "发送下载链接到电脑")) }
                }
                Divider(56.dp)
                IconRow(Icons.Outlined.ContentCopy, "复制官网网址", "snowremote.com") {
                    copyIp("https://snowremote.com")
                }
            }
            Note("在电脑浏览器访问 snowremote.com 下载 macOS、Windows 或 Linux 客户端。")
        }

        item {
            Group("Tailscale") {
                val a = st.shown
                when {
                    a != null -> AccountRow({ TailnetAvatar(a, 40.dp) }, a.title, if (tn.leaving) "正在退出…" else a.detail) { netSubPage = "tailnet" }
                    tn.leaving -> TwoLines("正在退出…", "", MaterialTheme.colorScheme.onSurfaceVariant) {}
                    else -> {
                        TwoLines("登录 Tailscale", if (tn.wantLogin) "正在等待登录…" else "用 Google、GitHub、Apple 等", MaterialTheme.colorScheme.primary) { tn.login(ctx) }
                        Divider()
                        IconRow(Icons.Outlined.Hub, "用自建服务器", "自己用 Headscale 搭的") { netSubPage = "headscale" }
                    }
                }
            }
        }

        item {
            Group("其他网络") {
                IconRow(Icons.Outlined.Key, "WireGuard", if (model.wireguard.on) "已开启" else "未开启") { netSubPage = "wireguard" }
                Divider(56.dp)
                OtherNetworksRow { netSubPage = "address" }
            }
        }

        // Local device IP addresses integrated directly into 设备互联 (tap to copy).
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

    if (pairing) PairPage(model) { pairing = false }
    when (netSubPage) {
        "tailnet" -> TailnetAccountPage(model) { netSubPage = null }
        "headscale" -> HeadscaleSignInPage(model) { netSubPage = null }
        "wireguard" -> WireGuardPage(model) { netSubPage = null }
        "address" -> OtherNetworkPage(model) { netSubPage = null }
    }
    editingComputer?.let { c -> ComputerEditPage(model, c) { editingComputer = null } }
    removing?.let { d ->
        AlertDialog(
            onDismissRequest = { removing = null },
            title = { Text(if (d.isSelf) "退出设备组？" else "移除「${model.title(d)}」？") },
            text = { Text(model.removeDeviceMessage(d.deviceId, d.isSelf)) },
            confirmButton = { TextButton(onClick = { removing = null; model.removeLinkedDevice(d.deviceId, d.isSelf) }) { Text(if (d.isSelf) "退出" else "移除", color = MaterialTheme.colorScheme.error) } },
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
            Group("SnowRemote 远程画面") {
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


@Composable
internal fun PairPage(model: AppModel, close: () -> Unit) {
    val done = { close() }
    Dialog(onDismissRequest = done, properties = DialogProperties(usePlatformDefaultWidth = false)) { PairScreen(model, done) }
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
