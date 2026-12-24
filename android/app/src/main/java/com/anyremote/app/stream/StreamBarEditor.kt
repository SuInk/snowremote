package com.anyremote.app.stream

import androidx.compose.ui.platform.LocalContext
import android.content.Context
import androidx.compose.ui.semantics.Role
import androidx.compose.foundation.selection.toggleable
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectVerticalDragGestures
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.VolumeUp
import androidx.compose.material.icons.filled.AddCircle
import androidx.compose.material.icons.filled.ArrowDownward
import androidx.compose.material.icons.filled.ArrowUpward
import androidx.compose.material.icons.filled.DragHandle
import androidx.compose.material.icons.filled.Mic
import androidx.compose.material.icons.filled.RemoveCircle
import androidx.compose.material.icons.outlined.AddToHomeScreen
import androidx.compose.material.icons.outlined.AutoAwesome
import androidx.compose.material.icons.outlined.AdsClick
import androidx.compose.material.icons.outlined.NetworkCheck
import androidx.compose.material.icons.outlined.AttachFile
import androidx.compose.material.icons.outlined.ContentPaste
import androidx.compose.material.icons.outlined.GridView
import androidx.compose.material.icons.outlined.HighQuality
import androidx.compose.material.icons.outlined.HorizontalSplit
import androidx.compose.material.icons.outlined.Keyboard
import androidx.compose.material.icons.outlined.KeyboardCommandKey
import androidx.compose.material.icons.outlined.Mouse
import androidx.compose.material.icons.outlined.Share
import androidx.compose.material.icons.outlined.DesktopWindows
import androidx.compose.material.icons.outlined.StayCurrentPortrait
import androidx.compose.material.icons.outlined.SwapHoriz
import androidx.compose.material.icons.outlined.ViewColumn
import androidx.compose.material.icons.outlined.VisibilityOff
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.SegmentedButtonDefaults
import androidx.compose.material3.SingleChoiceSegmentedButtonRow
import androidx.compose.material3.Switch
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.unit.dp
import androidx.compose.ui.zIndex

val StreamBarItem.icon: ImageVector
    get() = when (this) {
        StreamBarItem.APPS -> Icons.Outlined.GridView
        StreamBarItem.SKYDIVE -> Icons.Outlined.AutoAwesome
        StreamBarItem.VOICE -> Icons.Filled.Mic
        StreamBarItem.QUALITY -> Icons.Outlined.HighQuality
        StreamBarItem.SOUND -> Icons.AutoMirrored.Outlined.VolumeUp
        StreamBarItem.DISPLAY -> Icons.Outlined.DesktopWindows
        StreamBarItem.MOUSE -> Icons.Outlined.Mouse
        StreamBarItem.SPLIT -> Icons.Outlined.HorizontalSplit
        StreamBarItem.KEYS -> Icons.Outlined.KeyboardCommandKey
        StreamBarItem.FILES -> Icons.Outlined.AttachFile
        StreamBarItem.KEYBOARD -> Icons.Outlined.Keyboard
        StreamBarItem.ENTER -> Icons.Filled.ArrowUpward
        StreamBarItem.PASTE -> Icons.Outlined.ContentPaste
        StreamBarItem.RIGHT_CLICK -> Icons.Outlined.AdsClick
        StreamBarItem.PRIVACY -> Icons.Outlined.VisibilityOff
        StreamBarItem.HOME -> Icons.Outlined.AddToHomeScreen
        StreamBarItem.SHARE -> Icons.Outlined.Share
    }

val DisplayItem.icon: ImageVector
    get() = when (this) {
        DisplayItem.REFLOW -> Icons.Outlined.StayCurrentPortrait
        DisplayItem.COLUMNS -> Icons.Outlined.ViewColumn
        DisplayItem.FIT_WIDTH -> Icons.Outlined.SwapHoriz
        DisplayItem.QUALITY -> Icons.Outlined.HighQuality
        DisplayItem.SOUND -> Icons.AutoMirrored.Outlined.VolumeUp
        DisplayItem.PRIVACY -> Icons.Outlined.VisibilityOff
        DisplayItem.NETWORK -> Icons.Outlined.NetworkCheck
        DisplayItem.HOME -> Icons.Outlined.AddToHomeScreen
        DisplayItem.SHARE -> Icons.Outlined.Share
    }

