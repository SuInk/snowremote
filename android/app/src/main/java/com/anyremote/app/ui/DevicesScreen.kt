package com.anyremote.app.ui

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.detectDragGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.automirrored.outlined.VolumeUp
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.Checklist
import androidx.compose.material.icons.filled.DragHandle
import androidx.compose.material.icons.filled.KeyboardArrowDown
import androidx.compose.material.icons.outlined.Notifications
import androidx.compose.material.icons.outlined.AddBox
import androidx.compose.material.icons.outlined.ChatBubbleOutline
import androidx.compose.material.icons.outlined.ContentCopy
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.DesktopWindows
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.outlined.HighQuality
import androidx.compose.material.icons.outlined.Devices
import androidx.compose.material.icons.outlined.Lan
import androidx.compose.material.icons.outlined.Laptop
import androidx.compose.material.icons.outlined.LinkOff
import androidx.compose.material.icons.outlined.Lock
import androidx.compose.material.icons.outlined.MoreHoriz
import androidx.compose.material.icons.outlined.PowerSettingsNew
import androidx.compose.material.icons.outlined.Refresh
import androidx.compose.material.icons.outlined.ScreenRotation
import androidx.compose.material.icons.outlined.StayCurrentPortrait
import androidx.compose.material.icons.outlined.SwapHoriz
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material.icons.outlined.VisibilityOff
import androidx.compose.material.icons.outlined.WifiTethering
import androidx.compose.material.icons.outlined.Window
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.CenterAlignedTopAppBar
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Scaffold
import androidx.compose.material3.Surface
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Rect
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import com.anyremote.app.core.AppModel
import com.anyremote.app.core.Computer
import com.anyremote.app.core.ComputerMenuItem
import com.anyremote.app.core.ComputerPlace
import com.anyremote.app.core.ComputerPrefs
import com.anyremote.app.core.ConnectFailure
import com.anyremote.app.core.ConnectWay
import com.anyremote.app.core.DeletePlan
import com.anyremote.app.core.ManualOrder
import com.anyremote.app.core.lists
import com.anyremote.app.core.SshHost
import com.anyremote.app.core.ListSort
import com.anyremote.app.core.PowerAction
import com.anyremote.app.core.cardsPlaced
import com.anyremote.app.core.chat
import com.anyremote.app.core.tools
import com.anyremote.app.stream.ControlMode
import com.anyremote.app.stream.JoystickAction
import com.anyremote.app.stream.JoystickSpeed
import com.anyremote.app.stream.LeftStickKeys
import com.anyremote.app.stream.PortraitMode
import com.anyremote.app.stream.ScreenSize
import com.anyremote.app.stream.SizeDialog
import com.anyremote.app.stream.QualityMenu
import com.anyremote.app.stream.StreamQuality
import com.anyremote.app.stream.sound
import com.anyremote.app.stream.streamEvents
import com.anyremote.app.core.say

enum class DeviceGroupBy(val raw: String, val title: String) {
    CUSTOM("custom", say("我的分组", "My groups")),
    PROTO("proto", say("按连接方式", "By protocol")),
    NETWORK("network", say("按网络", "Network"));

    companion object {
        fun of(raw: String?) = entries.firstOrNull { it.raw == raw } ?: CUSTOM
    }
}

private fun serverNetworkBucket(addr: String): String {
    val host = addr.substringBefore(":").trim().lowercase()
    return when {
        host.startsWith("100.") || host.endsWith(".ts.net") -> "Tailscale"
        host.startsWith("192.168.") || host.startsWith("10.") || host.startsWith("172.") ||
            host.endsWith(".local") || host == "localhost" || host == "127.0.0.1" -> "局域网"
        else -> "远程"
    }
}

private fun readIgnoredAuto(prefs: android.content.SharedPreferences): Map<String, String> {
    val raw = prefs.getString("ignoredAutoDiscovered", null) ?: return emptyMap()
    return runCatching {
        val obj = org.json.JSONObject(raw)
        buildMap {
            for (k in obj.keys()) put(k, obj.optString(k, "电脑"))
        }
    }.getOrDefault(emptyMap())
}

private fun saveIgnoredAuto(prefs: android.content.SharedPreferences, map: Map<String, String>) {
    val obj = org.json.JSONObject()
    map.forEach { (k, v) -> obj.put(k, v) }
    prefs.edit().putString("ignoredAutoDiscovered", obj.toString()).apply()
}

private fun serverIgnoreKey(s: com.anyremote.app.core.FoundService): String = "srv:${s.way}:${s.name}"

/// Every computer: the one connected, the account's, and the rest remembered, plus added SSH/RDP/VNC
/// servers — grouped by custom groups, connection protocol, or network, matching iOS ComputersView.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun DevicesScreen(model: AppModel, arranging: Boolean, title: String = say("电脑", "Computers"), arrange: (Boolean) -> Unit) {
    val ctx = LocalContext.current
    val prefs = remember(ctx) { ctx.getSharedPreferences("anyremote_ui", android.content.Context.MODE_PRIVATE) }
    var groupBy by remember { mutableStateOf(DeviceGroupBy.of(prefs.getString("computersGroupBy", null))) }
    var ignoredMap by remember { mutableStateOf(readIgnoredAuto(prefs)) }
    fun updateIgnored(next: Map<String, String>) {
        ignoredMap = next
        saveIgnoredAuto(prefs, next)
    }
    fun setGroupBy(mode: DeviceGroupBy) {
        groupBy = mode
        prefs.edit().putString("computersGroupBy", mode.raw).apply()
    }
    var adding by remember { mutableStateOf(false) }
    var showingDiscovery by remember { mutableStateOf(false) }
    var newGroup by remember { mutableStateOf(false) }
    // 编辑: computers are dragged by their handles to another place or group, and ticked to be moved or
    // deleted together; 完成 puts the cards back.
    var ticked by remember { mutableStateOf(emptySet<String>()) }
    val (mine, nearbyOnly) = model.computers
    val bar = rememberPageBar()
    val all = mine.filter { bar.q.isEmpty() || it.name.contains(bar.q, true) }
    val servers = orderedServers(model, ListSort.MANUAL, bar.q)
    val ids = all.map { it.id } + servers.map { it.id }
    val hasAuto = nearbyOnly.any { it.found && ignoredMap[it.id] == null } || model.foundServers.any { ignoredMap[serverIgnoreKey(it)] == null }
    val picked = if (arranging) all.filter { it.id in ticked } else emptyList()
    val pickedServers = if (arranging) servers.filter { it.id in ticked } else emptyList()
    val count = picked.size + pickedServers.size
    val done = { arrange(false); ticked = emptySet() }
    var showMessages by remember { mutableStateOf(false) }
    if (showMessages) MessageCenter(model) { showMessages = false }
    BackHandler(arranging) { done() }
    DisposableEffect(Unit) { onDispose { arrange(false) } }
    PullToRefresh(model) {
        Scaffold(
            topBar = {
                val hint = say("搜索电脑或服务器", "Search computers or servers")
                if (bar.searching && !arranging) {
                    SearchTopBar(bar, hint, onSelect = if (ids.isEmpty()) null else ({ arrange(true) }))
                } else if (!arranging) TabTopBar(title, bar, hint, sorts = false) {
                    if (model.tab == AppModel.Tab.DEVICES) {
                        IconButton(onClick = { showMessages = true }) {
                            androidx.compose.material3.BadgedBox(badge = {
                                if (model.announcements.unread > 0) androidx.compose.material3.Badge()
                            }) {
                                Icon(Icons.Outlined.Notifications, say("消息中心", "Messages"))
                            }
                        }
                    }
                    // Grouping mode, new group, & multi-select/reorder in one clean menu, matching iOS.
                    if (ids.isNotEmpty() || model.computerGroups.isNotEmpty() || hasAuto) {
                        Box {
                            var menu by remember { mutableStateOf(false) }
                            IconButton(onClick = { menu = true }) { Icon(Icons.Filled.Checklist, say("分组和排序", "Group and sort")) }
                            DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                                DeviceGroupBy.entries.forEach { mode ->
                                    DropdownMenuItem(
                                        text = { Text(mode.title) },
                                        trailingIcon = { if (groupBy == mode) Icon(Icons.Filled.Check, null, tint = MaterialTheme.colorScheme.primary) },
                                        onClick = { menu = false; setGroupBy(mode) },
                                    )
                                }
                                HorizontalDivider()
                                DropdownMenuItem(
                                    text = { Text(say("新建分组", "New group")) },
                                    leadingIcon = { Icon(Icons.Outlined.Folder, null) },
                                    onClick = { menu = false; newGroup = true },
                                )
                                if (ids.isNotEmpty() || model.computerGroups.isNotEmpty()) {
                                    DropdownMenuItem(
                                        text = { Text(say("排序和多选", "Sort and select")) },
                                        leadingIcon = { Icon(Icons.Filled.Checklist, null) },
                                        onClick = { menu = false; setGroupBy(DeviceGroupBy.CUSTOM); arrange(true) },
                                    )
                                }
                            }
                        }
                    }
                    Box {
                        var plus by remember { mutableStateOf(false) }
                        IconButton(onClick = { plus = true }) { Icon(Icons.Filled.Add, say("添加设备", "Add device")) }
                        DropdownMenu(expanded = plus, onDismissRequest = { plus = false }) {
                            DropdownMenuItem(
                                text = { Text(say("发现新设备", "Discover new devices")) },
                                leadingIcon = { Icon(Icons.Outlined.DesktopWindows, null) },
                                onClick = { plus = false; showingDiscovery = true },
                            )
                            DropdownMenuItem(
                                text = { Text(say("手动添加", "Add manually")) },
                                leadingIcon = { Icon(Icons.Outlined.Laptop, null) },
                                onClick = { plus = false; adding = true },
                            )
                        }
                    }
                } else CenterAlignedTopAppBar(
                    title = { Text(if (count == 0) say("管理电脑", "Manage") else say("已选 $count 台", "$count selected")) },
                    navigationIcon = {
                        val every = ids.isNotEmpty() && ids.all { it in ticked }
                        TextButton(onClick = { ticked = if (every) emptySet() else ids.toSet() }) { Text(if (every) say("全不选", "Deselect all") else say("全选", "Select all")) }
                    },
                    actions = {
                        TextButton(onClick = done) { Text(say("完成", "Done"), fontWeight = FontWeight.SemiBold) }
                    },
                )
            },
            bottomBar = { if (arranging) ArrangeBar(model, picked, pickedServers) { ticked = emptySet() } },
        ) { inner ->
            // Computers are looked for all along; pulling the list down looks afresh.
            // The bottom one only for 编辑's bar: the tabs have made room for themselves.
            Box(Modifier.padding(top = inner.calculateTopPadding(), bottom = if (arranging) inner.calculateBottomPadding() else 0.dp).fillMaxSize()) {
                ComputerList(
                    model, query = bar.q, servers = true, arranging = arranging, ticked = ticked, groupBy = groupBy,
                    ignoredMap = ignoredMap, onUpdateIgnored = ::updateIgnored, onOpenDiscovery = { showingDiscovery = true },
                ) { ticked = if (it in ticked) ticked - it else ticked + it }
            }
        }
    }
    if (showingDiscovery) {
        AutoDiscoverySheet(
            model = model, query = bar.q,
            ignoredMap = ignoredMap,
            onIgnore = { key, name -> updateIgnored(ignoredMap + (key to name)) },
            onRestore = { key -> updateIgnored(ignoredMap - key) },
            onRestoreAll = { updateIgnored(emptyMap()) },
            onDismiss = { showingDiscovery = false },
        )
    }
    if (adding) SshHostSheet(model, null, showNearby = false, title = say("手动添加", "Add manually")) { adding = false }
    if (newGroup) GroupNameDialog(GroupPrompt(), { newGroup = false }) { model.addGroup(it, emptyList()) }
}

