package com.anyremote.app.ui

import android.annotation.SuppressLint
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.SwapHoriz
import androidx.compose.material3.Button
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.unit.dp
import androidx.compose.ui.viewinterop.AndroidView
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import com.anyremote.app.core.AppModel
import com.anyremote.app.core.PortForward
import kotlinx.coroutines.delay

/// Shown once at the root when the 端口转发 page is asked for.
@Composable
fun PortForwardHost(model: AppModel) {
    if (model.forwards.sheet) PortForwardScreen(model)
}

/// Opens what a computer serves to itself (a dev server on localhost:3000, say) on this phone,
/// through the encrypted connection.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun PortForwardScreen(model: AppModel) {
    val pf = model.forwards
    var portText by remember { mutableStateOf("") }
    var error by remember { mutableStateOf<String?>(null) }
    var browsing by remember { mutableStateOf<PortForward?>(null) }
    val hostId = model.connection.host.hostId
    val mine = pf.forwards.filter { it.hostId == hostId }
    LaunchedEffect(Unit) { while (true) { pf.reload(); delay(1000) } }

    fun add() {
        val port = portText.toIntOrNull() ?: return
        pf.add(port).onSuccess { local ->
            error = null
            portText = ""
            browsing = pf.forwards.firstOrNull { it.localPort == local }
        }.onFailure { error = it.message }
    }

    Dialog(onDismissRequest = { pf.sheet = false }, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        Scaffold(topBar = {
            TopAppBar(title = { Text("端口转发") }, actions = { TextButton(onClick = { pf.sheet = false }) { Text("完成") } })
        }) { inner ->
            Column(Modifier.padding(inner).padding(16.dp).fillMaxSize().verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    OutlinedTextField(
                        value = portText, onValueChange = { s -> portText = s.filter { it.isDigit() }.take(5) }, singleLine = true,
                        placeholder = { Text("电脑上的端口，如 3000") },
                        keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number, imeAction = ImeAction.Go),
                        keyboardActions = KeyboardActions(onGo = { add() }),
                        modifier = Modifier.weight(1f),
                    )
                    Spacer(Modifier.width(8.dp))
                    Button(onClick = { add() }, enabled = portText.toIntOrNull() != null) { Text("转发") }
                }
                Row(Modifier.horizontalScroll(rememberScrollState()), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    listOf(3000, 5173, 8000, 8080, 4200).forEach { p ->
                        OutlinedButton(onClick = { portText = p.toString(); add() }) { Text(p.toString()) }
                    }
                }
                error?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall) }
                Text(
                    "只能转发电脑本机（localhost）上的端口，数据走和画面同一条端到端加密连接。手机上的端口只在 AnyRemote 处于前台时开着，切到后台就全部关闭。",
                    style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                )
                if (mine.isNotEmpty()) {
                    Text("已转发", style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.primary, modifier = Modifier.padding(top = 8.dp))
                    mine.forEach { f -> ForwardRow(f, open = { browsing = f }, stop = { pf.stop(f) }) }
                }
            }
        }
    }
    browsing?.let { f -> ForwardBrowser(f) { browsing = null } }
}

@Composable
private fun ForwardRow(f: PortForward, open: () -> Unit, stop: () -> Unit) {
    var menu by remember { mutableStateOf(false) }
    val clipboard = LocalClipboardManager.current
    Box {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            modifier = Modifier.fillMaxWidth().combinedClickable(onClick = open, onLongClick = { menu = true }).padding(vertical = 8.dp),
        ) {
            Icon(Icons.Outlined.SwapHoriz, null, tint = if (f.connections > 0) Color(0xFF30D158) else MaterialTheme.colorScheme.primary)
            Spacer(Modifier.width(12.dp))
            Column(Modifier.weight(1f)) {
                Text("电脑 :${f.remotePort} → 手机 :${f.localPort}")
                val (sub, bad) = when {
                    f.lastError.isNotEmpty() && f.connections == 0 -> f.lastError to true
                    f.connections > 0 -> "${f.connections} 个连接" to false
                    else -> f.url to false
                }
                Text(
                    sub, maxLines = 1, style = MaterialTheme.typography.bodySmall,
                    color = if (bad) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            IconButton(onClick = stop) { Icon(Icons.Outlined.Close, "停止转发") }
        }
        DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
            DropdownMenuItem(text = { Text("在 App 内打开") }, onClick = { menu = false; open() })
            DropdownMenuItem(text = { Text("拷贝地址") }, onClick = { menu = false; clipboard.setText(AnnotatedString(f.url)) })
            DropdownMenuItem(text = { Text("停止转发", color = MaterialTheme.colorScheme.error) }, onClick = { menu = false; stop() })
        }
    }
}

/// A browser inside the app: the forwarded port lives in this app, so the page has to open here,
/// not in another browser (which would send the app to the background and close the port).
@OptIn(ExperimentalMaterial3Api::class)
@SuppressLint("SetJavaScriptEnabled")
@Composable
private fun ForwardBrowser(f: PortForward, close: () -> Unit) {
    Dialog(onDismissRequest = close, properties = DialogProperties(usePlatformDefaultWidth = false)) {
        Scaffold(topBar = {
            TopAppBar(
                title = { Text(f.url, maxLines = 1, style = MaterialTheme.typography.titleSmall) },
                navigationIcon = { IconButton(onClick = close) { Icon(Icons.Outlined.Close, "关闭") } },
            )
        }) { inner ->
            AndroidView(
                factory = { ctx ->
                    WebView(ctx).apply {
                        settings.javaScriptEnabled = true
                        settings.domStorageEnabled = true
                        webViewClient = WebViewClient()
                        loadUrl(f.url)
                    }
                },
                modifier = Modifier.padding(inner).fillMaxSize(),
            )
        }
    }
}
