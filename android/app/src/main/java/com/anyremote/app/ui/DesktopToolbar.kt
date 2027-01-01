package com.anyremote.app.ui

import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.window.Popup
import androidx.compose.ui.window.PopupProperties
import com.anyremote.app.stream.LocalRowHeld
import com.anyremote.app.stream.Panel
import com.anyremote.app.stream.PanelRow
import com.anyremote.app.stream.PanelTile
import com.anyremote.app.stream.RowButton
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowLeft
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.Remove
import androidx.compose.material.icons.outlined.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.unit.dp
import com.anyremote.app.core.say
import com.anyremote.app.stream.EditableItem
import com.anyremote.app.stream.EditableLayout

internal enum class DeskTool(
    override val id: String, override val title: String, val icon: ImageVector,
    override val startsHidden: Boolean = false,
) : EditableItem {
    SCREEN("display", say("屏幕", "Screen"), Icons.Outlined.DesktopWindows),
    MOUSE("mouse", say("鼠标", "Mouse"), Icons.Outlined.Mouse, true),
    KEYS("keys", say("快捷键", "Keys"), Icons.Outlined.Tune),
    PASSWORD("password", say("密码", "Password"), Icons.Outlined.Key),
    KEYBOARD("keyboard", say("键盘", "Keyboard"), Icons.Outlined.Keyboard),
    ENTER("enter", say("回车", "Enter"), Icons.Outlined.KeyboardReturn, true),
    RIGHT("rightClick", say("右键", "Right click"), Icons.Outlined.AdsClick, true),
    DOUBLE("doubleClick", say("双击", "Double click"), Icons.Outlined.TouchApp, true);

    override val note: String? get() = null
    companion object {
        const val KEY = "desktopRow"
        fun layout(saved: String) = EditableLayout.of(entries, saved)
    }
}