enum class EditorPart(val title: String) { BAR("底栏"), DISPLAY("「显示」里的选项") }

/// 编辑布局 from 我的, on no picture: what is kept on the phone, and changed there.
@Composable
fun SavedStreamBarEditor(big: Boolean, onBig: (Boolean) -> Unit, onDismiss: () -> Unit) {
    val prefs = LocalContext.current.getSharedPreferences("anyremote", Context.MODE_PRIVATE)
    var bar by remember { mutableStateOf(StreamBarLayout.of(prefs.getString(StreamBarLayout.KEY, null).orEmpty())) }
    var display by remember { mutableStateOf(DisplayLayout.of(prefs.getString(DisplayLayout.KEY, null).orEmpty())) }
    StreamBarEditor(
        EditorPart.BAR,
        bar, { bar = it; prefs.edit().putString(StreamBarLayout.KEY, it.saved).apply() },
        display, { display = it; prefs.edit().putString(DisplayLayout.KEY, it.saved).apply() },
        big, onBig, onDismiss,
    )
}

/// 编辑布局: what the row, and 显示, have, each in a list. Everything is a tap (arrows, hide, add);
/// the handle drags too. Changes show at once and stay on this phone.
@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun StreamBarEditor(
    start: EditorPart,
    bar: EditableLayout<StreamBarItem>, onBar: (EditableLayout<StreamBarItem>) -> Unit,
    display: EditableLayout<DisplayItem>, onDisplay: (EditableLayout<DisplayItem>) -> Unit,
    big: Boolean, onBig: (Boolean) -> Unit,
    onDismiss: () -> Unit,
) {
    var part by remember { mutableStateOf(start) }
    ModalBottomSheet(onDismissRequest = onDismiss, sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)) {
        Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(start = 20.dp, end = 8.dp)) {
            Text("编辑布局", style = MaterialTheme.typography.titleLarge, modifier = Modifier.weight(1f))
            TextButton(onClick = onDismiss) { Text("完成") }
        }
        SingleChoiceSegmentedButtonRow(Modifier.fillMaxWidth().padding(horizontal = 20.dp, vertical = 4.dp)) {
            EditorPart.entries.forEachIndexed { i, p ->
                SegmentedButton(selected = part == p, onClick = { part = p }, shape = SegmentedButtonDefaults.itemShape(i, EditorPart.entries.size)) {
                    Text(p.title, maxLines = 1)
                }
            }
        }
        if (part == EditorPart.BAR) {
            BigButtonsRow(big, onBig)
        }
        when (part) {
            EditorPart.BAR -> LayoutList(
                bar, StreamBarItem::icon,
                "越靠上越靠左。点箭头换位置，也可以按住拖动。按钮多了可以左右滑。「返回」一直都在；藏起「显示」后，底栏上会有「编辑布局」。", onBar,
            )
            EditorPart.DISPLAY -> LayoutList(
                display, DisplayItem::icon, "点箭头换位置，也可以按住拖动。「编辑布局」一直都在。", onDisplay,
            )
        }
    }
}

