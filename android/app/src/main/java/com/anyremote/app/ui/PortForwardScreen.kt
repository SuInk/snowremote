package com.anyremote.app.ui

import android.annotation.SuppressLint
import android.webkit.WebView
import android.webkit.WebViewClient
import androidx.compose.foundation.combinedClickable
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
import androidx.compose.material.icons.outlined.Language
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Surface
import androidx.compose.material3.TextField
import androidx.compose.material3.TextFieldDefaults
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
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
import androidx.compose.ui.text.style.TextAlign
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

    Dialog(onDismissRequest = { pf.sheet = false }, properties = DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false)) {
        PageStatusBar()
        Scaffold(topBar = {
            ComputerPageBar("端口转发", model.connection.host.hostname, { pf.sheet = false })
        }) { inner ->
            Column(Modifier.padding(inner).padding(16.dp).fillMaxSize().verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                val quiet = MaterialTheme.colorScheme.onSurfaceVariant
                Text("打开电脑上的网页", style = MaterialTheme.typography.titleSmall, color = quiet, modifier = Modifier.padding(horizontal = 16.dp))
                Surface(shape = RoundedCornerShape(14.dp), color = MaterialTheme.colorScheme.surfaceContainer, contentColor = MaterialTheme.colorScheme.onSurface) {
                    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(end = 12.dp)) {
                        TextField(
                            value = portText, onValueChange = { s -> portText = s.filter { it.isDigit() }.take(5) }, singleLine = true,
                            placeholder = { Text("电脑上的端口，如 3000") },
                            keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Number, imeAction = ImeAction.Go),
                            keyboardActions = KeyboardActions(onGo = { add() }),
                            colors = TextFieldDefaults.colors(
                                focusedContainerColor = Color.Transparent, unfocusedContainerColor = Color.Transparent,
                                focusedIndicatorColor = Color.Transparent, unfocusedIndicatorColor = Color.Transparent,
                            ),
                            modifier = Modifier.weight(1f),
                        )
                        TextButton(onClick = { add() }, enabled = portText.toIntOrNull() != null) { Text("打开") }
                    }
                }
                error?.let { Text(it, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(horizontal = 16.dp)) }
                Text(
                    "比如电脑上正在开发的网站。会在 AnyRemote 里打开，走同一条加密连接。",
                    style = MaterialTheme.typography.bodySmall, color = quiet, modifier = Modifier.padding(horizontal = 16.dp),
                )
                Row(Modifier.padding(vertical = 8.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    listOf(3000, 5173, 8000, 8080).forEach { p ->
                        PlaceChip(p.toString(), false, Modifier.weight(1f)) { portText = p.toString(); add() }
                    }
                }
                if (mine.isNotEmpty()) {
                    Text("正在转发", style = MaterialTheme.typography.titleSmall, color = quiet, modifier = Modifier.padding(horizontal = 16.dp))
                    Surface(shape = RoundedCornerShape(14.dp), color = MaterialTheme.colorScheme.surfaceContainer, contentColor = MaterialTheme.colorScheme.onSurface) {
                        Column {
                            mine.forEachIndexed { i, f ->
                                if (i > 0) HorizontalDivider(Modifier.padding(start = 52.dp), color = MaterialTheme.colorScheme.outlineVariant)
                                ForwardRow(f, open = { browsing = f }, stop = { pf.stop(f) })
                            }
                        }
                    }
                    Text("切到别的 App 时会停止。", style = MaterialTheme.typography.bodySmall, color = quiet, modifier = Modifier.padding(horizontal = 16.dp))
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
            modifier = Modifier.fillMaxWidth().combinedClickable(onClick = open, onLongClick = { menu = true }).padding(start = 16.dp, end = 4.dp, top = 8.dp, bottom = 8.dp),
        ) {
            Icon(Icons.Outlined.Language, null, tint = if (f.connections > 0) Color(0xFF30D158) else MaterialTheme.colorScheme.primary)
            Spacer(Modifier.width(12.dp))
            Column(Modifier.weight(1f)) {
                Text("端口 ${f.remotePort}")
                val (sub, bad) = when {
                    f.lastError.isNotEmpty() && f.connections == 0 -> f.lastError to true
                    f.connections > 0 -> "${f.connections} 个连接" to false
                    else -> "点一下打开" to false
                }
                Text(
                    sub, maxLines = 1, style = MaterialTheme.typography.bodySmall,
                    color = if (bad) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant,
                )
            }
            TextButton(onClick = stop) { Text("停止", color = MaterialTheme.colorScheme.error) }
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
    Dialog(onDismissRequest = close, properties = DialogProperties(usePlatformDefaultWidth = false, decorFitsSystemWindows = false)) {
        PageStatusBar()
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

/// One of a few places or ports across the page.
@Composable
fun PlaceChip(label: String, on: Boolean, modifier: Modifier = Modifier, onClick: () -> Unit) = Surface(
    selected = on, onClick = onClick, shape = RoundedCornerShape(50), modifier = modifier,
    color = if (on) MaterialTheme.colorScheme.primary else MaterialTheme.colorScheme.surfaceContainer,
    contentColor = if (on) MaterialTheme.colorScheme.onPrimary else MaterialTheme.colorScheme.onSurface,
) { Text(label, style = MaterialTheme.typography.labelLarge, textAlign = TextAlign.Center, maxLines = 1, modifier = Modifier.padding(vertical = 10.dp)) }
