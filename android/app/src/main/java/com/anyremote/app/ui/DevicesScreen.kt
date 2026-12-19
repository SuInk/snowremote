package com.anyremote.app.ui

import kotlinx.coroutines.launch
import kotlinx.coroutines.delay
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.ui.draw.rotate
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.animation.core.tween
import androidx.compose.animation.core.animateFloatAsState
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
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.anyremote.app.core.AppModel
import com.anyremote.app.core.Computer
import com.anyremote.app.core.ConnectionState
import com.anyremote.app.stream.streamEvents
import androidx.compose.foundation.Image
import androidx.compose.foundation.border
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.runtime.LaunchedEffect

/// Every computer: the one connected, the account's, others found nearby, and the rest remembered. Its own
/// tab, so switching computers is one tap from anywhere.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun DevicesScreen(model: AppModel) {
    var addingSsh by remember { mutableStateOf(false) }
    var menu by remember { mutableStateOf(false) }
    Scaffold(
        topBar = {
            CenterAlignedTopAppBar(
                title = { Text("电脑") },
                actions = {
                    val scope = rememberCoroutineScope()
                    var refreshing by remember { mutableStateOf(false) }
                    val turn by animateFloatAsState(if (refreshing) 360f else 0f, tween(if (refreshing) 800 else 0), label = "refresh")
                    IconButton(enabled = !refreshing, onClick = {
                        refreshing = true
                        model.refreshComputers()
                        scope.launch { delay(1200); refreshing = false }
                    }) { Icon(Icons.Filled.Refresh, "刷新", Modifier.rotate(turn)) }
                    Box {
                        IconButton(onClick = { menu = true }) { Icon(Icons.Filled.Add, "添加") }
                        DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                            DropdownMenuItem(text = { Text("添加服务器（SSH / VNC / RDP）") }, onClick = { menu = false; addingSsh = true })
                        }
                    }
                },
            )
        },
    ) { inner ->
        ComputerList(model, Modifier.padding(top = inner.calculateTopPadding()), servers = true)
    }
    if (addingSsh) SshHostSheet(model, null) { addingSsh = false }
}

/// The computers to pick from: the 设备 tab, and 窗口 while no computer is picked.
@Composable
fun ComputerList(model: AppModel, modifier: Modifier = Modifier, servers: Boolean = false) {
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
            // Not signed in to Tailscale: computers on this Wi-Fi still show up; signing in reaches them from anywhere.
            if (model.tailnet.needsLogin) TailnetSignInCard(model.tailnet)
            // The one connected but not found nearby right now still leads the list.
            val current = if (currentId.isNotEmpty() && online.none { it.id == currentId }) {
                listOf(Computer(currentId, c.host.hostname, Computer.Reach.LAN))
            } else emptyList()
            // One list: the ones this phone knows, then others found nearby.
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
                        "确认电脑上开着 AnyRemote、登录了同一个 Tailscale 账号。",
                        color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center,
                    )
                }
            }
            // A failure no row owns.
            val orphan = c.phase == ConnectionState.PHASE_FAILED && c.errorMessage.isNotEmpty() &&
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
    val events = model.streamEvents
    LaunchedEffect(c.id) { events.loadStill(c.id) }
    val still = if (c.reach == Computer.Reach.OFFLINE && !isCurrent) events.wallpapers[c.id] ?: events.screenStills[c.id] else events.screenStills[c.id]
    // The connected one goes into its whole desktop; any other is switched to.
    val tap = {
        val main = model.snapshot?.displays?.let { d -> d.firstOrNull { it.main } ?: d.firstOrNull() }
        if (isCurrent && conn.connected && main != null) model.open(main) else model.switchTo(c)
    }
    Box {
      Column(Modifier.fillMaxWidth().combinedClickable(onClick = tap, onLongClick = { menu = true })) {
        if (still != null) {
            // The screen as it was last seen: tap to go back into it.
            Image(
                still.asImageBitmap(), "${c.name} 的屏幕", contentScale = ContentScale.Crop,
                modifier = Modifier
                    .padding(start = 12.dp, end = 12.dp, top = 12.dp)
                    .fillMaxWidth()
                    .height(170.dp)
                    .clip(RoundedCornerShape(12.dp))
                    .border(1.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.4f), RoundedCornerShape(12.dp))
                    .alpha(if (c.reach == Computer.Reach.OFFLINE && !isCurrent) 0.5f else 1f),
            )
        }
        Row(
            verticalAlignment = Alignment.CenterVertically,
            modifier = Modifier
                .fillMaxWidth()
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
                    isCurrent && conn.connecting -> "正在连接…"
                    isCurrent -> "已连接 · " + model.route()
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
        FilledTonalButton(onClick = { model.switchTo(c) }) { Text("连接") }
    }
}
