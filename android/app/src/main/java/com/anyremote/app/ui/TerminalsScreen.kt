package com.anyremote.app.ui

import android.content.Context
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.Checklist
import androidx.compose.material.icons.filled.KeyboardArrowDown
import androidx.compose.material.icons.outlined.Delete
import androidx.compose.material.icons.outlined.Edit
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.outlined.Laptop
import androidx.compose.material.icons.outlined.MoreHoriz
import androidx.compose.material.icons.outlined.NotificationsActive
import androidx.compose.material.icons.outlined.NotificationsOff
import androidx.compose.material3.CenterAlignedTopAppBar
import androidx.compose.material3.Checkbox
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.OutlinedTextField
import org.json.JSONArray
import org.json.JSONObject
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.foundation.ExperimentalFoundationApi
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.Button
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
import com.anyremote.app.core.ComputerPlace
import com.anyremote.app.core.ManualOrder
import com.anyremote.app.core.SavedTerminal
import com.anyremote.app.core.StateSnapshot
import com.anyremote.app.core.TermSession
import com.anyremote.app.core.lists
import androidx.compose.material.icons.automirrored.outlined.KeyboardArrowRight
import androidx.compose.material.icons.outlined.Laptop
import androidx.compose.material.icons.outlined.WebAsset
import androidx.compose.material3.OutlinedButton
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.text.style.TextAlign
import com.anyremote.app.core.files
import com.anyremote.app.core.tools
import com.anyremote.app.core.say
import kotlinx.coroutines.delay

private val TermSession.name: String get() = title.ifEmpty { "终端" }

internal object WorkspaceUiPrefs {
    const val PREFS = "anyremote_ui"
    const val SHOW_URGENT = "workspaceShowUrgent"
    const val GROUP_BY = "workspaceGroupBy"
    const val CUSTOM_GROUPS = "workspaceCustomGroups"
    const val GROUP_OF = "workspaceGroupOf"
    const val FOLDED_GROUPS = "workspaceFoldedGroups"
}

enum class WorkspaceGroupBy(val raw: String, val title: String) {
    CUSTOM("custom", say("我的分组", "My groups")),
    BY_TYPE("type", say("按类型分组", "By type")),
    BY_COMPUTER("computer", say("按电脑分组", "By computer")),
    NONE("none", say("不分组", "No grouping"));

    companion object {
        fun of(raw: String?) = entries.firstOrNull { it.raw == raw } ?: BY_TYPE
    }
}

private fun decodeStringList(raw: String?): List<String> = runCatching {
    val arr = JSONArray(raw ?: "[]")
    List(arr.length()) { arr.optString(it) }.filter { it.isNotEmpty() }
}.getOrDefault(emptyList())

private fun encodeStringList(list: Collection<String>): String = JSONArray().apply { list.forEach { put(it) } }.toString()

private fun decodeStringMap(raw: String?): Map<String, String> = runCatching {
    val obj = JSONObject(raw ?: "{}")
    buildMap {
        val it = obj.keys()
        while (it.hasNext()) {
            val k = it.next()
            put(k, obj.optString(k))
        }
    }
}.getOrDefault(emptyMap())

private fun encodeStringMap(map: Map<String, String>): String = JSONObject().apply { map.forEach { (k, v) -> put(k, v) } }.toString()

