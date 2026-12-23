package com.anyremote.app.ui

import kotlinx.coroutines.launch
import kotlinx.coroutines.delay
import androidx.compose.runtime.rememberCoroutineScope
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
import androidx.compose.ui.text.input.KeyboardType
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
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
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
import androidx.compose.ui.window.Dialog
import androidx.compose.ui.window.DialogProperties
import androidx.compose.material3.Button
import com.anyremote.app.core.AppModel
import com.anyremote.app.core.ConnectFailure
import com.anyremote.app.core.tools
import com.anyremote.app.core.Computer
import com.anyremote.app.core.ConnectionState
import com.anyremote.app.stream.PortraitMode
import com.anyremote.app.stream.streamEvents
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.RadioButton
import androidx.compose.material3.Switch
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.ui.platform.LocalContext
import androidx.compose.foundation.Image
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.LocalViewConfiguration
import androidx.compose.ui.zIndex
import kotlinx.coroutines.withTimeoutOrNull
import androidx.compose.foundation.border
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.foundation.gestures.detectDragGestures
import androidx.compose.material.icons.filled.DragHandle
import androidx.compose.material.icons.filled.MoreVert
import androidx.compose.material.icons.filled.CreateNewFolder
import androidx.compose.material.icons.filled.KeyboardArrowDown
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight

/// Every computer: the one connected, the account's, others found nearby, and the rest remembered. Its own
/// tab, so switching computers is one tap from anywhere.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun DevicesScreen(model: AppModel) {
    var addingSsh by remember { mutableStateOf(false) }
    // 排序和分组, in each card's ⋯: a handle on each computer, to drag it to another place or group; 完成 puts the cards back.
    var arranging by remember { mutableStateOf(false) }
    Scaffold(
        topBar = {
            CenterAlignedTopAppBar(
                title = { Text("电脑") },
                actions = {
                    if (arranging) {
                        TextButton(onClick = { arranging = false }) { Text("完成", fontWeight = FontWeight.SemiBold) }
                        return@CenterAlignedTopAppBar
                    }
                    // The one thing to add: its page at once, not a menu of one.
                    IconButton(onClick = { addingSsh = true }) { Icon(Icons.Filled.Add, "添加服务器（SSH / VNC / RDP）") }
                },
            )
        },
    ) { inner ->
        // Computers are looked for all along; pulling the list down looks afresh.
        val scope = rememberCoroutineScope()
        var refreshing by remember { mutableStateOf(false) }
        PullToRefreshBox(
            isRefreshing = refreshing,
            onRefresh = {
                refreshing = true
                model.refreshComputers()
                scope.launch { delay(1200); refreshing = false }
            },
            modifier = Modifier.padding(top = inner.calculateTopPadding()).fillMaxSize(),
        ) {
            ComputerList(model, servers = true, arranging = arranging, onArrange = { arranging = true })
        }
    }
    if (addingSsh) SshHostSheet(model, null) { addingSsh = false }
}

