package com.anyremote.app.stream

import androidx.compose.ui.platform.LocalContext
import android.Manifest
import android.app.Activity
import android.speech.RecognizerIntent
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.gestures.detectTapGestures
import androidx.compose.foundation.layout.*
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.GraphicEq
import androidx.compose.material.icons.filled.Mic
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.input.pointer.pointerInput
import androidx.compose.ui.platform.LocalFocusManager
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.anyremote.app.core.AppModel
import com.anyremote.app.core.VoiceController
import com.anyremote.app.core.rememberVoiceController
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/// Dictation stays in the local editor until the user taps Send.
@Composable
internal fun SkydiveBar(model: AppModel, askMic: () -> Unit, close: () -> Unit) {
    val scope = rememberCoroutineScope()
    val focus = LocalFocusManager.current
    val voice = rememberVoiceController()
    val target = VoiceController.Target.Draft
    var draft by remember { mutableStateOf("") }
    var notice by remember { mutableStateOf("") }
    var busy by remember { mutableStateOf("") }
    val stopColor = Color(0xFFCE3232)

    fun run(action: String) {
        val core = model.core ?: run { notice = "还没有连接电脑"; return }
        val text = if (action == "send") draft else ""
        busy = action
        notice = when (action) {
            "open" -> "正在唤起…"
            "stop" -> "正在停止…"
            else -> "正在发送…"
        }
        scope.launch {
            try {
                withContext(Dispatchers.IO) { core.skydive(action, text) }
                if (action == "send" && draft == text) draft = ""
                if (busy != action) return@launch
                notice = when (action) {
                    "open" -> "按住麦克风听写"
                    "stop" -> "已请求停止，请确认桌面"
                    else -> "已发送"
                }
            } catch (e: Exception) {
                if (busy != action) return@launch
                notice = e.localizedMessage ?: "请查看 Mac 上的 Skydive"
            }
            busy = ""
        }
    }

    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) {
        notice = if (it) "请再按住麦克风听写" else "请在设置中允许麦克风权限"
    }
    val fallback = rememberLauncherForActivityResult(ActivityResultContracts.StartActivityForResult()) {
        if (it.resultCode == Activity.RESULT_OK) {
            val words = it.data?.getStringArrayListExtra(RecognizerIntent.EXTRA_RESULTS)?.firstOrNull()
            voice.onActivitySpeechResult(words, target, model.core)
        }
    }
    val context = LocalContext.current
    fun start(): Boolean {
        if (!voice.hasMicPermission()) {
            PictureInPicture.goingTo()
            permission.launch(Manifest.permission.RECORD_AUDIO)
            return false
        }
        if (!voice.start(target)) {
            runCatching { fallback.launch(VoiceController.recognizerIntent(context)) }
                .onFailure { notice = "语音识别暂不可用" }
            return false
        }
        return true
    }

    LaunchedEffect(Unit) { run("open") }
    BackHandler { close() }
    DisposableEffect(Unit) { onDispose { model.sound.listening = LiveMicrophone.active } }
    LaunchedEffect(voice.heard) {
        if (voice.phase is VoiceController.Phase.Recording && voice.heard.isNotEmpty()) notice = voice.heard
    }
    LaunchedEffect(voice.phase) {
        model.sound.listening = !voice.isIdle || LiveMicrophone.active
        when (val phase = voice.phase) {
            is VoiceController.Phase.Recording -> notice = "松开转文字"
            is VoiceController.Phase.Working -> notice = "正在转成文字…"
            is VoiceController.Phase.Typed -> {
                draft += (if (draft.isEmpty()) "" else " ") + phase.text
                notice = "核对后发送"
                voice.cancel()
            }
            is VoiceController.Phase.Failed -> {
                notice = phase.reason
                voice.cancel()
            }
            else -> Unit
        }
    }

    Row(Modifier.fillMaxWidth().padding(horizontal = 8.dp), verticalAlignment = Alignment.CenterVertically) {
        IconButton(onClick = close) { Icon(Icons.Filled.Close, "收起 Skydive 控制栏，任务继续", tint = Color.White) }
        TextButton(enabled = busy.isEmpty(), onClick = { run("open") }) { Text("Skydive", color = Color.White) }
        Text(notice, Modifier.weight(1f), color = Color.White, style = MaterialTheme.typography.bodySmall, maxLines = 3)
        Button(
            onClick = { focus.clearFocus(); voice.cancel(); run("stop") },
            enabled = busy != "stop",
            colors = ButtonDefaults.buttonColors(containerColor = stopColor, contentColor = Color.White),
        ) { Text("停止") }
    }
    Row(
        Modifier.fillMaxWidth().padding(start = 12.dp, end = 12.dp, bottom = 8.dp),
        horizontalArrangement = Arrangement.spacedBy(8.dp), verticalAlignment = Alignment.CenterVertically,
    ) {
        OutlinedTextField(
            value = draft, onValueChange = { draft = it }, enabled = busy != "send",
            placeholder = { Text("给 Skydive 的指令", maxLines = 1) }, maxLines = 3,
            modifier = Modifier.weight(1f),
            colors = OutlinedTextFieldDefaults.colors(
                focusedTextColor = Color.White, unfocusedTextColor = Color.White,
                focusedPlaceholderColor = Color.LightGray, unfocusedPlaceholderColor = Color.LightGray,
            ),
        )
        if (model.snapshot?.host?.microphone == true && !LiveMicrophone.active && voice.isIdle) {
            IconButton(onClick = askMic) { Icon(Icons.Filled.GraphicEq, "说话，手机当电脑的麦克风", tint = Color.White) }
        }
        if (!LiveMicrophone.active) Icon(
            Icons.Filled.Mic, "按住听写，松开转文字", tint = Color.White,
            modifier = Modifier.size(48.dp)
                .background(if (voice.isIdle) Color.DarkGray else stopColor, CircleShape)
                .pointerInput(voice) {
                    detectTapGestures(onPress = {
                        if (voice.isIdle && start()) {
                            if (!tryAwaitRelease()) voice.cancel()
                            else if (voice.phase is VoiceController.Phase.Recording) voice.stopAndSend(target, model.core)
                        }
                    })
                }
                .semantics {
                    onClick {
                        if (voice.isIdle) start() else voice.stopAndSend(target, model.core)
                        true
                    }
                }.padding(12.dp),
        )
        Button(
            onClick = { focus.clearFocus(); run("send") },
            enabled = busy.isEmpty() && voice.isIdle && draft.isNotBlank(),
        ) { Text("发送") }
    }
}
