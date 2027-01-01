package com.anyremote.app.stream

import android.content.SharedPreferences
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.tween
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.detectDragGestures
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.KeyboardArrowDown
import androidx.compose.material.icons.filled.KeyboardArrowUp
import androidx.compose.material.icons.filled.UnfoldMore
import androidx.compose.material.icons.outlined.DragIndicator
import androidx.compose.material.icons.outlined.Mouse
import androidx.compose.material.icons.outlined.SportsEsports
import androidx.compose.material.icons.outlined.TouchApp
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.runtime.withFrameNanos
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.lifecycle.compose.LifecycleResumeEffect
import com.anyremote.app.core.say
import kotlinx.coroutines.delay
import kotlin.math.abs
import kotlin.math.cos
import kotlin.math.hypot
import kotlin.math.roundToInt
import kotlin.math.sin

/// Finger input mode on a remote screen: trackpad cursor, direct touch, or floating virtual joystick.
/// Matches the iPhone app's ControlMode (Joystick.swift).
enum class ControlMode(val id: String) {
    MOUSE("mouse"),
    TOUCH("touch"),
    JOYSTICK("joystick");

    // Even direct-tap stick layouts scroll at the visible cursor.
    val scrollsAtCursor: Boolean get() = this == MOUSE || this == JOYSTICK

    val title: String
        get() = when (this) {
            MOUSE -> say("鼠标", "Mouse")
            TOUCH -> say("触摸", "Touch")
            JOYSTICK -> say("摇杆", "Joystick")
        }

    val icon: ImageVector
        get() = when (this) {
            MOUSE -> Icons.Outlined.Mouse
            TOUCH -> Icons.Outlined.TouchApp
            JOYSTICK -> Icons.Outlined.SportsEsports
        }

    fun hint(action: JoystickAction): String = when (this) {
        MOUSE -> say(
            "单指滑动移动光标 · 轻点点击 · 双指滚动 · 长按拖动",
            "1-finger move · Tap to click · 2-finger scroll · Hold to drag",
        )
        TOUCH -> say(
            "直接点击目标位置 · 长按拖动 · 双指轻点触发右键",
            "Tap target to click · Hold to drag · 2-finger tap for right-click",
        )
        JOYSTICK -> when (action) {
            JoystickAction.DUAL -> say(
                "左摇杆控制移动 · 右摇杆移指针/滚轮/左右键 · 双手可同时推杆",
                "Left stick moves · Right stick steers cursor, scroll & clicks · Simultaneous dual-thumb",
            )
            JoystickAction.MOUSE -> say(
                "推杆移指针 · 按住左键拖拽/框选 · 右侧滑条滚轮",
                "Push stick to move · Hold Left to drag · Slide right strip to scroll",
            )
            JoystickAction.WASD, JoystickAction.ARROWS -> say(
                "左手自由轮盘移动 · 右手滑屏控鼠标/视角并点击",
                "Left thumb moves on free wheel · Right thumb moves cursor & clicks",
            )
        }
    }

    fun saveDesktop(prefs: SharedPreferences) {
        prefs.edit()
            .putString(DESKTOP_KEY, id)
            .putBoolean("desktopPointer", this == MOUSE)
            .apply()
    }

    fun saveRemoteDesktop(prefs: SharedPreferences) {
        prefs.edit().putString(REMOTE_DESKTOP_KEY, id).apply()
    }

    companion object {
        const val DESKTOP_KEY = "desktopControlMode"
        const val REMOTE_DESKTOP_KEY = "remoteDesktopControlMode"

        fun of(raw: String?): ControlMode? = entries.firstOrNull { it.id == raw }

        fun loadDesktop(prefs: SharedPreferences): ControlMode =
            of(prefs.getString(DESKTOP_KEY, null))
                ?: if (prefs.getBoolean("desktopPointer", true)) MOUSE else TOUCH

        fun loadRemoteDesktop(prefs: SharedPreferences): ControlMode =
            of(prefs.getString(REMOTE_DESKTOP_KEY, null)) ?: TOUCH
    }
}

/// Joystick layouts:
/// - DUAL: Standard dual-stick layout (left movement wheel + right pointer/buttons/wheel pad simultaneously).
/// - MOUSE: Right pointer pad only.
/// - WASD / ARROWS: Left movement wheel only, paired with right-hand trackpad screen.
enum class JoystickAction(val id: String) {
    DUAL("dual"),
    MOUSE("mouse"),
    WASD("wasd"),
    ARROWS("arrows");

    val title: String
        get() = when (this) {
            DUAL -> say("双摇杆", "Dual")
            MOUSE -> say("指针盘", "Pointer")
            WASD -> "WASD"
            ARROWS -> say("方向键", "Arrows")
        }

