package com.anyremote.app.ui

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.BorderStroke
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
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.changedToUp
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.layout.LayoutCoordinates
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.platform.LocalContext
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
import com.anyremote.app.core.ListSort
import com.anyremote.app.core.PowerAction
import com.anyremote.app.core.cardsPlaced
import com.anyremote.app.core.chat
import com.anyremote.app.core.tools
import com.anyremote.app.stream.PortraitMode
import com.anyremote.app.stream.ScreenSize
import com.anyremote.app.stream.SizeDialog
import com.anyremote.app.stream.QualityMenu
import com.anyremote.app.stream.StreamQuality
import com.anyremote.app.stream.sound
import com.anyremote.app.stream.streamEvents
import com.anyremote.app.core.say

enum class DeviceGroupBy(val raw: String, val title: String) {
    CUSTOM("custom", "我的分组"),
    PROTO("proto", "按连接方式"),
    NETWORK("network", "按网络");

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
fun DevicesScreen(model: AppModel, arranging: Boolean, arrange: (Boolean) -> Unit) {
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
    var pairing by remember { mutableStateOf(false) }
    var newGroup by remember { mutableStateOf(false) }
    // 编辑: computers are dragged by their handles to another place or group, and ticked to be moved or
    // deleted together; 完成 puts the cards back.
    var ticked by remember { mutableStateOf(emptySet<String>()) }
    val (mine, nearbyOnly) = model.computers
    val all = mine
    val hasAuto = nearbyOnly.any { it.found && ignoredMap[it.id] == null } || model.foundServers.any { ignoredMap[serverIgnoreKey(it)] == null }
    val picked = if (arranging) all.filter { it.id in ticked } else emptyList()
    val done = { arrange(false); ticked = emptySet() }
    BackHandler(arranging) { done() }
    DisposableEffect(Unit) { onDispose { arrange(false) } }
    val bar = rememberPageBar()
    PullToRefresh(model) {
        Scaffold(
            topBar = {
                if (!arranging) TabTopBar(say("电脑", "Computers"), bar, "搜索电脑或服务器", sorts = false) {
                    // Grouping mode, new group, & multi-select/reorder in one clean menu, matching iOS.
                    if (all.isNotEmpty() || model.ssh.hosts.isNotEmpty() || model.computerGroups.isNotEmpty() || hasAuto) {
                        Box {
                            var menu by remember { mutableStateOf(false) }
                            IconButton(onClick = { menu = true }) { Icon(Icons.Filled.Checklist, "分组和排序") }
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
                                    text = { Text("新建分组") },
                                    leadingIcon = { Icon(Icons.Outlined.Folder, null) },
                                    onClick = { menu = false; newGroup = true },
                                )
                                if (all.isNotEmpty() || model.computerGroups.isNotEmpty()) {
                                    DropdownMenuItem(
                                        text = { Text("排序和多选") },
                                        leadingIcon = { Icon(Icons.Filled.Checklist, null) },
                                        onClick = { menu = false; arrange(true) },
                                    )
                                }
                            }
                        }
                    }
                    Box {
                        var plus by remember { mutableStateOf(false) }
                        IconButton(onClick = { plus = true }) { Icon(Icons.Filled.Add, "添加设备") }
                        DropdownMenu(expanded = plus, onDismissRequest = { plus = false }) {
                            DropdownMenuItem(
                                text = { Text(say("发现新设备", "Discover new devices")) },
                                leadingIcon = { Icon(Icons.Outlined.WifiTethering, null) },
                                onClick = { plus = false; showingDiscovery = true },
                            )
                            DropdownMenuItem(
                                text = { Text(say("关联设备", "Pair device")) },
                                leadingIcon = { Icon(Icons.Outlined.Devices, null) },
                                onClick = { plus = false; pairing = true },
                            )
                            DropdownMenuItem(
                                text = { Text(say("手动添加", "Add manually")) },
                                leadingIcon = { Icon(Icons.Outlined.Laptop, null) },
                                onClick = { plus = false; adding = true },
                            )
                        }
                    }
                } else CenterAlignedTopAppBar(
                    title = { Text(if (picked.isEmpty()) "管理电脑" else "已选 ${picked.size} 台") },
                    navigationIcon = {
                        val every = all.isNotEmpty() && picked.size == all.size
                        TextButton(onClick = { ticked = if (every) emptySet() else all.map { it.id }.toSet() }) { Text(if (every) "全不选" else "全选") }
                    },
                    actions = {
                        TextButton(onClick = done) { Text("完成", fontWeight = FontWeight.SemiBold) }
                    },
                )
            },
            bottomBar = { if (arranging) ArrangeBar(model, picked) { ticked = emptySet() } },
        ) { inner ->
            // Computers are looked for all along; pulling the list down looks afresh.
            // The bottom one only for 编辑's bar: the tabs have made room for themselves.
            Box(Modifier.padding(top = inner.calculateTopPadding(), bottom = if (arranging) inner.calculateBottomPadding() else 0.dp).fillMaxSize()) {
                ComputerList(
                    model, query = bar.q, servers = true, arranging = arranging, ticked = ticked, groupBy = groupBy,
                    ignoredMap = ignoredMap, onUpdateIgnored = ::updateIgnored,
                ) { ticked = if (it in ticked) ticked - it else ticked + it }
            }
        }
    }
    if (pairing) {
        val close = { pairing = false }
        androidx.compose.ui.window.Dialog(onDismissRequest = close, properties = androidx.compose.ui.window.DialogProperties(usePlatformDefaultWidth = false)) { PairScreen(model, close) }
    }
    if (showingDiscovery) {
        AutoDiscoverySheet(
            model = model,
            ignoredMap = ignoredMap,
            onRestore = { key -> updateIgnored(ignoredMap - key) },
            onRestoreAll = { updateIgnored(emptyMap()) },
            onDismiss = { showingDiscovery = false },
        )
    }
    if (adding) SshHostSheet(model, null, showNearby = false, title = "手动添加") { adding = false }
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
private fun ArrangeBar(model: AppModel, picked: List<Computer>, clear: () -> Unit) {
    var groups by remember { mutableStateOf(false) }
    var deleting by remember { mutableStateOf(false) }
    val plan = DeletePlan(picked, currentComputer(model), if (deleting) model.unlock.savedIds else emptySet())
    var prompt by remember { mutableStateOf<GroupPrompt?>(null) }
    prompt?.let { p -> GroupNameDialog(p, { prompt = null }) { model.addGroup(it, p.computers); clear() } }
    if (deleting) AlertDialog(
        onDismissRequest = { deleting = false },
        title = { Text(plan.title) },
        text = { Text(plan.note) },
        confirmButton = {
            if (plan.computers.isNotEmpty()) TextButton(onClick = { deleting = false; plan.computers.forEach { model.removeLinkedDevice(it.id) }; clear() }) { Text("删除", color = MaterialTheme.colorScheme.error) }
        },
        dismissButton = { TextButton(onClick = { deleting = false }) { Text(if (plan.computers.isEmpty()) "好" else "取消") } },
    )
    Row(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        Box(Modifier.weight(1f)) {
            FilledTonalButton(enabled = picked.isNotEmpty(), onClick = { groups = true }, modifier = Modifier.fillMaxWidth().height(50.dp)) { Text("移到分组") }
            GroupMenu(model, picked.map { it.id }, groups, { groups = false }, { prompt = it }, clear)
        }
        FilledTonalButton(enabled = picked.isNotEmpty(), onClick = { deleting = true }, modifier = Modifier.weight(1f).height(50.dp)) {
            Text("删除", color = if (picked.isNotEmpty()) MaterialTheme.colorScheme.error else Color.Unspecified)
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
            dismissButton = { TextButton(onClick = { deletingServer = null }) { Text("取消") } },
        )
    }
    Column(
        modifier
            .fillMaxSize()
            .verticalScroll(rememberScrollState())
            .padding(horizontal = 16.dp, vertical = 8.dp),
    ) {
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
            var autoOpen by remember { mutableStateOf(true) }
            if (!arranging && autoCount > 0) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    modifier = Modifier
                        .fillMaxWidth()
                        .clip(RoundedCornerShape(8.dp))
                        .clickable { autoOpen = !autoOpen }
                        .padding(start = 8.dp, end = 8.dp, top = 8.dp, bottom = 6.dp),
                ) {
                    Text(
                        "${say("发现新设备", "New devices")} $autoCount",
                        style = MaterialTheme.typography.labelLarge,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.weight(1f),
                    )
                    Icon(
                        if (autoOpen) Icons.Filled.KeyboardArrowDown else Icons.AutoMirrored.Filled.KeyboardArrowRight,
                        if (autoOpen) "收起" else "展开",
                        tint = MaterialTheme.colorScheme.onSurfaceVariant,
                    )
                }
                if (autoOpen || query.isNotEmpty()) {
                    var selectedFailure by remember { mutableStateOf<Pair<Computer, ConnectFailure>?>(null) }
                    selectedFailure?.let { (comp, f) ->
                        FailureSheet(model, comp.name, f, { selectedFailure = null }) { model.switchTo(comp) }
                    }
                    autoComputers.forEach { comp ->
                        androidx.compose.runtime.key("auto-pc-${comp.id}") {
                            val isConnecting = comp.id == currentId && c.connecting
                            val fail = model.failure(comp)
                            val isServer = comp.nearby?.hasGui == false
                            var rowMenu by remember { mutableStateOf(false) }
                            DeviceCard {
                                Box {
                                    Row(
                                        verticalAlignment = Alignment.CenterVertically,
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .tapOrHold(
                                                onTap = { if (!isConnecting) { if (fail != null) selectedFailure = comp to fail else model.switchTo(comp) } },
                                                onMenu = { rowMenu = true },
                                            )
                                            .padding(start = 16.dp, end = 6.dp, top = 10.dp, bottom = 10.dp),
                                    ) {
                                        Icon(
                                            if (isServer) Icons.Outlined.Terminal else Icons.Outlined.Laptop,
                                            null,
                                            tint = MaterialTheme.colorScheme.primary,
                                            modifier = Modifier.size(26.dp),
                                        )
                                        Spacer(Modifier.width(14.dp))
                                        Column(Modifier.weight(1f)) {
                                            Text(comp.name.ifEmpty { "电脑" }, style = MaterialTheme.typography.bodyLarge, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                            Text(
                                                when {
                                                    isConnecting -> "正在连接…"
                                                    fail != null -> fail.label
                                                    isServer -> "仅终端 · ${comp.reachText}"
                                                    else -> comp.reachText
                                                },
                                                style = MaterialTheme.typography.bodySmall,
                                                color = if (fail != null) Color(0xFFFF9500) else MaterialTheme.colorScheme.onSurfaceVariant,
                                                maxLines = 1,
                                                overflow = TextOverflow.Ellipsis,
                                            )
                                        }
                                        Spacer(Modifier.width(8.dp))
                                        if (isConnecting) {
                                            CircularProgressIndicator(Modifier.padding(end = 10.dp).size(20.dp), strokeWidth = 2.dp)
                                        } else {
                                            FilledTonalButton(
                                                onClick = { if (fail != null) selectedFailure = comp to fail else model.switchTo(comp) },
                                                shape = RoundedCornerShape(999.dp),
                                                contentPadding = PaddingValues(horizontal = 14.dp, vertical = 6.dp),
                                            ) { Text("连接", style = MaterialTheme.typography.labelLarge) }
                                            IconButton(onClick = { rowMenu = true }) {
                                                Icon(Icons.Outlined.MoreHoriz, "${comp.name} 的更多操作", tint = MaterialTheme.colorScheme.onSurfaceVariant)
                                            }
                                        }
                                    }
                                    DropdownMenu(expanded = rowMenu, onDismissRequest = { rowMenu = false }) {
                                        DropdownMenuItem(text = { Text("连接") }, onClick = { rowMenu = false; if (fail != null) selectedFailure = comp to fail else model.switchTo(comp) })
                                        DropdownMenuItem(
                                            text = { Text("忽略") },
                                            leadingIcon = { Icon(Icons.Outlined.VisibilityOff, null) },
                                            onClick = { rowMenu = false; onUpdateIgnored(ignoredMap + (comp.id to comp.name.ifEmpty { "电脑" })) },
                                        )
                                    }
                                }
                            }
                        }
                    }
                    autoServers.forEach { s ->
                        androidx.compose.runtime.key("auto-srv-${s.name}-${s.way}") {
                            val isVnc = s.way == ConnectWay.VNC
                            var rowMenu by remember { mutableStateOf(false) }
                            val igKey = serverIgnoreKey(s)
                            DeviceCard {
                                Box {
                                    Row(
                                        verticalAlignment = Alignment.CenterVertically,
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .tapOrHold(onTap = { model.add(s) }, onMenu = { rowMenu = true })
                                            .padding(start = 16.dp, end = 6.dp, top = 10.dp, bottom = 10.dp),
                                    ) {
                                        Icon(
                                            if (isVnc) Icons.Outlined.DesktopWindows else Icons.Outlined.Terminal,
                                            null,
                                            tint = MaterialTheme.colorScheme.primary,
                                            modifier = Modifier.size(26.dp),
                                        )
                                        Spacer(Modifier.width(14.dp))
                                        Column(Modifier.weight(1f)) {
                                            Text(s.name, style = MaterialTheme.typography.bodyLarge, fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
                                            Text(if (isVnc) "屏幕共享" else "SSH", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                        }
                                        Spacer(Modifier.width(8.dp))
                                        FilledTonalButton(
                                            onClick = { model.add(s) },
                                            shape = RoundedCornerShape(999.dp),
                                            contentPadding = PaddingValues(horizontal = 14.dp, vertical = 6.dp),
                                        ) { Text("添加", style = MaterialTheme.typography.labelLarge) }
                                        IconButton(onClick = { rowMenu = true }) {
                                            Icon(Icons.Outlined.MoreHoriz, "${s.name} 的更多操作", tint = MaterialTheme.colorScheme.onSurfaceVariant)
                                        }
                                    }
                                    DropdownMenu(expanded = rowMenu, onDismissRequest = { rowMenu = false }) {
                                        DropdownMenuItem(text = { Text("添加") }, onClick = { rowMenu = false; model.add(s) })
                                        DropdownMenuItem(
                                            text = { Text("忽略") },
                                            leadingIcon = { Icon(Icons.Outlined.VisibilityOff, null) },
                                            onClick = { rowMenu = false; onUpdateIgnored(ignoredMap + (igKey to s.name)) },
                                        )
                                    }
                                }
                            }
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
            val shownNow by rememberUpdatedState(all)
            val haptic = LocalHapticFeedback.current
            val edit = { comp: Computer ->
                // One dialed by address, not in the list yet, has nothing to arrange.
                if (!arranging || comp in current) null else RowEdit(
                    comp.id in ticked, { tick(comp.id) },
                    Modifier.pointerInput(comp.id, arrange) {
                        detectDragGestures(
                            onDragStart = { arrange.by = 0f; arrange.id = comp.id; haptic.performHapticFeedback(HapticFeedbackType.LongPress) },
                            onDragEnd = {
                                arrange.target(model, shownNow)?.let { (g, after, _) ->
                                    val rows = (model.computerGroups.map<String, String?> { it } + listOf(null))
                                        .map { k -> k to shownNow.filter { model.groupOf[it.id] == k }.map { it.id } }
                                    model.arrange(cardsPlaced(rows, comp.id, g, after))
                                    model.setGroupOpen(g, true) // dropped into a folded one, it would be gone from sight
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
                DeviceCard { ComputerRow(model, comp, currentId, ask, edit(comp), all.count { it.name == comp.name } > 1) }
            }
            val serverCard = @Composable { h: com.anyremote.app.core.SshHost ->
                Box(if (!arranging) Modifier else Modifier.alpha(0.4f).pointerInput(Unit) {
                    awaitPointerEventScope { while (true) awaitPointerEvent(PointerEventPass.Initial).changes.forEach { if (it.changedToUp()) it.consume() } }
                }) {
                    DeviceCard { ServerRow(h, onOpen = { model.ssh.open(h) }, onEdit = { editingServer = h }, onDelete = { deletingServer = h }) }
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
                            if (count == 0 && (query.isNotEmpty() || g == null && !arranging && (model.computerGroups.isNotEmpty() || autoCount > 0))) continue
                            GroupSection(
                                model, g, rows, srvs, ask,
                                if (arranging) arrange.place("g:" + g.orEmpty()) else Modifier,
                                row = { Box(if (arranging) arrange.place("c:" + it.id).alpha(if (arrange.id == it.id) 0.3f else 1f) else Modifier) { row(it) } },
                                serverRow = serverCard,
                            )
                        }
                    }
                    val lifted = all.firstOrNull { it.id == arrange.id }
                    val from = arrange.frames["c:" + arrange.id]
                    if (lifted != null && from != null) {
                        arrange.target(model, all)?.let { (_, _, y) ->
                            Box(Modifier.offset { IntOffset(0, y.toInt() - 2.dp.roundToPx()) }.fillMaxWidth().height(4.dp).background(MaterialTheme.colorScheme.primary, CircleShape))
                        }
                        Surface(
                            shape = RoundedCornerShape(16.dp), shadowElevation = 8.dp, color = MaterialTheme.colorScheme.surfaceContainerHigh,
                            modifier = Modifier.offset { IntOffset(0, (from.top + arrange.by).toInt()) }.fillMaxWidth(),
                        ) { ComputerRow(model, lifted, currentId, ask, edit(lifted), all.count { it.name == lifted.name } > 1) }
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
                "没有找到「$query」", color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center,
                modifier = Modifier.fillMaxWidth().padding(vertical = 48.dp),
            )
            // A failure no row owns: its label, and the panel, as a card has them.
            model.unlistedFailure?.let { f ->
                Box(Modifier.clip(RoundedCornerShape(8.dp)).clickable { failure = f }.padding(horizontal = 8.dp, vertical = 12.dp)) { FailureLabel(f.label) }
            }
            if (!model.account.signedIn && !model.onSomeAccount && query.isEmpty()) {
                if (all.isEmpty() && autoCount == 0) {
                    Text("在电脑访问 snowremote.com 打开 SnowRemote，同一 Wi-Fi 下会自动出现。",
                        style = MaterialTheme.typography.bodyMedium, color = MaterialTheme.colorScheme.onSurfaceVariant,
                        modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp))
                }
                TextButton(enabled = !arranging, onClick = { model.openDevices() }, modifier = Modifier.align(Alignment.CenterHorizontally)) {
                    Text(say("登录账号，跨网直连同账号设备", "Sign in to connect your devices anywhere"))
                }
            }
            Spacer(Modifier.height(16.dp))
    }
}

@Composable
private fun DeviceCard(content: @Composable () -> Unit) {
    Surface(
        shape = RoundedCornerShape(16.dp),
        color = MaterialTheme.colorScheme.surfaceContainerLow,
        border = BorderStroke(0.5.dp, MaterialTheme.colorScheme.outlineVariant.copy(alpha = 0.55f)),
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
      Column(Modifier.fillMaxWidth().then(if (edit != null) Modifier.toggleable(edit.ticked, role = Role.Checkbox) { edit.toggle() } else Modifier.tapOrHold(onTap = { tap() }, onMenu = { menu = true }) { haptic.performHapticFeedback(HapticFeedbackType.LongPress) })) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            modifier = Modifier.fillMaxWidth(),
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
                val sub = when {
                    isCurrent && conn.approvalCode.isNotEmpty() -> "在电脑上点允许，核对数字 ${conn.approvalCode}"
                    isCurrent && conn.connecting -> model.connectingText
                    c.id in model.tools.waking && !isCurrent -> "正在唤醒…"
                    isCurrent -> model.route()
                    model.retainedHost(c.id) && (c.reach == Computer.Reach.OFFLINE || c.reach == Computer.Reach.LOOKING) -> say("已连接", "Connected")
                    else -> c.reachText
                }
                Row(verticalAlignment = Alignment.CenterVertically) {
                    if (isCurrent && conn.connecting && conn.approvalCode.isEmpty()) {
                        CircularProgressIndicator(Modifier.size(12.dp), strokeWidth = 1.5.dp)
                        Spacer(Modifier.width(6.dp))
                    }
                    Text(sub, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
                if (!conn.connecting && model.upgradeForPairing(c.id)) {
                    Text(say("可直连，升级电脑端后可用匹配码", "Direct connection available. Update the computer to pair by code."),
                        style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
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
        if (isCurrent && model.stuck && !conn.connected && edit == null) StuckFeedback(model, "比平时慢，还在试。反馈给我们", Modifier.padding(start = 16.dp, bottom = 6.dp))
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
        title = { Text(if (p.renaming != null) "重命名分组" else "新建分组") },
        text = { OutlinedTextField(name, { name = it }, singleLine = true, placeholder = { Text("比如 家里、公司") }) },
        confirmButton = { TextButton(enabled = name.isNotBlank(), onClick = { done(name); close() }) { Text("好") } },
        dismissButton = { TextButton(onClick = close) { Text("取消") } },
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
        if (ids.any { model.groupOf[it] != null }) DropdownMenuItem(text = { Text("不分组") }, onClick = { close(); model.moveToGroup(ids, null); moved() })
        DropdownMenuItem(text = { Text("新建分组…") }, onClick = { close(); ask(GroupPrompt(computers = ids)) })
    }
}

/// A group's computers under its name and count: tap the name to fold it; hold it to rename or delete the
/// group (我的设备: to make a new one).
@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun GroupSection(
    model: AppModel, g: String?, rows: List<Computer>, servers: List<com.anyremote.app.core.SshHost>,
    ask: (GroupPrompt) -> Unit, place: Modifier,
    row: @Composable (Computer) -> Unit,
    serverRow: @Composable (com.anyremote.app.core.SshHost) -> Unit,
) {
    var menu by remember { mutableStateOf(false) }
    var deleting by remember { mutableStateOf(false) }
    if (deleting && g != null) AlertDialog(
        onDismissRequest = { deleting = false },
        title = { Text("删除分组「$g」？") },
        text = { Text("里面的电脑不会删。") },
        confirmButton = { TextButton(onClick = { deleting = false; model.deleteGroup(g) }) { Text("删除", color = MaterialTheme.colorScheme.error) } },
        dismissButton = { TextButton(onClick = { deleting = false }) { Text("取消") } },
    )
    val open = model.groupOpen(g)
    val total = rows.size + servers.size
    Box(place) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            modifier = Modifier
                .fillMaxWidth()
                .clip(RoundedCornerShape(8.dp))
                .tapOrHold(onTap = { model.setGroupOpen(g, !open) }, onMenu = { menu = true })
                .padding(start = 8.dp, end = 8.dp, top = 8.dp, bottom = 6.dp),
        ) {
            Text("${g ?: say("我的设备", "My computers")} $total", style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.weight(1f))
            // No computer yet: still looking, as the iPhone app shows it.
            if (g == null && total == 0 && model.computers.first.isEmpty()) CircularProgressIndicator(Modifier.padding(3.dp).size(18.dp), strokeWidth = 2.dp)
            else Icon(
                if (open) Icons.Filled.KeyboardArrowDown else Icons.AutoMirrored.Filled.KeyboardArrowRight,
                if (open) "收起" else "展开", tint = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
            if (g != null) {
                DropdownMenuItem(text = { Text("重命名") }, onClick = { menu = false; ask(GroupPrompt(renaming = g)) })
                DropdownMenuItem(text = { Text("删除分组", color = MaterialTheme.colorScheme.error) }, onClick = { menu = false; deleting = true })
            } else {
                DropdownMenuItem(text = { Text("新建分组") }, onClick = { menu = false; ask(GroupPrompt()) })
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
    var id by mutableStateOf<String?>(null)
    var by by mutableFloatStateOf(0f)
    /// The titles ("g:…") and the cards ("c:…"), in the list's own coordinates.
    val frames = mutableStateMapOf<String, Rect>()
    var base: LayoutCoordinates? = null

    fun place(key: String) = Modifier.onGloballyPositioned { at -> base?.takeIf { it.isAttached }?.let { frames[key] = it.localBoundingBoxOf(at, false) } }

    /// Where the dragged card would go: under a title or another card, and where that shows.
    fun target(model: AppModel, all: List<Computer>): Triple<String?, String?, Float>? {
        val id = id ?: return null
        val y = (frames["c:$id"] ?: return null).center.y + by
        var found: Triple<String?, String?, Float>? = null
        for (g in model.computerGroups.map<String, String?> { it } + listOf(null)) {
            val title = frames["g:" + g.orEmpty()] ?: continue
            val rows = all.filter { model.groupOf[it.id] == g && it.id != id }
            val open = model.groupOpen(g)
            // The first title takes what is dragged above it; a folded group, at its end.
            if (found == null || title.center.y < y) found = Triple(g, if (open) null else rows.lastOrNull()?.id, title.bottom)
            if (open) for (c in rows) frames["c:" + c.id]?.let { if (it.center.y < y) found = Triple(g, c.id, it.bottom) }
        }
        return found
    }
}

/// What a card has in 编辑: a box to tick in place of its icon, and a handle where its button was.
private class RowEdit(val ticked: Boolean, val toggle: () -> Unit, val handle: Modifier)

@Composable
private fun RowTick(edit: RowEdit) {
    Box(Modifier.size(28.dp), contentAlignment = Alignment.Center) { Checkbox(edit.ticked, null) }
}

@Composable
private fun RowHandle(edit: RowEdit, name: String) {
    Box(edit.handle.size(48.dp), contentAlignment = Alignment.Center) {
        Icon(Icons.Filled.DragHandle, "拖动 $name", tint = MaterialTheme.colorScheme.onSurfaceVariant)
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
            Text(say("电脑上显示的也是这六个数字", "It shows the same six digits"), color = MaterialTheme.colorScheme.onSurfaceVariant)
            Text(
                model.connection.approvalCode, style = MaterialTheme.typography.displayMedium, fontWeight = FontWeight.SemiBold,
                modifier = Modifier.align(Alignment.CenterHorizontally).padding(vertical = 24.dp),
            )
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
    if (feedback) FeedbackPage(model, message = "连不上电脑。", report = remember { model.connectReport }) { feedback = false; close() }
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
            Spacer(Modifier.height(24.dp))
            if (f.offerSignIn) {
                Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                    Button(
                        onClick = { close(); model.openPairCode(showOwnCode = false) },
                        modifier = Modifier.weight(1f).height(48.dp),
                    ) { Text(say("输入匹配码", "Enter code"), maxLines = 1) }
                    FilledTonalButton(
                        onClick = { close(); model.openPairCode(showOwnCode = true) },
                        modifier = Modifier.weight(1f).height(48.dp),
                    ) { Text(say("显示匹配码", "Show code"), maxLines = 1) }
                }
                Spacer(Modifier.height(10.dp))
                val acctName = model.account.profile.name.ifEmpty { "SnowRemote" }
                val acctLabel = if (model.account.signedIn) {
                    say("查看当前账号（$acctName）", "Account ($acctName)")
                } else {
                    say("登录 SnowRemote 账号", "Sign in to SnowRemote")
                }
                FilledTonalButton(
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

/// 编辑: a computer's name on this phone, and how it is watched from here. Only what was changed becomes
/// the computer's own; the rest follows what the app starts with.
@Composable
internal fun ComputerEditPage(model: AppModel, c: Computer, close: () -> Unit) {
    val prefs = LocalContext.current.getSharedPreferences("anyremote", android.content.Context.MODE_PRIVATE)
    val own = remember { model.prefsOf(c.id) }
    val was = remember {
        ComputerEdit(
            name = c.name, mode = PortraitMode.desktop(own.mode), size = ScreenSize.of(own.size),
            quality = StreamQuality.of(own.quality ?: prefs.getString(StreamQuality.KEY, null)),
            sound = model.sound.of(c.id), privacy = own.privacy ?: prefs.getBoolean("desktopPrivacy", true), turned = own.turned == true,
            way = ConnectWay.of(own.way), clipboard = model.clipboard.syncOf(c.id),
        )
    }
    var e by remember { mutableStateOf(was) }
    var showing by remember { mutableStateOf(false) }
    var qualities by remember { mutableStateOf(false) }
    var ways by remember { mutableStateOf(false) }
    var password by remember { mutableStateOf(false) }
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
                    e.name, { e = e.copy(name = it) }, label = { Text("名字") }, singleLine = true,
                    modifier = Modifier.fillMaxWidth().padding(16.dp),
                )
            }
            Note("留空就用电脑自己的名字")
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
            }
            Note("自动：先用 SnowRemote，连不到再用电脑自带的。")
        }
        item {
            Group("看它的画面时") {
                val modeSummary = if (e.mode == PortraitMode.CUSTOM) "${e.mode.title} · ${e.size.title}" else e.mode.title
                IconRow(Icons.Outlined.StayCurrentPortrait, "显示方式", value = modeSummary) { showing = true }
                Divider(56.dp)
                Box {
                    IconRow(Icons.Outlined.HighQuality, "画质", value = e.quality.title) { qualities = true }
                    QualityMenu(qualities, e.quality, { qualities = false }) { e = e.copy(quality = it); qualities = false }
                }
                Divider(56.dp)
                SwitchRow("播放它的声音", null, e.sound, Icons.AutoMirrored.Outlined.VolumeUp) { e = e.copy(sound = it) }
                Divider(56.dp)
                SwitchRow("隐私屏保", "电脑自己的屏幕保持黑屏", e.privacy, Icons.Outlined.VisibilityOff) { e = e.copy(privacy = it) }
            }
        }
        item {
            Group("") { SwitchRow("剪贴板同步", null, e.clipboard, Icons.Outlined.ContentCopy) { e = e.copy(clipboard = it) } }
        }
        if (c.saved != null) item {
            val saved = remember(password, model.unlock.settings) { model.unlock.entries().any { it.hostId == c.id && it.saved } }
            Group("锁屏时") { IconRow(Icons.Outlined.Lock, "开机密码", value = if (saved) "已保存" else "未保存") { password = true } }
        }
    }
    if (showing) DisplayModePage(e, e.name.ifBlank { c.name }, { e = it }) { showing = false }
    if (password) UnlockPasswordDialog(model, c.id, save) { password = false }
}

/// What 编辑 shows of a computer.
internal data class ComputerEdit(
    val name: String, val mode: PortraitMode,
    val quality: StreamQuality, val sound: Boolean, val privacy: Boolean, val turned: Boolean = false,
    val way: ConnectWay = ConnectWay.AUTO, val clipboard: Boolean = true,
    val size: ScreenSize = ScreenSize.STANDARD,
) {
    /// The computer's settings with what was changed since was.
    fun applied(to: ComputerPrefs, was: ComputerEdit): ComputerPrefs {
        var p = to
        if (name.trim() != was.name) p = p.copy(name = name.trim().ifEmpty { null })
        if (way != was.way) p = p.copy(way = way.id.ifEmpty { null })
        if (mode != was.mode) p = p.copy(mode = mode.name, windowMode = mode.name) // for its desktop and its windows
        if (size != was.size) p = p.copy(size = size.saved)
        if (turned != was.turned) p = p.copy(turned = turned)
        if (quality != was.quality) p = p.copy(quality = quality.id)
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
            Group("显示方向") { SwitchRow("横着看", "画面转 90°", e.turned, Icons.Outlined.ScreenRotation) { change(e.copy(turned = it)) } }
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
    model: AppModel,
    ignoredMap: Map<String, String>,
    onRestore: (String) -> Unit,
    onRestoreAll: () -> Unit,
    onDismiss: () -> Unit,
) {
    val nearbyAll = model.computers.second.filter { it.found }
    val computers = nearbyAll.filter { ignoredMap[it.id] == null }
    val servers = model.foundServers.filter { ignoredMap[serverIgnoreKey(it)] == null }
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
                TextButton(onClick = onDismiss) { Text("完成") }
            }

            if (computers.isNotEmpty() || servers.isNotEmpty()) {
                Text("附近设备", style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(bottom = 6.dp))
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
                                    if (comp.nearby?.hasGui == false) "SnowRemote · 仅终端" else "SnowRemote · ${comp.reachText}",
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                )
                            }
                            Spacer(Modifier.width(8.dp))
                            FilledTonalButton(onClick = { onRestore(comp.id); onDismiss(); model.switchTo(comp) }) { Text("连接") }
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
                            Spacer(Modifier.width(8.dp))
                            FilledTonalButton(onClick = { onRestore(serverIgnoreKey(srv)); onDismiss(); model.add(srv) }) { Text("添加") }
                        }
                    }
                    if (computers.isNotEmpty() || servers.isNotEmpty()) {
                        HorizontalDivider(Modifier.padding(start = 14.dp), color = MaterialTheme.colorScheme.outlineVariant)
                    }
                    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(horizontal = 14.dp, vertical = 12.dp)) {
                        CircularProgressIndicator(Modifier.size(14.dp), strokeWidth = 1.8.dp)
                        Spacer(Modifier.width(10.dp))
                        Text(
                            if (computers.isEmpty() && servers.isEmpty()) "正在发现同一网络下的新设备…" else "正在继续扫描附近新设备…",
                            style = MaterialTheme.typography.bodySmall,
                            color = MaterialTheme.colorScheme.onSurfaceVariant,
                        )
                    }
                }
            }
            if (computers.isEmpty() && servers.isEmpty()) {
                Text(
                    "确保电脑已在 snowremote.com 下载并打开 SnowRemote，且处于同一 Wi-Fi。",
                    style = MaterialTheme.typography.bodySmall,
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.padding(start = 4.dp, end = 4.dp, bottom = 12.dp),
                )
            }

            if (ignoredItems.isNotEmpty()) {
                Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(top = 6.dp, bottom = 6.dp)) {
                    Text("已忽略", style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.weight(1f))
                    if (ignoredItems.size > 1) {
                        TextButton(onClick = onRestoreAll) { Text("全部恢复") }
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
                                    Text(if (liveComp != null) "已忽略 · 当前在线" else "已忽略", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                }
                                TextButton(onClick = { onRestore(key) }) { Text("恢复") }
                            }
                        }
                    }
                }
            }
        }
    }
}

