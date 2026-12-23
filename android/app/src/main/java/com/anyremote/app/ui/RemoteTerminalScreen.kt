package com.anyremote.app.ui

import android.Manifest
import android.app.Activity
import android.speech.RecognizerIntent
import android.view.inputmethod.InputMethodManager
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.heightIn
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.layout.widthIn
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material.icons.filled.Add
import androidx.compose.material.icons.filled.Mic
import androidx.compose.material.icons.outlined.AttachFile
import androidx.compose.material.icons.outlined.Cancel
import androidx.compose.material.icons.outlined.Check
import androidx.compose.material.icons.outlined.ContentPaste
import androidx.compose.material.icons.outlined.DesktopWindows
import androidx.compose.material.icons.outlined.GridView
import androidx.compose.material.icons.outlined.Keyboard
import androidx.compose.material.icons.outlined.KeyboardHide
import androidx.compose.material.icons.outlined.Terminal
import androidx.compose.material.icons.outlined.TextDecrease
import androidx.compose.material.icons.outlined.TextFields
import androidx.compose.material.icons.outlined.TextIncrease
import androidx.compose.material.icons.outlined.TouchApp
import androidx.compose.material3.AlertDialog
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.DropdownMenu
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.LocalContentColor
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.layout.onGloballyPositioned
import androidx.compose.ui.layout.positionInParent
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalView
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import com.anyremote.app.core.AppModel
import com.anyremote.app.core.RemoteTerminal
import com.anyremote.app.core.TermSession
import com.anyremote.app.core.TerminalTab
import com.anyremote.app.core.VoiceBar
import com.anyremote.app.core.files
import com.anyremote.app.core.VoiceController
import com.anyremote.app.core.rememberVoiceController
import com.anyremote.app.stream.BarButton
import com.anyremote.app.stream.Panel
import com.anyremote.app.stream.PanelHeading
import com.anyremote.app.stream.PanelRow
import com.anyremote.app.stream.PanelTile
import com.anyremote.app.stream.UploadCapsule
import com.anyremote.app.stream.tapped
import com.anyremote.app.term.TerminalFont
import com.anyremote.app.term.TerminalKeyBar
import com.anyremote.app.term.TerminalView

private enum class Open { TERMINALS, ACTIONS }

