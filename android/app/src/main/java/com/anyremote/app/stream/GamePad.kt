package com.anyremote.app.stream

import android.content.ClipData
import android.content.ClipboardManager
import android.content.SharedPreferences
import androidx.compose.ui.platform.LocalContext
import java.util.Base64
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.detectDragGestures
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.positionChange
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import com.anyremote.app.core.say
import kotlinx.serialization.Serializable
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json
import kotlin.math.roundToInt

@Serializable
internal data class GameKey(
    val id: String, val x: Float, val y: Float,
    val size: Float = 50f, val opacity: Float = 0.68f, val name: String = "",
) {
    companion object {
        val choices = listOf("m0", "m1", "m2", "shift", "space", "escape", "tab", "enter") +
            "bcefghijklmnopqrtuvxyz1234567890".map { it.toString() }

        fun bindingTitle(id: String): String {
            val label = title(id)
            val binding = when (id) {
                "m0" -> "LMB"
                "m1" -> "RMB"
                "m2" -> "MMB"
                else -> id.uppercase()
            }
            return if (label == binding) label else "$label · $binding"
        }

        fun title(id: String) = when (id) {
            "m0" -> say("攻击", "Attack")
            "m1" -> say("格挡", "Parry")
            "m2" -> say("锁定", "Lock")
            "shift" -> say("闪避", "Dodge")
            "escape" -> "Esc"
            else -> id.uppercase()
        }

        private val codec = Json { encodeDefaults = true }
        fun code(keys: List<GameKey>): String =
            "SR1-" + Base64.getEncoder().encodeToString(codec.encodeToString(keys).toByteArray())

        fun decode(text: String): List<GameKey>? = runCatching {
            val code = text.trim()
            require(code.startsWith("SR1-") && code.length <= 32768)
            val raw = Base64.getDecoder().decode(code.drop(4)).decodeToString()
            val keys = codec.decodeFromString<List<GameKey>>(raw)
            require(keys.size <= choices.size && keys.distinctBy { it.id }.size == keys.size)
            require(keys.all {
                it.id in choices && it.x in 0f..1f && it.y in 0f..1f && it.size in 40f..90f &&
                    it.opacity in .2f..1f && it.name.toByteArray().size <= 192
            })
            keys
        }.getOrNull()

        fun preset(wide: Boolean): List<GameKey> {
            if (wide) return silver
            val positions = listOf(.84f to .73f, .60f to .73f, .85f to .40f, .72f to .86f,
                .85f to .56f, .62f to .56f, .62f to .40f)
            return silver.zip(positions) { key, p -> key.copy(x = p.first, y = p.second) }
        }

        val silver = listOf(
            GameKey("m0", .88f, .72f, 64f), GameKey("m1", .73f, .72f),
            GameKey("m2", .90f, .34f), GameKey("shift", .80f, .91f),
            GameKey("e", .80f, .53f), GameKey("q", .67f, .52f), GameKey("f", .58f, .72f),
        )
    }
}