    val hasLeftStick: Boolean get() = this == DUAL || this == WASD || this == ARROWS
    val hasRightStick: Boolean get() = this == DUAL || this == MOUSE

    /// Screen acts as relative trackpad for the right thumb when only the left movement wheel is shown.
    val usesTrackpadScreen: Boolean get() = this == WASD || this == ARROWS

    val cardinalLabels: List<String>
        get() = when (this) {
            DUAL, MOUSE -> listOf("▲", "◀", "▼", "▶")
            WASD -> listOf("W", "A", "S", "D")
            ARROWS -> listOf("↑", "←", "↓", "→")
        }

    val cardinalKeys: List<String>
        get() = when (this) {
            DUAL, MOUSE -> emptyList()
            WASD -> listOf("w", "a", "s", "d")
            ARROWS -> listOf("up", "left", "down", "right")
        }

    fun save(prefs: SharedPreferences) {
        prefs.edit().putString(KEY, id).apply()
    }

    companion object {
        const val KEY = "joystickLayout"
        fun of(raw: String?): JoystickAction = entries.firstOrNull { it.id == raw } ?: DUAL
        fun load(prefs: SharedPreferences): JoystickAction = of(prefs.getString(KEY, null))
    }
}

/// Which keys the left stick sends in Dual Stick mode.
enum class LeftStickKeys(val id: String) {
    WASD("wasd"),
    ARROWS("arrows");

    val title: String
        get() = when (this) {
            WASD -> "WASD"
            ARROWS -> say("方向键", "Arrows")
        }

    val next: LeftStickKeys get() = if (this == WASD) ARROWS else WASD
    val asAction: JoystickAction get() = if (this == WASD) JoystickAction.WASD else JoystickAction.ARROWS

    fun save(prefs: SharedPreferences) {
        prefs.edit().putString(KEY, id).apply()
    }

    companion object {
        const val KEY = "joystickLeftKeys"
        fun of(raw: String?): LeftStickKeys = entries.firstOrNull { it.id == raw } ?: WASD
        fun load(prefs: SharedPreferences): LeftStickKeys = of(prefs.getString(KEY, null))
    }
}

/// Pointer sensitivity for the right virtual mouse stick.
enum class JoystickSpeed(val id: String, val multiplier: Float) {
    SLOW("slow", 0.6f),
    NORMAL("normal", 1.0f),
    FAST("fast", 1.6f);

    val title: String
        get() = when (this) {
            SLOW -> say("慢", "Slow")
            NORMAL -> say("标准", "Normal")
            FAST -> say("快", "Fast")
        }

    fun save(prefs: SharedPreferences) {
        prefs.edit().putString(KEY, id).apply()
    }

    companion object {
        const val KEY = "joystickSpeed"
        fun of(raw: String?): JoystickSpeed = entries.firstOrNull { it.id == raw } ?: NORMAL
        fun load(prefs: SharedPreferences): JoystickSpeed = of(prefs.getString(KEY, null))
    }
}

/// Pure thumbstick geometry and cursor velocity curve, shared with iOS (Joystick.swift).
object JoystickMath {
    const val MAX_TRAVEL_DP = 32f
    const val CURSOR_DEADZONE = 0.10f
    const val TAP_MAX_MS = 250L
    const val TAP_MAX_DEFLECTION = 0.18f

    fun deflection(dx: Float, dy: Float, maxTravelPx: Float): Offset {
        if (maxTravelPx <= 0f) return Offset.Zero
        val dist = hypot(dx, dy)
        if (dist <= 0f) return Offset.Zero
        val clamped = minOf(dist, maxTravelPx) / maxTravelPx
        return Offset((dx / dist) * clamped, (dy / dist) * clamped)
    }

    fun clampOriginOffset(dx: Float, dy: Float, maxShift: Float): Offset {
        val dist = hypot(dx, dy)
        if (dist <= maxShift || dist <= 0f) return Offset(dx, dy)
        val k = maxShift / dist
        return Offset(dx * k, dy * k)
    }

    fun stepCursor(
        cursor: Offset,
        deflection: Offset,
        dt: Float,
        aspect: Float = 1f,
        zoom: Float = 1f,
        speed: Float = 1f,
    ): Offset {
        val m = hypot(deflection.x, deflection.y)
        if (m <= CURSOR_DEADZONE || dt <= 0f) return cursor
        val dtClamped = minOf(dt, 0.1f)
        val u = (m - CURSOR_DEADZONE) / (1f - CURSOR_DEADZONE)
        val rate = (0.06f + 1.04f * u * u) * maxOf(0.2f, speed) / maxOf(zoom, 1f)
        val a = if (aspect.isFinite() && aspect > 0f) aspect.coerceIn(0.4f, 2.5f) else 1f
        val kx = if (a > 1f) 1f / a else 1f
        val ky = if (a < 1f) a else 1f
        val ux = deflection.x / m
        val uy = deflection.y / m
        return Offset(
            (cursor.x + ux * rate * kx * dtClamped).coerceIn(0f, 1f),
            (cursor.y + uy * rate * ky * dtClamped).coerceIn(0f, 1f),
        )
    }

