package com.anyremote.app.core

import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.foundation.layout.RowScope
import androidx.compose.material.icons.filled.MoreVert
import androidx.compose.material3.HorizontalDivider
import androidx.compose.material3.TextButton
import androidx.compose.material3.IconButton
import androidx.compose.material3.FilledIconButton
import androidx.compose.material.icons.filled.Check
import androidx.compose.material3.DropdownMenuItem
import androidx.compose.material3.DropdownMenu
import android.Manifest
import android.app.Activity
import android.content.Context
import android.content.Intent
import android.content.SharedPreferences
import android.content.pm.PackageManager
import android.media.MediaRecorder
import android.os.Build
import android.os.Bundle
import android.speech.RecognitionListener
import android.speech.RecognizerIntent
import android.speech.SpeechRecognizer
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.Send
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.Mic
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.Icon
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.layout.layout
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Constraints
import androidx.compose.ui.unit.dp
import androidx.core.content.ContextCompat
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import mobilecore.Core
import java.io.File
import java.util.UUID

/// 听写: records audio (for audio-capable agents like Codex) or recognizes speech on the phone
/// and sends/types it into any AI coding window, terminal agent, or SSH terminal.
class VoiceController(
    private val context: Context,
    private val scope: CoroutineScope,
) {
    sealed interface Target {
        fun acceptsAudio() = this is Agent && session.voice == "audio"

        fun buttonLabel() = if (acceptsAudio()) say("录音", "Record") else say("听写", "Dictate")

        data class Agent(val session: TermSession) : Target
        data object Ssh : Target
        data object Draft : Target // local review only
        data class Window(val windowId: Long, val submit: Boolean, val toggleAppId: String? = null) : Target
    }

    sealed interface Phase {
        data object Idle : Phase
        data class Recording(val startedAtMs: Long) : Phase
        data class Working(val label: String) : Phase
        data class Sent(val summary: String) : Phase
        data class Typed(val text: String) : Phase
        data class Unsure(val text: String) : Phase
        data class Failed(val reason: String, val canRetry: Boolean) : Phase
    }

    var phase by mutableStateOf<Phase>(Phase.Idle)
        private set

    /// What has been said so far, as it is being said.
    var heard by mutableStateOf("")
        private set

    private var level = 0f

    private var recorder: MediaRecorder? = null
    private var audioFile: File? = null
    private var recognizer: SpeechRecognizer? = null
    /// The stretches before the last pause: the recognizer ends at each one and is started again.
    private var settled = ""
    private var savedText: String? = null
    private var pendingSendTarget: Target? = null
    private var pendingCore: Core? = null
    private var sendJob: Job? = null
    private var waitingFinal = false

    /// How loud it is now, 0 to 1: from the recording, or as the recognizer says.
    fun currentLevel(): Float =
        recorder?.let { r -> runCatching { r.maxAmplitude / 12000f }.getOrDefault(0f).coerceIn(0f, 1f) } ?: level

    internal fun canUseVoice(target: Target) = target.acceptsAudio() || canDictate

    val isIdle: Boolean get() = phase is Phase.Idle

    var canDictate by mutableStateOf(false)
        private set

    // A phone may only offer the full-screen recognizer. Permission is requested on tap.
    internal fun refreshDictation() {
        canDictate = SpeechRecognizer.isRecognitionAvailable(context) ||
            Intent(RecognizerIntent.ACTION_RECOGNIZE_SPEECH).resolveActivity(context.packageManager) != null
    }

    fun hasMicPermission(): Boolean =
        ContextCompat.checkSelfPermission(context, Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED

    /// Starts recording (.m4a for audio-capable Codex sessions, SpeechRecognizer otherwise).
    /// Returns false when the system recognizer isn't available inline so the caller can launch the
    /// standard RecognizerIntent activity instead.
    fun start(target: Target): Boolean {
        if (phase is Phase.Recording || phase is Phase.Working) return true
        cleanupMedia()
        savedText = null
        settled = ""
        heard = ""
        level = 0f
        waitingFinal = false

        if (target.acceptsAudio()) {
            return startAudioRecorder()
        }
        if (!SpeechRecognizer.isRecognitionAvailable(context)) {
            return false
        }
        return startSpeechRecognizer()
    }

    private fun startAudioRecorder(): Boolean {
        return try {
            val out = File(context.cacheDir, "voice-${UUID.randomUUID()}.m4a")
            val r = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) MediaRecorder(context) else @Suppress("DEPRECATION") MediaRecorder()
            r.setAudioSource(MediaRecorder.AudioSource.MIC)
            r.setOutputFormat(MediaRecorder.OutputFormat.MPEG_4)
            r.setAudioEncoder(MediaRecorder.AudioEncoder.AAC)
            r.setAudioSamplingRate(24000)
            r.setAudioChannels(1)
            r.setAudioEncodingBitRate(32000)
            r.setMaxDuration(300_000)
            r.setOutputFile(out.absolutePath)
            r.prepare()
            r.start()
            recorder = r
            audioFile = out
            phase = Phase.Recording(System.currentTimeMillis())
            true
        } catch (e: Exception) {
            cleanupMedia()
            phase = Phase.Failed("无法录音：${e.localizedMessage ?: "麦克风不可用"}", canRetry = false)
            true
        }
    }

    private fun startSpeechRecognizer(): Boolean {
        return try {
            val sr = SpeechRecognizer.createSpeechRecognizer(context)
            var began = System.currentTimeMillis()
            val intent = recognizerIntent(context)
            // It stops listening at a pause: on with the next stretch, until the user taps.
            fun goOn() {
                settled = heard
                began = System.currentTimeMillis()
                sr.startListening(intent)
            }
            sr.setRecognitionListener(object : RecognitionListener {
                override fun onReadyForSpeech(params: Bundle?) {}
                override fun onBeginningOfSpeech() {}
                override fun onRmsChanged(rmsdB: Float) { level = ((rmsdB + 2) / 12).coerceIn(0f, 1f) }
                override fun onBufferReceived(buffer: ByteArray?) {}
                override fun onEndOfSpeech() {}
                override fun onEvent(eventType: Int, params: Bundle?) {}

                override fun onPartialResults(partialResults: Bundle?) {
                    val part = partialResults?.getStringArrayList(SpeechRecognizer.RESULTS_RECOGNITION)?.firstOrNull()?.trim().orEmpty()
                    if (part.isNotEmpty()) {
                        heard = joinWords(settled, part)
                    }
                }

                override fun onResults(results: Bundle?) {
                    val best = results?.getStringArrayList(SpeechRecognizer.RESULTS_RECOGNITION)?.firstOrNull()?.trim().orEmpty()
                    if (best.isNotEmpty()) heard = joinWords(settled, best)
                    val finalWords = heard
                    if (pendingSendTarget == null && phase is Phase.Recording) {
                        goOn()
                        return
                    }
                    destroyRecognizer()
                    val target = pendingSendTarget
                    val core = pendingCore
                    waitingFinal = false
                    if (target != null && core != null) {
                        pendingSendTarget = null
                        pendingCore = null
                        if (finalWords.isEmpty()) {
                            phase = Phase.Failed("未检测到语音", canRetry = false)
                        } else {
                            savedText = finalWords
                            dispatchText(finalWords, target, core, force = false)
                        }
                    }
                }

                override fun onError(error: Int) {
                    val silence = error == SpeechRecognizer.ERROR_NO_MATCH || error == SpeechRecognizer.ERROR_SPEECH_TIMEOUT
                    // Nothing said for a while. At once means it isn't listening at all.
                    if (silence && pendingSendTarget == null && phase is Phase.Recording && System.currentTimeMillis() - began > 1000) {
                        goOn()
                        return
                    }
                    destroyRecognizer()
                    val fallback = heard.trim()
                    val target = pendingSendTarget
                    val core = pendingCore
                    waitingFinal = false
                    if (fallback.isNotEmpty() && target != null && core != null) {
                        pendingSendTarget = null
                        pendingCore = null
                        savedText = fallback
                        dispatchText(fallback, target, core, force = true)
                        return
                    }
                    if (fallback.isNotEmpty()) {
                        savedText = fallback
                        return
                    }
                    val msg = when (error) {
                        SpeechRecognizer.ERROR_NO_MATCH, SpeechRecognizer.ERROR_SPEECH_TIMEOUT -> "未检测到语音"
                        SpeechRecognizer.ERROR_INSUFFICIENT_PERMISSIONS -> "未开启麦克风权限，请在系统设置中授权"
                        else -> "语音识别暂不可用（错误码 $error）"
                    }
                    phase = Phase.Failed(msg, canRetry = false)
                }
            })
            recognizer = sr
            phase = Phase.Recording(began)
            sr.startListening(intent)
            true
        } catch (e: Exception) {
            destroyRecognizer()
            false
        }
    }

    fun onActivitySpeechResult(words: String?, target: Target, core: Core?) {
        val clean = words?.trim().orEmpty()
        if (clean.isEmpty()) {
            if (phase is Phase.Working) phase = Phase.Idle
            return
        }
        if (core == null) {
            phase = Phase.Failed("尚未连接电脑", canRetry = false)
            return
        }
        savedText = clean
        dispatchText(clean, target, core, force = true)
    }

    fun stopAndSend(target: Target, core: Core?, force: Boolean = true) {
        if (phase is Phase.Working) return
        if (core == null) {
            phase = Phase.Failed("尚未连接电脑", canRetry = false)
            return
        }
        // Retry / force with already-transcribed text.
        val existingText = savedText
        if (existingText != null && recognizer == null && recorder == null) {
            dispatchText(existingText, target, core, force)
            return
        }
        // Raw audio recording (.m4a for Codex).
        val rec = recorder
        val file = audioFile
        if (rec != null && file != null) {
            try {
                rec.stop()
            } catch (_: Exception) {
            }
            try {
                rec.release()
            } catch (_: Exception) {
            }
            recorder = null
            dispatchAudioFile(file, target, core)
            return
        }
        // Active SpeechRecognizer: ask it for final results.
        val sr = recognizer
        if (sr != null) {
            pendingSendTarget = target
            pendingCore = core
            waitingFinal = true
            phase = Phase.Working("正在识别语音…")
            try {
                sr.stopListening()
            } catch (_: Exception) {
                destroyRecognizer()
                val words = heard.trim()
                if (words.isNotEmpty()) {
                    savedText = words
                    dispatchText(words, target, core, force)
                } else {
                    phase = Phase.Failed("未检测到语音", canRetry = false)
                }
            }
            return
        }
        val words = (savedText ?: heard).trim()
        if (words.isNotEmpty()) {
            savedText = words
            dispatchText(words, target, core, force)
        } else {
            phase = Phase.Failed("未检测到语音", canRetry = false)
        }
    }

    private fun dispatchAudioFile(file: File, target: Target, core: Core) {
        if (target !is Target.Agent) {
            phase = Phase.Failed("当前目标不支持直接发送录音", canRetry = false)
            return
        }
        phase = Phase.Working("正在发送…")
        sendJob = scope.launch {
            try {
                val heard = withContext(Dispatchers.IO) {
                    core.sendVoice(target.session.sessionId, file.absolutePath)
                }
                if (heard) {
                    dropAudioFile()
                    phase = Phase.Sent("已发送语音")
                    autoDismissSent()
                } else {
                    dropAudioFile()
                    phase = Phase.Failed("当前终端仅支持文本输入，请再次点击改用语音听写", canRetry = false)
                }
            } catch (e: Exception) {
                phase = Phase.Failed(e.localizedMessage ?: "发送失败", canRetry = true)
            }
        }
    }

    private fun dispatchText(words: String, target: Target, core: Core, force: Boolean) {
        phase = Phase.Working(if (target is Target.Window && !target.submit) "正在填入…" else "正在发送…")
        sendJob = scope.launch {
            try {
                when (target) {
                    is Target.Window -> {
                        val res = withContext(Dispatchers.IO) {
                            core.sendVoiceToWindow(target.windowId, words, target.submit, force)
                        }
                        if (res == "unsure" && !force) {
                            phase = Phase.Unsure(words)
                        } else {
                            savedText = null
                            phase = Phase.Sent(words)
                            autoDismissSent()
                        }
                    }
                    Target.Draft -> {
                        savedText = null
                        phase = Phase.Typed(words)
                    }
                    is Target.Ssh -> {
                        withContext(Dispatchers.IO) { core.sendSSHVoiceText(words) }
                        savedText = null
                        phase = Phase.Sent(words)
                        autoDismissSent()
                    }
                    is Target.Agent -> {
                        withContext(Dispatchers.IO) { core.sendVoiceText(target.session.sessionId, words) }
                        savedText = null
                        phase = Phase.Sent(words)
                        autoDismissSent()
                    }
                }
            } catch (e: Exception) {
                phase = Phase.Failed(e.localizedMessage ?: "发送失败", canRetry = true)
            }
        }
    }

    fun typedSent() {
        val p = phase
        if (p is Phase.Typed) {
            phase = Phase.Sent(p.text)
            scope.launch { autoDismissSent() }
        }
    }

    private suspend fun autoDismissSent(after: Long = 2800) {
        val shown = phase
        delay(after)
        if (phase == shown) {
            phase = Phase.Idle
        }
    }

    fun cancel() {
        sendJob?.cancel()
        sendJob = null
        pendingSendTarget = null
        pendingCore = null
        waitingFinal = false
        cleanupMedia()
        savedText = null
        settled = ""
        heard = ""
        phase = Phase.Idle
    }

    fun cancelRecording() {
        if (phase is Phase.Recording) cancel()
    }

    private fun cleanupMedia() {
        destroyRecognizer()
        recorder?.let {
            runCatching { it.stop() }
            runCatching { it.release() }
        }
        recorder = null
        dropAudioFile()
    }

    private fun dropAudioFile() {
        audioFile?.let { runCatching { it.delete() } }
        audioFile = null
    }

    private fun destroyRecognizer() {
        recognizer?.let {
            runCatching { it.cancel() }
            runCatching { it.destroy() }
        }
        recognizer = null
    }

    companion object {
        /// A space between words of Latin script, none in Chinese.
        fun joinWords(a: String, b: String): String =
            if (a.isEmpty() || b.isEmpty()) a + b else if (a.last().code in 33..127 && b.first().code in 33..127) "$a $b" else a + b

        /// Chinese when it is among the phone's languages, though the phone itself be in English: that
        /// is what one who uses this app speaks, and it takes English words too.
        fun spoken(languages: List<String>): String =
            languages.firstOrNull { it.startsWith("zh") || it.startsWith("yue") } ?: languages.firstOrNull() ?: "zh-CN"

        private fun phoneLanguages(): List<String> {
            val l = android.content.res.Resources.getSystem().configuration.locales
            return List(l.size()) { l[it].toLanguageTag() }
        }

        /// 听写's languages to pick from, each in its own words, and what the button shows for it; "" goes
        /// by the phone's (spoken).
        val languages = listOf(
            Triple("", "自动", "自动"), Triple("zh-CN", "普通话", "中"), Triple("yue-Hant-HK", "粤语", "粤"), Triple("en-US", "English", "EN"),
            Triple("ja-JP", "日本語", "日"), Triple("ko-KR", "한국어", "한"),
        )

        fun toUse(picked: String, phone: List<String>): String = picked.ifEmpty { spoken(phone) }

        private fun kept(context: Context) = context.getSharedPreferences("voice", Context.MODE_PRIVATE)
        fun language(context: Context): String = kept(context).getString("language", "").orEmpty()
        fun setLanguage(context: Context, id: String) = kept(context).edit().putString("language", id).apply()

        fun recognizerIntent(context: Context): Intent = Intent(RecognizerIntent.ACTION_RECOGNIZE_SPEECH).apply {
            putExtra(RecognizerIntent.EXTRA_LANGUAGE_MODEL, RecognizerIntent.LANGUAGE_MODEL_FREE_FORM)
            putExtra(RecognizerIntent.EXTRA_PARTIAL_RESULTS, true)
            putExtra(RecognizerIntent.EXTRA_LANGUAGE, toUse(language(context), phoneLanguages()))
            putExtra(RecognizerIntent.EXTRA_PROMPT, "听写")
        }

        fun autoSubmit(prefs: SharedPreferences, app: AppEntry): Boolean {
            val key = "voiceAutoSubmit.${app.id}"
            if (prefs.contains(key)) return prefs.getBoolean(key, false)
            return app.effectiveWindowVoice == "submit"
        }

        fun setAutoSubmit(prefs: SharedPreferences, appId: String, on: Boolean) {
            prefs.edit().putBoolean("voiceAutoSubmit.$appId", on).apply()
        }
    }
}