/// The connected computer's ID, "" when none. While it is being dialed, before it says who it is, the
/// one whose addresses are tried.
internal fun currentComputer(model: AppModel): String {
    val c = model.connection
    val (mine, nearbyOnly) = model.computers
    return if (!c.live) "" else c.host.hostId.ifEmpty { (mine + nearbyOnly).firstOrNull { model.dialing(it) }?.id.orEmpty() }
}

/// Under 编辑's list: what is done to the computers ticked, together.
@Composable
private fun ArrangeBar(model: AppModel, picked: List<Computer>, servers: List<SshHost>, clear: () -> Unit) {
    val ids = picked.map { it.id } + servers.map { it.id }
    var groups by remember { mutableStateOf(false) }
    var deleting by remember { mutableStateOf(false) }
    val plan = DeletePlan(picked, currentComputer(model), if (deleting) model.unlock.savedIds else emptySet())
    var prompt by remember { mutableStateOf<GroupPrompt?>(null) }
    prompt?.let { p -> GroupNameDialog(p, { prompt = null }) { model.addGroup(it, p.computers); clear() } }
    if (deleting) {
        val count = plan.computers.size + servers.size
        val title = when {
            servers.isEmpty() -> plan.title
            count == 1 -> say("删除「${servers.first().displayTitle}」？", "Remove ${servers.first().displayTitle}?")
            else -> say("删除这 $count 台设备？", "Remove $count devices?")
        }
        val note = listOfNotNull(
            plan.note.takeIf { picked.isNotEmpty() },
            say("服务器只从列表移除，不影响服务器本身。", "Only the saved entries will be removed. The servers are unaffected.").takeIf { servers.isNotEmpty() },
        ).joinToString("\n")
        AlertDialog(
            onDismissRequest = { deleting = false },
            title = { Text(title) },
            text = { Text(note) },
            confirmButton = {
                if (count > 0) TextButton(onClick = {
                    deleting = false
                    plan.computers.forEach { model.removeLinkedDevice(it.id) }
                    servers.forEach { model.ssh.remove(it) }
                    if (servers.isNotEmpty()) model.moveToGroup(servers.map { it.id }, null)
                    clear()
                }) { Text(say("删除", "Remove"), color = MaterialTheme.colorScheme.error) }
            },
            dismissButton = { TextButton(onClick = { deleting = false }) { Text(if (count == 0) say("好", "OK") else say("取消", "Cancel")) } },
        )
    }
    Row(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        Box(Modifier.weight(1f)) {
            FilledTonalButton(enabled = ids.isNotEmpty(), onClick = { groups = true }, modifier = Modifier.fillMaxWidth().height(50.dp)) { Text(say("移到分组", "Move to group")) }
            GroupMenu(model, ids, groups, { groups = false }, { prompt = it }, clear)
        }
        FilledTonalButton(enabled = ids.isNotEmpty(), onClick = { deleting = true }, modifier = Modifier.weight(1f).height(50.dp)) {
            Text(say("删除", "Remove"), color = if (ids.isNotEmpty()) MaterialTheme.colorScheme.error else Color.Unspecified)
        }
    }
}

