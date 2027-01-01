package com.anyremote.app.ui

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import java.io.File
import java.security.MessageDigest
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material.icons.filled.Error
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material.icons.outlined.Hub
import androidx.compose.material.icons.outlined.VpnLock
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.foundation.selection.toggleable
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.anyremote.app.core.AppModel
import com.anyremote.app.core.say
import com.anyremote.app.core.ConnectionState
import com.anyremote.app.core.TailnetAccount
import com.anyremote.app.core.TailnetStatus
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.net.URL

private val green = Color(0xFF30D158)
private val orange = Color(0xFFFF9500)

/// 设置 › 跨网连接: what reaches the computers from anywhere. One Tailscale account
/// (or Headscale), a device group, and a person's own networks.
@Composable
internal fun NetworkAccountsPage(model: AppModel, close: () -> Unit) {
    val tn = model.tailnet
    val st = tn.status
    val ctx = LocalContext.current
    var page by remember { mutableStateOf<String?>(null) }
    SubPage("跨网连接", close) {
        item {
            Group("") {
                val ways = model.group.online || st.running || model.wireguard.status.state == "running"
                val up = model.computers.first.count { it.found }
                val service = st.shown?.service ?: "Tailscale"
                val tailnetStarting = tn.on && !tn.leaving && (st.state == "starting" || (st.state == "off" && st.shown != null))
                val wgStarting = model.wireguard.on && model.wireguard.status.state == "starting"
                val connecting = !ways && (tailnetStarting || wgStarting)
                val leaving = !ways && tn.leaving
                val needsAttention = st.state == "error" ||
                    (st.state == "needs_login" && !st.active.isNullOrEmpty()) ||
                    (model.wireguard.on && model.wireguard.status.state == "error")

                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 14.dp),
                ) {
                    Box(Modifier.size(28.dp), contentAlignment = Alignment.Center) {
                        when {
                            ways -> Icon(Icons.Filled.CheckCircle, null, tint = green, modifier = Modifier.size(28.dp))
                            connecting || leaving -> CircularProgressIndicator(Modifier.size(22.dp), strokeWidth = 2.5.dp)
                            else -> Icon(
                                Icons.Filled.Error,
                                null,
                                tint = if (needsAttention) orange else MaterialTheme.colorScheme.onSurfaceVariant,
                                modifier = Modifier.size(28.dp),
                            )
                        }
                    }
                    Spacer(Modifier.width(14.dp))
                    Column(Modifier.weight(1f)) {
                        when {
                            ways -> {
                                Text("跨网连接已就绪", fontWeight = FontWeight.SemiBold)
                                Small("$up 台电脑在线")
                            }
                            leaving -> {
                                Text("正在退出 $service…", fontWeight = FontWeight.SemiBold)
                                Small("退出后仍可使用设备组")
                            }
                            connecting -> {
                                val target = if (tailnetStarting && wgStarting) "远程网络" else if (tailnetStarting) service else "WireGuard"
                                Text("正在连接 $target…", fontWeight = FontWeight.SemiBold)
                                Small("连接成功后即可跨网络访问电脑")
                            }
                            else -> {
                                Text("跨网服务未连接", fontWeight = FontWeight.SemiBold)
                                Small(why(model, service))
                            }
                        }
                    }
                }
                if (st.state == "needs_login" && !st.active.isNullOrEmpty() && !st.authURL.isNullOrEmpty()) {
                    Divider()
                    Row2("重新登录", "", color = MaterialTheme.colorScheme.primary) { tn.signInAgain(ctx) }
                }
            }
        }
        item {
            Group("内置 Tailscale") {
                val a = st.shown
                when {
                    a != null -> AccountRow({ TailnetAvatar(a, 40.dp) }, a.title, if (tn.leaving) "正在退出…" else a.detail) { page = "tailnet" }
                    tn.leaving -> TwoLines("正在退出…", "", MaterialTheme.colorScheme.onSurfaceVariant) {}
                    else -> {
                        TwoLines("登录 Tailscale", if (tn.wantLogin) "正在等待登录…" else "应用内置节点，不占用系统 VPN", MaterialTheme.colorScheme.primary) { tn.login(ctx) }
                        Divider()
                        IconRow(Icons.Outlined.Dns, "使用自建服务器", "自建 Headscale 控制服务器") { page = "headscale" }
                    }
                }
            }
        }
        item {
            Group("其他网络") {
                IconRow(Icons.Outlined.VpnLock, "WireGuard", if (model.wireguard.on) "已开启" else "未开启") { page = "wireguard" }
                Divider(56.dp)
                OtherNetworksRow { page = "address" }
            }
        }
    }
    when (page) {
        "tailnet" -> TailnetAccountPage(model) { page = null }
        "headscale" -> HeadscaleSignInPage(model) { page = null }
        "wireguard" -> WireGuardPage(model) { page = null }
        "address" -> OtherNetworkPage(model) { page = null }
    }

}

