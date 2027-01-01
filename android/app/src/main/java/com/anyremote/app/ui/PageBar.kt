package com.anyremote.app.ui

import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.SwipeToDismissBox
import androidx.compose.material3.SwipeToDismissBoxValue
import androidx.compose.material3.rememberSwipeToDismissBoxState
import androidx.compose.runtime.key
import com.anyremote.app.core.HostInfo
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.gestures.detectVerticalDragGestures
import androidx.compose.foundation.gestures.rememberScrollableState
import androidx.compose.foundation.gestures.scrollable
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.automirrored.outlined.ArrowBack
import androidx.compose.material.icons.filled.Checklist
import androidx.compose.material.icons.filled.DragHandle
import androidx.compose.material.icons.filled.KeyboardArrowDown
import androidx.compose.material.icons.outlined.Close
import androidx.compose.material.icons.outlined.Search
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.foundation.text.BasicText
import androidx.compose.foundation.text.TextAutoSize
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.BorderStroke
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.unit.sp
import com.anyremote.app.core.say
import androidx.compose.material3.TopAppBar
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.luminance
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.AnnotatedString
import androidx.compose.ui.text.SpanStyle
import androidx.compose.ui.text.buildAnnotatedString
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import androidx.compose.ui.window.DialogWindowProvider
import androidx.compose.ui.zIndex
import androidx.core.view.WindowCompat
import com.anyremote.app.core.AppModel
import com.anyremote.app.core.Computer
import com.anyremote.app.core.ListSort
import com.anyremote.app.core.lists
import com.anyremote.app.core.tools
import kotlin.math.roundToInt

/// Search and 排序, the same on every page that has them: icons at the top right. A tap on the
/// magnifier turns the bar into a field with 取消.
class PageBarState {
    var query by mutableStateOf("")
    var searching by mutableStateOf(false)
    var sorting by mutableStateOf(false)
    val q: String get() = if (searching) query.trim() else ""
    fun endSearch() { searching = false; query = "" }
}

@Composable
fun rememberPageBar(): PageBarState = remember { PageBarState() }

@Composable
internal fun PageHeader(title: String, actions: @Composable RowScope.() -> Unit = {}) {
    Row(
        Modifier.fillMaxWidth().background(MaterialTheme.colorScheme.background).statusBarsPadding().heightIn(min = 58.dp).padding(horizontal = 16.dp)
            .scrollable(rememberScrollableState { 0f }, Orientation.Vertical),
        verticalAlignment = Alignment.CenterVertically,
    ) {
        BasicText(
            title, modifier = Modifier.weight(1f).padding(end = 8.dp).semantics { heading() },
            style = MaterialTheme.typography.headlineMedium.copy(color = MaterialTheme.colorScheme.onSurface, fontWeight = FontWeight.Bold),
            autoSize = TextAutoSize.StepBased(minFontSize = 18.sp, maxFontSize = 30.sp, stepSize = 1.sp),
            maxLines = 1, overflow = TextOverflow.Ellipsis,
        )
        actions()
    }
}

