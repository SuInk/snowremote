package com.anyremote.app.ui

import android.graphics.Bitmap
import android.graphics.BitmapFactory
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
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material.icons.filled.Error
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material.icons.outlined.Hub
import androidx.compose.material.icons.outlined.Info
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material.icons.outlined.VpnLock
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Switch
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
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.semantics.stateDescription
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.anyremote.app.core.AppModel
import com.anyremote.app.core.ConnectionState
import com.anyremote.app.core.TailnetAccount
import com.anyremote.app.core.TailnetStatus
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import java.net.URL

private val green = Color(0xFF30D158)

/// 我的 › 账号和网络: what reaches the computers from anywhere. The Tailscale and Headscale accounts, one
/// in use at a time and a tap to change; the AnyRemote account; and a person's own networks.
@Composable
internal fun NetworkAccountsPage(model: AppModel, close: () -> Unit) {
    val tn = model.tailnet
    val st = tn.status
    val accounts = st.accounts.orEmpty()
    val ctx = LocalContext.current
    var shown by remember { mutableStateOf<String?>(null) }
    var page by remember { mutableStateOf<String?>(null) }
    SubPage("账号和网络", close) {
        item {
            Group("") {
                val ways = st.running || model.wireguard.status.state == "running"
                val up = model.computers.first.count { it.found }
                IconRow(
                    if (ways) Icons.Filled.CheckCircle else Icons.Filled.Error, if (ways) "在外面也能连上电脑" else "现在只能连同一个 Wi‑Fi 下的电脑",
                    if (ways) "$up 台电脑在线" else why(model), tint = if (ways) green else MaterialTheme.colorScheme.onSurfaceVariant, chevron = false,
                )
                if (st.state == "needs_login" && !st.active.isNullOrEmpty() && !st.authURL.isNullOrEmpty()) {
                    Divider()
                    Row2("重新登录", "", color = MaterialTheme.colorScheme.primary) { tn.signInAgain(ctx) }
                }
            }
        }
        item {
            Group("Tailscale 和 Headscale") {
                accounts.forEach { a ->
                    TailnetRow(model, a) { shown = a.id }
                    Divider(68.dp)
                }
                IconRow(Icons.Filled.Add, "添加账号", chevron = false) { page = "add" }
            }
            if (accounts.size > 1) Note("一次用一个，点一下就切换，不用重新登录。")
        }
        item {
            Group("AnyRemote 账号") {
                if (model.account.signedIn) {
                    AccountRow({ AccountAvatar(model.account, 40.dp) }, model.account.profile.name.ifEmpty { "已登录" }, accountSub(model)) { page = "account" }
                } else {
                    TwoLines("登录 AnyRemote 账号", "同一个账号里的电脑也会出现在列表里", MaterialTheme.colorScheme.primary) { page = "signin" }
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
    shown?.let { id -> TailnetAccountPage(model, id) { shown = null } }
    when (page) {
        "add" -> AddTailnetAccountPage(model) { page = null }
        "account" -> SubPage("AnyRemote 账号", { page = null }) { item { AccountGroup(model) } }
        "signin" -> SignInPage(model) { page = null }
        "wireguard" -> WireGuardPage(model) { page = null }
        "address" -> AddComputerPage(model, null) { page = null }
    }
    // Signed out of the account from its page: that page has nothing left to show.
    LaunchedEffect(model.account.signedIn) { if (!model.account.signedIn && page == "account") page = null }
}

private fun why(model: AppModel): String {
    val st = model.tailnet.status
    return when {
        !model.tailnet.on -> "Tailscale 已关闭"
        st.state == "error" -> st.error ?: "Tailscale 出错了"
        st.state == "needs_login" -> if (st.active.isNullOrEmpty()) "登录 Tailscale 后，在外面也能连" else "登录已过期，要重新登录"
        else -> "正在连接…"
    }
}

/// Under the AnyRemote account's name: how it was signed in to.
internal fun accountSub(model: AppModel): String {
    if (model.account.pending) return "等另一台设备批准"
    return model.account.status?.provider?.takeIf { it.isNotEmpty() }?.let { "通过 ${wayName(it)} 登录" } ?: "AnyRemote 账号"
}

@Composable
private fun TailnetRow(model: AppModel, a: TailnetAccount, details: () -> Unit) {
    val tn = model.tailnet
    val inUse = a.id == tn.status.active && tn.on
    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth()) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            modifier = Modifier.weight(1f)
                .clickable(enabled = tn.switching == null, role = Role.RadioButton) { tn.use(a.id) }
                .semantics { stateDescription = if (inUse) "正在使用" else "点一下切换到这个账号" }
                .padding(start = 16.dp, top = 10.dp, bottom = 10.dp),
        ) {
            TailnetAvatar(a, 40.dp)
            Spacer(Modifier.width(12.dp))
            Column(Modifier.weight(1f)) {
                Text(a.title, maxLines = 1, overflow = TextOverflow.Ellipsis)
                Small(a.detail, lines = 1)
            }
            Spacer(Modifier.width(8.dp))
            if (tn.switching == a.id || inUse && tn.status.state == "starting") CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp)
            else if (inUse) Icon(Icons.Filled.Check, null, tint = MaterialTheme.colorScheme.primary)
        }
        IconButton(onClick = details) { Icon(Icons.Outlined.Info, "${a.title} 的详情", tint = MaterialTheme.colorScheme.primary) }
    }
}

