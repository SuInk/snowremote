package com.anyremote.app.stream

import androidx.compose.foundation.combinedClickable
import androidx.compose.foundation.focusable
import androidx.compose.foundation.text.BasicTextField
import androidx.compose.foundation.gestures.detectDragGesturesAfterLongPress
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.wrapContentWidth
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.filled.AddCircle
import androidx.compose.material.icons.filled.RemoveCircle
import androidx.compose.material.icons.outlined.CallToAction
import androidx.compose.material.icons.outlined.AdsClick
import androidx.compose.material.icons.outlined.GridView
import androidx.compose.material3.TextButton
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.compositionLocalOf
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.zIndex
import com.anyremote.app.ui.AppIcon
import androidx.compose.animation.core.tween
import androidx.compose.material.icons.outlined.DesktopWindows
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import com.anyremote.app.ui.LockPage
import com.anyremote.app.ui.LockMotion
import android.Manifest
import android.app.Activity
import android.content.Context
import android.content.ContextWrapper
import android.content.Intent
import android.content.SharedPreferences
import android.content.pm.ActivityInfo
import android.graphics.Bitmap
import android.view.inputmethod.EditorInfo
import androidx.compose.ui.ExperimentalComposeUiApi
import androidx.compose.ui.platform.InterceptPlatformTextInput
import androidx.compose.ui.platform.PlatformTextInputMethodRequest
import com.anyremote.app.core.say
import android.os.Build
import android.os.SystemClock
import android.speech.RecognizerIntent
import android.view.Choreographer
import android.view.InputDevice
import android.graphics.SurfaceTexture
import android.view.Surface
import android.view.TextureView
import android.view.ViewTreeObserver
import androidx.core.view.WindowCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowInsetsControllerCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.LifecycleEventObserver
import androidx.lifecycle.compose.LocalLifecycleOwner
import androidx.compose.ui.layout.layout
import androidx.compose.ui.text.TextRange
import androidx.compose.ui.text.input.TextFieldValue
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.constrainHeight
import androidx.compose.ui.unit.constrainWidth
import androidx.activity.compose.BackHandler
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.material.icons.automirrored.outlined.VolumeOff
import androidx.compose.material.icons.automirrored.outlined.VolumeUp
import androidx.compose.material.icons.outlined.Tune
import androidx.compose.ui.unit.Dp
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.rememberScrollState
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.gestures.awaitEachGesture
import androidx.compose.foundation.gestures.awaitFirstDown
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.RowScope
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.requiredSize
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.displayCutout
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.systemBars
import androidx.compose.foundation.layout.union
import androidx.compose.foundation.layout.waterfall
import androidx.compose.foundation.layout.windowInsetsPadding
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.text.KeyboardActions
import androidx.compose.foundation.text.KeyboardOptions
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.automirrored.filled.ArrowForward
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowLeft
import androidx.compose.material.icons.automirrored.filled.KeyboardArrowRight
import androidx.compose.material.icons.filled.Check
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.outlined.CheckCircle
import androidx.compose.material.icons.outlined.ErrorOutline
import androidx.compose.material.icons.outlined.KeyboardHide
import androidx.compose.material.icons.outlined.Mouse
import androidx.compose.material.icons.outlined.TouchApp
import androidx.compose.material.icons.outlined.Visibility
import androidx.compose.material.icons.outlined.VisibilityOff
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Button
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.FilledTonalIconButton
import androidx.compose.material3.HorizontalDivider
import com.anyremote.app.ui.AnyRemoteTheme
import androidx.compose.foundation.selection.selectable
import androidx.compose.foundation.selection.toggleable
import androidx.compose.material3.IconButton
import androidx.compose.material3.SegmentedButton
import androidx.compose.material3.Switch
import androidx.compose.material3.Icon
import androidx.compose.material3.LinearProgressIndicator
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.MutableState
import androidx.compose.runtime.derivedStateOf
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberUpdatedState
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.focus.FocusRequester
import androidx.compose.ui.focus.focusRequester
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.graphics.drawscope.Stroke
import androidx.compose.ui.graphics.drawscope.translate
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.input.key.Key
import androidx.compose.ui.input.key.KeyEventType
import androidx.compose.ui.input.key.key
import androidx.compose.ui.input.key.onPreviewKeyEvent
import androidx.compose.ui.input.key.type
import androidx.compose.ui.input.pointer.AwaitPointerEventScope
import androidx.compose.ui.input.pointer.PointerEventPass
import androidx.compose.ui.input.pointer.PointerInputChange
import androidx.compose.ui.input.pointer.PointerInputScope
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.input.pointer.positionChange
import androidx.compose.ui.input.pointer.util.VelocityTracker
import androidx.compose.ui.layout.Layout
import androidx.compose.ui.layout.boundsInWindow
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.onSizeChanged
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.platform.LocalViewConfiguration
import androidx.compose.ui.semantics.clearAndSetSemantics
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.role
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.text.input.ImeAction
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.IntSize
import kotlin.math.roundToInt
import androidx.compose.ui.unit.IntOffset
import androidx.compose.ui.graphics.FilterQuality
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.compose.ui.viewinterop.AndroidView
import com.anyremote.app.core.AppModel
import com.anyremote.app.core.StreamTarget
import com.anyremote.app.core.Upload
import com.anyremote.app.core.VoiceBar
import com.anyremote.app.core.VoiceController
import com.anyremote.app.core.appLinks
import com.anyremote.app.core.files
import com.anyremote.app.core.rememberVoiceController
import com.anyremote.app.ui.permissionsMissing
import kotlinx.serialization.json.JsonObject
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.buildJsonObject
import kotlinx.serialization.json.put
import kotlinx.serialization.json.putJsonArray
import kotlinx.coroutines.delay
import kotlinx.coroutines.withTimeoutOrNull
import kotlin.math.abs

/// How wide 自动 asks for: 2880 pixels, or zoomed in 3840 where the phone decodes them.
private const val MAX_W = 2880L
private const val MAX_W_ZOOMED = 3840L

