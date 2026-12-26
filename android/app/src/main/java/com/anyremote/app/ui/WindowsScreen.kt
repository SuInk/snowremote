package com.anyremote.app.ui

import com.anyremote.app.core.ComputerPlace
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
import androidx.compose.foundation.lazy.itemsIndexed
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.filled.Add
import androidx.compose.material3.Checkbox
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.style.TextAlign
import com.anyremote.app.core.Computer
import com.anyremote.app.core.ManualOrder
import com.anyremote.app.core.RemoteAppLink
import com.anyremote.app.core.SeenApp
import com.anyremote.app.core.byName
import com.anyremote.app.core.lists
import com.anyremote.app.core.tools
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

/// 窗口: each computer's apps, one row each: the connected one's live, the others' as last seen, a tap
/// from opening. AI work that needs you sits on top.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun WindowsScreen(model: AppModel) {
    val snap = model.snapshot?.takeIf { model.connection.connected }
    val bar = rememberPageBar()
    var picking by remember { mutableStateOf<Computer?>(null) }
    val others = otherComputers(model, snap?.host?.hostId)
    // No computer to list windows of: the computers, one tap from their windows.
    val none = snap == null && others.isEmpty()
    Scaffold(
        topBar = {
            TabTopBar("窗口", bar, "搜索应用或窗口", sorts = !none) {
                IconButton(onClick = { picking = snap?.let { computerOf(model, it.host) } }, enabled = snap != null) { Icon(Icons.Filled.Add, "选要显示的应用") }
            }
        },
    ) { inner ->
        Box(Modifier.padding(top = inner.calculateTopPadding()).fillMaxSize()) {
            if (none) ComputerList(model, query = bar.q)
            else if (bar.sorting) SortPage(model, model.lists.windowSort, { model.lists.windowSort = it }, sortGroups(model, snap, others))
            else WindowList(model, snap, others, bar.q) { picking = it }
            // Fresh stills while the page is in view (not under a remote window).
            if (snap != null) LaunchedEffect(Unit) {
                while (true) {
                    if (model.streaming == null) model.requestThumbnails()
                    delay(model.thumbnailIntervalMs)
                }
            }
            // A file from the share sheet on its way to the computer.
            model.files.upload?.let {
                com.anyremote.app.stream.UploadCapsule(it, Modifier.align(Alignment.TopCenter).padding(top = 8.dp, start = 16.dp, end = 16.dp))
            } ?: model.clipboard.notice?.let {
                com.anyremote.app.stream.ClipCapsule(it, Modifier.align(Alignment.TopCenter).padding(top = 8.dp, start = 16.dp, end = 16.dp))
            }
        }
    }
    picking?.let { PickAppsSheet(model, it) { picking = null } }
}

/// The computers with a section of their own, besides the connected one.
private fun otherComputers(model: AppModel, except: String?): List<Computer> = model.computers.first.filter {
    it.id != except && (it.reach != Computer.Reach.OFFLINE || model.tools.canWake(it))
}

/// The connected computer's apps with windows, less terminals (they live in their own tab), the latest first.
private fun openApps(snapshot: StateSnapshot): List<AppEntry> = snapshot.apps
    .filter { it.windows.isNotEmpty() && it.category != "terminal" }
    .sortedByDescending { a -> a.windows.any { it.focused } }

private fun nameOf(model: AppModel, h: HostInfo): String =
    model.computers.first.firstOrNull { it.id == h.hostId }?.name ?: h.hostname.ifEmpty { "这台电脑" }

/// What 排序 lists: each computer's apps, as the page has them.
private fun sortGroups(model: AppModel, snap: StateSnapshot?, others: List<Computer>): List<SortGroup> = buildList {
    val lists = model.lists
    if (snap != null) {
        val list = ManualOrder.windows(snap.host.hostId)
        val apps = lists.sorted(lists.onPage(snap.host.hostId, openApps(snap)) { it.id }, lists.windowSort, list, true, { it.id }, { it.name })
        if (apps.isNotEmpty()) add(SortGroup(list, { ComputerHeader(nameOf(model, snap.host), "已连接", true) },
            apps.map { a -> SortItem(a.id, a.name) { AppIcon(model, a.id, a.name, 34.dp) } }))
    }
    for (c in others) {
        val list = ManualOrder.windows(c.id)
        val apps = lists.sorted(lists.seenOn(c, ""), lists.windowSort, list, true, { it.id }, { it.name })
        if (apps.isNotEmpty()) add(SortGroup(list, { ComputerHeader(c.name, c.stateText, c.found) },
            apps.map { a -> SortItem(a.id, a.name) { AppIcon(model, a.id, a.name, 34.dp) } }))
    }
}

