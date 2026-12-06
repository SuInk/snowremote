package com.anyremote.app.ui

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.background
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.outlined.Language
import androidx.compose.material.icons.outlined.Laptop
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.CenterAlignedTopAppBar
import androidx.compose.material3.IconButton
import androidx.compose.material3.OutlinedTextField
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
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.input.KeyboardType
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.anyremote.app.core.AppModel
import com.anyremote.app.core.Computer
import com.anyremote.app.core.ConnectionState

/// Every computer: the one connected, new ones nearby to pair, and the rest remembered. Its own
/// tab, so switching computers is one tap from anywhere.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun DevicesScreen(model: AppModel) {
    var address by remember { mutableStateOf(false) }
    var addingSsh by remember { mutableStateOf(false) }
    var menu by remember { mutableStateOf(false) }
    Scaffold(
        topBar = {
            CenterAlignedTopAppBar(
                title = { Text("电脑") },
                actions = {
                    Box {
                        IconButton(onClick = { menu = true }) { Icon(Icons.Filled.Add, "添加") }
                        DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                            DropdownMenuItem(text = { Text("帮别人远程协助（输入地址）") }, onClick = { menu = false; address = true })
                            DropdownMenuItem(text = { Text("添加 SSH 服务器") }, onClick = { menu = false; addingSsh = true })
                        }
                    }
                },
            )
        },
    ) { inner ->
        ComputerList(model, Modifier.padding(top = inner.calculateTopPadding()), servers = true) { address = true }
    }
    if (address) AddressDialog(model) { address = false }
    if (addingSsh) SshHostSheet(model, null) { addingSsh = false }
}

/// The computers to pick from: the 设备 tab, and 窗口 while no computer is picked.
@Composable
fun ComputerList(model: AppModel, modifier: Modifier = Modifier, servers: Boolean = false, byAddress: () -> Unit) {
    val (mine, nearbyOnly) = model.computers
    val c = model.connection
    val currentId = if (c.live) c.host.hostId else ""
    val online = mine.filter { it.reach != Computer.Reach.OFFLINE || it.id == currentId }
    val offline = mine.filter { it.reach == Computer.Reach.OFFLINE && it.id != currentId }
    Column(
        modifier
            .fillMaxSize()
            .verticalScroll(rememberScrollState())
            .padding(horizontal = 16.dp, vertical = 8.dp),
    ) {
            // The one connected but not found nearby right now still leads the list.
            val current = if (currentId.isNotEmpty() && online.none { it.id == currentId }) {
                listOf(Computer(currentId, c.host.hostname, Computer.Reach.LAN))
            } else emptyList()
            // One list: the ones this phone knows, then new ones nearby (their row says 配对).
            Section("我的设备", current + online + nearbyOnly) {
                if (it in nearbyOnly) NewComputerRow(model, it) else ComputerRow(model, it, currentId)
            }
            Section("离线", offline) { ComputerRow(model, it, currentId) }
            if (mine.isEmpty() && nearbyOnly.isEmpty() && current.isEmpty()) {
                Column(horizontalAlignment = Alignment.CenterHorizontally, modifier = Modifier.fillMaxWidth().padding(top = 96.dp)) {
                    Icon(Icons.Outlined.Laptop, null, tint = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.size(44.dp))
                    Spacer(Modifier.height(12.dp))
                    Text("附近还没找到电脑", style = MaterialTheme.typography.titleMedium)
                    Spacer(Modifier.height(6.dp))
                    Text(
                        "确认电脑上开着 AnyRemote、和手机在同一个 Wi-Fi，或者直接输入电脑的地址。",
                        color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center,
                    )
                    Spacer(Modifier.height(16.dp))
                    FilledTonalButton(onClick = byAddress, modifier = Modifier.height(44.dp)) {
                        Icon(Icons.Outlined.Language, null, Modifier.size(18.dp))
                        Spacer(Modifier.width(8.dp))
                        Text("通过地址连接")
                    }
                }
            }
            // A failure no row owns (an address typed in): under the way it was tried.
            val orphan = c.phase == ConnectionState.PHASE_FAILED && c.errorMessage.isNotEmpty() && c.errorCode != "pin_required" &&
                (mine + nearbyOnly).none { model.failure(it) != null }
            if (orphan) {
                Text(c.errorMessage, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(start = 8.dp, top = 8.dp))
            }
            // Servers without AnyRemote, over SSH: only on 设备.
            if (servers) ServersSection(model)
            Spacer(Modifier.height(16.dp))
    }
}