/// One window (or the whole screen) of the computer, full screen: tap to click, drag to scroll,
/// pinch to zoom, hold for a right click, and everything else in one row at the bottom. A second
/// window can be shown below it (分屏); keys and typing go to the one touched last.
@Composable
fun StreamScreen(model: AppModel, target: StreamTarget) {
    val context = LocalContext.current
    val events = model.streamEvents
    var typing by remember { mutableStateOf(false) }
    // What is typed, among the characters that let the keyboard move the computer's caret (CaretPad).
    val blank = remember { TextFieldValue(CaretPad.blank, TextRange(CaretPad.SIDE)) }
    var field by remember { mutableStateOf(blank) }
    val text = remember(field.text) { CaretPad.strip(field.text) }
    if (field != blank && text.isEmpty()) LaunchedEffect(field) {
        delay(600) // not under a finger still sliding
        field = blank
    }
    val focus = remember { FocusRequester() }
    val prefs = context.getSharedPreferences("anyremote", Context.MODE_PRIVATE)
    val isDesktop = target.appId.isEmpty()
    // The computer's own settings (编辑): what is set there is also changed there from here.
    val hostId = remember(target.windowId) { model.connection.host.hostId }
    val hostInfo = model.snapshot?.host?.takeIf { it.hostId == hostId } ?: model.connection.host
    val own = model.prefsOf(hostId)
    var mode by remember(target.windowId) {
        mutableStateOf(if (isDesktop) PortraitMode.desktop(own.mode) else PortraitMode.of(own.windowMode ?: prefs.getString("portraitMode", null), PortraitMode.REFLOW))
    }
    // 显示方向: switches the system window orientation directly (falling back to in-pane quarter
    // turn only inside Android multi-window where requestedOrientation is ignored).
    var orientationPref by remember(target.windowId) { mutableStateOf(own.turned) }
    SyncStreamOrientation(orientationPref)
    val isLandscape = LocalConfiguration.current.run { screenWidthDp > screenHeightDp }
    val inMultiWindow = context.findActivity()?.isInMultiWindowMode == true
    val landscapeSelected = orientationPref ?: isLandscape
    val turned = orientationPref == true && !isLandscape && inMultiWindow
    // 隐私屏保: the computer's own screens go black while this phone watches its whole desktop.
    var privacy by remember(hostId, hostInfo.os, model.privacyFailures) {
        mutableStateOf(hostInfo.os.isNotBlank() && hostInfo.os != "windows" && (own.privacy ?: prefs.getBoolean("desktopPrivacy", true)))
    }
    // 大小 and 分辨率, of the whole desktop.
    var room by remember(target.windowId) { mutableStateOf(ScreenRoom.of(own.room)) }
    var size by remember(target.windowId) { mutableStateOf(ScreenSize.of(own.size)) }
    var typingSize by remember { mutableStateOf(false) }
    var quality by remember(target.windowId) { mutableStateOf(StreamQuality.of(own.quality ?: prefs.getString(StreamQuality.KEY, null))) }
    var codecPref by remember(target.windowId) { mutableStateOf(StreamCodecPref.of(prefs.getString(StreamCodecPref.KEY, null))) }
    var fpsPref by remember(target.windowId) { mutableStateOf(StreamFpsPref.of(prefs.getInt(StreamFpsPref.KEY, 0))) }
    var titlePref by remember(target.windowId) { mutableStateOf(StreamTitlePref.of(prefs.getString(StreamTitlePref.KEY, null))) }
    // 鼠标 / 触摸 / 摇杆: trackpad cursor, direct touch, or floating virtual joystick (per computer).
    var controlMode by remember(hostId, target.windowId) {
        mutableStateOf(if (isDesktop) ControlMode.of(own.controlMode) ?: ControlMode.loadDesktop(prefs) else ControlMode.TOUCH)
    }
    var joystickAction by remember(hostId) {
        mutableStateOf(own.joystickAction?.let { JoystickAction.of(it) } ?: JoystickAction.load(prefs))
    }
    var leftStickKeys by remember(hostId) {
        mutableStateOf(own.leftStickKeys?.let { LeftStickKeys.of(it) } ?: LeftStickKeys.load(prefs))
    }
    var joystickSpeed by remember(hostId) {
        mutableStateOf(own.joystickSpeed?.let { JoystickSpeed.of(it) } ?: JoystickSpeed.load(prefs))
    }
    val cursor = remember(target.windowId) { mutableStateOf(Offset(0.5f, 0.5f)) }
    // 快捷键, open above the bottom row.
    var barHeight by remember { mutableIntStateOf(0) }
    var barWidth by remember { mutableIntStateOf(0) }
    var switching by remember { mutableStateOf(false) }
    var split by remember(target.windowId) { mutableStateOf<StreamTarget?>(null) }
    var splitActive by remember(target.windowId) { mutableStateOf(false) }
    var peer by remember(target.windowId) { mutableStateOf<SplitComputer?>(null) }
    val second = peer
    val otherActive = splitActive && second != null
    val keyOS = if (otherActive) second?.snapshot?.host?.os else model.snapshot?.host?.os
    DisposableEffect(second) { onDispose { second?.close() } }
    fun closeSplit() {
        split = null
        splitActive = false
        peer = null
    }
    LaunchedEffect(second, second?.focusClicks) {
        if (second != null && second.focusClicks > 0 && splitActive) typing = true
    }
    // Bumped each time the first window's stream starts (that start replaces all): the second follows it.
    var mainStarts by remember(target.windowId) { mutableIntStateOf(0) }
    var mainResized by remember(target.windowId) { mutableStateOf(false) }
    val mainInput = remember(target.windowId, model.connection.host.hostId) { InputSender(model, target.windowId) }
    val splitInput = remember(split?.windowId, second, model.connection.host.hostId) { split?.let { InputSender(model, it.windowId, second) } }
    val splitHostId = second?.snapshot?.host?.hostId ?: hostId
    var splitControlMode by remember(split?.windowId, second) {
        val sp = model.prefsOf(splitHostId)
        mutableStateOf(if (split != null && split!!.appId.isEmpty()) ControlMode.of(sp.controlMode) ?: ControlMode.loadDesktop(prefs) else ControlMode.TOUCH)
    }
    val splitCursor = remember(split?.windowId, second) { mutableStateOf(Offset(0.5f, 0.5f)) }
    val input = if (splitActive && splitInput != null) splitInput else mainInput
    val activeTarget = if (splitActive && split != null) split!! else target
    val activeHostId = if (splitActive && second != null) second.snapshot.host.hostId else hostId
    val activeCursor = if (splitActive && split != null) splitCursor else cursor
    val activeControlMode = if (splitActive && split != null) splitControlMode else controlMode
    val pointer = activeControlMode == ControlMode.MOUSE
    fun setActiveControlMode(m: ControlMode) {
        if (splitActive && split != null) splitControlMode = m else controlMode = m
        if (activeTarget.appId.isEmpty()) model.setPrefs(activeHostId, model.prefsOf(activeHostId).copy(controlMode = m.id))
    }
    fun setJoystickMode(a: JoystickAction) {
        joystickAction = a
        model.setPrefs(activeHostId, model.prefsOf(activeHostId).copy(joystickAction = a.id))
    }
    fun setLeftStickKeys(k: LeftStickKeys) {
        leftStickKeys = k
        model.setPrefs(activeHostId, model.prefsOf(activeHostId).copy(leftStickKeys = k.id))
    }
    fun setJoystickSpeed(sp: JoystickSpeed) {
        joystickSpeed = sp
        model.setPrefs(activeHostId, model.prefsOf(activeHostId).copy(joystickSpeed = sp.id))
    }
    val activeWindow = activeTarget.windowId
    var skydive by remember(target.windowId) { mutableStateOf(false) }
    var askMic by remember(hostId, model.connection.connected, otherActive) { mutableStateOf(false) }
    var pipMode by remember { mutableStateOf(PipMode.read(prefs)) }
    val pip = rememberPictureInPicture(model, pipMode)
    val small = pip?.on == true // only the picture shows then
    var resumeTypingAfterFiles by remember { mutableStateOf(false) }
    val voice = rememberVoiceController()
    var voiceToggleTick by remember { mutableIntStateOf(0) }
    val activeApp = remember(model.snapshot, activeTarget.appId) {
        model.snapshot?.apps?.firstOrNull { it.id == activeTarget.appId }
    }
    val voiceTarget = remember(activeWindow, activeTarget.appId, activeApp, voiceToggleTick) {
        if (activeTarget.appId.isEmpty() || activeApp == null) {
            VoiceController.Target.Window(activeWindow, submit = false)
        } else {
            val submit = VoiceController.autoSubmit(prefs, activeApp)
            val toggleApp = if (activeApp.effectiveWindowVoice == "type") activeApp.id else null
            VoiceController.Target.Window(activeWindow, submit = submit, toggleAppId = toggleApp)
        }
    }
    val fallbackSpeechLauncher = rememberLauncherForActivityResult(ActivityResultContracts.StartActivityForResult()) { res ->
        val words = if (res.resultCode == Activity.RESULT_OK) {
            res.data?.getStringArrayListExtra(RecognizerIntent.EXTRA_RESULTS)?.firstOrNull()
        } else null
        if (!otherActive) voice.onActivitySpeechResult(words, voiceTarget, model.core)
    }
    val micPermLauncher = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        if (granted && !otherActive && !voice.start(voiceTarget)) {
            runCatching { fallbackSpeechLauncher.launch(VoiceController.recognizerIntent(context)) }
        }
    }

    val pickFiles = rememberLauncherForActivityResult(ActivityResultContracts.GetMultipleContents()) { uris ->
        // 发送文件: pasted into the window shown (a picture lands in a chat box); the whole desktop only saves.
        val pickedAny = !otherActive && uris.isNotEmpty()
        if (pickedAny) model.files.send(uris, if (isDesktop && !splitActive) null else activeWindow)
        if (pickedAny || resumeTypingAfterFiles) typing = true
        resumeTypingAfterFiles = false
    }
    fun launchFilePicker() {
        resumeTypingAfterFiles = typing
        PictureInPicture.goingTo()
        pickFiles.launch("*/*")
    }

    val link = remember(target, model.snapshot) { model.appLinks.linkFor(target) }
    var networkShown by remember { mutableStateOf(false) }
    var networkPinned by remember { mutableStateOf(prefs.getBoolean(NetworkStatus.PINNED, false)) }
    val clientVersion = remember { context.packageManager.getPackageInfo(context.packageName, 0).versionName.orEmpty() }
    fun networkStatus() = NetworkStatus(
        events.stats, events.still, model.rttMs?.toInt(), VideoDecoder.hardware, clientVersion, "Android ${Build.VERSION.RELEASE}",
        decodedFps = VideoDecoder.currentDecodedFps(),
    )
    // The bottom row as edited, less what has nothing to do here. While typing, the button
    // that puts the keyboard away is there even when hidden.
    var bar by remember { mutableStateOf(StreamBarLayout.of(prefs.getString(StreamBarLayout.KEY, null).orEmpty())) }
    // 更多 or 定制工具栏, open above the row; the row as the apps' icons, and the app whose windows are above it.
    var over by remember(target.windowId) { mutableStateOf<Over?>(null) }
    // In 应用: the app whose windows are listed.
    var appAsked by remember(target.windowId) { mutableStateOf<String?>(null) }
    var picked by remember { mutableStateOf<StreamBarItem?>(null) }
    fun useful(item: StreamBarItem) = if (otherActive) {
        item in listOf(StreamBarItem.KEYBOARD, StreamBarItem.KEYS, StreamBarItem.ENTER, StreamBarItem.SPLIT, StreamBarItem.MOUSE, StreamBarItem.RIGHT_CLICK)
    } else when (item) {
        StreamBarItem.PRIVACY -> isDesktop && (hostInfo.os != "windows" || hostInfo.privacyCurtain)
        StreamBarItem.HOME, StreamBarItem.SHARE -> link != null
        StreamBarItem.PIP -> pip != null && pipMode != PipMode.OFF
        StreamBarItem.SKYDIVE -> false
        StreamBarItem.MICROPHONE -> hostInfo.canShareMic(model.connection.connected, voice.isIdle, LiveMicrophone.active)
        // One use of the microphone at a time.
        StreamBarItem.VOICE -> voice.canDictate && !LiveMicrophone.active && (model.snapshot?.host?.windowVoice == true || (!isDesktop && activeApp?.effectiveWindowVoice?.isNotEmpty() == true))
        else -> true
    }
    val shownItems = bar.order.filter { useful(it) && (it !in bar.hidden || (it == StreamBarItem.KEYBOARD && typing)) }
    val otherItems = bar.hiddenItems.filter { useful(it) && it !in shownItems }
    fun changeBar(l: EditableLayout<StreamBarItem>) {
        bar = l
        prefs.edit().putString(StreamBarLayout.KEY, l.saved).apply()
    }
    /// One place along the row, over those not shown on this screen.
    fun moveInRow(item: StreamBarItem, step: Int): Boolean {
        val l = bar.order.filter { it !in bar.hidden && useful(it) }.toMutableList()
        val i = l.indexOf(item)
        if (i < 0 || i + step !in l.indices) return false
        l[i] = l[i + step].also { l[i + step] = item }
        changeBar(bar.rearrange(l))
        return true
    }
    /// What a button has to choose from, above the row; the button again closes it.
    fun toggle(what: Over) {
        appAsked = null
        over = if (over == what) null else what
    }
    fun customize() {
        picked = null
        over = Over.CUSTOMIZE
    }
    fun showAs(m: PortraitMode) {
        mode = m
        // Each computer keeps its own.
        val p = model.prefsOf(hostId)
        model.setPrefs(hostId, if (isDesktop) p.copy(mode = m.name) else p.copy(windowMode = m.name))
    }
    fun setLandscape(want: Boolean) {
        orientationPref = want
        model.setPrefs(hostId, model.prefsOf(hostId).copy(turned = want))
    }
    fun pick(r: ScreenRoom) {
        room = r
        model.setPrefs(hostId, model.prefsOf(hostId).copy(room = r.id))
    }
    fun pick(s: ScreenSize) {
        size = s
        model.setPrefs(hostId, model.prefsOf(hostId).copy(size = s.saved))
    }
    // What the fingers do, over the first desktop ever seen, once there is a picture to use.
    var hintSeen by remember { mutableStateOf(prefs.getBoolean(com.anyremote.app.core.GESTURE_HINT_KEY, false)) }
    var ready by remember(target.windowId) { mutableStateOf(false) }
    fun pick(q: StreamQuality) {
        quality = q
        model.setPrefs(hostId, model.prefsOf(hostId).copy(quality = q.id)) // as the display mode
    }
    fun pickCodec(c: StreamCodecPref) {
        codecPref = c
        prefs.edit().putString(StreamCodecPref.KEY, c.id).apply()
    }
    fun pickFps(f: StreamFpsPref) {
        fpsPref = f
        prefs.edit().putInt(StreamFpsPref.KEY, f.fps).apply()
    }
    fun pickTitlePref(t: StreamTitlePref) {
        titlePref = t
        prefs.edit().putString(StreamTitlePref.KEY, t.id).apply()
    }
    fun togglePrivacy() {
        privacy = !privacy
        if (hostInfo.os != "windows") model.setPrefs(hostId, model.prefsOf(hostId).copy(privacy = privacy))
    }
    fun pinHome() {
        if (link != null && !model.appLinks.pin(link)) model.alert = "当前系统桌面不支持固定快捷方式；可长按应用图标从快捷菜单打开最近使用的窗口"
    }
    fun shareLink() {
        val send = Intent(Intent.ACTION_SEND).setType("text/plain").putExtra(Intent.EXTRA_TEXT, (link ?: return).uri.toString())
        context.startActivity(Intent.createChooser(send, "分享直达链接"))
    }
    fun speak() {
        if (!voice.hasMicPermission()) PictureInPicture.goingTo()
        if (!voice.hasMicPermission()) micPermLauncher.launch(Manifest.permission.RECORD_AUDIO)
        else if (!voice.start(voiceTarget)) runCatching { fallbackSpeechLauncher.launch(VoiceController.recognizerIntent(context)) }
    }
    // The picture lies on its side: the words here turn with it, at the phone's narrow edge as before.
    val barTurned = turned && split == null && LocalConfiguration.current.run { screenHeightDp > screenWidthDp }

    val soundIcon = if (model.sound.on) Icons.AutoMirrored.Outlined.VolumeUp else Icons.AutoMirrored.Outlined.VolumeOff
    val privacyIcon = if (privacy) Icons.Outlined.VisibilityOff else Icons.Outlined.Visibility

    // One button of the row in a cell this wide; or, with none, of 更多.
    val button: @Composable (StreamBarItem, Dp?) -> Unit = { item, cell ->
        when (item) {
            // The computer's desktops, every open window, and the apps to open.
            StreamBarItem.APPS -> RowButton(
                cell, item.icon, "应用，正在看${if (isDesktop) "整个桌面" + (model.snapshot?.frontApp?.let { "，最前面是 ${it.name}" } ?: "") else target.title}", label = item.title, on = over == Over.APPS,
                face = { on -> BarFace(model, target, on) },
            ) {
                // Compact 4-column icon-only grid above the bar so the keyboard stays open.
                toggle(Over.APPS)
            }
            StreamBarItem.DISPLAY -> RowButton(cell, item.icon, "屏幕：${mode.title}", label = item.title, on = over == Over.DISPLAY) { toggle(Over.DISPLAY) }
            // 鼠标, 触摸, or 摇杆, and the clicks a single tap can't give.
            StreamBarItem.MOUSE -> RowButton(
                cell, activeControlMode.icon, activeControlMode.title,
                on = over == Over.MOUSE,
            ) { toggle(Over.MOUSE) }
            StreamBarItem.KEYS -> RowButton(cell, item.icon(model.snapshot?.host?.os), item.title, on = over == Over.KEYS) { toggle(Over.KEYS) }
            // 分屏: another window of the computer below this one, both live.
            StreamBarItem.SPLIT -> RowButton(cell, item.icon, item.title, on = split != null || over == Over.SPLIT) { toggle(Over.SPLIT) }
            // Pasted into the window shown; the whole desktop only saves.
            StreamBarItem.FILES -> RowButton(cell, item.icon, item.title) { launchFilePicker() }
            StreamBarItem.SKYDIVE -> RowButton(cell, item.icon, item.title) {
                over = null
                skydive = true
            }
            StreamBarItem.MICROPHONE -> RowButton(cell, item.icon, item.title) { over = null; askMic = true }
            StreamBarItem.VOICE -> RowButton(cell, item.icon, item.title) { over = null; speak() }
            StreamBarItem.KEYBOARD -> RowButton(
                cell, if (typing) Icons.Outlined.KeyboardHide else item.icon, if (typing) "收起键盘" else "打字", label = if (typing) "收起" else "键盘",
            ) { typing = !typing }
            StreamBarItem.ENTER -> RowButton(cell, item.icon, item.title, main = true) {
                if (typing && text.isNotEmpty()) {
                    input.type(text, submit = true)
                    field = blank
                } else {
                    input.key("enter", emptyList())
                }
            }
            StreamBarItem.RIGHT_CLICK -> RowButton(cell, item.icon, item.title) { input.click(activeCursor.value, 1) }
            StreamBarItem.QUALITY -> RowButton(cell, item.icon, "画质：${quality.title}", label = "画质", on = over == Over.QUALITY) { toggle(Over.QUALITY) }
            StreamBarItem.PIP -> RowButton(cell, item.icon, item.title) {
                over = null
                if (pip?.enter() == false && events.stats != null) model.alert = "请在系统设置里允许 SnowRemote 使用画中画"
            }
            StreamBarItem.SOUND -> RowButton(cell, soundIcon, item.title, on = model.sound.on) { model.sound.turn(!model.sound.on) }
            StreamBarItem.NETWORK -> RowButton(cell, item.icon, item.title, label = "网络", on = networkPinned) { networkShown = true }
            StreamBarItem.PRIVACY -> RowButton(cell, privacyIcon, item.title, label = "隐私", on = privacy) { togglePrivacy() }
            StreamBarItem.HOME -> RowButton(cell, item.icon, "放到主屏幕", label = "主屏幕") { pinHome() }
            StreamBarItem.SHARE -> RowButton(cell, item.icon, "分享直达链接", label = "分享") { shareLink() }
        }
    }

    // An app's window: first among the recent apps, and in the launcher's shortcuts.
    LaunchedEffect(target.windowId) { if (!isDesktop) model.appLinks.noteRecent(target) }
    // ⌘ isn't seen any more, or is the other window's: up again.
    LaunchedEffect(otherActive) {
        if (otherActive) {
            over = null
            voice.cancelRecording()
            LiveMicrophone.stop(context)
            skydive = false
        }
        mainInput.command = false
        splitInput?.command = false
    }
    LaunchedEffect(typing, over, splitActive) {
        if (!typing && over != Over.KEYS) {
            mainInput.command = false
            splitInput?.command = false
        }
    }
    LaunchedEffect(small) { if (small) voice.cancelRecording() } // never on behind another app
    // The computer's sound pauses while the microphone listens, or it would be recorded too.
    LaunchedEffect(voice.isIdle, LiveMicrophone.active) { model.sound.listening = !voice.isIdle || LiveMicrophone.active }
    DisposableEffect(Unit) { onDispose { model.sound.listening = false } }
    LaunchedEffect(typing) { if (typing) over = null }
    BackHandler(enabled = over != null) { when {
            over == Over.APPS && appAsked != null -> appAsked = null
            over == Over.SIZE -> over = Over.DISPLAY
            else -> over = null
        }
    }
    // Tapped into a text box on the computer: bring up the keyboard to type into it,
    // unless dictating (tapping a text box while dictating just moves the computer's cursor).
    val seenClicks = remember { events.textBoxClicked.second }
    LaunchedEffect(events.textBoxClicked) {
        val (w, n) = events.textBoxClicked
        if (otherActive || skydive || !voice.isIdle || n == seenClicks) return@LaunchedEffect
        if (w == target.windowId) {
            splitActive = false
            typing = true
        } else if (second == null && w == split?.windowId) {
            splitActive = true
            typing = true
        }
    }

    val backName = when {
        mode != PortraitMode.REFLOW -> "返回"
        isDesktop -> "返回并还原屏幕"
        mainResized -> "返回并还原窗口"
        else -> "返回"
    }

    val ime = WindowInsets.ime
    val screenDensity = LocalDensity.current
    val imeUp by remember(ime, screenDensity) { derivedStateOf { ime.getBottom(screenDensity) > 0 } }
    val physicalKeys = remember { PhysicalKeyState() }
    val screenFocus = remember { FocusRequester() }
    mainInput.activeModifiers = physicalKeys::activeModifiers
    splitInput?.activeModifiers = physicalKeys::activeModifiers
    DisposableEffect(input) {
        onDispose { physicalKeys.releaseAll(input::keyHold) }
    }
    LaunchedEffect(model.active, model.connection.connected, small) {
        if (!model.active || !model.connection.connected || small) {
            physicalKeys.releaseAll(input::keyHold)
        }
    }
    LaunchedEffect(typing, small, over) {
        if (!typing && !small && over == null) runCatching { screenFocus.requestFocus() }
    }
    fun handlePhysicalKey(e: androidx.compose.ui.input.key.KeyEvent): Boolean =
        physicalKeys.handle(
            key = e.key,
            type = e.type,
            typing = typing,
            hasComposingText = text.isNotEmpty(),
            onKeyHold = input::keyHold,
            onShortcut = input::key,
        )

    val sideBar = isLandscape && !small && split == null && !imeUp && !skydive && voice.isIdle && over != Over.CUSTOMIZE
    val hideStatusBar = isLandscape && !small && !inMultiWindow
    SyncStreamSystemBars(hideStatusBar)

    Box(
        Modifier
            .fillMaxSize()
            .background(Color.Black)
            .landscapeSafeArea(isLandscape && !small, includeStatusBars = inMultiWindow)
            .focusRequester(screenFocus)
            .focusable()
            .onPreviewKeyEvent(::handlePhysicalKey),
    ) {
        if (typing && !small) {
            // Direct typing matching iOS (DirectTyping / KeyCatcher): decoupled from bottom bar so
            // external physical keyboards keep the landscape sideBar without losing text input.
            LaunchedEffect(Unit) { focus.requestFocus() }
            NoExtractIme {
                BasicTextField(
                    value = field,
                    onValueChange = { v ->
                        val now = CaretPad.strip(v.text)
                        val held = if (input.command && text.isEmpty()) StreamKey.typed(now) else null
                        when {
                            // With ⌘ held a letter is a shortcut key, even if IME started composing.
                            held != null -> {
                                input.key(held.name, held.modifiers)
                                field = blank
                            }
                            // Keep IME pre-edit composition locally until the word is committed.
                            now.isNotEmpty() && v.composition != null -> {
                                field = v
                            }
                            // Committed text: send immediately to the remote computer and stay empty.
                            now.isNotEmpty() -> {
                                val submit = now.endsWith("\n")
                                val body = now.trimEnd('\n')
                                if (body.isNotEmpty()) input.type(body, submit = submit)
                                else if (submit) input.key("enter", emptyList())
                                field = blank
                            }
                            text.isNotEmpty() -> field = blank // composition cleared / deleted
                            else -> {
                                if (v.selection.collapsed) CaretPad.keys(field.text.length, field.selection.start, v.text.length, v.selection.start)
                                    .forEach { input.key(it, emptyList()) }
                                field = if (v.text.length != blank.text.length) blank else v
                            }
                        }
                    },
                    keyboardOptions = KeyboardOptions(autoCorrectEnabled = false, imeAction = ImeAction.Send),
                    keyboardActions = KeyboardActions(onSend = {
                        if (text.isNotEmpty()) input.type(text, submit = true) else input.key("enter", emptyList())
                        field = blank
                    }),
                    singleLine = true,
                    modifier = Modifier
                        .size(1.dp)
                        .alpha(0f)
                        .focusRequester(focus)
                        .onPreviewKeyEvent(::handlePhysicalKey),
                )
            }
        }
        Column(Modifier.fillMaxSize()) {
            model.snapshot?.host?.takeIf { !small && permissionsMissing(it) }?.let {
                com.anyremote.app.ui.PermissionBanner(
                    it,
                    Modifier.then(if (hideStatusBar) Modifier else Modifier.statusBarsPadding()).padding(start = 12.dp, end = 12.dp, top = 8.dp),
                    compact = true,
                )
            }
            PictureAndBar(side = sideBar, over = small, Modifier.weight(1f).fillMaxWidth(), picture = {
            Column(Modifier.fillMaxSize().then(if (small || sideBar || hideStatusBar) Modifier else Modifier.statusBarsPadding())) {
                StreamPane(
                    model, target, alongside = false, mode = mode, turned = turned, room = room, size = size, fill = false,
                    quality = quality, codecPref = codecPref, fpsPref = fpsPref, titlePref = titlePref, privacy = privacy, typing = typing,
                    active = split != null && !splitActive,
                    cursor = cursor,
                    controlMode = controlMode,
                    joystickAction = joystickAction,
                    leftStickKeys = leftStickKeys,
                    onLeftStickKeys = ::setLeftStickKeys,
                    joystickSpeed = joystickSpeed,
                    joystickEnabled = split == null || !splitActive,
                    prefs = prefs,
                    pointerPicture = events.pointerPicture,
                    pointerVisible = events.pointerVisible,
                    label = if (second == null) target.title else model.connection.host.hostname,
                    onActivate = { if (split != null) splitActive = false },
                    onStarted = { mainStarts++ },
                    onResized = { mainResized = it },
                    onLeave = { model.streaming = null },
                    onReady = { ready = it },
                    network = networkStatus(), networkPinned = networkPinned, onNetworkDetails = { networkShown = true },
                    input = mainInput, pip = pip,
                )
                if (!small) split?.let { s ->
                    Spacer(Modifier.height(2.dp))
                    key2(second to s.windowId) {
                        StreamPane(
                            model, s, alongside = true, mode = PortraitMode.FIT_WIDTH,
                            quality = quality, codecPref = codecPref, fpsPref = fpsPref, titlePref = titlePref, privacy = second?.let {
                                val host = it.snapshot.host
                                host.os.isNotBlank() && host.os != "windows" &&
                                    (model.prefsOf(host.hostId).privacy ?: prefs.getBoolean("desktopPrivacy", true))
                            } ?: privacy,
                            typing = typing, active = splitActive, label = s.title, peer = second,
                            cursor = splitCursor,
                            controlMode = splitControlMode,
                            joystickAction = joystickAction,
                            leftStickKeys = leftStickKeys,
                            onLeftStickKeys = ::setLeftStickKeys,
                            joystickSpeed = joystickSpeed,
                            joystickEnabled = splitActive,
                            prefs = prefs,
                            pointerPicture = if (second == null) events.pointerPicture else null,
                            pointerVisible = second == null && events.pointerVisible,
                            onActivate = { splitActive = true },
                            onClose = { closeSplit() },
                            followStarts = if (second == null) mainStarts else 0,
                            input = splitInput!!,
                        )
                    }
                }
            }

            }) {
            // Keys, typing, and leaving.
            if (!small && sideBar) {
                LiveMicControls(model, askMic, !otherActive && voice.isIdle) { askMic = false }
                CompositionLocalProvider(LocalRowHeld provides ::customize, LocalBarTurned provides false) {
                    BoxWithConstraints(
                        Modifier
                            .fillMaxHeight()
                            .onSizeChanged { barWidth = it.width }
                            .background(Color(0xFF111113))
                            .pointerInput(Unit) {}
                            .navigationBarsPadding()
                            .padding(horizontal = 4.dp, vertical = 6.dp),
                    ) {
                        val count = 2 + shownItems.size
                        val fits = ROW_HEIGHT * count <= maxHeight
                        Column(
                            horizontalAlignment = Alignment.CenterHorizontally,
                            verticalArrangement = if (fits) Arrangement.SpaceBetween else Arrangement.Top,
                            modifier = Modifier.fillMaxHeight(),
                        ) {
                            RowButton(48.dp, Icons.AutoMirrored.Filled.ArrowBack, backName, label = "返回") { model.streaming = null }
                            RowButton(48.dp, Icons.Outlined.GridView, "更多", on = over == Over.MORE) { toggle(Over.MORE) }
                            if (fits) {
                                shownItems.forEach { key2(it) { button(it, 48.dp) } }
                            } else {
                                Column(
                                    horizontalAlignment = Alignment.CenterHorizontally,
                                    modifier = Modifier.weight(1f).verticalScroll(rememberScrollState()),
                                ) {
                                    shownItems.forEach { key2(it) { button(it, 48.dp) } }
                                }
                            }
                        }
                    }
                }
            } else if (!small) Column(Modifier.fillMaxWidth().onSizeChanged { barHeight = it.height }.background(Color(0xFF111113)).pointerInput(Unit) {}.navigationBarsPadding().imePadding()) {
                LiveMicControls(model, askMic, !otherActive && voice.isIdle) { askMic = false }
                if (skydive) {
                    SkydiveBar(model, { askMic = true }) { skydive = false }
                } else if (!voice.isIdle) {
                    VoiceBar(
                        voice = voice,
                        target = voiceTarget,
                        core = model.core,
                        prefs = prefs,
                        showIdleButton = false,
                        onPressEnter = { input.key("enter", emptyList()) },
                        onAutoSubmitChanged = { voiceToggleTick++ },
                        // As tall as the row it stands in for, so the picture keeps its size.
                        modifier = Modifier.height(ROW_HEIGHT + 16.dp),
                    )
                }
                // The row while typing, unless 快捷键 have a button of their own: the keys, and 收起.
                val keysOnly = typing && over == null && StreamBarItem.KEYS in bar.hidden
                if (!skydive && voice.isIdle && keysOnly) Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(vertical = 8.dp)) {
                    Row(
                        horizontalArrangement = Arrangement.spacedBy(6.dp),
                        modifier = Modifier.weight(1f).horizontalScroll(rememberScrollState()).padding(horizontal = 12.dp),
                    ) {
                    StreamKey.all(keyOS).forEach { k -> KeyChip(k.label, barTurned, on = k.isCommand && input.command) { input.press(k) } }
                    }
                    IconButton({ typing = false }) { Icon(Icons.Outlined.KeyboardHide, "收起键盘", tint = Color.White, modifier = if (barTurned) Modifier.quarterTurned() else Modifier) }
                }
                if (!skydive && voice.isIdle && !keysOnly) CompositionLocalProvider(LocalRowHeld provides ::customize, LocalBarTurned provides barTurned) { BoxWithConstraints(Modifier.fillMaxWidth().padding(8.dp)) {
                    // On a small phone the buttons move closer together; with more of them added than
                    // fit even so, the row is swiped through.
                    val count = 2 + shownItems.size
                    val cell = (maxWidth / count).coerceIn(38.dp, 48.dp)
                    val fits = 38.dp * count <= maxWidth // not cell * count: rounded, it can come out wider
                    if (over == Over.CUSTOMIZE) CustomRow(
                        model, target, shownItems, maxWidth, picked, onPick = { picked = if (picked == it) null else it },
                        onMove = ::moveInRow, onTake = { if (picked == it) picked = null; changeBar(bar.hide(it)) },
                    )
                    else Row(horizontalArrangement = Arrangement.SpaceBetween, modifier = Modifier.fillMaxWidth()) {
                        RowButton(
                            cell, Icons.AutoMirrored.Filled.ArrowBack,
                            backName, label = "返回",
                        ) { model.streaming = null }
                        RowButton(cell, Icons.Outlined.GridView, "更多", on = over == Over.MORE) { toggle(Over.MORE) }
                        if (fits) shownItems.forEach { key2(it) { button(it, cell) } }
                        else Row(Modifier.weight(1f).horizontalScroll(rememberScrollState())) {
                            shownItems.forEach { key2(it) { button(it, 48.dp) } }
                        }
                    }
                } }
            }
            }
        }
        if (small) return@Box
        if (networkShown) NetworkStatusSheet(
            networkStatus(), networkPinned,
            onPinned = { networkPinned = it; prefs.edit().putBoolean(NetworkStatus.PINNED, it).apply() },
            onDismiss = { networkShown = false },
        )
        androidx.compose.animation.AnimatedVisibility(!hintSeen && isDesktop && pointer && ready && split == null, enter = fadeIn(), exit = fadeOut()) {
            com.anyremote.app.ui.GestureHintCard(arrow = false) {
                hintSeen = true
                prefs.edit().putBoolean(com.anyremote.app.core.GESTURE_HINT_KEY, true).apply()
            }
        }
        val above = with(LocalDensity.current) { barHeight.toDp() } + 8.dp
        val beside = with(LocalDensity.current) { barWidth.toDp() } + 8.dp
        // On its side the phone has little height: what doesn't fit is scrolled to.
        val panelMax = if (sideBar) {
            (LocalConfiguration.current.screenHeightDp.dp - 20.dp).coerceAtLeast(160.dp)
        } else {
            (LocalConfiguration.current.screenHeightDp.dp - above - 40.dp).coerceAtLeast(160.dp)
        }
        val overPanel = if (sideBar) {
            Modifier.align(Alignment.CenterEnd).padding(end = beside, top = 10.dp, bottom = 10.dp).widthIn(max = 440.dp)
        } else {
            Modifier.align(Alignment.BottomCenter).padding(bottom = above).then(
                // Read with the phone held sideways: as wide as the picture is tall, as tall as the phone is wide.
                if (barTurned) Modifier.quarterTurned(minOf(panelMax, 520.dp)) else Modifier.widthIn(max = 560.dp),
            )
        }
        val quiet = voice.isIdle && !skydive
        val close = { over = null }
        // Keys, clicks and how the picture shows stay open: one is tried after another.
        if (over == Over.KEYS && quiet) Panel(overPanel, panelMax) {
            PanelTitle("快捷键", null, "完成", close)
            StreamKey.all(keyOS).chunked(4).forEach { row ->
                PanelRow {
                    row.forEach { k -> KeyTile(k.label, on = k.isCommand && input.command) { input.press(k) } }
                    repeat(4 - row.size) { Spacer(Modifier.weight(1f)) }
                }
            }
        }
        if (over == Over.MOUSE && quiet) AnyRemoteTheme(dark = true) { Panel(overPanel, panelMax) {
            PanelTitle(say("鼠标", "Mouse"), null, say("收起", "Hide"), close)
            Segments(ControlMode.entries, activeControlMode, { it.title }) { setActiveControlMode(it) }
            Column {
                if (activeControlMode == ControlMode.JOYSTICK) {
                    SettingRow(say("摇杆布局", "Layout")) {
                        Segments(JoystickAction.entries, joystickAction, { it.title }) { setJoystickMode(it) }
                    }
                    if (joystickAction == JoystickAction.DUAL) {
                        SettingRow(say("左摇杆", "Left stick")) {
                            Segments(LeftStickKeys.entries, leftStickKeys, { it.title }) { setLeftStickKeys(it) }
                        }
                    }
                    if (joystickAction.hasRightStick) {
                        SettingRow(say("指针速度", "Pointer speed")) {
                            Segments(JoystickSpeed.entries, joystickSpeed, { it.title }) { setJoystickSpeed(it) }
                        }
                    }
                }
                SettingRow(say("右键", "Right click"), Modifier.clickable(role = Role.Button) { input.click(activeCursor.value, 1) }, StreamBarItem.RIGHT_CLICK.icon) {}
                SettingRow(say("双击", "Double click"), Modifier.clickable(role = Role.Button) { input.doubleClick(activeCursor.value) }, Icons.Outlined.TouchApp) {}
            }
            PanelHeading(activeControlMode.hint(joystickAction))
        } }
        if (over == Over.DISPLAY && quiet) AnyRemoteTheme(dark = true) { Panel(overPanel, panelMax) {
            PanelTitle("屏幕", null, "收起", close)
            val hostOs = model.snapshot?.host?.os
            val resizable = isDesktop && (hostOs == "darwin" || hostOs == "windows" || hostOs == "linux") // supports custom display sizes
            Segments(if (resizable) PortraitMode.entries else PortraitMode.GENERAL, mode, { it.title }) { showAs(it) }
            Column {
                if (resizable && mode == PortraitMode.CUSTOM) DetailRow("分辨率", size.title) { over = Over.SIZE }
                if ((resizable || !isDesktop) && mode == PortraitMode.REFLOW) {
                    SettingRow(say("大小", "Size")) {
                        Segments(ScreenRoom.entries, room, { r ->
                            when (r) {
                                ScreenRoom.LARGE -> say(r.title, "Large")
                                ScreenRoom.MEDIUM -> say(r.title, "Medium")
                                ScreenRoom.WIDE -> say(r.title, "Wide")
                            }
                        }) { pick(it) }
                    }
                }
                SettingRow("方向") { Segments(listOf(false, true), landscapeSelected, { if (it) "横" else "竖" }) { if (it != landscapeSelected) setLandscape(it) } }
                SettingRow(say("画质", "Quality")) { Segments(StreamQuality.entries, quality, { it.title }) { pick(it) } }
                SettingRow(say("编码", "Codec")) { Segments(StreamCodecPref.visibleEntries(), codecPref, { it.title }) { pickCodec(it) } }
                SettingRow(say("帧率", "FPS")) { Segments(StreamFpsPref.entries, fpsPref, { it.title }) { pickFps(it) } }
                SettingRow(say("顶部名称", "Top label")) { Segments(StreamTitlePref.entries, titlePref, { it.title }) { pickTitlePref(it) } }
                if (pip != null) {
                    SettingRow("画中画") {
                        Segments(PipMode.entries, pipMode, { it.title }) { pickedMode ->
                            pipMode = pickedMode
                            PipMode.save(prefs, pickedMode)
                        }
                    }
                    PanelHeading(if (pipMode == PipMode.OFF) "切换应用时以画中画小窗继续显示画面，可选择「自动开启」或「仅手动」。" else pipMode.detail)
                }
                val host = model.snapshot?.host
                if (host?.spaces == true) {
                    LaunchedEffect(host.hostId) { model.refreshState() }
                    val overview = if (host.os == "linux") "显示桌面" else "所有窗口"
                    val hasList = host.canStepSpace && host.currentSpace > 0
                    SettingRow(overview) {
                        Row(verticalAlignment = Alignment.CenterVertically) {
                            if (host.canStepSpace && !hasList) {
                                IconButton({ model.switchSpace(-1L) }) { Icon(Icons.AutoMirrored.Filled.ArrowBack, "切换到左侧桌面") }
                            }
                            TextButton({ close(); model.switchSpace(0L) }) { Text(overview) }
                            if (host.canStepSpace && !hasList) {
                                IconButton({ model.switchSpace(1L) }) { Icon(Icons.AutoMirrored.Filled.ArrowForward, "切换到右侧桌面") }
                            }
                        }
                    }
                    if (hasList) {
                        Row(
                            horizontalArrangement = Arrangement.spacedBy(8.dp),
                            modifier = Modifier.fillMaxWidth().horizontalScroll(rememberScrollState()).padding(vertical = 6.dp),
                        ) {
                            for (i in 1..host.spaceCount) {
                                val active = i == host.currentSpace
                                val note = host.spaceNames.getOrNull(i - 1).orEmpty()
                                Surface(
                                    onClick = { if (!active) model.switchSpaceTo(i.toLong()) },
                                    shape = RoundedCornerShape(10.dp),
                                    color = if (active) MaterialTheme.colorScheme.primary else Color.White.copy(alpha = 0.12f),
                                ) {
                                    Column(
                                        modifier = Modifier.widthIn(max = 136.dp).padding(horizontal = 12.dp, vertical = if (note.isEmpty()) 8.dp else 6.dp),
                                    ) {
                                        Text(
                                            "桌面 $i",
                                            color = if (active) MaterialTheme.colorScheme.onPrimary else Color.White.copy(alpha = 0.92f),
                                            style = MaterialTheme.typography.labelLarge,
                                            maxLines = 1,
                                        )
                                        if (note.isNotEmpty()) {
                                            Text(
                                                note,
                                                color = if (active) MaterialTheme.colorScheme.onPrimary.copy(alpha = 0.85f) else Color.White.copy(alpha = 0.6f),
                                                style = MaterialTheme.typography.labelSmall,
                                                maxLines = 1,
                                                overflow = TextOverflow.Ellipsis,
                                            )
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
                // Which of the computer's monitors is watched, or from a window the whole desktop.
                val displays = model.snapshot?.displays.orEmpty()
                if (displays.size > 1) displays.forEachIndexed { i, d ->
                    val here = isDesktop && d.displayId == target.windowId
                    val name = "${i + 1} · ${d.name.ifEmpty { "显示器" }}" + if (d.main) "（主）" else ""
                    SettingRow(name, Modifier.selectable(here, role = Role.RadioButton) { if (!here) model.open(d) }) {
                        if (here) Icon(Icons.Filled.Check, null, tint = MaterialTheme.colorScheme.primary)
                    }
                } else if (!isDesktop) displays.firstOrNull()?.let { d ->
                    SettingRow("整个桌面", Modifier.clickable(role = Role.Button) { model.open(d) }) {}
                }
            }
        } }
        if (over == Over.SIZE && quiet) AnyRemoteTheme(dark = true) { Panel(overPanel, panelMax) {
            PanelTitle("分辨率", "屏幕" to { over = Over.DISPLAY }, "收起", close)
            Column {
                val other = size !in ScreenSize.COMMON
                @Composable fun one(name: String, here: Boolean, pick: () -> Unit) = SettingRow(name, Modifier.selectable(here, role = Role.RadioButton, onClick = pick)) {
                    if (here) Icon(Icons.Filled.Check, null, tint = MaterialTheme.colorScheme.primary)
                }
                ScreenSize.COMMON.forEach { s -> one(s.title, s == size) { pick(s) } }
                one(if (other) "其他（${size.title}）" else "其他…", other) { typingSize = true }
            }
        } }
        if (typingSize) SizeDialog(size, { typingSize = false }) { typingSize = false; pick(it) }
        if (over == Over.QUALITY && quiet) AnyRemoteTheme(dark = true) { Panel(overPanel, panelMax) {
            PanelTitle(say("画质", "Quality"), null, say("收起", "Done"), close)
            Segments(StreamQuality.entries, quality, { it.title }) { pick(it) }
            PanelHeading(quality.detail)
            SettingRow(say("编码", "Codec")) { Segments(StreamCodecPref.visibleEntries(), codecPref, { it.title }) { pickCodec(it) } }
            SettingRow(say("帧率", "FPS")) { Segments(StreamFpsPref.entries, fpsPref, { it.title }) { pickFps(it) } }
        } }
        // Which window goes in the lower half.
        if (over == Over.SPLIT && quiet) Panel(overPanel, panelMax) {
            PanelTitle(
                if (split == null) "分屏：下半屏显示" else "切换下半屏画面",
                if (split == null) null else "关闭分屏" to { over = null; closeSplit() }, "完成", close,
            )
            val others = model.snapshot?.apps.orEmpty().flatMap { app -> app.windows.filter { it.windowId != target.windowId }.map { app to it } }
            val computers = model.retained.filter { it.displays.isNotEmpty() }
            if (computers.isEmpty() && second == null) PanelHeading("先在设备列表连接另一台电脑，即可跨设备分屏")
            computers.forEach { computer ->
                val d = computer.displays.firstOrNull { it.main } ?: computer.displays.first()
                val name = computer.host.hostname
                Row(
                    verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp),
                    modifier = Modifier.fillMaxWidth().height(52.dp).clip(RoundedCornerShape(12.dp)).tapped(name, false) {
                        val next = model.core?.let { SplitComputer(it, computer) }
                        over = null
                        if (next?.core != null) {
                            peer = next
                            split = StreamTarget(d.displayId, name, "", d.bounds)
                            splitActive = true
                        } else model.alert = "这台电脑已断开，请重新连接"
                    }.padding(horizontal = 4.dp),
                ) {
                    Icon(Icons.Outlined.DesktopWindows, null, tint = Color.White)
                    Text(name, color = Color.White, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
                    Text("整个桌面", color = Color.LightGray)
                }
            }
            others.forEach { (app, w) ->
                val name = if (w.title.isEmpty() || w.title == app.name) app.name else "${app.name} · ${w.title}"
                val here = second == null && w.windowId == split?.windowId
                Row(
                    verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp),
                    modifier = Modifier.fillMaxWidth().height(52.dp).clip(RoundedCornerShape(12.dp)).tapped(name, here) {
                        over = null
                        if (w.minimized || w.otherSpace) model.focus(w)
                        peer = null
                        split = StreamTarget(w.windowId, w.title.ifEmpty { app.name }, app.id, w.bounds)
                        splitActive = true
                    }.padding(horizontal = 4.dp),
                ) {
                    AppIcon(model, app.id, app.name, 32.dp)
                    Text(name, color = Color.White, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
                    if (here) Icon(Icons.Filled.Check, null, tint = MaterialTheme.colorScheme.primary)
                }
            }
        }
        if (over == Over.APPS && appAsked == null && quiet) Panel(overPanel, panelMax) {
            PanelTitle("应用", null, "完成", close)
            AppTiles(model, target, onApp = { appAsked = it }, onAll = { close(); switching = true }, close = close)
        }
        // Compact 4-column icon tile grid matching iOS morePanel (with 定制工具栏 as the trailing tile).
        if (over == Over.MORE && quiet) AnyRemoteTheme(dark = true) { Panel(overPanel, panelMax) {
            val hostOs = model.snapshot?.host?.os
            val tiles: List<StreamBarItem?> = StreamBarItem.more(otherItems) + listOf(null)
            tiles.chunked(4).forEach { row ->
                PanelRow {
                    row.forEach { item ->
                        if (item == null) {
                            PanelTile(Icons.Outlined.Tune, say("定制工具栏", "Customize")) { customize() }
                        } else key2(item) {
                            when (item) {
                                StreamBarItem.APPS -> PanelTile(item.icon, item.title) { over = Over.APPS }
                                StreamBarItem.DISPLAY -> PanelTile(item.icon, item.title) { over = Over.DISPLAY }
                                // Peer modes (鼠标 / 触摸 / 摇杆): never permanently highlighted blue.
                                StreamBarItem.MOUSE -> PanelTile(activeControlMode.icon, activeControlMode.title, on = false) { over = Over.MOUSE }
                                StreamBarItem.KEYS -> PanelTile(item.icon(hostOs), item.title) { over = Over.KEYS }
                                StreamBarItem.SPLIT -> PanelTile(item.icon, item.title, on = split != null) { over = Over.SPLIT }
                                StreamBarItem.FILES -> PanelTile(item.icon, item.title) { over = null; launchFilePicker() }
                                StreamBarItem.SKYDIVE -> PanelTile(item.icon, item.title) { over = null; typing = false; skydive = true }
                                StreamBarItem.MICROPHONE -> PanelTile(item.icon, item.title) { over = null; askMic = true }
                                StreamBarItem.VOICE -> PanelTile(item.icon, item.title, on = !voice.isIdle) { over = null; speak() }
                                StreamBarItem.KEYBOARD -> PanelTile(
                                    if (typing) Icons.Outlined.KeyboardHide else item.icon,
                                    if (typing) say("收起", "Hide") else item.title,
                                ) { over = null; typing = !typing }
                                StreamBarItem.ENTER -> PanelTile(item.icon, item.title) {
                                    over = null
                                    if (typing && text.isNotEmpty()) {
                                        input.type(text, submit = true)
                                        field = blank
                                    } else {
                                        input.key("enter", emptyList())
                                    }
                                }
                                StreamBarItem.RIGHT_CLICK -> PanelTile(item.icon, item.title) { over = null; input.click(activeCursor.value, 1) }
                                StreamBarItem.QUALITY -> PanelTile(item.icon, item.title) { over = Over.QUALITY }
                                StreamBarItem.PIP -> PanelTile(item.icon, item.title, on = small) {
                                    over = null
                                    if (pip?.enter() == false && events.stats != null) model.alert = "请在系统设置里允许 SnowRemote 使用画中画"
                                }
                                StreamBarItem.SOUND -> PanelTile(soundIcon, item.title, on = model.sound.on) { model.sound.turn(!model.sound.on) }
                                StreamBarItem.PRIVACY -> PanelTile(privacyIcon, item.title, on = privacy) { togglePrivacy() }
                                StreamBarItem.NETWORK -> PanelTile(item.icon, item.title, on = networkPinned) { over = null; networkShown = true }
                                StreamBarItem.HOME -> PanelTile(item.icon, item.title) { over = null; pinHome() }
                                StreamBarItem.SHARE -> PanelTile(item.icon, item.title) { over = null; shareLink() }
                            }
                        }
                    }
                    repeat(4 - row.size) { Spacer(Modifier.weight(1f)) }
                }
            }
            PanelRow {
                PanelTile(StreamBarItem.FILES.icon, say("粘贴图片到电脑", "Paste image to computer")) {
                    over = null
                    model.clipboard.sendImage()
                }
            }
        } }
        if (over == Over.CUSTOMIZE) Panel(overPanel, panelMax) {
            PanelTitle("定制工具栏", "恢复默认" to { picked = null; changeBar(bar.standard) }, "完成") { over = null }
            PanelHeading(if (otherItems.isEmpty()) "全部工具均已添加至工具栏" else "轻点工具将其添加到工具栏")
            otherItems.chunked(4).forEach { row ->
                PanelRow {
                    row.forEach { item ->
                        Box(Modifier.weight(1f)) {
                            Row { PanelTile(item.icon(model.snapshot?.host?.os), item.title, description = "添加${item.title}") { changeBar(bar.append(item)) } }
                            Badge(Icons.Filled.AddCircle, Color(0xFF30D158), Modifier.align(Alignment.TopEnd).padding(5.dp))
                        }
                    }
                    repeat(4 - row.size) { Spacer(Modifier.weight(1f)) }
                }
            }
            HorizontalDivider(color = Color.White.copy(alpha = 0.2f))
            val p = picked?.takeIf { it in shownItems }
            if (p != null) PanelRow {
                KeyTile("左移", enabled = p != shownItems.first()) { moveInRow(p, -1) }
                KeyTile("右移", enabled = p != shownItems.last()) { moveInRow(p, 1) }
                KeyTile("移除", color = Color(0xFFFF8A80)) { picked = null; changeBar(bar.hide(p)) }
            } else Box(contentAlignment = Alignment.Center, modifier = Modifier.fillMaxWidth().height(48.dp)) {
                Text(
                    "长按拖动排序，或轻点图标调整位置", textAlign = TextAlign.Center,
                    color = Color.White.copy(alpha = 0.7f), style = MaterialTheme.typography.bodySmall,
                )
            }
        }
        if (over == Over.APPS && quiet) model.snapshot?.apps?.firstOrNull { it.id == appAsked }?.let { app ->
            Panel(overPanel, panelMax) {
                PanelTitle("${app.name} · ${app.windows.size} 个窗口", "应用" to { appAsked = null }, "完成", close)
                app.windows.forEach { w ->
                    val here = !isDesktop && w.windowId == target.windowId
                    Row(
                        verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp),
                        modifier = Modifier.fillMaxWidth().height(52.dp).clip(RoundedCornerShape(12.dp)).tapped(w.title.ifEmpty { app.name }, here) {
                            over = null
                            if (isDesktop) model.focus(w) else if (!here) model.open(w)
                        }.padding(horizontal = 4.dp),
                    ) {
                        AppIcon(model, app.id, app.name, 32.dp)
                        Column(Modifier.weight(1f)) {
                            Text(w.title.ifEmpty { app.name }, color = Color.White, maxLines = 1, overflow = TextOverflow.Ellipsis)
                            (if (w.minimized) "已最小化" else if (w.otherSpace) "位于其他桌面" else null)?.let {
                                Text(it, color = Color.White.copy(alpha = 0.7f), style = MaterialTheme.typography.bodySmall)
                            }
                        }
                        if (here) Icon(Icons.Filled.Check, null, tint = MaterialTheme.colorScheme.primary)
                    }
                }
            }
        }
        if (switching) SwitcherSheet(
            model, target,
        ) { switching = false; over = null }
        model.files.upload?.let {
            UploadCapsule(it, Modifier.align(Alignment.TopCenter).then(if (hideStatusBar) Modifier else Modifier.statusBarsPadding()).padding(top = 40.dp, start = 16.dp, end = 16.dp))
        } ?: model.clipboard.notice?.let {
            ClipCapsule(it, Modifier.align(Alignment.TopCenter).then(if (hideStatusBar) Modifier else Modifier.statusBarsPadding()).padding(top = 40.dp, start = 16.dp, end = 16.dp))
        }
    }
}

/// Something to tap with a short buzz, read out as one button.
@Composable
internal fun Modifier.tapped(name: String, on: Boolean, onHeld: (() -> Unit)? = null, onClick: () -> Unit): Modifier {
    val haptic = LocalHapticFeedback.current
    val act = {
        haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
        onClick()
    }
    val held = onHeld?.let { { haptic.performHapticFeedback(HapticFeedbackType.LongPress); it() } }
    return combinedClickable(onLongClick = held, onClick = act).clearAndSetSemantics {
        contentDescription = name
        role = Role.Button
        selected = on
        onClick { act(); true }
    }
}

/// What is open above the row under a remote screen.
private enum class Over { MORE, CUSTOMIZE, APPS, DISPLAY, MOUSE, KEYS, QUALITY, SIZE, SPLIT }

internal tailrec fun Context.findActivity(): Activity? = when (this) {
    is Activity -> this
    is ContextWrapper -> baseContext.findActivity()
    else -> null
}

/// Switches the system Activity orientation when the user explicitly selects 竖 or 横,
/// and restores normal sensor behavior when leaving the remote screen.
@Composable
internal fun SyncStreamOrientation(landscape: Boolean?) {
    val activity = LocalContext.current.findActivity() ?: return
    DisposableEffect(activity) {
        onDispose { activity.requestedOrientation = ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED }
    }
    LaunchedEffect(activity, landscape) {
        activity.requestedOrientation = when (landscape) {
            true -> ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE
            false -> ActivityInfo.SCREEN_ORIENTATION_USER_PORTRAIT
            null -> ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED
        }
    }
}

/// Hides the system status bar in fullscreen landscape remote control and allows revealing it
/// temporarily with a swipe. Re-applies on resume/focus gain and restores it when switching back
/// to portrait, entering PiP, or leaving the remote screen.
@Composable
internal fun SyncStreamSystemBars(hideStatusBar: Boolean) {
    val activity = LocalContext.current.findActivity() ?: return
    val view = LocalView.current
    val lifecycle = LocalLifecycleOwner.current.lifecycle
    val latestHide by rememberUpdatedState(hideStatusBar)
    val previousBehavior = remember(activity, view) {
        WindowCompat.getInsetsController(activity.window, view).systemBarsBehavior
    }
    fun apply(hidden: Boolean) {
        val controller = WindowCompat.getInsetsController(activity.window, view)
        if (hidden) {
            controller.systemBarsBehavior = WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
            controller.hide(WindowInsetsCompat.Type.statusBars())
        } else {
            controller.systemBarsBehavior = previousBehavior
            controller.show(WindowInsetsCompat.Type.statusBars())
        }
    }
    DisposableEffect(activity, view, lifecycle) {
        val observer = LifecycleEventObserver { _, event ->
            if (event == Lifecycle.Event.ON_RESUME) apply(latestHide)
        }
        val focusListener = ViewTreeObserver.OnWindowFocusChangeListener { hasFocus ->
            if (hasFocus && latestHide) apply(true)
        }
        lifecycle.addObserver(observer)
        view.viewTreeObserver.addOnWindowFocusChangeListener(focusListener)
        onDispose {
            lifecycle.removeObserver(observer)
            if (view.viewTreeObserver.isAlive) {
                view.viewTreeObserver.removeOnWindowFocusChangeListener(focusListener)
            }
            apply(false)
        }
    }
    LaunchedEffect(activity, view, hideStatusBar) {
        apply(hideStatusBar)
    }
}

/// Prevents Android landscape soft keyboards from opening a fullscreen opaque extract text box over the remote screen.
@OptIn(ExperimentalComposeUiApi::class)
@Composable
internal fun NoExtractIme(content: @Composable () -> Unit) {
    InterceptPlatformTextInput(
        interceptor = { request, nextHandler ->
            val wrapped = PlatformTextInputMethodRequest { outAttrs ->
                val ic = request.createInputConnection(outAttrs)
                outAttrs.imeOptions = outAttrs.imeOptions or
                    EditorInfo.IME_FLAG_NO_EXTRACT_UI or
                    EditorInfo.IME_FLAG_NO_FULLSCREEN
                ic
            }
            nextHandler.startInputMethod(wrapped)
        },
        content = content,
    )
}

// Inset the picture, controls and panels together. In fullscreen landscape the status bar is
// hidden, so use navigationBars to avoid reserving a top black strip while it hides. In
// multi-window mode the status bar stays visible and systemBars is kept.
@Composable
internal fun Modifier.landscapeSafeArea(enabled: Boolean, includeStatusBars: Boolean = false): Modifier =
    if (enabled) {
        val bars = if (includeStatusBars) WindowInsets.systemBars else WindowInsets.navigationBars
        windowInsetsPadding(bars.union(WindowInsets.displayCutout).union(WindowInsets.waterfall))
    } else this

/// A remote picture and its toolbar: at the bottom in portrait, or on the trailing short edge in
/// landscape, keeping the picture's Compose slot mounted across layout changes.
@Composable
internal fun PictureAndBar(side: Boolean = false, over: Boolean, modifier: Modifier, picture: @Composable () -> Unit, bar: @Composable () -> Unit) {
    Layout(contents = listOf(picture, bar), modifier = modifier) { (pictures, bars), room ->
        if (side) {
            val b = bars.map { it.measure(room.copy(minWidth = 0)) }
            val bw = b.sumOf { it.width }
            val taken = if (over) 0 else bw
            val w = (room.maxWidth - taken).coerceAtLeast(0)
            val p = pictures.map { it.measure(room.copy(minWidth = w, maxWidth = w)) }
            layout(room.maxWidth, room.maxHeight) {
                p.forEach { it.place(0, 0) }
                var x = room.maxWidth - bw
                b.forEach { it.place(x, 0); x += it.width }
            }
        } else {
            val b = bars.map { it.measure(room.copy(minHeight = 0)) }
            val taken = if (over) 0 else b.sumOf { it.height }
            val h = (room.maxHeight - taken).coerceAtLeast(0)
            val p = pictures.map { it.measure(room.copy(minHeight = h, maxHeight = h)) }
            layout(room.maxWidth, room.maxHeight) {
                p.forEach { it.place(0, 0) }
                var y = room.maxHeight - b.sumOf { it.height }
                b.forEach { it.place(0, y); y += it.height }
            }
        }
    }
}

/// What holding a button of that row does: opens 定制工具栏.
internal val LocalRowHeld = compositionLocalOf<(() -> Unit)?> { null }

/// The words of that row are turned with the picture.
private val LocalBarTurned = compositionLocalOf { false }

/// How tall the row under a remote screen is, without the room around it: a button and its name.
private val ROW_HEIGHT = 56.dp

/// A button of the row under a remote screen, in a cell this wide, its name under it (label, where the
/// one read out is longer); main: the filled one.
@Composable
internal fun RowButton(
    cell: Dp?, icon: ImageVector, name: String, label: String = name, on: Boolean = false, main: Boolean = false,
    face: (@Composable (on: Boolean) -> Unit)? = null,
    onClick: () -> Unit,
) {
    if (cell == null) { // in 更多
        SettingRow(label, Modifier.clickable(role = Role.Button, onClick = onClick), icon) {}
        return
    }
    val scheme = MaterialTheme.colorScheme
    val tint = if (on) scheme.primary else Color.White
    Column(
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.Center,
        modifier = Modifier.size(cell, ROW_HEIGHT).clip(RoundedCornerShape(16.dp)).tapped(name, on, LocalRowHeld.current, onClick)
            .then(if (LocalBarTurned.current) Modifier.quarterTurned() else Modifier),
    ) {
        Box(
            contentAlignment = Alignment.Center,
            modifier = Modifier.size(minOf(36.dp, cell - 2.dp)).background(if (main) scheme.primary else Color.White.copy(alpha = 0.1f), CircleShape),
        ) { if (face != null) face(on) else Icon(icon, null, tint = if (main) scheme.onPrimary else tint, modifier = Modifier.size(20.dp)) }
        // In dp, not sp: the cell doesn't grow with the phone's text size.
        val size = with(LocalDensity.current) { 10.dp.toSp() }
        Text(label, color = tint, fontSize = size, lineHeight = size * 1.3f, maxLines = 1, softWrap = false)
    }
}

/// 应用 in the row: whose window is on screen, on the whole desktop the one in front there, by its icon
/// in its colors. The desktop with no window in front has a symbol like the buttons beside it.
@Composable
private fun BarFace(model: AppModel, target: StreamTarget, on: Boolean = false) {
    val front = if (target.appId.isEmpty()) model.snapshot?.frontApp else null
    if (front != null) AppIcon(model, front.id, front.name, 22.dp)
    else if (target.appId.isEmpty()) {
        Icon(Icons.Outlined.CallToAction, null, tint = if (on) MaterialTheme.colorScheme.primary else Color.White, modifier = Modifier.size(20.dp))
    } else AppIcon(model, target.appId, model.snapshot?.apps?.firstOrNull { it.id == target.appId }?.name ?: target.title, 22.dp)
}

/// 应用: compact 4-column icon-only grid of open apps above the bar (keeps the keyboard open),
/// plus a trailing tile for 全部应用. One with several windows asks which (onApp).
@Composable
private fun AppTiles(model: AppModel, target: StreamTarget, onApp: (String) -> Unit, onAll: () -> Unit, close: () -> Unit) {
    val isDesktop = target.appId.isEmpty()
    val apps = model.snapshot?.apps?.filter { it.windows.isNotEmpty() } ?: emptyList()
    // Append a null sentinel for the trailing 全部应用 tile so it flows cleanly in the 4-column grid.
    val entries: List<com.anyremote.app.core.AppEntry?> = apps + listOf(null)
    entries.chunked(4).forEach { row ->
        PanelRow {
            row.forEach { x ->
                if (x == null) {
                    Box(
                        contentAlignment = Alignment.Center,
                        modifier = Modifier.weight(1f).height(58.dp).clip(RoundedCornerShape(14.dp))
                            .tapped("全部应用", false, onClick = onAll),
                    ) {
                        Box(
                            contentAlignment = Alignment.Center,
                            modifier = Modifier.size(44.dp).background(Color.White.copy(alpha = 0.12f), RoundedCornerShape(11.dp)),
                        ) {
                            Icon(Icons.Outlined.GridView, null, tint = Color.White.copy(alpha = 0.85f), modifier = Modifier.size(22.dp))
                        }
                    }
                } else {
                    LaunchedEffect(x.id) { model.needIcon(x.id) }
                    AppIconTile(
                        here = !isDesktop && x.id == target.appId,
                        count = x.windows.size,
                        face = { AppIcon(model, x.id, x.name, 44.dp) },
                        description = if (x.windows.size > 1) "${x.name}，${x.windows.size} 个窗口" else x.name,
                    ) {
                        val w = x.windows.first()
                        if (x.windows.size > 1) onApp(x.id)
                        else {
                            close()
                            if (isDesktop) model.focus(w) else if (w.windowId != target.windowId) model.open(w)
                        }
                    }
                }
            }
            repeat(4 - row.size) { Spacer(Modifier.weight(1f)) }
        }
    }
}

@Composable
private fun RowScope.AppIconTile(here: Boolean, count: Int, face: @Composable () -> Unit, description: String, onClick: () -> Unit) {
    val accent = MaterialTheme.colorScheme.primary
    Box(
        contentAlignment = Alignment.Center,
        modifier = Modifier.weight(1f).height(58.dp).clip(RoundedCornerShape(14.dp))
            .background(if (here) accent.copy(alpha = 0.28f) else Color.Transparent)
            .then(if (here) Modifier.border(1.5.dp, accent.copy(alpha = 0.75f), RoundedCornerShape(14.dp)) else Modifier)
            .tapped(description, here, onClick = onClick),
    ) {
        Box {
            face()
            if (count > 1) Text(
                "$count", color = Color.White, style = MaterialTheme.typography.labelSmall, textAlign = TextAlign.Center,
                modifier = Modifier.align(Alignment.TopEnd).offset(6.dp, (-6).dp).background(Color(0xFF595959), CircleShape)
                    .widthIn(min = 18.dp).padding(horizontal = 5.dp, vertical = 1.dp),
            )
        }
    }
}

/// The row while it is changed: 返回 and 更多 stay, the others are tapped, dragged or taken away.
@Composable
private fun CustomRow(
    model: AppModel, target: StreamTarget, items: List<StreamBarItem>, width: Dp, picked: StreamBarItem?,
    onPick: (StreamBarItem) -> Unit, onMove: (StreamBarItem, Int) -> Boolean, onTake: (StreamBarItem) -> Unit,
) {
    val haptic = LocalHapticFeedback.current
    val move by rememberUpdatedState(onMove)
    val row by rememberUpdatedState(items)
    var held by remember { mutableStateOf<StreamBarItem?>(null) }
    var shift by remember { mutableFloatStateOf(0f) }
    val room = width - 84.dp
    val cell = (room / maxOf(items.size, 1)).coerceAtLeast(46.dp)
    val step = with(LocalDensity.current) { cell.toPx() }
    @Composable
    fun Face(icon: ImageVector, name: String, face: Boolean = false) {
        val size = with(LocalDensity.current) { 10.dp.toSp() }
        Column(horizontalAlignment = Alignment.CenterHorizontally, modifier = if (LocalBarTurned.current) Modifier.quarterTurned() else Modifier) {
            Box(contentAlignment = Alignment.Center, modifier = Modifier.size(36.dp)) {
                if (face) BarFace(model, target) else Icon(icon, null, tint = Color.White, modifier = Modifier.size(20.dp))
            }
            Text(name, color = Color.White, fontSize = size, lineHeight = size * 1.3f, maxLines = 1, softWrap = false)
        }
    }
    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().height(ROW_HEIGHT)) {
        listOf(Icons.AutoMirrored.Filled.ArrowBack to "返回", Icons.Outlined.GridView to "更多").forEach { (icon, name) ->
            Box(contentAlignment = Alignment.Center, modifier = Modifier.width(42.dp).alpha(0.4f).clearAndSetSemantics {}) { Face(icon, name) }
        }
        Row(
            Modifier.weight(1f).horizontalScroll(rememberScrollState(), enabled = cell * items.size > room + 1.dp)
                // On the row, not on each button: a button that changes places loses the finger.
                .pointerInput(step) {
                    detectDragGesturesAfterLongPress(
                        onDragStart = { at ->
                            shift = 0f
                            held = row.getOrNull((at.x / step).toInt())
                            if (held != null) haptic.performHapticFeedback(HapticFeedbackType.LongPress)
                        },
                        onDragEnd = { held = null }, onDragCancel = { held = null },
                    ) { change, by ->
                        val item = held ?: return@detectDragGesturesAfterLongPress
                        change.consume()
                        shift += by.x
                        while (abs(shift) > step / 2) {
                            val way = if (shift > 0) 1 else -1
                            if (!move(item, way)) break
                            shift -= way * step
                        }
                    }
                },
        ) {
            items.forEach { item ->
                key2(item) {
                    Box(
                        contentAlignment = Alignment.Center,
                        modifier = Modifier.size(cell, ROW_HEIGHT)
                            .zIndex(if (held == item) 1f else 0f).graphicsLayer { translationX = if (held == item) shift else 0f }
                            .clip(RoundedCornerShape(12.dp))
                            .background(if (picked == item) MaterialTheme.colorScheme.primaryContainer else if (held == item) Color.White.copy(alpha = 0.2f) else Color.Transparent)
                            .tapped(item.title, picked == item) { onPick(item) },
                    ) { Face(item.icon(model.snapshot?.host?.os), item.title, item == StreamBarItem.APPS) }
                    Box(contentAlignment = Alignment.TopEnd, modifier = Modifier.offset(x = -(cell / 2 - 28.dp).coerceAtLeast(0.dp)).width(0.dp).height(ROW_HEIGHT).zIndex(2f)) { // by its icon, however wide the cell
                        Box(
                            contentAlignment = Alignment.TopEnd,
                            modifier = Modifier.wrapContentWidth(Alignment.End, unbounded = true).size(20.dp).tapped("移除${item.title}", false) { onTake(item) },
                        ) { Badge(Icons.Filled.RemoveCircle, Color(0xFFFF453A), Modifier) }
                    }
                }
            }
        }
    }
}

/// A coloured + or − on a white dot.
@Composable
private fun Badge(icon: ImageVector, color: Color, modifier: Modifier) =
    Icon(icon, null, tint = color, modifier = modifier.size(18.dp).background(Color.White, CircleShape))

/// A panel's title, with what is on its left and the way out on its right.
@Composable
private fun PanelTitle(title: String, left: Pair<String, () -> Unit>?, right: String, onRight: () -> Unit) = Box(Modifier.fillMaxWidth()) {
    left?.let { (name, act) -> TextButton(onClick = act, modifier = Modifier.align(Alignment.CenterStart)) { Text(name) } }
    Text(title, color = Color.White, style = MaterialTheme.typography.titleMedium, modifier = Modifier.align(Alignment.Center))
    TextButton(onClick = onRight, modifier = Modifier.align(Alignment.CenterEnd)) { Text(right) }
}

/// A button of the row under a terminal: a picture with its name under it.
@Composable
internal fun RowScope.BarButton(icon: ImageVector, name: String, on: Boolean = false, description: String = name, onClick: () -> Unit) {
    val color = if (on) MaterialTheme.colorScheme.primary else Color.White
    Column(
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.Center,
        modifier = Modifier.weight(1f).fillMaxHeight().clip(RoundedCornerShape(24.dp)).tapped(description, on, onClick = onClick),
    ) {
        Icon(icon, null, tint = color)
        Text(name, color = color, fontSize = 12.sp, maxLines = 1)
    }
}

/// What a button of the bottom row opens, over the picture: its size stays.
@Composable
internal fun Panel(modifier: Modifier, max: Dp = Dp.Unspecified, content: @Composable ColumnScope.() -> Unit) {
    Column(
        verticalArrangement = Arrangement.spacedBy(8.dp),
        modifier = modifier.padding(horizontal = 8.dp).fillMaxWidth().clip(RoundedCornerShape(28.dp)).background(Color(0xFF1C1C1F))
            .pointerInput(Unit) { detectTapGestures { } } // between the tiles: not the picture's
            .then(if (max == Dp.Unspecified) Modifier else Modifier.heightIn(max = max).verticalScroll(rememberScrollState()))
            .padding(12.dp),
        content = content,
    )
}

@Composable
internal fun PanelHeading(name: String) =
    Text(name, color = Color.White.copy(alpha = 0.7f), style = MaterialTheme.typography.labelMedium, modifier = Modifier.padding(start = 4.dp))

@Composable
internal fun PanelRow(content: @Composable RowScope.() -> Unit) =
    Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp), content = content)

/// A choice in a panel, lit when it is on.
@Composable
internal fun RowScope.PanelTile(icon: ImageVector, name: String, on: Boolean = false, description: String = name, onClick: () -> Unit) {
    val color = if (on) MaterialTheme.colorScheme.onPrimary else Color.White
    Column(
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.spacedBy(6.dp, Alignment.CenterVertically),
        modifier = Modifier.weight(1f).height(70.dp).clip(RoundedCornerShape(16.dp))
            .background(if (on) MaterialTheme.colorScheme.primary else Color.White.copy(alpha = 0.1f))
            .tapped(description, on, onClick = onClick),
    ) {
        Icon(icon, null, tint = color)
        Text(name, color = color, fontSize = 12.sp, maxLines = 1, overflow = TextOverflow.Ellipsis, modifier = Modifier.padding(horizontal = 4.dp))
    }
}

/// A name and its control, as in the system's settings.
@Composable
private fun SettingRow(name: String, modifier: Modifier = Modifier, icon: ImageVector? = null, control: @Composable () -> Unit) = Row(
    verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp),
    modifier = modifier.fillMaxWidth().heightIn(min = 52.dp).padding(horizontal = 4.dp),
) {
    if (icon != null) Icon(icon, null, tint = Color.White, modifier = Modifier.size(22.dp))
    Text(name, color = Color.White, maxLines = 1, overflow = TextOverflow.Ellipsis)
    Box(Modifier.weight(1f), contentAlignment = Alignment.CenterEnd) { control() }
}