/// The computers to pick from: the 设备 tab, and 窗口 while no computer is picked.
@Composable
fun ComputerList(
    model: AppModel, modifier: Modifier = Modifier, query: String = "", servers: Boolean = false,
    arranging: Boolean = false, ticked: Set<String> = emptySet(),
    groupBy: DeviceGroupBy = DeviceGroupBy.CUSTOM,
    ignoredMap: Map<String, String> = emptyMap(),
    onUpdateIgnored: (Map<String, String>) -> Unit = {},
    onOpenDiscovery: () -> Unit = {},
    tick: (String) -> Unit = {},
) {
    var prompt by remember { mutableStateOf<GroupPrompt?>(null) }
    prompt?.let { p ->
        GroupNameDialog(p, { prompt = null }) { name ->
            if (p.renaming != null) model.renameGroup(p.renaming, name) else model.addGroup(name, p.computers)
        }
    }
    val ask = { p: GroupPrompt -> prompt = p }
    val (mine, nearbyOnly) = model.computers
    val c = model.connection
    val currentId = currentComputer(model)
    var failure by remember { mutableStateOf<ConnectFailure?>(null) }
    failure?.let { f -> FailureSheet(model, c.host.hostname, f, { failure = null }) { model.connect(model.connection.endpoint, model.dialedHost, ask = true) } }
    var editingServer by remember { mutableStateOf<com.anyremote.app.core.SshHost?>(null) }
    var deletingServer by remember { mutableStateOf<com.anyremote.app.core.SshHost?>(null) }
    editingServer?.let { h -> SshHostSheet(model, h) { editingServer = null } }
    deletingServer?.let { h ->
        AlertDialog(
            onDismissRequest = { deletingServer = null },
            title = { Text("删除「${h.label}」？") },
            text = { Text("服务器本身不受影响。") },
            confirmButton = { TextButton(onClick = { model.ssh.remove(h); deletingServer = null }) { Text("删除", color = MaterialTheme.colorScheme.error) } },
            dismissButton = { TextButton(onClick = { deletingServer = null }) { Text(say("取消", "Cancel")) } },
        )
    }
    Column(
        modifier
            .fillMaxSize()
            .verticalScroll(rememberScrollState())
            .padding(horizontal = 16.dp, vertical = 8.dp),
    ) {
            if (query.isEmpty() && !arranging && model.tab == AppModel.Tab.DEVICES) {
                model.updater.reminder?.let { release ->
                    Surface(shape = RoundedCornerShape(16.dp), color = MaterialTheme.colorScheme.secondaryContainer,
                        modifier = Modifier.fillMaxWidth().padding(bottom = 10.dp)) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Column(Modifier.weight(1f).clickable { model.updater.openDialog() }.padding(16.dp)) {
                                Text("SnowRemote ${release.version}", fontWeight = FontWeight.SemiBold)
                                Text(if (model.updater.websiteOnly) say("已全新升级到 SnowRemote，请前往官网下载。", "Get the new SnowRemote from our website.") else say("查看更新说明", "Release notes"), style = MaterialTheme.typography.bodySmall)
                            }
                            TextButton(onClick = { model.updater.skipCurrent() }) { Text("跳过此版本") }
                        }
                    }
                }
            }
            if (query.isEmpty()) AnnouncementCard(model.announcements)
            LaunchedEffect(mine.map { it.id }) {
                val stale = mine.map { it.id }.filter { it in ignoredMap }
                if (stale.isNotEmpty()) onUpdateIgnored(ignoredMap - stale.toSet())
            }
            val autoComputers = nearbyOnly.filter {
                (it.found || it.id == currentId || model.failure(it) != null) &&
                    (query.isEmpty() || it.name.contains(query, true)) &&
                    (it.id == currentId || it.id !in ignoredMap)
            }
            val autoServers = model.foundServers.filter {
                (query.isEmpty() || it.name.contains(query, true)) && serverIgnoreKey(it) !in ignoredMap
            }
            val autoCount = autoComputers.size + autoServers.size
            if (!arranging && autoCount > 0) {
                val previewNames = (autoComputers.map { it.name.ifEmpty { "电脑" } } + autoServers.map { it.name })
                val summary = previewNames.take(2).joinToString(" · ") + if (previewNames.size > 2) say(" 等", " and more") else ""
                DeviceCard {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        modifier = Modifier
                            .fillMaxWidth()
                            .clickable(onClick = onOpenDiscovery)
                            .padding(horizontal = 16.dp, vertical = 12.dp),
                    ) {
                        Column(Modifier.weight(1f)) {
                            Text(say("发现 $autoCount 台新设备", if (autoCount == 1) "1 new device found" else "$autoCount new devices found"), style = MaterialTheme.typography.bodyLarge, fontSize = 15.sp, lineHeight = 20.sp, fontWeight = FontWeight.SemiBold)
                            Text(summary.ifEmpty { say("点此一键连接或添加", "Tap to connect or add") }, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        }
                        Spacer(Modifier.width(8.dp))
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            Text(say("查看", "View"), style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.primary)
                            Icon(Icons.AutoMirrored.Filled.KeyboardArrowRight, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(18.dp))
                        }
                    }
                }
            }
            // The one connected but not found nearby right now still gets a row, after the ones online.
            val current = if (currentId.isNotEmpty() && mine.none { it.id == currentId } && autoComputers.none { it.id == currentId }) {
                listOf(Computer(currentId, c.host.hostname, Computer.Reach.LAN))
            } else emptyList()
            // Each group, then the ones in none (我的设备). In each, the ones online first, then the offline
            // ones, each in the place the user put it (编辑).
            @Suppress("UNUSED_VARIABLE") val v = model.orderVersion
            val placed = model.inOrder(mine)
            val (up, down) = placed.partition { it.id in model.onTop || it.id == currentId }
            val all = (up + current + down).filter { comp ->
                query.isEmpty() || comp.name.contains(query, true)
            }
            val allServers = if (servers) orderedServers(model, ListSort.MANUAL, query) else emptyList()
            // The same list in 编辑: a tick and a handle come onto the cards, and nothing moves.
            val arrange = remember(arranging) { ArrangeState() }
            val computerIds by rememberUpdatedState(all.filterNot { it in current }.map { it.id })
            val serverIds by rememberUpdatedState(allServers.map { it.id })
            val haptic = LocalHapticFeedback.current
            fun edit(id: String, server: Boolean = false): RowEdit? {
                if (!arranging) return null
                return RowEdit(
                    id in ticked, { tick(id) },
                    // A reordered subset would also rearrange hidden rows. Only sort the full list.
                    if (query.isNotEmpty()) null else Modifier.pointerInput(id, arrange) {
                        detectDragGestures(
                            onDragStart = {
                                arrange.by = 0f
                                arrange.server = server
                                arrange.id = id
                                haptic.performHapticFeedback(HapticFeedbackType.LongPress)
                            },
                            onDragEnd = {
                                val shown = if (server) serverIds else computerIds
                                arrange.target(model, shown)?.takeIf { id in shown }?.let { (g, after, _) ->
                                    val rows = (model.computerGroups.map<String, String?> { it } + listOf(null))
                                        .map { k -> k to shown.filter { model.groupOf[it] == k } }
                                    val placed = cardsPlaced(rows, id, g, after)
                                    if (server) {
                                        model.moveToGroup(listOf(id), g)
                                        model.lists.keep(ManualOrder.SERVERS, placed.map { it.first })
                                    } else model.arrange(placed)
                                    model.setGroupOpen(g, true)
                                }
                                arrange.id = null
                            },
                            onDragCancel = { arrange.id = null },
                        ) { ch, d ->
                            ch.consume()
                            arrange.by += d.y
                        }
                    },
                )
            }
            val row = @Composable { comp: Computer ->
                DeviceCard { ComputerRow(model, comp, currentId, ask, if (comp in current) null else edit(comp.id), all.count { it.name == comp.name } > 1) }
            }
            val serverCard = @Composable { h: SshHost ->
                DeviceCard {
                    ServerRow(h, onOpen = { model.ssh.open(h) }, onEdit = { editingServer = h },
                        onDelete = { deletingServer = h }, edit = edit(h.id, server = true))
                }
            }
            if (groupBy == DeviceGroupBy.CUSTOM || arranging) {
                Box(Modifier.onGloballyPositioned { arrange.base = it }) {
                    Column {
                        for (g in model.computerGroups.map<String, String?> { it } + listOf(null)) {
                            val rows = all.filter { model.groupOf[it.id] == g }
                            val srvs = allServers.filter { model.groupOf[it.id] == g }
                            val count = rows.size + srvs.size
                            // The ungrouped one is left out when every computer is in a group; in 编辑 it is there to
                            // drag to, last, so no card moves for it.
                            if (count == 0 && (query.isNotEmpty() || g == null && !arranging)) continue
                            GroupSection(
                                model, g, rows, srvs, ask, searching = query.isNotEmpty(),
                                place = if (arranging) arrange.place("g:" + g.orEmpty()) else Modifier,
                                row = { Box(if (arranging) arrange.place("c:" + it.id).alpha(if (arrange.id == it.id) 0.3f else 1f) else Modifier) { row(it) } },
                                serverRow = { Box(if (arranging) arrange.place("s:" + it.id).alpha(if (arrange.id == it.id) 0.3f else 1f) else Modifier) { serverCard(it) } },
                            )
                        }
                    }
                    val lifted = all.firstOrNull { it.id == arrange.id }
                    val liftedServer = allServers.firstOrNull { it.id == arrange.id }
                    val from = arrange.frames[arrange.prefix + arrange.id]
                    if ((lifted != null || liftedServer != null) && from != null) {
                        arrange.target(model, if (arrange.server) serverIds else computerIds)?.let { (_, _, y) ->
                            Box(Modifier.offset { IntOffset(0, y.toInt() - 2.dp.roundToPx()) }.fillMaxWidth().height(4.dp).background(MaterialTheme.colorScheme.primary, CircleShape))
                        }
                        Surface(
                            shape = RoundedCornerShape(16.dp), shadowElevation = 8.dp, color = MaterialTheme.colorScheme.surfaceContainerHigh,
                            modifier = Modifier.offset { IntOffset(0, (from.top + arrange.by).toInt()) }.fillMaxWidth(),
                        ) {
                            if (liftedServer != null) serverCard(liftedServer)
                            else if (lifted != null) row(lifted)
                        }
                    }
                }
            } else if (groupBy == DeviceGroupBy.PROTO) {
                if (all.isNotEmpty()) {
                    SectionHeading("SnowRemote ${all.size}")
                    all.forEach { androidx.compose.runtime.key(it.id) { row(it) } }
                }
                for ((kind, label) in listOf("rdp" to "RDP", "vnc" to "VNC", "ssh" to "SSH")) {
                    val srvs = allServers.filter { it.kind == kind }
                    if (srvs.isNotEmpty()) {
                        SectionHeading("$label ${srvs.size}")
                        srvs.forEach { androidx.compose.runtime.key(it.id) { serverCard(it) } }
                    }
                }
            } else {
                val lanComps = all.filter { it.reach == Computer.Reach.LAN }
                val tsComps = all.filter { it.reach == Computer.Reach.TAILSCALE }
                val offComps = all.filter { it.reach == Computer.Reach.OFFLINE || it.reach == Computer.Reach.LOOKING }
                val lanSrvs = allServers.filter { serverNetworkBucket(it.addr) == "局域网" }
                val tsSrvs = allServers.filter { serverNetworkBucket(it.addr) == "Tailscale" }
                val remoteSrvs = allServers.filter { serverNetworkBucket(it.addr) == "远程" }
                val netGroups = listOf(
                    Triple("局域网", lanComps, lanSrvs),
                    Triple("Tailscale", tsComps, tsSrvs),
                    Triple("远程", all.filter { it.reach == Computer.Reach.RELAY }, remoteSrvs),
                    Triple("离线", offComps, emptyList()),
                )
                for ((label, comps, srvs) in netGroups) {
                    val cnt = comps.size + srvs.size
                    if (cnt > 0) {
                        SectionHeading("$label $cnt")
                        comps.forEach { androidx.compose.runtime.key(it.id) { row(it) } }
                        srvs.forEach { androidx.compose.runtime.key(it.id) { serverCard(it) } }
                    }
                }
            }
            if (query.isNotEmpty() && all.isEmpty() && autoCount == 0 && allServers.isEmpty()) Text(
                say("没有找到「$query」", "No results for “$query”"), color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center,
                modifier = Modifier.fillMaxWidth().padding(vertical = 48.dp),
            )
            // A failure no row owns: its label, and the panel, as a card has them.
            model.unlistedFailure?.let { f ->
                Box(Modifier.clip(RoundedCornerShape(8.dp)).clickable { failure = f }.padding(horizontal = 8.dp, vertical = 12.dp)) { FailureLabel(f.label) }
            }
            if (!arranging && query.isEmpty() && all.isEmpty() && allServers.isEmpty() && autoCount == 0) {
                DeviceCard {
                    Text(say("在电脑访问 snowremote.com 打开 SnowRemote，同一 Wi-Fi 下会自动出现。",
                        "Open SnowRemote on your computer from snowremote.com. Devices on the same Wi-Fi appear here."),
                        style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 12.dp))
                }
            }
            if (!arranging && !model.account.signedIn && !model.onSomeAccount && query.isEmpty()) {
                TextButton(onClick = { model.tab = AppModel.Tab.SETTINGS }, modifier = Modifier.align(Alignment.CenterHorizontally)) {
                    Text(say("登录账号，跨网直连同账号设备", "Sign in to connect your devices anywhere"), fontSize = 13.sp, fontWeight = FontWeight.Normal, textAlign = TextAlign.Center)
                }
            }
            Spacer(Modifier.height(16.dp))
    }
}

@Composable
private fun DeviceCard(content: @Composable () -> Unit) {
    Surface(
        shape = RoundedCornerShape(12.dp),
        color = MaterialTheme.colorScheme.surfaceContainer,
        contentColor = MaterialTheme.colorScheme.onSurface,
        modifier = Modifier
            .fillMaxWidth()
            .padding(bottom = 10.dp),
    ) { content() }
}

@Composable
private fun ScreenThumb(
    image: android.graphics.Bitmap?,
    badgeText: String?,
    badgeColor: Color,
    dim: Boolean,
    width: Dp = 136.dp,
    server: Boolean = false,
) {
    Box(
        modifier = Modifier
            .width(width)
            .height(86.dp),
    ) {
        if (image != null) {
            Image(
                bitmap = image.asImageBitmap(),
                contentDescription = null,
                contentScale = ContentScale.Crop,
                modifier = Modifier
                    .fillMaxSize()
                    .alpha(if (dim) 0.55f else 1f),
            )
        } else {
            val colors = if (server) {
                listOf(Color(0xFF1F2B3D), Color(0xFF2B4162))
            } else {
                listOf(Color(0xFF4073D9), Color(0xFF734DCC))
            }
            Box(
                contentAlignment = Alignment.Center,
                modifier = Modifier
                    .fillMaxSize()
                    .background(Brush.linearGradient(colors))
                    .alpha(if (dim) 0.55f else 1f),
            ) {
                Icon(
                    imageVector = if (server) Icons.Outlined.Terminal else Icons.Outlined.Laptop,
                    contentDescription = null,
                    tint = Color.White.copy(alpha = 0.85f),
                    modifier = Modifier.size(24.dp),
                )
            }
        }
        if (!badgeText.isNullOrEmpty()) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(4.dp),
                modifier = Modifier
                    .align(Alignment.TopStart)
                    .padding(6.dp)
                    .background(Color.Black.copy(alpha = 0.58f), RoundedCornerShape(50))
                    .padding(horizontal = 6.dp, vertical = 2.dp),
            ) {
                Box(Modifier.size(6.dp).background(badgeColor, CircleShape))
                Text(
                    badgeText,
                    color = Color.White,
                    fontSize = 10.sp,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                )
            }
        }
    }
}