@Composable
private fun <T : EditableItem> LayoutList(layout: EditableLayout<T>, icon: (T) -> ImageVector, footer: String, onChange: (EditableLayout<T>) -> Unit) {
    val current by rememberUpdatedState(layout)
    val change by rememberUpdatedState(onChange)
    var held by remember { mutableStateOf<T?>(null) }
    var shift by remember { mutableFloatStateOf(0f) }
    var rowHeight by remember { mutableIntStateOf(0) }
    val shown = layout.visible
    val muted = MaterialTheme.colorScheme.onSurfaceVariant
    Column(Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(horizontal = 12.dp).padding(bottom = 16.dp)) {
        Text("显示的", style = MaterialTheme.typography.labelLarge, color = muted, modifier = Modifier.padding(horizontal = 8.dp, vertical = 8.dp))
        shown.forEach { item ->
            key(item) {
                val lifted = held == item
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    modifier = Modifier
                        .fillMaxWidth()
                        .heightIn(min = 56.dp)
                        .onSizeChanged { rowHeight = it.height }
                        .zIndex(if (lifted) 1f else 0f)
                        .graphicsLayer { translationY = if (lifted) shift else 0f }
                        .then(if (lifted) Modifier.background(MaterialTheme.colorScheme.surfaceContainerHighest, MaterialTheme.shapes.medium) else Modifier),
                ) {
                    Name(item, icon(item), Modifier.weight(1f))
                    IconButton(onClick = { onChange(layout.move(item, -1)) }, enabled = item != shown.first()) {
                        Icon(Icons.Filled.ArrowUpward, "上移${item.title}")
                    }
                    IconButton(onClick = { onChange(layout.move(item, 1)) }, enabled = item != shown.last()) {
                        Icon(Icons.Filled.ArrowDownward, "下移${item.title}")
                    }
                    IconButton(onClick = { onChange(layout.hide(item)) }) {
                        Icon(Icons.Filled.RemoveCircle, "隐藏${item.title}", tint = MaterialTheme.colorScheme.error)
                    }
                    Icon(
                        Icons.Filled.DragHandle, null, tint = muted,
                        modifier = Modifier.size(44.dp).padding(10.dp).pointerInput(item) {
                            detectVerticalDragGestures(
                                onDragStart = { held = item; shift = 0f },
                                onDragEnd = { held = null },
                                onDragCancel = { held = null },
                            ) { ch, dy ->
                                ch.consume()
                                shift += dy
                                // Past half of the next row: the two change places.
                                val step = if (shift > rowHeight / 2f) 1 else if (shift < -rowHeight / 2f) -1 else 0
                                if (step != 0) {
                                    val next = current.move(item, step)
                                    if (next != current) {
                                        change(next)
                                        shift -= step * rowHeight
                                    }
                                }
                            }
                        },
                    )
                }
            }
        }
        Text(
            footer,
            style = MaterialTheme.typography.bodySmall, color = muted, modifier = Modifier.padding(horizontal = 8.dp, vertical = 8.dp),
        )
        if (layout.hiddenItems.isNotEmpty()) {
            HorizontalDivider(Modifier.padding(vertical = 4.dp))
            Text("没显示的", style = MaterialTheme.typography.labelLarge, color = muted, modifier = Modifier.padding(horizontal = 8.dp, vertical = 8.dp))
            layout.hiddenItems.forEach { item ->
                Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().heightIn(min = 56.dp)) {
                    Name(item, icon(item), Modifier.weight(1f))
                    IconButton(onClick = { onChange(layout.show(item)) }) {
                        Icon(Icons.Filled.AddCircle, "加回${item.title}", tint = Color(0xFF30D158))
                    }
                }
            }
        }
        HorizontalDivider(Modifier.padding(vertical = 4.dp))
        TextButton(
            onClick = { onChange(layout.standard) },
            enabled = layout != layout.standard,
            modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp),
        ) { Text("恢复默认") }
    }
}

@Composable
private fun Name(item: EditableItem, icon: ImageVector, modifier: Modifier) {
    Row(verticalAlignment = Alignment.CenterVertically, modifier = modifier) {
        Icon(icon, null, Modifier.padding(horizontal = 10.dp).size(22.dp))
        Column {
            Text(item.title)
            item.note?.let { Text(it, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant) }
        }
    }
}

/// 大按钮's switch, in 编辑布局 and in 我的: tapping anywhere on the row turns it.
@Composable
internal fun BigButtonsRow(on: Boolean, onChange: (Boolean) -> Unit) {
    Row(
        verticalAlignment = Alignment.CenterVertically,
        modifier = Modifier.fillMaxWidth().toggleable(on, role = Role.Switch, onValueChange = onChange).padding(horizontal = 16.dp, vertical = 10.dp),
    ) {
        Column(Modifier.weight(1f)) {
            Text("大按钮")
            Text(BigBar.NOTE, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
        }
        Switch(checked = on, onCheckedChange = null)
    }
}