/// One that opens more.
@Composable
private fun DetailRow(name: String, value: String, icon: ImageVector? = null, onClick: () -> Unit) =
    SettingRow(name, Modifier.clickable(role = Role.Button, onClick = onClick), icon) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            Text(value, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
            Icon(Icons.AutoMirrored.Filled.KeyboardArrowRight, null, tint = MaterialTheme.colorScheme.onSurfaceVariant)
        }
    }

/// 分辨率 of one's own.
@Composable
internal fun SizeDialog(now: ScreenSize, onDismiss: () -> Unit, onPick: (ScreenSize) -> Unit) {
    var width by remember { mutableStateOf(now.width.toString()) }
    var height by remember { mutableStateOf(now.height.toString()) }
    val typed = ScreenSize.typed(width, height)
    val numbers = KeyboardOptions(keyboardType = androidx.compose.ui.text.input.KeyboardType.Number)
    androidx.compose.material3.AlertDialog(
        onDismissRequest = onDismiss, title = { Text("分辨率") },
        text = {
            Column(verticalArrangement = Arrangement.spacedBy(12.dp)) {
                Row(horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                    OutlinedTextField(width, { width = it }, Modifier.weight(1f), label = { Text("宽") }, singleLine = true, keyboardOptions = numbers)
                    OutlinedTextField(height, { height = it }, Modifier.weight(1f), label = { Text("高") }, singleLine = true, keyboardOptions = numbers)
                }
                Text("宽和高均须为 ${ScreenSize.SIDES.first}–${ScreenSize.SIDES.last} 像素")
            }
        },
        confirmButton = { TextButton({ typed?.let(onPick) }, enabled = typed != null) { Text("确定") } },
        dismissButton = { TextButton(onDismiss) { Text("取消") } },
    )
}

