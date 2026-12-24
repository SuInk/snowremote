package com.anyremote.app.ui

import androidx.compose.animation.core.tween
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
import androidx.compose.runtime.DisposableEffect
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
import androidx.compose.foundation.clickable
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.rememberLazyListState
import androidx.compose.foundation.lazy.items
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material.icons.automirrored.outlined.KeyboardArrowRight
import androidx.compose.material.icons.outlined.AddToHomeScreen
import androidx.compose.material.icons.outlined.ArrowDropDown
import androidx.compose.material.icons.outlined.AspectRatio
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material.icons.outlined.FlipToFront
import androidx.compose.material.icons.outlined.Image
import androidx.compose.material.icons.outlined.OpenInFull
import androidx.compose.material.icons.outlined.Restore
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.TextField
import androidx.compose.material3.TextFieldDefaults
import androidx.compose.material3.TopAppBar
import com.anyremote.app.core.StreamTarget
import com.anyremote.app.core.appLinks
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

/// The connected computer's windows, one row per app (direction B). The top bar holds the computer
/// (it opens the 电脑 panel), search and the whole desktop; AI work that needs you sits on top.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun WindowsScreen(model: AppModel) {
    val snap = model.snapshot
    val connected = snap != null && model.connection.connected
    var searching by rememberSaveable { mutableStateOf(false) }
    var query by rememberSaveable { mutableStateOf("") }
    Scaffold(
        topBar = {
            if (connected && searching) {
                TopAppBar(
                    title = {
                        val focus = remember { FocusRequester() }
                        TextField(
                            value = query, onValueChange = { query = it },
                            placeholder = { Text("搜索应用或窗口标题") },
                            singleLine = true,
                            colors = TextFieldDefaults.colors(
                                focusedContainerColor = Color.Transparent, unfocusedContainerColor = Color.Transparent,
                                focusedIndicatorColor = Color.Transparent, unfocusedIndicatorColor = Color.Transparent,
                            ),
                            modifier = Modifier.fillMaxWidth().focusRequester(focus),
                        )
                        LaunchedEffect(Unit) { focus.requestFocus() }
                    },
                    navigationIcon = {
                        IconButton(onClick = { searching = false; query = "" }) { Icon(Icons.AutoMirrored.Outlined.ArrowBack, "关闭搜索") }
                    },
                    actions = {
                        if (query.isNotEmpty()) IconButton(onClick = { query = "" }) { Icon(Icons.Outlined.Close, "清除") }
                    },
                )
            } else {
                CenterAlignedTopAppBar(
                    title = { if (connected) ComputerCapsule(model, snap!!.host) else Text("窗口") },
                    navigationIcon = {
                        if (connected) IconButton(onClick = { searching = true }) { Icon(Icons.Outlined.Search, "搜索") }
                    },
                    actions = {
                        if (connected) {
                            if (snap!!.host.screenLocked) {
                                Icon(Icons.Outlined.Lock, "电脑已锁屏", tint = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(end = 4.dp))
                            }
                            if (snap.displays.isNotEmpty()) DesktopButton(model, snap.displays)
                        }
                    },
                )
            }
        },
    ) { inner ->
        Box(Modifier.padding(top = inner.calculateTopPadding()).fillMaxSize()) {
            if (connected) {
                WindowList(model, snap!!, if (searching) query.trim() else "")
                // Fresh stills while the page is in view (not under a remote window).
                LaunchedEffect(Unit) {
                    while (true) {
                        if (model.streaming == null) model.requestThumbnails()
                        delay(model.thumbnailIntervalMs)
                    }
                }
            } else {
                // No computer picked: the computers, one tap from their windows.
                ComputerList(model)
            }
            // A file from the share sheet on its way to the computer.
            model.files.upload?.let {
                com.anyremote.app.stream.UploadCapsule(it, Modifier.align(Alignment.TopCenter).padding(top = 8.dp, start = 16.dp, end = 16.dp))
            } ?: model.clipboard.notice?.let {
                com.anyremote.app.stream.ClipCapsule(it, Modifier.align(Alignment.TopCenter).padding(top = 8.dp, start = 16.dp, end = 16.dp))
            }
        }
    }
}

private enum class SortOrder(val label: String) { RECENT("按最近"), NAME("按应用名") }