@Composable
fun rememberVoiceController(): VoiceController {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val vc = remember(context) { VoiceController(context, scope) }
    DisposableEffect(vc) {
        onDispose { vc.cancel() }
    }
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { vc.refreshDictation() }
    // The microphone never stays on behind another app.
    LifecycleEventEffect(Lifecycle.Event.ON_STOP) { vc.cancelRecording() }
    return vc
}

@Composable
fun VoiceBar(
    voice: VoiceController,
    target: VoiceController.Target,
    core: Core?,
    prefs: SharedPreferences? = null,
    showIdleButton: Boolean = true,
    onPressEnter: () -> Unit = {},
    onAutoSubmitChanged: () -> Unit = {},
    modifier: Modifier = Modifier,
) {
    val context = LocalContext.current
    val speechIntentLauncher = rememberLauncherForActivityResult(ActivityResultContracts.StartActivityForResult()) { res ->
        val words = if (res.resultCode == Activity.RESULT_OK) {
            res.data?.getStringArrayListExtra(RecognizerIntent.EXTRA_RESULTS)?.firstOrNull()
        } else null
        voice.onActivitySpeechResult(words, target, core)
    }

    fun beginListening() {
        if (!voice.start(target)) {
            runCatching { speechIntentLauncher.launch(VoiceController.recognizerIntent(context)) }
        }
    }

    val permLauncher = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        if (granted) beginListening()
    }

    fun requestAndStart() {
        if (voice.hasMicPermission()) beginListening()
        else permLauncher.launch(Manifest.permission.RECORD_AUDIO)
    }

    val p = voice.phase
    if (p is VoiceController.Phase.Idle && (!showIdleButton || !voice.canUseVoice(target))) return

    val toWindowTypeOnly = target is VoiceController.Target.Window && !target.submit
    val toggleAppId = (target as? VoiceController.Target.Window)?.toggleAppId
    val toggleOn = (target as? VoiceController.Target.Window)?.submit == true

    // Over the picture: a taller bar would have the computer reshape its window or screen.
    val words = when (p) {
        is VoiceController.Phase.Recording -> voice.heard.ifEmpty { "正在聆听…" }
        is VoiceController.Phase.Working -> voice.heard
        else -> ""
    }
    Box(modifier, propagateMinConstraints = true) {
    if (words.isNotEmpty()) VoiceWords(words, faint = voice.heard.isEmpty())
    Row(
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(4.dp),
        modifier = Modifier.fillMaxWidth().background(Color(0xFF111113)).padding(horizontal = 8.dp, vertical = 4.dp),
    ) {
        when (p) {
            is VoiceController.Phase.Idle -> TextButton({ requestAndStart() }, Modifier.fillMaxWidth()) {
                Icon(Icons.Filled.Mic, null, Modifier.size(18.dp))
                Text(target.buttonLabel(), Modifier.padding(start = 8.dp))
            }

            is VoiceController.Phase.Recording -> {
                var elapsed by remember(p.startedAtMs) { mutableLongStateOf(0L) }
                LaunchedEffect(p.startedAtMs) {
                    while (true) {
                        elapsed = ((System.currentTimeMillis() - p.startedAtMs) / 1000L).coerceAtLeast(0L)
                        delay(500)
                    }
                }
                BarIcon("取消", Icons.Filled.Close) { voice.cancel() }
                Row(Modifier.weight(1f), Arrangement.spacedBy(8.dp, Alignment.CenterHorizontally), Alignment.CenterVertically) {
                    VoiceLevel(voice)
                    Text("%d:%02d".format(elapsed / 60, elapsed % 60), color = Color.White)
                }
                VoiceOptions(
                    submit = toggleOn.takeIf { toggleAppId != null && prefs != null },
                    onSubmit = {
                        VoiceController.setAutoSubmit(prefs!!, toggleAppId!!, it)
                        onAutoSubmitChanged()
                    },
                ) {
                    voice.cancel() // what is being said begins again in it
                    requestAndStart()
                }
                FilledIconButton({ voice.stopAndSend(target, core, force = true) }) {
                    if (toWindowTypeOnly) Icon(Icons.Filled.Check, "填入") else Icon(Icons.AutoMirrored.Filled.Send, "发送")
                }
            }

            is VoiceController.Phase.Working -> {
                BarIcon("取消", Icons.Filled.Close) { voice.cancel() }
                Box(Modifier.weight(1f).height(48.dp).padding(end = 48.dp), Alignment.Center) {
                    CircularProgressIndicator(Modifier.size(20.dp).semantics { contentDescription = p.label }, color = Color.White, strokeWidth = 2.dp)
                }
            }

            is VoiceController.Phase.Sent -> TextButton({ requestAndStart() }, Modifier.fillMaxWidth(), colors = ButtonDefaults.textButtonColors(contentColor = Color.White)) {
                Icon(Icons.Filled.Check, null, Modifier.size(18.dp))
                Text(p.summary, Modifier.padding(start = 8.dp), maxLines = 1, overflow = TextOverflow.Ellipsis)
            }

            is VoiceController.Phase.Typed -> {
                BarIcon("收起", Icons.Filled.Close) { voice.cancel() }
                Said(p.text)
                BarIcon("再说一句", Icons.Filled.Mic) { requestAndStart() }
                FilledIconButton({ onPressEnter(); voice.typedSent() }) { Icon(Icons.AutoMirrored.Filled.Send, "发送") }
            }

            is VoiceController.Phase.Unsure -> {
                BarIcon("取消", Icons.Filled.Close) { voice.cancel() }
                Said("未找到输入框：${p.text}")
                TextButton({ voice.stopAndSend(target, core, force = true) }) { Text("仍然填入") }
            }

            is VoiceController.Phase.Failed -> {
                BarIcon("取消", Icons.Filled.Close) { voice.cancel() }
                Said(p.reason)
                if (p.canRetry) BarIcon("重试", Icons.Filled.Refresh) { voice.stopAndSend(target, core) }
                BarIcon("重录", Icons.Filled.Mic) { requestAndStart() }
            }
        }
    }
    }
}