@Composable
private fun SectionHeading(title: String) {
    Text(
        title,
        style = MaterialTheme.typography.labelLarge,
        color = MaterialTheme.colorScheme.onSurfaceVariant,
        modifier = Modifier.padding(start = 8.dp, top = 12.dp, bottom = 8.dp),
    )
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
private fun ComputerRow(model: AppModel, c: Computer, currentId: String, ask: (GroupPrompt) -> Unit, edit: RowEdit? = null, sameName: Boolean = false) {
    var menu by remember { mutableStateOf(false) }
    var groups by remember { mutableStateOf(false) }
    var editing by remember { mutableStateOf(false) }
    if (editing) ComputerEditPage(model, c) { editing = false }
    val isCurrent = c.id == currentId
    val conn = model.connection
    val events = model.streamEvents
    LaunchedEffect(c.id) { events.loadStill(c.id) }
    val still = events.cardPicture(c.id)
    // The connected one goes into its whole desktop; any other is switched to.
    val failed = model.failure(c)
    // One found offline stays so when nothing answered there.
    val shown = failed?.takeIf { it.answered || c.reach != Computer.Reach.OFFLINE }
    var why by remember { mutableStateOf<ConnectFailure?>(null) }
    why?.let { f -> FailureSheet(model, c.name, f, { why = null }) { model.switchTo(c) } }
    val tap = {
        val main = model.snapshot?.displays?.let { d -> d.firstOrNull { it.main } ?: d.firstOrNull() }
        when {
            isCurrent && conn.connected && main != null -> model.open(main)
            failed != null -> why = failed // says why first, with 重新连接 there
            else -> model.switchTo(c)
        }
    }
    Box {
        val haptic = LocalHapticFeedback.current
        val isOffline = c.reach == Computer.Reach.OFFLINE && !isCurrent && !model.retainedHost(c.id)
        val badge: Pair<String, Color>? = when {
            shown != null -> shown.label to Color(0xFFFF9F0A)
            isCurrent && conn.connecting -> say("连接中", "Connecting") to Color(0xFFFF9F0A)
            (isCurrent && conn.connected) || model.retainedHost(c.id) -> say("已连接", "Connected") to Color(0xFF30D158)
            c.found -> say("在线", "Online") to Color(0xFF30D158)
            else -> null
        }
        val interaction = if (edit != null) {
            Modifier.toggleable(edit.ticked, role = Role.Checkbox) { edit.toggle() }
        } else {
            Modifier.tapOrHold(onTap = { tap() }, onMenu = { menu = true }) {
                haptic.performHapticFeedback(HapticFeedbackType.LongPress)
            }
        }
        Row(
            verticalAlignment = Alignment.CenterVertically,
            modifier = Modifier.fillMaxWidth().then(interaction),
        ) {
            if (edit != null) {
                Box(Modifier.padding(start = 8.dp)) { RowTick(edit) }
            }
            ScreenThumb(
                image = still,
                badgeText = badge?.first,
                badgeColor = badge?.second ?: Color.Transparent,
                dim = isOffline,
                width = if (edit != null) 112.dp else 136.dp,
            )
            Spacer(Modifier.width(12.dp))
            Column(Modifier.weight(1f).padding(vertical = 8.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically) {
                    Text(c.name, style = MaterialTheme.typography.bodyLarge, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false))
                    if (edit != null && sameName) Text("  " + c.id.take(4).uppercase(), style = MaterialTheme.typography.labelMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                Spacer(Modifier.height(3.dp))
                LaunchedEffect(c.id, isCurrent, conn.connected) {
                    if (isCurrent && conn.connected) model.core?.measureLatency()
                }
                val sub = when {
                    isCurrent && conn.approvalCode.isNotEmpty() -> "在电脑上点允许，核对数字 ${conn.approvalCode}"
                    isCurrent && conn.connecting -> model.connectingText
                    c.id in model.tools.waking && !isCurrent -> "正在唤醒…"
                    isCurrent -> model.route() + (model.rttMs?.let { " · $it ms" } ?: "")
                    model.retainedHost(c.id) -> say("已连接", "Connected")
                    else -> c.reachText
                }
                Row(verticalAlignment = Alignment.CenterVertically) {
                    if (isCurrent && conn.connecting && conn.approvalCode.isEmpty()) {
                        CircularProgressIndicator(Modifier.size(12.dp), strokeWidth = 1.5.dp)
                        Spacer(Modifier.width(6.dp))
                    }
                    Text(sub, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
            }
            // What holding the card opens, in plain sight.
            if (edit != null) RowHandle(edit, c.name) else Box {
                IconButton(onClick = { menu = true }) {
                    Icon(Icons.Outlined.MoreHoriz, "${c.name} 的更多操作", tint = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                ComputerMenu(model, c, menu, { menu = false }, edit = { editing = true }, group = { groups = true })
                GroupMenu(model, listOf(c.id), groups, { groups = false }, ask)
            }
        }
    }
}

/// ⋯ by a computer's name on 窗口 and 终端: what its card's has, and first what is the page's own.
@Composable
fun ComputerDots(model: AppModel, c: Computer, page: AppModel.Tab) {
    var menu by remember { mutableStateOf(false) }
    var groups by remember { mutableStateOf(false) }
    var editing by remember { mutableStateOf(false) }
    var prompt by remember { mutableStateOf<GroupPrompt?>(null) }
    prompt?.let { p -> GroupNameDialog(p, { prompt = null }) { model.addGroup(it, p.computers) } }
    if (editing) ComputerEditPage(model, c) { editing = false }
    Box {
        IconButton(onClick = { menu = true }) {
            Icon(Icons.Outlined.MoreHoriz, "${c.name} 的更多操作", tint = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        ComputerMenu(model, c, menu, { menu = false }, edit = { editing = true }, group = { groups = true }, page = page)
        GroupMenu(model, listOf(c.id), groups, { groups = false }, { prompt = it })
    }
}

/// A computer's ⋯: the same connected or not, as what isn't connected yet is, first.
@Composable
private fun ComputerMenu(model: AppModel, c: Computer, open: Boolean, close: () -> Unit, edit: () -> Unit, group: () -> Unit, page: AppModel.Tab? = null) {
    var deleting by remember { mutableStateOf(false) }
    if (deleting) ConfirmDialog("删除「${c.name}」？", DeletePlan.note(c, c.id in model.unlock.savedIds), "删除", { deleting = false }) { model.removeLinkedDevice(c.id) }
    DropdownMenu(expanded = open, onDismissRequest = close) {
        val conn = model.connection
        val live = c.id == currentComputer(model)
        val displays = model.snapshot?.displays.orEmpty()
        if (page == AppModel.Tab.TERMINALS) {
            DropdownMenuItem(
                text = { Text("新建终端") }, leadingIcon = { Icon(Icons.Outlined.AddBox, null, tint = MaterialTheme.colorScheme.onSurfaceVariant) },
                onClick = { close(); model.open(ComputerPlace.NEW_TERMINAL, c) },
            )
            HorizontalDivider()
        } else if (page == AppModel.Tab.WINDOWS && live && conn.connected && displays.size > 1) {
            displays.forEach { d ->
                DropdownMenuItem(
                    text = { Text(d.name.ifEmpty { "显示器" } + if (d.main) "（主屏）" else "") },
                    leadingIcon = { Icon(Icons.Outlined.DesktopWindows, null, tint = MaterialTheme.colorScheme.onSurfaceVariant) },
                    onClick = { close(); model.open(d) },
                )
            }
            HorizontalDivider()
        }
        val sections = ComputerMenuItem.sections(
            live = live || model.retainedHost(c.id), failed = model.failure(c) != null, gui = c.nearby?.hasGui != false,
            power = live && conn.connected && PowerAction.of(conn.host).isNotEmpty(), wakes = model.tools.canWake(c), saved = c.saved != null || c.onAccount,
        )
        val pick = { item: ComputerMenuItem ->
            close()
            when (item) {
                ComputerMenuItem.RECONNECT -> model.switchTo(c)
                ComputerMenuItem.POWER -> model.tools.powerSheet = true
                ComputerMenuItem.WAKE -> model.tools.wake(c)
                ComputerMenuItem.EDIT -> edit()
                ComputerMenuItem.GROUP -> group()
                ComputerMenuItem.DISCONNECT -> if (live) model.disconnect() else model.core?.disconnectRetained(c.id)
                ComputerMenuItem.FORGET -> deleting = true
                else -> item.place?.let { model.open(it, c) } ?: Unit
            }
        }
        sections.forEachIndexed { i, items ->
            if (i > 0) HorizontalDivider()
            // What it is used for: by their pictures, three in a row, as on the iPhone.
            if (items.any { it.place != null }) items.chunked(3).forEach { row ->
                Row(Modifier.width(296.dp).padding(horizontal = 8.dp)) {
                    row.forEach { item -> MenuTile(item, item == ComputerMenuItem.CHAT && live && model.chat.unread) { pick(item) } }
                    repeat(3 - row.size) { Spacer(Modifier.weight(1f)) }
                }
            } else items.forEach { item ->
                DropdownMenuItem(
                    text = { Text(item.title, color = if (item == ComputerMenuItem.FORGET) MaterialTheme.colorScheme.error else Color.Unspecified) },
                    leadingIcon = { Icon(item.icon, null, tint = if (item == ComputerMenuItem.FORGET) MaterialTheme.colorScheme.error else MaterialTheme.colorScheme.onSurfaceVariant) },
                    onClick = { pick(item) },
                )
            }
        }
    }
}

private val ComputerMenuItem.icon: ImageVector
    get() = when (this) {
        ComputerMenuItem.RECONNECT -> Icons.Outlined.Refresh
        ComputerMenuItem.DESKTOP -> Icons.Outlined.DesktopWindows
        ComputerMenuItem.WINDOWS -> Icons.Outlined.Window
        ComputerMenuItem.TERMINALS -> Icons.Outlined.Terminal
        ComputerMenuItem.CHAT -> Icons.Outlined.ChatBubbleOutline
        ComputerMenuItem.BROWSE -> Icons.Outlined.Folder
        ComputerMenuItem.FORWARDS -> Icons.Outlined.SwapHoriz
        ComputerMenuItem.POWER, ComputerMenuItem.WAKE -> Icons.Outlined.PowerSettingsNew
        ComputerMenuItem.EDIT -> Icons.Outlined.Edit
        ComputerMenuItem.GROUP -> Icons.Outlined.Folder
        ComputerMenuItem.DISCONNECT -> Icons.Outlined.LinkOff
        ComputerMenuItem.FORGET -> Icons.Outlined.Delete
    }

@Composable
private fun RowScope.MenuTile(item: ComputerMenuItem, dot: Boolean, onClick: () -> Unit) = Column(
    horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(5.dp, Alignment.CenterVertically),
    modifier = Modifier.weight(1f).height(64.dp).clip(RoundedCornerShape(12.dp)).clickable(role = Role.Button, onClick = onClick),
) {
    Box {
        Icon(item.icon, null, modifier = Modifier.size(24.dp))
        if (dot) Box(Modifier.align(Alignment.TopEnd).size(8.dp).background(MaterialTheme.colorScheme.error, CircleShape))
    }
    Text(item.title, style = MaterialTheme.typography.labelMedium, maxLines = 1, softWrap = false)
}

/// What a group's name is asked for: a new group (for computers, which go into it), or a new name.
data class GroupPrompt(val renaming: String? = null, val computers: List<String> = emptyList())

@Composable
private fun GroupNameDialog(p: GroupPrompt, close: () -> Unit, done: (String) -> Unit) {
    var name by remember { mutableStateOf(p.renaming.orEmpty()) }
    AlertDialog(
        onDismissRequest = close,
        title = { Text(if (p.renaming != null) say("重命名分组", "Rename group") else say("新建分组", "New group")) },
        text = { OutlinedTextField(name, { name = it }, singleLine = true, placeholder = { Text(say("例如：家里、公司", "e.g. Home, Work")) }) },
        confirmButton = { TextButton(enabled = name.isNotBlank(), onClick = { done(name); close() }) { Text(say("确定", "OK")) } },
        dismissButton = { TextButton(onClick = close) { Text(say("取消", "Cancel")) } },
    )
}

/// 移到分组, for one computer or those ticked: the groups (its own ticked), 不分组, and 新建分组….
@Composable
private fun GroupMenu(model: AppModel, ids: List<String>, open: Boolean, close: () -> Unit, ask: (GroupPrompt) -> Unit, moved: () -> Unit = {}) {
    DropdownMenu(expanded = open, onDismissRequest = close) {
        for (g in model.computerGroups) {
            DropdownMenuItem(
                text = { Text(g) },
                trailingIcon = { if (ids.all { model.groupOf[it] == g }) Icon(Icons.Filled.Check, "当前分组") },
                onClick = { close(); model.moveToGroup(ids, g); moved() },
            )
        }
        if (ids.any { model.groupOf[it] != null }) DropdownMenuItem(text = { Text(say("不分组", "Ungrouped")) }, onClick = { close(); model.moveToGroup(ids, null); moved() })
        DropdownMenuItem(text = { Text(say("新建分组…", "New group…")) }, onClick = { close(); ask(GroupPrompt(computers = ids)) })
    }
}

/// A group's computers under its name and count: tap the name to fold it; hold it to rename or delete the
/// group (我的设备: to make a new one).
@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun GroupSection(
    model: AppModel, g: String?, rows: List<Computer>, servers: List<com.anyremote.app.core.SshHost>,
    ask: (GroupPrompt) -> Unit, searching: Boolean, place: Modifier,
    row: @Composable (Computer) -> Unit,
    serverRow: @Composable (com.anyremote.app.core.SshHost) -> Unit,
) {
    var menu by remember { mutableStateOf(false) }
    var deleting by remember { mutableStateOf(false) }
    if (deleting && g != null) AlertDialog(
        onDismissRequest = { deleting = false },
        title = { Text("删除分组「$g」？") },
        text = { Text("组内设备不会被移除。") },
        confirmButton = { TextButton(onClick = { deleting = false; model.deleteGroup(g) }) { Text("删除", color = MaterialTheme.colorScheme.error) } },
        dismissButton = { TextButton(onClick = { deleting = false }) { Text(say("取消", "Cancel")) } },
    )
    val open = searching || model.groupOpen(g)
    val total = rows.size + servers.size
    Box(place) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            modifier = Modifier
                .fillMaxWidth()
                .clip(RoundedCornerShape(8.dp))
                .tapOrHold(onTap = { if (!searching) model.setGroupOpen(g, !open) }, onMenu = { menu = true })
                .padding(start = 8.dp, end = 8.dp, top = 8.dp, bottom = 6.dp),
        ) {
            Text("${g ?: say("我的设备", "My computers")} $total", style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.weight(1f))
            // No computer yet: still looking, as the iPhone app shows it.
            if (g == null && total == 0 && model.computers.first.isEmpty()) CircularProgressIndicator(Modifier.padding(3.dp).size(18.dp), strokeWidth = 2.dp)
            else if (!searching) Icon(
                if (open) Icons.Filled.KeyboardArrowDown else Icons.AutoMirrored.Filled.KeyboardArrowRight,
                if (open) say("收起", "Collapse") else say("展开", "Expand"), tint = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
            if (g != null) {
                DropdownMenuItem(text = { Text(say("重命名", "Rename")) }, onClick = { menu = false; ask(GroupPrompt(renaming = g)) })
                DropdownMenuItem(text = { Text(say("删除分组", "Delete group"), color = MaterialTheme.colorScheme.error) }, onClick = { menu = false; deleting = true })
            } else {
                DropdownMenuItem(text = { Text(say("新建分组", "New group")) }, onClick = { menu = false; ask(GroupPrompt()) })
            }
        }
    }
    if (!open || total == 0) return
    Column(Modifier.padding(bottom = 4.dp)) {
        rows.forEach { androidx.compose.runtime.key(it.id) { row(it) } }
        servers.forEach { androidx.compose.runtime.key(it.id) { serverRow(it) } }
    }
}

/// 编辑 on the cards, which stay as they are: which is dragged by its handle, and where all of them are.
private class ArrangeState {
    var server by mutableStateOf(false)
    val prefix get() = if (server) "s:" else "c:"
    var id by mutableStateOf<String?>(null)
    var by by mutableFloatStateOf(0f)
    /// Headers, computers and servers have distinct keys in the list coordinate space.
    val frames = mutableStateMapOf<String, Rect>()
    var base: LayoutCoordinates? = null

    fun place(key: String) = Modifier.onGloballyPositioned { at -> base?.takeIf { it.isAttached }?.let { frames[key] = it.localBoundingBoxOf(at, false) } }

    /// Where the dragged card would go: under a title or another card, and where that shows.
    fun target(model: AppModel, all: List<String>): Triple<String?, String?, Float>? {
        val id = id ?: return null
        val y = (frames[prefix + id] ?: return null).center.y + by
        var found: Triple<String?, String?, Float>? = null
        for (g in model.computerGroups.map<String, String?> { it } + listOf(null)) {
            val title = frames["g:" + g.orEmpty()] ?: continue
            val rows = all.filter { model.groupOf[it] == g && it != id }
            val open = model.groupOpen(g)
            // The first title takes what is dragged above it; a folded group, at its end.
            if (found == null || title.center.y < y) found = Triple(g, if (open) null else rows.lastOrNull(), title.bottom)
            if (open) for (c in rows) frames[prefix + c]?.let { if (it.center.y < y) found = Triple(g, c, it.bottom) }
        }
        return found
    }
}

/// What a card has in 编辑: a box to tick in place of its icon, and a handle where its button was.
internal class RowEdit(val ticked: Boolean, val toggle: () -> Unit, val handle: Modifier?)

@Composable
internal fun RowTick(edit: RowEdit) {
    Box(Modifier.size(28.dp), contentAlignment = Alignment.Center) { Checkbox(edit.ticked, null) }
}

@Composable
internal fun RowHandle(edit: RowEdit, name: String) {
    val handle = edit.handle ?: return
    Box(handle.size(48.dp), contentAlignment = Alignment.Center) {
        Icon(Icons.Filled.DragHandle, say("拖动 $name", "Drag $name"), tint = MaterialTheme.colorScheme.onSurfaceVariant)
    }
}

@Composable
private fun NewComputerRow(model: AppModel, c: Computer, edit: RowEdit? = null) {
    val failed = model.failure(c)
    var why by remember { mutableStateOf<ConnectFailure?>(null) }
    why?.let { f -> FailureSheet(model, c.name, f, { why = null }) { model.switchTo(c) } }
    val dialing = model.dialing(c)
    Row(
        verticalAlignment = Alignment.CenterVertically,
        modifier = Modifier.fillMaxWidth().then(if (edit != null) Modifier.toggleable(edit.ticked, role = Role.Checkbox) { edit.toggle() } else Modifier.clickable(enabled = !dialing) { if (failed != null) why = failed else model.switchTo(c) })
            .padding(start = 16.dp, end = if (dialing && edit == null) 4.dp else 16.dp, top = 10.dp, bottom = 10.dp), // ⋯ brings its own room
    ) {
        if (edit != null) RowTick(edit) else Icon(Icons.Outlined.Laptop, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(28.dp))
        Spacer(Modifier.width(16.dp))
        Column(Modifier.weight(1f)) {
            if (failed != null) FailureLabel(failed.label)
            Text(c.name, style = MaterialTheme.typography.bodyLarge, maxLines = 1, overflow = TextOverflow.Ellipsis)
            val code = if (model.connection.host.hostId == c.id) model.connection.approvalCode else ""
            if (failed == null) Text(if (code.isNotEmpty()) say("请在电脑上点允许 ", "Click Allow on the computer ") + code else if (dialing) model.connectingText
                else if (c.reach == Computer.Reach.LAN) say("局域网", "Local network") else c.reachText, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        if (edit != null) RowHandle(edit, c.name)
        else if (dialing) {
            CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp)
            Box {
                var menu by remember { mutableStateOf(false) }
                IconButton(onClick = { menu = true }) {
                    Icon(Icons.Outlined.MoreHoriz, "${c.name} 的更多操作", tint = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                    DropdownMenuItem(text = { Text("断开连接") }, onClick = { menu = false; model.disconnect() })
                }
            }
        }
        else FilledTonalButton(onClick = { model.switchTo(c) }) { Text(say("连接", "Connect")) }
    }
}

/// A failed computer's state, at the top left of its card: an orange dot and a word or two.
@Composable
private fun FailureLabel(text: String, color: Color = MaterialTheme.colorScheme.onSurfaceVariant) {
    Row(verticalAlignment = Alignment.CenterVertically) {
        Box(Modifier.size(7.dp).background(Color(0xFFFF9500), CircleShape))
        Spacer(Modifier.width(5.dp))
        Text(text, style = MaterialTheme.typography.labelMedium, color = color)
    }
}

@Composable
private fun DownloadLink(target: ConnectFailure.Download) {
    val uri = LocalUriHandler.current
    val context = LocalContext.current
    val label = when (target) {
        ConnectFailure.Download.DESKTOP -> say("前往官网下载电脑端", "Download the desktop app")
        ConnectFailure.Download.ANDROID -> say("前往官网下载", "Visit the download page")
    }
    TextButton(onClick = {
        try {
            uri.openUri("https://snowremote.com/#download")
        } catch (_: IllegalArgumentException) {
            android.widget.Toast.makeText(context, "https://snowremote.com/#download", android.widget.Toast.LENGTH_LONG).show()
        }
    }) { Text(label) }
}

@Composable
internal fun AddressConnectionFailure(model: AppModel) {
    val f = ConnectFailure.of(model.connection, !model.account.signedIn && !model.group.joined, model.onTailscale)
    Column {
        Text(if (f.download != null) f.reason else model.connection.errorMessage, color = MaterialTheme.colorScheme.error, style = MaterialTheme.typography.bodySmall)
        f.download?.let {
            if (f.tip.isNotEmpty()) Text(f.tip, style = MaterialTheme.typography.bodySmall)
            DownloadLink(it)
        }
    }
}

/// The computer is asking its person whether to let this phone in: the digits both show, and nothing
/// else to do on the phone. Closed, the digits are still on the computer's card.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun AskingSheet(model: AppModel) {
    if (!model.asking) return
    ModalBottomSheet(onDismissRequest = { model.asking = false }, sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)) {
        Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(horizontal = 24.dp).navigationBarsPadding().padding(bottom = 16.dp)) {
            Text(say("在电脑上点「允许」", "Click Allow on the computer"), style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.SemiBold)
            Spacer(Modifier.height(8.dp))
            Text(say("请先核对两端显示的数字是否一致，无需输入。", "Check that the digits match on both devices. No typing is needed."), color = MaterialTheme.colorScheme.onSurfaceVariant)
            Text(
                model.connection.approvalCode, style = MaterialTheme.typography.displayMedium, fontWeight = FontWeight.SemiBold,
                modifier = Modifier.align(Alignment.CenterHorizontally).padding(vertical = 24.dp),
            )
            var help by remember(model.connection.approvalCode) { mutableStateOf(false) }
            TextButton(onClick = { help = !help }) {
                Text(if (help) say("收起帮助", "Hide help") else say("电脑上没有弹窗？", "No prompt on the computer?"))
            }
            if (help) {
                Text(say("先解锁电脑，打开 SnowRemote。若仍没有弹窗，请更新电脑端再重新连接。", "Unlock the computer and open SnowRemote. If the prompt still doesn’t appear, update SnowRemote on the computer and reconnect."), style = MaterialTheme.typography.bodyMedium)
                DownloadLink(ConnectFailure.Download.DESKTOP)
            }
            FilledTonalButton(onClick = { model.asking = false; model.disconnect() }, modifier = Modifier.fillMaxWidth().height(48.dp)) { Text(say("取消连接", "Cancel")) }
        }
    }
}

/// Why a computer couldn't be connected to, what to do about it, and 重新连接.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
internal fun FailureSheet(model: AppModel, name: String, f: ConnectFailure, close: () -> Unit, retry: () -> Unit) {
    var feedback by remember { mutableStateOf(false) }
    var manualAdd by remember { mutableStateOf(false) }
    if (feedback) FeedbackPage(model, report = remember { model.connectReport }) { feedback = false; close() }
    if (manualAdd) {
        SshHostSheet(model, com.anyremote.app.core.SshHost(name = name), allowSnowRemote = true) {
            manualAdd = false
            if (model.connection.connected) close()
        }
    }
    LaunchedEffect(model.connection.connected) { if (model.connection.connected) close() }
    ModalBottomSheet(onDismissRequest = close, sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)) {
        Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(horizontal = 24.dp).navigationBarsPadding().padding(bottom = 16.dp)) {
            FailureLabel(f.label)
            if (name.isNotEmpty()) Text(name, style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.SemiBold)
            Spacer(Modifier.height(12.dp))
            Text(f.reason)
            if (f.tip.isNotEmpty()) {
                Spacer(Modifier.height(8.dp))
                Text(f.tip, style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant)
            }
            f.download?.let { DownloadLink(it) }
            Spacer(Modifier.height(24.dp))
            if (f.offerSignIn) {
                val acctName = model.account.profile.name.ifEmpty { "SnowRemote" }
                val acctLabel = if (model.account.signedIn) {
                    say("查看当前账号（$acctName）", "Account ($acctName)")
                } else {
                    say("登录 SnowRemote 账号", "Sign in to SnowRemote")
                }
                Button(
                    onClick = { close(); model.openAccountFromPrompt() },
                    modifier = Modifier.fillMaxWidth().height(48.dp),
                ) { Text(acctLabel, maxLines = 1, overflow = TextOverflow.Ellipsis) }
                Spacer(Modifier.height(10.dp))
                FilledTonalButton(onClick = { close(); retry() }, modifier = Modifier.fillMaxWidth().height(48.dp)) { Text(say("重新连接", "Reconnect")) }
            } else {
                Button(onClick = { close(); retry() }, modifier = Modifier.fillMaxWidth().height(48.dp)) { Text(say("重新连接", "Reconnect")) }
            }
            if (f.offerTailscale && !model.tailnet.status.running) {
                val context = LocalContext.current
                Spacer(Modifier.height(10.dp))
                FilledTonalButton(onClick = { close(); model.tailnet.login(context) }, modifier = Modifier.fillMaxWidth().height(48.dp)) { Text(say("启用内置 Tailscale", "Enable built-in Tailscale")) }
            }
            if (f.offerManualAddress) {
                Spacer(Modifier.height(10.dp))
                FilledTonalButton(onClick = { manualAdd = true }, modifier = Modifier.fillMaxWidth().height(48.dp)) { Text(say("手动输入 IP 连接", "Connect by IP manually")) }
            }
            if (f.offerFeedback) FeedbackLink(modifier = Modifier.align(Alignment.CenterHorizontally).padding(top = 4.dp)) { feedback = true }
        }
    }
}

/// 编辑: a computer's name on this phone, its own display settings, and per-item Follow / Custom overrides.
@Composable
internal fun ComputerEditPage(model: AppModel, c: Computer, close: () -> Unit) {
    val prefs = LocalContext.current.getSharedPreferences("anyremote", android.content.Context.MODE_PRIVATE)
    val own = remember { model.prefsOf(c.id) }
    val gControl = remember { ControlMode.loadDesktop(prefs) }
    val gJoystickAction = remember { JoystickAction.load(prefs) }
    val gLeftStickKeys = remember { LeftStickKeys.load(prefs) }
    val gJoystickSpeed = remember { JoystickSpeed.load(prefs) }
    val gQuality = remember { StreamQuality.of(prefs.getString(StreamQuality.KEY, null)) }
    val gSound = remember { prefs.getBoolean("remoteSound", true) }
    val gPrivacy = remember { prefs.getBoolean("desktopPrivacy", true) }
    val gClipboard = remember { prefs.getBoolean("clipboardSync", true) }

    val was = remember {
        ComputerEdit(
            name = c.name,
            mode = PortraitMode.desktop(own.mode),
            size = ScreenSize.of(own.size),
            turned = own.turned == true,
            way = ConnectWay.of(own.way),
            controlMode = ControlMode.of(own.controlMode),
            joystickAction = own.joystickAction?.let { JoystickAction.of(it) },
            leftStickKeys = own.leftStickKeys?.let { LeftStickKeys.of(it) },
            joystickSpeed = own.joystickSpeed?.let { JoystickSpeed.of(it) },
            quality = own.quality?.let { StreamQuality.of(it) },
            sound = own.sound,
            privacy = own.privacy,
            clipboard = own.clipboard,
        )
    }
    var e by remember { mutableStateOf(was) }
    var showing by remember { mutableStateOf(false) }
    var ways by remember { mutableStateOf(false) }
    var password by remember { mutableStateOf(false) }
    val effControl = e.controlMode ?: gControl
    val effAction = e.joystickAction ?: gJoystickAction
    // From the latest: the connection may have changed something of this computer's meanwhile.
    val save = {
        model.setPrefs(c.id, e.applied(model.prefsOf(c.id), was))
        close()
    }
    SubPage("编辑电脑", close, back = "取消", action = { TextButton(onClick = save) { Text("保存", fontWeight = FontWeight.SemiBold) } }) {
        item {
            Column(horizontalAlignment = Alignment.CenterHorizontally, modifier = Modifier.fillMaxWidth().padding(top = 8.dp, bottom = 20.dp)) {
                Icon(Icons.Outlined.Laptop, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(56.dp))
                Text(e.name.ifBlank { c.name }, style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.SemiBold)
                Small(if (model.connection.connected && model.connection.host.hostId == c.id) "已连接 · " + model.route() else c.reachText)
            }
        }
        item {
            Group("") {
                OutlinedTextField(
                    e.name, { e = e.copy(name = it) }, label = { Text("名称") }, singleLine = true,
                    modifier = Modifier.fillMaxWidth().padding(16.dp),
                )
            }
            Note("留空则使用电脑主机名")
        }
        item {
            Group("") {
                Box {
                    IconRow(Icons.Outlined.Lan, "连接方式", value = e.way.title) { ways = true }
                    DropdownMenu(ways, { ways = false }) {
                        ConnectWay.entries.forEach { w ->
                            DropdownMenuItem(
                                text = { Text(w.title) }, trailingIcon = { if (w == e.way) Icon(Icons.Filled.Check, null) },
                                onClick = { e = e.copy(way = w); ways = false },
                            )
                        }
                    }
                }
                Divider(56.dp)
                val modeSummary = if (e.mode == PortraitMode.CUSTOM) "${e.mode.title} · ${e.size.title}" else e.mode.title
                IconRow(Icons.Outlined.StayCurrentPortrait, "显示方式", value = modeSummary) { showing = true }
            }
            Note("名称、连接方式与显示方式仅属于这台电脑，不跟随全局设置。")
        }
        item {
            val count = e.overrideCount
            val header = if (count > 0) say("操作与画面（已自定义 $count 项）", "Controls & display ($count custom)")
            else say("操作与画面（全部跟随全局）", "Controls & display (following global)")
            Group(header) {
                OverrideRow(
                    label = say("操作方式", "Control mode"),
                    isCustom = e.controlMode != null,
                    globalSummary = gControl.title,
                    onModeChange = { custom -> e = e.copy(controlMode = if (custom) gControl else null) },
                ) {
                    OverrideOptionChips(ControlMode.entries, e.controlMode ?: gControl, { it.title }) {
                        e = e.copy(controlMode = it)
                    }
                }
                if (effControl == ControlMode.JOYSTICK) {
                    Divider()
                    OverrideRow(
                        label = say("摇杆布局", "Joystick layout"),
                        isCustom = e.joystickAction != null,
                        globalSummary = gJoystickAction.title,
                        onModeChange = { custom -> e = e.copy(joystickAction = if (custom) gJoystickAction else null) },
                    ) {
                        OverrideOptionChips(JoystickAction.entries, e.joystickAction ?: gJoystickAction, { it.title }) {
                            e = e.copy(joystickAction = it)
                        }
                    }
                    if (effAction == JoystickAction.DUAL) {
                        Divider()
                        OverrideRow(
                            label = say("左摇杆按键", "Left stick keys"),
                            isCustom = e.leftStickKeys != null,
                            globalSummary = gLeftStickKeys.title,
                            onModeChange = { custom -> e = e.copy(leftStickKeys = if (custom) gLeftStickKeys else null) },
                        ) {
                            OverrideOptionChips(LeftStickKeys.entries, e.leftStickKeys ?: gLeftStickKeys, { it.title }) {
                                e = e.copy(leftStickKeys = it)
                            }
                        }
                    }
                    if (effAction.hasRightStick) {
                        Divider()
                        OverrideRow(
                            label = say("指针速度", "Pointer speed"),
                            isCustom = e.joystickSpeed != null,
                            globalSummary = gJoystickSpeed.title,
                            onModeChange = { custom -> e = e.copy(joystickSpeed = if (custom) gJoystickSpeed else null) },
                        ) {
                            OverrideOptionChips(JoystickSpeed.entries, e.joystickSpeed ?: gJoystickSpeed, { it.title }) {
                                e = e.copy(joystickSpeed = it)
                            }
                        }
                    }
                }
                Divider()
                OverrideRow(
                    label = say("画质", "Quality"),
                    isCustom = e.quality != null,
                    globalSummary = gQuality.title,
                    onModeChange = { custom -> e = e.copy(quality = if (custom) gQuality else null) },
                ) {
                    OverrideOptionChips(StreamQuality.entries, e.quality ?: gQuality, { it.title }) {
                        e = e.copy(quality = it)
                    }
                }
                Divider()
                OverrideRow(
                    label = say("播放电脑音频", "Play computer audio"),
                    isCustom = e.sound != null,
                    globalSummary = if (gSound) say("开启", "On") else say("关闭", "Off"),
                    onModeChange = { custom -> e = e.copy(sound = if (custom) gSound else null) },
                ) {
                    OverrideBoolSwitch(e.sound ?: gSound) { e = e.copy(sound = it) }
                }
                Divider()
                OverrideRow(
                    label = say("隐私屏保", "Privacy screen"),
                    detail = say("Windows 请在远程桌面的「更多」中单独开启", "On Windows, enable this from More in each desktop session."),
                    isCustom = e.privacy != null,
                    globalSummary = if (gPrivacy) say("开启", "On") else say("关闭", "Off"),
                    onModeChange = { custom -> e = e.copy(privacy = if (custom) gPrivacy else null) },
                ) {
                    OverrideBoolSwitch(e.privacy ?: gPrivacy) { e = e.copy(privacy = it) }
                }
                Divider()
                OverrideRow(
                    label = say("剪贴板同步", "Clipboard sync"),
                    isCustom = e.clipboard != null,
                    globalSummary = if (gClipboard) say("开启", "On") else say("关闭", "Off"),
                    onModeChange = { custom -> e = e.copy(clipboard = if (custom) gClipboard else null) },
                ) {
                    OverrideBoolSwitch(e.clipboard ?: gClipboard) { e = e.copy(clipboard = it) }
                }
                if (count > 0) {
                    Divider()
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        modifier = Modifier.fillMaxWidth().clickable { e = e.clearOverrides() }.padding(horizontal = 16.dp, vertical = 14.dp),
                    ) {
                        Text(say("全部恢复跟随全局", "Reset all to follow global"), color = MaterialTheme.colorScheme.error, fontWeight = FontWeight.Medium)
                    }
                }
            }
        }
        if (c.saved != null) item {
            val saved = remember(password, model.unlock.settings) { model.unlock.entries().any { it.hostId == c.id && it.saved } }
            Group("锁屏时") { IconRow(Icons.Outlined.Lock, "开机密码", value = if (saved) "已保存" else "未保存") { password = true } }
        }
    }
    if (showing) DisplayModePage(e, e.name.ifBlank { c.name }, { e = it }) { showing = false }
    if (password) UnlockPasswordDialog(model, c.id, save) { password = false }
}

@Composable
private fun OverrideRow(
    label: String,
    detail: String? = null,
    isCustom: Boolean,
    globalSummary: String,
    onModeChange: (Boolean) -> Unit,
    customContent: @Composable () -> Unit,
) {
    Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 12.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth()) {
            Column(Modifier.weight(1f)) {
                Text(label, style = MaterialTheme.typography.bodyLarge)
                if (detail != null) {
                    Text(detail, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
            Spacer(Modifier.width(8.dp))
            Surface(
                shape = RoundedCornerShape(10.dp),
                color = MaterialTheme.colorScheme.surfaceContainerHighest,
            ) {
                Row(Modifier.padding(2.dp)) {
                    listOf(false to say("跟随", "Follow"), true to say("自定义", "Custom")).forEach { (custom, title) ->
                        val active = isCustom == custom
                        Surface(
                            shape = RoundedCornerShape(8.dp),
                            color = if (active) MaterialTheme.colorScheme.primary else Color.Transparent,
                            modifier = Modifier.clickable { onModeChange(custom) },
                        ) {
                            Text(
                                title,
                                modifier = Modifier.padding(horizontal = 10.dp, vertical = 4.dp),
                                style = MaterialTheme.typography.labelMedium,
                                color = if (active) MaterialTheme.colorScheme.onPrimary else MaterialTheme.colorScheme.onSurfaceVariant,
                            )
                        }
                    }
                }
            }
        }
        Spacer(Modifier.height(6.dp))
        if (isCustom) {
            customContent()
        } else {
            Text(
                say("全局：$globalSummary", "Global: $globalSummary"),
                style = MaterialTheme.typography.bodySmall,
                color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
    }
}

@Composable
private fun <T> OverrideOptionChips(options: List<T>, selected: T, title: (T) -> String, onPick: (T) -> Unit) {
    Row(horizontalArrangement = Arrangement.spacedBy(8.dp), modifier = Modifier.fillMaxWidth()) {
        options.forEach { item ->
            val on = item == selected
            Surface(
                shape = RoundedCornerShape(10.dp),
                color = if (on) MaterialTheme.colorScheme.primaryContainer else MaterialTheme.colorScheme.surfaceContainerHighest,
                modifier = Modifier.weight(1f).clickable { onPick(item) },
            ) {
                Text(
                    title(item),
                    modifier = Modifier.padding(vertical = 8.dp),
                    textAlign = TextAlign.Center,
                    style = MaterialTheme.typography.labelLarge,
                    color = if (on) MaterialTheme.colorScheme.onPrimaryContainer else MaterialTheme.colorScheme.onSurfaceVariant,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis,
                )
            }
        }
    }
}

@Composable
private fun OverrideBoolSwitch(value: Boolean, onChange: (Boolean) -> Unit) {
    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth()) {
        Text(
            if (value) say("已开启", "Enabled") else say("已关闭", "Disabled"),
            style = MaterialTheme.typography.bodyMedium,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.weight(1f),
        )
        Switch(checked = value, onCheckedChange = onChange)
    }
}

/// What 编辑 shows of a computer. Nullable fields follow global defaults when null.
internal data class ComputerEdit(
    val name: String,
    val mode: PortraitMode,
    val quality: StreamQuality? = null,
    val sound: Boolean? = null,
    val privacy: Boolean? = null,
    val turned: Boolean = false,
    val way: ConnectWay = ConnectWay.AUTO,
    val clipboard: Boolean? = null,
    val size: ScreenSize = ScreenSize.STANDARD,
    val controlMode: ControlMode? = null,
    val joystickAction: JoystickAction? = null,
    val leftStickKeys: LeftStickKeys? = null,
    val joystickSpeed: JoystickSpeed? = null,
) {
    val overrideCount: Int
        get() = listOf(controlMode, joystickAction, leftStickKeys, joystickSpeed, quality, sound, privacy, clipboard).count { it != null }

    fun clearOverrides(): ComputerEdit = copy(
        controlMode = null,
        joystickAction = null,
        leftStickKeys = null,
        joystickSpeed = null,
        quality = null,
        sound = null,
        privacy = null,
        clipboard = null,
    )

    /// The computer's settings with what was changed since was.
    fun applied(to: ComputerPrefs, was: ComputerEdit): ComputerPrefs {
        var p = to
        if (name.trim() != was.name) p = p.copy(name = name.trim().ifEmpty { null })
        if (way != was.way) p = p.copy(way = way.id.ifEmpty { null })
        if (mode != was.mode) p = p.copy(mode = mode.name, windowMode = mode.name) // for its desktop and its windows
        if (size != was.size) p = p.copy(size = size.saved)
        if (turned != was.turned) p = p.copy(turned = turned)
        if (controlMode != was.controlMode) p = p.copy(controlMode = controlMode?.id)
        if (joystickAction != was.joystickAction) p = p.copy(joystickAction = joystickAction?.id)
        if (leftStickKeys != was.leftStickKeys) p = p.copy(leftStickKeys = leftStickKeys?.id)
        if (joystickSpeed != was.joystickSpeed) p = p.copy(joystickSpeed = joystickSpeed?.id)
        if (quality != was.quality) p = p.copy(quality = quality?.id)
        if (sound != was.sound) p = p.copy(sound = sound)
        if (privacy != was.privacy) p = p.copy(privacy = privacy)
        if (clipboard != was.clipboard) p = p.copy(clipboard = clipboard)
        return p
    }
}

/// 编辑 › 显示方式: how the computer fits the phone, each way with what it does; and 显示方向.
@Composable
private fun DisplayModePage(e: ComputerEdit, name: String, change: (ComputerEdit) -> Unit, close: () -> Unit) {
    var typingSize by remember { mutableStateOf(false) }
    SubPage("显示方式", close) {
        item {
            Group("") {
                PortraitMode.entries.forEachIndexed { i, m ->
                    if (i > 0) Divider()
                    PickRow(m.title, m.detail(true), e.mode == m, { ModePicture(m) }) { change(e.copy(mode = m)) }
                }
            }
            Note("只对「$name」有效。自定义分辨率在 macOS、Windows 与 Linux 整屏模式下生效。")
        }
        if (e.mode == PortraitMode.CUSTOM) item {
            val other = e.size !in ScreenSize.COMMON
            Group("分辨率") {
                ScreenSize.COMMON.forEachIndexed { i, s ->
                    if (i > 0) Divider()
                    PickRow(s.title, null, e.size == s, null) { change(e.copy(size = s)) }
                }
                Divider()
                PickRow(if (other) "其他（${e.size.title}）" else "其他…", null, other, null) { typingSize = true }
            }
        }
        item {
            Group("显示方向") { SwitchRow("横屏显示", "将画面旋转 90°", e.turned, Icons.Outlined.ScreenRotation) { change(e.copy(turned = it)) } }
        }
    }
    if (typingSize) SizeDialog(e.size, { typingSize = false }) { typingSize = false; change(e.copy(size = it)) }
}

/// A way for the picture to lie, drawn: a small phone, and what of the computer is on it.
@Composable
private fun ModePicture(m: PortraitMode) {
    val frame = MaterialTheme.colorScheme.onSurfaceVariant
    val fill = MaterialTheme.colorScheme.primary
    Canvas(Modifier.size(36.dp, 64.dp)) {
        val u = size.width / 36
        fun box(x: Float, y: Float, w: Float, h: Float) = drawRoundRect(fill, Offset(x * u, y * u), Size(w * u, h * u), CornerRadius(3 * u))
        drawRoundRect(frame, Offset(1.5f * u, 1.5f * u), Size(33 * u, 61 * u), CornerRadius(6 * u), Stroke(2 * u))
        when (m) {
            PortraitMode.REFLOW -> box(5f, 5f, 26f, 54f)
            PortraitMode.FIT_WIDTH, PortraitMode.CUSTOM -> box(5f, 23f, 26f, 18f)
        }
    }
}

@Composable
private fun PickRow(title: String, sub: String?, on: Boolean, picture: (@Composable () -> Unit)? = null, pick: () -> Unit) = Row(
    verticalAlignment = Alignment.CenterVertically,
    modifier = Modifier.fillMaxWidth().clickable(role = Role.RadioButton, onClick = pick).padding(horizontal = 16.dp, vertical = 12.dp),
) {
    if (picture != null) {
        picture()
        Spacer(Modifier.width(16.dp))
    }
    Column(Modifier.weight(1f)) {
        Text(title)
        if (sub != null) Small(sub)
    }
    if (on) Icon(Icons.Filled.Check, "已选", tint = MaterialTheme.colorScheme.primary)
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun AutoDiscoverySheet(
    model: AppModel, query: String,
    ignoredMap: Map<String, String>,
    onIgnore: (String, String) -> Unit,
    onRestore: (String) -> Unit,
    onRestoreAll: () -> Unit,
    onDismiss: () -> Unit,
) {
    val nearbyAll = model.computers.second.filter { it.found }
    val computers = nearbyAll.filter { ignoredMap[it.id] == null && it.name.contains(query, true) }
    val servers = model.foundServers.filter { ignoredMap[serverIgnoreKey(it)] == null && it.name.contains(query, true) }
    val ignoredItems = ignoredMap.entries.sortedBy { it.value.lowercase() }
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)

    LaunchedEffect(Unit) { model.refreshComputers() }

    ModalBottomSheet(onDismissRequest = onDismiss, sheetState = sheetState) {
        Column(
            Modifier
                .fillMaxWidth()
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 20.dp)
                .navigationBarsPadding()
                .padding(bottom = 20.dp),
        ) {
            Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(bottom = 12.dp)) {
                Text(say("发现新设备", "Discover new devices"), style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.SemiBold, modifier = Modifier.weight(1f))
                TextButton(onClick = onDismiss) { Text(say("完成", "Done")) }
            }

            if (computers.isNotEmpty() || servers.isNotEmpty()) {
                Text(say("附近设备", "Nearby devices"), style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(bottom = 6.dp))
            }
            Surface(shape = RoundedCornerShape(14.dp), color = MaterialTheme.colorScheme.surfaceContainerHighest.copy(alpha = 0.5f), modifier = Modifier.fillMaxWidth().padding(bottom = 12.dp)) {
                Column {
                    computers.forEachIndexed { i, comp ->
                        if (i > 0) HorizontalDivider(Modifier.padding(start = 52.dp), color = MaterialTheme.colorScheme.outlineVariant)
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            modifier = Modifier.fillMaxWidth().clickable { onRestore(comp.id); onDismiss(); model.switchTo(comp) }.padding(horizontal = 14.dp, vertical = 10.dp),
                        ) {
                            Icon(
                                if (comp.nearby?.hasGui == false) Icons.Outlined.Terminal else Icons.Outlined.Laptop,
                                null,
                                tint = MaterialTheme.colorScheme.primary,
                                modifier = Modifier.size(22.dp),
                            )
                            Spacer(Modifier.width(12.dp))
                            Column(Modifier.weight(1f)) {
                                Text(comp.name, style = MaterialTheme.typography.bodyLarge, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                Text(
                                    if (comp.nearby?.hasGui == false) say("SnowRemote · 仅终端", "SnowRemote · Terminal only") else if (comp.reach == Computer.Reach.LAN) say("SnowRemote · 局域网", "SnowRemote · Local network") else "SnowRemote · ${comp.reachText}",
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                            Spacer(Modifier.width(4.dp))
                            IconButton(onClick = { onIgnore(comp.id, comp.name.ifEmpty { "电脑" }) }) {
                                Icon(Icons.Outlined.VisibilityOff, say("忽略", "Ignore"), tint = MaterialTheme.colorScheme.onSurfaceVariant)
                            }
                            FilledTonalButton(onClick = { onRestore(comp.id); onDismiss(); model.switchTo(comp) }) { Text(say("连接", "Connect")) }
                        }
                    }
                    servers.forEachIndexed { i, srv ->
                        if (computers.isNotEmpty() || i > 0) HorizontalDivider(Modifier.padding(start = 52.dp), color = MaterialTheme.colorScheme.outlineVariant)
                        val isVnc = srv.way == ConnectWay.VNC
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            modifier = Modifier.fillMaxWidth().clickable { onRestore(serverIgnoreKey(srv)); onDismiss(); model.add(srv) }.padding(horizontal = 14.dp, vertical = 10.dp),
                        ) {
                            Icon(
                                if (isVnc) Icons.Outlined.DesktopWindows else Icons.Outlined.Terminal,
                                null,
                                tint = MaterialTheme.colorScheme.primary,
                                modifier = Modifier.size(22.dp),
                            )
                            Spacer(Modifier.width(12.dp))
                            Column(Modifier.weight(1f)) {
                                Text(srv.name, style = MaterialTheme.typography.bodyLarge, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                val hostText = srv.addrs.firstOrNull().orEmpty()
                                Text(
                                    (if (isVnc) "屏幕共享 · VNC" else "SSH") + if (hostText.isNotEmpty()) " · $hostText" else "",
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis,
                                )
                            }
                            Spacer(Modifier.width(4.dp))
                            IconButton(onClick = { onIgnore(serverIgnoreKey(srv), srv.name) }) {
                                Icon(Icons.Outlined.VisibilityOff, say("忽略", "Ignore"), tint = MaterialTheme.colorScheme.onSurfaceVariant)
                            }
                            FilledTonalButton(onClick = { onRestore(serverIgnoreKey(srv)); onDismiss(); model.add(srv) }) { Text(say("添加", "Add")) }
                        }
                    }
                    if (computers.isNotEmpty() || servers.isNotEmpty()) {
                        HorizontalDivider(Modifier.padding(start = 14.dp), color = MaterialTheme.colorScheme.outlineVariant)
                    }
                    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 12.dp)) {
                        CircularProgressIndicator(Modifier.size(14.dp), strokeWidth = 1.8.dp)
                        Spacer(Modifier.width(10.dp))
                        Text(
                            if (computers.isEmpty() && servers.isEmpty()) say("正在发现同一网络下的新设备…", "Looking for devices on this network…") else say("正在继续扫描附近新设备…", "Looking for more devices…"),
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                }
            }
            if (computers.isEmpty() && servers.isEmpty()) {
                Text(
                    say("确保电脑已在 snowremote.com 下载并打开 SnowRemote，且处于同一 Wi-Fi。", "Open SnowRemote from snowremote.com on a computer on the same Wi-Fi."),
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.padding(start = 4.dp, end = 4.dp, bottom = 12.dp),
                )
            }

            if (ignoredItems.isNotEmpty()) {
                Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(top = 6.dp, bottom = 6.dp)) {
                    Text(say("已忽略", "Ignored"), style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.weight(1f))
                    if (ignoredItems.size > 1) {
                        TextButton(onClick = onRestoreAll) { Text(say("全部恢复", "Restore all")) }
                    }
                }
                Surface(shape = RoundedCornerShape(14.dp), color = MaterialTheme.colorScheme.surfaceContainerHighest.copy(alpha = 0.5f), modifier = Modifier.fillMaxWidth()) {
                    Column {
                        ignoredItems.forEachIndexed { i, (key, name) ->
                            if (i > 0) HorizontalDivider(Modifier.padding(start = 52.dp), color = MaterialTheme.colorScheme.outlineVariant)
                            val liveComp = nearbyAll.firstOrNull { it.id == key }
                            Row(
                                verticalAlignment = Alignment.CenterVertically,
                                modifier = Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 10.dp),
                            ) {
                                Icon(Icons.Outlined.VisibilityOff, null, tint = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.size(20.dp))
                                Spacer(Modifier.width(12.dp))
                                Column(Modifier.weight(1f)) {
                                    Text(liveComp?.name ?: name, style = MaterialTheme.typography.bodyLarge, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                    Text(if (liveComp != null) say("已忽略 · 当前在线", "Ignored · Online") else say("已忽略", "Ignored"), style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                }
                                TextButton(onClick = { onRestore(key) }) { Text(say("恢复", "Restore")) }
                            }
                        }
                    }
                }
            }
        }
    }
}