    fun clampedCenter(
        normX: Float, normY: Float,
        areaW: Float, areaH: Float,
        widgetW: Float, widgetH: Float,
        margin: Float,
    ): Offset {
        if (areaW <= 0f || areaH <= 0f) return Offset(areaW * 0.78f, areaH * 0.72f)
        val minX = minOf(areaW / 2f, widgetW / 2f + margin)
        val maxX = maxOf(minX, areaW - widgetW / 2f - margin)
        val minY = minOf(areaH / 2f, widgetH / 2f + margin)
        val maxY = maxOf(minY, areaH - widgetH / 2f - margin)
        return Offset(
            (normX * areaW).coerceIn(minX, maxX),
            (normY * areaH).coerceIn(minY, maxY),
        )
    }
}

/// 8-way directional key state machine with radial and angular hysteresis.
class JoystickKeys {
    var held: List<String> = emptyList()
        private set

    fun update(deflection: Offset, action: JoystickAction): Pair<List<String>, List<String>> {
        val names = action.cardinalKeys
        if (names.size != 4) return emptyList<String>() to releaseAll()
        val m = hypot(deflection.x, deflection.y)
        val active = if (held.isEmpty()) m >= ENGAGE_RADIUS else m >= RELEASE_RADIUS
        if (!active || m <= 0f) return emptyList<String>() to releaseAll()

        val ux = deflection.x / m
        val uy = deflection.y / m
        val upKey = names[0]
        val leftKey = names[1]
        val downKey = names[2]
        val rightKey = names[3]

        val wasUp = upKey in held
        val wasDown = downKey in held
        val wasLeft = leftKey in held
        val wasRight = rightKey in held

        val goUp = uy <= -(if (wasUp) STAY_AXIS else ENTER_AXIS)
        val goDown = !goUp && uy >= (if (wasDown) STAY_AXIS else ENTER_AXIS)
        val goLeft = ux <= -(if (wasLeft) STAY_AXIS else ENTER_AXIS)
        val goRight = !goLeft && ux >= (if (wasRight) STAY_AXIS else ENTER_AXIS)

        val next = buildList {
            if (goUp) add(upKey)
            if (goLeft) add(leftKey)
            if (goDown) add(downKey)
            if (goRight) add(rightKey)
        }
        val old = held
        held = next
        val released = old.filter { it !in next }
        val pressed = next.filter { it !in old }
        return pressed to released
    }

    fun releaseAll(): List<String> {
        if (held.isEmpty()) return emptyList()
        val old = held
        held = emptyList()
        return old
    }

    companion object {
        const val ENGAGE_RADIUS = 0.22f
        const val RELEASE_RADIUS = 0.16f
        const val ENTER_AXIS = 0.42f
        const val STAY_AXIS = 0.33f
    }
}

