package com.anyremote.app.ui

import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.consumeWindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import com.anyremote.app.core.WireGuardModel

/// 设置 › Tailscale 和 WireGuard › WireGuard: the built-in network, its configuration and its peers.
@Composable
fun WireGuardGroup(wg: WireGuardModel) {
    val st = wg.status
    val clipboard = LocalClipboardManager.current
    val quiet = MaterialTheme.colorScheme.onSurfaceVariant
    val small = MaterialTheme.typography.bodySmall
    var editing by remember { mutableStateOf(false) }
    Group("WireGuard") {
        Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp)) {
            Text("内置 WireGuard", modifier = Modifier.weight(1f))
            Switch(checked = wg.on, onCheckedChange = {
                wg.turn(it)
                if (it && wg.config.isBlank()) editing = true
            })
        }
        if (wg.on) {
            Divider()
            when (st.state) {
                "running" -> {
                    Text("已连上 · ${st.addresses?.firstOrNull().orEmpty()}", color = Color(0xFF30D158), modifier = Modifier.padding(16.dp, 12.dp))
                    st.publicKey?.let { key ->
                        Divider()
                        Row2("本机公钥（点一下拷贝）", key.take(10) + "…") { clipboard.setText(AnnotatedString(key)) }
                    }
                    st.peers.orEmpty().forEach { p ->
                        Divider()
                        Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 10.dp)) {
                            Column(Modifier.weight(1f)) {
                                Text(p.name, maxLines = 1)
                                Text(p.allowedIPs?.firstOrNull().orEmpty(), style = small, color = quiet, fontFamily = FontFamily.Monospace)
                            }
                            Text(
                                if (p.online) "在线" else if ((p.lastHandshake ?: 0) > 0) "不久前" else "没握手",
                                style = small, color = if (p.online) Color(0xFF30D158) else quiet,
                            )
                        }
                    }
                }
                "error" -> Text(st.error ?: "出错了", color = MaterialTheme.colorScheme.error, style = small, modifier = Modifier.padding(16.dp))
                "starting" -> Text("正在启动…", color = quiet, modifier = Modifier.padding(16.dp))
                else -> Text(if (wg.config.isBlank()) "还没有配置" else "已关闭", color = quiet, modifier = Modifier.padding(16.dp))
            }
            Divider()
            Row2(if (wg.config.isBlank()) "添加配置…" else "编辑配置…", "", color = MaterialTheme.colorScheme.primary) { editing = true }
        }
    }
    Text(
        "不用装 WireGuard，也不用 VPN 权限。把这部手机加到电脑的配置里，就能直接连接。",
        style = small, color = quiet, modifier = Modifier.padding(start = 16.dp, end = 16.dp, bottom = 24.dp),
    )
    if (editing) WireGuardEditor(wg) { editing = false }
}

/// Paste, import or edit the wg-quick configuration.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun WireGuardEditor(wg: WireGuardModel, close: () -> Unit) {
    val context = LocalContext.current
    val clipboard = LocalClipboardManager.current
    var text by remember { mutableStateOf(wg.config.ifBlank { WireGuardModel.template() }) }
    var error by remember { mutableStateOf<String?>(null) }
    val import = rememberLauncherForActivityResult(ActivityResultContracts.GetContent()) { uri ->
        uri ?: return@rememberLauncherForActivityResult
        // A configuration is a few lines: something far larger was picked by mistake.
        runCatching {
            context.contentResolver.openInputStream(uri)!!.use { s ->
                val b = ByteArray(64 * 1024 + 1)
                var n = 0
                while (n < b.size) { val r = s.read(b, n, b.size - n); if (r < 0) break; n += r }
                check(n < b.size)
                String(b, 0, n)
            }
        }.onSuccess { text = it; error = null }.onFailure { error = "读不到这个文件" }
    }
    Dialog(onDismissRequest = close, properties = DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false)) {
        Scaffold(topBar = {
            TopAppBar(
                title = { Text("WireGuard 配置", maxLines = 1) },
                navigationIcon = { TextButton(onClick = close) { Text("取消") } },
                actions = { TextButton(onClick = { error = wg.save(text); if (error == null) close() }) { Text("保存") } },
            )
        }) { inner ->
            Column(Modifier.padding(inner).consumeWindowInsets(inner).imePadding().padding(horizontal = 12.dp).fillMaxSize()) {
                Row(Modifier.horizontalScroll(rememberScrollState())) {
                    TextButton(onClick = { clipboard.getText()?.text?.let { text = it } }) { Text("粘贴") }
                    TextButton(onClick = { import.launch("*/*") }) { Text("导入 .conf 文件") }
                    TextButton(onClick = { text = WireGuardModel.template() }) { Text("用模板") }
                }
                error?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(4.dp)) }
                OutlinedTextField(
                    text, { text = it }, textStyle = MaterialTheme.typography.bodySmall.copy(fontFamily = FontFamily.Monospace),
                    keyboardOptions = KeyboardOptions(autoCorrectEnabled = false),
                    modifier = Modifier.fillMaxWidth().weight(1f).padding(bottom = 12.dp),
                )
            }
        }
    }
}