private fun why(model: AppModel, service: String): String {
    val st = model.tailnet.status
    if (model.wireguard.on && model.wireguard.status.state == "error") {
        return model.wireguard.status.error ?: "WireGuard 连接出错"
    }
    return when {
        !model.tailnet.on -> "$service 已关闭"
        st.state == "error" -> st.error ?: "$service 连接出错"
        st.state == "needs_login" -> if (st.active.isNullOrEmpty()) "请检查设备组或启用其他网络" else "登录已过期，请重新登录"
        else -> "请检查设备组或启用其他网络"
    }
}

/// Under the AnyRemote account's name: how it was signed in to.
internal fun accountSub(model: AppModel): String {
    if (model.account.pending) return "等待其他设备批准"
    val st = model.account.status
    val ways = st?.identities.orEmpty().map { it.provider }.ifEmpty { listOfNotNull(st?.provider?.takeIf { it.isNotEmpty() }) }.distinct()
    return if (ways.isEmpty()) "SnowRemote 账号" else ways.joinToString("、") { wayName(it) } + " 登录"
}

/// Pictures by their address, for as long as the app runs.
private val pictures = mutableStateMapOf<String, Bitmap>()

private fun avatarCacheFile(cacheDir: File, url: String): File {
    val hash = MessageDigest.getInstance("SHA-256").digest(url.toByteArray()).joinToString("") { "%02x".format(it) }
    return File(File(cacheDir, "avatars"), "$hash.img")
}

/// An account's picture from Tailscale, else the first letter of its name.
@Composable
internal fun TailnetAvatar(a: TailnetAccount?, size: Dp) {
    val context = LocalContext.current
    val url = a?.picture?.takeIf { it.startsWith("https://") }
    LaunchedEffect(url) {
        if (url == null || pictures.containsKey(url)) return@LaunchedEffect
        val img = withContext(Dispatchers.IO) {
            val file = avatarCacheFile(context.cacheDir, url)
            val cached = runCatching { if (file.isFile) BitmapFactory.decodeFile(file.absolutePath) else null }.getOrNull()
            if (cached != null) return@withContext cached
            runCatching {
                val c = URL(url).openConnection().apply { connectTimeout = 10_000; readTimeout = 10_000 }
                val bytes = c.getInputStream().use { it.readBytes() }
                val decoded = BitmapFactory.decodeByteArray(bytes, 0, bytes.size) ?: return@runCatching null
                runCatching {
                    file.parentFile?.mkdirs()
                    val tmp = File(file.parentFile, "${file.name}.tmp")
                    tmp.writeBytes(bytes)
                    tmp.renameTo(file)
                }
                decoded
            }.getOrNull()
        }
        if (img != null) pictures[url] = img
    }
    val img = url?.let { pictures[it] }
    val color = if (a?.controlURL.isNullOrEmpty()) Color(0xFF8E5BD6) else Color(0xFF2A9D9A)
    Box(Modifier.size(size).clip(CircleShape).background(color), contentAlignment = Alignment.Center) {
        if (img != null) Image(remember(img) { img.asImageBitmap() }, null, contentScale = ContentScale.Crop, modifier = Modifier.fillMaxSize())
        else Text((a?.title ?: "T").take(1).uppercase(), color = Color.White, fontSize = (size.value * 0.42f).sp, fontWeight = FontWeight.SemiBold)
    }
}