/// What the AI in a window is doing, as the row's second line.
private fun AIStatus.doing(): String = when (this) {
    AIStatus.APPROVAL -> "等你确认操作"
    AIStatus.WAITING -> "等你回复"
    AIStatus.WORKING -> "正在工作…"
    AIStatus.IDLE -> "空闲"
}

private fun matches(app: AppEntry, w: WindowInfo?, q: String) =
    q.isEmpty() || app.name.contains(q, ignoreCase = true) || (w != null && w.title.contains(q, ignoreCase = true))

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun WindowList(model: AppModel, snapshot: StateSnapshot, query: String) {
    var sort by rememberSaveable { mutableStateOf(SortOrder.RECENT) }
    var refreshing by remember { mutableStateOf(false) }
    var sheetFor by remember { mutableStateOf<Pair<AppEntry, WindowInfo>?>(null) }
    var resizeFor by remember { mutableStateOf<WindowInfo?>(null) }
    val scope = rememberCoroutineScope()

    // Apps with windows, minus terminals (they live in their own tab, and come back here only when
    // their agent needs you). The host lists the most recent first; the focused one leads.
    val withWindows = snapshot.apps.filter { it.windows.isNotEmpty() && it.category != "terminal" }
    val needWindows = withWindows.flatMap { a -> a.windows.filter { model.status(it)?.needsYou == true }.map { a to it } }
        .filter { (a, w) -> matches(a, w, query) }
    val needTerms = snapshot.sessions.filter { it.running && model.status(it)?.needsYou == true }
        .filter { query.isEmpty() || it.title.contains(query, ignoreCase = true) || "终端".contains(query) }
    // The ones waiting on you are listed once, up there, not again below.
    val waiting = needWindows.map { it.second.windowId }.toSet()
    val shown = withWindows.mapNotNull { a ->
        val ws = (if (matches(a, null, query)) a.windows else a.windows.filter { it.title.contains(query, ignoreCase = true) })
            .filter { it.windowId !in waiting }
        if (ws.isEmpty()) null else a.copy(windows = ws)
    }.let { list ->
        when (sort) {
            SortOrder.RECENT -> list.sortedByDescending { a -> a.windows.any { it.focused } }
            SortOrder.NAME -> list.sortedBy { it.name.lowercase() }
        }
    }
    // AI apps on the computer that aren't open.
    val idle = snapshot.apps.filter { it.isAICoding && it.windows.isEmpty() && (it.installedGui || it.installedCli) }
    val nothing = withWindows.isEmpty() && snapshot.sessions.none { it.running && it.aiStatus != null }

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
        // When 等你处理 appears above, stay at the top so it's seen (a list otherwise keeps its first
        // row in place and pushes new rows above it out of view).
        val listState = rememberLazyListState()
        val needCount = needWindows.size + needTerms.size
        LaunchedEffect(needCount) {
            if (needCount > 0 && listState.firstVisibleItemIndex <= 3) listState.scrollToItem(0)
        }
        LazyColumn(state = listState, contentPadding = PaddingValues(bottom = 24.dp), modifier = Modifier.fillMaxSize()) {
            // Locked: what's happening and the way to unlock, above the windows.
            if (snapshot.host.screenLocked || model.unlock.opening) item(key = "lock") {
                LockBanner(model, Modifier.animateItem(fadeOutSpec = tween(LockMotion.FADE)).padding(horizontal = 16.dp, vertical = 8.dp))
            }
            if (permissionsMissing(snapshot.host)) item(key = "permissions") { PermissionBanner(snapshot.host, Modifier.padding(horizontal = 16.dp, vertical = 8.dp)) }

            if (nothing) {
                item(key = "empty") { EmptyWindows(model, snapshot) }
                if (idle.isNotEmpty()) {
                    item(key = "h:idle") { SectionHeader("AI 编程 · 未打开") }
                    items(idle, key = { "idle:${it.id}" }) { app -> IdleAppRow(model, app) }
                }
                return@LazyColumn
            }

            if (needWindows.isNotEmpty() || needTerms.isNotEmpty()) {
                item(key = "h:need") { SectionHeader("等你处理") }
                items(needWindows, key = { "n:w${it.second.windowId}" }) { (a, w) ->
                    AppRow(model, a, w, subtitle = model.status(w)?.doing() ?: w.title, status = model.status(w),
                        onClick = { model.open(w) }, onLongClick = { sheetFor = a to w })
                }
                items(needTerms, key = { "n:t${it.sessionId}" }) { t -> TerminalRow(model, t) }
            }

            item(key = "h:windows") {
                SectionHeader("窗口") {
                    var menu by remember { mutableStateOf(false) }
                    Box {
                        TextButton(onClick = { menu = true }) {
                            Text(sort.label, style = MaterialTheme.typography.labelLarge)
                            Icon(Icons.Outlined.ArrowDropDown, null, modifier = Modifier.size(18.dp))
                        }
                        DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                            SortOrder.entries.forEach { o ->
                                DropdownMenuItem(
                                    text = { Text(o.label) },
                                    trailingIcon = { if (o == sort) Icon(Icons.Outlined.Check, null) },
                                    onClick = { menu = false; sort = o },
                                )
                            }
                        }
                    }
                }
            }
            if (shown.isEmpty()) {
                item(key = "nomatch") {
                    Text(
                        if (query.isNotEmpty()) "没有找到「$query」" else "没有其他窗口",
                        style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.padding(horizontal = 20.dp, vertical = 16.dp),
                    )
                }
            }
            shown.forEach { app ->
                val first = app.windows.first()
                item(key = "a:${app.id}") {
                    val st = model.status(first)
                    AppRow(model, app, first,
                        subtitle = st?.takeIf { it != AIStatus.IDLE }?.doing() ?: first.title.takeIf { it != app.name }.orEmpty(),
                        status = st, onClick = { model.open(first) }, onLongClick = { sheetFor = app to first })
                }
                if (app.windows.size > 1) {
                    items(app.windows.drop(1), key = { "s:${it.windowId}" }) { w ->
                        SubRow(w, onClick = { model.open(w) }, onLongClick = { sheetFor = app to w })
                    }
                }
            }
            if (idle.isNotEmpty() && query.isEmpty()) {
                item(key = "h:idle") { SectionHeader("AI 编程 · 未打开") }
                items(idle, key = { "idle:${it.id}" }) { app -> IdleAppRow(model, app) }
            }
        }
    }

    sheetFor?.let { (app, w) -> WindowSheet(model, app, w, onDismiss = { sheetFor = null }, onResize = { sheetFor = null; resizeFor = w }) }
    resizeFor?.let { w -> ResizeDialog(model, w) { resizeFor = null } }
}

