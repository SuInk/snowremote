package com.anyremote.app.ui

import android.graphics.Bitmap
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.aspectRatio
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyGridScope
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.DesktopWindows
import androidx.compose.material.icons.outlined.GppMaybe
import androidx.compose.material.icons.outlined.Lock
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material.icons.outlined.WebAsset
import androidx.compose.material3.Button
import androidx.compose.material3.CenterAlignedTopAppBar
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalClipboardManager
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import com.anyremote.app.core.AIStatus
import com.anyremote.app.core.AppEntry
import com.anyremote.app.core.AppModel
import com.anyremote.app.core.files
import com.anyremote.app.core.ConnectionState
import com.anyremote.app.core.DisplayInfo
import com.anyremote.app.core.HostInfo
import com.anyremote.app.core.StateSnapshot
import com.anyremote.app.core.TermSession
import com.anyremote.app.core.WindowInfo
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

/// The connected computer's windows, as cards with a still of each. The top bar holds the computer
/// (it opens the 电脑 panel) and the whole desktop; the cards get the rest.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun WindowsScreen(model: AppModel) {
    val snap = model.snapshot
    val connected = snap != null && model.connection.connected
    Scaffold(
        topBar = {
            CenterAlignedTopAppBar(
                title = { if (connected) ComputerCapsule(model, snap!!.host) else Text("窗口") },
                actions = {
                    if (connected) {
                        if (snap!!.host.screenLocked) {
                            Icon(Icons.Outlined.Lock, "电脑已锁屏", tint = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(end = 4.dp))
                        }
                        if (snap.displays.isNotEmpty()) DesktopButton(model, snap.displays)
                    }
                },
            )
        },
    ) { inner ->
        Box(Modifier.padding(top = inner.calculateTopPadding()).fillMaxSize()) {
            if (connected) {
                Column(Modifier.fillMaxSize()) {
                    // Locked: what's happening and the way to unlock, above the windows.
                    if (snap!!.host.screenLocked) LockBanner(model, Modifier.padding(horizontal = 16.dp, vertical = 8.dp))
                    Box(Modifier.weight(1f)) { WindowGrid(model, snap) }
                }
                // Fresh stills while the page is in view (not under a remote window).
                LaunchedEffect(Unit) {
                    while (true) {
                        if (model.streaming == null) model.requestThumbnails()
                        delay(15_000)
                    }
                }
            } else {
                // No computer picked: the computers, one tap from their windows.
                ComputerList(model)
            }
            // A file from the share sheet on its way to the computer.
            model.files.upload?.let {
                com.anyremote.app.stream.UploadCapsule(it, Modifier.align(Alignment.TopCenter).padding(top = 8.dp, start = 16.dp, end = 16.dp))
            }
        }
    }
}

private data class WindowCardModel(val app: AppEntry, val window: WindowInfo, val index: Int) {
    /// The window's own title when it says more than the app's name.
    val subtitle: String
        get() {
            var sub = if (window.title == app.name) "" else window.title
            if (sub.isEmpty() && app.windows.size > 1) sub = "窗口 ${index + 1}"
            return sub
        }
}