/// One of the computer's terminals, laid out as a remote window is: the terminals as tabs on top, the
/// keys a phone lacks in a row, and 返回, 切换, 说话 (with an agent in it), 操作 and 键盘 at the bottom.
/// While typing, only the row of keys is left above the keyboard. Back leaves it running on the
/// computer.
@Composable
fun RemoteTerminalScreen(model: AppModel, t: RemoteTerminal) {
    val context = LocalContext.current
    var panel by remember { mutableStateOf<Open?>(null) }
    var ending by remember { mutableStateOf(false) }
    val typing = WindowInsets.ime.getBottom(LocalDensity.current) > 0
    BackHandler { if (panel != null) panel = null else model.closeTerminal() }
    // The terminal's input view takes the keyboard; put it away when leaving.
    val hostView = LocalView.current
    DisposableEffect(Unit) {
        onDispose {
            context.getSystemService(InputMethodManager::class.java)?.hideSoftInputFromWindow(hostView.windowToken, 0)
        }
    }
    // Up when the screen opens; from tab to tab it stays as it was.
    var greeted by remember { mutableStateOf(false) }
    LaunchedEffect(t.phase) {
        if (t.phase == RemoteTerminal.Phase.OPEN && !greeted) {
            greeted = true
            t.terminal.showKeyboard()
        }
    }
    LaunchedEffect(typing) { if (typing) panel = null }
    LaunchedEffect(t) { panel = null } // a new one opens by itself

    val s = t.session
    val live = model.snapshot?.sessions?.firstOrNull { it.sessionId == s.sessionId } ?: s
    val tabs = TerminalTab.all(model.snapshot?.sessions.orEmpty(), live)
    val name = tabs.first { it.id == s.sessionId }.name
    val ended = !live.running || t.phase == RemoteTerminal.Phase.CLOSED

    fun go(to: TermSession) {
        panel = null
        if (to.sessionId != s.sessionId) model.openTerminal(to)
    }

    // 说话, to the agent in it.
    val voice = rememberVoiceController()
    val voiceTarget = VoiceController.Target.Agent(live)
    val canSpeak = t.phase == RemoteTerminal.Phase.OPEN && live.running && live.voice.isNotEmpty()
    DisposableEffect(s.sessionId) { onDispose { voice.cancel() } } // what was said was for that terminal
    val recognizer = rememberLauncherForActivityResult(ActivityResultContracts.StartActivityForResult()) { res ->
        val words = if (res.resultCode == Activity.RESULT_OK) {
            res.data?.getStringArrayListExtra(RecognizerIntent.EXTRA_RESULTS)?.firstOrNull()
        } else null
        voice.onActivitySpeechResult(words, voiceTarget, model.core)
    }
    fun listen() {
        if (!voice.start(voiceTarget)) runCatching { recognizer.launch(VoiceController.recognizerIntent()) }
    }
    val micPermission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { if (it) listen() }
    fun speak() {
        panel = null
        if (voice.hasMicPermission()) listen() else micPermission.launch(Manifest.permission.RECORD_AUDIO)
    }

    // A file onto the computer, its path typed here (for an agent to read).
    val pickFiles = rememberLauncherForActivityResult(ActivityResultContracts.GetMultipleContents()) { uris ->
        if (uris.isNotEmpty()) model.files.send(uris, null) { paths ->
            val text = paths.joinToString(" ") { "'" + it.replace("'", "'\\''") + "'" }
            // Gone to another terminal meanwhile: not into that one.
            if (text.isNotEmpty() && model.terminal === t) t.terminal.key("$text ")
        }
    }

    // Nothing under it sets a light-on-dark text colour, so say it here.
    CompositionLocalProvider(LocalContentColor provides Color.White) {
        Box(Modifier.fillMaxSize().background(Color.Black)) {
            Column(Modifier.fillMaxSize().statusBarsPadding().navigationBarsPadding().imePadding()) {
                TabBar(model, tabs, s.sessionId, ::go)
                Box(Modifier.weight(1f).fillMaxWidth()) {
                    TerminalView(t.terminal, Modifier.fillMaxSize()) { c, r -> t.sized(c, r) }
                    when {
                        t.phase == RemoteTerminal.Phase.WAITING || t.phase == RemoteTerminal.Phase.OPENING ->
                            CircularProgressIndicator(Modifier.align(Alignment.Center))
                        t.phase == RemoteTerminal.Phase.FAILED -> Banner(Modifier.align(Alignment.Center), "没有打开这个终端", t.failure) {
                            Button(onClick = { t.open() }) { Text("重试") }
                        }
                        ended -> Banner(Modifier.align(Alignment.BottomCenter), "这个终端已经结束", null) {
                            Button(onClick = { model.closeTerminal() }) { Text("返回") }
                        }
                    }
                    if (panel != null) {
                        // A tap beside the panel closes it.
                        Box(Modifier.fillMaxSize().background(Color.Black.copy(alpha = 0.35f)).pointerInput(Unit) { detectTapGestures { panel = null } })
                    }
                    val place = Modifier.align(Alignment.BottomCenter).padding(bottom = 8.dp)
                    when (panel) {
                        Open.TERMINALS -> TerminalsPanel(model, tabs, s.sessionId, place, ::go) { panel = null }
                        Open.ACTIONS -> Panel(place) {
                            PanelHeading("动作")
                            PanelRow {
                                PanelTile(Icons.Outlined.AttachFile, "传文件") { panel = null; pickFiles.launch("*/*") }
                                PanelTile(Icons.Outlined.ContentPaste, "粘贴") { panel = null; t.terminal.paste(context) }
                                PanelTile(Icons.Outlined.Cancel, "结束终端") {
                                    panel = null
                                    if (ended) model.killTerminal(s) else ending = true
                                }
                            }
                            Row {
                                PanelHeading("字号")
                                Spacer(Modifier.weight(1f))
                                t.terminal.version // the size changed
                                PanelHeading("一行 ${t.terminal.emulator.cols} 个字符")
                            }
                            PanelRow {
                                TerminalFont.entries.forEach { f ->
                                    val icon = when (f) {
                                        TerminalFont.SMALL -> Icons.Outlined.TextDecrease
                                        TerminalFont.MEDIUM -> Icons.Outlined.TextFields
                                        TerminalFont.LARGE -> Icons.Outlined.TextIncrease
                                    }
                                    PanelTile(icon, f.title, on = TerminalFont.size(context) == f.sp, description = "字号${f.title}") { TerminalFont.set(context, f) }
                                }
                            }
                        }
                        null -> Unit
                    }
                }
                if (!voice.isIdle) {
                    VoiceBar(voice = voice, target = voiceTarget, core = model.core, showIdleButton = false)
                } else {
                    TerminalKeyBar(t.terminal) {
                        if (typing) {
                            if (canSpeak) IconButton(onClick = ::speak) { Icon(Icons.Filled.Mic, "说话") }
                            IconButton(onClick = { t.terminal.hideKeyboard() }) { Icon(Icons.Outlined.KeyboardHide, "收起键盘") }
                        }
                    }
                    if (!typing) Row(Modifier.fillMaxWidth().background(Color(0xFF111113)).padding(horizontal = 8.dp, vertical = 6.dp).height(58.dp)) {
                        BarButton(Icons.AutoMirrored.Filled.ArrowBack, "返回") { model.closeTerminal() }
                        BarButton(Icons.Outlined.GridView, "切换", on = panel == Open.TERMINALS) {
                            panel = if (panel == Open.TERMINALS) null else Open.TERMINALS
                        }
                        if (canSpeak) BarButton(Icons.Filled.Mic, "说话") { speak() }
                        BarButton(Icons.Outlined.TouchApp, "操作", on = panel == Open.ACTIONS) {
                            panel = if (panel == Open.ACTIONS) null else Open.ACTIONS
                        }
                        BarButton(Icons.Outlined.Keyboard, "键盘") { panel = null; t.terminal.showKeyboard() }
                    }
                }
            }
            model.files.upload?.let {
                UploadCapsule(it, Modifier.align(Alignment.TopCenter).statusBarsPadding().padding(top = 56.dp, start = 16.dp, end = 16.dp))
            }
        }
    }

    if (ending) AlertDialog(
        onDismissRequest = { ending = false },
        title = { Text("结束「$name」？") },
        text = { Text("里面正在运行的程序会一起停掉。") },
        confirmButton = { TextButton(onClick = { ending = false; model.killTerminal(s) }) { Text("结束") } },
        dismissButton = { TextButton(onClick = { ending = false }) { Text("取消") } },
    )
}