/// One of a few, by name.
@OptIn(androidx.compose.material3.ExperimentalMaterial3Api::class)
@Composable
internal fun <T> Segments(all: List<T>, picked: T, title: (T) -> String, onPick: (T) -> Unit) =
    androidx.compose.material3.SingleChoiceSegmentedButtonRow(Modifier.widthIn(max = 420.dp).fillMaxWidth()) {
        all.forEachIndexed { i, one ->
            SegmentedButton(
                selected = one == picked, onClick = { onPick(one) }, icon = {},
                shape = androidx.compose.material3.SegmentedButtonDefaults.itemShape(i, all.size),
            ) { Text(title(one), fontSize = 13.sp, maxLines = 1, softWrap = false) }
        }
    }

/// Lays what it is on out for the space turned a quarter, and turns it clockwise into place: touches and
/// sizes inside are the turned ones. Only while the space is upright (by held, while that says).
private fun Modifier.quarterTurn(on: Boolean, held: Boolean, upright: BooleanArray) = if (!on) this else layout { m, c ->
    val (w, h) = c.maxWidth to c.maxHeight
    if (!held) upright[0] = h > w
    if (!upright[0]) {
        val p = m.measure(c)
        layout(p.width, p.height) { p.place(0, 0) }
    } else {
        val p = m.measure(Constraints.fixed(h, w))
        layout(w, h) { p.placeWithLayer((w - h) / 2, (h - w) / 2) { rotationZ = 90f } }
    }
}