/// Floating virtual joystick overlay supporting simultaneous Left Movement Stick + Right Pointer/Buttons Stick.
@Composable
fun JoystickOverlay(
    prefs: SharedPreferences,
    action: JoystickAction,
    leftStickKeys: LeftStickKeys,
    onLeftStickKeysChange: (LeftStickKeys) -> Unit,
    speed: JoystickSpeed,
    aspect: Float,
    zoom: Float = 1f,
    cursor: () -> Offset,
    onCursorMove: (Offset, Boolean) -> Unit,
    onLeftClick: () -> Unit,
    onRightClick: () -> Unit,
    onDragBegin: (Offset) -> Unit,
    onDragEnd: (Offset) -> Unit,
    onScroll: (Float) -> Unit,
    onKeyDown: (String, Boolean) -> Unit,
    onKeyUp: (String) -> Unit,
    modifier: Modifier = Modifier,
) {
    var mousePosX by remember { mutableFloatStateOf(prefs.getFloat("joystickMousePosX", 0.80f)) }
    var mousePosY by remember { mutableFloatStateOf(prefs.getFloat("joystickMousePosY", 0.72f)) }
    var keyPosX by remember { mutableFloatStateOf(prefs.getFloat("joystickKeyPosX", 0.18f)) }
    var keyPosY by remember { mutableFloatStateOf(prefs.getFloat("joystickKeyPosY", 0.74f)) }

    val effectiveLeftAction = when (action) {
        JoystickAction.DUAL -> leftStickKeys.asAction
        JoystickAction.WASD -> JoystickAction.WASD
        JoystickAction.ARROWS -> JoystickAction.ARROWS
        JoystickAction.MOUSE -> JoystickAction.WASD
    }

    BoxWithConstraints(modifier.fillMaxSize()) {
        val areaW = constraints.maxWidth.toFloat()
        val areaH = constraints.maxHeight.toFloat()
        if (areaW <= 0f || areaH <= 0f) return@BoxWithConstraints

        if (action.hasLeftStick) {
            LeftMovementStickUnit(
                areaW = areaW,
                areaH = areaH,
                keyAction = effectiveLeftAction,
                canToggleOnHandle = action == JoystickAction.DUAL,
                onToggleKeys = { onLeftStickKeysChange(leftStickKeys.next) },
                posX = keyPosX,
                posY = keyPosY,
                onPositionChange = { nx, ny ->
                    keyPosX = nx
                    keyPosY = ny
                    prefs.edit().putFloat("joystickKeyPosX", nx).putFloat("joystickKeyPosY", ny).apply()
                },
                onKeyDown = onKeyDown,
                onKeyUp = onKeyUp,
            )
        }

        if (action.hasRightStick) {
            RightPointerStickUnit(
                areaW = areaW,
                areaH = areaH,
                badgeTitle = if (action == JoystickAction.DUAL) say("右摇杆", "Right") else action.title,
                speed = speed,
                aspect = aspect,
                zoom = zoom,
                posX = mousePosX,
                posY = mousePosY,
                onPositionChange = { nx, ny ->
                    mousePosX = nx
                    mousePosY = ny
                    prefs.edit().putFloat("joystickMousePosX", nx).putFloat("joystickMousePosY", ny).apply()
                },
                cursor = cursor,
                onCursorMove = onCursorMove,
                onLeftClick = onLeftClick,
                onRightClick = onRightClick,
                onDragBegin = onDragBegin,
                onDragEnd = onDragEnd,
                onScroll = onScroll,
            )
        }
    }
}