/// The terminals, one tap each, and a new one.
@Composable
private fun TabBar(model: AppModel, tabs: List<TerminalTab>, open: String, go: (TermSession) -> Unit) {
    var creating by remember { mutableStateOf(false) }
    Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().height(48.dp)) {
        val scroll = rememberScrollState()
        var openX by remember { mutableIntStateOf(0) }
        val edge = with(LocalDensity.current) { 60.dp.roundToPx() }
        LaunchedEffect(open, openX, tabs.size) { scroll.animateScrollTo((openX - edge).coerceAtLeast(0)) }
        Row(
            horizontalArrangement = Arrangement.spacedBy(6.dp),
            verticalAlignment = Alignment.CenterVertically,
            modifier = Modifier.weight(1f).horizontalScroll(scroll).padding(start = 10.dp),
        ) {
            for (tab in tabs) {
                val on = tab.id == open
                val status = model.status(tab.session)
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp, Alignment.CenterHorizontally),
                    modifier = Modifier
                        .then(if (on) Modifier.onGloballyPositioned { openX = it.positionInParent().x.toInt() } else Modifier)
                        .height(38.dp).widthIn(min = 64.dp, max = 180.dp).clip(RoundedCornerShape(50))
                        .background(Color.White.copy(alpha = if (on) 0.24f else 0.08f))
                        .tapped(listOfNotNull(tab.name, status?.text).joinToString("，"), on) { go(tab.session) }
                        .padding(horizontal = 14.dp),
                ) {
                    if (status != null) Box(Modifier.size(7.dp).background(status.color, CircleShape))
                    Text(
                        tab.name, fontSize = 15.sp, maxLines = 1, overflow = TextOverflow.Ellipsis,
                        color = Color.White.copy(alpha = if (on) 1f else 0.7f),
                        fontWeight = if (on) FontWeight.SemiBold else FontWeight.Medium,
                    )
                }
            }
        }
        Box {
            IconButton(onClick = { creating = true }) { Icon(Icons.Filled.Add, "新建终端") }
            DropdownMenu(expanded = creating, onDismissRequest = { creating = false }) { NewTerminalItems(model) { creating = false } }
        }
    }
}