/// 窗口 › +: the apps with a window open on the computer, or that had one when it was last connected; a
/// tick on the ones on the page.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun PickAppsSheet(model: AppModel, c: Computer, close: () -> Unit) {
    val live = model.snapshot?.takeIf { model.connection.connected && it.host.hostId == c.id }
    val quiet = MaterialTheme.colorScheme.onSurfaceVariant
    val apps = (live?.let { SeenApp.from(it.apps) } ?: model.lists.seen[c.id].orEmpty()).sortedWith(compareBy(byName) { it.name })
    ModalBottomSheet(onDismissRequest = close) {
        Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).navigationBarsPadding().padding(bottom = 12.dp)) {
            Text("选要显示的应用", style = MaterialTheme.typography.titleMedium, modifier = Modifier.padding(horizontal = 24.dp, vertical = 8.dp))
            apps.forEach { app ->
                val on = app.id in model.lists.pickedOn(c.id)
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    modifier = Modifier.fillMaxWidth().toggleable(on, role = Role.Checkbox) { model.lists.togglePicked(c.id, app.id) }.padding(horizontal = 24.dp, vertical = 8.dp),
                ) {
                    AppIcon(model, app.id, app.name, 34.dp)
                    Spacer(Modifier.width(12.dp))
                    Text(app.name, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
                    Checkbox(on, null)
                }
            }
            Text(
                when {
                    live != null -> "选了应用后，窗口页只显示它们；一个都不选，就显示所有打开的窗口。"
                    apps.isEmpty() -> "还没有这台电脑的记录。连接后，这里会列出它开着的应用。"
                    else -> "这些是上次连接时开着的应用。要选别的，先连接这台电脑。"
                },
                style = MaterialTheme.typography.bodySmall, color = quiet, modifier = Modifier.padding(horizontal = 24.dp, vertical = 8.dp),
            )
            if (live == null) TextButton(onClick = { close(); model.open(ComputerPlace.WINDOWS, c) }, modifier = Modifier.padding(horizontal = 12.dp)) { Text("连接这台电脑") }
        }
    }
}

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
private fun WindowList(model: AppModel, snapshot: StateSnapshot?, others: List<Computer>, query: String, add: (Computer) -> Unit) {
    var refreshing by remember { mutableStateOf(false) }
    var sheetFor by remember { mutableStateOf<Pair<AppEntry, WindowInfo>?>(null) }
    var resizeFor by remember { mutableStateOf<WindowInfo?>(null) }
    val scope = rememberCoroutineScope()
    val lists = model.lists
    val host = snapshot?.host

    val withWindows = snapshot?.let { openApps(it) }.orEmpty()
    val needWindows = withWindows.flatMap { a -> a.windows.filter { model.status(it)?.needsYou == true }.map { a to it } }
        .filter { (a, w) -> matches(a, w, query) }
    val needTerms = snapshot?.sessions.orEmpty().filter { it.running && model.status(it)?.needsYou == true }
        .filter { query.isEmpty() || it.title.contains(query, ignoreCase = true) || "终端".contains(query) }
    // The ones waiting on you are listed once, up there, not again below.
    val waiting = needWindows.map { it.second.windowId }.toSet()
    // The apps picked for the page; a search looks through all.
    val onPage = if (query.isEmpty() && host != null) lists.onPage(host.hostId, withWindows) { it.id } else withWindows
    val shown = onPage.mapNotNull { a ->
        val ws = (if (matches(a, null, query)) a.windows else a.windows.filter { it.title.contains(query, ignoreCase = true) })
            .filter { it.windowId !in waiting }
        if (ws.isEmpty()) null else a.copy(windows = ws)
    }.let { lists.sorted(it, lists.windowSort, ManualOrder.windows(host?.hostId.orEmpty()), true, { a -> a.id }, { a -> a.name }) }
    val rows = shown.flatMap { a -> a.windows.mapIndexed { i, w -> Triple(a, w, i == 0) } }
    // AI apps on the computer that aren't open.
    val idle = if (query.isNotEmpty()) emptyList() else snapshot?.apps.orEmpty().filter { it.isAICoding && it.windows.isEmpty() && (it.installedGui || it.installedCli) }
    val nothing = snapshot != null && query.isEmpty() && withWindows.isEmpty() && snapshot.sessions.none { it.running && it.aiStatus != null }
    val elsewhere = others.map { c -> c to lists.sorted(lists.seenOn(c, query), lists.windowSort, ManualOrder.windows(c.id), true, { it.id }, { it.name }) }
        .filter { query.isEmpty() || it.second.isNotEmpty() }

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
            if (query.isNotEmpty() && rows.isEmpty() && needWindows.isEmpty() && needTerms.isEmpty() && elsewhere.isEmpty()) item(key = "nomatch") {
                Text(
                    "没有找到「$query」", color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center,
                    modifier = Modifier.fillMaxWidth().padding(horizontal = 32.dp, vertical = 48.dp),
                )
            }
            if (snapshot != null) {
                // Locked: what's happening and the way to unlock, above the windows.
                if (snapshot.host.screenLocked || model.unlock.opening) item(key = "lock") {
                    LockBanner(model, Modifier.animateItem(fadeOutSpec = tween(LockMotion.FADE)).padding(horizontal = 16.dp, vertical = 8.dp))
                }
                if (permissionsMissing(snapshot.host)) item(key = "permissions") { PermissionBanner(snapshot.host, Modifier.padding(horizontal = 16.dp, vertical = 8.dp)) }

                val need = needWindows.size + needTerms.size
                if (need > 0) {
                    item(key = "h:need") { SectionHeader("等你处理") }
                    itemsIndexed(needWindows, key = { _, it -> "n:w${it.second.windowId}" }) { i, (a, w) ->
                        CardPart(i == 0, i == need - 1) {
                            AppRow(model, a, w, subtitle = model.status(w)?.doing() ?: w.title, status = model.status(w), query = query,
                                onClick = { model.open(w) }, onLongClick = { sheetFor = a to w })
                        }
                    }
                    itemsIndexed(needTerms, key = { _, it -> "n:t${it.sessionId}" }) { i, t ->
                        CardPart(needWindows.isEmpty() && i == 0, i == needTerms.size - 1) { TerminalRow(model, t) }
                    }
                }

                val list = ManualOrder.windows(snapshot.host.hostId)
                val open = query.isNotEmpty() || lists.isOpen(list) // a search looks in the folded ones too
                if (query.isEmpty() || rows.isNotEmpty()) item(key = "h:windows") {
                    ComputerHeader(nameOf(model, snapshot.host), "已连接", true, open.takeIf { query.isEmpty() }, { lists.setOpen(list, it) }) { if (query.isEmpty()) computerOf(model, snapshot.host).let { c -> HeaderActions(model, c, AppModel.Tab.WINDOWS, "给 ${c.name} 添加窗口") { add(c) } } }
                }
                if (open) {
                    if (nothing) item(key = "empty") { EmptyWindows(model, snapshot) }
                    else if (rows.isEmpty() && query.isEmpty()) item(key = "none") {
                        Text("没有其他窗口", style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(horizontal = 32.dp, vertical = 8.dp))
                    }
                    itemsIndexed(rows, key = { _, r -> "w:${r.second.windowId}" }) { i, (app, w, first) ->
                        CardPart(i == 0, i == rows.size - 1) {
                            if (first) {
                                val st = model.status(w)
                                // Added to the page: a swipe takes it off, its windows stay open.
                                SwipeRow(app.id, "移除", enabled = app.id in lists.pickedOn(snapshot.host.hostId), action = { lists.togglePicked(snapshot.host.hostId, app.id) }) {
                                    AppRow(model, app, w,
                                        subtitle = st?.takeIf { it != AIStatus.IDLE }?.doing() ?: w.title.takeIf { it != app.name }.orEmpty(),
                                        status = st, query = query, onClick = { model.open(w) }, onLongClick = { sheetFor = app to w })
                                }
                            } else SubRow(w, query, onClick = { model.open(w) }, onLongClick = { sheetFor = app to w })
                        }
                    }
                    if (idle.isNotEmpty()) {
                        item(key = "h:idle") { SectionHeader("AI 编程 · 未打开") }
                        itemsIndexed(idle, key = { _, it -> "idle:${it.id}" }) { i, app -> CardPart(i == 0, i == idle.size - 1) { IdleAppRow(model, app) } }
                    }
                }
            }
            elsewhere.forEach { (c, apps) ->
                val list = ManualOrder.windows(c.id)
                val open = query.isNotEmpty() || lists.isOpen(list)
                item(key = "h:${c.id}") { ComputerHeader(c.name, headerState(model, c), c.found, open.takeIf { query.isEmpty() }, { lists.setOpen(list, it) }) { if (query.isEmpty()) HeaderActions(model, c, AppModel.Tab.WINDOWS, "给 ${c.name} 添加窗口") { add(c) } } }
                if (open && apps.isEmpty()) item(key = "none:${c.id}") { CardPart(true, true) { NoneAddedRow { add(c) } } }
                if (open) itemsIndexed(apps, key = { _, it -> "o:${c.id}/${it.id}" }) { i, app ->
                    CardPart(i == 0, i == apps.size - 1) {
                        val added = app.id in lists.pickedOn(c.id)
                        val remove = { lists.togglePicked(c.id, app.id) }
                        SwipeRow(app.id, "移除", enabled = added, action = remove) { SeenAppRow(model, c, app, query, remove.takeIf { added }) }
                    }
                }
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
        modifier = Modifier.fillMaxWidth().padding(start = 32.dp, end = 16.dp, top = 10.dp).height(36.dp),
    ) {
        Text(title, style = MaterialTheme.typography.titleSmall, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.weight(1f))
        trailing()
    }
}

