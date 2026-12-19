package com.anyremote.app.ui

import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Hub
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Switch
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.anyremote.app.core.TailnetModel
import com.anyremote.app.core.TailnetStatus

/// The first screen, while the built-in Tailscale node isn't on a tailnet: sign in to Tailscale (or a
/// Headscale server) and the computers on the same account show up by themselves.
@Composable
fun TailnetWelcome(tn: TailnetModel) {
    val ctx = LocalContext.current
    val st = tn.status
    var tapped by remember { mutableStateOf(false) }
    var editing by remember { mutableStateOf(false) }
    Box(
        Modifier.fillMaxSize().background(MaterialTheme.colorScheme.background).statusBarsPadding(),
        contentAlignment = Alignment.TopCenter,
    ) {
        Column(
            horizontalAlignment = Alignment.CenterHorizontally,
            modifier = Modifier.widthIn(max = 480.dp).verticalScroll(rememberScrollState()).padding(horizontal = 24.dp),
        ) {
            Spacer(Modifier.height(72.dp))
            Box(
                Modifier.size(92.dp).background(MaterialTheme.colorScheme.primaryContainer, RoundedCornerShape(22.dp)),
                contentAlignment = Alignment.Center,
            ) { Icon(Icons.Outlined.Hub, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(48.dp)) }
            Spacer(Modifier.height(20.dp))
            Text("AnyRemote", style = MaterialTheme.typography.headlineLarge, fontWeight = FontWeight.Bold)
            Spacer(Modifier.height(10.dp))
            Text(
                "登录 Tailscale 后，同一账号里的电脑会自动出现，不用配对",
                color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center,
            )
            Spacer(Modifier.height(40.dp))
            Button(
                onClick = { tapped = true; tn.login(ctx) },
                shape = RoundedCornerShape(14.dp),
                modifier = Modifier.fillMaxWidth().height(50.dp),
            ) {
                if (tapped && (st.state == "starting" || st.state == "off")) {
                    CircularProgressIndicator(Modifier.size(22.dp), strokeWidth = 2.dp, color = MaterialTheme.colorScheme.onPrimary)
                } else Text("登录 Tailscale", fontWeight = FontWeight.SemiBold)
            }
            if (st.state == "error") {
                Spacer(Modifier.height(12.dp))
                Text(st.error ?: "Tailscale 启动失败", color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall, textAlign = TextAlign.Center)
            }
            Spacer(Modifier.height(16.dp))
            TextButton(onClick = { editing = true }) {
                Text(
                    if (tn.controlURL.isEmpty()) "使用自建服务器（Headscale）" else "自建服务器：${tn.controlURL}",
                    style = MaterialTheme.typography.bodySmall, maxLines = 1, overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
    if (editing) ControlServerDialog(tn, "填你的 Headscale 地址，再点「登录 Tailscale」；留空用 Tailscale 官方。") { editing = false }
}

/// Atop the computers list while not on a tailnet: what signing in adds, and the button.
@Composable
fun TailnetSignInCard(tn: TailnetModel) {
    val ctx = LocalContext.current
    val st = tn.status
    var tapped by remember { mutableStateOf(false) }
    Surface(shape = RoundedCornerShape(14.dp), color = MaterialTheme.colorScheme.surfaceContainer, modifier = Modifier.fillMaxWidth().padding(bottom = 16.dp)) {
        Column(Modifier.padding(16.dp)) {
            Text("登录 Tailscale，人在外面也能连", style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.SemiBold)
            Spacer(Modifier.height(6.dp))
            Text(
                "第一次连电脑，要登录和电脑同一个 Tailscale 账号。连过一次后，在同一 Wi-Fi 下不登录也能连；登录了，人在外面也能连。",
                style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
            if (st.state == "error") {
                Spacer(Modifier.height(6.dp))
                Text(st.error ?: "Tailscale 启动失败", color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
            }
            Spacer(Modifier.height(12.dp))
            Button(onClick = { tapped = true; tn.login(ctx) }, shape = RoundedCornerShape(12.dp), modifier = Modifier.fillMaxWidth()) {
                if (tapped && (st.state == "starting" || st.state == "off")) {
                    CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp, color = MaterialTheme.colorScheme.onPrimary)
                } else Text("登录 Tailscale", fontWeight = FontWeight.SemiBold)
            }
        }
    }
}

/// 设置 › Tailscale: the built-in node, its sign-in, the devices online and the control server.
@Composable
fun TailnetGroup(tn: TailnetModel, account: Boolean) {
    val ctx = LocalContext.current
    val st = tn.status
    var editing by remember { mutableStateOf(false) }
    Group("Tailscale") {
        if (!account) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp),
            ) {
                Text("内置 Tailscale", modifier = Modifier.weight(1f))
                Switch(checked = tn.on, onCheckedChange = { tn.turn(it) })
            }
            if (tn.on && st.running) {
                for (p in st.onlinePeers) {
                    Divider()
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.SpaceBetween,
                        modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 10.dp),
                    ) {
                        Column(Modifier.weight(1f)) {
                            Text(p.name, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            Text(p.ips.firstOrNull().orEmpty(), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                        Text(pathText(p), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                    }
                }
            }
        } else {
            if (!tn.on) {
                Text("内置 Tailscale 已关闭，到「网络」里打开。", color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(16.dp))
            } else when (st.state) {
                "running" -> Row(
                    verticalAlignment = Alignment.CenterVertically,
                    modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 12.dp),
                ) {
                    Column(Modifier.weight(1f)) {
                        Text("已连上 · ${st.ips?.firstOrNull().orEmpty()}", color = Color(0xFF30D158))
                        Text(
                            "${st.tailnet ?: st.dnsName.orEmpty()} · ${st.onlinePeers.size} 台设备在线",
                            style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                    TextButton(onClick = { tn.logout() }) { Text("退出登录", color = MaterialTheme.colorScheme.error) }
                }
                "needs_login" -> Row2("登录 Tailscale 账号…", "", color = MaterialTheme.colorScheme.primary) { tn.login(ctx) }
                "error" -> Text(st.error ?: "出错了", color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(16.dp))
                else -> Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(16.dp)) {
                    CircularProgressIndicator(Modifier.size(18.dp), strokeWidth = 2.dp)
                    Spacer(Modifier.width(10.dp))
                    Text("正在启动…", color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
            Divider()
            Row2("控制服务器", tn.controlURL.ifEmpty { "Tailscale 官方" }) { editing = true }
        }
    }
    Text(
        if (account) "个人免费套餐就够。" else "不用另装 Tailscale，也不用 VPN 权限。同一账号的电脑自动出现，先试局域网再试 Tailscale。",
        style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = Modifier.padding(start = 16.dp, end = 16.dp, bottom = 20.dp),
    )
    if (editing) ControlServerDialog(tn, "自建 Headscale 时填它的地址；留空用 Tailscale 官方。换服务器需要重新登录。") { editing = false }
}

private fun pathText(p: TailnetStatus.Peer): String = when (p.path) {
    "direct" -> "直连"
    "derp" -> "经中继 ${p.pathAddr.orEmpty()}"
    else -> "在线"
}

@Composable
private fun ControlServerDialog(tn: TailnetModel, message: String, close: () -> Unit) {
    var draft by remember { mutableStateOf(tn.controlURL) }
    AlertDialog(
        onDismissRequest = close,
        title = { Text("控制服务器") },
        text = {
            Column {
                Text(message, style = MaterialTheme.typography.bodySmall)
                Spacer(Modifier.height(12.dp))
                OutlinedTextField(
                    draft, { draft = it }, singleLine = true,
                    placeholder = { Text("https://headscale.example.com") },
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri),
                )
            }
        },
        confirmButton = { TextButton(onClick = { tn.setControl(draft); close() }) { Text("保存") } },
        dismissButton = { TextButton(onClick = close) { Text("取消") } },
    )
}