/// The computers to pick from: the 设备 tab, and 窗口 while no computer is picked.
@Composable
fun ComputerList(model: AppModel, modifier: Modifier = Modifier, servers: Boolean = false, arranging: Boolean = false, onArrange: (() -> Unit)? = null, terminals: Boolean = false) {
    var prompt by remember { mutableStateOf<GroupPrompt?>(null) }
    prompt?.let { p ->
        GroupNameDialog(p, { prompt = null }) { name ->
            if (p.renaming != null) model.renameGroup(p.renaming, name) else model.addGroup(name, p.computer)
        }
    }
    val ask = { p: GroupPrompt -> prompt = p }
    val (mine, nearbyOnly) = model.computers
    val c = model.connection
    // While it is being dialed, before it says who it is, the one whose addresses are tried.
    val currentId = if (!c.live) "" else c.host.hostId.ifEmpty { (mine + nearbyOnly).firstOrNull { model.dialing(it) }?.id.orEmpty() }
    var failure by remember { mutableStateOf<ConnectFailure?>(null) }
    failure?.let { f -> FailureSheet(model, c.host.hostname, f, { failure = null }) { model.connect(model.connection.endpoint, ask = true) } }
    var signingIn by remember { mutableStateOf(false) }
    if (signingIn) {
        val close = { model.account.error = null; signingIn = false }
        Dialog(onDismissRequest = close, properties = DialogProperties(usePlatformDefaultWidth = false)) { SignInScreen(model, close) }
    }
    Column(
        modifier
            .fillMaxSize()
            .verticalScroll(rememberScrollState())
            .padding(horizontal = 16.dp, vertical = 8.dp),
    ) {
            if (!arranging) AnnouncementCard(model.announcements)
            // The one connected but not found nearby right now still gets a row, after the ones online.
            val current = if (currentId.isNotEmpty() && (mine + nearbyOnly).none { it.id == currentId }) {
                listOf(Computer(currentId, c.host.hostname, Computer.Reach.LAN))
            } else emptyList()
            // Each group, then the ones in none (我的设备). In each, the ones online first, then the offline
            // ones, each in the place the user put it (排序和分组).
            @Suppress("UNUSED_VARIABLE") val v = model.orderVersion
            val placed = model.inOrder(mine + nearbyOnly)
            val (up, down) = placed.partition { it.id in model.onTop || it.id == currentId }
            val all = up + current + down
            if (terminals) SavedTerminalSections(model, all)
            if (arranging) {
                ArrangeList(model, all, ask)
            } else {
                for (g in model.computerGroups.map<String, String?> { it } + listOf(null)) {
                    val rows = all.filter { model.groupOf[it.id] == g }
                    // The ungrouped one is left out when every computer is in a group.
                    if (g == null && rows.isEmpty() && model.computerGroups.isNotEmpty()) continue
                    if (g == null && rows.isEmpty()) continue
                    GroupSection(model, g, rows, ask, onArrange) {
                        if (it in nearbyOnly) NewComputerRow(model, it) else ComputerRow(model, it, currentId, ask, onArrange)
                    }
                }
            }
            if (mine.isEmpty() && nearbyOnly.isEmpty() && current.isEmpty()) {
                Column(horizontalAlignment = Alignment.CenterHorizontally, modifier = Modifier.fillMaxWidth().padding(top = 96.dp)) {
                    Icon(Icons.Outlined.Laptop, null, tint = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.size(44.dp))
                    Spacer(Modifier.height(12.dp))
                    Text("附近还没找到电脑", style = MaterialTheme.typography.titleMedium)
                    Spacer(Modifier.height(6.dp))
                    Text(
                        if (model.offAccounts) "手机和电脑连同一个 Wi-Fi，电脑上开着 AnyRemote，就会出现在这里。"
                        else "确认电脑上开着 AnyRemote、登录了同一个 AnyRemote 账号或 Tailscale 账号。",
                        color = MaterialTheme.colorScheme.onSurfaceVariant, textAlign = TextAlign.Center,
                    )
                }
            }
            // A failure no row owns: its label, and the panel, as a card has them.
            model.unlistedFailure?.let { f ->
                Box(Modifier.clip(RoundedCornerShape(8.dp)).clickable { failure = f }.padding(horizontal = 8.dp, vertical = 12.dp)) { FailureLabel(f.label) }
            }
            if (model.offAccounts) TextButton(onClick = { signingIn = true }, modifier = Modifier.align(Alignment.CenterHorizontally)) { Text("登录，在外面也能连") }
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

/// What a held row does: dragged, it moves in its list; let go where it was, the row's own menu opens.
private class RowHold(val start: () -> Unit, val drag: (Float) -> Unit, val end: (moved: Boolean) -> Unit)

/// A section whose rows are put in order by hand: hold one, then drag it where it should go; the
/// others make room as it passes them, and the new order is kept when it is let go.
@Composable
private fun <T> OrderedSection(
    title: String, items: List<T>, key: (T) -> String, onOrder: (List<String>) -> Unit,
    row: @Composable (T, RowHold) -> Unit,
) {
    if (items.isEmpty()) return
    val haptic = LocalHapticFeedback.current
    var held by remember { mutableStateOf<String?>(null) }
    var order by remember { mutableStateOf<List<String>>(emptyList()) }
    var shift by remember { mutableFloatStateOf(0f) }
    val heights = remember { mutableStateMapOf<String, Int>() }
    val byKey = items.associateBy(key)
    // While one is held, the order being dragged into; otherwise the list's own.
    val shown = if (held != null) order.mapNotNull { byKey[it] } else items
    Text(title, style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(start = 8.dp, top = 8.dp, bottom = 6.dp))
    Surface(shape = RoundedCornerShape(14.dp), color = MaterialTheme.colorScheme.surfaceContainerHighest.copy(alpha = 0.5f), modifier = Modifier.padding(bottom = 12.dp)) {
        Column {
            shown.forEachIndexed { i, it ->
              // Keyed: a row moving past another keeps its own state, and the hold its finger.
              androidx.compose.runtime.key(key(it)) {
                val k = key(it)
                val lifted = k == held
                val hold = remember(k) {
                    RowHold(
                        start = {
                            held = k
                            order = items.map(key)
                            shift = 0f
                        },
                        drag = drag@{ dy ->
                            if (held != k) return@drag
                            shift += dy
                            // Past half of the next (or last) row: the two change places.
                            val at = order.indexOf(k)
                            if (shift > 0 && at < order.size - 1) {
                                val next = heights[order[at + 1]] ?: return@drag
                                if (shift > next / 2f) {
                                    order = order.toMutableList().apply { add(at + 1, removeAt(at)) }
                                    shift -= next
                                }
                            } else if (shift < 0 && at > 0) {
                                val prev = heights[order[at - 1]] ?: return@drag
                                if (-shift > prev / 2f) {
                                    order = order.toMutableList().apply { add(at - 1, removeAt(at)) }
                                    shift += prev
                                }
                            }
                        },
                        end = { moved ->
                            if (moved && held == k && order != items.map(key)) {
                                haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                onOrder(order)
                            }
                            held = null
                            shift = 0f
                        },
                    )
                }
                Column(
                    Modifier
                        .onSizeChanged { s -> heights[k] = s.height }
                        .zIndex(if (lifted) 1f else 0f)
                        .graphicsLayer {
                            translationY = if (lifted) shift else 0f
                            shadowElevation = if (lifted) 12f else 0f
                            scaleX = if (lifted) 1.02f else 1f
                            scaleY = if (lifted) 1.02f else 1f
                        }
                        .then(if (lifted) Modifier.background(MaterialTheme.colorScheme.surfaceContainerHigh, RoundedCornerShape(14.dp)) else Modifier),
                ) {
                    if (i > 0 && !lifted && key(shown[i - 1]) != held) HorizontalDivider(Modifier.padding(start = 60.dp), color = MaterialTheme.colorScheme.outlineVariant)
                    row(it, hold)
                }
              }
            }
        }
    }
}

/// Tap, hold, and hold then drag, on one row: a tap is the row's; held still and let go, its menu; held
/// and moved, a drag in the list (RowHold). A move before the hold scrolls the page as usual.
private fun Modifier.tapHoldDrag(hold: RowHold?, onTap: () -> Unit, onMenu: () -> Unit, onLift: () -> Unit): Modifier =
    pointerInput(hold) {
        val slop = viewConfiguration.touchSlop
        awaitEachGesture {
            val down = awaitFirstDown(requireUnconsumed = false)
            if (down.isConsumed) return@awaitEachGesture // on a button of the row: its own
            var outcome = ""
            withTimeoutOrNull(viewConfiguration.longPressTimeoutMillis) {
                while (outcome.isEmpty()) {
                    val ev = awaitPointerEvent()
                    val ch = ev.changes.firstOrNull { it.id == down.id } ?: break
                    when {
                        !ch.pressed -> outcome = if (ch.isConsumed) "scroll" else "tap"
                        (ch.position - down.position).getDistance() > slop || ch.isConsumed -> outcome = "scroll"
                    }
                }
            }
            when (outcome) {
                "tap" -> onTap()
                "scroll" -> {}
                else -> { // held
                    onLift()
                    hold?.start?.invoke()
                    var moved = false
                    var last = down.position
                    try {
                        while (true) {
                            val ev = awaitPointerEvent()
                            val ch = ev.changes.firstOrNull { it.id == down.id } ?: break
                            if (!ch.pressed) break
                            if (!moved && (ch.position - down.position).getDistance() > slop) moved = true
                            if (moved && hold != null) {
                                hold.drag(ch.position.y - last.y)
                                ch.consume()
                            }
                            last = ch.position
                        }
                    } finally {
                        // Let go, or the gesture cut off: the row is put down either way.
                        hold?.end?.invoke(moved)
                    }
                    if (!moved) onMenu()
                }
            }
        }
    }

@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun ComputerRow(model: AppModel, c: Computer, currentId: String, ask: (GroupPrompt) -> Unit, onArrange: (() -> Unit)? = null) {
    var menu by remember { mutableStateOf(false) }
    var groups by remember { mutableStateOf(false) }
    var editing by remember { mutableStateOf(false) }
    if (editing) ComputerEditSheet(model, c) { editing = false }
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
      Column(Modifier.fillMaxWidth().tapHoldDrag(null, onTap = { tap() }, onMenu = { menu = true }) { haptic.performHapticFeedback(HapticFeedbackType.LongPress) }) {
        if (still != null) {
            // Its desktop picture: tap to go back into it.
            Box {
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
                if (shown != null) {
                    Box(Modifier.padding(start = 20.dp, top = 20.dp).background(Color.Black.copy(alpha = 0.55f), CircleShape).padding(horizontal = 8.dp, vertical = 3.dp)) {
                        FailureLabel(shown.label, Color.White)
                    }
                }
            }
        }
        Row(
            verticalAlignment = Alignment.CenterVertically,
            modifier = Modifier
                .fillMaxWidth()
                .padding(start = 16.dp, end = 4.dp, top = 8.dp, bottom = 8.dp),
        ) {
            Icon(
                Icons.Outlined.Laptop, null, modifier = Modifier.size(28.dp),
                tint = if (c.reach == Computer.Reach.OFFLINE && !isCurrent) MaterialTheme.colorScheme.onSurfaceVariant else MaterialTheme.colorScheme.primary,
            )
            Spacer(Modifier.width(16.dp))
            Column(Modifier.weight(1f)) {
                if (shown != null && still == null) FailureLabel(shown.label)
                Text(c.name, style = MaterialTheme.typography.bodyLarge, maxLines = 1, overflow = TextOverflow.Ellipsis)
                val sub = when {
                    isCurrent && conn.approvalCode.isNotEmpty() -> "在电脑上点允许，核对数字 ${conn.approvalCode}"
                    isCurrent && conn.connecting -> "正在连接…"
                    c.id in model.tools.waking && !isCurrent -> "正在唤醒…"
                    isCurrent -> "已连接 · " + model.route()
                    else -> c.reachText
                }
                if (shown == null) Row(verticalAlignment = Alignment.CenterVertically) {
                    if (isCurrent && conn.connected) {
                        Box(Modifier.size(7.dp).background(Color(0xFF30D158), CircleShape))
                        Spacer(Modifier.width(5.dp))
                    }
                    Text(sub, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
            }
            when {
                isCurrent && conn.connecting -> {
                    CircularProgressIndicator(Modifier.size(20.dp), strokeWidth = 2.dp)
                    TextButton(onClick = { model.disconnect() }) { Text("取消") }
                }
                isCurrent -> Icon(Icons.Filled.Check, "已连接", tint = MaterialTheme.colorScheme.primary)
            }
            // What holding the card opens, in plain sight.
            Box {
                IconButton(onClick = { menu = true }) {
                    Icon(Icons.Filled.MoreVert, "${c.name} 的更多操作", tint = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
                    // Getting to the computer and using it first, then arranging it, then letting it go: as on the iPhone.
                    val tools = isCurrent && conn.connected
                    val wakes = model.tools.canWake(c)
                    if (failed != null) DropdownMenuItem(text = { Text("重新连接") }, onClick = { menu = false; model.switchTo(c) })
                    if (wakes) DropdownMenuItem(text = { Text("唤醒") }, onClick = { menu = false; model.tools.wake(c) })
                    if (failed != null) DropdownMenuItem(text = { Text("连不上的原因") }, onClick = { menu = false; why = failed })
                    if (tools) ComputerToolItems(model, conn.host) { menu = false }
                    if (failed != null || wakes || tools) HorizontalDivider()
                    DropdownMenuItem(text = { Text("编辑") }, onClick = { menu = false; editing = true })
                    DropdownMenuItem(text = { Text("移到分组…") }, onClick = { menu = false; groups = true })
                    onArrange?.let { arrange -> DropdownMenuItem(text = { Text("排序和分组") }, onClick = { menu = false; arrange() }) }
                    if (isCurrent || c.saved != null) HorizontalDivider()
                    if (isCurrent) {
                        DropdownMenuItem(text = { Text("断开连接") }, onClick = { menu = false; model.disconnect() })
                    }
                    if (c.saved != null) {
                        DropdownMenuItem(text = { Text("忘记这台电脑", color = MaterialTheme.colorScheme.error) }, onClick = { menu = false; model.forget(c) })
                    }
                }
                GroupMenu(model, c.id, groups, { groups = false }, ask)
            }
        }
      }
    }
}

/// What a group's name is asked for: a new group (for a computer, which goes into it), or a new name.
data class GroupPrompt(val renaming: String? = null, val computer: String? = null)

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

/// A computer's 移到分组: the groups (its own ticked), 不分组, and 新建分组….
@Composable
private fun GroupMenu(model: AppModel, id: String, open: Boolean, close: () -> Unit, ask: (GroupPrompt) -> Unit) {
    DropdownMenu(expanded = open, onDismissRequest = close) {
        for (g in model.computerGroups) {
            DropdownMenuItem(
                text = { Text(g) },
                trailingIcon = { if (model.groupOf[id] == g) Icon(Icons.Filled.Check, "当前分组") },
                onClick = { close(); model.moveToGroup(id, g) },
            )
        }
        if (model.groupOf[id] != null) DropdownMenuItem(text = { Text("不分组") }, onClick = { close(); model.moveToGroup(id, null) })
        DropdownMenuItem(text = { Text("新建分组…") }, onClick = { close(); ask(GroupPrompt(computer = id)) })
    }
}

/// A group's computers under its name and count: tap the name to fold it; hold it to rename or delete the
/// group (我的设备: to make a new one).
@OptIn(ExperimentalFoundationApi::class)
@Composable
private fun GroupSection(model: AppModel, g: String?, rows: List<Computer>, ask: (GroupPrompt) -> Unit, onArrange: (() -> Unit)?, row: @Composable (Computer) -> Unit) {
    var menu by remember { mutableStateOf(false) }
    val open = model.groupOpen(g)
    Box {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            modifier = Modifier
                .fillMaxWidth()
                .clip(RoundedCornerShape(8.dp))
                .combinedClickable(onLongClick = { menu = true }) { model.setGroupOpen(g, !open) }
                .padding(start = 8.dp, end = 8.dp, top = 8.dp, bottom = 6.dp),
        ) {
            Text("${g ?: "我的设备"} ${rows.size}", style = MaterialTheme.typography.labelLarge, color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.weight(1f))
            Icon(
                if (open) Icons.Filled.KeyboardArrowDown else Icons.AutoMirrored.Filled.KeyboardArrowRight,
                if (open) "收起" else "展开", tint = MaterialTheme.colorScheme.onSurfaceVariant,
            )
        }
        DropdownMenu(expanded = menu, onDismissRequest = { menu = false }) {
            if (g != null) {
                DropdownMenuItem(text = { Text("重命名") }, onClick = { menu = false; ask(GroupPrompt(renaming = g)) })
                DropdownMenuItem(text = { Text("删除分组", color = MaterialTheme.colorScheme.error) }, onClick = { menu = false; model.deleteGroup(g) })
            } else {
                DropdownMenuItem(text = { Text("新建分组") }, onClick = { menu = false; ask(GroupPrompt()) })
            }
            onArrange?.let { arrange -> DropdownMenuItem(text = { Text("排序和分组") }, onClick = { menu = false; arrange() }) }
        }
    }
    if (!open || rows.isEmpty()) return
    Surface(shape = RoundedCornerShape(14.dp), color = MaterialTheme.colorScheme.surfaceContainerHighest.copy(alpha = 0.5f), modifier = Modifier.padding(bottom = 12.dp)) {
        Column {
            rows.forEachIndexed { i, it ->
                androidx.compose.runtime.key(it.id) {
                    if (i > 0) HorizontalDivider(Modifier.padding(start = 60.dp), color = MaterialTheme.colorScheme.outlineVariant)
                    row(it)
                }
            }
        }
    }
}

/// 编辑's list: each group's name, then its computers, each with a handle. A computer dragged under another
/// group's name goes into that group; the names stay in their order.
@Composable
private fun ArrangeList(model: AppModel, all: List<Computer>, ask: (GroupPrompt) -> Unit) {
    val byId = all.associateBy { it.id }
    val keys = (model.computerGroups.map<String, String?> { it } + listOf(null)).flatMap { g ->
        listOf("g:" + (g ?: "")) + all.filter { model.groupOf[it.id] == g }.map { "c:" + it.id }
    }
    val save = { order: List<String> ->
        val o = order.toMutableList()
        // Nothing goes above the first name.
        while (o.firstOrNull()?.startsWith("c:") == true) {
            val t = o.indexOfFirst { it.startsWith("g:") }
            if (t < 0) break
            o.add(t, o.removeAt(0))
        }
        var group: String? = null
        val placed = mutableListOf<Pair<String, String?>>()
        for (k in o) {
            if (k.startsWith("g:")) group = k.drop(2).ifEmpty { null } else placed += k.drop(2) to group
        }
        model.arrange(placed)
    }
    OrderedSection("拖右边的把手排顺序，拖到哪个分组下面就进哪个分组。每组里在线的排在前面。", keys, { it }, save) { k, hold ->
        if (k.startsWith("g:")) {
            Text(
                k.drop(2).ifEmpty { "我的设备" }, style = MaterialTheme.typography.labelLarge,
                color = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(start = 16.dp, top = 14.dp, bottom = 8.dp),
            )
        } else {
            val c = byId[k.drop(2)]
            val off = c?.reach == Computer.Reach.OFFLINE
            Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(start = 16.dp)) {
                Icon(Icons.Outlined.Laptop, null, tint = if (off) MaterialTheme.colorScheme.onSurfaceVariant else MaterialTheme.colorScheme.primary)
                Spacer(Modifier.width(16.dp))
                Row(Modifier.weight(1f), verticalAlignment = Alignment.CenterVertically) {
                    Text(c?.name ?: k.drop(2), style = MaterialTheme.typography.bodyLarge, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false))
                    if (off) Text("  离线", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
                }
                Icon(
                    Icons.Filled.DragHandle, "拖动",
                    tint = MaterialTheme.colorScheme.onSurfaceVariant,
                    modifier = Modifier.handleDrag(hold).padding(horizontal = 16.dp, vertical = 16.dp),
                )
            }
        }
    }
    TextButton(onClick = { ask(GroupPrompt()) }) {
        Icon(Icons.Filled.CreateNewFolder, null)
        Spacer(Modifier.width(8.dp))
        Text("新建分组")
    }
}

/// A handle: pressed and moved, its row is dragged in the list, at once (no hold first).
private fun Modifier.handleDrag(hold: RowHold): Modifier = pointerInput(hold) {
    detectDragGestures(
        onDragStart = { hold.start() },
        onDragEnd = { hold.end(true) },
        onDragCancel = { hold.end(true) },
    ) { ch, d ->
        ch.consume()
        hold.drag(d.y)
    }
}

@Composable
private fun NewComputerRow(model: AppModel, c: Computer) {
    val failed = model.failure(c)
    var why by remember { mutableStateOf<ConnectFailure?>(null) }
    why?.let { f -> FailureSheet(model, c.name, f, { why = null }) { model.switchTo(c) } }
    Row(
        verticalAlignment = Alignment.CenterVertically,
        modifier = Modifier.fillMaxWidth().clickable(enabled = failed != null) { why = failed }.padding(horizontal = 16.dp, vertical = 10.dp),
    ) {
        Icon(Icons.Outlined.Laptop, null, tint = MaterialTheme.colorScheme.primary, modifier = Modifier.size(28.dp))
        Spacer(Modifier.width(16.dp))
        Column(Modifier.weight(1f)) {
            if (failed != null) FailureLabel(failed.label)
            Text(c.name, style = MaterialTheme.typography.bodyLarge, maxLines = 1, overflow = TextOverflow.Ellipsis)
            val code = if (model.connection.host.hostId == c.id) model.connection.approvalCode else ""
            if (failed == null) Text(if (code.isNotEmpty()) "在电脑上点允许，核对数字 $code" else if (model.dialing(c)) "正在连接…" else c.reachText, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        if (model.dialing(c)) FilledTonalButton(onClick = { model.disconnect() }) { Text("取消") }
        else FilledTonalButton(onClick = { model.switchTo(c) }) { Text("连接") }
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

/// Why a computer couldn't be connected to, what to do about it, and 重新连接.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun FailureSheet(model: AppModel, name: String, f: ConnectFailure, close: () -> Unit, retry: () -> Unit) {
    var signingIn by remember { mutableStateOf(false) }
    if (signingIn) {
        val done = { model.account.error = null; signingIn = false }
        Dialog(onDismissRequest = done, properties = DialogProperties(usePlatformDefaultWidth = false)) { SignInScreen(model, done) }
    }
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
            Button(onClick = { close(); retry() }, modifier = Modifier.fillMaxWidth().height(48.dp)) { Text("重新连接") }
            if (f.offerTailscale && !model.tailnet.status.running) {
                val context = LocalContext.current
                Spacer(Modifier.height(10.dp))
                FilledTonalButton(onClick = { close(); model.tailnet.login(context) }, modifier = Modifier.fillMaxWidth().height(48.dp)) { Text("用 Tailscale 登录") }
            }
            if (f.offerSignIn && model.offAccounts) {
                Spacer(Modifier.height(10.dp))
                FilledTonalButton(onClick = { signingIn = true }, modifier = Modifier.fillMaxWidth().height(48.dp)) { Text("登录") }
            }
        }
    }
}

/// 编辑: a computer's name on this phone, and how its desktop is watched from here. Only what was
/// changed becomes the computer's own; the rest follows the app's.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun ComputerEditSheet(model: AppModel, c: Computer, close: () -> Unit) {
    val prefs = LocalContext.current.getSharedPreferences("anyremote", android.content.Context.MODE_PRIVATE)
    val own = remember { model.prefsOf(c.id) }
    val mode0 = remember { PortraitMode.desktop(own.mode) }
    val privacy0 = remember { own.privacy ?: prefs.getBoolean("desktopPrivacy", true) }
    val screen0 = remember { if (mode0 == PortraitMode.REFLOW) "phone" else own.screen ?: "native" }
    var name by remember { mutableStateOf(c.name) }
    var privacy by remember { mutableStateOf(privacy0) }
    val sizes = listOf("1280x720", "1280x800", "1440x900", "1600x1000", "1920x1080")
    var screen by remember { mutableStateOf(if (screen0 == "phone" || screen0 == "native" || screen0 in sizes) screen0 else "custom") }
    // A resolution typed in (自定义). The Mac's virtual screen goes no further (platform.exactScreenMax).
    val sides = 640L..1920L
    var customW by remember { mutableStateOf((own.screenSize?.first ?: 1440L).toString()) }
    var customH by remember { mutableStateOf((own.screenSize?.second ?: 900L).toString()) }
    val customSize = run {
        val w = customW.toLongOrNull()
        val h = customH.toLongOrNull()
        if (w != null && h != null && w in sides && h in sides) "${w / 2 * 2}x${h / 2 * 2}" else null
    }
    val quiet = MaterialTheme.colorScheme.onSurfaceVariant

    fun save() {
        var p = own
        if (name.trim() != c.name) p = p.copy(name = name.trim().ifEmpty { null })
        if (privacy != privacy0) p = p.copy(privacy = privacy)
        val picked = if (screen == "custom") customSize ?: return else screen
        if (picked != screen0) {
            // A wide screen on an upright phone: all of it at once, unless another way was picked.
            val mode = if (picked == "phone") PortraitMode.REFLOW else if (mode0 == PortraitMode.REFLOW) PortraitMode.FIT_WIDTH else mode0
            p = p.copy(mode = mode.name, screen = picked.takeIf { it != "phone" && it != "native" })
        }
        model.setPrefs(c.id, p)
        close()
    }

    ModalBottomSheet(onDismissRequest = close, sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)) {
        Column(
            Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(horizontal = 24.dp)
                .imePadding().navigationBarsPadding().padding(bottom = 16.dp),
        ) {
            Text("编辑电脑", style = MaterialTheme.typography.titleLarge, fontWeight = FontWeight.SemiBold)
            Spacer(Modifier.height(12.dp))
            OutlinedTextField(
                name, { name = it }, label = { Text("名字") }, singleLine = true, modifier = Modifier.fillMaxWidth(),
                supportingText = { Text("只改这台手机上显示的名字，留空就用电脑自己的名字。") },
            )
            Spacer(Modifier.height(8.dp))
            Row(verticalAlignment = Alignment.CenterVertically) {
                Column(Modifier.weight(1f)) {
                    Text("隐私屏保")
                    Text("看整个桌面时，电脑自己的屏幕保持黑屏", style = MaterialTheme.typography.bodySmall, color = quiet)
                }
                Switch(privacy, { privacy = it })
            }
            Spacer(Modifier.height(16.dp))
            Text("桌面分辨率")
            Text("“电脑原来的”打开最快；其他的要等几秒，电脑屏幕会黑一下，退出后自动还原。目前只支持 Mac，电脑上的 AnyRemote 也要是新版。", style = MaterialTheme.typography.bodySmall, color = quiet)
            (listOf("phone" to "手机比例", "native" to "电脑原来的") + sizes.map { it to it.replace("x", " × ") } + ("custom" to "自定义")).forEach { (v, label) ->
                Row(Modifier.fillMaxWidth().clickable { screen = v }, verticalAlignment = Alignment.CenterVertically) {
                    RadioButton(selected = screen == v, onClick = { screen = v })
                    Text(label)
                }
            }
            if (screen == "custom") {
                val number = KeyboardOptions(keyboardType = KeyboardType.Number)
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    OutlinedTextField(customW, { customW = it }, Modifier.weight(1f), label = { Text("宽") }, singleLine = true, keyboardOptions = number, isError = customSize == null)
                    Text("×")
                    OutlinedTextField(customH, { customH = it }, Modifier.weight(1f), label = { Text("高") }, singleLine = true, keyboardOptions = number, isError = customSize == null)
                }
                if (customSize == null) {
                    Text("宽和高都要在 ${sides.first} 到 ${sides.last} 之间", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.error)
                }
            }
            Row(Modifier.fillMaxWidth().padding(top = 8.dp), horizontalArrangement = Arrangement.End) {
                TextButton(onClick = close) { Text("取消") }
                FilledTonalButton(onClick = { save() }, enabled = screen != "custom" || customSize != null) { Text("保存") }
            }
        }
    }
}