@Composable
internal fun GamePad(
    prefs: SharedPreferences,
    pointerVisible: Boolean,
    camera: (Boolean) -> Unit,
    look: (Offset) -> Unit,
    press: (String, Boolean) -> Unit,
    stick: @Composable (Boolean) -> Unit,
) {
    var autoMenu by remember { mutableStateOf(prefs.getBoolean("gameAutoMenu", false)) }
    var enabled by remember { mutableStateOf(false) }
    LifecycleEventEffect(Lifecycle.Event.ON_PAUSE) { enabled = false }
    BoxWithConstraints(Modifier.fillMaxSize(), contentAlignment = Alignment.TopCenter) {
        if (!enabled) {
            stick(false)
            Button(onClick = { enabled = true }, modifier = Modifier.padding(top = 6.dp)) {
                Text(say("游戏视角", "Game camera"))
            }
            return@BoxWithConstraints
        }
        fun setAuto(value: Boolean) {
            autoMenu = value
            prefs.edit().putBoolean("gameAutoMenu", value).apply()
        }
        if (autoMenu && pointerVisible) {
            Button(onClick = { setAuto(false) }, modifier = Modifier.padding(top = 6.dp)) {
                Text(say("恢复游戏视角", "Resume camera"))
            }
            return@BoxWithConstraints
        }
        DisposableEffect(Unit) {
            camera(true)
            onDispose { camera(false) }
        }
        val width = constraints.maxWidth.toFloat()
        val height = constraints.maxHeight.toFloat()
        if (width <= 0 || height <= 0) return@BoxWithConstraints
        val storage = if (width > height) "silver.wide" else "silver.tall"
        var keys by remember(storage) {
            val saved = prefs.getString(storage, null)?.let {
                runCatching { Json.decodeFromString<List<GameKey>>(it) }.getOrNull()
            }
            mutableStateOf(saved ?: GameKey.preset(width > height))
        }
        fun save(next: List<GameKey>) {
            keys = next
            prefs.edit().putString(storage, Json.encodeToString(next)).apply()
        }
        var speed by remember { mutableFloatStateOf(prefs.getFloat("gameCameraSpeed", 2f)) }
        var vertical by remember { mutableFloatStateOf(prefs.getFloat("gameCameraY", 2f)) }
        var rightOnly by remember { mutableStateOf(prefs.getBoolean("gameCameraRight", false)) }
        var hold by remember { mutableStateOf(prefs.getString("gameCameraHold", "").orEmpty()) }
        val held = remember { mutableMapOf<String, Int>() }
        fun button(id: String, down: Boolean) {
            val before = held[id] ?: 0
            val count = (before + if (down) 1 else -1).coerceAtLeast(0)
            held[id] = count
            if ((before == 0) != (count == 0)) press(id, down)
        }
        fun move(delta: Offset) = look(Offset(delta.x * speed, delta.y * vertical))
        var editing by remember { mutableStateOf(false) }
        var selected by remember(storage) { mutableStateOf<GameKey?>(null) }
        var adding by remember { mutableStateOf(false) }
        var reset by remember { mutableStateOf(false) }
        var tuning by remember { mutableStateOf(false) }
        if (editing) {
            Box(Modifier.fillMaxSize().background(Color.Black.copy(alpha = .32f)).clickable {})
        } else {
            Box(Modifier.fillMaxSize().pointerInput(speed, vertical, rightOnly, hold, width) {
                awaitEachGesture {
                    val first = awaitFirstDown()
                    val active = !rightOnly || first.position.x >= width / 2
                    first.consume()
                    var dragging = ""
                    try {
                        while (true) {
                            val change = awaitPointerEvent().changes.firstOrNull { it.id == first.id } ?: break
                            if (!change.pressed) break
                            val delta = change.positionChange()
                            if (active && delta != Offset.Zero) {
                                if (dragging.isEmpty() && hold.isNotEmpty()) {
                                    dragging = hold
                                    button(dragging, true)
                                }
                                move(delta / density)
                            }
                            change.consume()
                        }
                    } finally {
                        if (dragging.isNotEmpty()) button(dragging, false)
                    }
                }
            })
            stick(true)
        }
        Box(Modifier.fillMaxSize()) {
            keys.forEach { button ->
                key(storage, button.id) {
                    GameButton(button, width, height, editing, ::button, ::move, { selected = button }) { moved ->
                        save(keys.map { if (it.id == moved.id) moved else it })
                    }
                }
            }
        }
        Row(Modifier.padding(top = 6.dp).background(Color.Black.copy(alpha = .76f), CircleShape)) {
            if (editing) {
                Box {
                    TextButton(onClick = { adding = true }) { Text(say("添加", "Add"), color = Color.White) }
                    DropdownMenu(adding, { adding = false }) {
                        GameKey.choices.filter { id -> keys.none { it.id == id } }.forEach { id ->
                            DropdownMenuItem(text = { Text(GameKey.bindingTitle(id)) }, onClick = {
                                save(keys + GameKey(id, .48f, .40f))
                                adding = false
                            })
                        }
                    }
                }
                LayoutMenu(keys, { reset = true }, ::save)
            } else {
                TextButton(onClick = { enabled = false }) { Text(say("退出视角", "Exit camera"), color = Color.White) }
                TextButton(onClick = { tuning = true }) { Text(say("视角设置", "Camera"), color = Color.White) }
            }
            TextButton(onClick = { editing = !editing }) {
                Text(if (editing) say("完成", "Done") else say("编辑按键", "Edit keys"), color = Color.White)
            }
        }
        if (tuning) AlertDialog(
            onDismissRequest = { tuning = false },
            title = { Text(say("视角设置", "Camera")) },
            text = {
                Column(Modifier.verticalScroll(rememberScrollState())) {
                    val modes = listOf("" to say("仅移动鼠标", "Move only"), "m0" to say("按住左键", "Hold left"),
                        "m1" to say("按住右键", "Hold right"), "m2" to say("按住中键", "Hold middle"))
                    modes.forEach { (id, title) ->
                        Row(Modifier.fillMaxWidth().clickable {
                            hold = id
                            prefs.edit().putString("gameCameraHold", id).apply()
                        }.padding(vertical = 8.dp), verticalAlignment = Alignment.CenterVertically) {
                            RadioButton(hold == id, null)
                            Text(title, modifier = Modifier.padding(start = 12.dp))
                        }
                    }
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Checkbox(rightOnly, {
                            rightOnly = it
                            prefs.edit().putBoolean("gameCameraRight", it).apply()
                        })
                        Text(say("仅右半屏转视角", "Right half only"))
                    }
                    Row(verticalAlignment = Alignment.CenterVertically) {
                        Checkbox(autoMenu, { setAuto(it) })
                        Text(say("显示鼠标时收起按键", "Hide keys when cursor appears"))
                    }
                    Text(say("横向灵敏度", "Horizontal") + "  %.1f×".format(speed))
                    Slider(speed, { speed = it }, valueRange = .5f..4f, steps = 34,
                        onValueChangeFinished = { prefs.edit().putFloat("gameCameraSpeed", speed).apply() })
                    Text(say("纵向灵敏度", "Vertical") + "  %.1f×".format(vertical))
                    Slider(vertical, { vertical = it }, valueRange = .5f..4f, steps = 34,
                        onValueChangeFinished = { prefs.edit().putFloat("gameCameraY", vertical).apply() })
                }
            },
            confirmButton = { TextButton(onClick = { tuning = false }) { Text(say("完成", "Done")) } },
        )
        if (reset) AlertDialog(
            onDismissRequest = { reset = false },
            title = { Text(say("恢复白银之城默认布局？", "Restore Silver Palace layout?")) },
            confirmButton = { TextButton(onClick = { save(GameKey.preset(width > height)); reset = false }) { Text(say("恢复", "Reset")) } },
            dismissButton = { TextButton(onClick = { reset = false }) { Text(say("取消", "Cancel")) } },
        )
        selected?.let { item ->
            AlertDialog(
                onDismissRequest = { selected = null },
                title = { Text(GameKey.bindingTitle(item.id)) },
                text = {
                    Column(Modifier.verticalScroll(rememberScrollState())) {
                        OutlinedTextField(item.name, { if (it.toByteArray().size <= 192) selected = item.copy(name = it) },
                            placeholder = { Text(GameKey.title(item.id)) }, singleLine = true)
                        Text(say("大小", "Size"))
                        Slider(item.size, { selected = item.copy(size = it) }, valueRange = 40f..90f)
                        Text(say("不透明度", "Opacity"))
                        Slider(item.opacity, { selected = item.copy(opacity = it) }, valueRange = .2f..1f)
                    }
                },
                confirmButton = {
                    TextButton(onClick = {
                        save(keys.map { if (it.id == item.id) item else it })
                        selected = null
                    }) { Text(say("完成", "Done")) }
                },
                dismissButton = {
                    TextButton(onClick = { save(keys.filterNot { it.id == item.id }); selected = null }) {
                        Text(say("移除", "Remove"))
                    }
                },
            )
        }
    }
}