/// 工作台: unified workspace combining apps/windows, terminals, and SSH servers, with grouping modes,
/// multi-select management, and an optional waiting-for-reply reminder toggle.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun WorkspaceScreen(model: AppModel, onShowUrgentChanged: (Boolean) -> Unit = {}) {
    val ctx = LocalContext.current
    val prefs = remember(ctx) { ctx.getSharedPreferences(WorkspaceUiPrefs.PREFS, Context.MODE_PRIVATE) }
    var showUrgent by remember { mutableStateOf(prefs.getBoolean(WorkspaceUiPrefs.SHOW_URGENT, true)) }
    var groupBy by remember { mutableStateOf(WorkspaceGroupBy.of(prefs.getString(WorkspaceUiPrefs.GROUP_BY, null))) }
    var customGroups by remember { mutableStateOf(decodeStringList(prefs.getString(WorkspaceUiPrefs.CUSTOM_GROUPS, null))) }
    var groupOf by remember { mutableStateOf(decodeStringMap(prefs.getString(WorkspaceUiPrefs.GROUP_OF, null))) }
    var foldedGroups by remember { mutableStateOf(decodeStringList(prefs.getString(WorkspaceUiPrefs.FOLDED_GROUPS, null)).toSet()) }
    var groupDialogRename by remember { mutableStateOf<String?>(null) }
    var groupDialogItems by remember { mutableStateOf<List<String>>(emptyList()) }
    var showGroupDialog by remember { mutableStateOf(false) }
    var deletingGroup by remember { mutableStateOf<String?>(null) }
    var assigningKeys by remember { mutableStateOf<List<String>?>(null) }
    fun setShowUrgent(on: Boolean) {
        showUrgent = on
        prefs.edit().putBoolean(WorkspaceUiPrefs.SHOW_URGENT, on).apply()
        onShowUrgentChanged(on)
    }
    fun setGroupBy(mode: WorkspaceGroupBy) {
        groupBy = mode
        prefs.edit().putString(WorkspaceUiPrefs.GROUP_BY, mode.raw).apply()
    }
    fun saveGroups(next: List<String>) {
        customGroups = next
        prefs.edit().putString(WorkspaceUiPrefs.CUSTOM_GROUPS, encodeStringList(next)).apply()
    }
    fun saveGroupOf(next: Map<String, String>) {
        groupOf = next
        prefs.edit().putString(WorkspaceUiPrefs.GROUP_OF, encodeStringMap(next)).apply()
    }
    fun toggleFold(key: String) {
        val next = if (key in foldedGroups) foldedGroups - key else foldedGroups + key
        foldedGroups = next
        prefs.edit().putString(WorkspaceUiPrefs.FOLDED_GROUPS, encodeStringList(next)).apply()
    }
    fun assignToGroup(keys: Collection<String>, group: String?) {
        val next = groupOf.toMutableMap()
        keys.forEach { k -> if (group != null) next[k] = group else next.remove(k) }
        saveGroupOf(next)
        if (group != null) setGroupBy(WorkspaceGroupBy.CUSTOM)
    }
    fun commitGroup(rawName: String) {
        val name = rawName.trim()
        if (name.isEmpty()) return
        val old = groupDialogRename
        if (old != null) {
            if (old != name) {
                val next = customGroups.mapNotNull { if (it == old) (if (name in customGroups) null else name) else it }
                saveGroups(next)
                saveGroupOf(groupOf.mapValues { (_, v) -> if (v == old) name else v })
                if (old in foldedGroups) {
                    foldedGroups = (foldedGroups - old) + name
                    prefs.edit().putString(WorkspaceUiPrefs.FOLDED_GROUPS, encodeStringList(foldedGroups)).apply()
                }
            }
        } else {
            if (name !in customGroups) saveGroups(customGroups + name)
            if (groupDialogItems.isNotEmpty()) assignToGroup(groupDialogItems, name)
            else setGroupBy(WorkspaceGroupBy.CUSTOM)
        }
        showGroupDialog = false
        groupDialogRename = null
        groupDialogItems = emptyList()
    }
    fun deleteGroup(name: String) {
        saveGroups(customGroups.filter { it != name })
        saveGroupOf(groupOf.filterValues { it != name })
        if (name in foldedGroups) {
            foldedGroups = foldedGroups - name
            prefs.edit().putString(WorkspaceUiPrefs.FOLDED_GROUPS, encodeStringList(foldedGroups)).apply()
        }
    }

    val snap = model.snapshot?.takeIf { model.connection.connected }
    val bar = rememberPageBar()
    var addMenu by remember { mutableStateOf(false) }
    var optionsMenu by remember { mutableStateOf(false) }
    var pickingApps by remember { mutableStateOf<Computer?>(null) }
    var addingSsh by remember { mutableStateOf(false) }
    var selecting by remember { mutableStateOf(false) }
    var selectedIds by remember { mutableStateOf(emptySet<String>()) }
    val others = model.computers.first.filter { it.id != snap?.host?.hostId }
    val q = bar.q
    val exitSelect = { selecting = false; selectedIds = emptySet() }
    BackHandler(selecting) { exitSelect() }

    val lists = model.lists
    val hereName = snap?.let { nameOf(model, it) }.orEmpty()
    val sessions = snap?.let { ordered(model, it) }.orEmpty().filter {
        q.isEmpty() || it.name.contains(q, true) || hereName.contains(q, true)
    }
    val liveApps = snap?.let { s ->
        lists.onPage(s.host.hostId, openApps(s)) { it.id }
            .filter { a -> q.isEmpty() || a.name.contains(q, true) || hereName.contains(q, true) || a.windows.any { it.title.contains(q, true) } }
    }.orEmpty()
    val otherSeenApps = others.flatMap { c -> lists.seenOn(c, q).map { c to it } }
    val otherSavedTerms = others.flatMap { c ->
        saved(model, c).filter { q.isEmpty() || it.name.contains(q, true) || c.name.contains(q, true) }.map { c to it }
    }
    val servers = orderedServers(model, lists.terminalSort, q)

    val allSelectableKeys = remember(liveApps, otherSeenApps, sessions, otherSavedTerms, snap?.host?.hostId) {
        buildList {
            if (snap != null) {
                liveApps.forEach { add("app:${snap.host.hostId}:${it.id}") }
                sessions.forEach { add("term:${it.sessionId}") }
            }
            otherSeenApps.forEach { (c, a) -> add("app:${c.id}:${a.id}") }
            otherSavedTerms.forEach { (c, t) -> add("saved:${c.id}:${t.id}") }
        }
    }
    fun toggleKey(k: String) {
        selectedIds = if (k in selectedIds) selectedIds - k else selectedIds + k
    }
    fun removeSelected() {
        for (k in selectedIds) {
            when {
                k.startsWith("app:") -> {
                    val rest = k.removePrefix("app:")
                    val idx = rest.indexOf(':')
                    if (idx > 0) {
                        val hostId = rest.substring(0, idx)
                        val appId = rest.substring(idx + 1)
                        if (appId in lists.pickedOn(hostId)) lists.togglePicked(hostId, appId)
                    }
                }
                k.startsWith("term:") -> {
                    val sid = k.removePrefix("term:")
                    sessions.firstOrNull { it.sessionId == sid }?.let(model::killTerminal)
                }
                k.startsWith("saved:") -> {
                    val rest = k.removePrefix("saved:")
                    val idx = rest.indexOf(':')
                    if (idx > 0) model.removeSaved(rest.substring(idx + 1), rest.substring(0, idx))
                }
            }
        }
        exitSelect()
    }

    PullToRefresh(model, enabled = !selecting) {
        Scaffold(
            topBar = {
                if (selecting) {
                    CenterAlignedTopAppBar(
                        title = { Text(if (selectedIds.isEmpty()) "选择项目" else "已选 ${selectedIds.size} 项") },
                        navigationIcon = {
                            val allPicked = allSelectableKeys.isNotEmpty() && selectedIds.size >= allSelectableKeys.size
                            TextButton(onClick = { selectedIds = if (allPicked) emptySet() else allSelectableKeys.toSet() }) {
                                Text(if (allPicked) "全不选" else "全选")
                            }
                        },
                        actions = {
                            TextButton(onClick = exitSelect) { Text("完成", fontWeight = FontWeight.SemiBold) }
                        },
                    )
                } else {
                    TabTopBar(say("工作台", "Workspace"), bar, say("搜索应用、终端或服务器", "Search apps, terminals or servers"), sorts = false) {
                        Box {
                            IconButton(onClick = { optionsMenu = true }) { Icon(Icons.Filled.Checklist, say("分组、提醒与选择", "Grouping, reminders and selection")) }
                            DropdownMenu(expanded = optionsMenu, onDismissRequest = { optionsMenu = false }) {
                                WorkspaceGroupBy.entries.forEach { mode ->
                                    DropdownMenuItem(
                                        text = { Text(mode.title) },
                                        trailingIcon = { if (groupBy == mode) Icon(Icons.Filled.Check, null, tint = MaterialTheme.colorScheme.primary) },
                                        onClick = { optionsMenu = false; setGroupBy(mode) },
                                    )
                                }
                                HorizontalDivider()
                                DropdownMenuItem(
                                    text = { Text(say("待回复提醒", "Reply reminders")) },
                                    leadingIcon = { Icon(if (showUrgent) Icons.Outlined.NotificationsActive else Icons.Outlined.NotificationsOff, null) },
                                    trailingIcon = { if (showUrgent) Icon(Icons.Filled.Check, null, tint = MaterialTheme.colorScheme.primary) },
                                    onClick = { optionsMenu = false; setShowUrgent(!showUrgent) },
                                )
                                if (allSelectableKeys.isNotEmpty()) {
                                    HorizontalDivider()
                                    DropdownMenuItem(
                                        text = { Text(say("选择和排序", "Select and sort")) },
                                        leadingIcon = { Icon(Icons.Filled.Checklist, null) },
                                        onClick = { optionsMenu = false; selecting = true },
                                    )
                                }
                            }
                        }
                        Box {
                            IconButton(onClick = { addMenu = true }) { Icon(Icons.Filled.Add, say("添加", "Add")) }
                            DropdownMenu(expanded = addMenu, onDismissRequest = { addMenu = false }) {
                                DropdownMenuItem(
                                    text = { Text(say("添加应用", "Add app")) },
                                    enabled = snap != null,
                                    leadingIcon = { Icon(Icons.Outlined.WebAsset, null) },
                                    onClick = {
                                        addMenu = false
                                        snap?.let { pickingApps = computerOf(model, it.host) }
                                    },
                                )
                                DropdownMenuItem(
                                    text = { Text(say("新建终端", "New terminal")) },
                                    enabled = snap != null,
                                    leadingIcon = { Icon(Icons.Outlined.Terminal, null) },
                                    onClick = {
                                        addMenu = false
                                        model.newTerminalSheet = true
                                    },
                                )
                                DropdownMenuItem(
                                    text = { Text(say("添加 SSH 服务器", "Add SSH server")) },
                                    leadingIcon = { Icon(Icons.Outlined.Laptop, null) },
                                    onClick = {
                                        addMenu = false
                                        addingSsh = true
                                    },
                                )
                                HorizontalDivider()
                                DropdownMenuItem(
                                    text = { Text(say("新建分组", "New group")) },
                                    leadingIcon = { Icon(Icons.Outlined.Folder, null) },
                                    onClick = {
                                        addMenu = false
                                        groupDialogRename = null
                                        groupDialogItems = emptyList()
                                        showGroupDialog = true
                                    },
                                )
                            }
                        }
                    }
                }
            },
            bottomBar = {
                if (selecting) {
                    Row(
                        Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp),
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        FilledTonalButton(
                            enabled = selectedIds.isNotEmpty(),
                            onClick = { assigningKeys = selectedIds.toList() },
                            modifier = Modifier.weight(1f).height(50.dp),
                        ) {
                            Text("移到分组")
                        }
                        FilledTonalButton(
                            enabled = selectedIds.isNotEmpty(),
                            onClick = { removeSelected() },
                            modifier = Modifier.weight(1f).height(50.dp),
                        ) {
                            Text("移除 / 关闭", color = if (selectedIds.isNotEmpty()) MaterialTheme.colorScheme.error else Color.Unspecified)
                        }
                    }
                }
            },
        ) { inner ->
            Box(Modifier.padding(top = inner.calculateTopPadding(), bottom = if (selecting) inner.calculateBottomPadding() else 0.dp).fillMaxSize()) {
                WorkspaceContent(
                    model = model,
                    snap = snap,
                    hereName = hereName,
                    sessions = sessions,
                    liveApps = liveApps,
                    otherSeenApps = otherSeenApps,
                    otherSavedTerms = otherSavedTerms,
                    servers = servers,
                    q = q,
                    showUrgent = showUrgent,
                    groupBy = groupBy,
                    customGroups = customGroups,
                    groupOf = groupOf,
                    foldedGroups = foldedGroups,
                    onToggleFold = ::toggleFold,
                    onRenameGroup = { g -> groupDialogRename = g; groupDialogItems = emptyList(); showGroupDialog = true },
                    onDeleteGroup = { g -> deletingGroup = g },
                    onAssignKey = { k -> assigningKeys = listOf(k) },
                    selecting = selecting,
                    selectedIds = selectedIds,
                    onToggleSelect = ::toggleKey,
                    onPickApps = { snap?.let { pickingApps = computerOf(model, it.host) } },
                    onNewTerminal = { model.newTerminalSheet = true },
                    onAddSsh = { addingSsh = true },
                )
                if (snap != null) LaunchedEffect(Unit) {
                    while (true) {
                        if (model.streaming == null) model.requestThumbnails()
                        delay(model.thumbnailIntervalMs)
                    }
                }
                model.files.upload?.let {
                    com.anyremote.app.stream.UploadCapsule(it, Modifier.align(Alignment.TopCenter).padding(top = 8.dp, start = 16.dp, end = 16.dp))
                }
            }
        }
    }
    if (model.newTerminalSheet && snap != null) NewTerminalSheet(model) { model.newTerminalSheet = false }
    pickingApps?.let { PickAppsSheet(model, it) { pickingApps = null } }
    if (addingSsh) SshHostSheet(model, null) { addingSsh = false }
    if (showGroupDialog) {
        var input by remember(groupDialogRename) { mutableStateOf(groupDialogRename.orEmpty()) }
        AlertDialog(
            onDismissRequest = { showGroupDialog = false; groupDialogRename = null; groupDialogItems = emptyList() },
            title = { Text(if (groupDialogRename == null) "新建分组" else "重命名分组") },
            text = {
                OutlinedTextField(
                    value = input,
                    onValueChange = { input = it },
                    placeholder = { Text("分组名称") },
                    singleLine = true,
                    modifier = Modifier.fillMaxWidth(),
                )
            },
            confirmButton = {
                TextButton(enabled = input.trim().isNotEmpty(), onClick = { commitGroup(input) }) {
                    Text(if (groupDialogRename == null) "创建" else "保存")
                }
            },
            dismissButton = {
                TextButton(onClick = { showGroupDialog = false; groupDialogRename = null; groupDialogItems = emptyList() }) {
                    Text("取消")
                }
            },
        )
    }
    deletingGroup?.let { g ->
        AlertDialog(
            onDismissRequest = { deletingGroup = null },
            title = { Text("删除分组「$g」？") },
            text = { Text("分组内的应用和终端不会被删除，会移回未分组。") },
            confirmButton = {
                TextButton(onClick = { deleteGroup(g); deletingGroup = null }) {
                    Text("删除", color = MaterialTheme.colorScheme.error)
                }
            },
            dismissButton = { TextButton(onClick = { deletingGroup = null }) { Text("取消") } },
        )
    }
    assigningKeys?.let { keys ->
        val current = if (keys.size == 1) groupOf[keys.first()] else null
        AlertDialog(
            onDismissRequest = { assigningKeys = null },
            title = { Text("移到分组") },
            text = {
                Column {
                    customGroups.forEach { g ->
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            modifier = Modifier.fillMaxWidth().clickable {
                                assignToGroup(keys, if (current == g) null else g)
                                assigningKeys = null
                                if (selecting) exitSelect()
                            }.padding(vertical = 10.dp),
                        ) {
                            Icon(Icons.Outlined.Folder, null, tint = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.size(20.dp))
                            Spacer(Modifier.width(12.dp))
                            Text(g, modifier = Modifier.weight(1f))
                            if (current == g) Icon(Icons.Filled.Check, null, tint = MaterialTheme.colorScheme.primary)
                        }
                    }
                    if (keys.any { groupOf[it] != null }) {
                        HorizontalDivider(Modifier.padding(vertical = 4.dp))
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            modifier = Modifier.fillMaxWidth().clickable {
                                assignToGroup(keys, null)
                                assigningKeys = null
                                if (selecting) exitSelect()
                            }.padding(vertical = 10.dp),
                        ) {
                            Text("移出分组", color = MaterialTheme.colorScheme.onSurfaceVariant)
                        }
                    }
                    HorizontalDivider(Modifier.padding(vertical = 4.dp))
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        modifier = Modifier.fillMaxWidth().clickable {
                            assigningKeys = null
                            groupDialogRename = null
                            groupDialogItems = keys
                            showGroupDialog = true
                            if (selecting) exitSelect()
                        }.padding(vertical = 10.dp),
                    ) {
                        Icon(Icons.Filled.Add, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(20.dp))
                        Spacer(Modifier.width(12.dp))
                        Text("新建分组…", color = MaterialTheme.colorScheme.primary)
                    }
                }
            },
            confirmButton = { TextButton(onClick = { assigningKeys = null }) { Text("关闭") } },
        )
    }
}