private fun cards(apps: List<AppEntry>) = apps.flatMap { app -> app.windows.mapIndexed { i, w -> WindowCardModel(app, w, i) } }

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun WindowGrid(model: AppModel, snapshot: StateSnapshot) {
    val ai = cards(snapshot.apps.filter { it.isAICoding })
    val others = cards(snapshot.apps.filter { !it.isAICoding && it.category != "terminal" })
    val agents = snapshot.sessions.filter { it.running && it.aiStatus != null }
    // AI apps on the computer that aren't open: one menu, not a card each.
    val idle = snapshot.apps.filter { it.isAICoding && it.windows.isEmpty() && (it.installedGui || it.installedCli) }
    var refreshing by remember { mutableStateOf(false) }
    val scope = rememberCoroutineScope()

    PullToRefreshBox(
        isRefreshing = refreshing,
        onRefresh = {
            refreshing = true
            model.refreshState()
            model.requestThumbnails(force = true)
            scope.launch {
                delay(500)
                refreshing = false
            }
        },
        modifier = Modifier.fillMaxSize(),
    ) {
        if (ai.isEmpty() && others.isEmpty() && agents.isEmpty()) {
            Column {
                if (permissionsMissing(snapshot.host)) PermissionBanner(snapshot.host, Modifier.padding(16.dp))
                EmptyWindows(model, snapshot, idle)
            }
            return@PullToRefreshBox
        }
        LazyVerticalGrid(
            columns = GridCells.Fixed(2),
            contentPadding = PaddingValues(start = 16.dp, end = 16.dp, top = 8.dp, bottom = 24.dp),
            horizontalArrangement = Arrangement.spacedBy(12.dp),
            verticalArrangement = Arrangement.spacedBy(16.dp),
            modifier = Modifier.fillMaxSize(),
        ) {
            if (permissionsMissing(snapshot.host)) {
                item(span = { GridItemSpan(maxLineSpan) }, key = "permissions") { PermissionBanner(snapshot.host) }
            }
            if (ai.isNotEmpty() || agents.isNotEmpty() || idle.isNotEmpty()) {
                header("AI 编程") { if (idle.isNotEmpty()) LaunchAIMenu(model, idle) }
                items(ai, key = { "w${it.window.windowId}" }) { WindowCard(model, it) }
                items(agents, key = { "t${it.sessionId}" }) { TerminalAgentCard(model, it) }
            }
            if (others.isNotEmpty()) {
                header("其他窗口", top = ai.isNotEmpty() || agents.isNotEmpty() || idle.isNotEmpty())
                items(others, key = { "w${it.window.windowId}" }) { WindowCard(model, it) }
            }
        }
    }
}

private fun LazyGridScope.header(title: String, top: Boolean = false, trailing: @Composable () -> Unit = {}) {
    item(span = { GridItemSpan(maxLineSpan) }, key = "h:$title") {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            modifier = Modifier.padding(start = 4.dp, end = 4.dp, top = if (top) 6.dp else 0.dp).height(32.dp),
        ) {
            Text(title, style = MaterialTheme.typography.titleSmall, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.weight(1f))
            trailing()
        }
    }
}

/// One window: its last still, the app, and what an AI app is doing; tapping opens it, holding it
/// offers the rest.
@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun WindowCard(model: AppModel, card: WindowCardModel) {
    val w = card.window
    var menu by remember { mutableStateOf(false) }
    val clipboard = LocalClipboardManager.current
    Box {
        Column(
            Modifier
                .clip(RoundedCornerShape(14.dp))
                .combinedClickable(onClick = { model.open(w) }, onLongClick = { menu = true }),
        ) {
            Box {
                Thumbnail(model.thumbnails[w.windowId], dimmed = w.minimized) { AppIcon(model, card.app.id, card.app.name, 36.dp) }
                model.status(w)?.let { StatusBadge(it, Modifier.align(Alignment.TopEnd).padding(6.dp)) }
                if (w.minimized) {
                    Text(
                        "已最小化", style = MaterialTheme.typography.labelSmall,
                        modifier = Modifier.align(Alignment.BottomStart).padding(6.dp)
                            .background(MaterialTheme.colorScheme.surfaceContainerHighest, RoundedCornerShape(50))
                            .padding(horizontal = 7.dp, vertical = 2.dp),
                    )
                }
            }
            Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(top = 8.dp, start = 2.dp, end = 2.dp)) {
                AppIcon(model, card.app.id, card.app.name, 18.dp)
                Spacer(Modifier.width(6.dp))
                Column {
                    Text(card.app.name, style = MaterialTheme.typography.bodyMedium, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    if (card.subtitle.isNotEmpty()) {
                        Text(card.subtitle, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    }
                }
            }
        }
        DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
            DropdownMenuItem(text = { Text("在电脑上置于最前") }, onClick = { menu = false; model.focus(w) })
            if (w.resized) DropdownMenuItem(text = { Text("恢复原来的尺寸") }, onClick = { menu = false; model.restore(w) })
            DropdownMenuItem(text = { Text("拷贝标题") }, onClick = { menu = false; clipboard.setText(AnnotatedString(w.title)) })
        }
    }
}