/// The Tailscale or Headscale account: who, its switch, the devices on it, signing out.
@Composable
internal fun TailnetAccountPage(model: AppModel, close: () -> Unit) {
    val tn = model.tailnet
    val st = tn.status
    val a = st.shown
    val service = a?.service ?: "Tailscale"
    var confirming by remember { mutableStateOf(false) }
    val ctx = LocalContext.current
    fun copyValue(value: String, label: String) {
        val cm = ctx.getSystemService(android.content.Context.CLIPBOARD_SERVICE) as android.content.ClipboardManager
        cm.setPrimaryClip(android.content.ClipData.newPlainText(label, value))
        if (android.os.Build.VERSION.SDK_INT < 33) {
            android.widget.Toast.makeText(ctx, say("已复制 $value", "Copied $value"), android.widget.Toast.LENGTH_SHORT).show()
        }
    }
    LaunchedEffect(a == null) { if (a == null) close() } // signed out, here or by the server
    SubPage(service, close) {
        item {
            Column(horizontalAlignment = Alignment.CenterHorizontally, modifier = Modifier.fillMaxWidth().padding(top = 8.dp, bottom = 20.dp)) {
                TailnetAvatar(a, 84.dp)
                Spacer(Modifier.height(10.dp))
                Text(a?.title.orEmpty(), style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.SemiBold)
                a?.login?.takeIf { it.isNotEmpty() && it != a.title }?.let { Small(it) }
                a?.server?.takeIf { it.isNotEmpty() }?.let { Small(it) }
                Spacer(Modifier.height(8.dp))
                Small("头像与昵称同步自 $service，无法在此修改。")
            }
        }
        run {
            item {
                Group("") {
                    SwitchRow("使用 $service", null, tn.on) { tn.turn(it) }
                }
            }
            val node = st.nodeName.orEmpty()
            val address = st.ips?.firstOrNull().orEmpty()
            if (tn.on && st.running && (node.isNotEmpty() || address.isNotEmpty())) item {
                Group(say("本机节点", "This device"), bottom = 6.dp) {
                    if (node.isNotEmpty()) {
                        NodeValueRow(node, say("复制节点名称", "Copy node name")) { copyValue(node, service) }
                    }
                    if (address.isNotEmpty()) {
                        if (node.isNotEmpty()) Divider()
                        NodeValueRow(address, say("复制 IP", "Copy IP")) { copyValue(address, "IP") }
                    }
                }
                Note(say("在 $service 管理后台用名称或 IP 查找本机。", "Find this device by name or IP in the $service admin console."))
            }
            if (st.running && st.onlinePeers.isNotEmpty()) item {
                Group("在线的设备") {
                    st.onlinePeers.forEachIndexed { i, p ->
                        val ip = p.ips.firstOrNull().orEmpty()
                        if (i > 0) Divider()
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            modifier = Modifier
                                .fillMaxWidth()
                                .clickable(enabled = ip.isNotEmpty()) { copyValue(ip, "IP") }
                                .padding(horizontal = 16.dp, vertical = 10.dp),
                        ) {
                            Column(Modifier.weight(1f)) {
                                Text(p.name, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                Small(ip)
                            }
                            Small(pathText(p))
                        }
                    }
                }
            }
        }
        item {
            Group("") { Row2("退出 $service", "", color = MaterialTheme.colorScheme.error) { if (!tn.leaving) confirming = true } }
        }
    }
    if (confirming) AlertDialog(
        onDismissRequest = { confirming = false },
        title = { Text("退出「${a?.title ?: service}」？") },
        text = { Text("退出后再次使用需重新登录。") },
        confirmButton = { TextButton(onClick = { confirming = false; tn.signOut(); close() }) { Text("退出", color = MaterialTheme.colorScheme.error) } },
        dismissButton = { TextButton(onClick = { confirming = false }) { Text("取消") } },
    )
}

@Composable
private fun NodeValueRow(value: String, action: String, copy: () -> Unit) {
    Row(
        verticalAlignment = Alignment.CenterVertically,
        modifier = Modifier.fillMaxWidth().clickable(onClickLabel = action, role = Role.Button, onClick = copy)
            .padding(horizontal = 16.dp, vertical = 14.dp),
    ) {
        Text(value, modifier = Modifier.weight(1f))
        Spacer(Modifier.width(12.dp))
        Icon(Icons.Outlined.ContentCopy, null, Modifier.size(20.dp), tint = MaterialTheme.colorScheme.primary)
    }
}

private fun pathText(p: TailnetStatus.Peer): String = when (p.path) {
    "direct" -> "直连"
    "derp" -> "中继"
    else -> "在线"
}