@Composable
private fun RowScope.Said(what: String) = Text(
    what, color = Color.White, style = MaterialTheme.typography.bodySmall, maxLines = 2, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f),
)

@Composable
private fun BarIcon(label: String, icon: androidx.compose.ui.graphics.vector.ImageVector, onClick: () -> Unit) =
    IconButton(onClick) { Icon(icon, label, tint = Color.White) }

/// The language, and for an app that can be sent to at once whether it is (submit; null: not one).
@Composable
private fun VoiceOptions(submit: Boolean?, onSubmit: (Boolean) -> Unit, onLanguage: () -> Unit) {
    val context = LocalContext.current
    var open by remember { mutableStateOf(false) }
    val now = VoiceController.language(context)
    Box {
        BarIcon("语言和选项", Icons.Filled.MoreVert) { open = true }
        DropdownMenu(open, onDismissRequest = { open = false }) {
            @Composable fun one(name: String, on: Boolean, pick: () -> Unit) = DropdownMenuItem(
                text = { Text(name) }, trailingIcon = { if (on) Icon(Icons.Filled.Check, "已选") }, onClick = { open = false; pick() },
            )
            VoiceController.languages.forEach { (id, name, _) ->
                one(name, id == now) {
                    if (id != now) {
                        VoiceController.setLanguage(context, id)
                        onLanguage()
                    }
                }
            }
            if (submit != null) {
                HorizontalDivider()
                one("说完直接发送", submit) { onSubmit(!submit) }
            }
        }
    }
}