/// An AI agent running in a terminal on the computer.
@Composable
private fun TerminalAgentCard(model: AppModel, session: TermSession) {
    Column(Modifier.clip(RoundedCornerShape(14.dp)).combinedClickableCompat { model.tab = AppModel.Tab.TERMINALS }) {
        Box {
            Thumbnail(null, dimmed = false) {
                Icon(Icons.Outlined.Terminal, null, tint = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.size(34.dp))
            }
            model.status(session)?.let { StatusBadge(it, Modifier.align(Alignment.TopEnd).padding(6.dp)) }
        }
        Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(top = 8.dp, start = 2.dp, end = 2.dp)) {
            Icon(Icons.Outlined.Terminal, null, modifier = Modifier.size(18.dp), tint = MaterialTheme.colorScheme.onSurfaceVariant)
            Spacer(Modifier.width(6.dp))
            Column {
                Text(session.title.ifEmpty { "终端" }, style = MaterialTheme.typography.bodyMedium, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
                Text("终端", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
        }
    }
}

@OptIn(ExperimentalFoundationApi::class)
private fun Modifier.combinedClickableCompat(onClick: () -> Unit) = this.combinedClickable(onClick = onClick)

/// A window's still at 16:10, or a placeholder while there is none.
@Composable
fun Thumbnail(image: Bitmap?, dimmed: Boolean, placeholder: @Composable () -> Unit) {
    Box(
        contentAlignment = Alignment.Center,
        modifier = Modifier
            .fillMaxWidth()
            .aspectRatio(16f / 10f)
            .clip(RoundedCornerShape(14.dp))
            .background(MaterialTheme.colorScheme.surfaceContainer),
    ) {
        if (image != null) {
            Image(
                image.asImageBitmap(), null, contentScale = ContentScale.Crop,
                alignment = Alignment.TopCenter,
                modifier = Modifier.fillMaxSize().alpha(if (dimmed) 0.45f else 1f),
            )
        } else {
            placeholder()
        }
    }
}

@Composable
fun AppIcon(model: AppModel, appId: String, name: String, size: Dp) {
    val bmp = model.icons[appId]
    if (bmp != null) {
        Image(bmp.asImageBitmap(), name, modifier = Modifier.size(size))
    } else {
        Box(
            contentAlignment = Alignment.Center,
            modifier = Modifier.size(size).background(MaterialTheme.colorScheme.surfaceContainerHighest, RoundedCornerShape(size * 0.22f)),
        ) {
            Text(name.take(1), style = if (size > 24.dp) MaterialTheme.typography.titleMedium else MaterialTheme.typography.labelSmall)
        }
    }
}

@Composable
fun StatusBadge(status: AIStatus, modifier: Modifier = Modifier) {
    Row(
        verticalAlignment = Alignment.CenterVertically,
        modifier = modifier
            .background(MaterialTheme.colorScheme.surfaceContainerHighest.copy(alpha = 0.92f), RoundedCornerShape(50))
            .padding(horizontal = 8.dp, vertical = 3.dp),
    ) {
        Box(Modifier.size(7.dp).background(status.color, CircleShape))
        Spacer(Modifier.width(5.dp))
        Text(status.text, style = MaterialTheme.typography.labelSmall)
    }
}

fun permissionsMissing(h: HostInfo) = h.hasGui && (!h.screenRecordingGranted || !h.accessibilityGranted)

/// The computer is missing a permission: what stops working, and where to turn it on. A card atop
/// the windows rather than an icon in a corner, since without it the phone can't do its job.
@Composable
fun PermissionBanner(host: HostInfo, modifier: Modifier = Modifier, compact: Boolean = false) {
    val orange = Color(0xFFFF9F0A)
    Column(
        modifier
            .fillMaxWidth()
            .background(orange.copy(alpha = 0.12f), RoundedCornerShape(16.dp))
            .border(1.dp, orange.copy(alpha = 0.35f), RoundedCornerShape(16.dp))
            .padding(14.dp),
    ) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Icon(Icons.Outlined.GppMaybe, null, tint = orange, modifier = Modifier.size(20.dp))
            Spacer(Modifier.width(8.dp))
            Text("${host.hostname} 缺少权限", style = MaterialTheme.typography.titleSmall, fontWeight = FontWeight.SemiBold, color = MaterialTheme.colorScheme.onSurface)
        }
        Spacer(Modifier.height(6.dp))
        if (!host.screenRecordingGranted) PermissionLine("屏幕录制", "看不到窗口画面和缩略图")
        if (!host.accessibilityGranted) PermissionLine("辅助功能", "点击、打字、竖屏重排都用不了")
        if (!compact) {
            Spacer(Modifier.height(6.dp))
            Text(
                "在电脑上打开「系统设置 › 隐私与安全性」，在对应的项目里打开 AnyRemote；已经打开的，先关掉再重新打开。",
                style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

@Composable
private fun PermissionLine(name: String, effect: String) {
    Row(Modifier.padding(vertical = 1.dp)) {
        Text(name, style = MaterialTheme.typography.bodyMedium, fontWeight = FontWeight.Medium, color = MaterialTheme.colorScheme.onSurface)
        Spacer(Modifier.width(6.dp))
        Text(effect, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

/// The whole desktop: one button, or a menu when the computer has several screens.
@Composable
private fun DesktopButton(model: AppModel, displays: List<DisplayInfo>) {
    var menu by remember { mutableStateOf(false) }
    Box {
        IconButton(onClick = { if (displays.size == 1) model.open(displays[0]) else menu = true }) {
            Icon(Icons.Outlined.DesktopWindows, "整个桌面")
        }
        DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
            displays.forEach { d ->
                DropdownMenuItem(
                    text = { Text(d.name.ifEmpty { "显示器" } + if (d.main) "（主屏）" else "") },
                    onClick = { menu = false; model.open(d) },
                )
            }
        }
    }
}

/// AI apps installed on the computer but not open.
@Composable
private fun LaunchAIMenu(model: AppModel, apps: List<AppEntry>) {
    var menu by remember { mutableStateOf(false) }
    Box {
        TextButton(onClick = { menu = true }) { Text("打开") }
        DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
            apps.forEach { app ->
                DropdownMenuItem(
                    leadingIcon = { AppIcon(model, app.id, app.name, 22.dp) },
                    text = { Text(app.name) },
                    onClick = { menu = false; model.launchApp(app) },
                )
            }
        }
    }
}

@Composable
private fun EmptyWindows(model: AppModel, snapshot: StateSnapshot, idle: List<AppEntry>) {
    Column(
        horizontalAlignment = Alignment.CenterHorizontally,
        modifier = Modifier.fillMaxSize().padding(top = 120.dp, start = 32.dp, end = 32.dp),
    ) {
        Icon(Icons.Outlined.WebAsset, null, tint = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.size(44.dp))
        Spacer(Modifier.height(12.dp))
        Text("电脑上没有打开的窗口", style = MaterialTheme.typography.titleMedium)
        Spacer(Modifier.height(20.dp))
        val d = snapshot.displays.firstOrNull { it.main } ?: snapshot.displays.firstOrNull()
        if (d != null) Button(onClick = { model.open(d) }) { Text("看整个桌面") }
        if (idle.isNotEmpty()) LaunchAIMenu(model, idle)
    }
}

/// No computer yet, on its way, or it didn't work.
@Composable
fun NotConnected(model: AppModel) {
    val c = model.connection
    Column(
        horizontalAlignment = Alignment.CenterHorizontally,
        modifier = Modifier.fillMaxSize().padding(top = 140.dp, start = 32.dp, end = 32.dp),
    ) {
        when (c.phase) {
            ConnectionState.PHASE_CONNECTING -> {
                CircularProgressIndicator(Modifier.size(36.dp))
                Spacer(Modifier.height(16.dp))
                Text(if (c.host.hostname.isNotEmpty()) "正在连接 ${c.host.hostname}…" else "正在连接…", style = MaterialTheme.typography.titleMedium)
            }
            else -> {
                Surface(shape = CircleShape, color = MaterialTheme.colorScheme.surfaceContainer, modifier = Modifier.size(72.dp)) {
                    Box(contentAlignment = Alignment.Center) {
                        Icon(Icons.Outlined.DesktopWindows, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(34.dp))
                    }
                }
                Spacer(Modifier.height(16.dp))
                Text("没有连接电脑", style = MaterialTheme.typography.titleMedium)
                Spacer(Modifier.height(6.dp))
                val failed = c.phase == ConnectionState.PHASE_FAILED && c.errorMessage.isNotEmpty()
                Text(
                    if (failed) c.errorMessage else "在电脑上装好 AnyRemote，同一个 Wi-Fi 下会自动出现。",
                    style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
                    textAlign = androidx.compose.ui.text.style.TextAlign.Center,
                )
                Spacer(Modifier.height(20.dp))
                Button(onClick = { model.tab = AppModel.Tab.DEVICES }) { Text("选择电脑") }
            }
        }
    }
}