/// 用自建服务器: signing in on the person's own Headscale server.
@Composable
internal fun HeadscaleSignInPage(model: AppModel, close: () -> Unit) {
    val tn = model.tailnet
    val st = tn.status
    val ctx = LocalContext.current
    var server by remember { mutableStateOf("") }
    /// Signing in from here: the page goes away once that is done.
    var began by remember { mutableStateOf(false) }
    val ready = server.isNotBlank()
    fun begin() {
        began = true
        tn.login(ctx, server)
    }
    LaunchedEffect(began, st.running) { if (began && st.running) close() }
    // Its page in the browser can't tell it was closed, so leaving this one is what gives up.
    val waiting by rememberUpdatedState(began && !st.running)
    DisposableEffect(Unit) { onDispose { if (waiting) tn.giveUp() } }
    SubPage("使用自建服务器", close, action = {
        TextButton(onClick = { begin() }, enabled = ready) { Text("登录", fontWeight = FontWeight.SemiBold) }
    }) {
        item {
            Group("") {
                Column(Modifier.padding(16.dp)) {
                    OutlinedTextField(
                        server, { server = it }, singleLine = true, modifier = Modifier.fillMaxWidth(),
                        label = { Text("服务器地址") }, placeholder = { Text("https://headscale.example.com") },
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri, imeAction = ImeAction.Go),
                        keyboardActions = KeyboardActions(onGo = { if (ready) begin() }),
                    )
                }
            }
            Note("请在所有设备上填写相同的 Headscale 服务器地址。")
        }
        if (began) item {
            Group("") {
                Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(16.dp)) {
                    if (st.state == "error") Text(st.error ?: "连接出错", color = MaterialTheme.colorScheme.error)
                    else {
                        CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp)
                        Spacer(Modifier.width(12.dp))
                        Text("正在等待登录…", color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                }
            }
        }
    }
}

/// Signed out: a person's own networks, for which there is no account to sign in to.
@Composable
internal fun OwnNetworksPage(model: AppModel, close: () -> Unit) {
    var page by remember { mutableStateOf<String?>(null) }
    SubPage("自建网络", close) {
        item {
            Group("") {
                IconRow(Icons.Outlined.Dns, "Headscale", "自建 Headscale 控制服务器") { page = "headscale" }
                Divider(56.dp)
                IconRow(Icons.Outlined.VpnLock, "WireGuard", if (model.wireguard.on) "已开启" else "未开启") { page = "wireguard" }
                Divider(56.dp)
                OtherNetworksRow { page = "address" }
            }
        }
    }
    when (page) {
        "headscale" -> HeadscaleSignInPage(model) { page = null }
        "wireguard" -> WireGuardPage(model) { page = null }
        "address" -> OtherNetworkPage(model) { page = null }
    }
}

@Composable
internal fun WireGuardPage(model: AppModel, close: () -> Unit) {
    var connecting by remember { mutableStateOf(false) }
    SubPage("WireGuard", close) {
        item { WireGuardGroup(model.wireguard) }
        item {
            Group("") {
                IconRow(Icons.Outlined.Hub, say("用 WireGuard IP 连接", "Connect by WireGuard IP"), onClick = { connecting = true })
            }
            Note(say(
                "使用系统 WireGuard 或只配置了网段时，电脑可能不会自动出现。可以直接输入电脑的组网 IP。",
                "If you use the WireGuard app or configured a whole subnet, your computer may not appear automatically. Enter its WireGuard IP to connect.",
            ))
        }
    }
    if (connecting) OtherNetworkPage(model, wireGuard = true) { connecting = false }
}

@Composable
internal fun OtherNetworksRow(open: () -> Unit) = IconRow(Icons.Outlined.Hub, say("系统 Tailscale / 其他组网", "System Tailscale / other VPNs"), "已开启系统 Tailscale、ZeroTier、EasyTier 等时按地址直连", onClick = open)

/// Connect by address on an existing network, including the built-in WireGuard tunnel.
@Composable
internal fun OtherNetworkPage(model: AppModel, wireGuard: Boolean = false, close: () -> Unit) {
    var address by remember { mutableStateOf("") }
    var name by remember { mutableStateOf("") }
    var wrong by remember { mutableStateOf<String?>(null) }
    var tried by remember { mutableStateOf(false) }
    val c = model.connection
    val busy = tried && c.connecting
    val ready = address.isNotBlank() && !busy
    fun connect() {
        wrong = model.connectTo(address, name)
        tried = wrong == null
    }
    LaunchedEffect(tried, c.phase) { if (tried && c.connected) close() }
    SubPage(say("用 IP 或域名连接", "Connect by IP or hostname"), close, action = {
        if (busy) CircularProgressIndicator(Modifier.padding(end = 16.dp).size(20.dp), strokeWidth = 2.dp)
        else TextButton(onClick = { connect() }, enabled = ready) { Text("连接", fontWeight = FontWeight.SemiBold) }
    }) {
        item {
            Note(if (wireGuard) {
                say("请输入电脑在 WireGuard 网络中的 IP。不要填手机地址或服务器的公网 Endpoint。", "Enter the computer’s WireGuard IP. Do not use the phone’s IP or the server’s public endpoint.")
            } else {
                say("输入电脑的组网 IP。使用系统 Tailscale 时，也可以填写 MagicDNS 名称。", "Enter your computer’s VPN IP. With the Tailscale app, you can also use a MagicDNS name.")
            })
        }
        item {
            Group("") {
                Column(Modifier.padding(16.dp)) {
                    val failed = tried && c.phase == ConnectionState.PHASE_FAILED
                    OutlinedTextField(
                        address, { address = it; wrong = null; tried = false }, singleLine = true, modifier = Modifier.fillMaxWidth(),
                        label = { Text("地址") }, placeholder = { Text(if (wireGuard) "10.8.0.1" else "100.101.102.103") }, isError = wrong != null || failed,
                        supportingText = wrong?.let { message -> { Text(message) } },
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri, imeAction = ImeAction.Go),
                        keyboardActions = KeyboardActions(onGo = { if (ready) connect() }),
                    )
                    if (failed) AddressConnectionFailure(model)
                    Spacer(Modifier.height(8.dp))
                    OutlinedTextField(name, { name = it }, singleLine = true, modifier = Modifier.fillMaxWidth(), label = { Text("名称（可不填）") })
                }
            }
            Note(when {
                busy && c.approvalCode.isNotEmpty() -> "核对两端连接码 ${c.approvalCode}，在电脑上点「允许」。"
                busy -> "正在连接电脑…"
                else -> say("请在电脑上打开 SnowRemote。旧版可填写 100.101.102.103:7890，连接成功后会记住地址。", "Open SnowRemote on the computer. For older versions, include the port, e.g. 100.101.102.103:7890. The address is saved after connecting.")
            })
        }
    }
}