@Composable
internal fun DesktopToolbar(
    layout: EditableLayout<DeskTool>, save: (EditableLayout<DeskTool>) -> Unit,
    typing: Boolean, active: DeskTool?, ready: Boolean, scale: Float, fill: Float,
    display: DesktopDisplay, zoom: (Float) -> Unit,
    vertical: Boolean = false,
    mouseIcon: ImageVector = DeskTool.MOUSE.icon,
    mouseTitle: String = DeskTool.MOUSE.title,
    back: () -> Unit, interact: () -> Unit, perform: (DeskTool) -> Unit,
    passwordMenu: @Composable () -> Unit,
) {
    var more by remember { mutableStateOf(false) }
    var screen by remember { mutableStateOf(false) }
    var edit by remember { mutableStateOf(false) }
    val visible = if (typing && DeskTool.KEYBOARD in layout.hidden) layout.visible + DeskTool.KEYBOARD else layout.visible
    val hidden = layout.hiddenItems.filterNot { typing && it == DeskTool.KEYBOARD }
    val customize = say("定制工具栏", "Customize toolbar")
    fun runTool(tool: DeskTool) {
        interact()
        more = false
        if (tool == DeskTool.SCREEN) screen = true else perform(tool)
    }
    val customizeBar = { more = false; screen = false; edit = true }
    val rowHeight = 60.dp
    val rowOffset = with(LocalDensity.current) { (rowHeight + 6.dp).roundToPx() }
    val cfg = LocalConfiguration.current
    val panelMax = if (vertical) (cfg.screenHeightDp.dp - 20.dp).coerceAtLeast(160.dp) else cfg.screenHeightDp.dp * 0.62f
    if (vertical) {
        val railWidth = 56.dp
        val railOffset = with(LocalDensity.current) { (railWidth + 8.dp).roundToPx() }
        val popupWidth = minOf(420.dp, (cfg.screenWidthDp.dp - railWidth - 24.dp).coerceAtLeast(260.dp))
        BoxWithConstraints(Modifier.fillMaxHeight().padding(horizontal = 4.dp, vertical = 6.dp)) {
            val count = visible.size + 2
            val fits = maxHeight >= 56.dp * count + 12.dp
            @Composable fun verticalTools() {
                visible.forEach { tool ->
                    key(tool) {
                        Box {
                            val hide = tool == DeskTool.KEYBOARD && typing
                            val icon = when {
                                hide -> Icons.Outlined.KeyboardHide
                                tool == DeskTool.MOUSE -> mouseIcon
                                else -> tool.icon
                            }
                            val label = when {
                                hide -> say("收起", "Hide")
                                tool == DeskTool.MOUSE -> mouseTitle
                                else -> tool.title
                            }
                            RowButton(48.dp, icon, label,
                                on = hide || tool == active || (tool == DeskTool.SCREEN && screen)) { runTool(tool) }
                            if (tool == DeskTool.PASSWORD) passwordMenu()
                        }
                    }
                }
            }
            Surface(shape = CircleShape, color = Color(0xFF1C1C1F)) {
                Column(
                    Modifier.width(railWidth).fillMaxHeight().padding(vertical = 6.dp),
                    verticalArrangement = if (fits) Arrangement.SpaceBetween else Arrangement.Top,
                    horizontalAlignment = Alignment.CenterHorizontally,
                ) {
                    RowButton(48.dp, Icons.AutoMirrored.Filled.ArrowBack, say("返回", "Back"), onClick = back)
                    Box {
                        RowButton(48.dp, Icons.Outlined.GridView, say("更多", "More"), on = more) {
                            interact()
                            more = true
                        }
                        if (DeskTool.PASSWORD in hidden) passwordMenu()
                    }
                    CompositionLocalProvider(LocalRowHeld provides customizeBar) {
                        if (fits) verticalTools()
                        else Column(
                            horizontalAlignment = Alignment.CenterHorizontally,
                            modifier = Modifier.weight(1f).verticalScroll(rememberScrollState()),
                        ) { verticalTools() }
                    }
                }
            }
            if (more || screen) {
                val dismiss = { more = false; screen = false }
                Popup(
                    alignment = Alignment.CenterEnd, offset = IntOffset(-railOffset, 0),
                    onDismissRequest = dismiss, properties = PopupProperties(focusable = true),
                ) {
                    Panel(Modifier.width(popupWidth), max = panelMax) {
                        if (screen) DesktopDisplayPanel(display, scale, fill, zoom, dismiss)
                        else {
                            val tiles = hidden.filter { ready || it != DeskTool.PASSWORD } + listOf(null)
                            tiles.chunked(4).forEach { row ->
                                PanelRow {
                                    row.forEach { tool ->
                                        if (tool == null) PanelTile(Icons.Outlined.Tune, customize, onClick = customizeBar)
                                        else {
                                            val icon = if (tool == DeskTool.MOUSE) mouseIcon else tool.icon
                                            val label = if (tool == DeskTool.MOUSE) mouseTitle else tool.title
                                            PanelTile(icon, label, on = tool == active) { runTool(tool) }
                                        }
                                    }
                                    repeat(4 - row.size) { Spacer(Modifier.weight(1f)) }
                                }
                            }
                        }
                    }
                }
            }
        }
    } else BoxWithConstraints(Modifier.fillMaxWidth().padding(horizontal = 8.dp, vertical = 6.dp)) {
        val barWidth = maxWidth
        val count = visible.size + 2
        val room = barWidth - 12.dp
        val fits = room >= 48.dp * count
        // Round down to whole pixels. Rounding each slot up can clip the last label.
        val cell = with(LocalDensity.current) {
            if (fits) (room.roundToPx() / count).toDp() else 48.dp
        }
        @Composable fun tools() {
            visible.forEach { tool ->
                key(tool) {
                    Box {
                        val hide = tool == DeskTool.KEYBOARD && typing
                        val icon = when {
                            hide -> Icons.Outlined.KeyboardHide
                            tool == DeskTool.MOUSE -> mouseIcon
                            else -> tool.icon
                        }
                        val label = when {
                            hide -> say("收起", "Hide")
                            tool == DeskTool.MOUSE -> mouseTitle
                            else -> tool.title
                        }
                        RowButton(cell, icon, label,
                            on = hide || tool == active || (tool == DeskTool.SCREEN && screen)) { runTool(tool) }
                        if (tool == DeskTool.PASSWORD) passwordMenu()
                    }
                }
            }
        }
        Surface(shape = CircleShape, color = Color(0xFF1C1C1F)) {
            Row(
                Modifier.fillMaxWidth().height(rowHeight).padding(horizontal = 6.dp),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically,
            ) {
                RowButton(cell, Icons.AutoMirrored.Filled.ArrowBack, say("返回", "Back"), onClick = back)
                Box {
                    RowButton(cell, Icons.Outlined.GridView, say("更多", "More"), on = more) {
                        interact()
                        more = true
                    }
                    if (DeskTool.PASSWORD in hidden) passwordMenu()
                }
                CompositionLocalProvider(LocalRowHeld provides customizeBar) {
                    if (fits) tools()
                    else Row(Modifier.weight(1f).horizontalScroll(rememberScrollState())) { tools() }
                }
            }
        }
        if (more || screen) {
            val dismiss = { more = false; screen = false }
            Popup(
                alignment = Alignment.BottomCenter, offset = IntOffset(0, -rowOffset),
                onDismissRequest = dismiss, properties = PopupProperties(focusable = true),
            ) {
                Panel(Modifier.width(barWidth + 16.dp), max = panelMax) {
                    if (screen) DesktopDisplayPanel(display, scale, fill, zoom, dismiss)
                    else {
                        // The editor remains reachable even with every action pinned.
                        val tiles = hidden.filter { ready || it != DeskTool.PASSWORD } + listOf(null)
                        tiles.chunked(4).forEach { row ->
                            PanelRow {
                                row.forEach { tool ->
                                    if (tool == null) PanelTile(Icons.Outlined.Tune, customize, onClick = customizeBar)
                                    else {
                                        val icon = if (tool == DeskTool.MOUSE) mouseIcon else tool.icon
                                        val label = if (tool == DeskTool.MOUSE) mouseTitle else tool.title
                                        PanelTile(icon, label, on = tool == active) { runTool(tool) }
                                    }
                                }
                                repeat(4 - row.size) { Spacer(Modifier.weight(1f)) }
                            }
                        }
                    }
                }
            }
        }
    }
    if (edit) AlertDialog(
        onDismissRequest = { edit = false },
        title = { Text(customize) },
        text = {
            Column(Modifier.verticalScroll(rememberScrollState())) {
                Text(say("返回和更多始终保留。移除的按钮可在更多中使用。", "Back and More stay pinned. Removed tools remain in More."))
                (layout.visible + layout.hiddenItems).forEach { tool ->
                    val index = layout.visible.indexOf(tool)
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Text(tool.title, Modifier.weight(1f))
                        if (index >= 0) {
                            IconButton({ save(layout.move(tool, -1)) }, enabled = index > 0) {
                                Icon(Icons.AutoMirrored.Filled.KeyboardArrowLeft, say("左移", "Move left") + " " + tool.title)
                            }
                            IconButton({ save(layout.move(tool, 1)) }, enabled = index < layout.visible.lastIndex) {
                                Icon(Icons.AutoMirrored.Filled.KeyboardArrowRight, say("右移", "Move right") + " " + tool.title)
                            }
                            IconButton({ save(layout.hide(tool)) }) {
                                Icon(Icons.Filled.Remove, say("移除", "Remove") + " " + tool.title)
                            }
                        } else IconButton({ save(layout.append(tool)) }) {
                            Icon(Icons.Filled.Add, say("添加", "Add") + " " + tool.title)
                        }
                    }
                }
            }
        },
        dismissButton = { TextButton({ save(layout.standard) }) { Text(say("恢复默认", "Reset")) } },
        confirmButton = { TextButton({ edit = false }) { Text(say("完成", "Done")) } },
    )
}