@Composable
private fun <T> Section(title: String, items: List<T>, row: @Composable (T) -> Unit) {
    if (items.isEmpty()) return
    Text(title, style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(start = 8.dp, top = 8.dp, bottom = 6.dp))
    Surface(shape = RoundedCornerShape(14.dp), color = MaterialTheme.colorScheme.surfaceContainerHighest.copy(alpha = 0.5f), modifier = Modifier.padding(bottom = 12.dp)) {
        Column {
            items.forEachIndexed { i, it ->
                if (i > 0) HorizontalDivider(Modifier.padding(start = 60.dp), color = MaterialTheme.colorScheme.outlineVariant)
                row(it)
            }
        }
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun ComputerRow(model: AppModel, c: Computer, currentId: String) {
    var menu by remember { mutableStateOf(false) }
    val isCurrent = c.id == currentId
    val conn = model.connection
    Box {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            modifier = Modifier
                .fillMaxWidth()
                .combinedClickable(onClick = { model.switchTo(c) }, onLongClick = { menu = true })
                .padding(horizontal = 16.dp, vertical = 12.dp),
        ) {
            Icon(
                Icons.Outlined.Laptop, null, modifier = Modifier.size(28.dp),
                tint = if (c.reach == Computer.Reach.OFFLINE && !isCurrent) MaterialTheme.colorScheme.onSurfaceVariant else MaterialTheme.colorScheme.primary,
            )
            Spacer(Modifier.width(16.dp))
            Column(Modifier.weight(1f)) {
                Text(c.name, style = MaterialTheme.typography.bodyLarge, maxLines = 1, overflow = TextOverflow.Ellipsis)
                val failed = model.failure(c)
                val sub = when {
                    failed != null -> failed
                    isCurrent && conn.phase == ConnectionState.PHASE_APPROVAL -> "等电脑上点「允许」"
                    isCurrent && conn.connecting -> "正在连接…"
                    isCurrent -> "已连接 · " + model.route()
                    c.onAccount -> c.reachText + " · 同一账号"
                    else -> c.reachText
                }
                Row(verticalAlignment = Alignment.CenterVertically) {
                    if (isCurrent && conn.connected) {
                        Box(Modifier.size(7.dp).background(Color(0xFF30D158), CircleShape))
                        Spacer(Modifier.width(5.dp))
                    }
                    Text(sub, style = MaterialTheme.typography.bodySmall, color = if (failed != null) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
            when {
                isCurrent && conn.connecting -> CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp)
                isCurrent -> Icon(Icons.Filled.Check, "已连接", tint = MaterialTheme.colorScheme.primary)
            }
        }
        DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
            if (isCurrent) {
                DropdownMenuItem(text = { Text("断开连接") }, onClick = { menu = false; model.disconnect() })
            }
            if (c.saved != null) {
                DropdownMenuItem(text = { Text("忘记这台电脑", color = MaterialTheme.colorScheme.error) }, onClick = { menu = false; model.forget(c) })
            }
        }
    }
}

@Composable
private fun NewComputerRow(model: AppModel, c: Computer) {
    Row(
        verticalAlignment = Alignment.CenterVertically,
        modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 10.dp),
    ) {
        Icon(Icons.Outlined.Laptop, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(28.dp))
        Spacer(Modifier.width(16.dp))
        Column(Modifier.weight(1f)) {
            Text(c.name, style = MaterialTheme.typography.bodyLarge, maxLines = 1, overflow = TextOverflow.Ellipsis)
            val failed = model.failure(c)
            Text(failed ?: c.reachText, style = MaterialTheme.typography.bodySmall, color = if (failed != null) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant)
        }
        FilledTonalButton(onClick = { model.switchTo(c) }) { Text("配对") }
    }
}

@Composable
internal fun AddressDialog(model: AppModel, onDone: () -> Unit) {
    var text by remember { mutableStateOf("") }
    val go = {
        if (model.connectAddress(text)) onDone()
    }
    AlertDialog(
        onDismissRequest = onDone,
        title = { Text("通过地址连接") },
        text = {
            Column {
                Text("电脑的 IP 地址，或者电脑上「本机被控」页的配对链接。", color = MaterialTheme.colorScheme.onSurfaceVariant)
                Spacer(Modifier.height(12.dp))
                OutlinedTextField(
                    value = text, onValueChange = { text = it }, singleLine = true,
                    placeholder = { Text("192.168.1.5") },
                    keyboardOptions = KeyboardOptions(keyboardType = KeyboardType.Uri, imeAction = ImeAction.Go),
                    keyboardActions = KeyboardActions(onGo = { go() }),
                    modifier = Modifier.fillMaxWidth(),
                )
            }
        },
        confirmButton = { TextButton(onClick = { go() }, enabled = text.isNotBlank()) { Text("连接") } },
        dismissButton = { TextButton(onClick = onDone) { Text("取消") } },
    )
}