@Composable
private fun LeftMovementStickUnit(
    areaW: Float,
    areaH: Float,
    keyAction: JoystickAction,
    canToggleOnHandle: Boolean,
    onToggleKeys: () -> Unit,
    posX: Float,
    posY: Float,
    onPositionChange: (Float, Float) -> Unit,
    onKeyDown: (String, Boolean) -> Unit,
    onKeyUp: (String) -> Unit,
) {
    val density = LocalDensity.current
    val haptic = LocalHapticFeedback.current

    var deflection by remember { mutableStateOf(Offset.Zero) }
    var originShift by remember { mutableStateOf(Offset.Zero) }
    var touching by remember { mutableStateOf(false) }
    var draggingHandle by remember { mutableStateOf(false) }
    val keysState = remember { JoystickKeys() }
    var heldKeys by remember { mutableStateOf<List<String>>(emptyList()) }

    val currentKeyAction by rememberUpdatedState(keyAction)
    val currentPosX by rememberUpdatedState(posX)
    val currentPosY by rememberUpdatedState(posY)
    val currentOnPos by rememberUpdatedState(onPositionChange)
    val currentKeyDown by rememberUpdatedState(onKeyDown)
    val currentKeyUp by rememberUpdatedState(onKeyUp)

    fun releaseHeldKeys() {
        val released = keysState.releaseAll()
        heldKeys = emptyList()
        released.forEach { currentKeyUp(it) }
    }

    fun stopActive() {
        touching = false
        deflection = Offset.Zero
        originShift = Offset.Zero
        releaseHeldKeys()
    }

    LaunchedEffect(keyAction) { stopActive() }
    LifecycleResumeEffect(Unit) { onPauseOrDispose { stopActive() } }
    DisposableEffect(Unit) { onDispose { stopActive() } }

    LaunchedEffect(heldKeys) {
        val active = heldKeys
        if (active.isEmpty()) return@LaunchedEffect
        delay(320)
        while (true) {
            active.forEach { currentKeyDown(it, true) }
            delay(65)
        }
    }

    val widgetW = 124.dp
    val widgetH = 152.dp
    val widgetWPx = with(density) { widgetW.toPx() }
    val widgetHPx = with(density) { widgetH.toPx() }
    val marginPx = with(density) { 10.dp.toPx() }

    val activeVisual = touching || heldKeys.isNotEmpty() || draggingHandle
    val alpha by animateFloatAsState(if (activeVisual) 0.95f else 0.52f, tween(160), label = "leftStickAlpha")

    val center = JoystickMath.clampedCenter(posX, posY, areaW, areaH, widgetWPx, widgetHPx, marginPx)
    val topLeft = IntOffset(
        (center.x - widgetWPx / 2f).roundToInt(),
        (center.y - widgetHPx / 2f).roundToInt(),
    )

    Column(
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(6.dp),
        modifier = Modifier
            .offset { topLeft }
            .size(widgetW, widgetH)
            .alpha(alpha),
    ) {
        Surface(
            shape = RoundedCornerShape(50),
            color = Color.Black.copy(alpha = 0.78f),
            border = BorderStroke(0.5.dp, Color.White.copy(alpha = 0.22f)),
            modifier = Modifier.pointerInput(areaW, areaH) {
                detectDragGestures(
                    onDragStart = { draggingHandle = true },
                    onDragEnd = { draggingHandle = false },
                    onDragCancel = { draggingHandle = false },
                ) { change, dragAmount ->
                    change.consume()
                    val cur = JoystickMath.clampedCenter(currentPosX, currentPosY, areaW, areaH, widgetWPx, widgetHPx, marginPx)
                    val next = JoystickMath.clampedCenter(
                        (cur.x + dragAmount.x) / areaW,
                        (cur.y + dragAmount.y) / areaH,
                        areaW, areaH, widgetWPx, widgetHPx, marginPx,
                    )
                    currentOnPos(next.x / areaW, next.y / areaH)
                }
            },
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(3.dp),
                modifier = Modifier.padding(horizontal = 6.dp, vertical = 3.dp),
            ) {
                Icon(Icons.Outlined.DragIndicator, null, tint = Color.White.copy(alpha = 0.6f), modifier = Modifier.size(13.dp))
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(2.dp),
                    modifier = Modifier
                        .clip(RoundedCornerShape(50))
                        .then(
                            if (canToggleOnHandle) Modifier.clickable(role = Role.Button) {
                                haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                stopActive()
                                onToggleKeys()
                            } else Modifier,
                        )
                        .padding(horizontal = 6.dp, vertical = 2.dp),
                ) {
                    Text(keyAction.title, color = Color.White, fontSize = 11.sp, fontWeight = FontWeight.SemiBold, maxLines = 1)
                    if (canToggleOnHandle) {
                        Icon(Icons.Filled.UnfoldMore, null, tint = Color.White.copy(alpha = 0.7f), modifier = Modifier.size(12.dp))
                    }
                }
            }
        }

        FreeStickWheel(
            sizeDp = 110.dp,
            puckDp = 44.dp,
            action = keyAction,
            deflection = deflection,
            originShift = originShift,
            heldKeys = heldKeys,
            leftButtonDown = false,
            onTouchState = { touching = it },
            onOriginShift = { originShift = it },
            onDeflection = { d ->
                deflection = d
                val (pressedKeys, releasedKeys) = keysState.update(d, currentKeyAction)
                heldKeys = keysState.held
                releasedKeys.forEach { currentKeyUp(it) }
                if (pressedKeys.isNotEmpty()) {
                    haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                    pressedKeys.forEach { currentKeyDown(it, false) }
                }
            },
            onReleaseKeys = ::releaseHeldKeys,
            onTapCenter = {},
        )
    }
}