/// Pictures by their address, for as long as the app runs.
private val pictures = mutableStateMapOf<String, Bitmap>()

/// An account's picture from Tailscale, else the first letter of its name.
@Composable
internal fun TailnetAvatar(a: TailnetAccount?, size: Dp) {
    val url = a?.picture?.takeIf { it.startsWith("https://") }
    LaunchedEffect(url) {
        if (url == null || pictures.containsKey(url)) return@LaunchedEffect
        val img = withContext(Dispatchers.IO) {
            runCatching {
                val c = URL(url).openConnection().apply { connectTimeout = 10_000; readTimeout = 10_000 }
                c.getInputStream().use { it.readBytes() }.let { BitmapFactory.decodeByteArray(it, 0, it.size) }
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

/// One Tailscale or Headscale account: who, its switch and the devices on it while in use, signing out.
@Composable
private fun TailnetAccountPage(model: AppModel, id: String, close: () -> Unit) {
    val tn = model.tailnet
    val st = tn.status
    val a = st.accounts?.firstOrNull { it.id == id }
    val service = a?.service ?: "Tailscale"
    var confirming by remember { mutableStateOf(false) }
    LaunchedEffect(a == null) { if (a == null) close() } // signed out, here or by the server
    SubPage(service, close) {
        item {
            Group("") {
                Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(16.dp)) {
                    TailnetAvatar(a, 56.dp)
                    Spacer(Modifier.width(14.dp))
                    Column(Modifier.weight(1f)) {
                        Text(a?.title.orEmpty(), style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.SemiBold)
                        a?.login?.takeIf { it.isNotEmpty() && it != a.title }?.let { Small(it) }
                        a?.server?.takeIf { it.isNotEmpty() }?.let { Small(it) }
                    }
                }
            }
            Note("头像和昵称来自 $service，在这里不能改。")
        }
        if (id == st.active) {
            item {
                Group("") {
                    SwitchRow("使用 $service", null, tn.on) { tn.turn(it) }
                    st.ips?.firstOrNull()?.takeIf { st.running }?.let {
                        Divider()
                        Row2("这台手机的地址", it)
                    }
                }
                Note("不用另装 Tailscale，也不用 VPN 权限。连接时先试局域网，再试 $service。")
            }
            if (st.running && st.onlinePeers.isNotEmpty()) item {
                Group("在线的设备") {
                    st.onlinePeers.forEachIndexed { i, p ->
                        if (i > 0) Divider()
                        Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 10.dp)) {
                            Column(Modifier.weight(1f)) {
                                Text(p.name, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                Small(p.ips.firstOrNull().orEmpty())
                            }
                            Small(pathText(p))
                        }
                    }
                }
            }
        } else item {
            Group("") { Row2("切换到这个账号", "", color = MaterialTheme.colorScheme.primary) { if (tn.switching == null) tn.use(id) } }
        }
        item {
            Group("") { Row2("退出 $service", "", color = MaterialTheme.colorScheme.error) { if (tn.switching == null) confirming = true } }
        }
    }
    if (confirming) AlertDialog(
        onDismissRequest = { confirming = false },
        title = { Text("退出「${a?.title ?: service}」？") },
        text = { Text("以后再用这个账号，要重新登录。") },
        confirmButton = { TextButton(onClick = { confirming = false; tn.remove(id); close() }) { Text("退出", color = MaterialTheme.colorScheme.error) } },
        dismissButton = { TextButton(onClick = { confirming = false }) { Text("取消") } },
    )
}

private fun pathText(p: TailnetStatus.Peer): String = when (p.path) {
    "direct" -> "直连"
    "derp" -> "经中继，会慢一些"
    else -> "在线"
}

/// Another Tailscale account, or one on the person's own Headscale server. Those signed in stay so.
@Composable
private fun AddTailnetAccountPage(model: AppModel, close: () -> Unit) {
    val tn = model.tailnet
    val st = tn.status
    val ctx = LocalContext.current
    val some = !st.accounts.isNullOrEmpty()
    var server by remember { mutableStateOf("") }
    /// Signing in from here: the page goes away once that is done.
    var began by remember { mutableStateOf(false) }
    fun begin(control: String) {
        began = true
        tn.login(ctx, control, another = some)
    }
    // The node that is up now is the old account's, until the new one's sign-in begins.
    var left by remember { mutableStateOf(false) }
    LaunchedEffect(began, st.running) {
        if (!began) left = false
        else if (!st.running) left = true
        else if (left) close()
    }
    // Its page in the browser can't tell it was closed, so leaving this one is what gives up.
    val waiting by rememberUpdatedState(began && !st.running)
    DisposableEffect(Unit) { onDispose { if (waiting) tn.cancelAdd() } }
    SubPage("添加账号", close) {
        item {
            Group("") { IconRow(Icons.Outlined.Hub, "登录 Tailscale", "用 Google、GitHub、Apple 等") { begin("") } }
        }
        item {
            Group("或者用自己的 Headscale") {
                Column(Modifier.padding(16.dp)) {
                    OutlinedTextField(
                        server, { server = it }, singleLine = true, modifier = Modifier.fillMaxWidth(),
                        label = { Text("服务器地址") }, placeholder = { Text("https://headscale.example.com") },
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri, imeAction = ImeAction.Go),
                        keyboardActions = KeyboardActions(onGo = { if (server.isNotBlank()) begin(server) }),
                    )
                    Spacer(Modifier.height(12.dp))
                    FilledTonalButton(onClick = { begin(server) }, enabled = server.isNotBlank(), modifier = Modifier.fillMaxWidth()) { Text("登录 Headscale") }
                }
            }
            Note("手机和电脑要填同一个服务器地址。")
        }
        if (began) item {
            Group("") {
                Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(start = 16.dp, end = 8.dp, top = 6.dp, bottom = 6.dp)) {
                    if (st.state == "error") Text(st.error ?: "出错了", color = MaterialTheme.colorScheme.error, modifier = Modifier.weight(1f))
                    else {
                        CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp)
                        Spacer(Modifier.width(12.dp))
                        Text("正在等待登录…", color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.weight(1f))
                    }
                    TextButton(onClick = { began = false; tn.cancelAdd() }) { Text("取消") }
                }
            }
        }
    }
}