@Composable
private fun SelectableItem(selecting: Boolean, checked: Boolean, onToggle: () -> Unit, content: @Composable () -> Unit) {
    if (!selecting) {
        content()
        return
    }
    Row(
        verticalAlignment = Alignment.CenterVertically,
        modifier = Modifier.fillMaxWidth().clickable(onClick = onToggle),
    ) {
        Checkbox(checked = checked, onCheckedChange = { onToggle() }, modifier = Modifier.padding(start = 8.dp))
        Box(Modifier.weight(1f)) { content() }
    }
}

@Composable
private fun WorkspaceContent(
    model: AppModel,
    snap: StateSnapshot?,
    hereName: String,
    sessions: List<TermSession>,
    liveApps: List<com.anyremote.app.core.AppEntry>,
    otherSeenApps: List<Pair<Computer, com.anyremote.app.core.SeenApp>>,
    otherSavedTerms: List<Pair<Computer, SavedTerminal>>,
    servers: List<com.anyremote.app.core.SshHost>,
    q: String,
    showUrgent: Boolean,
    groupBy: WorkspaceGroupBy,
    customGroups: List<String>,
    groupOf: Map<String, String>,
    foldedGroups: Set<String>,
    onToggleFold: (String) -> Unit,
    onRenameGroup: (String) -> Unit,
    onDeleteGroup: (String) -> Unit,
    onAssignKey: (String) -> Unit,
    selecting: Boolean,
    selectedIds: Set<String>,
    onToggleSelect: (String) -> Unit,
    onPickApps: () -> Unit,
    onNewTerminal: () -> Unit,
    onAddSsh: () -> Unit,
) {
    val lists = model.lists
    val (urgentSessions, calmSessions) = if (showUrgent) {
        sessions.partition { it.running && model.status(it)?.needsYou == true }
    } else {
        emptyList<TermSession>() to sessions
    }
    val urgentWins = if (showUrgent) {
        liveApps.flatMap { app -> app.windows.filter { model.status(it)?.needsYou == true }.map { app to it } }
    } else {
        emptyList()
    }
    val urgentWinIds = urgentWins.map { it.second.windowId }.toSet()
    val calmApps = if (showUrgent) liveApps.filter { app -> app.windows.any { it.windowId !in urgentWinIds } } else liveApps

    val isEmptyAll = urgentSessions.isEmpty() && urgentWins.isEmpty() && calmApps.isEmpty() &&
        otherSeenApps.isEmpty() && calmSessions.isEmpty() && otherSavedTerms.isEmpty() && servers.isEmpty() &&
        !(groupBy == WorkspaceGroupBy.CUSTOM && customGroups.isNotEmpty() && q.isEmpty())

    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(bottom = 24.dp)) {
        if (isEmptyAll) {
            if (q.isNotEmpty()) {
                Text(
                    "没有找到「$q」",
                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                    textAlign = TextAlign.Center,
                    modifier = Modifier.fillMaxWidth().padding(horizontal = 32.dp, vertical = 48.dp),
                )
            } else if (snap == null) {
                val connecting = model.connection.connecting
                Column(
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.Center,
                    modifier = Modifier
                        .fillMaxWidth()
                        .padding(top = 136.dp, bottom = 32.dp, start = 32.dp, end = 32.dp),
                ) {
                    if (connecting) {
                        CircularProgressIndicator(Modifier.size(28.dp), strokeWidth = 2.dp)
                    } else {
                        Icon(
                            Icons.Outlined.Laptop,
                            null,
                            tint = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.55f),
                            modifier = Modifier.size(40.dp),
                        )
                    }
                    Spacer(Modifier.height(14.dp))
                    Text(
                        if (connecting) "正在连接电脑…" else "还没连接电脑",
                        style = MaterialTheme.typography.titleMedium,
                        fontWeight = FontWeight.SemiBold,
                    )
                    Spacer(Modifier.height(4.dp))
                    Text(
                        "连接电脑后，常用应用和终端会出现在这里",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        textAlign = TextAlign.Center,
                    )
                    Spacer(Modifier.height(18.dp))
                    Button(
                        onClick = { model.tab = AppModel.Tab.DEVICES },
                        shape = RoundedCornerShape(50),
                        contentPadding = PaddingValues(horizontal = 20.dp, vertical = 10.dp),
                    ) {
                        Text("选择电脑", style = MaterialTheme.typography.labelLarge, fontWeight = FontWeight.Medium)
                    }
                }
            } else {
                Column(
                    horizontalAlignment = Alignment.CenterHorizontally,
                    modifier = Modifier.fillMaxWidth().padding(top = 120.dp, bottom = 24.dp, start = 32.dp, end = 32.dp),
                ) {
                    Icon(
                        Icons.Outlined.Terminal,
                        null,
                        tint = MaterialTheme.colorScheme.onSurfaceVariant.copy(alpha = 0.55f),
                        modifier = Modifier.size(38.dp),
                    )
                    Spacer(Modifier.height(14.dp))
                    Text("工作台还是空的", style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.SemiBold)
                    Spacer(Modifier.height(4.dp))
                    Text(
                        "在这里放常用的应用窗口、终端和 SSH 服务器，随时一键打开。",
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.onSurfaceVariant,
                        textAlign = TextAlign.Center,
                    )
                    Spacer(Modifier.height(18.dp))
                    Row {
                        Button(onClick = onPickApps, shape = RoundedCornerShape(50)) { Text("添加应用") }
                        Spacer(Modifier.width(10.dp))
                        OutlinedButton(onClick = onNewTerminal, shape = RoundedCornerShape(50)) { Text("新建终端") }
                    }
                }
            }
            return@Column
        }

        if (showUrgent && (urgentSessions.isNotEmpty() || urgentWins.isNotEmpty())) {
            GroupTitle("等你处理")
            TerminalCard(urgentSessions) { s ->
                val key = "term:${s.sessionId}"
                SelectableItem(selecting, key in selectedIds, { onToggleSelect(key) }) {
                    SessionRow(model, s, q, hostName = hereName)
                }
            }
            if (urgentSessions.isNotEmpty() && urgentWins.isNotEmpty()) Spacer(Modifier.height(8.dp))
            TerminalCard(urgentWins) { (app, w) ->
                val st = model.status(w)
                val key = "app:${snap?.host?.hostId.orEmpty()}:${app.id}"
                SelectableItem(selecting, key in selectedIds, { onToggleSelect(key) }) {
                    AppRow(
                        model = model, app = app, w = w,
                        subtitle = st?.doing() ?: w.title,
                        status = st, query = q, hostName = hereName,
                        onClick = { if (selecting) onToggleSelect(key) else model.open(w) },
                        onLongClick = {},
                    )
                }
            }
        }

        when (groupBy) {
            WorkspaceGroupBy.CUSTOM -> {
                @Composable
                fun renderBucket(
                    gApps: List<com.anyremote.app.core.AppEntry>,
                    gOtherApps: List<Pair<Computer, com.anyremote.app.core.SeenApp>>,
                    gSessions: List<TermSession>,
                    gSavedTerms: List<Pair<Computer, SavedTerminal>>,
                ) {
                    if (gApps.isNotEmpty()) {
                        TerminalCard(gApps) { app ->
                            val w = app.windows.firstOrNull { it.windowId !in urgentWinIds } ?: app.windows.first()
                            val st = if (showUrgent) model.status(w) else null
                            val key = "app:${snap?.host?.hostId.orEmpty()}:${app.id}"
                            SelectableItem(selecting, key in selectedIds, { onToggleSelect(key) }) {
                                AppRow(
                                    model = model, app = app, w = w,
                                    subtitle = st?.doing() ?: w.title,
                                    status = st, query = q, hostName = hereName,
                                    onClick = { if (selecting) onToggleSelect(key) else model.open(w) },
                                    onLongClick = { if (!selecting) onAssignKey(key) },
                                )
                            }
                        }
                    }
                    if (gApps.isNotEmpty() && gOtherApps.isNotEmpty()) Spacer(Modifier.height(8.dp))
                    if (gOtherApps.isNotEmpty()) {
                        TerminalCard(gOtherApps) { (c, app) ->
                            val key = "app:${c.id}:${app.id}"
                            SelectableItem(selecting, key in selectedIds, { onToggleSelect(key) }) {
                                SeenAppRow(model, c, app, q) { lists.togglePicked(c.id, app.id) }
                            }
                        }
                    }
                    if ((gApps.isNotEmpty() || gOtherApps.isNotEmpty()) && (gSessions.isNotEmpty() || gSavedTerms.isNotEmpty())) Spacer(Modifier.height(8.dp))
                    if (gSessions.isNotEmpty()) {
                        TerminalCard(gSessions) { s ->
                            val key = "term:${s.sessionId}"
                            SelectableItem(selecting, key in selectedIds, { onToggleSelect(key) }) {
                                SessionRow(model, s, q, hostName = hereName)
                            }
                        }
                    }
                    if (gSessions.isNotEmpty() && gSavedTerms.isNotEmpty()) Spacer(Modifier.height(8.dp))
                    if (gSavedTerms.isNotEmpty()) {
                        TerminalCard(gSavedTerms) { (c, t) ->
                            val key = "saved:${c.id}:${t.id}"
                            SelectableItem(selecting, key in selectedIds, { onToggleSelect(key) }) {
                                SwipeRow(t.id, "删除", action = { model.removeSaved(t.id, c.id) }) { SavedTerminalRow(model, c, t, q) }
                            }
                        }
                    }
                }

                customGroups.forEach { g ->
                    val gApps = calmApps.filter { groupOf["app:${snap?.host?.hostId.orEmpty()}:${it.id}"] == g }
                    val gOtherApps = otherSeenApps.filter { (c, app) -> groupOf["app:${c.id}:${app.id}"] == g }
                    val gSessions = calmSessions.filter { groupOf["term:${it.sessionId}"] == g }
                    val gSavedTerms = otherSavedTerms.filter { (c, t) -> groupOf["saved:${c.id}:${t.id}"] == g }
                    val count = gApps.size + gOtherApps.size + gSessions.size + gSavedTerms.size
                    if (q.isEmpty() || count > 0) {
                        val open = g !in foldedGroups || q.isNotEmpty()
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            modifier = Modifier.fillMaxWidth().padding(start = 24.dp, end = 8.dp, top = 12.dp, bottom = 4.dp),
                        ) {
                            Row(
                                verticalAlignment = Alignment.CenterVertically,
                                modifier = Modifier.weight(1f).clickable { onToggleFold(g) }.padding(vertical = 4.dp),
                            ) {
                                Text("$g $count", style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.onSurfaceVariant)
                                Spacer(Modifier.width(4.dp))
                                Icon(
                                    if (open) Icons.Filled.KeyboardArrowDown else Icons.AutoMirrored.Filled.KeyboardArrowRight,
                                    null,
                                    tint = MaterialTheme.colorScheme.onSurfaceVariant,
                                    modifier = Modifier.size(18.dp),
                                )
                            }
                            Box {
                                var gMenu by remember { mutableStateOf(false) }
                                IconButton(onClick = { gMenu = true }, modifier = Modifier.size(32.dp)) {
                                    Icon(Icons.Outlined.MoreHoriz, "分组选项", tint = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.size(18.dp))
                                }
                                DropdownMenu(expanded = gMenu, onDismissRequest = { gMenu = false }) {
                                    DropdownMenuItem(text = { Text("重命名") }, leadingIcon = { Icon(Icons.Outlined.Edit, null) }, onClick = { gMenu = false; onRenameGroup(g) })
                                    DropdownMenuItem(
                                        text = { Text("删除分组", color = MaterialTheme.colorScheme.error) },
                                        leadingIcon = { Icon(Icons.Outlined.Delete, null, tint = MaterialTheme.colorScheme.error) },
                                        onClick = { gMenu = false; onDeleteGroup(g) },
                                    )
                                }
                            }
                        }
                        if (open) {
                            if (count == 0) {
                                Text(
                                    "暂无项目，长按应用或点顶部「选择和排序」可移入此分组",
                                    style = MaterialTheme.typography.bodySmall,
                                    color = MaterialTheme.colorScheme.onSurfaceVariant,
                                    modifier = Modifier.padding(horizontal = 24.dp, vertical = 8.dp),
                                )
                            } else {
                                renderBucket(gApps, gOtherApps, gSessions, gSavedTerms)
                            }
                        }
                    }
                }

                val valid = customGroups.toSet()
                val uApps = calmApps.filter { groupOf["app:${snap?.host?.hostId.orEmpty()}:${it.id}"] !in valid }
                val uOtherApps = otherSeenApps.filter { (c, app) -> groupOf["app:${c.id}:${app.id}"] !in valid }
                val uSessions = calmSessions.filter { groupOf["term:${it.sessionId}"] !in valid }
                val uSavedTerms = otherSavedTerms.filter { (c, t) -> groupOf["saved:${c.id}:${t.id}"] !in valid }
                val uCount = uApps.size + uOtherApps.size + uSessions.size + uSavedTerms.size
                if (uCount > 0) {
                    val uOpen = "__ungrouped__" !in foldedGroups || q.isNotEmpty()
                    if (customGroups.isNotEmpty()) {
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            modifier = Modifier.fillMaxWidth().clickable { onToggleFold("__ungrouped__") }.padding(start = 24.dp, end = 16.dp, top = 12.dp, bottom = 6.dp),
                        ) {
                            Text("未分组 $uCount", style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.onSurfaceVariant)
                            Spacer(Modifier.width(4.dp))
                            Icon(
                                if (uOpen) Icons.Filled.KeyboardArrowDown else Icons.AutoMirrored.Filled.KeyboardArrowRight,
                                null,
                                tint = MaterialTheme.colorScheme.onSurfaceVariant,
                                modifier = Modifier.size(18.dp),
                            )
                        }
                    } else {
                        Spacer(Modifier.height(8.dp))
                    }
                    if (uOpen) renderBucket(uApps, uOtherApps, uSessions, uSavedTerms)
                }
            }
            WorkspaceGroupBy.BY_TYPE -> {
                if (calmApps.isNotEmpty() || otherSeenApps.isNotEmpty()) {
                    GroupTitle("应用")
                    TerminalCard(calmApps) { app ->
                        val w = app.windows.firstOrNull { it.windowId !in urgentWinIds } ?: app.windows.first()
                        val st = if (showUrgent) model.status(w) else null
                        val key = "app:${snap?.host?.hostId.orEmpty()}:${app.id}"
                        SelectableItem(selecting, key in selectedIds, { onToggleSelect(key) }) {
                            AppRow(
                                model = model, app = app, w = w,
                                subtitle = st?.doing() ?: w.title,
                                status = st, query = q, hostName = hereName,
                                onClick = { if (selecting) onToggleSelect(key) else model.open(w) },
                                onLongClick = {},
                            )
                        }
                    }
                    if (calmApps.isNotEmpty() && otherSeenApps.isNotEmpty()) Spacer(Modifier.height(8.dp))
                    TerminalCard(otherSeenApps) { (c, app) ->
                        val key = "app:${c.id}:${app.id}"
                        SelectableItem(selecting, key in selectedIds, { onToggleSelect(key) }) {
                            SeenAppRow(model, c, app, q) { lists.togglePicked(c.id, app.id) }
                        }
                    }
                }
                if (calmSessions.isNotEmpty() || otherSavedTerms.isNotEmpty()) {
                    GroupTitle("终端")
                    TerminalCard(calmSessions) { s ->
                        val key = "term:${s.sessionId}"
                        SelectableItem(selecting, key in selectedIds, { onToggleSelect(key) }) {
                            SessionRow(model, s, q, hostName = hereName)
                        }
                    }
                    if (calmSessions.isNotEmpty() && otherSavedTerms.isNotEmpty()) Spacer(Modifier.height(8.dp))
                    TerminalCard(otherSavedTerms) { (c, t) ->
                        val key = "saved:${c.id}:${t.id}"
                        SelectableItem(selecting, key in selectedIds, { onToggleSelect(key) }) {
                            SwipeRow(t.id, "删除", action = { model.removeSaved(t.id, c.id) }) { SavedTerminalRow(model, c, t, q) }
                        }
                    }
                }
            }
            WorkspaceGroupBy.BY_COMPUTER -> {
                if (snap != null && (calmApps.isNotEmpty() || calmSessions.isNotEmpty())) {
                    GroupTitle(hereName.ifEmpty { "这台电脑" })
                    TerminalCard(calmApps) { app ->
                        val w = app.windows.firstOrNull { it.windowId !in urgentWinIds } ?: app.windows.first()
                        val st = if (showUrgent) model.status(w) else null
                        val key = "app:${snap.host.hostId}:${app.id}"
                        SelectableItem(selecting, key in selectedIds, { onToggleSelect(key) }) {
                            AppRow(
                                model = model, app = app, w = w,
                                subtitle = st?.doing() ?: w.title,
                                status = st, query = q, hostName = "",
                                onClick = { if (selecting) onToggleSelect(key) else model.open(w) },
                                onLongClick = {},
                            )
                        }
                    }
                    if (calmApps.isNotEmpty() && calmSessions.isNotEmpty()) Spacer(Modifier.height(8.dp))
                    TerminalCard(calmSessions) { s ->
                        val key = "term:${s.sessionId}"
                        SelectableItem(selecting, key in selectedIds, { onToggleSelect(key) }) {
                            SessionRow(model, s, q, hostName = "")
                        }
                    }
                }
                val otherHosts = (otherSeenApps.map { it.first } + otherSavedTerms.map { it.first }).distinctBy { it.id }
                otherHosts.forEach { c ->
                    val apps = otherSeenApps.filter { it.first.id == c.id }
                    val terms = otherSavedTerms.filter { it.first.id == c.id }
                    GroupTitle(c.name)
                    TerminalCard(apps) { (_, app) ->
                        val key = "app:${c.id}:${app.id}"
                        SelectableItem(selecting, key in selectedIds, { onToggleSelect(key) }) {
                            SeenAppRow(model, c, app, q) { lists.togglePicked(c.id, app.id) }
                        }
                    }
                    if (apps.isNotEmpty() && terms.isNotEmpty()) Spacer(Modifier.height(8.dp))
                    TerminalCard(terms) { (_, t) ->
                        val key = "saved:${c.id}:${t.id}"
                        SelectableItem(selecting, key in selectedIds, { onToggleSelect(key) }) {
                            SwipeRow(t.id, "删除", action = { model.removeSaved(t.id, c.id) }) { SavedTerminalRow(model, c, t, q) }
                        }
                    }
                }
            }
            WorkspaceGroupBy.NONE -> {
                Spacer(Modifier.height(8.dp))
                TerminalCard(calmApps) { app ->
                    val w = app.windows.firstOrNull { it.windowId !in urgentWinIds } ?: app.windows.first()
                    val st = if (showUrgent) model.status(w) else null
                    val key = "app:${snap?.host?.hostId.orEmpty()}:${app.id}"
                    SelectableItem(selecting, key in selectedIds, { onToggleSelect(key) }) {
                        AppRow(
                            model = model, app = app, w = w,
                            subtitle = st?.doing() ?: w.title,
                            status = st, query = q, hostName = hereName,
                            onClick = { if (selecting) onToggleSelect(key) else model.open(w) },
                            onLongClick = {},
                        )
                    }
                }
                if (calmApps.isNotEmpty() && otherSeenApps.isNotEmpty()) Spacer(Modifier.height(8.dp))
                TerminalCard(otherSeenApps) { (c, app) ->
                    val key = "app:${c.id}:${app.id}"
                    SelectableItem(selecting, key in selectedIds, { onToggleSelect(key) }) {
                        SeenAppRow(model, c, app, q) { lists.togglePicked(c.id, app.id) }
                    }
                }
                if ((calmApps.isNotEmpty() || otherSeenApps.isNotEmpty()) && (calmSessions.isNotEmpty() || otherSavedTerms.isNotEmpty())) Spacer(Modifier.height(8.dp))
                TerminalCard(calmSessions) { s ->
                    val key = "term:${s.sessionId}"
                    SelectableItem(selecting, key in selectedIds, { onToggleSelect(key) }) {
                        SessionRow(model, s, q, hostName = hereName)
                    }
                }
                if (calmSessions.isNotEmpty() && otherSavedTerms.isNotEmpty()) Spacer(Modifier.height(8.dp))
                TerminalCard(otherSavedTerms) { (c, t) ->
                    val key = "saved:${c.id}:${t.id}"
                    SelectableItem(selecting, key in selectedIds, { onToggleSelect(key) }) {
                        SwipeRow(t.id, "删除", action = { model.removeSaved(t.id, c.id) }) { SavedTerminalRow(model, c, t, q) }
                    }
                }
            }
        }

        if (servers.isNotEmpty()) {
            Column(Modifier.padding(horizontal = 16.dp)) {
                ServersSection(model, q, lists.terminalSort, plain = true)
            }
        }
    }
}

