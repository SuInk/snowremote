package com.anyremote.app.ui

import androidx.activity.compose.BackHandler
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.ArrowBack
import androidx.compose.material3.Button
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import com.anyremote.app.core.AppModel
import com.anyremote.app.core.RemoteTerminal
import com.anyremote.app.core.VoiceBar
import com.anyremote.app.core.VoiceController
import com.anyremote.app.core.rememberVoiceController
import com.anyremote.app.term.TerminalKeyBar
import com.anyremote.app.term.TerminalView

/// One of the computer's terminals, full screen. Back leaves it running on the computer.
@Composable
fun RemoteTerminalScreen(model: AppModel, t: RemoteTerminal) {
    BackHandler { model.closeTerminal() }
    // The terminal's input view takes the keyboard; put it away when leaving.
    val hostView = androidx.compose.ui.platform.LocalView.current
    androidx.compose.runtime.DisposableEffect(Unit) {
        onDispose {
            val imm = hostView.context.getSystemService(android.view.inputmethod.InputMethodManager::class.java)
            imm?.hideSoftInputFromWindow(hostView.windowToken, 0)
        }
    }
    LaunchedEffect(t.phase) {
        if (t.phase == RemoteTerminal.Phase.OPEN) t.terminal.showKeyboard()
    }
    val s = t.session
    val live = model.snapshot?.sessions?.firstOrNull { it.sessionId == s.sessionId } ?: s
    val voice = rememberVoiceController()
    // Nothing under it sets a light-on-dark text colour, so say it here.
    androidx.compose.runtime.CompositionLocalProvider(androidx.compose.material3.LocalContentColor provides Color.White) {
    Column(Modifier.fillMaxSize().background(Color.Black).statusBarsPadding().navigationBarsPadding().imePadding()) {
        Row(verticalAlignment = Alignment.CenterVertically, modifier = Modifier.fillMaxWidth().padding(end = 12.dp, top = 2.dp, bottom = 2.dp)) {
            IconButton(onClick = { model.closeTerminal() }) { Icon(Icons.AutoMirrored.Filled.ArrowBack, "返回") }
            Column(Modifier.weight(1f)) {
                Text(s.title.ifEmpty { "终端" }, style = MaterialTheme.typography.titleMedium, fontWeight = FontWeight.SemiBold, maxLines = 1, overflow = TextOverflow.Ellipsis)
                val sub = when (t.phase) {
                    RemoteTerminal.Phase.WAITING, RemoteTerminal.Phase.OPENING -> "正在打开…"
                    RemoteTerminal.Phase.OPEN -> s.cwd.ifEmpty { s.command }
                    RemoteTerminal.Phase.CLOSED -> "已结束"
                    RemoteTerminal.Phase.FAILED -> "没有打开"
                }
                Text(sub, style = MaterialTheme.typography.bodySmall, color = MaterialTheme.colorScheme.onSurfaceVariant, maxLines = 1, overflow = TextOverflow.Ellipsis)
            }
        }
        Box(Modifier.weight(1f).fillMaxWidth()) {
            TerminalView(t.terminal, Modifier.fillMaxSize()) { c, r -> t.sized(c, r) }
            when (t.phase) {
                RemoteTerminal.Phase.WAITING, RemoteTerminal.Phase.OPENING ->
                    CircularProgressIndicator(Modifier.align(Alignment.Center))
                RemoteTerminal.Phase.CLOSED -> Banner(Modifier.align(Alignment.BottomCenter), "这个终端已经结束", null) {
                    Button(onClick = { model.closeTerminal() }) { Text("返回") }
                }
                RemoteTerminal.Phase.FAILED -> Banner(Modifier.align(Alignment.Center), "没有打开这个终端", t.failure) {
                    Button(onClick = { t.open() }) { Text("重试") }
                }
                RemoteTerminal.Phase.OPEN -> Unit
            }
        }
        if (t.phase == RemoteTerminal.Phase.OPEN) {
            if (live.running && live.voice.isNotEmpty()) {
                VoiceBar(
                    voice = voice,
                    target = VoiceController.Target.Agent(live),
                    core = model.core,
                )
            }
            TerminalKeyBar(t.terminal)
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