@Composable
private fun SectionHeader(title: String, trailing: @Composable () -> Unit = {}) {
    Row(
        verticalAlignment = Alignment.CenterVertically,
        modifier = Modifier.fillMaxWidth().padding(start = 20.dp, end = 8.dp, top = 10.dp).height(36.dp),
    ) {
        Text(title, style = MaterialTheme.typography.titleSmall, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.weight(1f))
        trailing()
    }
}

/// One app: icon, name, the latest window's title (or what its AI is doing) and a small still.
@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun AppRow(
    model: AppModel, app: AppEntry, w: WindowInfo, subtitle: String, status: AIStatus?,
    onClick: () -> Unit, onLongClick: () -> Unit,
) {
    Row(
        verticalAlignment = Alignment.CenterVertically,
        modifier = Modifier
            .fillMaxWidth()
            .combinedClickable(onClick = onClick, onLongClick = onLongClick)
            .padding(horizontal = 16.dp, vertical = 8.dp)
            .alpha(if (w.minimized) 0.55f else 1f),
    ) {
        AppIcon(model, app.id, app.name, 40.dp)
        Spacer(Modifier.width(12.dp))
        Column(Modifier.weight(1f)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(app.name, style = MaterialTheme.typography.bodyLarge, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false))
                if (status != null && status != AIStatus.IDLE) {
                    Spacer(Modifier.width(6.dp))
                    StatusBadge(status)
                }
            }
            val sub = if (w.minimized) listOf(subtitle, "已最小化").filter { it.isNotEmpty() }.joinToString(" · ") else subtitle
            if (sub.isNotEmpty()) {
                Text(sub, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
        }
        Spacer(Modifier.width(10.dp))
        DisposableEffect(w.windowId) {
            model.thumbnailRow(w.windowId, app.id, true)
            onDispose { model.thumbnailRow(w.windowId, app.id, false) }
        }
        if (app.id in model.stillApps) SmallStill(model.thumbnails[w.windowId], w.minimized)
    }
}