/// What is being said, in large letters above the bar; when it is long, its end.
@Composable
private fun VoiceWords(text: String, faint: Boolean) {
    val scroll = rememberScrollState()
    LaunchedEffect(text, scroll.maxValue) { scroll.scrollTo(scroll.maxValue) }
    Text(
        text, color = Color.White.copy(alpha = if (faint) 0.55f else 1f), style = MaterialTheme.typography.titleLarge,
        modifier = Modifier
            .layout { words, bar ->
                val it = words.measure(Constraints(maxWidth = bar.maxWidth, maxHeight = 160.dp.roundToPx()))
                layout(bar.minWidth, bar.minHeight) { it.place(0, -it.height - 6.dp.roundToPx()) }
            }
            .fillMaxWidth()
            .padding(horizontal = 8.dp)
            .background(Color(0xFF1C1C1E), RoundedCornerShape(20.dp))
            .verticalScroll(scroll)
            .padding(horizontal = 16.dp, vertical = 12.dp),
    )
}

/// Bars as high as the voice is loud, the newest at the right.
@Composable
private fun VoiceLevel(voice: VoiceController) {
    var levels by remember { mutableStateOf(List(7) { 0f }) }
    LaunchedEffect(voice) {
        while (true) {
            levels = levels.drop(1) + voice.currentLevel()
            delay(80)
        }
    }
    Row(Modifier.height(22.dp), Arrangement.spacedBy(2.5.dp), Alignment.CenterVertically) {
        levels.forEach { Box(Modifier.size(3.dp, (4 + 18 * it).dp).background(Color(0xFFFF453A), CircleShape)) }
    }
}