@Composable
private fun LayoutMenu(keys: List<GameKey>, reset: () -> Unit, save: (List<GameKey>) -> Unit) {
    val context = LocalContext.current
    var open by remember { mutableStateOf(false) }
    var importing by remember { mutableStateOf(false) }
    var code by remember { mutableStateOf("") }
    Box {
        TextButton(onClick = { open = true }) { Text(say("方案", "Layout"), color = Color.White) }
        DropdownMenu(open, { open = false }) {
            DropdownMenuItem(text = { Text(say("白银之城", "Silver Palace")) }, onClick = {
                open = false
                reset()
            })
            DropdownMenuItem(text = { Text(say("复制方案码", "Copy layout code")) }, onClick = {
                open = false
                context.getSystemService(ClipboardManager::class.java)
                    ?.setPrimaryClip(ClipData.newPlainText("SnowRemote", GameKey.code(keys)))
            })
            DropdownMenuItem(text = { Text(say("导入方案码", "Import layout code")) }, onClick = {
                open = false
                code = ""
                importing = true
            })
        }
    }
    if (importing) {
        val imported = remember(code) { GameKey.decode(code) }
        AlertDialog(
            onDismissRequest = { importing = false },
            title = { Text(say("替换当前悬浮按键", "Replace current buttons")) },
            text = {
                OutlinedTextField(code, { code = it }, singleLine = true, isError = code.isNotEmpty() && imported == null,
                    placeholder = { Text(say("粘贴方案码", "Paste layout code")) })
            },
            confirmButton = {
                TextButton(enabled = imported != null, onClick = { imported?.let(save); importing = false }) {
                    Text(say("导入", "Import"))
                }
            },
            dismissButton = { TextButton(onClick = { importing = false }) { Text(say("取消", "Cancel")) } },
        )
    }
}