/// Another window of the same app: its title and a chevron.
@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun SubRow(w: WindowInfo, onClick: () -> Unit, onLongClick: () -> Unit) {
    Row(
        verticalAlignment = Alignment.CenterVertically,
        modifier = Modifier
            .fillMaxWidth()
            .combinedClickable(onClick = onClick, onLongClick = onLongClick)
            .padding(start = 68.dp, end = 16.dp, top = 6.dp, bottom = 6.dp)
            .alpha(if (w.minimized) 0.55f else 1f),
    ) {
        Text(
            w.title.ifEmpty { "无标题窗口" } + if (w.minimized) " · 已最小化" else "",
            style = MaterialTheme.typography.bodyMedium, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f),
        )
        Icon(Icons.AutoMirrored.Outlined.KeyboardArrowRight, null, tint = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.size(20.dp))
    }
}

@Composable
private fun SmallStill(image: Bitmap?, dimmed: Boolean) {
    Box(
        contentAlignment = Alignment.Center,
        modifier = Modifier.size(74.dp, 46.dp).clip(RoundedCornerShape(8.dp)).background(MaterialTheme.colorScheme.surfaceContainer),
    ) {
        if (image != null) {
            Image(image.asImageBitmap(), null, contentScale = ContentScale.Crop, alignment = Alignment.TopCenter,
                modifier = Modifier.fillMaxSize().alpha(if (dimmed) 0.45f else 1f))
        } else {
            Icon(Icons.Outlined.WebAsset, null, tint = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.size(20.dp))
        }
    }
}