/// 终端, like 窗口: what waits for you on top, then each computer with its terminals (the connected one's
/// live, the others' a tap from going back into), then the servers. They keep running when the phone leaves.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun TerminalsScreen(model: AppModel) {
    val snap = model.snapshot?.takeIf { model.connection.connected }
    val bar = rememberPageBar()
    var addingSsh by remember { mutableStateOf(false) }
    val others = model.computers.first.filter { it.id != snap?.host?.hostId }
    val none = snap == null && others.isEmpty() && model.ssh.hosts.isEmpty()
    PullToRefresh(model, enabled = none || !bar.sorting) {
        Scaffold(
            topBar = {
                TabTopBar(if (none) say("终端", "Terminal") else "终端", bar, "搜索终端或服务器", sorts = !none) {
                    IconButton(onClick = { addingSsh = true }) { Icon(Icons.Filled.Add, "添加 SSH 服务器") }
                }
            },
        ) { inner ->
            Box(Modifier.padding(top = inner.calculateTopPadding()).fillMaxSize()) {
                if (none) ComputerList(model, query = bar.q)
                else if (bar.sorting) SortPage(model, model.lists.terminalSort, { model.lists.terminalSort = it }, sortGroups(model, snap, others))
                else TerminalList(model, snap, others, bar.q)
            }
        }
    }
    if (model.newTerminalSheet && snap != null) NewTerminalSheet(model) { model.newTerminalSheet = false }
    if (addingSsh) SshHostSheet(model, null) { addingSsh = false }
}