@Composable
private fun RightPointerStickUnit(
    areaW: Float,
    areaH: Float,
    badgeTitle: String,
    speed: JoystickSpeed,
    aspect: Float,
    zoom: Float,
    posX: Float,
    posY: Float,
    onPositionChange: (Float, Float) -> Unit,
    cursor: () -> Offset,
    onCursorMove: (Offset, Boolean) -> Unit,
    onLeftClick: () -> Unit,
    onRightClick: () -> Unit,
    onDragBegin: (Offset) -> Unit,
    onDragEnd: (Offset) -> Unit,
    onScroll: (Float) -> Unit,
) {
    val density = LocalDensity.current
    val haptic = LocalHapticFeedback.current

    var deflection by remember { mutableStateOf(Offset.Zero) }
    var originShift by remember { mutableStateOf(Offset.Zero) }
    var touchingStick by remember { mutableStateOf(false) }
    var leftButtonDown by remember { mutableStateOf(false) }
    var scrollingWheel by remember { mutableStateOf(false) }
    var draggingHandle by remember { mutableStateOf(false) }

    val currentSpeed by rememberUpdatedState(speed)
    val currentAspect by rememberUpdatedState(aspect)
    val currentZoom by rememberUpdatedState(zoom)
    val currentPosX by rememberUpdatedState(posX)
    val currentPosY by rememberUpdatedState(posY)
    val currentOnPos by rememberUpdatedState(onPositionChange)
    val currentCursor by rememberUpdatedState(cursor)
    val currentCursorMove by rememberUpdatedState(onCursorMove)
    val currentLeftClick by rememberUpdatedState(onLeftClick)
    val currentRightClick by rememberUpdatedState(onRightClick)
    val currentDragBegin by rememberUpdatedState(onDragBegin)
    val currentDragEnd by rememberUpdatedState(onDragEnd)
    val currentScroll by rememberUpdatedState(onScroll)

    fun releaseLeftButton() {
        if (leftButtonDown) {
            leftButtonDown = false
            currentDragEnd(currentCursor())
        }
    }

    fun stopActive() {
        touchingStick = false
        scrollingWheel = false
        deflection = Offset.Zero
        originShift = Offset.Zero
        releaseLeftButton()
    }

    LifecycleResumeEffect(Unit) { onPauseOrDispose { stopActive() } }
    DisposableEffect(Unit) { onDispose { stopActive() } }

    val movingCursor = hypot(deflection.x, deflection.y) > JoystickMath.CURSOR_DEADZONE
    LaunchedEffect(movingCursor) {
        if (!movingCursor) return@LaunchedEffect
        var lastNanos = 0L
        while (true) {
            withFrameNanos { now ->
                if (lastNanos != 0L) {
                    val dt = ((now - lastNanos) / 1e9f).coerceIn(0f, 0.1f)
                    val cur = currentCursor()
                    val next = JoystickMath.stepCursor(
                        cur, deflection, dt, currentAspect, currentZoom, currentSpeed.multiplier,
                    )
                    if (next != cur) currentCursorMove(next, leftButtonDown)
                }
                lastNanos = now
            }
        }
    }

    val widgetW = 146.dp
    val widgetH = 176.dp
    val widgetWPx = with(density) { widgetW.toPx() }
    val widgetHPx = with(density) { widgetH.toPx() }
    val marginPx = with(density) { 10.dp.toPx() }

    val activeVisual = touchingStick || leftButtonDown || scrollingWheel || draggingHandle
    val alpha by animateFloatAsState(if (activeVisual) 0.95f else 0.52f, tween(160), label = "rightStickAlpha")

    val center = JoystickMath.clampedCenter(posX, posY, areaW, areaH, widgetWPx, widgetHPx, marginPx)
    val topLeft = IntOffset(
        (center.x - widgetWPx / 2f).roundToInt(),
        (center.y - widgetHPx / 2f).roundToInt(),
    )

    Column(
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(6.dp),
        modifier = Modifier
            .offset { topLeft }
            .size(widgetW, widgetH)
            .alpha(alpha),
    ) {
        Surface(
            shape = RoundedCornerShape(50),
            color = Color.Black.copy(alpha = 0.78f),
            border = BorderStroke(0.5.dp, Color.White.copy(alpha = 0.22f)),
            modifier = Modifier.pointerInput(areaW, areaH) {
                detectDragGestures(
                    onDragStart = { draggingHandle = true },
                    onDragEnd = { draggingHandle = false },
                    onDragCancel = { draggingHandle = false },
                ) { change, dragAmount ->
                    change.consume()
                    val cur = JoystickMath.clampedCenter(currentPosX, currentPosY, areaW, areaH, widgetWPx, widgetHPx, marginPx)
                    val next = JoystickMath.clampedCenter(
                        (cur.x + dragAmount.x) / areaW,
                        (cur.y + dragAmount.y) / areaH,
                        areaW, areaH, widgetWPx, widgetHPx, marginPx,
                    )
                    currentOnPos(next.x / areaW, next.y / areaH)
                }
            },
        ) {
            Row(
                verticalAlignment = Alignment.CenterVertically,
                horizontalArrangement = Arrangement.spacedBy(3.dp),
                modifier = Modifier.padding(horizontal = 6.dp, vertical = 3.dp),
            ) {
                Icon(Icons.Outlined.DragIndicator, null, tint = Color.White.copy(alpha = 0.6f), modifier = Modifier.size(13.dp))
                Text(
                    badgeTitle,
                    color = Color.White,
                    fontSize = 11.sp,
                    fontWeight = FontWeight.SemiBold,
                    maxLines = 1,
                    modifier = Modifier.padding(horizontal = 6.dp, vertical = 2.dp),
                )
            }
        }

        Column(
            verticalArrangement = Arrangement.spacedBy(6.dp),
            horizontalAlignment = Alignment.CenterHorizontally,
            modifier = Modifier
                .clip(RoundedCornerShape(22.dp))
                .background(Color.Black.copy(alpha = 0.62f))
                .border(0.8.dp, Color.White.copy(alpha = 0.18f), RoundedCornerShape(22.dp))
                .padding(7.dp),
        ) {
            Row(
                horizontalArrangement = Arrangement.spacedBy(6.dp),
                verticalAlignment = Alignment.CenterVertically,
            ) {
                FreeStickWheel(
                    sizeDp = 96.dp,
                    puckDp = 40.dp,
                    action = JoystickAction.MOUSE,
                    deflection = deflection,
                    originShift = originShift,
                    heldKeys = emptyList(),
                    leftButtonDown = leftButtonDown,
                    onTouchState = { touchingStick = it },
                    onOriginShift = { originShift = it },
                    onDeflection = { deflection = it },
                    onReleaseKeys = {},
                    onTapCenter = {
                        if (!leftButtonDown) {
                            haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                            currentLeftClick()
                        }
                    },
                )

                val stripShape = RoundedCornerShape(14.dp)
                val wheelLabel = say("鼠标滚轮（上下滑动滚动）", "Scroll wheel strip")
                Column(
                    verticalArrangement = Arrangement.SpaceEvenly,
                    horizontalAlignment = Alignment.CenterHorizontally,
                    modifier = Modifier
                        .width(28.dp)
                        .height(96.dp)
                        .clip(stripShape)
                        .background(Color.White.copy(alpha = if (scrollingWheel) 0.22f else 0.10f))
                        .border(0.6.dp, Color.White.copy(alpha = 0.18f), stripShape)
                        .semantics { contentDescription = wheelLabel }
                        .pointerInput(Unit) {
                            val detentPx = 18.dp.toPx()
                            awaitEachGesture {
                                val down = awaitFirstDown(requireUnconsumed = false)
                                down.consume()
                                scrollingWheel = true
                                var prevY = down.position.y
                                var carry = 0f
                                try {
                                    while (true) {
                                        val ev = awaitPointerEvent()
                                        val ch = ev.changes.firstOrNull { it.id == down.id }
                                        ch?.consume()
                                        if (ch == null || !ch.pressed) break
                                        val dyPx = ch.position.y - prevY
                                        prevY = ch.position.y
                                        val dyDp = dyPx / density.density
                                        if (abs(dyDp) > 0.2f) {
                                            currentScroll(-dyDp * 2.4f)
                                            carry += abs(dyPx)
                                            if (carry >= detentPx) {
                                                carry = 0f
                                                haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                            }
                                        }
                                    }
                                } finally {
                                    scrollingWheel = false
                                }
                            }
                        },
                ) {
                    val tint = Color.White.copy(alpha = if (scrollingWheel) 0.95f else 0.55f)
                    Icon(Icons.Filled.KeyboardArrowUp, null, tint = tint, modifier = Modifier.size(12.dp))
                    repeat(4) {
                        Box(
                            Modifier
                                .size(12.dp, 2.dp)
                                .clip(RoundedCornerShape(50))
                                .background(Color.White.copy(alpha = if (scrollingWheel) 0.85f else 0.38f)),
                        )
                    }
                    Icon(Icons.Filled.KeyboardArrowDown, null, tint = tint, modifier = Modifier.size(12.dp))
                }
            }

            Row(
                horizontalArrangement = Arrangement.spacedBy(6.dp),
                modifier = Modifier.width(130.dp).height(34.dp),
            ) {
                val btnShape = RoundedCornerShape(11.dp)
                val leftLabel = say("鼠标左键（按住可拖拽）", "Left mouse button (hold to drag)")
                Box(
                    contentAlignment = Alignment.Center,
                    modifier = Modifier
                        .weight(1f)
                        .fillMaxHeight()
                        .clip(btnShape)
                        .background(if (leftButtonDown) Color.White else Color.White.copy(alpha = 0.14f))
                        .semantics { contentDescription = leftLabel }
                        .pointerInput(Unit) {
                            awaitEachGesture {
                                val down = awaitFirstDown(requireUnconsumed = false)
                                down.consume()
                                if (!leftButtonDown) {
                                    leftButtonDown = true
                                    haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                    currentDragBegin(currentCursor())
                                }
                                try {
                                    while (true) {
                                        val ev = awaitPointerEvent()
                                        val ch = ev.changes.firstOrNull { it.id == down.id }
                                        ch?.consume()
                                        if (ch == null || !ch.pressed) break
                                    }
                                } finally {
                                    releaseLeftButton()
                                }
                            }
                        },
                ) {
                    Text(
                        say("左键", "Left"),
                        color = if (leftButtonDown) Color.Black else Color.White,
                        fontSize = 12.sp,
                        fontWeight = FontWeight.SemiBold,
                    )
                }

                Box(
                    contentAlignment = Alignment.Center,
                    modifier = Modifier
                        .weight(1f)
                        .fillMaxHeight()
                        .clip(btnShape)
                        .background(Color.White.copy(alpha = 0.14f))
                        .clickable(role = Role.Button) {
                            haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                            releaseLeftButton()
                            currentRightClick()
                        },
                ) {
                    Text(
                        say("右键", "Right"),
                        color = Color.White,
                        fontSize = 12.sp,
                        fontWeight = FontWeight.SemiBold,
                    )
                }
            }
        }
    }
}