@Composable
fun SearchTopBar(state: PageBarState, hint: String, onSelect: (() -> Unit)? = null) {
    BackHandler { state.endSearch() }
    val focus = remember { FocusRequester() }
    val keyboard = LocalFocusManager.current
    val colors = MaterialTheme.colorScheme
    LaunchedEffect(Unit) { focus.requestFocus() }
    Row(Modifier.fillMaxWidth().background(MaterialTheme.colorScheme.background).statusBarsPadding().heightIn(min = 58.dp).padding(start = 16.dp, end = 4.dp),
        verticalAlignment = Alignment.CenterVertically) {
        BasicTextField(
            value = state.query, onValueChange = { state.query = it }, singleLine = true,
            keyboardOptions = KeyboardOptions(imeAction = ImeAction.Search),
            keyboardActions = KeyboardActions(onSearch = { keyboard.clearFocus() }),
            textStyle = MaterialTheme.typography.bodyLarge.copy(color = colors.onSurface),
            cursorBrush = SolidColor(colors.primary),
            modifier = Modifier.weight(1f).focusRequester(focus),
            decorationBox = { field ->
                Row(Modifier.fillMaxWidth().background(colors.surfaceContainerHighest, RoundedCornerShape(13.dp))
                    .heightIn(min = 42.dp).padding(start = 10.dp, end = 4.dp), verticalAlignment = Alignment.CenterVertically) {
                    Icon(Icons.Outlined.Search, null, tint = colors.onSurfaceVariant)
                    Spacer(Modifier.width(6.dp))
                    Box(Modifier.weight(1f)) {
                        if (state.query.isEmpty()) Text(hint, color = colors.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
                        field()
                    }
                    if (state.query.isNotEmpty()) IconButton(onClick = { state.query = ""; focus.requestFocus() }, modifier = Modifier.size(42.dp)) {
                        Icon(Icons.Outlined.Close, say("清除", "Clear"), Modifier.size(18.dp), tint = colors.onSurfaceVariant)
                    }
                }
            },
        )
        if (onSelect != null) IconButton(onClick = onSelect) {
            Icon(Icons.Filled.Checklist, say("选择搜索结果", "Select results"))
        }
        TextButton(onClick = { state.endSearch() }) { Text(say("取消", "Cancel"), fontSize = 16.sp) }
    }
}

@Composable
fun TabTopBar(title: String, state: PageBarState, hint: String, sorts: Boolean = true, actions: @Composable RowScope.() -> Unit) {
    if (state.searching) return SearchTopBar(state, hint)
    PageHeader(title) {
        if (state.sorting) {
            BackHandler { state.sorting = false }
            TextButton(onClick = { state.sorting = false }) { Text(say("完成", "Done"), fontWeight = FontWeight.SemiBold) }
            return@PageHeader
        }
        Surface(shape = CircleShape, color = MaterialTheme.colorScheme.surfaceContainerHigh,
            contentColor = MaterialTheme.colorScheme.onSurface, shadowElevation = 1.dp,
            border = BorderStroke(.6.dp, MaterialTheme.colorScheme.outlineVariant)) {
            Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(horizontal = 4.dp)) {
                IconButton(onClick = { state.searching = true }) { Icon(Icons.Outlined.Search, hint) }
                if (sorts) IconButton(onClick = { state.sorting = true }) { Icon(Icons.Filled.Checklist, say("排序和管理", "Sort and manage")) }
                actions()
            }
        }
    }
}

/// The bar of a page opened over another for one computer (会话, 电脑文件, 端口转发): back, and whose it is.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun ComputerPageBar(title: String, computer: String, back: () -> Unit, actions: @Composable RowScope.() -> Unit = {}) = TopAppBar(
    navigationIcon = { IconButton(onClick = back) { Icon(Icons.AutoMirrored.Outlined.ArrowBack, "返回") } },
    title = {
        Column {
            Text(title, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.SemiBold)
            if (computer.isNotEmpty()) Text(computer, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
        }
    },
    actions = actions,
)

/// A computer's section header on 窗口 and 终端: a dot, its name, whether it is reachable, and what can
/// be done with it at the right. With open, a tap on the name folds what is under it.
@Composable
fun ComputerHeader(
    name: String, state: String, on: Boolean, open: Boolean? = null, onOpen: (Boolean) -> Unit = {}, trailing: @Composable () -> Unit = {},
) = Row(
    verticalAlignment = Alignment.CenterVertically,
    modifier = Modifier.fillMaxWidth().padding(start = 32.dp, end = 16.dp, top = 12.dp).heightIn(min = 44.dp),
) {
    val fold = if (open == null) Modifier else Modifier.clip(RoundedCornerShape(8.dp))
        .clickable(onClickLabel = if (open) "收起" else "展开", role = Role.Button) { onOpen(!open) }
    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.weight(1f).then(fold).heightIn(min = 44.dp)) {
        Box(Modifier.size(7.dp).background(if (on) Color(0xFF30D158) else MaterialTheme.colorScheme.outline, CircleShape))
        Spacer(Modifier.width(7.dp))
        Text(name, style = MaterialTheme.typography.titleSmall, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f, fill = false))
        Spacer(Modifier.width(7.dp))
        if (state.isEmpty()) CircularProgressIndicator(Modifier.size(14.dp), strokeWidth = 2.dp)
        else Text(state, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        if (open != null) Icon(
            if (open) Icons.Filled.KeyboardArrowDown else Icons.AutoMirrored.Filled.KeyboardArrowRight,
            if (open) "已展开" else "已收起", tint = MaterialTheme.colorScheme.onSurfaceVariant, modifier = Modifier.padding(start = 4.dp).size(20.dp),
        )
    }
    trailing()
}