// The rows of these pages and of 设置.

@Composable
internal fun Small(text: String, lines: Int = Int.MAX_VALUE) = Text(
    text, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = lines, overflow = TextOverflow.Ellipsis,
)

/// A few words under a group.
@Composable
internal fun Note(text: String) = Text(
    text, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
    modifier = Modifier.padding(start = 16.dp, end = 16.dp, bottom = 20.dp),
)

@Composable
internal fun RowScope.Chevron() = Icon(Icons.AutoMirrored.Filled.KeyboardArrowRight, null, Modifier.size(20.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = .6f))

@Composable
internal fun TwoLines(title: String, sub: String, color: Color = Color.Unspecified, onClick: () -> Unit) =
    Column(Modifier.fillMaxWidth().clickable(onClick = onClick).padding(horizontal = 16.dp, vertical = 12.dp)) {
        Text(title, color = color)
        Small(sub)
    }

@Composable
internal fun IconRow(
    icon: ImageVector, title: String, sub: String? = null, value: String = "", tint: Color = MaterialTheme.colorScheme.primary,
    chevron: Boolean = true, busy: Boolean = false, onClick: (() -> Unit)? = null,
) = Row(
    verticalAlignment = Alignment.CenterVertically,
    modifier = Modifier.fillMaxWidth().let { if (onClick != null) it.clickable(onClick = onClick) else it }.padding(horizontal = 16.dp, vertical = 12.dp),
) {
    Icon(icon, null, tint = tint, modifier = Modifier.size(24.dp))
    Spacer(Modifier.width(16.dp))
    Column(Modifier.weight(1f)) {
        Text(title)
        if (sub != null) Small(sub)
    }
    if (value.isNotEmpty()) Text(value, color = MaterialTheme.colorScheme.onSurfaceVariant)
    if (busy) CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp)
    if (chevron) Chevron()
}

@Composable
internal fun AccountRow(avatar: @Composable () -> Unit, title: String, sub: String, onClick: () -> Unit) = Row(
    verticalAlignment = Alignment.CenterVertically,
    modifier = Modifier.fillMaxWidth().clickable(onClick = onClick).padding(horizontal = 16.dp, vertical = 12.dp),
) {
    avatar()
    Spacer(Modifier.width(12.dp))
    Column(Modifier.weight(1f)) {
        Text(title, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
        Small(sub)
    }
    Chevron()
}

@Composable
internal fun SwitchRow(title: String, sub: String?, on: Boolean, icon: ImageVector? = null, onChange: (Boolean) -> Unit) = Row(
    verticalAlignment = Alignment.CenterVertically,
    modifier = Modifier.fillMaxWidth().toggleable(value = on, role = Role.Switch, onValueChange = onChange).padding(horizontal = 16.dp, vertical = 8.dp),
) {
    if (icon != null) {
        Icon(icon, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(24.dp))
        Spacer(Modifier.width(16.dp))
    }
    Column(Modifier.weight(1f)) {
        Text(title)
        if (sub != null) Small(sub)
    }
    Spacer(Modifier.width(12.dp))
    Switch(checked = on, onCheckedChange = null, colors = SwitchDefaults.colors(checkedTrackColor = Color(0xFF34C759), checkedThumbColor = Color.White))
}