private fun nameOf(model: AppModel, snap: StateSnapshot): String =
    model.computers.first.firstOrNull { it.id == snap.host.hostId }?.name ?: snap.host.hostname.ifEmpty { "这台电脑" }

private fun ordered(model: AppModel, snap: StateSnapshot): List<TermSession> = model.lists.run {
    sorted(snap.sessions, terminalSort, ManualOrder.terminals(snap.host.hostId), false, { it.sessionId }, { it.name })
}

private fun saved(model: AppModel, c: Computer): List<SavedTerminal> = model.lists.run {
    sorted(model.savedTerminals[c.id].orEmpty(), terminalSort, ManualOrder.terminals(c.id), false, { it.id }, { it.name })
}

/// Can be reached, or woken, now.
private fun usable(model: AppModel, c: Computer) = c.reach != Computer.Reach.OFFLINE || model.tools.canWake(c)

/// What 排序 lists: each computer's terminals, then the servers.
private fun sortGroups(model: AppModel, snap: StateSnapshot?, others: List<Computer>): List<SortGroup> = buildList {
    val icon = @Composable { Icon(Icons.Outlined.Terminal, null, tint = MaterialTheme.colorScheme.primary) }
    if (snap != null && snap.sessions.isNotEmpty()) add(SortGroup(
        ManualOrder.terminals(snap.host.hostId), { ComputerHeader(nameOf(model, snap), "已连接", true) },
        ordered(model, snap).map { SortItem(it.sessionId, it.name, icon) }))
    for (c in others) if (usable(model, c) && saved(model, c).isNotEmpty()) add(SortGroup(
        ManualOrder.terminals(c.id), { ComputerHeader(c.name, c.stateText, c.found) }, saved(model, c).map { SortItem(it.id, it.name, icon) }))
    val servers = orderedServers(model, model.lists.terminalSort)
    if (servers.isNotEmpty()) add(SortGroup(ManualOrder.SERVERS, { GroupTitle("服务器") }, servers.map { SortItem(it.id, it.displayTitle, icon) }))
}