/// An AI agent running in a terminal on the computer that needs you.
@Composable
private fun TerminalRow(model: AppModel, session: TermSession) {
    val st = model.status(session)
    Row(
        verticalAlignment = Alignment.CenterVertically,
        modifier = Modifier.fillMaxWidth().clickable { model.tab = AppModel.Tab.TERMINALS }.padding(horizontal = 16.dp, vertical = 8.dp),
    ) {
        Box(
            contentAlignment = Alignment.Center,
            modifier = Modifier.size(40.dp).background(MaterialTheme.colorScheme.surfaceContainerHighest, RoundedCornerShape(9.dp)),
        ) { Icon(Icons.Outlined.Terminal, null, tint = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.size(22.dp)) }
        Spacer(Modifier.width(12.dp))
        Column(Modifier.weight(1f)) {
            Row(verticalAlignment = Alignment.CenterVertically) {
                Text(session.title.ifEmpty { "终端" }, style = MaterialTheme.typography.bodyLarge, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false))
                if (st != null) { Spacer(Modifier.width(6.dp)); StatusBadge(st) }
            }
            Text("终端 · " + (st?.doing() ?: session.cwd.ifEmpty { session.command }), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
        Icon(Icons.AutoMirrored.Outlined.KeyboardArrowRight, null, tint = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

/// An AI app installed on the computer but not open: tap to open it there.
@Composable
private fun IdleAppRow(model: AppModel, app: AppEntry) {
    Row(
        verticalAlignment = Alignment.CenterVertically,
        modifier = Modifier.fillMaxWidth().clickable { model.launchApp(app) }.padding(horizontal = 16.dp, vertical = 8.dp),
    ) {
        AppIcon(model, app.id, app.name, 40.dp)
        Spacer(Modifier.width(12.dp))
        Column(Modifier.weight(1f)) {
            Text(app.name, style = MaterialTheme.typography.bodyLarge, fontWeight = FontWeight.Medium)
            Text("未打开", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        TextButton(onClick = { model.launchApp(app) }) { Text("打开") }
    }
}

/// Long-press: what a window can do besides opening.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun WindowSheet(model: AppModel, app: AppEntry, w: WindowInfo, onDismiss: () -> Unit, onResize: () -> Unit) {
    val clipboard = LocalClipboardManager.current
    ModalBottomSheet(onDismissRequest = onDismiss) {
        Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(horizontal = 20.dp, vertical = 4.dp)) {
            AppIcon(model, app.id, app.name, 32.dp)
            Spacer(Modifier.width(10.dp))
            Column {
                Text(app.name, style = MaterialTheme.typography.titleMedium)
                if (w.title.isNotEmpty() && w.title != app.name) {
                    Text(w.title, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
            }
        }
        Spacer(Modifier.height(8.dp))
        SheetItem(Icons.Outlined.OpenInFull, "打开") { onDismiss(); model.open(w) }
        SheetItem(Icons.Outlined.FlipToFront, "在电脑上置于最前") { onDismiss(); model.focus(w) }
        SheetItem(Icons.Outlined.AspectRatio, "调整窗口尺寸", onResize)
        if (w.resized) SheetItem(Icons.Outlined.Restore, "恢复原来的尺寸") { onDismiss(); model.restore(w) }
        if (app.category != "terminal") {
            val on = app.id in model.stillApps
            SheetItem(Icons.Outlined.Image, if (on) "不显示缩略图" else "显示缩略图") { onDismiss(); model.setStills(!on, app.id) }
        }
        val link = model.appLinks.linkFor(StreamTarget(w.windowId, w.title, app.id, w.bounds))
        if (link != null) {
            SheetItem(Icons.Outlined.AddToHomeScreen, "放到主屏幕") {
                onDismiss()
                if (!model.appLinks.pin(link)) model.alert = "这个桌面不支持添加快捷方式；长按 AnyRemote 的图标，最近用过的应用在那里"
            }
        }
        SheetItem(Icons.Outlined.ContentCopy, "拷贝窗口标题") { onDismiss(); clipboard.setText(AnnotatedString(w.title)) }
        Spacer(Modifier.height(16.dp))
    }
}

@Composable
private fun SheetItem(icon: ImageVector, label: String, onClick: () -> Unit) {
    Row(
        verticalAlignment = Alignment.CenterVertically,
        modifier = Modifier.fillMaxWidth().clickable(onClick = onClick).padding(horizontal = 24.dp, vertical = 14.dp),
    ) {
        Icon(icon, null, tint = MaterialTheme.colorScheme.onSurfaceVariant)
        Spacer(Modifier.width(16.dp))
        Text(label, style = MaterialTheme.typography.bodyLarge)
    }
}

/// A few sizes for the window on the computer, plus going back to the one it had.
@Composable
private fun ResizeDialog(model: AppModel, w: WindowInfo, onDismiss: () -> Unit) {
    val sizes = listOf("竖屏（500 × 900）" to (500.0 to 900.0), "1024 × 768" to (1024.0 to 768.0), "1280 × 800" to (1280.0 to 800.0), "1440 × 900" to (1440.0 to 900.0))
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("调整窗口尺寸") },
        text = {
            Column {
                sizes.forEach { (label, s) ->
                    Text(label, style = MaterialTheme.typography.bodyLarge, modifier = Modifier.fillMaxWidth().clickable {
                        onDismiss(); model.resize(w.windowId, s.first, s.second)
                    }.padding(vertical = 12.dp))
                }
                if (w.resized) {
                    Text("恢复原来的尺寸", style = MaterialTheme.typography.bodyLarge, color = MaterialTheme.colorScheme.primary,
                        modifier = Modifier.fillMaxWidth().clickable { onDismiss(); model.restore(w) }.padding(vertical = 12.dp))
                }
            }
        },
        confirmButton = { TextButton(onClick = onDismiss) { Text("取消") } },
    )
}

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
        if (!host.accessibilityGranted) PermissionLine("辅助功能", "点击、打字、「跟随手机」都用不了")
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

@Composable
private fun EmptyWindows(model: AppModel, snapshot: StateSnapshot) {
    Column(
        horizontalAlignment = Alignment.CenterHorizontally,
        modifier = Modifier.fillMaxWidth().padding(top = 80.dp, bottom = 24.dp, start = 32.dp, end = 32.dp),
    ) {
        Icon(Icons.Outlined.WebAsset, null, tint = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.size(44.dp))
        Spacer(Modifier.height(12.dp))
        Text("电脑上没有打开的窗口", style = MaterialTheme.typography.titleMedium)
        Spacer(Modifier.height(20.dp))
        val d = snapshot.displays.firstOrNull { it.main } ?: snapshot.displays.firstOrNull()
        if (d != null) Button(onClick = { model.open(d) }) { Text("看整个桌面") }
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
                val failed = !model.quietFailure && c.phase == ConnectionState.PHASE_FAILED && c.errorMessage.isNotEmpty()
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