/// 切换: every terminal in a line of its own with what its AI is doing, a new one, and the desktop.
@Composable
private fun TerminalsPanel(model: AppModel, tabs: List<TerminalTab>, open: String, modifier: Modifier, go: (TermSession) -> Unit, close: () -> Unit) {
    var creating by remember { mutableStateOf(false) }
    Panel(modifier) {
        // Five in view; more are scrolled to.
        Column(Modifier.heightIn(max = 280.dp).verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(6.dp)) {
            for (tab in tabs) {
                val on = tab.id == open
                val status = model.status(tab.session)
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp),
                    modifier = Modifier.fillMaxWidth().height(50.dp).clip(RoundedCornerShape(14.dp))
                        .background(Color.White.copy(alpha = if (on) 0.24f else 0.1f))
                        .tapped(listOfNotNull(tab.name, status?.text).joinToString("，"), on) { go(tab.session) }
                        .padding(horizontal = 14.dp),
                ) {
                    Icon(Icons.Outlined.Terminal, null, Modifier.size(20.dp))
                    Text(tab.name, Modifier.weight(1f), fontWeight = FontWeight.Medium, maxLines = 1, overflow = TextOverflow.Ellipsis)
                    if (status != null) StatusBadge(status)
                    if (on) Icon(Icons.Outlined.Check, null, Modifier.size(20.dp))
                }
            }
        }
        PanelRow {
            Box(Modifier.weight(1f)) {
                Row { PanelTile(Icons.Filled.Add, "新建终端") { creating = true } }
                DropdownMenu(expanded = creating, onDismissRequest = { creating = false }) { NewTerminalItems(model) { creating = false; close() } }
            }
            val displays = model.snapshot?.displays.orEmpty()
            (displays.firstOrNull { it.main } ?: displays.firstOrNull())?.let { d ->
                PanelTile(Icons.Outlined.DesktopWindows, "整个桌面") { model.closeTerminal(); model.open(d) }
            }
        }
    }
}

@Composable
private fun Banner(modifier: Modifier, title: String, detail: String?, action: @Composable () -> Unit) {
    Surface(shape = MaterialTheme.shapes.large, tonalElevation = 6.dp, modifier = modifier.padding(16.dp)) {
        Column(Modifier.padding(16.dp), horizontalAlignment = Alignment.CenterHorizontally) {
            Text(title, style = MaterialTheme.typography.titleSmall)
            if (!detail.isNullOrEmpty()) Text(detail, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant)
            Spacer(Modifier.height(10.dp))
            action()
        }
    }
}
