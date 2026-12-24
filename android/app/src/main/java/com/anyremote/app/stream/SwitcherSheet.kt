package com.anyremote.app.stream

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.outlined.DesktopWindows
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.anyremote.app.core.AppModel
import com.anyremote.app.core.InstalledApp
import com.anyremote.app.core.RemoteAppLink
import com.anyremote.app.core.StreamTarget
import com.anyremote.app.core.WindowInfo
import com.anyremote.app.core.appLinks
import com.anyremote.app.ui.AppIcon

/// 切换, over a remote screen: the computer's screens and desktops, every open window (minimized
/// ones and those on another desktop too), and its installed apps to open. While the whole desktop
/// is watched, a pick comes to the front there; on a window, the picture goes to it.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SwitcherSheet(model: AppModel, target: StreamTarget, onSplit: (() -> Unit)? = null, onDismiss: () -> Unit) {
    var query by remember { mutableStateOf("") }
    val q = query.trim()
    fun match(vararg s: String) = q.isEmpty() || s.any { it.contains(q, ignoreCase = true) }
    val isDesktop = target.appId.isEmpty()
    val snap = model.snapshot
    val displays = snap?.displays ?: emptyList()
    val apps = snap?.apps ?: emptyList()
    val rows = apps.flatMap { a -> a.windows.filter { match(a.name, it.title) }.map { a to it } }
    val open = apps.filter { it.windows.isNotEmpty() }.map { it.id }.toSet()
    val closed = model.installedApps.filter { it.id !in open && match(it.name) }

    fun pick(w: WindowInfo) {
        onDismiss()
        if (isDesktop) model.focus(w) else if (w.windowId != target.windowId) model.open(w)
    }
    fun launch(a: InstalledApp) {
        onDismiss()
        if (isDesktop) { model.launchApp(a.id); return }
        val h = model.connection.host
        model.appLinks.open(RemoteAppLink(hostId = h.hostId, hostName = h.hostname, appId = a.id, appName = a.name))
    }

    LaunchedEffect(Unit) {
        model.refreshState()
        model.requestInstalledApps()
    }
    ModalBottomSheet(onDismissRequest = onDismiss) {
        OutlinedTextField(
            value = query, onValueChange = { query = it }, singleLine = true,
            placeholder = { Text("搜索应用或窗口") }, leadingIcon = { Icon(Icons.Outlined.Search, null) },
            modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp),
        )
        LazyColumn(Modifier.fillMaxWidth().padding(top = 8.dp)) {
            if (q.isEmpty()) {
                if (onSplit != null) item {
                    Line("分屏", "下半屏再放一个窗口", false, { Icon(StreamBarItem.SPLIT.icon, null, Modifier.size(28.dp)) }, onSplit)
                }
                item { Header("桌面") }
                items(displays, key = { "d${it.displayId}" }) { d ->
                    // Its number changes on a Mac without a monitor: the only one is the one shown.
                    val on = isDesktop && (displays.size == 1 || d.displayId == target.windowId)
                    Line(
                        title = if (displays.size > 1) d.name.ifEmpty { "显示器" } + if (d.main) "（主屏）" else "" else "整个桌面",
                        detail = "", selected = on, icon = { Icon(Icons.Outlined.DesktopWindows, null, Modifier.size(28.dp)) },
                    ) { onDismiss(); if (!on) model.open(d) }
                }
                if (isDesktop && snap?.host?.spaces == true) item {
                    Row(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 4.dp), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                        listOf("← 左桌面" to -1L, "所有窗口" to 0L, "右桌面 →" to 1L).forEach { (name, way) ->
                            FilledTonalButton(
                                onClick = { onDismiss(); model.switchSpace(way) }, modifier = Modifier.weight(1f),
                                contentPadding = androidx.compose.foundation.layout.PaddingValues(horizontal = 4.dp),
                            ) { Text(name, maxLines = 1) }
                        }
                    }
                }
            }
            if (rows.isNotEmpty()) item { Header("打开的窗口") }
            items(rows, key = { "w${it.second.windowId}" }) { (app, w) ->
                val detail = listOfNotNull(
                    w.title.takeIf { it.isNotEmpty() && it != app.name },
                    "已最小化".takeIf { w.minimized },
                    "在别的桌面".takeIf { w.otherSpace },
                ).joinToString(" · ")
                Line(app.name, detail, !isDesktop && w.windowId == target.windowId, { AppIcon(model, app.id, app.name, 32.dp) }) { pick(w) }
            }
            if (closed.isNotEmpty()) item { Header("打开应用") }
            items(closed, key = { "a${it.id}" }) { a ->
                LaunchedEffect(a.id) { model.needIcon(a.id) }
                Line(a.name, "", false, { AppIcon(model, a.id, a.name, 32.dp) }) { launch(a) }
            }
            if (rows.isEmpty() && closed.isEmpty() && q.isNotEmpty()) item {
                Text("没找到「$q」", color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(24.dp))
            }
        }
    }
}

@Composable
private fun Header(title: String) {
    Text(
        title, style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.primary,
        modifier = Modifier.padding(start = 16.dp, top = 14.dp, bottom = 4.dp),
    )
}

@Composable
private fun Line(title: String, detail: String, selected: Boolean, icon: @Composable () -> Unit, onClick: () -> Unit) {
    Row(
        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(14.dp),
        modifier = Modifier.fillMaxWidth().clickable(onClick = onClick).heightIn(min = 52.dp).padding(horizontal = 16.dp, vertical = 6.dp),
    ) {
        icon()
        Column(Modifier.weight(1f)) {
            Text(title, maxLines = 1, overflow = TextOverflow.Ellipsis)
            if (detail.isNotEmpty()) Text(
                detail, maxLines = 1, overflow = TextOverflow.Ellipsis,
                style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        if (selected) Icon(Icons.Filled.Check, "正在看")
    }
}