@Composable
private fun GroupTitle(text: String) = Text(
    text, style = MaterialTheme.typography.titleSmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
    modifier = Modifier.padding(start = 32.dp, top = 20.dp, bottom = 8.dp),
)

@Composable
private fun <T> TerminalCard(items: List<T>, row: @Composable (T) -> Unit) {
    if (items.isEmpty()) return
    Surface(shape = RoundedCornerShape(14.dp), color = MaterialTheme.colorScheme.surfaceContainer, contentColor = MaterialTheme.colorScheme.onSurface, modifier = Modifier.padding(horizontal = 16.dp)) {
        Column {
            items.forEachIndexed { i, it ->
                if (i > 0) HorizontalDivider(Modifier.padding(start = 56.dp), color = MaterialTheme.colorScheme.outlineVariant)
                row(it)
            }
        }
    }
}

@Composable
private fun TerminalList(model: AppModel, snap: StateSnapshot?, others: List<Computer>, q: String) {
    val lists = model.lists
    val sessions = snap?.let { ordered(model, it) }.orEmpty().filter { it.name.contains(q, ignoreCase = true) }
    val (urgent, calm) = sessions.partition { it.running && model.status(it)?.needsYou == true }
    val shown = others.map { c -> c to saved(model, c).filter { it.name.contains(q, true) || c.name.contains(q, true) } }
        .filter { (c, list) -> q.isEmpty() || list.isNotEmpty() || c.name.contains(q, true) }
    val (up, asleep) = shown.partition { usable(model, it.first) }
    val servers = orderedServers(model, model.lists.terminalSort, q)
    Column(Modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(bottom = 24.dp)) {
        if (q.isNotEmpty() && sessions.isEmpty() && shown.isEmpty() && servers.isEmpty()) Text(
            "没有找到「$q」", color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center,
            modifier = Modifier.fillMaxWidth().padding(horizontal = 32.dp, vertical = 48.dp),
        )
        if (urgent.isNotEmpty()) {
            GroupTitle("待处理")
            TerminalCard(urgent) { SessionRow(model, it, q) }
        }
        if (snap != null && (q.isEmpty() || calm.isNotEmpty())) {
            val list = ManualOrder.terminals(snap.host.hostId)
            val open = q.isNotEmpty() || lists.isOpen(list) // a search looks in the folded ones too
            ComputerHeader(nameOf(model, snap), "已连接", true, open.takeIf { q.isEmpty() && calm.isNotEmpty() }, { lists.setOpen(list, it) }) {
                if (q.isEmpty()) TerminalActions(model, computerOf(model, snap.host))
            }
            if (open) TerminalCard(calm) { SessionRow(model, it, q) }
        }
        up.forEach { (c, list) ->
            val id = ManualOrder.terminals(c.id)
            val open = q.isNotEmpty() || lists.isOpen(id)
            ComputerHeader(c.name, headerState(model, c), c.found, open.takeIf { q.isEmpty() && list.isNotEmpty() }, { lists.setOpen(id, it) }) {
                if (q.isEmpty()) TerminalActions(model, c)
            }
            if (open) TerminalCard(list) { t -> SwipeRow(t.id, "删除", action = { model.removeSaved(t.id, c.id) }) { SavedTerminalRow(model, c, t, q) } }
        }
        if (snap != null && q.isEmpty() && sessions.isEmpty() && servers.isEmpty() && up.all { it.second.isEmpty() }) {
            EmptyTerminals { model.open(ComputerPlace.NEW_TERMINAL, computerOf(model, snap.host)) }
        }
        if (servers.isNotEmpty()) Column(Modifier.padding(horizontal = 16.dp)) { ServersSection(model, q, model.lists.terminalSort, plain = true) }
        if (asleep.isNotEmpty()) {
            GroupTitle("离线电脑")
            TerminalCard(asleep) { (c, _) ->
                Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 12.dp)) {
                    Icon(Icons.Outlined.Laptop, null, tint = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.size(24.dp))
                    Spacer(Modifier.width(16.dp))
                    Text(found(q, c.name), color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
        }
    }
}

/// What is at the right of a computer's name: ⋯, and + for a new terminal there. Not connected yet, it connects first.
@Composable
private fun TerminalActions(model: AppModel, c: Computer) =
    HeaderActions(model, c, AppModel.Tab.TERMINALS, "在 ${c.name} 上新建终端") { model.open(ComputerPlace.NEW_TERMINAL, c) }

/// No terminal yet, as 窗口 has it with nothing open.
@Composable
private fun EmptyTerminals(add: () -> Unit) = Column(
    horizontalAlignment = Alignment.CenterHorizontally,
    modifier = Modifier.fillMaxWidth().padding(top = 80.dp, bottom = 24.dp, start = 32.dp, end = 32.dp),
) {
    Icon(Icons.Outlined.Terminal, null, tint = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.size(44.dp))
    Spacer(Modifier.height(12.dp))
    Text("电脑上没有打开的终端", style = MaterialTheme.typography.titleMedium)
    Spacer(Modifier.height(6.dp))
    Text(
        "手机断开后，终端继续运行", style = MaterialTheme.typography.bodyMedium,
        color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center,
    )
    Spacer(Modifier.height(20.dp))
    Button(onClick = add) { Text("新建终端") }
}

/// ⋯ and + at the right of a computer's name.
@Composable
fun HeaderActions(model: AppModel, c: Computer, page: AppModel.Tab, label: String, add: () -> Unit) = Row {
    ComputerDots(model, c, page)
    IconButton(onClick = add) { Icon(Icons.Filled.Add, label, tint = MaterialTheme.colorScheme.onSurfaceVariant) }
}

/// A terminal kept from when its computer was connected: a tap connects and goes back into it.
@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun SavedTerminalRow(model: AppModel, c: Computer, t: SavedTerminal, q: String) {
    val opening = model.wantedTerminal?.let { it.first == c.id && it.second.id == t.id } == true
    var menu by remember(t.id) { mutableStateOf(false) }
    DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
        DropdownMenuItem(text = { Text("从列表移除", color = MaterialTheme.colorScheme.error) }, onClick = { menu = false; model.removeSaved(t.id, c.id) })
    }
    Row(
        verticalAlignment = Alignment.CenterVertically,
        modifier = Modifier.fillMaxWidth().tapOrHold(enabled = !opening, onTap = { model.openSaved(t, c) }, onMenu = { menu = true }).padding(horizontal = 16.dp, vertical = 12.dp),
    ) {
        Icon(Icons.Outlined.Terminal, null, tint = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.size(24.dp))
        Spacer(Modifier.width(16.dp))
        Column(Modifier.weight(1f)) {
            Text(found(q, t.name), style = MaterialTheme.typography.bodyLarge, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Text(
                if (opening && c.id in model.tools.waking) "正在唤醒电脑…" else "${c.name} · 上次打开",
                style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        if (opening) CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp)
        else Icon(Icons.AutoMirrored.Outlined.KeyboardArrowRight, null, tint = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.size(20.dp))
    }
}

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun SessionRow(model: AppModel, s: TermSession, q: String, hostName: String = "") {
    var menu by remember { mutableStateOf(false) }
    var ending by remember { mutableStateOf(false) }
    if (ending) EndTerminalDialog(s.title.ifEmpty { "终端" }, { ending = false }) { model.killTerminal(s) }
    val end = { if (s.running) ending = true else model.killTerminal(s) } // ended already: nothing in it to lose
    SwipeRow(s.sessionId, "结束", action = end) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            modifier = Modifier
                .fillMaxWidth()
                .tapOrHold(
                    onTap = {
                        if (s.running) model.openTerminal(s) else model.markSeen(s)
                    },
                    onMenu = { menu = true },
                )
                .padding(horizontal = 16.dp, vertical = 12.dp),
        ) {
            Icon(Icons.Outlined.Terminal, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(24.dp))
            Spacer(Modifier.width(16.dp))
            Column(Modifier.weight(1f)) {
                Text(found(q, s.name), style = MaterialTheme.typography.bodyLarge, maxLines = 1, overflow = TextOverflow.Ellipsis)
                val detail = if (!s.running) "已结束" else s.cwd.ifEmpty { s.command }
                val sub = listOf(hostName, detail).filter { it.isNotEmpty() }.joinToString(" · ")
                if (sub.isNotEmpty()) {
                    Text(sub, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
                }
            }
            model.status(s)?.let { StatusBadge(it) }
                ?: Icon(Icons.AutoMirrored.Outlined.KeyboardArrowRight, null, tint = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.size(20.dp))
        }
        DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
            if (s.running) {
                val kept = model.isKept(s)
                DropdownMenuItem(text = { Text(if (kept) "取消固定在列表" else "固定在列表") }, onClick = {
                    menu = false
                    if (kept) model.removeSaved(s.sessionId, model.snapshot?.host?.hostId.orEmpty()) else model.keepTerminal(s)
                })
            }
            DropdownMenuItem(text = { Text("结束终端", color = MaterialTheme.colorScheme.error) }, onClick = { menu = false; end() })
        }
    }
}

/// Asked before a terminal is ended, from the list and from its own screen: what runs in it stops too.
@Composable
internal fun EndTerminalDialog(name: String, onDismiss: () -> Unit, onEnd: () -> Unit) {
    AlertDialog(
        onDismissRequest = onDismiss,
        title = { Text("结束「$name」？") },
        text = { Text("该终端内正在运行的进程将一并终止。") },
        confirmButton = { TextButton(onClick = { onDismiss(); onEnd() }) { Text("结束", color = MaterialTheme.colorScheme.error) } },
        dismissButton = { TextButton(onClick = onDismiss) { Text("取消") } },
    )
}

/// 新建终端: what it starts with, picked at the bottom of the page.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun NewTerminalSheet(model: AppModel, close: () -> Unit) = ModalBottomSheet(onDismissRequest = close) {
    Column(Modifier.fillMaxWidth().navigationBarsPadding().padding(bottom = 12.dp)) {
        Text("在 ${model.snapshot?.let { nameOf(model, it) }.orEmpty()} 上新建终端", style = MaterialTheme.typography.titleMedium, modifier = Modifier.padding(horizontal = 12.dp, vertical = 8.dp))
        NewTerminalItems(model, close)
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