@Composable
private fun FreeStickWheel(
    sizeDp: androidx.compose.ui.unit.Dp,
    puckDp: androidx.compose.ui.unit.Dp,
    action: JoystickAction,
    deflection: Offset,
    originShift: Offset,
    heldKeys: List<String>,
    leftButtonDown: Boolean,
    onTouchState: (Boolean) -> Unit,
    onOriginShift: (Offset) -> Unit,
    onDeflection: (Offset) -> Unit,
    onReleaseKeys: () -> Unit,
    onTapCenter: () -> Unit,
) {
    val density = LocalDensity.current
    val sizePx = with(density) { sizeDp.toPx() }
    val travelPx = sizePx * 0.30f
    val ringRadiusPx = sizePx * 0.36f
    val maxOriginShiftPx = sizePx * 0.14f
    val labels = action.cardinalLabels
    val cardinalKeys = action.cardinalKeys
    val stickDescription = say("虚拟摇杆，", "Virtual joystick, ") + action.title

    Box(
        contentAlignment = Alignment.Center,
        modifier = Modifier
            .size(sizeDp)
            .clip(CircleShape)
            .background(Color.Black.copy(alpha = 0.68f))
            .border(1.dp, Color.White.copy(alpha = 0.22f), CircleShape)
            .semantics { contentDescription = stickDescription }
            .pointerInput(sizePx, action) {
                awaitEachGesture {
                    val down = awaitFirstDown(requireUnconsumed = false)
                    down.consume()
                    val start = down.position
                    val began = down.uptimeMillis
                    var peak = 0f
                    var ended = began
                    var upNormally = false
                    val center = sizePx / 2f
                    onTouchState(true)
                    onOriginShift(
                        JoystickMath.clampOriginOffset(
                            start.x - center,
                            start.y - center,
                            maxOriginShiftPx,
                        ),
                    )
                    try {
                        while (true) {
                            val ev = awaitPointerEvent()
                            val ch = ev.changes.firstOrNull { it.id == down.id }
                            ch?.consume()
                            if (ch == null || !ch.pressed) {
                                ended = ch?.uptimeMillis ?: ended
                                upNormally = true
                                break
                            }
                            ended = ch.uptimeMillis
                            val delta = ch.position - start
                            val d = JoystickMath.deflection(delta.x, delta.y, travelPx)
                            onDeflection(d)
                            peak = maxOf(peak, hypot(d.x, d.y))
                        }
                    } finally {
                        val wasTap = upNormally
                            && action == JoystickAction.MOUSE
                            && (ended - began) <= JoystickMath.TAP_MAX_MS
                            && peak <= JoystickMath.TAP_MAX_DEFLECTION
                        onTouchState(false)
                        onDeflection(Offset.Zero)
                        onOriginShift(Offset.Zero)
                        onReleaseKeys()
                        if (wasTap) onTapCenter()
                    }
                }
            },
    ) {
        val angles = listOf(-Math.PI / 2.0, Math.PI, Math.PI / 2.0, 0.0)
        angles.forEachIndexed { idx, angle ->
            val lit = idx < cardinalKeys.size && cardinalKeys[idx] in heldKeys
            Text(
                labels[idx],
                color = if (lit) MaterialTheme.colorScheme.primary else Color.White.copy(alpha = 0.45f),
                fontSize = if (action == JoystickAction.WASD) 11.sp else 10.sp,
                fontWeight = FontWeight.Bold,
                modifier = Modifier.offset {
                    IntOffset(
                        (originShift.x * 0.4f + cos(angle) * ringRadiusPx).roundToInt(),
                        (originShift.y * 0.4f + sin(angle) * ringRadiusPx).roundToInt(),
                    )
                },
            )
        }

        Box(
            modifier = Modifier
                .offset {
                    IntOffset(
                        (originShift.x + deflection.x * travelPx).roundToInt(),
                        (originShift.y + deflection.y * travelPx).roundToInt(),
                    )
                }
                .size(puckDp)
                .shadow(4.dp, CircleShape)
                .clip(CircleShape)
                .background(
                    Brush.radialGradient(
                        listOf(Color.White.copy(alpha = 0.96f), Color.White.copy(alpha = 0.74f)),
                    ),
                )
                .border(
                    if (leftButtonDown) 2.dp else 0.5.dp,
                    if (leftButtonDown) MaterialTheme.colorScheme.primary else Color.White,
                    CircleShape,
                ),
        )
    }
}