@Composable
private fun GameButton(
    button: GameKey, width: Float, height: Float, editing: Boolean,
    press: (String, Boolean) -> Unit, dragLook: (Offset) -> Unit, select: () -> Unit, move: (GameKey) -> Unit,
) {
    val dragCamera by rememberUpdatedState(dragLook)
    var held by remember { mutableStateOf(false) }
    var drag by remember { mutableStateOf(Offset.Zero) }
    val r = with(LocalDensity.current) { button.size.dp.toPx() / 2 }
    val top = with(LocalDensity.current) { 58.dp.toPx() }
    fun center() = Offset(
        (button.x * width + drag.x).coerceAtLeast(r).coerceAtMost(width - r),
        (button.y * height + drag.y).coerceAtLeast(top + r).coerceAtMost(height - r),
    )
    val touch = if (editing) {
        Modifier.clickable(onClick = select).pointerInput(button, width, height) {
            detectDragGestures(onDragCancel = { drag = Offset.Zero }, onDragEnd = {
                val p = center()
                move(button.copy(x = p.x / width, y = p.y / height))
                drag = Offset.Zero
            }) { change, distance -> change.consume(); drag += distance }
        }
    } else {
        Modifier.pointerInput(button.id) {
            awaitEachGesture {
                val down = awaitFirstDown()
                down.consume()
                held = true
                press(button.id, true)
                try {
                    while (true) {
                        val change = awaitPointerEvent().changes.firstOrNull { it.id == down.id } ?: break
                        if (!change.pressed) break
                        if (button.id in listOf("m0", "m1", "m2")) {
                            val delta = change.positionChange()
                            if (delta != Offset.Zero) dragCamera(delta / density)
                        }
                        change.consume()
                    }
                } finally {
                    held = false
                    press(button.id, false)
                }
            }
        }
    }
    Box(Modifier.offset {
        val p = center()
        IntOffset((p.x - r).roundToInt(), (p.y - r).roundToInt())
    }.size(button.size.dp).alpha(if (held || editing) 1f else button.opacity)
        .background(if (held) Color.Blue else Color.Black, CircleShape)
        .border(1.dp, Color.White, CircleShape).then(touch), contentAlignment = Alignment.Center) {
        Text(button.name.ifEmpty { GameKey.title(button.id) }, color = Color.White, fontSize = 12.sp, maxLines = 1)
    }
}