/// How a computer is, in its header; "" while connecting (it spins).
fun headerState(model: AppModel, c: Computer): String = when {
    c.id in model.tools.waking -> "正在唤醒…"
    model.connection.connecting && c.id == currentComputer(model) -> ""
    else -> c.stateText
}

/// 在线, 正在查找… or 离线, in a header.
val Computer.stateText: String get() = if (found) "在线" else reachText

/// One row of a card drawn row by row, in a lazy list.
@Composable
fun CardPart(first: Boolean, last: Boolean, modifier: Modifier = Modifier, content: @Composable () -> Unit) {
    val r = 14.dp
    Column(
        modifier.padding(horizontal = 16.dp).fillMaxWidth()
            .clip(RoundedCornerShape(if (first) r else 0.dp, if (first) r else 0.dp, if (last) r else 0.dp, if (last) r else 0.dp))
            .background(MaterialTheme.colorScheme.surfaceContainer),
    ) {
        if (!first) HorizontalDivider(Modifier.padding(start = 16.dp, end = 16.dp), color = MaterialTheme.colorScheme.outlineVariant)
        content()
    }
}

/// A row that a swipe to the left acts on: takes it off the list, or asks first. id: whose row it is,
/// so that the one after it doesn't take over a swipe.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SwipeRow(id: Any, label: String, enabled: Boolean = true, action: () -> Unit, content: @Composable () -> Unit) = key(id) {
    val now by rememberUpdatedState(action)
    // Never settles open: the list redraws without the row, or the question is asked over it.
    val state = rememberSwipeToDismissBoxState(
        confirmValueChange = { if (it == SwipeToDismissBoxValue.EndToStart) now(); false },
        positionalThreshold = { it / 2 }, // not by a brush of the finger
    )
    SwipeToDismissBox(
        state, enableDismissFromStartToEnd = false, gesturesEnabled = enabled,
        backgroundContent = {
            Box(contentAlignment = Alignment.CenterEnd, modifier = Modifier.fillMaxSize().background(MaterialTheme.colorScheme.error).padding(end = 20.dp)) {
                Text(label, color = Color.White)
            }
        },
    ) { Box(Modifier.fillMaxWidth().background(MaterialTheme.colorScheme.surfaceContainer)) { content() } }
}

/// The part of a name a search found, marked.
@Composable
fun found(q: String, s: String): AnnotatedString {
    val at = if (q.isEmpty()) -1 else s.indexOf(q, ignoreCase = true)
    if (at < 0) return AnnotatedString(s)
    return buildAnnotatedString {
        append(s)
        addStyle(SpanStyle(color = MaterialTheme.colorScheme.primary, fontWeight = FontWeight.SemiBold), at, at + q.length)
    }
}

class SortGroup(val list: String, val header: @Composable () -> Unit, val items: List<SortItem>)
class SortItem(val id: String, val name: String, val icon: @Composable () -> Unit)

/// Where a row dragged `by` rows' heights from place `from` goes, of `count`.
internal fun dragTarget(from: Int, by: Float, count: Int): Int = (from + by.roundToInt()).coerceIn(0, count - 1)