/// Its content turned a quarter clockwise, as the picture is, in the room it then takes: as wide as given
/// (as it reads), or as it comes.
private fun Modifier.quarterTurned(width: Dp? = null) = layout { m, c ->
    val p = m.measure(Constraints(maxWidth = width?.roundToPx()?.coerceAtMost(c.maxHeight) ?: Constraints.Infinity, maxHeight = c.maxWidth))
    val (w, h) = c.constrainWidth(p.height) to c.constrainHeight(p.width)
    layout(w, h) { p.placeWithLayer((w - p.width) / 2, (h - p.height) / 2) { rotationZ = 90f } }
}

@Composable
private fun RowScope.KeyTile(label: String, color: Color = Color.White, enabled: Boolean = true, on: Boolean = false, onClick: () -> Unit) {
    Box(
        contentAlignment = Alignment.Center,
        modifier = Modifier.weight(1f).height(48.dp).clip(RoundedCornerShape(14.dp)).background(if (on) MaterialTheme.colorScheme.primary else Color.White.copy(alpha = 0.1f))
            .then(if (enabled) Modifier.tapped(label, on, onClick = onClick) else Modifier),
    ) { Text(label, color = if (enabled) color else color.copy(alpha = 0.4f), style = MaterialTheme.typography.titleMedium, maxLines = 1) }
}

@Composable
private fun KeyChip(label: String, turned: Boolean, on: Boolean = false, onClick: () -> Unit) {
    Box(
        contentAlignment = Alignment.Center,
        modifier = Modifier.widthIn(min = 52.dp).height(48.dp).clip(RoundedCornerShape(14.dp))
            .background(if (on) MaterialTheme.colorScheme.primary else Color.White.copy(alpha = 0.1f)).tapped(label, on, onClick = onClick)
            .padding(horizontal = 12.dp),
    ) {
        Text(
            label, color = Color.White, style = if (turned) MaterialTheme.typography.labelMedium else MaterialTheme.typography.titleMedium, maxLines = 1,
            modifier = if (turned) Modifier.quarterTurned() else Modifier,
        )
    }
}

@Composable
private fun key2(k: Any, content: @Composable () -> Unit) = androidx.compose.runtime.key(k) { content() }

/// Pictures a second and how long one takes to arrive, on top of 显示.
private fun speedText(model: AppModel, st: StreamStats?): String? = when {
    !model.connection.answers -> null // the picture spins
    st != null && st.fps > 0 -> {
        val localFps = VideoDecoder.currentDecodedFps()
        val shownFps = if (localFps > 0) localFps else st.recvFps
        val delay = st.responseMs?.let { " · 操作约 ${Math.round(it)} ms" }
            ?: st.frameMs.takeIf { it > 0 }?.let { " · 画面 ${Math.round(it)} ms" }.orEmpty()
        "${Math.round(shownFps)} 帧$delay"
    }
    else -> st?.networkMs(model.rttMs?.toInt())?.let { "$it ms" }
}

/// A short line on what happened to the clipboard shared with the computer.
@Composable
fun ClipCapsule(text: String, modifier: Modifier = Modifier) {
    Surface(shape = RoundedCornerShape(50), color = MaterialTheme.colorScheme.surfaceContainerHigh, shadowElevation = 4.dp, modifier = modifier) {
        Text(text, maxLines = 1, style = MaterialTheme.typography.bodySmall, modifier = Modifier.padding(horizontal = 14.dp, vertical = 8.dp))
    }
}

/// The capsule showing a file on its way, and where it went.
@Composable
fun UploadCapsule(upload: Upload, modifier: Modifier = Modifier) {
    Surface(shape = RoundedCornerShape(50), color = MaterialTheme.colorScheme.surfaceContainerHigh, shadowElevation = 4.dp, modifier = modifier) {
        Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.padding(horizontal = 14.dp, vertical = 8.dp)) {
            when {
                upload.error != null -> {
                    Icon(Icons.Outlined.ErrorOutline, null, tint = Color(0xFFFF9F0A), modifier = Modifier.size(18.dp))
                    Spacer(Modifier.width(8.dp))
                    Text("${upload.name} 发送失败：${upload.error}", maxLines = 2, style = MaterialTheme.typography.bodySmall)
                }
                upload.done -> {
                    Icon(Icons.Outlined.CheckCircle, null, tint = Color(0xFF30D158), modifier = Modifier.size(18.dp))
                    Spacer(Modifier.width(8.dp))
                    Text(
                        if (upload.pasted) "${upload.name} 已粘贴至远端窗口" else "${upload.name} 已保存至远端电脑的「下载/SnowRemote」",
                        maxLines = 2, style = MaterialTheme.typography.bodySmall,
                    )
                }
                else -> Column {
                    Text("正在发送 ${upload.name}", maxLines = 1, overflow = TextOverflow.Ellipsis, style = MaterialTheme.typography.bodySmall)
                    Spacer(Modifier.height(4.dp))
                    if (upload.total > 0) LinearProgressIndicator(progress = { upload.fraction }, modifier = Modifier.width(180.dp))
                    else LinearProgressIndicator(Modifier.width(180.dp))
                }
            }
        }
    }
}

