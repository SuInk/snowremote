package com.anyremote.app.stream

import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyGridItemSpanScope
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Check
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.anyremote.app.core.AppModel
import com.anyremote.app.core.InstalledApp
import com.anyremote.app.core.RemoteAppLink
import com.anyremote.app.core.StreamTarget
import com.anyremote.app.core.WindowInfo
import com.anyremote.app.core.appLinks
import com.anyremote.app.ui.AppIcon
import com.anyremote.app.ui.SearchBar

/// 应用, over a remote screen, by icons: the apps with open windows (minimized ones and those on another
/// desktop too; with several, a menu asks which), and the installed apps to open. While the whole
/// desktop is watched, a pick comes to the front there; on a window, the picture goes to it. The
/// desktop itself is in 屏幕.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SwitcherSheet(model: AppModel, target: StreamTarget, onDismiss: () -> Unit) {
    var query by remember { mutableStateOf("") }
    val q = query.trim()
    fun match(vararg s: String) = q.isEmpty() || s.any { it.contains(q, ignoreCase = true) }
    val isDesktop = target.appId.isEmpty()
    val snap = model.snapshot
    val apps = snap?.apps ?: emptyList()
    val running = apps.map { a -> a to a.windows.filter { match(a.name, it.title) } }.filter { it.second.isNotEmpty() }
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
        Text("应用", style = MaterialTheme.typography.titleLarge, modifier = Modifier.padding(start = 20.dp, bottom = 8.dp))
        SearchBar(query, "搜索应用或窗口") { query = it }
        val whole: LazyGridItemSpanScope.() -> GridItemSpan = { GridItemSpan(maxLineSpan) }
        LazyVerticalGrid(
            GridCells.Fixed(4), Modifier.fillMaxWidth().padding(top = 8.dp),
            contentPadding = PaddingValues(start = 16.dp, end = 16.dp, bottom = 24.dp),
            horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp),
        ) {
            items(running, key = { "o${it.first.id}" }) { (app, windows) ->
                LaunchedEffect(app.id) { model.needIcon(app.id) }
                var asked by remember { mutableStateOf(false) }
                val one = windows.singleOrNull()
                // Found by its window's title: that is what to show.
                val name = if (one != null && !match(app.name)) one.title else app.name
                Box {
                    Tile(name, !isDesktop && app.id == target.appId, windows.size, { AppIcon(model, app.id, app.name, 52.dp) }) {
                        if (one != null) pick(one) else asked = true
                    }
                    DropdownMenu(expanded = asked, onDismissRequest = { asked = false }) {
                        windows.forEach { w ->
                            val label = listOfNotNull(
                                w.title.ifEmpty { app.name },
                                "已最小化".takeIf { w.minimized },
                                "在别的桌面".takeIf { w.otherSpace },
                            ).joinToString(" · ")
                            DropdownMenuItem(
                                text = { Text(label, maxLines = 2, overflow = TextOverflow.Ellipsis) },
                                trailingIcon = { if (!isDesktop && w.windowId == target.windowId) Icon(Icons.Filled.Check, "正在看") },
                                onClick = { asked = false; pick(w) },
                            )
                        }
                    }
                }
            }
            if (closed.isNotEmpty()) item(span = whole) {
                Text(
                    "打开应用", style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.padding(top = 12.dp),
                )
            }
            items(closed, key = { "a${it.id}" }) { a ->
                LaunchedEffect(a.id) { model.needIcon(a.id) }
                Tile(a.name, false, 1, { AppIcon(model, a.id, a.name, 52.dp) }) { launch(a) }
            }
            if (running.isEmpty() && closed.isEmpty() && q.isNotEmpty()) item(span = whole) {
                Text("没找到「$q」", color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(8.dp))
            }
        }
    }
}

/// An app by its icon, with how many windows it has when several.
@Composable
private fun Tile(name: String, on: Boolean, count: Int, icon: @Composable () -> Unit, onClick: () -> Unit) = Column(
    horizontalAlignment = Alignment.CenterHorizontally,
    verticalArrangement = Arrangement.spacedBy(6.dp, Alignment.CenterVertically),
    modifier = Modifier.fillMaxWidth().height(92.dp).clip(RoundedCornerShape(16.dp))
        .background(if (on) MaterialTheme.colorScheme.primary.copy(alpha = 0.28f) else Color.Transparent)
        .clickable(role = Role.Button, onClick = onClick)
        .clearAndSetSemantics {
            contentDescription = if (count > 1) "$name，$count 个窗口" else name
            role = Role.Button
            selected = on
            onClick { onClick(); true }
        },
) {
    Box {
        icon()
        if (count > 1) Text(
            "$count", color = Color.White, style = MaterialTheme.typography.labelSmall, textAlign = TextAlign.Center,
            modifier = Modifier.align(Alignment.TopEnd).offset(6.dp, (-6).dp).background(Color(0xFF595959), CircleShape)
                .widthIn(min = 18.dp).padding(horizontal = 5.dp, vertical = 1.dp),
        )
    }
    Text(name, style = MaterialTheme.typography.labelMedium, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.padding(horizontal = 4.dp))
}