/// Signed out: a person's own networks, for which there is no account to sign in to.
@Composable
internal fun OwnNetworksPage(model: AppModel, close: () -> Unit) {
    var page by remember { mutableStateOf<String?>(null) }
    SubPage("自己的网络", close) {
        item {
            Group("") {
                IconRow(Icons.Outlined.Dns, "Headscale", "自己搭的 Tailscale 服务器") { page = "add" }
                Divider(56.dp)
                IconRow(Icons.Outlined.VpnLock, "WireGuard", if (model.wireguard.on) "已开启" else "未开启") { page = "wireguard" }
                Divider(56.dp)
                OtherNetworksRow { page = "address" }
            }
        }
    }
    when (page) {
        "add" -> AddTailnetAccountPage(model) { page = null }
        "wireguard" -> WireGuardPage(model) { page = null }
        "address" -> AddComputerPage(model, null) { page = null }
    }
}

@Composable
private fun WireGuardPage(model: AppModel, close: () -> Unit) = SubPage("WireGuard", close) { item { WireGuardGroup(model.wireguard) } }

@Composable
private fun OtherNetworksRow(open: () -> Unit) = IconRow(Icons.Outlined.Hub, "其他组网方式", "ZeroTier、EasyTier、NetBird 等", onClick = open)

/// 添加电脑: one that doesn't turn up by itself, by its address on a network another app makes.
/// ssh: 添加服务器, where that can be added too.
@Composable
internal fun AddComputerPage(model: AppModel, ssh: (() -> Unit)?, close: () -> Unit) {
    var address by remember { mutableStateOf("") }
    var wrong by remember { mutableStateOf<String?>(null) }
    var tried by remember { mutableStateOf(false) }
    val c = model.connection
    val busy = tried && c.connecting
    fun connect() {
        wrong = model.connectTo(address)
        tried = wrong == null
    }
    LaunchedEffect(tried, c.phase) { if (tried && c.connected) close() }
    SubPage("添加电脑", close) {
        item {
            Group("") {
                Column(Modifier.padding(horizontal = 16.dp, vertical = 6.dp)) {
                    Step(1, "手机和电脑装同一个组网 App，都连上")
                    Step(2, "填上电脑在那个网络里的地址")
                    Step(3, "第一次连，在电脑上点「允许」")
                }
            }
            Note("ZeroTier、EasyTier、NetBird 等都可以。在同一个 Wi‑Fi 下的电脑会自己出现，不用添加。")
        }
        item {
            Group("电脑的地址") {
                Column(Modifier.padding(16.dp)) {
                    val failed = wrong ?: c.errorMessage.takeIf { tried && c.phase == ConnectionState.PHASE_FAILED }
                    OutlinedTextField(
                        address, { address = it; wrong = null; tried = false }, singleLine = true, modifier = Modifier.fillMaxWidth(),
                        placeholder = { Text("例如 10.147.17.20") }, isError = failed != null,
                        supportingText = { Text(failed ?: if (busy) "正在连接。电脑上弹出询问时，点「允许」。" else "在电脑的 AnyRemote「设置」里看「本机地址」。") },
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri, imeAction = ImeAction.Go),
                        keyboardActions = KeyboardActions(onGo = { if (address.isNotBlank() && !busy) connect() }),
                    )
                    Spacer(Modifier.height(8.dp))
                    FilledTonalButton(onClick = { connect() }, enabled = address.isNotBlank() && !busy, modifier = Modifier.fillMaxWidth()) {
                        if (busy) CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp) else Text("连接")
                    }
                }
            }
        }
        if (ssh != null) item {
            Group("") { IconRow(Icons.Outlined.Terminal, "添加服务器", "SSH、VNC 或远程桌面（RDP）", onClick = ssh) }
        }
    }
}