/// One window's picture and its gestures. The first (alongside = false) owns the stream; a second
/// one runs alongside it and starts again each time the first does (followStarts).
@Composable
private fun ColumnScope.StreamPane(
    model: AppModel,
    target: StreamTarget,
    alongside: Boolean,
    mode: PortraitMode,
    turned: Boolean = false,
    room: ScreenRoom = ScreenRoom.LARGE,
    size: ScreenSize = ScreenSize.STANDARD,
    fill: Boolean = false,
    quality: StreamQuality,
    codecPref: StreamCodecPref = StreamCodecPref.AUTO,
    fpsPref: StreamFpsPref = StreamFpsPref.AUTO,
    titlePref: StreamTitlePref = StreamTitlePref.AUTO,
    privacy: Boolean,
    typing: Boolean,
    active: Boolean,
    label: String,
    cursor: MutableState<Offset>? = null,
    controlMode: ControlMode = ControlMode.TOUCH,
    joystickAction: JoystickAction = JoystickAction.DUAL,
    leftStickKeys: LeftStickKeys = LeftStickKeys.WASD,
    onLeftStickKeys: (LeftStickKeys) -> Unit = {},
    joystickSpeed: JoystickSpeed = JoystickSpeed.NORMAL,
    joystickEnabled: Boolean = true,
    prefs: SharedPreferences? = null,
    pointerPicture: PointerPicture? = null,
    pointerVisible: Boolean = false,
    onActivate: () -> Unit,
    input: InputSender,
    onClose: (() -> Unit)? = null,
    onLeave: () -> Unit = {},
    /// There is a picture, and nothing over it.
    onReady: (Boolean) -> Unit = {},
    onStarted: () -> Unit = {},
    onResized: (Boolean) -> Unit = {},
    followStarts: Int = 0,
    network: NetworkStatus? = null,
    networkPinned: Boolean = false,
    onNetworkDetails: () -> Unit = {},
    pip: PictureInPicture? = null,
    peer: SplitComputer? = null,
) {
    val small = pip?.on == true
    val core = if (peer == null) model.core else peer.core
    val connected = peer?.connected ?: model.connection.answers
    val arranging = peer?.arranging ?: model.arranging
    val goneWindows = if (peer == null) model.goneWindows else emptySet()
    val haptic = LocalHapticFeedback.current
    var videoSize by remember(target.windowId) { mutableStateOf(IntSize.Zero) }
    // Another window or screen: the last picture stays, in its shape, until the new one's first.
    var lastSize by remember { mutableStateOf(IntSize.Zero) }
    val shownSize = if (videoSize == IntSize.Zero) lastSize else videoSize
    val switched = remember(target.windowId) { lastSize != IntSize.Zero }
    val screen = remember { DecoderScreen() }
    var jpeg by remember(target.windowId) { mutableStateOf<Bitmap?>(null) }
    var scale by remember(target.windowId) { mutableFloatStateOf(1f) }
    var offset by remember(target.windowId) { mutableStateOf(Offset.Zero) }
    var boxSize by remember { mutableStateOf(IntSize.Zero) }
    val touchSlop = LocalViewConfiguration.current.touchSlop
    val density = LocalDensity.current
    val isDesktop = target.appId.isEmpty()
    // The space the picture has with the keyboard down: reflow shapes the window (or, for the
    // whole desktop, the computer's screen) like it.
    var viewport by remember { mutableStateOf(IntSize.Zero) }
    var resized by remember(target.windowId) { mutableStateOf(false) }
    val currentMode by rememberUpdatedState(mode)
    val currentPrivacy by rememberUpdatedState(privacy)
    val currentRoom by rememberUpdatedState(room)
    val currentSize by rememberUpdatedState(size)
    val q by rememberUpdatedState(quality)
    val activate by rememberUpdatedState(onActivate)
    val longPressMs = LocalViewConfiguration.current.longPressTimeoutMillis

    DisposableEffect(input) { onDispose { input.stopFling() } }

    // Touches come as the finger moves, not gathered up for the next frame.
    val view = LocalView.current
    DisposableEffect(view) {
        if (Build.VERSION.SDK_INT >= 30) view.requestUnbufferedDispatch(InputDevice.SOURCE_CLASS_POINTER)
        onDispose { if (Build.VERSION.SDK_INT >= 30) view.requestUnbufferedDispatch(InputDevice.SOURCE_CLASS_NONE) }
    }

    val decoder = remember(target.windowId) {
        VideoDecoder(
            onSize = { w, h ->
                if (w > 0 && h > 0) {
                    videoSize = IntSize(w, h)
                    lastSize = videoSize
                }
            },
            onJpeg = {
                jpeg = it
                input.noteFrameRendered()
            },
            onBroken = { core?.requestWindowKeyframe(target.windowId) },
            onFrameRendered = { input.noteFrameRendered() },
        )
    }
    DisposableEffect(input) {
        onDispose { input.cancelPictureCheck() }
    }

    // Cap adaptive stream resolution to the physical pixels actually shown on screen (expanding
    // smoothly when zoomed in, matching iOS StreamSession.shownWidth) to avoid over-encoding and
    // over-decoding 3K/4K frames onto a smaller viewport.
    val localContext = LocalContext.current
    val initialScreenWidthCap = remember(target.windowId) {
        val dm = localContext.resources.displayMetrics
        val px = maxOf(dm.widthPixels, dm.heightPixels)
        maxOf(640L, ((px.toLong() + 1L) and 1L.inv()))
    }
    var shownWidthCap by remember(target.windowId) { mutableStateOf(initialScreenWidthCap) }
    val activeCodec = codecPref.resolved()
    fun maxW(): Long {
        if (pip?.on == true) return minOf(PictureInPicture.MAX_WIDTH, q.maxWidth)
        if (!q.adaptive) return q.maxWidth
        val ceiling = if (q == StreamQuality.AUTO && !model.meteredNetwork && VideoDecoder.decodes(MAX_W_ZOOMED.toInt(), 60, activeCodec)) MAX_W_ZOOMED else q.maxWidth
        return if (shownWidthCap > 0L) minOf(ceiling, shownWidthCap) else q.maxWidth
    }
    // Metered or through a relay: no more than usual. 省流量 and 30fps never ask for more.
    fun boost() = when (fpsPref) {
        StreamFpsPref.FPS_30 -> false
        StreamFpsPref.FPS_120 -> !model.connection.throughRelay
        else -> q != StreamQuality.SAVER && !model.meteredNetwork && !model.connection.throughRelay
    }
    fun fps(): Long {
        if (fpsPref == StreamFpsPref.FPS_30 || fpsPref == StreamFpsPref.FPS_60) return fpsPref.fps.toLong()
        if (fpsPref == StreamFpsPref.FPS_120) {
            return if (VideoDecoder.decodes(maxW().toInt(), 120, activeCodec)) 120L else 60L
        }
        if (!boost()) return q.fps
        @Suppress("DEPRECATION")
        val hz = view.display?.supportedModes?.maxOfOrNull { it.refreshRate } ?: 60f
        return if (hz >= 119f && VideoDecoder.decodes(maxW().toInt(), 120, activeCodec)) 120L else q.fps
    }
    fun update() {
        core?.setBoost(boost())
        core?.setLockResolution(q.lockResolution)
        core?.updateStream(target.windowId, fps(), maxW(), q.quality, q.adaptive)
    }

    /// Hands the settings to the core: the screen asked for (跟随手机 or 自定义 on the whole
    /// desktop, in points), 隐私屏保, then a new stream or the running one's new settings.
    fun push(restart: Boolean) {
        val vp = viewport // the state itself: a copy is a frame behind at the first measure
        val fit = isDesktop && currentMode == PortraitMode.REFLOW && vp.width > 0 && vp.height > 0
        // Its own size, not just the shape: the phone knows how many pixels it has.
        val (w, h) = when {
            fit -> currentRoom.screen(vp.width, vp.height)
            isDesktop && currentMode == PortraitMode.CUSTOM -> currentSize.width to currentSize.height
            else -> 0 to 0
        }
        core?.setDisplaySize(w.toLong(), h.toLong())
        core?.setPrivacy(isDesktop && currentPrivacy)
        core?.setBoost(boost())
        core?.setLockResolution(q.lockResolution)
        core?.setStreamCodec(activeCodec)
        if (!restart) {
            update()
        } else if (alongside) {
            core?.startStreamAlongside(target.windowId, fps(), maxW(), q.quality, q.adaptive)
        } else {
            core?.startStream(target.windowId, fps(), maxW(), q.quality, q.adaptive)
            onStarted()
        }
    }

    DisposableEffect(target.windowId) {
        screen.show(decoder)
        core?.setWindowSink(target.windowId, decoder)
        core?.setStreamCodec(activeCodec)
        // 跟随手机 on the whole desktop: the first measure of the picture area starts the stream (below).
        // Asked for before that, the computer would show the screen as it is, then start all over.
        if (!isDesktop || currentMode != PortraitMode.REFLOW || viewport.width > 0) push(restart = true)
        onDispose {
            core?.setWindowSink(target.windowId, null)
            if (alongside) {
                core?.stopWindowStream(target.windowId) // only this pane: the other keeps going
            } else {
                core?.stopStream()
                model.streamEvents.stats = null
            }
            decoder.close()
        }
    }
    // Back after a drop (the phone was away, the network changed): the computer knows nothing of this
    // picture any more. The second pane follows the first (below).
    // A second pane on the same computer follows the primary pane's restart.
    if (!alongside || peer != null) {
        var paused by remember(core, target.windowId) { mutableStateOf(false) }
        LaunchedEffect(core, target.windowId, model.active, small, connected) {
            if (!model.active && !small && !paused && connected) {
                paused = true
                core?.stopStreamAway()
            } else if ((model.active || small) && paused && connected) {
                paused = false
                push(restart = true)
            }
        }
    }
    val firstConnect = remember(target.windowId) { model.connects }
    if (!alongside) LaunchedEffect(model.connects) {
        if (model.connects == firstConnect) return@LaunchedEffect
        core?.setWindowSink(target.windowId, decoder)
        core?.setStreamCodec(activeCodec)
        push(restart = true)
    }
    // Unlocked: the picture starts again.
    val locked = (peer?.snapshot ?: model.snapshot)?.host?.screenLocked == true
    var wasLocked by remember(target.windowId) { mutableStateOf(locked) }
    if (!alongside || peer != null) LaunchedEffect(locked) {
        if (wasLocked && !locked && connected) push(restart = true)
        wasLocked = locked
    }
    // The first window's stream started again (it replaces all): this one runs alongside again.
    if (alongside) {
        val first = remember(target.windowId) { followStarts }
        LaunchedEffect(followStarts) { if (followStarts != first) push(restart = true) }
    }
    // Reflow resized the window on the computer: it goes back when the phone leaves it.
    DisposableEffect(target.windowId) {
        onDispose { if (resized) model.restoreWindow(target.windowId) }
    }
    LaunchedEffect(resized) { onResized(resized) }
    // 画质 / 帧率 / 编码 changed: the running stream takes the new settings.
    val firstQuality = remember(target.windowId) { quality }
    var qualityChanged by remember(target.windowId) { mutableStateOf(false) }
    LaunchedEffect(quality) {
        if (quality != firstQuality || qualityChanged) { qualityChanged = true; push(restart = false) }
    }
    val firstFpsPref = remember(target.windowId) { fpsPref }
    var fpsChanged by remember(target.windowId) { mutableStateOf(false) }
    LaunchedEffect(fpsPref) {
        if (fpsPref != firstFpsPref || fpsChanged) { fpsChanged = true; push(restart = false) }
    }
    var sentCodec by remember(target.windowId) { mutableStateOf(activeCodec) }
    LaunchedEffect(activeCodec) {
        if (activeCodec != sentCodec) {
            sentCodec = activeCodec
            decoder.reset()
            push(restart = true)
        }
    }
    var wasSmall by remember(target.windowId) { mutableStateOf(small) }
    LaunchedEffect(small) {
        if (small != wasSmall) { wasSmall = small; push(restart = false) } // as many pixels as it needs
    }
    // 隐私屏保 turned on or off.
    if (isDesktop) {
        val first = remember { privacy }
        var changed by remember { mutableStateOf(false) }
        LaunchedEffect(privacy) {
            if (privacy != first || changed) { changed = true; push(restart = false) }
        }
    }

    // 大小 or 分辨率 changed.
    if (isDesktop) {
        val now = room to size
        val first = remember { now }
        var changed by remember { mutableStateOf(false) }
        LaunchedEffect(now) {
            if (now != first || changed) { changed = true; push(restart = false) }
        }
    }

    // The whole desktop: to or from 跟随电脑, the computer drops or makes its screen for the phone with
    // a new stream; with 跟随手机, turning the phone (or the bars changing) reshapes it.
    if (isDesktop) {
        val reflow = mode == PortraitMode.REFLOW
        val firstMode = remember { mode }
        var made by remember { mutableStateOf(mode != PortraitMode.FIT_WIDTH) }
        var toggled by remember { mutableStateOf(false) }
        LaunchedEffect(mode) {
            if (mode == firstMode && !toggled) return@LaunchedEffect
            toggled = true
            val makes = mode != PortraitMode.FIT_WIDTH
            push(restart = makes != made)
            made = makes
        }
        var sent by remember { mutableStateOf(IntSize.Zero) }
        LaunchedEffect(viewport, reflow) {
            if (!reflow || viewport.width <= 0) return@LaunchedEffect
            val old = sent
            sent = viewport
            if (old.width <= 0) { // the first measure
                if (!toggled) push(restart = true) // turned on just now: that started it already
                return@LaunchedEffect
            }
            val before = old.height.toFloat() / old.width
            val after = viewport.height.toFloat() / viewport.width
            // Even a sliver matters: the shape is filled edge to edge.
            if (abs(after - before) / before > 0.005f) push(restart = false)
        }
    }

    // Reflow: the window scales by ScreenRoom (大字 / 适中 / 更宽) and matches the phone's picture area in
    // proportion. Apps that won't go that narrow keep their width and get taller instead.
    val reflows = mode == PortraitMode.REFLOW
    if (!isDesktop) LaunchedEffect(target.windowId, mode, room, turned, if (reflows) viewport else null, model.connects) {
        if (!reflows) {
            if (resized) {
                model.restoreWindow(target.windowId)
                resized = false
            }
            return@LaunchedEffect
        }
        if (viewport.width <= 0 || viewport.height <= 0) return@LaunchedEffect
        val (vw, vh) = if (turned && viewport.height > viewport.width) viewport.height to viewport.width else viewport.width to viewport.height
        val want = vw.toDouble() / vh
        val (w, h) = room.windowReflow(vw, vh)
        val before = model.liveWindow(target.windowId)?.bounds
        model.resize(target.windowId, w, Math.round(h).toDouble())
        resized = true
        for (d in listOf(150L, 450L)) { delay(d); update() }
        // Once the computer reports the new size, see whether the app let it go that narrow.
        repeat(6) { n ->
            delay(800)
            val b = model.liveWindow(target.windowId)?.bounds ?: return@LaunchedEffect
            if (before != null && abs(b.width - before.width) < 2 && abs(b.height - before.height) < 2) {
                // It may have come too early: the computer was still bringing the window from another
                // desktop or out of the Dock. Asked twice more; a window that can't be sized stays.
                if ((n == 0 || n == 2) && (abs(b.width - w) > 2 || abs(b.height - h) > 2)) {
                    model.resize(target.windowId, w, Math.round(h).toDouble())
                    for (d in listOf(150L, 450L)) { delay(d); update() }
                }
                model.refreshState()
                return@repeat
            }
            if (b.width > 0 && b.height > 0 && b.width <= maxOf(w * 2.2, 1100.0) && b.width / b.height > want * 1.04) {
                val tall = with(density) { WideFill.height(b.width.toFloat(), vw.toDp().value, vh.toDp().value, room) }
                if (tall > b.height * 1.04) {
                    model.resize(target.windowId, Math.round(b.width).toDouble(), Math.round(tall).toDouble())
                    for (d in listOf(150L, 450L)) { delay(d); update() }
                }
            }
            return@LaunchedEffect
        }
    }

    // The keyboard, whatever is typed into, takes some of the space until it has slid all the way out.
    val ime = WindowInsets.ime
    val imeUp by remember(ime, density) { derivedStateOf { ime.getBottom(density) > 0 } }
    val keyboardSpace = (typing || imeUp) && viewport.width > 0 && viewport.height > 0

    // Set when the picture is wider than the screen and slides sideways (WideFill). By the screen's
    // size without the keyboard: that coming up leaves text as large as it was.
    val wideFill = if (mode != PortraitMode.REFLOW) null else (if (keyboardSpace) viewport else boxSize).let {
        WideFill.scale(shownSize.width.toFloat(), shownSize.height.toFloat(), it.width.toFloat(), it.height.toFloat(), window = !isDesktop)
    }

    // Where the picture sits before zooming, in pixels: what each mode makes of the screen.
    val measured: IntSize = run {
        val vw = shownSize.width.takeIf { it > 0 } ?: 1600
        val vh = shownSize.height.takeIf { it > 0 } ?: 1000
        if (boxSize.width == 0 || boxSize.height == 0) return@run IntSize.Zero
        val bw = boxSize.width.toFloat()
        val bh = boxSize.height.toFloat()
        val fit = minOf(bw / vw, bh / vh)
        val ref = if (keyboardSpace && !turned) viewport else boxSize
        val rw = ref.width.toFloat()
        val rh = ref.height.toFloat()
        val k = when {
            small -> fit
            // Turned with the keyboard up, there is only a strip of it: filled.
            turned && typing -> maxOf(bw / vw, bh / vh)
            mode == PortraitMode.FIT_WIDTH -> if (turned || bw > bh) fit else bw / vw
            // Shaped like the screen: fill it. While the keyboard is up, keep full width above it.
            else -> wideFill ?: when {
                abs((vw.toFloat() / vh) / (rw / rh) - 1f) < 0.06f -> maxOf(rw / vw, rh / vh)
                typing -> maxOf(fit, bw / vw)
                else -> fit
            }
        }
        IntSize((vw * k).toInt(), (vh * k).toInt())
    }
    // The gestures below keep running as the mode or the picture changes: they read this one, not
    // the size there was at the first touch.
    val base by rememberUpdatedState(measured)
    // How far out a pinch goes: to where all of the picture shows.
    val minScale by rememberUpdatedState(if (wideFill != null && measured.width > 0) minOf(1f, boxSize.width.toFloat() / measured.width) else 1f)

    // Keeps the picture over the screen when it's bigger than it.
    fun clamp(o: Offset, s: Float): Offset {
        return Offset(
            ScreenDrag.held(o.x, base.width * s, boxSize.width.toFloat()),
            ScreenDrag.held(o.y, base.height * s, boxSize.height.toFloat()),
        )
    }

    // The phone may go from Wi-Fi to cellular, or the connection to a relay, with the stream going on.
    LaunchedEffect(target.windowId) {
        var was = boost()
        while (true) {
            delay(3000)
            if (boost() != was) { was = !was; update() }
        }
    }
    LaunchedEffect(scale, measured.width, activeCodec) {
        if (measured.width <= 0) return@LaunchedEffect
        val shownPx = (measured.width * scale).roundToInt().toLong()
        val wantCap = maxOf(640L, ((shownPx + 1L) and 1L.inv()))
        if (abs(wantCap - shownWidthCap).toFloat() / maxOf(1L, shownWidthCap) <= 0.12f) return@LaunchedEffect
        delay(350) // a pinch settles first
        shownWidthCap = wantCap
        if (q.adaptive) update()
    }

    val focusTick = if (peer != null) peer.focusClicks else model.streamEvents.textBoxClicked.let { (w, n) -> if (w == target.windowId) n else 0 }
    val keyboardPan = rememberKeyboardPan(
        windowId = target.windowId,
        mode = mode,
        turned = turned,
        typing = typing,
        imeUp = imeUp,
        wideFill = wideFill != null,
        focusTick = focusTick,
        boxW = boxSize.width,
        boxH = boxSize.height,
        measuredW = measured.width,
        measuredH = measured.height,
        densityScale = density.density,
        input = input,
        scale = scale,
        offset = offset,
        onScale = { scale = it },
        onOffset = { offset = it },
    )

    // A new mode or picture shape: start from the whole, columns from the left edge. The same shape
    // in more or fewer pixels (a pixel off, rounded) stays zoomed where it is.
    var placed by remember(target.windowId) { mutableStateOf<Pair<PortraitMode, IntSize>?>(null) }
    LaunchedEffect(mode, measured, pip?.held) {
        if (pip?.frozen == true) return@LaunchedEffect // as it was, on coming back
        val was = placed
        placed = mode to measured
        if (was != null && was.first == mode && abs(was.second.width - measured.width) <= 3 && abs(was.second.height - measured.height) <= 3) return@LaunchedEffect
        scale = 1f
        val initial = if (wideFill != null) clamp(Offset(Float.MAX_VALUE, 0f), 1f) else Offset.Zero
        offset = keyboardPan.applyIfTyping(typing, boxSize.width, boxSize.height, measured.width, measured.height, 1f, density.density, initial)
    }

    fun unbounded(p: Offset): Offset? {
        if (base.width == 0 || boxSize.width == 0) return null
        val cx = boxSize.width / 2f
        val cy = boxSize.height / 2f
        val x = (p.x - cx - offset.x) / scale + base.width / 2f
        val y = (p.y - cy - offset.y) / scale + base.height / 2f
        val rx = x / base.width
        val ry = y / base.height
        return Offset(rx, ry)
    }

    // Where a point of the screen box falls on the picture, 0–1 each way.
    fun relative(p: Offset): Offset? = unbounded(p)?.takeIf { it.x in 0f..1f && it.y in 0f..1f }

    // The same, off the picture the point of its edge nearest to it: a drag goes on along there.
    fun nearest(p: Offset): Offset? = unbounded(p)?.let { Offset(it.x.coerceIn(0f, 1f), it.y.coerceIn(0f, 1f)) }

    // Where the cursor is drawn on the screen box, in pixels.
    fun screenPoint(c: Offset) = Offset(
        boxSize.width / 2f + offset.x + (c.x - 0.5f) * base.width * scale,
        boxSize.height / 2f + offset.y + (c.y - 0.5f) * base.height * scale,
    )

    // 鼠标: the cursor moved to c. Zoomed in or overflowing above the keyboard, the picture follows it to the edges.
    fun moveCursor(c: Offset, dragging: Boolean) {
        val state = cursor ?: return
        state.value = c
        if (dragging) input.mouseDrag(c) else input.mouseMove(c)
        val overflows = base.width * scale > boxSize.width + 1 || base.height * scale > boxSize.height + 1
        if (boxSize.width == 0 || (!overflows && scale <= 1.01f && minScale == 1f)) return
        val p = screenPoint(c)
        val m = with(density) { 36.dp.toPx() }
        val dx = ScreenDrag.follow(p.x, 0f, boxSize.width.toFloat(), m)
        val dy = ScreenDrag.follow(p.y, 0f, boxSize.height.toFloat(), m)
        if (dx != 0f || dy != 0f) {
            keyboardPan.clearAnchor()
            offset = clamp(offset + Offset(dx, dy), scale)
        }
    }

    // A finger's move of d pixels, as on a trackpad, at speed dp a second.
    fun trackpad(d: Offset, speed: Float, dragging: Boolean) {
        val c = cursor?.value ?: return
        moveCursor(
            Offset(
                ScreenDrag.trackpad(c.x, d.x, base.width * scale, speed, scale),
                ScreenDrag.trackpad(c.y, d.y, base.height * scale, speed, scale),
            ),
            dragging,
        )
    }

    // Screen pixels to the window's points, for scrolling.
    fun pointsPerPixel(): Float {
        val winH = (model.liveWindow(target.windowId)?.bounds?.height ?: target.bounds.height).toFloat()
        return if (base.height > 0 && winH > 0) winH / (base.height * scale) else 1f
    }

    val pointerOn = cursor != null && (
        controlMode == ControlMode.MOUSE ||
            (controlMode == ControlMode.JOYSTICK && joystickAction.usesTrackpadScreen)
        )
    var gameCamera by remember(input) { mutableStateOf(false) }
    val showCursor = cursor != null && controlMode.scrollsAtCursor && !gameCamera
    // How far a finger held down may stray before that is a drag: a hand isn't quite still.
    val dragSlop = with(density) { 12.dp.toPx() }
    // Like the iPhone's: a tap clicks; a long press right-clicks or, moved, drags (selects text, moves
    // things); one finger scrolls the computer's window or, sideways, moves a picture wider than the
    // screen (ScreenDrag); two pinch to reposition or zoom, slide together to scroll, and
    // tapped, right-click.
    fun transform(two: TwoTouches) {
        keyboardPan.clearAnchor()
        val next = PictureTransform(scale, offset).change(
            boxSize, androidx.compose.ui.geometry.Size(base.width.toFloat(), base.height.toFloat()),
            two.focus, two.pan, two.zoom, minScale,
        )
        scale = next.scale
        offset = next.offset
    }

    val touchGestures = Modifier.pointerInput(target.windowId, input, pointerOn, showCursor) {
        awaitEachGesture {
            val down = awaitFirstDown(requireUnconsumed = false)
            if (down.isConsumed) return@awaitEachGesture // a control over the picture
            val first = firstMove(down, longPressMs, touchSlop)
            when (first) {
                "tap" -> {
                    if (!input.stoppedFling) relative(down.position)?.let { input.click(it, 0) }
                    return@awaitEachGesture
                }
                null -> {
                    val at = relative(down.position) ?: return@awaitEachGesture
                    haptic.performHapticFeedback(HapticFeedbackType.LongPress)
                    var dragging = false
                    var last = at
                    try {
                        val secondFinger = held(down) { ch ->
                            if (!dragging && (ch.position - down.position).getDistance() > dragSlop) {
                                dragging = true
                                input.mouseDown(at)
                            }
                            if (dragging) {
                                last = nearest(ch.position) ?: last
                                input.mouseDrag(last)
                            }
                        }
                        if (!secondFinger) {
                            if (!dragging) input.click(at, 1)
                            return@awaitEachGesture
                        }
                    } finally {
                        if (dragging) input.mouseUp(last) // also when the touch is taken away
                    }
                }
            }
            var from = down.position
            var drag: ScreenDrag? = null
            var fingers: TwoTouches? = null
            val began = down.uptimeMillis
            var scrollAt: Offset? = null // two fingers scroll there
            var pinched = false
            val speed = ScrollSpeed()
            var ended = began
            // The same event that told what the touch does is looked at again: nothing of it is lost.
            var ev = currentEvent
            while (true) {
                val pressed = ev.changes.filter { it.pressed }
                ended = ev.changes.maxOf { it.uptimeMillis }
                if (pressed.isEmpty()) break
                if (pressed.size >= 2) {
                    val two = fingers?.takeIf { it.holds(pressed) } ?: TwoTouches(pressed, density.density).also {
                        fingers = it
                        scrollAt = null
                        speed.reset()
                    }
                    val was = two.kind
                    two.feed(pressed)
                    val pan = two.pan
                    if (two.kind != was) {
                        val scroll = two.scrolls(
                            wide = base.width * scale > boxSize.width + 1,
                            tall = base.height * scale > boxSize.height + 1,
                            pointer = showCursor,
                        )
                        scrollAt = when {
                            !scroll -> null
                            showCursor -> cursor?.value
                            else -> relative(two.middle)
                        }
                    }
                    val at = scrollAt
                    if (at != null) {
                        val d = two.along(pan) * pointsPerPixel()
                        input.scroll(at, d.x, d.y)
                        speed.add(ended, d.x, d.y)
                    } else if (two.kind != null) {
                        transform(two)
                    }
                    ev.changes.forEach { it.consume() }
                    drag = null
                    pinched = true
                } else if (scrollAt == null) {
                    val ch = pressed[0]
                    if (pinched) { // one finger left of two: a drag of its own from here
                        pinched = false
                        from = ch.position
                        speed.reset()
                    }
                    val total = ch.position - from
                    if (drag == null && total.getDistance() > touchSlop) {
                        fingers = null // no tap of two fingers any more
                        val ph = base.height * scale
                        val bh = boxSize.height.toFloat()
                        val minY = bh / 2f - ph / 2f + offset.y
                        drag = if (ScreenDrag.edgePull(
                                at = from.y, lo = 0f, hi = bh,
                                along = total.x, across = total.y,
                                startHidden = minY < -1f, endHidden = minY + ph > bh + 1f,
                                unit = density.density,
                            )
                        ) {
                            ScreenDrag.PULL_PICTURE
                        } else {
                            ScreenDrag.decide(
                                total.x, total.y,
                                wide = base.width * scale > boxSize.width + 1, zoomed = scale > 1.01f,
                            )
                        }
                    }
                    val d = ch.positionChange()
                    when (drag) {
                        null -> {}
                        ScreenDrag.MOVE_PICTURE -> {
                            keyboardPan.clearAnchor()
                            offset = clamp(offset + Offset(d.x, 0f), scale)
                            ch.consume()
                        }
                        ScreenDrag.PULL_PICTURE -> {
                            keyboardPan.clearAnchor()
                            offset = clamp(offset + Offset(0f, d.y), scale)
                            ch.consume()
                        }
                        ScreenDrag.SCROLL, ScreenDrag.SCROLL_UP_DOWN -> {
                            val at = relative(from) ?: Offset(0.5f, 0.5f)
                            val k = pointsPerPixel()
                            val side = if (drag == ScreenDrag.SCROLL) d.x * k else 0f
                            input.scroll(at, side, d.y * k)
                            speed.add(ch.uptimeMillis, side, d.y * k)
                            ch.consume()
                        }
                    }
                }
                ev = awaitPointerEvent()
            }
            val two = fingers
            when {
                scrollAt != null -> input.fling(scrollAt!!, speed.at(ended))
                drag == ScreenDrag.SCROLL || drag == ScreenDrag.SCROLL_UP_DOWN ->
                    input.fling(relative(from) ?: Offset(0.5f, 0.5f), speed.at(ended))
                first == "two" && two != null && two.kind == null && ended - began < TWO_TAP_MS && !input.stoppedFling -> relative(two.middle)?.let {
                    haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                    input.click(it, 1)
                }
            }
        }
    }
    // 鼠标, worked like a trackpad (the iPhone's too): one finger moves the cursor, a tap clicks at
    // it, a two-finger tap right-clicks, a long press right-clicks or, moved, drags from the cursor;
    // two fingers scroll at the cursor at any zoom, as on iOS.
    val pointerGestures = Modifier.pointerInput(target.windowId, input, pointerOn) {
        awaitEachGesture {
            val down = awaitFirstDown(requireUnconsumed = false)
            if (down.isConsumed) return@awaitEachGesture // a control over the picture
            val first = firstMove(down, longPressMs, touchSlop)
            when (first) {
                "tap" -> if (!input.stoppedFling) {
                    haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                    cursor?.value?.let { input.click(it, 0) }
                }
                null -> { // held: a right click, or moved, a drag from the cursor
                    haptic.performHapticFeedback(HapticFeedbackType.LongPress)
                    var at = down.position
                    var dragging = false
                    try {
                        val secondFinger = held(down) { ch ->
                            if (dragging) {
                                trackpad(ch.position - at, 0f, dragging = true)
                                at = ch.position
                            } else if ((ch.position - at).getDistance() > dragSlop) {
                                dragging = true
                                cursor?.value?.let { input.mouseDown(it) }
                                at = ch.position // the cursor doesn't jump by what it took to tell
                            }
                        }
                        if (!secondFinger) {
                            if (!dragging) cursor?.value?.let { input.click(it, 1) }
                            return@awaitEachGesture
                        }
                    } finally {
                        if (dragging) cursor?.value?.let { input.mouseUp(it) } // also when the touch is taken away
                    }
                }
            }
            if (first == "tap") return@awaitEachGesture
            var two = first == "two"
            var fingers: TwoTouches? = null
            val began = down.uptimeMillis
            var ended = began
            val scrollSpeed = ScrollSpeed()
            var scrolled = false
            var ev = currentEvent
            while (true) {
                val pressed = ev.changes.filter { it.pressed }
                ended = ev.changes.maxOf { it.uptimeMillis }
                if (pressed.isEmpty()) break
                if (pressed.size >= 2) {
                    two = true
                    val touches = fingers?.takeIf { it.holds(pressed) } ?: TwoTouches(pressed, density.density).also { fingers = it }
                    touches.feed(pressed)
                    val pan = touches.pan
                    if (touches.scrolls(pointer = true)) {
                        // Two fingers scroll where the cursor is, as on a trackpad.
                        val d = touches.along(pan) * pointsPerPixel()
                        cursor?.value?.let { input.scroll(it, d.x, d.y) }
                        scrollSpeed.add(ended, d.x, d.y)
                        scrolled = true
                    } else if (touches.kind != null) {
                        transform(touches)
                        scrolled = false
                    }
                } else if (!two) {
                    val ch = pressed[0]
                    val d = ch.positionChange()
                    val dt = (ch.uptimeMillis - ch.previousUptimeMillis).coerceAtLeast(1L)
                    val speed = d.getDistance() / density.density / dt * 1000f
                    trackpad(d, speed, dragging = false)
                }
                ev.changes.forEach { it.consume() }
                ev = awaitPointerEvent()
            }
            if (scrolled) {
                cursor?.value?.let { c -> input.fling(c, scrollSpeed.at(ended)) }
            } else if (first == "two" && fingers?.kind == null && !input.stoppedFling && ended - began < TWO_TAP_MS) {
                // Two fingers down and up again, hardly moved: a right click.
                haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                cursor?.value?.let { input.click(it, 1) }
            }
        }
    }

    // Locked: the lock goes over the picture, which starts again once it is open.
    val host = (peer?.snapshot ?: model.snapshot)?.host
    val lockShown = connected && host != null && (host.sessionDisconnected || host.os == "windows" || host.canUnlock || videoSize == IntSize.Zero && jpeg == null) &&
        (host.screenLocked || (peer == null && model.unlock.opening))

    val upright = remember { booleanArrayOf(true) }
    val app = LocalContext.current
    val knownHeights = remember {
        KnownHeights(app.getSharedPreferences("anyremote", Context.MODE_PRIVATE), app.packageManager.getPackageInfo(app.packageName, 0).versionName.orEmpty())
    }
    var shape by remember(fill) { mutableStateOf(DesktopShape()) } // 铺满 turned off: less height is a new shape
    fun fitTo(size: IntSize) {
        if (pip?.frozen == true) return
        val old = viewport
        if (isDesktop) {
            val across = turned && upright[0]
            shape = shape.next(size.width, size.height, across, knownHeights.height(if (across) size.height else size.width, fill))
            knownHeights.keep(shape, fill)
            viewport = IntSize(shape.width, shape.height)
            return
        }
        val changed = old.width == 0 || abs(size.height.toFloat() / size.width - old.height.toFloat() / old.width) / (old.height.toFloat() / old.width) > 0.03f // a window's reflow follows a real change only
        if (changed) viewport = size
    }
    LaunchedEffect(lockShown) {
        if (lockShown) return@LaunchedEffect
        delay(500) // the password's keyboard is gone
        if (!typing && boxSize.width > 0 && viewport.width > 0) fitTo(boxSize) // turned meanwhile
    }
    LaunchedEffect(pip?.held) {
        if (pip?.held == false && !typing && !lockShown && boxSize.width > 0 && viewport.width > 0) fitTo(boxSize) // turned meanwhile
    }
    LaunchedEffect(imeUp) {
        if (!imeUp && !typing && !lockShown && boxSize.width > 0 && viewport.width > 0) fitTo(boxSize)
    }
    Box(
        contentAlignment = Alignment.Center,
        modifier = Modifier
            .weight(1f)
            .fillMaxWidth()
            .clipToBounds()
            .quarterTurn(turned && !lockShown && !small, typing, upright) // the lock's password is typed upright
            .onSizeChanged {
                boxSize = it
                // The keyboard, for typing or for the lock's password, is no new size for the computer.
                if (viewport.width == 0 || !typing && !lockShown && !imeUp) fitTo(it)
            }
            .then(if (active) Modifier.border(2.dp, MaterialTheme.colorScheme.primary, RoundedCornerShape(4.dp)) else Modifier),
    ) {
        Box(
            Modifier
                .requiredSize(with(density) { base.width.toDp() }, with(density) { base.height.toDp() })
                .graphicsLayer {
                    if (small) return@graphicsLayer // all of it
                    scaleX = scale
                    scaleY = scale
                    translationX = offset.x
                    translationY = offset.y
                }
                .onGloballyPositioned { at -> pip?.shows(shownSize, at.boundsInWindow().run { android.graphics.Rect(left.roundToInt(), top.roundToInt(), right.roundToInt(), bottom.roundToInt()) }) },
        ) {
            // TextureView renders in HWUI so Compose graphicsLayer, rotation, and PiP enter/exit
            // always scale the whole picture smoothly without SurfaceView SurfaceControl desync.
            AndroidView(
                factory = { ctx ->
                    TextureView(ctx).apply {
                        surfaceTextureListener = object : TextureView.SurfaceTextureListener {
                            private var surface: Surface? = null
                            override fun onSurfaceTextureAvailable(t: SurfaceTexture, w: Int, h: Int) {
                                surface = Surface(t).also { screen.up(it) }
                            }
                            override fun onSurfaceTextureSizeChanged(t: SurfaceTexture, w: Int, h: Int) {}
                            override fun onSurfaceTextureDestroyed(t: SurfaceTexture): Boolean {
                                surface?.let { screen.down(it) }
                                surface?.release()
                                return true
                            }
                            override fun onSurfaceTextureUpdated(t: SurfaceTexture) {}
                        }
                    }
                },
                modifier = Modifier.fillMaxSize(),
            )
            jpeg?.let { Image(it.asImageBitmap(), null, Modifier.fillMaxSize()) }
        }
        // Sibling gesture surface under overlays so two-thumb WASD wheel + right-hand trackpad
        // (or holding Left while steering the stick) have independent pointer streams.
        Box(
            Modifier
                .fillMaxSize()
                .pointerInput(target.windowId) {
                    awaitEachGesture {
                        if (awaitFirstDown(requireUnconsumed = false).isConsumed) return@awaitEachGesture
                        input.touchDown()
                        activate()
                    }
                }
                .then(if (pointerOn) pointerGestures else touchGestures),
        )
        if (small) return@Box
        val hasPicture = videoSize != IntSize.Zero || jpeg != null
        val cursorScreenPoint = if (showCursor) cursor?.let { screenPoint(it.value) } else null
        val aspect = if (shownSize.width > 0 && shownSize.height > 0) shownSize.width.toFloat() / shownSize.height else 1f
        StreamPaneOverlays(
            model = model,
            target = target,
            alongside = alongside,
            peer = peer,
            host = host,
            connected = connected,
            lockShown = lockShown,
            hasPicture = hasPicture,
            switched = switched,
            arranging = arranging,
            goneWindows = goneWindows,
            shownWidthPx = base.width * scale,
            pointerPicture = pointerPicture,
            pointerVisible = pointerVisible,
            cursorScreenPoint = cursorScreenPoint,
            network = network,
            networkPinned = networkPinned,
            onNetworkDetails = onNetworkDetails,
            label = label,
            titlePref = titlePref,
            onClose = onClose,
            onLeave = onLeave,
            onReady = onReady,
            joystickEnabled = joystickEnabled && controlMode == ControlMode.JOYSTICK,
            prefs = prefs,
            joystickAction = joystickAction,
            leftStickKeys = leftStickKeys,
            onLeftStickKeys = onLeftStickKeys,
            joystickSpeed = joystickSpeed,
            aspect = aspect,
            zoom = scale,
            cursor = cursor,
            input = input,
            onGameCamera = { gameCamera = it },
            onCursorMove = { next, dragging -> moveCursor(next, dragging) },
            onJoystickScroll = { dy -> cursor?.value?.let { input.scroll(it, 0f, dy * pointsPerPixel()) } },
        )
    }
}

