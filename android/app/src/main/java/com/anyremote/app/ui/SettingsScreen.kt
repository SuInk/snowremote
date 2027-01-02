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
import com.anyremote.app.stream.ControlMode
import com.anyremote.app.stream.JoystickAction
import com.anyremote.app.stream.JoystickSpeed
import com.anyremote.app.stream.LeftStickKeys
import com.anyremote.app.stream.NetworkStatus
import com.anyremote.app.stream.PipMode
import com.anyremote.app.stream.StreamCodecPref
import com.anyremote.app.stream.StreamFpsPref
import com.anyremote.app.stream.StreamQuality
import com.anyremote.app.stream.StreamTitlePref
import java.net.Inet4Address
import java.net.NetworkInterface
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.consumeWindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.imePadding
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.OutlinedTextField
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
import androidx.compose.material.icons.outlined.PictureInPictureAlt
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import com.anyremote.app.core.AnnouncementsModel
import com.anyremote.app.core.NotificationKind
import com.anyremote.app.core.say
import androidx.compose.ui.unit.sp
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
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.layout.statusBarsPadding

/// 设置: the account, then what goes for this phone whatever computer it is on. What is a computer's own
/// (how it shows, 画质, 声音…) is in its 编辑.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SettingsScreen(model: AppModel) {
    var page by remember { mutableStateOf<String?>(null) }
    val devices = model.linkedDevices
    val localId = model.deviceId
    val deviceCount = 1 + (devices.filterNot { it.isSelf }.map { it.deviceId } + model.computers.first.map { it.id })
        .distinct().count { it != localId }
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
    val ctx = LocalContext.current
    val prefs = remember(ctx) { ctx.getSharedPreferences("anyremote", Context.MODE_PRIVATE) }
    val pipSupported = remember(ctx) { ctx.packageManager.hasSystemFeature(PackageManager.FEATURE_PICTURE_IN_PICTURE) }
    var pipMode by remember(page) { mutableStateOf(PipMode.read(prefs)) }
    Scaffold(topBar = { PageHeader(say("设置", "Settings")) }) { inner ->
        LazyColumn(contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = inner.calculateTopPadding() + 12.dp, bottom = 12.dp)) {
            item {
                Group("") {
                    val acct = model.account
                    AccountRow(
                        {
                            if (acct.signedIn) AccountAvatar(acct, 40.dp)
                            else Icon(Icons.Outlined.AccountCircle, null, Modifier.size(40.dp), tint = MaterialTheme.colorScheme.primary)
                        },
                        if (acct.signedIn) acct.profile.name.ifEmpty { say("SnowRemote 账号", "SnowRemote account") } else say("登录 SnowRemote", "Sign in to SnowRemote"),
                        when {
                            !acct.signedIn && acct.sessionEnded -> say("SnowRemote 已退出，轻点重新登录", "Signed out of SnowRemote. Tap to sign in again.")
                            !acct.signedIn -> say("登录后同步电脑列表", "Sign in to sync computers")
                            acct.pending -> say("等待设备批准", "Waiting for device approval")
                            else -> say("管理账号与设备", "Manage account and devices")
                        },
                    ) { page = if (acct.signedIn) "account" else "signin" }
                    Divider(56.dp)
                    IconRow(Icons.Outlined.Devices, say("设备互联", "My devices"), value = "$deviceCount") { page = "devices" }
                }
            }
            item {
                Group("") {
                    IconRow(Icons.Outlined.Key, say("凭证", "Credentials")) { page = "keys" }
                }
            }
            item {
                val display = say("画面与操作", "Display and controls")
                if (pipSupported) {
                    Group("", bottom = 6.dp) {
                        SwitchRow(say("后台画中画", "Picture in Picture"), null, pipMode == PipMode.AUTOMATIC, Icons.Outlined.PictureInPictureAlt) { enabled ->
                            pipMode = PipMode.setAutomatic(prefs, enabled)
                        }
                    }
                    Column(Modifier.padding(horizontal = 16.dp)) {
                        Text(say("开启后，切换应用时以画中画小窗继续显示远程画面；关闭后切换应用时暂停画面。此设置对所有电脑生效。",
                            "Continue viewing in a floating window when switching apps, or turn off to pause the stream. Applies to all computers."),
                            color = MaterialTheme.colorScheme.onSurfaceVariant, fontSize = 13.sp, lineHeight = 18.sp)
                        TextButton(onClick = { page = "display" }, contentPadding = PaddingValues(0.dp)) {
                            Text(display, fontSize = 14.sp)
                        }
                    }
                } else Group("") {
                    IconRow(Icons.Outlined.Tune, display) { page = "display" }
                }
            }
            item {
                Group("") {
                    IconRow(Icons.Outlined.Notifications, say("通知设置", "Notification settings")) {
                        page = "notifications"
                    }
                    Divider(56.dp)
                    IconRow(Icons.Outlined.ChatBubbleOutline, say("反馈", "Feedback")) { page = "feedback" }
                    Divider(56.dp)
                    IconRow(
                        Icons.Outlined.Info,
                        say("关于 SnowRemote", "About SnowRemote"),
                        value = model.updater.available?.let { say("可更新至 v${it.version}", "Update to v${it.version}") } ?: appVersion(),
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
        "notifications" -> NotificationSettingsPage(model.announcements, back)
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
        "keys" -> Dialog(onDismissRequest = back, properties = DialogProperties(usePlatformDefaultWidth = false)) { SshCredentialsScreen(model, back) }
        "about" -> SubPage("关于", back) {
            item {
                val up = model.updater
                Group("") {
                    Row2("版本", appVersion())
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
                    Row2("官方网站", "snowremote.com", onClick = { uri.openUri("https://snowremote.com") })
                    Divider()
                    Row2("开源仓库", "github.com/SuInk/snowremote", onClick = { uri.openUri("https://github.com/SuInk/snowremote") })
                    Divider()
                    Row2("隐私政策", "查看", onClick = { uri.openUri("https://snowremote.com/privacy") })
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
    var editingName by remember { mutableStateOf(false) }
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

    val uri = LocalUriHandler.current
    var copiedSite by remember { mutableStateOf(false) }
    var netSubPage by remember { mutableStateOf<String?>(null) }
    val tn = model.tailnet
    val st = tn.status
    LaunchedEffect(copiedSite) {
        if (copiedSite) {
            kotlinx.coroutines.delay(1500)
            copiedSite = false
        }
    }

    SubPage(say("设备互联", "My devices"), close) {
        item {
            Group("") {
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
                                .clickable { if (d.isSelf) editingName = true else if (pc != null) editingComputer = pc else menu = true }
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
                                    Text(status, style = MaterialTheme.typography.bodySmall,
                                        color = if (connected) Color(0xFF0A9B70) else MaterialTheme.colorScheme.onSurfaceVariant)
                                    if (d.deviceId in hasUnlock) {
                                        Spacer(Modifier.width(4.dp))
                                        Icon(Icons.Outlined.Key, "已保存开机密码", modifier = Modifier.size(14.dp))
                                    }
                                }
                            }
                            Box {
                                IconButton(onClick = { menu = true }) { Icon(Icons.Filled.MoreVert, "$title 的更多操作", tint = MaterialTheme.colorScheme.onSurfaceVariant) }
                                DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                                    if (d.isSelf) DropdownMenuItem(text = { Text(say("本机名称", "Device name")) }, onClick = { menu = false; editingName = true })
                                    if (pc != null) DropdownMenuItem(text = { Text("编辑") }, onClick = { menu = false; editingComputer = pc })
                                    ips.forEach { ip ->
                                        val suffix = when {
                                            !d.isSelf -> ""
                                            ip in tailnetIps -> "（内置 Tailscale）"
                                            com.anyremote.app.core.ConnectFailure.tailscaleAddress(ip) -> "（系统 Tailscale）"
                                            else -> ""
                                        }
                                        DropdownMenuItem(text = { Text("复制 $ip$suffix") }, onClick = { menu = false; copyIp(ip) })
                                    }
                                    if (connected) DropdownMenuItem(text = { Text("断开连接") }, onClick = {
                                        menu = false
                                        if (current) model.disconnect() else model.core?.disconnectRetained(d.deviceId)
                                    })
                                    if (model.canRemoveDevice(d.deviceId, isSelf = d.isSelf)) DropdownMenuItem(
                                        text = { Text(if (d.isSelf) "解除互联" else "移除设备", color = MaterialTheme.colorScheme.error) },
                                        onClick = { menu = false; removing = d },
                                    )
                                }
                            }
                        }
                    }
                }
            }
        }

        item {
            Column(Modifier.padding(bottom = 20.dp)) {
                Surface(
                    shape = RoundedCornerShape(16.dp),
                    color = MaterialTheme.colorScheme.surfaceContainer,
                    modifier = Modifier.fillMaxWidth(),
                ) {
                    Column(Modifier.padding(horizontal = 16.dp, vertical = 14.dp)) {
                        Text(
                            "Windows 版  |  Mac 版  |  Linux 版",
                            style = MaterialTheme.typography.labelMedium,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                        Spacer(Modifier.height(4.dp))
                        Text(
                            "前往「SnowRemote」官网下载电脑版",
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                        Spacer(Modifier.height(6.dp))
                        Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth()) {
                            Text(
                                "snowremote.com",
                                style = MaterialTheme.typography.titleSmall,
                                fontWeight = FontWeight.SemiBold,
                                modifier = Modifier.clickable { uri.openUri("https://snowremote.com") },
                            )
                            Spacer(Modifier.weight(1f))
                            Text(
                                if (copiedSite) "已复制" else "复制网址",
                                style = MaterialTheme.typography.labelMedium,
                                color = MaterialTheme.colorScheme.onSurfaceVariant,
                                modifier = Modifier.clickable {
                                    copyIp("https://snowremote.com")
                                    copiedSite = true
                                },
                            )
                        }
                    }
                }
            }
        }

        item {
            Group("内置 Tailscale") {
                val a = st.shown
                when {
                    a != null -> AccountRow({ TailnetAvatar(a, 40.dp) }, a.title, if (tn.leaving) "正在退出…" else a.detail) { netSubPage = "tailnet" }
                    tn.leaving -> TwoLines("正在退出…", "", MaterialTheme.colorScheme.onSurfaceVariant) {}
                    else -> {
                        TwoLines("登录 Tailscale", if (tn.wantLogin) "正在等待登录…" else "应用内置节点，不占用系统 VPN", MaterialTheme.colorScheme.primary) { tn.login(ctx) }
                        Divider()
                        IconRow(Icons.Outlined.Hub, "使用自建服务器", "连接自建 Headscale 控制服务器") { netSubPage = "headscale" }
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
    }

    when (netSubPage) {
        "tailnet" -> TailnetAccountPage(model) { netSubPage = null }
        "headscale" -> HeadscaleSignInPage(model) { netSubPage = null }
        "wireguard" -> WireGuardPage(model) { netSubPage = null }
        "address" -> OtherNetworkPage(model) { netSubPage = null }
    }
    if (editingName) {
        var draft by remember { mutableStateOf(model.localNameOverride) }
        AlertDialog(
            onDismissRequest = { editingName = false },
            title = { Text(say("本机名称", "Device name")) },
            text = {
                OutlinedTextField(
                    value = draft, onValueChange = { if (it.length <= 64) draft = it },
                    singleLine = true, placeholder = { Text(model.defaultDeviceName) },
                    supportingText = { Text(say("用于连接请求和内置 Tailscale。留空使用系统提供的名称。", "Shown in connection requests and built-in Tailscale. Leave blank to use the system name.")) },
                )
            },
            confirmButton = { TextButton(onClick = { model.setLocalDeviceName(draft); editingName = false }) { Text(say("保存", "Save")) } },
            dismissButton = { TextButton(onClick = { editingName = false }) { Text(say("取消", "Cancel")) } },
        )
    }
    editingComputer?.let { c -> ComputerEditPage(model, c) { editingComputer = null } }
    removing?.let { d ->
        AlertDialog(
            onDismissRequest = { removing = null },
            title = { Text(if (d.isSelf) "解除互联？" else "移除「${model.title(d)}」？") },
            text = { Text(model.removeDeviceMessage(d.deviceId, d.isSelf)) },
            confirmButton = { TextButton(onClick = { removing = null; model.removeLinkedDevice(d.deviceId, d.isSelf) }) { Text(if (d.isSelf) "退出" else "移除", color = MaterialTheme.colorScheme.error) } },
            dismissButton = { TextButton(onClick = { removing = null }) { Text("取消") } },
        )
    }
}

/// 设置 › 画面与操作: global defaults (inherited by computers set to 跟随) and device-wide stream options.
@Composable
private fun DisplayPreferencesPage(close: () -> Unit) {
    val ctx = LocalContext.current
    val prefs = remember { ctx.getSharedPreferences("anyremote", Context.MODE_PRIVATE) }
    val pipSupported = remember { ctx.packageManager.hasSystemFeature(PackageManager.FEATURE_PICTURE_IN_PICTURE) }
    var controlMode by remember { mutableStateOf(ControlMode.loadDesktop(prefs)) }
    var joystickAction by remember { mutableStateOf(JoystickAction.load(prefs)) }
    var leftStickKeys by remember { mutableStateOf(LeftStickKeys.load(prefs)) }
    var joystickSpeed by remember { mutableStateOf(JoystickSpeed.load(prefs)) }
    var pipMode by remember { mutableStateOf(PipMode.read(prefs)) }
    var quality by remember { mutableStateOf(StreamQuality.of(prefs.getString(StreamQuality.KEY, null))) }
    var sound by remember { mutableStateOf(prefs.getBoolean("remoteSound", true)) }
    var privacy by remember { mutableStateOf(prefs.getBoolean("desktopPrivacy", true)) }
    var clipboard by remember { mutableStateOf(prefs.getBoolean("clipboardSync", true)) }
    var codecPref by remember { mutableStateOf(StreamCodecPref.of(prefs.getString(StreamCodecPref.KEY, null))) }
    var fpsPref by remember { mutableStateOf(StreamFpsPref.of(prefs.getInt(StreamFpsPref.KEY, 0))) }
    var titlePref by remember { mutableStateOf(StreamTitlePref.of(prefs.getString(StreamTitlePref.KEY, null))) }
    var pinned by remember { mutableStateOf(prefs.getBoolean(NetworkStatus.PINNED, false)) }
    var confirmingReset by remember { mutableStateOf(false) }

    fun resetDefaults() {
        prefs.edit()
            .remove(ControlMode.DESKTOP_KEY)
            .remove("desktopPointer")
            .remove(JoystickAction.KEY)
            .remove(LeftStickKeys.KEY)
            .remove(JoystickSpeed.KEY)
            .remove(StreamQuality.KEY)
            .remove("remoteSound")
            .remove("desktopPrivacy")
            .remove("clipboardSync")
            .remove(StreamCodecPref.KEY)
            .remove(StreamFpsPref.KEY)
            .remove(StreamTitlePref.KEY)
            .remove(NetworkStatus.PINNED)
            .remove("networkPanelX")
            .remove("networkPanelY")
            .remove("networkPanelEdge")
            .apply()
        PipMode.save(prefs, PipMode.OFF)
        controlMode = ControlMode.loadDesktop(prefs)
        joystickAction = JoystickAction.load(prefs)
        leftStickKeys = LeftStickKeys.load(prefs)
        joystickSpeed = JoystickSpeed.load(prefs)
        pipMode = PipMode.read(prefs)
        quality = StreamQuality.AUTO
        sound = true
        privacy = true
        clipboard = true
        codecPref = StreamCodecPref.AUTO
        fpsPref = StreamFpsPref.AUTO
        titlePref = StreamTitlePref.AUTO
        pinned = false
    }

    SubPage(say("画面与操作", "Display and controls"), close) {
        item {
            Group(say("默认操作方式", "Default controls")) {
                ControlMode.entries.forEachIndexed { i, m ->
                    if (i > 0) Divider()
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        modifier = Modifier
                            .fillMaxWidth()
                            .clickable {
                                controlMode = m
                                m.saveDesktop(prefs)
                            }
                            .padding(horizontal = 16.dp, vertical = 14.dp),
                    ) {
                        Text(m.title, Modifier.weight(1f))
                        if (m == controlMode) {
                            Spacer(Modifier.width(12.dp))
                            Icon(Icons.Filled.Check, null, tint = MaterialTheme.colorScheme.primary)
                        }
                    }
                }
                if (controlMode == ControlMode.JOYSTICK) {
                    Divider()
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 12.dp),
                    ) {
                        Text(say("默认摇杆布局", "Default joystick layout"), Modifier.weight(1f))
                        var open by remember { mutableStateOf(false) }
                        Box {
                            TextButton(onClick = { open = true }) { Text(joystickAction.title) }
                            DropdownMenu(open, { open = false }) {
                                JoystickAction.entries.forEach { a ->
                                    DropdownMenuItem(
                                        text = { Text(a.title) },
                                        trailingIcon = { if (a == joystickAction) Icon(Icons.Filled.Check, null) },
                                        onClick = { joystickAction = a; a.save(prefs); open = false },
                                    )
                                }
                            }
                        }
                    }
                    if (joystickAction == JoystickAction.DUAL) {
                        Divider()
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 12.dp),
                        ) {
                            Text(say("默认左摇杆按键", "Default left stick keys"), Modifier.weight(1f))
                            var open by remember { mutableStateOf(false) }
                            Box {
                                TextButton(onClick = { open = true }) { Text(leftStickKeys.title) }
                                DropdownMenu(open, { open = false }) {
                                    LeftStickKeys.entries.forEach { k ->
                                        DropdownMenuItem(
                                            text = { Text(k.title) },
                                            trailingIcon = { if (k == leftStickKeys) Icon(Icons.Filled.Check, null) },
                                            onClick = { leftStickKeys = k; k.save(prefs); open = false },
                                        )
                                    }
                                }
                            }
                        }
                    }
                    if (joystickAction.hasRightStick) {
                        Divider()
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 12.dp),
                        ) {
                            Text(say("默认指针速度", "Default pointer speed"), Modifier.weight(1f))
                            var open by remember { mutableStateOf(false) }
                            Box {
                                TextButton(onClick = { open = true }) { Text(joystickSpeed.title) }
                                DropdownMenu(open, { open = false }) {
                                    JoystickSpeed.entries.forEach { sp ->
                                        DropdownMenuItem(
                                            text = { Text(sp.title) },
                                            trailingIcon = { if (sp == joystickSpeed) Icon(Icons.Filled.Check, null) },
                                            onClick = { joystickSpeed = sp; sp.save(prefs); open = false },
                                        )
                                    }
                                }
                            }
                        }
                    }
                }
            }
            Note(say("未在「编辑电脑」中单独自定义的电脑会自动跟随这里的全局默认值。", "Computers set to Follow inherit these global defaults."))
        }
        item {
            Group(say("默认音频与协作", "Default audio & sync")) {
                SwitchRow(say("播放电脑音频", "Play computer audio"), null, sound) {
                    sound = it
                    prefs.edit().putBoolean("remoteSound", it).apply()
                }
                Divider()
                SwitchRow(say("隐私屏保", "Privacy screen"), say("控制期间将远端显示器设为黑屏（Windows 请在桌面「更多」中单独开启）", "Blank remote displays while controlling (on Windows, toggle in desktop More)."), privacy) {
                    privacy = it
                    prefs.edit().putBoolean("desktopPrivacy", it).apply()
                }
                Divider()
                SwitchRow(say("剪贴板同步", "Clipboard sync"), null, clipboard) {
                    clipboard = it
                    prefs.edit().putBoolean("clipboardSync", it).apply()
                }
            }
        }
        item {
            Group(say("SnowRemote 远程画面", "SnowRemote remote display")) {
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
            if (!pipSupported) Note(say("当前设备不支持画中画。", "This device does not support Picture in Picture."))
        }
        item {
            Group(say("默认画质", "Default quality")) {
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
            Note(say("单独设置过画质的电脑会沿用自己的设置。", "Individual computer settings override this default."))
        }
        item {
            Group(say("编码方式", "Video codec")) {
                StreamCodecPref.visibleEntries().forEachIndexed { i, c ->
                    if (i > 0) Divider()
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        modifier = Modifier
                            .fillMaxWidth()
                            .clickable {
                                codecPref = c
                                prefs.edit().putString(StreamCodecPref.KEY, c.id).apply()
                            }
                            .padding(horizontal = 16.dp, vertical = 14.dp),
                    ) {
                        Column(Modifier.weight(1f)) {
                            Text(c.title)
                            Text(c.detail, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                        if (c == codecPref) {
                            Spacer(Modifier.width(12.dp))
                            Icon(Icons.Filled.Check, null, tint = MaterialTheme.colorScheme.primary)
                        }
                    }
                }
            }
        }
        item {
            Group(say("帧率上限", "Frame rate")) {
                StreamFpsPref.entries.forEachIndexed { i, f ->
                    if (i > 0) Divider()
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        modifier = Modifier
                            .fillMaxWidth()
                            .clickable {
                                fpsPref = f
                                prefs.edit().putInt(StreamFpsPref.KEY, f.fps).apply()
                            }
                            .padding(horizontal = 16.dp, vertical = 14.dp),
                    ) {
                        Column(Modifier.weight(1f)) {
                            Text(f.title)
                            Text(f.detail, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                        if (f == fpsPref) {
                            Spacer(Modifier.width(12.dp))
                            Icon(Icons.Filled.Check, null, tint = MaterialTheme.colorScheme.primary)
                        }
                    }
                }
            }
        }
        item {
            Group(say("顶部屏幕名称", "Top screen title")) {
                StreamTitlePref.entries.forEachIndexed { i, t ->
                    if (i > 0) Divider()
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        modifier = Modifier
                            .fillMaxWidth()
                            .clickable {
                                titlePref = t
                                prefs.edit().putString(StreamTitlePref.KEY, t.id).apply()
                            }
                            .padding(horizontal = 16.dp, vertical = 14.dp),
                    ) {
                        Column(Modifier.weight(1f)) {
                            Text(t.title)
                            Text(t.detail, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                        if (t == titlePref) {
                            Spacer(Modifier.width(12.dp))
                            Icon(Icons.Filled.Check, null, tint = MaterialTheme.colorScheme.primary)
                        }
                    }
                }
            }
        }
        item {
            Group("") {
                SwitchRow(say("始终显示网络状态", "Always show network status"), say("远程画面常驻帧率与延迟浮窗，拖到边缘可收起，向内滑出展开，静置自动弱化。", "Keep frame rate and latency on screen. Drag to an edge to tuck, swipe inward to expand, and auto-dim when idle."), pinned, Icons.Outlined.Visibility) { on ->
                    pinned = on
                    prefs.edit().putBoolean(NetworkStatus.PINNED, on).apply()
                }
            }
        }
        item {
            Group("") {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    modifier = Modifier.fillMaxWidth().clickable { confirmingReset = true }.padding(horizontal = 16.dp, vertical = 14.dp),
                ) {
                    Text(say("恢复默认配置", "Reset to defaults"), color = MaterialTheme.colorScheme.error, fontWeight = FontWeight.Medium)
                }
            }
            Note(say("将本页所有全局设置恢复为出厂默认值；已为单台电脑单独自定义的配置不受影响。", "Reset all global settings on this page to defaults. Per-computer custom overrides are kept."))
        }
    }
    if (confirmingReset) {
        ConfirmDialog(
            title = say("恢复默认配置？", "Reset to defaults?"),
            text = say("操作方式、画质、编码、帧率上限、音频、隐私屏保与网络浮窗等全局设置将恢复为默认值。", "Global defaults for controls, quality, codec, frame rate, audio, privacy screen, and network overlay will be reset."),
            action = say("恢复默认", "Reset"),
            dismiss = { confirmingReset = false },
            confirm = ::resetDefaults,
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
internal fun SubPage(title: String, onClose: () -> Unit, back: String = say("返回", "Back"), action: @Composable () -> Unit = {}, content: androidx.compose.foundation.lazy.LazyListScope.() -> Unit) {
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
internal fun Group(title: String, bottom: Dp = 20.dp, content: @Composable () -> Unit) {
    Column(Modifier.padding(bottom = bottom)) {
        if (title.isNotEmpty()) Text(title, style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(start = 16.dp, bottom = 6.dp))
        Surface(modifier = Modifier.fillMaxWidth(), shape = RoundedCornerShape(20.dp), color = MaterialTheme.colorScheme.surfaceContainer, contentColor = MaterialTheme.colorScheme.onSurface) {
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

@Composable
private fun NotificationSettingsPage(inbox: AnnouncementsModel, close: () -> Unit) {
    val context = LocalContext.current
    val prefs = remember(context) { context.getSharedPreferences("anyremote", Context.MODE_PRIVATE) }
    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) {}
    SubPage(say("通知设置", "Notification settings"), close) {
        item {
            Group("") {
                NotificationKind.entries.forEachIndexed { index, kind ->
                    if (index > 0) Divider(16.dp)
                    val title = when (kind) {
                        NotificationKind.CONNECTION -> say("连接到电脑时通知", "When connected to a computer")
                        NotificationKind.MESSAGE -> say("收到消息时通知", "When a message arrives")
                        NotificationKind.FILE -> say("收到文件时通知", "When a file arrives")
                    }
                    var enabled by remember(kind) { mutableStateOf(kind.enabled(context)) }
                    SwitchRow(title, null, enabled) { on ->
                        enabled = on
                        prefs.edit().putBoolean(kind.key, on).apply()
                        if (on && android.os.Build.VERSION.SDK_INT >= 33 &&
                            context.checkSelfPermission(android.Manifest.permission.POST_NOTIFICATIONS) != android.content.pm.PackageManager.PERMISSION_GRANTED) {
                            prefs.edit().putBoolean("chatPermissionAsked", true).apply()
                            permission.launch(android.Manifest.permission.POST_NOTIFICATIONS)
                        }
                    }
                }
            }
        }
        item {
            Group(say("应用内提醒", "In-app alerts")) {
                SwitchRow(say("有新公告时通知", "When there’s a new announcement"), null, inbox.announceAlerts) {
                    inbox.setAlerts(announcements = it)
                }
                Divider(16.dp)
                SwitchRow(say("收到反馈回复时通知", "When someone replies to my feedback"), null, inbox.replyAlerts) {
                    inbox.setAlerts(replies = it)
                }
            }
        }
        item {
            Group("") {
                IconRow(Icons.Outlined.Notifications, say("系统通知设置", "System notification settings")) {
                    val intent = android.content.Intent(android.provider.Settings.ACTION_APP_NOTIFICATION_SETTINGS)
                        .putExtra(android.provider.Settings.EXTRA_APP_PACKAGE, context.packageName)
                    context.startActivity(intent)
                }
            }
        }
    }
}