@Composable
private fun Step(n: Int, text: String) = Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(vertical = 8.dp)) {
    Box(Modifier.size(24.dp).background(MaterialTheme.colorScheme.primary, CircleShape), contentAlignment = Alignment.Center) {
        Text("$n", color = MaterialTheme.colorScheme.onPrimary, style = MaterialTheme.typography.labelMedium, fontWeight = FontWeight.SemiBold)
    }
    Spacer(Modifier.width(12.dp))
    Text(text)
}

// The rows of these pages and of 我的.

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
internal fun RowScope.Chevron() = Icon(Icons.AutoMirrored.Filled.KeyboardArrowRight, null, tint = MaterialTheme.colorScheme.onSurfaceVariant)

@Composable
internal fun TwoLines(title: String, sub: String, color: Color = Color.Unspecified, onClick: () -> Unit) =
    Column(Modifier.fillMaxWidth().clickable(onClick = onClick).padding(horizontal = 16.dp, vertical = 12.dp)) {
        Text(title, color = color)
        Small(sub)
    }

@Composable
internal fun IconRow(
    icon: ImageVector, title: String, sub: String? = null, value: String = "", tint: Color = MaterialTheme.colorScheme.primary,
    chevron: Boolean = true, onClick: (() -> Unit)? = null,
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
    modifier = Modifier.fillMaxWidth().clickable(role = Role.Switch) { onChange(!on) }.padding(horizontal = 16.dp, vertical = 10.dp),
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
    Switch(checked = on, onCheckedChange = null)
}