/// One app: icon, name, the latest window's title (or what its AI is doing) and a small still.
@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun AppRow(
    model: AppModel, app: AppEntry, w: WindowInfo, subtitle: String, status: AIStatus?, query: String,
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
                Text(found(query, app.name), style = MaterialTheme.typography.bodyLarge, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false))
                if (status != null && status != AIStatus.IDLE) {
                    Spacer(Modifier.width(6.dp))
                    StatusBadge(status)
                }
            }
            val sub = if (w.minimized) listOf(subtitle, "已最小化").filter { it.isNotEmpty() }.joinToString(" · ") else subtitle
            if (sub.isNotEmpty()) {
                Text(found(query, sub), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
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

/// Under a computer none of whose apps were added: says so, and a tap does what its + does.
@Composable
private fun NoneAddedRow(add: () -> Unit) = Text(
    "还没有添加窗口，点＋添加", style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
    modifier = Modifier.fillMaxWidth().clickable(onClickLabel = "添加窗口", role = Role.Button, onClick = add).padding(horizontal = 16.dp, vertical = 14.dp),
)

/// An app added on a computer that isn't connected, or found by a search: a tap connects and opens it.
@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun SeenAppRow(model: AppModel, c: Computer, app: SeenApp, query: String, remove: (() -> Unit)?) {
    var menu by remember { mutableStateOf(false) }
    DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
        DropdownMenuItem(text = { Text("从窗口页移除", color = MaterialTheme.colorScheme.error) }, onClick = { menu = false; remove?.invoke() })
    }
    val quiet = MaterialTheme.colorScheme.onSurfaceVariant
    Row(
        verticalAlignment = Alignment.CenterVertically,
        modifier = Modifier.fillMaxWidth()
            .combinedClickable(enabled = c.reach != Computer.Reach.OFFLINE, onClickLabel = "在 ${c.name} 上打开", onLongClick = { menu = remove != null }) { model.appLinks.open(RemoteAppLink(c.id, c.name, app.id, app.name)) }
            .padding(horizontal = 16.dp, vertical = 8.dp).alpha(if (c.reach == Computer.Reach.OFFLINE) 0.55f else 1f),
    ) {
        AppIcon(model, app.id, app.name, 40.dp)
        Spacer(Modifier.width(12.dp))
        Column(Modifier.weight(1f)) {
            Text(found(query, app.name), style = MaterialTheme.typography.bodyLarge, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Text(
                found(query, app.lastOpen),
                style = MaterialTheme.typography.bodySmall, color = quiet, maxLines = 1, overflow = TextOverflow.Ellipsis,
            )
        }
    }
}

/// Another window of the same app: its title.
@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun SubRow(w: WindowInfo, query: String, onClick: () -> Unit, onLongClick: () -> Unit) {
    Row(
        verticalAlignment = Alignment.CenterVertically,
        modifier = Modifier
            .fillMaxWidth()
            .combinedClickable(onClick = onClick, onLongClick = onLongClick)
            .padding(start = 68.dp, end = 16.dp, top = 6.dp, bottom = 6.dp)
            .alpha(if (w.minimized) 0.55f else 1f),
    ) {
        Text(
            found(query, w.title.ifEmpty { "无标题窗口" } + if (w.minimized) " · 已最小化" else ""),
            style = MaterialTheme.typography.bodyMedium, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f),
        )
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
            Text(name.take(1), color = MaterialTheme.colorScheme.onSurface, style = if (size > 24.dp) MaterialTheme.typography.titleMedium else MaterialTheme.typography.labelSmall)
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
                val why = c.note.ifEmpty { model.retryReason }
                if (why.isNotEmpty()) {
                    Spacer(Modifier.height(6.dp))
                    Text(why, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = androidx.compose.ui.text.style.TextAlign.Center)
                }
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