@Composable
private fun androidx.compose.foundation.layout.BoxScope.StreamPaneOverlays(
    model: AppModel,
    target: StreamTarget,
    alongside: Boolean,
    peer: SplitComputer?,
    host: com.anyremote.app.core.HostInfo?,
    connected: Boolean,
    lockShown: Boolean,
    hasPicture: Boolean,
    switched: Boolean,
    arranging: Set<Long>,
    goneWindows: Set<Long>,
    shownWidthPx: Float,
    pointerPicture: PointerPicture?,
    pointerVisible: Boolean,
    cursorScreenPoint: Offset?,
    network: NetworkStatus?,
    networkPinned: Boolean,
    onNetworkDetails: () -> Unit,
    label: String,
    titlePref: StreamTitlePref,
    onClose: (() -> Unit)?,
    onLeave: () -> Unit,
    onReady: (Boolean) -> Unit,
    joystickEnabled: Boolean,
    prefs: SharedPreferences?,
    joystickAction: JoystickAction,
    leftStickKeys: LeftStickKeys,
    onLeftStickKeys: (LeftStickKeys) -> Unit,
    joystickSpeed: JoystickSpeed,
    aspect: Float,
    zoom: Float,
    cursor: MutableState<Offset>?,
    input: InputSender,
    onGameCamera: (Boolean) -> Unit,
    onCursorMove: (Offset, Boolean) -> Unit,
    onJoystickScroll: (Float) -> Unit,
) {
    val density = LocalDensity.current
    if (cursorScreenPoint != null) {
        Canvas(Modifier.fillMaxSize()) {
            val window = (model.liveWindow(target.windowId)?.bounds
                ?: model.snapshot?.displays?.firstOrNull { it.displayId == target.windowId }?.bounds ?: target.bounds).width.toFloat()
            val u = density.density * PointerPicture.scale(shownWidthPx / density.density, window)
            if (pointerPicture != null) { // as on the computer; an older one leaves the arrow
                drawImage(
                    pointerPicture.image,
                    dstOffset = IntOffset((cursorScreenPoint.x - pointerPicture.hotX * u).roundToInt(), (cursorScreenPoint.y - pointerPicture.hotY * u).roundToInt()),
                    dstSize = IntSize((pointerPicture.width * u).roundToInt(), (pointerPicture.height * u).roundToInt()),
                    filterQuality = FilterQuality.Medium,
                )
                return@Canvas
            }
            val arrow = Path().apply {
                moveTo(0f, 0f); lineTo(0f, 17f * u); lineTo(4.5f * u, 12.5f * u); lineTo(7.5f * u, 19f * u)
                lineTo(10f * u, 18f * u); lineTo(7f * u, 11.5f * u); lineTo(13f * u, 11.5f * u); close()
            }
            translate(cursorScreenPoint.x, cursorScreenPoint.y) {
                drawPath(arrow, Color.White)
                drawPath(arrow, Color.Black, style = Stroke(width = 1.2f * u))
            }
        }
    }
    if (network != null && !lockShown && hasPicture) {
        NetworkStatusOverlay(network, networkPinned, Modifier.align(Alignment.TopStart), onNetworkDetails)
    }
    // The window's or monitor's name, small, over the top of the picture (auto-fades by default so it never blocks remote menu bars).
    var titleBrieflyShown by remember(target.windowId, label) { mutableStateOf(true) }
    LaunchedEffect(target.windowId, label, titlePref) {
        if (titlePref == StreamTitlePref.AUTO) {
            titleBrieflyShown = true
            delay(2000)
            titleBrieflyShown = false
        }
    }
    val showTitle = label.isNotBlank() && !lockShown && when (titlePref) {
        StreamTitlePref.HIDDEN -> false
        StreamTitlePref.PINNED -> true
        StreamTitlePref.AUTO -> titleBrieflyShown
    }
    androidx.compose.animation.AnimatedVisibility(
        visible = showTitle,
        enter = fadeIn(tween(180)),
        exit = fadeOut(tween(260)),
        modifier = Modifier
            .align(Alignment.TopCenter)
            .padding(top = 6.dp, start = 104.dp, end = 104.dp), // clear of the corner
    ) {
        Text(
            label, color = Color.White.copy(alpha = 0.85f), maxLines = 1, overflow = TextOverflow.Ellipsis,
            style = MaterialTheme.typography.labelMedium,
            modifier = Modifier
                .background(Color.Black.copy(alpha = 0.55f), RoundedCornerShape(50))
                .padding(horizontal = 10.dp, vertical = 3.dp),
        )
    }
    if (onClose != null) {
        FilledTonalIconButton(
            onClick = onClose,
            modifier = Modifier.align(Alignment.TopEnd).padding(6.dp).size(30.dp),
        ) { Icon(Icons.Filled.Close, "关闭下半屏", Modifier.size(16.dp)) }
    }
    androidx.compose.animation.AnimatedVisibility(lockShown, enter = fadeIn(tween(LockMotion.FADE)), exit = fadeOut(tween(LockMotion.FADE))) {
        Box(
            contentAlignment = Alignment.Center,
            modifier = Modifier.fillMaxSize().background(Color(0xD90A0E18)).pointerInput(Unit) { detectTapGestures { } }, // not the picture's
        ) {
            if (peer == null) LockPage(model, asks = !alongside) else Text(say("电脑已锁定，请切换到这台电脑解锁", "Computer is locked — switch to it to unlock"), color = Color.White)
        }
    }
    // The waiting message covers the old picture and takes touches meant for it.
    // Switching usually takes a moment only: no spinner flashes over it.
    var late by remember(target.windowId) { mutableStateOf(false) }
    LaunchedEffect(target.windowId) {
        delay(800)
        late = true
    }
    val busy = when {
        lockShown -> null // the lock says it
        !connected -> if (peer != null || model.gaveUp) "连接已断开" else model.connectionProgressText
        target.windowId in goneWindows -> null // said below
        !hasPicture -> if (switched && !late) null else "正在接收画面…"
        target.windowId in arranging -> "正在调整窗口…"
        else -> null
    }
    val ready = busy == null && !lockShown && hasPicture
    LaunchedEffect(ready) { onReady(ready) }
    // Closed on the computer: nothing more comes of it.
    val gone = !lockShown && connected && target.windowId in goneWindows
    if (joystickEnabled && ready && !gone && prefs != null) {
        val stick: @Composable (Boolean) -> Unit = { game ->
            JoystickOverlay(
                prefs = prefs,
                action = joystickAction,
                leftStickKeys = leftStickKeys,
                onLeftStickKeysChange = onLeftStickKeys,
                speed = joystickSpeed,
                aspect = aspect,
                zoom = zoom,
                cursor = { cursor?.value ?: Offset(0.5f, 0.5f) },
                onCursorMove = onCursorMove,
                onLeftClick = { cursor?.value?.let { input.click(it, 0) } },
                onRightClick = { cursor?.value?.let { input.click(it, 1) } },
                onDragBegin = { input.mouseDown(it) },
                onDragEnd = { input.mouseUp(it) },
                onScroll = onJoystickScroll,
                onKeyDown = { k, rep ->
                    if (!game) input.keyHold(k, down = true, isRepeat = rep)
                    else if (!rep) input.gamePress(k, true)
                },
                onKeyUp = { k -> if (game) input.gamePress(k, false) else input.keyHold(k, down = false) },
            )
        }
        if (host?.gameInput == true && joystickAction == JoystickAction.WASD && !lockShown && busy == null) {
            key2(input) {
                GamePad(prefs, pointerVisible, onGameCamera, input::gameLook, input::gamePress, stick)
            }
        } else {
            stick(false)
        }
    }
    // Nothing done here reaches the computer. Closed, it is said again the next time.
    val blockedBy = host?.inputBlockedBy.orEmpty()
    var blockedClosed by remember(host?.hostId, blockedBy) { mutableStateOf(false) }
    if (blockedBy.isNotEmpty() && !blockedClosed && !lockShown && !gone && busy == null && (!alongside || peer != null)) {
        InputBlockedNotice(blockedBy, Modifier.align(Alignment.BottomCenter).zIndex(1f)) { blockedClosed = true }
    }
    androidx.compose.animation.AnimatedVisibility(gone, enter = fadeIn(tween(LockMotion.FADE)), exit = fadeOut(tween(LockMotion.FADE))) {
        Column(
            verticalArrangement = Arrangement.spacedBy(14.dp, Alignment.CenterVertically), horizontalAlignment = Alignment.CenterHorizontally,
            modifier = Modifier.fillMaxSize().background(Color.Black.copy(alpha = 0.7f)).pointerInput(Unit) { detectTapGestures { } },
        ) {
            Text("窗口已关闭", color = Color.White, style = MaterialTheme.typography.titleMedium)
            androidx.compose.material3.Button(onClick = onClose ?: onLeave) { Text("返回") }
        }
    }
    var lastBusy by remember { mutableStateOf("") } // still there while it fades
    LaunchedEffect(busy) { if (busy != null) lastBusy = busy }
    androidx.compose.animation.AnimatedVisibility(busy != null, enter = fadeIn(tween(LockMotion.FADE)), exit = fadeOut(tween(LockMotion.FADE))) {
        Box(Modifier.fillMaxSize(), contentAlignment = Alignment.Center) {
            // Block the remote screen behind the controls without intercepting their taps.
            Box(Modifier.matchParentSize().background(Color.Black.copy(alpha = 0.35f)).pointerInput(Unit) {
                awaitEachGesture { do { val e = awaitPointerEvent(); e.changes.forEach { it.consume() } } while (e.changes.any { it.pressed }) }
            })
            Column(
                Modifier.padding(horizontal = 16.dp),
                horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(10.dp),
                    modifier = Modifier.background(Color.Black.copy(alpha = 0.7f), RoundedCornerShape(50)).padding(horizontal = 18.dp, vertical = 12.dp),
                ) {
                    if (connected || (peer == null && !model.gaveUp)) CircularProgressIndicator(Modifier.size(18.dp), color = Color.White, strokeWidth = 2.dp)
                    Text(busy ?: lastBusy, color = Color.White, textAlign = TextAlign.Center)
                }
                if (peer == null && (model.stuck || model.gaveUp) && !model.connection.connected) {
                    if (model.gaveUp) androidx.compose.material3.Button(onClick = { model.reconnectPicked() }) { Text("重新连接") }
                    com.anyremote.app.ui.StuckFeedback(model, "仍有问题？反馈给我们", Modifier.background(Color.Black.copy(alpha = 0.7f), RoundedCornerShape(50)), Color.White)
                }
            }
        }
    }
}