/// 排序 on 窗口 and 终端: how to order, then the same things to drag when it's 手动.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun SortPage(model: AppModel, sort: ListSort, onSort: (ListSort) -> Unit, groups: List<SortGroup>, modifier: Modifier = Modifier) {
    Column(modifier.fillMaxSize().verticalScroll(rememberScrollState()).padding(bottom = 24.dp)) {
        SingleChoiceSegmentedButtonRow(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 8.dp)) {
            ListSort.entries.forEachIndexed { i, s ->
                SegmentedButton(sort == s, { onSort(s) }, SegmentedButtonDefaults.itemShape(i, ListSort.entries.size), icon = {}) { Text(s.label) }
            }
        }
        groups.forEach { g ->
            g.header()
            Surface(shape = RoundedCornerShape(14.dp), color = MaterialTheme.colorScheme.surfaceContainer, contentColor = MaterialTheme.colorScheme.onSurface, modifier = Modifier.padding(horizontal = 16.dp).fillMaxWidth()) {
                DragList(g.items, sort == ListSort.MANUAL) { model.lists.keep(g.list, it) }
            }
        }
        if (sort == ListSort.MANUAL && groups.isNotEmpty()) Text(
            "按住右侧图标上下拖动即可调整顺序。", style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant,
            modifier = Modifier.padding(horizontal = 32.dp, vertical = 8.dp),
        )
    }
}

@Composable
private fun DragList(items: List<SortItem>, on: Boolean, keep: (List<String>) -> Unit) {
    val rowHeight = 56.dp
    val px = with(LocalDensity.current) { rowHeight.toPx() }
    var dragged by remember { mutableStateOf<String?>(null) }
    var by by remember { mutableFloatStateOf(0f) }
    val now by rememberUpdatedState(items)
    val haptic = LocalHapticFeedback.current
    val from = items.indexOfFirst { it.id == dragged }
    val to = if (from < 0) -1 else dragTarget(from, by / px, items.size)
    Column {
        items.forEachIndexed { i, item ->
            val shift = when {
                i == from -> by
                from < 0 -> 0f
                i in (from + 1)..to -> -px
                i in to until from -> px
                else -> 0f
            }
            Row(
                verticalAlignment = Alignment.CenterVertically,
                modifier = Modifier.zIndex(if (i == from) 1f else 0f).offset { IntOffset(0, shift.roundToInt()) }.fillMaxWidth().height(rowHeight)
                    .background(if (i == from) MaterialTheme.colorScheme.surfaceContainerHighest else MaterialTheme.colorScheme.surfaceContainer)
                    .padding(start = 16.dp, end = 4.dp),
            ) {
                Box(Modifier.size(34.dp), contentAlignment = Alignment.Center) { item.icon() }
                Spacer(Modifier.width(12.dp))
                Text(item.name, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
                if (on) Box(
                    contentAlignment = Alignment.Center,
                    modifier = Modifier.size(48.dp).pointerInput(item.id) {
                        detectVerticalDragGestures(
                            onDragStart = { by = 0f; dragged = item.id; haptic.performHapticFeedback(HapticFeedbackType.LongPress) },
                            onDragEnd = {
                                val ids = now.map { it.id }
                                val start = ids.indexOf(item.id)
                                if (start >= 0) keep((ids - item.id).toMutableList().apply { add(dragTarget(start, by / px, ids.size), item.id) })
                                dragged = null
                            },
                            onDragCancel = { dragged = null },
                        ) { change, d -> change.consume(); by += d }
                    },
                ) { Icon(Icons.Filled.DragHandle, "拖动 ${item.name}", tint = MaterialTheme.colorScheme.onSurfaceVariant) }
            }
        }
    }
}

/// The clock and signal over a page that fills the screen: dark on a light page. A dialog's window
/// starts with white ones, whatever the page is.
@Composable
internal fun PageStatusBar() {
    val view = LocalView.current
    val light = MaterialTheme.colorScheme.background.luminance() > 0.5f
    SideEffect {
        val window = (view.parent as? DialogWindowProvider)?.window ?: return@SideEffect
        WindowCompat.getInsetsController(window, view).run {
            isAppearanceLightStatusBars = light
            isAppearanceLightNavigationBars = light
        }
    }
}

/// The connected computer as the lists have it, also when it was dialed by address and isn't in them.
fun computerOf(model: AppModel, host: HostInfo): Computer =
    model.computers.let { (mine, near) -> mine + near }.firstOrNull { it.id == host.hostId }
        ?: Computer(host.hostId, host.hostname.ifEmpty { "这台电脑" }, Computer.Reach.LAN)
