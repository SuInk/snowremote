package com.anyremote.app.ui

import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.clickable
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.CenterAlignedTopAppBar
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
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
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.anyremote.app.core.AppModel
import com.anyremote.app.core.Computer
import com.anyremote.app.core.TermSession
import com.anyremote.app.core.tools

/// The computer's terminals: shells and AI agents that keep running when the phone leaves.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun TerminalsScreen(model: AppModel) {
    val snap = model.snapshot
    val connected = snap != null && model.connection.connected
    Scaffold(
        topBar = {
            CenterAlignedTopAppBar(
                title = { if (connected) ComputerCapsule(model, snap!!.host) else Text("终端") },
                actions = { if (connected) NewTerminalMenu(model, prominent = false) },
            )
        },
    ) { inner ->
        Box(Modifier.padding(top = inner.calculateTopPadding()).fillMaxSize()) {
            if (!connected) {
                // No computer picked: the terminals from last time, then the computers.
                ComputerList(model, terminals = true)
            } else if (snap!!.sessions.isEmpty()) {
                Column(
                    horizontalAlignment = Alignment.CenterHorizontally,
                    modifier = Modifier.fillMaxSize().padding(top = 140.dp),
                ) {
                    Icon(Icons.Outlined.Terminal, null, tint = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.size(44.dp))
                    Spacer(Modifier.height(12.dp))
                    Text("还没有终端", style = MaterialTheme.typography.titleMedium)
                    Spacer(Modifier.height(6.dp))
                    Text("终端在电脑上一直运行，手机离开也不会断。", color = MaterialTheme.colorScheme.onSurfaceVariant)
                    Spacer(Modifier.height(20.dp))
                    NewTerminalMenu(model, prominent = true)
                }
            } else {
                LazyColumn(contentPadding = PaddingValues(16.dp), verticalArrangement = Arrangement.spacedBy(0.dp)) {
                    item {
                        Surface(shape = RoundedCornerShape(14.dp), color = MaterialTheme.colorScheme.surfaceContainer) {
                            Column {
                                snap.sessions.forEachIndexed { i, s ->
                                    if (i > 0) HorizontalDivider(Modifier.padding(start = 56.dp), color = MaterialTheme.colorScheme.outlineVariant)
                                    SessionRow(model, s)
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

/// Each computer's terminals from when it was last connected: a tap connects and goes back into one.
/// A computer that can't be reached or woken now has none to go back to.
@Composable
internal fun SavedTerminalSections(model: AppModel, computers: List<Computer>) {
    for (c in computers) {
        val list = model.savedTerminals[c.id].orEmpty()
        if (list.isEmpty() || c.reach == Computer.Reach.OFFLINE && !model.tools.canWake(c)) continue
        Text(
            "${c.name} · 上次的终端",
            style = MaterialTheme.typography.titleSmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.padding(start = 16.dp, top = 8.dp, bottom = 8.dp),
        )
        Surface(shape = RoundedCornerShape(14.dp), color = MaterialTheme.colorScheme.surfaceContainer, modifier = Modifier.padding(bottom = 12.dp)) {
            Column {
                list.forEachIndexed { i, t ->
                    if (i > 0) HorizontalDivider(Modifier.padding(start = 56.dp), color = MaterialTheme.colorScheme.outlineVariant)
                    val opening = model.wantedTerminal?.let { it.first == c.id && it.second.id == t.id } == true
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        modifier = Modifier
                            .fillMaxWidth()
                            .clickable(enabled = !opening) { model.openSaved(t, c) }
                            .padding(horizontal = 16.dp, vertical = 12.dp),
                    ) {
                        Icon(Icons.Outlined.Terminal, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(24.dp))
                        Spacer(Modifier.width(16.dp))
                        Column(Modifier.weight(1f)) {
                            Text(t.name, style = MaterialTheme.typography.bodyLarge, color = MaterialTheme.colorScheme.onSurface, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            Text(
                                if (!opening) "上次开着" else if (c.id in model.tools.waking) "正在唤醒电脑…" else "正在打开…",
                                style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                    }
                }
            }
        }
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun SessionRow(model: AppModel, s: TermSession) {
    var menu by remember { mutableStateOf(false) }
    var ending by remember { mutableStateOf(false) }
    if (ending) EndTerminalDialog(s.title.ifEmpty { "终端" }, { ending = false }) { model.killTerminal(s) }
    Box {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            modifier = Modifier
                .fillMaxWidth()
                .combinedClickable(
                    onClick = {
                        if (s.running) model.openTerminal(s) else model.markSeen(s)
                    },
                    onLongClick = { menu = true },
                )
                .padding(horizontal = 16.dp, vertical = 12.dp),
        ) {
            Icon(Icons.Outlined.Terminal, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(24.dp))
            Spacer(Modifier.width(16.dp))
            Column(Modifier.weight(1f)) {
                Text(s.title.ifEmpty { "终端" }, style = MaterialTheme.typography.bodyLarge, maxLines = 1, overflow = TextOverflow.Ellipsis)
                val sub = if (!s.running) "已结束" else s.cwd.ifEmpty { s.command }
                if (sub.isNotEmpty()) {
                    Text(sub, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
            }
            model.status(s)?.let { StatusBadge(it) }
        }
        DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
            DropdownMenuItem(text = { Text("结束这个终端", color = MaterialTheme.colorScheme.error) }, onClick = {
                menu = false
                if (s.running) ending = true else model.killTerminal(s) // ended already: nothing in it to lose
            })
        }
    }
}

/// Asked before a terminal is ended, from the list and from its own screen: what runs in it stops too.
@Composable
internal fun EndTerminalDialog(name: String, onDismiss: () -> Unit, onEnd: () -> Unit) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("结束「$name」？") },
        text = { Text("里面正在运行的程序会一起停掉。") },
        confirmButton = { TextButton(onClick = { onDismiss(); onEnd() }) { Text("结束", color = MaterialTheme.colorScheme.error) } },
        dismissButton = { TextButton(onClick = onDismiss) { Text("取消") } },
    )
}

@Composable
private fun NewTerminalMenu(model: AppModel, prominent: Boolean) {
    var menu by remember { mutableStateOf(false) }
    Box {
        if (prominent) {
            Button(onClick = { menu = true }) {
                Icon(Icons.Filled.Add, null, Modifier.size(18.dp))
                Spacer(Modifier.width(6.dp))
                Text("新建终端")
            }
        } else {
            IconButton(onClick = { menu = true }) { Icon(Icons.Filled.Add, "新建终端") }
        }
        DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
            NewTerminalItems(model) { menu = false }
        }
    }
}

/// What a new terminal can start with: a shell, or an AI coding tool the computer has.
@Composable
internal fun NewTerminalItems(model: AppModel, onPicked: () -> Unit) {
    DropdownMenuItem(text = { Text("终端（Shell）") }, onClick = { onPicked(); model.createTerminal("shell", "终端") })
    val clis = model.snapshot?.apps.orEmpty().filter { it.installedCli && it.category != "terminal" }
    if (clis.isNotEmpty()) {
        HorizontalDivider()
        Text("AI 编程", style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(horizontal = 12.dp, vertical = 6.dp))
        clis.forEach { app ->
            DropdownMenuItem(text = { Text(app.name) }, onClick = { onPicked(); model.createTerminal(app.id, app.name) })
        }
    }
}