/// A finger slid on the empty text box, as the arrow keys it stands for. A tap or a long press is
/// still the box's own.
private suspend fun PointerInputScope.detectCaretSlide(onKey: (String) -> Unit) = awaitEachGesture {
    val down = awaitFirstDown(requireUnconsumed = false, pass = PointerEventPass.Initial)
    var slide: CaretSlide? = null
    while (true) {
        val c = awaitPointerEvent(PointerEventPass.Initial).changes.firstOrNull { it.id == down.id } ?: break
        if (!c.pressed) {
            if (slide != null) c.consume()
            break
        }
        if (slide == null && (c.position - down.position).getDistance() > viewConfiguration.touchSlop) {
            slide = CaretSlide(c.position.x / density, c.position.y / density)
        }
        slide?.let {
            it.move(c.position.x / density, c.position.y / density).forEach(onKey)
            c.consume()
        }
    }
}

/// How fast a scroll goes, in the window's points a second, for when the finger lets go.
private class ScrollSpeed {
    private val tracker = VelocityTracker()
    private var gone = Offset.Zero
    private var last = 0L

    fun add(ms: Long, dx: Float, dy: Float) {
        gone += Offset(dx, dy)
        last = ms
        tracker.addPosition(ms, gone)
    }

    fun reset() {
        tracker.resetTracking()
        gone = Offset.Zero
        last = 0L
    }

    /// The speed at ms: none when the finger rested before it let go.
    fun at(ms: Long): Offset {
        if (last == 0L || ms - last > 80) return Offset.Zero
        val v = tracker.calculateVelocity()
        return Offset(v.x, v.y)
    }
}

/// Clicks, scrolls, keys and text for one window, as the core's input events.
/// Two fingers down and up again within this long are a tap.
private const val TWO_TAP_MS = 500L

/// What a touch turned out to be: "tap", "move" or "two" fingers; null when it was held in place.
private suspend fun AwaitPointerEventScope.firstMove(down: PointerInputChange, longPressMs: Long, slop: Float): String? = withTimeoutOrNull(longPressMs) {
    var first: String? = null
    while (first == null) {
        val pressed = awaitPointerEvent().changes.filter { it.pressed }
        first = when {
            pressed.isEmpty() -> "tap"
            pressed.size >= 2 -> "two"
            (pressed[0].position - down.position).getDistance() > slop -> "move"
            else -> null
        }
    }
    first
}

/// True if a second finger takes over. Release the remote button before starting the pinch.
private suspend fun AwaitPointerEventScope.held(down: PointerInputChange, moved: (PointerInputChange) -> Unit): Boolean {
    while (true) {
        val ev = awaitPointerEvent()
        if (ev.changes.count { it.pressed } >= 2) return true
        val ch = ev.changes.firstOrNull { it.id == down.id }
        if (ch != null && ch.pressed) moved(ch)
        ev.changes.forEach { it.consume() }
        if (ch == null || !ch.pressed) return false
    }
}

/// The two fingers now down, measured from where they came down, for TwoFingers.
internal class TwoTouches(pressed: List<PointerInputChange>, private val density: Float) {
    private val ids = pressed.take(2).map { it.id }
    private val apart = (pressed[0].position - pressed[1].position).getDistance()
    private val rule = TwoFingers()
    /// Between the two, where they came down.
    val middle = (pressed[0].position + pressed[1].position) / 2f
    val kind get() = rule.kind
    fun scrolls(wide: Boolean = false, tall: Boolean = false, pointer: Boolean = false) =
        rule.scrolls(wide, tall, pointer)
    var focus = middle
        private set
    var pan = Offset.Zero
        private set
    private var previousSpan = apart
    var zoom = 1f
        private set

    fun holds(pressed: List<PointerInputChange>) = ids.all { id -> pressed.any { it.id == id } }

    fun feed(pressed: List<PointerInputChange>) {
        val (a, b) = ids.map { id -> pressed.first { it.id == id }.position }
        val span = (a - b).getDistance()
        val center = (a + b) / 2f
        val gone = (center - middle) / density
        rule.feed(gone.x, gone.y, (span - apart) / density)
        // Keep the initial spread until the gesture is identified, including a one-event pinch.
        pan = center - focus
        zoom = if (kind == TwoFingers.Kind.PINCH && previousSpan > 0f) span / previousSpan else 1f
        if (kind != null) {
            focus = center
            previousSpan = span
        }
    }

    /// What of a move by pan a scroll follows.
    fun along(pan: Offset) = Offset(if (rule.sideways) pan.x else 0f, if (rule.upDown) pan.y else 0f)
}

private data class KeyboardAnchor(
    val beforeMinY: Float,
    val tap: Float?,
    val useAnchor: Boolean,
    val beforeOffsetX: Float,
    val beforeOffsetY: Float,
)

private class KeyboardPan {
    var anchor by mutableStateOf<KeyboardAnchor?>(null)
    var restingMinY = 0f
    var restingOffsetX = 0f
    var restingOffsetY = 0f

    fun clearAnchor() {
        anchor = null
    }

    fun anchored(a: KeyboardAnchor, boxW: Int, boxH: Int, mW: Int, mH: Int, s: Float, unit: Float, cur: Offset): Offset {
        if (boxW <= 0 || boxH <= 0 || mW <= 0 || mH <= 0) return cur
        val pw = mW * s
        val ph = mH * s
        val bw = boxW.toFloat()
        val bh = boxH.toFloat()
        val y = if (a.useAnchor && ph > bh) {
            val wantMinY = ScreenDrag.keyboardStart(a.beforeMinY, ph, 0f, bh, a.tap, unit)
            wantMinY - (bh / 2f - ph / 2f)
        } else {
            cur.y
        }
        return Offset(ScreenDrag.held(cur.x, pw, bw), ScreenDrag.held(y, ph, bh))
    }

    fun applyIfTyping(typing: Boolean, boxW: Int, boxH: Int, mW: Int, mH: Int, s: Float, unit: Float, cur: Offset): Offset {
        val a = anchor ?: return cur
        return if (typing) anchored(a, boxW, boxH, mW, mH, s, unit, cur) else cur
    }
}

@Composable
private fun rememberKeyboardPan(
    windowId: Long,
    mode: PortraitMode,
    turned: Boolean,
    typing: Boolean,
    imeUp: Boolean,
    wideFill: Boolean,
    focusTick: Int,
    boxW: Int,
    boxH: Int,
    measuredW: Int,
    measuredH: Int,
    densityScale: Float,
    input: InputSender,
    scale: Float,
    offset: Offset,
    onScale: (Float) -> Unit,
    onOffset: (Offset) -> Unit,
): KeyboardPan {
    val pan = remember(windowId) { KeyboardPan() }
    var wasTyping by remember(windowId) { mutableStateOf(typing) }
    var lastFocus by remember(windowId) { mutableIntStateOf(focusTick) }

    LaunchedEffect(mode, turned) {
        pan.clearAnchor()
        input.lastLeftClickY = null
    }

    LaunchedEffect(typing) {
        if (typing && !wasTyping) {
            val tap = input.lastLeftClickY
            val a = KeyboardAnchor(
                beforeMinY = if (scale <= 1.01f) 0f else pan.restingMinY,
                tap = tap,
                useAnchor = tap != null || scale <= 1.01f,
                beforeOffsetX = pan.restingOffsetX,
                beforeOffsetY = pan.restingOffsetY,
            )
            pan.anchor = a
            onOffset(pan.anchored(a, boxW, boxH, measuredW, measuredH, scale, densityScale, offset))
        } else if (!typing && wasTyping) {
            val a = pan.anchor
            pan.clearAnchor()
            input.lastLeftClickY = null
            when {
                mode == PortraitMode.FIT_WIDTH -> if (a != null) onOffset(Offset(a.beforeOffsetX, a.beforeOffsetY))
                wideFill -> onOffset(Offset(ScreenDrag.held(offset.x, measuredW * scale, boxW.toFloat()), 0f))
                else -> {
                    onScale(1f)
                    onOffset(Offset.Zero)
                }
            }
        }
        wasTyping = typing
    }

    LaunchedEffect(boxW, boxH, measuredW, measuredH, scale, imeUp, offset) {
        if (typing) {
            val a = pan.anchor ?: return@LaunchedEffect
            val next = pan.anchored(a, boxW, boxH, measuredW, measuredH, scale, densityScale, offset)
            if (next != offset) onOffset(next)
        } else if (!imeUp && boxW > 0 && measuredW > 0) {
            val clamped = Offset(
                ScreenDrag.held(offset.x, measuredW * scale, boxW.toFloat()),
                ScreenDrag.held(offset.y, measuredH * scale, boxH.toFloat()),
            )
            if (clamped != offset) onOffset(clamped)
            val ph = measuredH * scale
            val bh = boxH.toFloat()
            pan.restingMinY = bh / 2f - ph / 2f + clamped.y
            pan.restingOffsetX = clamped.x
            pan.restingOffsetY = clamped.y
        }
    }

    LaunchedEffect(focusTick) {
        if (focusTick == lastFocus) return@LaunchedEffect
        lastFocus = focusTick
        val tap = input.lastLeftClickY ?: return@LaunchedEffect
        if (!typing) return@LaunchedEffect
        val ph = measuredH * scale
        val bh = boxH.toFloat()
        val curMinY = bh / 2f - ph / 2f + offset.y
        val prev = pan.anchor
        val a = KeyboardAnchor(
            beforeMinY = if (ph <= bh + 1f) 0f else curMinY,
            tap = tap,
            useAnchor = true,
            beforeOffsetX = prev?.beforeOffsetX ?: offset.x,
            beforeOffsetY = prev?.beforeOffsetY ?: offset.y,
        )
        pan.anchor = a
        onOffset(pan.anchored(a, boxW, boxH, measuredW, measuredH, scale, densityScale, offset))
    }

    return pan
}

private class InputSender(private val model: AppModel, private val windowId: Long, private val peer: SplitComputer? = null) {
    var activeModifiers: () -> List<String> = { emptyList() }
    private val hostId = peer?.snapshot?.host?.hostId ?: model.connection.host.hostId
    private val arranging get() = peer?.arranging ?: model.arranging
    private var lastClick = 0L
    private var lastPoint = Offset.Zero
    private var clicks = 0
    var lastLeftClickY: Float? = null

    private fun send(ev: JsonObject) {
        // The computer is putting windows in place: what is under a finger isn't what shows yet.
        // What was pressed before is still let go, and keys go to the window wherever it is.
        val kind = (ev["kind"] as? JsonPrimitive)?.content.orEmpty()
        if (windowId in arranging && kind.startsWith("mouse") && kind != "mouse_up") return
        val withId = JsonObject(ev + ("window_id" to JsonPrimitive(windowId)))
        if (peer != null) {
            if (peer.connected && !peer.snapshot.host.screenLocked) {
                peer.core?.sendHostInput(hostId, withId.toString())
                if (kind != "mouse_move") schedulePictureCheck()
            }
        } else if (model.connection.host.hostId == hostId) {
            model.core?.sendHostInput(hostId, withId.toString())
            if (kind != "mouse_move") schedulePictureCheck()
        }
    }

    // If an input reaches the computer but the resulting delta frame is lost over UDP or dropped
    // by the decoder, a static desktop may send nothing else. Ask for a fresh keyframe after a
    // short grace window when no frame renders following interaction.
    private var pictureCheckPending = false
    private val pictureCheck = Runnable {
        pictureCheckPending = false
        val core = peer?.core ?: model.core
        core?.requestWindowKeyframe(windowId)
    }

    private fun schedulePictureCheck() {
        main.post {
            if (!pictureCheckPending) {
                pictureCheckPending = true
                main.postDelayed(pictureCheck, 1200L)
            }
        }
    }

    fun noteFrameRendered() {
        main.post {
            if (pictureCheckPending) {
                pictureCheckPending = false
                main.removeCallbacks(pictureCheck)
            }
        }
    }

    fun cancelPictureCheck() {
        main.post {
            pictureCheckPending = false
            main.removeCallbacks(pictureCheck)
        }
    }

    private var fling: ScrollFling? = null
    private var flingAt = Offset.Zero
    private var flingLast = 0L
    private val flingFrame = object : Choreographer.FrameCallback {
        override fun doFrame(now: Long) {
            val dt = if (flingLast == 0L) 1f / 60 else ((now - flingLast) / 1e9f).coerceIn(0f, 0.1f)
            flingLast = now
            val d = if (windowId in arranging) null else fling?.step(dt)
            if (d == null) {
                fling = null
                return
            }
            scroll(flingAt, d.first, d.second)
            Choreographer.getInstance().postFrameCallback(this)
        }
    }

    /// The touch now down stopped a scroll that ran on: its tap isn't a click.
    var stoppedFling = false
        private set

    fun touchDown() {
        stoppedFling = stopFling()
    }

    /// The finger let go while scrolling at p, at v points of the window a second: the scroll runs
    /// on and slows down.
    fun fling(p: Offset, v: Offset) {
        stopFling()
        fling = ScrollFling.of(v.x, v.y) ?: return
        flingAt = p
        flingLast = 0L
        Choreographer.getInstance().postFrameCallback(flingFrame)
    }

    /// Stops a scroll that runs on; says whether there was one.
    fun stopFling(): Boolean {
        val was = fling != null
        fling = null
        Choreographer.getInstance().removeFrameCallback(flingFrame)
        return was
    }

    /// A click, counting quick repeats as double and triple clicks. A repeat goes where the first one
    /// went: Windows takes two clicks more than a few pixels apart, as a finger's are, for two single ones.
    fun click(finger: Offset, button: Int) {
        stopFling()
        flush()
        val now = System.currentTimeMillis()
        clicks = if (button == 0 && now - lastClick < 350 && (finger - lastPoint).getDistance() < 0.03f) minOf(clicks + 1, 3) else 1
        val p = if (clicks > 1) lastPoint else finger
        lastClick = now
        lastPoint = p
        if (button == 0) lastLeftClickY = p.y.coerceIn(0f, 1f)
        val mods = activeModifiers()
        for (kind in listOf("mouse_down", "mouse_up")) {
            send(buildJsonObject {
                put("kind", kind); put("rx", p.x); put("ry", p.y); put("button", button); put("click_count", clicks)
                if (kind == "mouse_down" && mods.isNotEmpty()) putJsonArray("modifiers") { mods.forEach { add(JsonPrimitive(it)) } }
            })
        }
    }

    fun doubleClick(p: Offset) {
        flush()
        val mods = activeModifiers()
        for (n in 1..2) for (kind in listOf("mouse_down", "mouse_up")) {
            send(buildJsonObject {
                put("kind", kind); put("rx", p.x); put("ry", p.y); put("button", 0); put("click_count", n)
                if (kind == "mouse_down" && mods.isNotEmpty()) putJsonArray("modifiers") { mods.forEach { add(JsonPrimitive(it)) } }
            })
        }
    }

    fun mouseDown(p: Offset) {
        flush()
        val mods = activeModifiers()
        send(buildJsonObject {
            put("kind", "mouse_down"); put("rx", p.x); put("ry", p.y); put("button", 0); put("click_count", 1)
            if (mods.isNotEmpty()) putJsonArray("modifiers") { mods.forEach { add(JsonPrimitive(it)) } }
        })
    }

    fun mouseUp(p: Offset) {
        lastLeftClickY = p.y.coerceIn(0f, 1f)
        flush() // the last move lands before the button goes up
        send(buildJsonObject { put("kind", "mouse_up"); put("rx", p.x); put("ry", p.y); put("button", 0); put("click_count", 1) })
    }

    // Moves come faster than the computer's picture changes: at most one per screen refresh, the
    // latest, so a quick swipe never leaves a queue of stale steps (as on the iPhone).
    private var pendingMove: JsonObject? = null
    private var lastMove = 0L
    private val main = android.os.Handler(android.os.Looper.getMainLooper())
    private val flusher = Runnable { flush() }

    private fun flush() {
        main.removeCallbacks(flusher)
        pendingMove?.let {
            send(it)
            lastMove = SystemClock.uptimeMillis()
        }
        pendingMove = null
    }

    private fun move(ev: JsonObject) {
        val first = pendingMove == null
        pendingMove = ev
        // The first move after a pause goes at once; the ones close behind it coalesce at 120Hz (8ms).
        val wait = lastMove + 8 - SystemClock.uptimeMillis()
        if (wait <= 0) flush() else if (first) main.postDelayed(flusher, wait)
    }

    fun mouseMove(p: Offset) = move(buildJsonObject { put("kind", "mouse_move"); put("rx", p.x); put("ry", p.y) })

    fun mouseDrag(p: Offset) = move(buildJsonObject { put("kind", "mouse_drag"); put("rx", p.x); put("ry", p.y); put("button", 0) })

    /// Finger moved by (dx, dy) window points: dragging down shows what's above.
    private val rest = ScrollRest()

    fun scroll(p: Offset, dx: Float, dy: Float) {
        val (sx, sy) = rest.take(dx, dy)
        if (sx == 0 && sy == 0) return
        val mods = activeModifiers()
        send(buildJsonObject {
            put("kind", "mouse_scroll"); put("rx", p.x); put("ry", p.y)
            put("delta_x", sx.toDouble()); put("delta_y", sy.toDouble())
            if (mods.isNotEmpty()) putJsonArray("modifiers") { mods.forEach { add(JsonPrimitive(it)) } }
        })
    }

    /// ⌘ is held for the next key, as the terminal's Ctrl is.
    var command by mutableStateOf(false)

    /// A key of 快捷键; ⌘ goes down for the next one, or up again.
    fun press(k: StreamKey) = if (k.isCommand) command = !command else key(k.name, k.modifiers)

    fun key(name: String, given: List<String>) {
        stopFling()
        val modifiers = if (command) StreamKey.held(given) else given
        command = false
        send(buildJsonObject {
            put("kind", "key_shortcut"); put("key", name)
            putJsonArray("modifiers") { modifiers.forEach { add(JsonPrimitive(it)) } }
        })
    }

    fun gameLook(delta: Offset) {
        send(buildJsonObject {
            put("kind", "mouse_move")
            put("game", true)
            put("delta_x", delta.x)
            put("delta_y", delta.y)
        })
    }

    fun gamePress(id: String, down: Boolean) {
        val button = id.removePrefix("m").toIntOrNull()
        if (!id.startsWith("m") || button == null) {
            send(buildJsonObject {
                put("kind", if (down) "key_down" else "key_up")
                put("key", id)
                put("game", true)
            })
            return
        }
        send(buildJsonObject {
            put("kind", if (down) "mouse_down" else "mouse_up")
            put("game", true)
            put("button", button)
        })
    }

    fun keyHold(name: String, down: Boolean, isRepeat: Boolean = false) {
        stopFling()
        send(buildJsonObject {
            put("kind", if (down) "key_down" else "key_up")
            put("key", name)
            if (down) put("repeat", isRepeat)
        })
    }

    fun type(text: String, submit: Boolean) {
        val t = text.trimEnd('\n')
        if (t.isEmpty() && !submit) return
        command = false
        send(buildJsonObject {
            put("kind", "ime_text"); put("text", t); put("submit", if (submit) "enter" else "")
        })
    }
}
