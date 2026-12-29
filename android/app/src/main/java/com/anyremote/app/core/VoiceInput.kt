package com.anyremote.app.core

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
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.filled.Send
import androidx.compose.material.icons.filled.CheckCircle
import androidx.compose.material.icons.filled.Close
import androidx.compose.material.icons.filled.Mic
import androidx.compose.material.icons.filled.Refresh
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.CircularProgressIndicator
import androidx.compose.material3.FilledTonalButton
import androidx.compose.material3.FilledTonalIconButton
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButtonDefaults
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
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
import java.util.Locale
import java.util.UUID

enum class VoiceLanguage(val tag: String, val title: String) {
    ZH_HANS("zh-CN", "简体中文"),
    EN_US("en-US", "English");

    val next: VoiceLanguage get() = if (this == ZH_HANS) EN_US else ZH_HANS

    companion object {
        private const val KEY = "voiceLanguage"

        fun defaultForLocale(): VoiceLanguage =
            if (Locale.getDefault().language.equals("en", ignoreCase = true)) EN_US else ZH_HANS

        fun load(prefs: SharedPreferences): VoiceLanguage {
            val raw = prefs.getString(KEY, null) ?: return defaultForLocale()
            return entries.firstOrNull { it.tag == raw } ?: defaultForLocale()
        }

        fun save(prefs: SharedPreferences, lang: VoiceLanguage) {
            prefs.edit().putString(KEY, lang.tag).apply()
        }
    }
}

/// 对 AI 说话: records audio (for audio-capable agents like Codex) or recognizes speech on the phone
/// and sends/types it into any AI coding window, terminal agent, or SSH terminal.
class VoiceController(
    private val context: Context,
    private val scope: CoroutineScope,
) {
    sealed interface Target {
        data class Agent(val session: TermSession) : Target
        data object Ssh : Target
        data class Window(val windowId: Long, val submit: Boolean, val toggleAppId: String? = null) : Target
    }

    sealed interface Phase {
        data object Idle : Phase
        data class Recording(val startedAtMs: Long, val partial: String = "") : Phase
        data class Working(val label: String) : Phase
        data class Sent(val summary: String) : Phase
        data class Typed(val text: String) : Phase
        data class Unsure(val text: String) : Phase
        data class Failed(val reason: String, val canRetry: Boolean) : Phase
    }

    var phase by mutableStateOf<Phase>(Phase.Idle)
        private set

    var audioLevel by mutableFloatStateOf(0f)
        private set

    var language by mutableStateOf(VoiceLanguage.defaultForLocale())
        private set

    fun loadLanguage(prefs: SharedPreferences) {
        language = VoiceLanguage.load(prefs)
    }

    fun switchLanguage(prefs: SharedPreferences?, target: Target) {
        val next = language.next
        language = next
        if (prefs != null) VoiceLanguage.save(prefs, next)
        if (phase is Phase.Recording && recognizer != null) {
            destroyRecognizer()
            savedText = null
            liveTranscript = ""
            audioLevel = 0f
            startSpeechRecognizer()
        }
    }

    private var recorder: MediaRecorder? = null
    private var audioFile: File? = null
    private var recognizer: SpeechRecognizer? = null
    private var liveTranscript: String = ""
    private var savedText: String? = null
    private var pendingSendTarget: Target? = null
    private var pendingCore: Core? = null
    private var sendJob: Job? = null
    private var waitingFinal = false

    val isIdle: Boolean get() = phase is Phase.Idle

    fun hasMicPermission(): Boolean =
        ContextCompat.checkSelfPermission(context, Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED

    /// Starts recording (.m4a for audio-capable Codex sessions, SpeechRecognizer otherwise).
    /// Returns false when the system recognizer isn't available inline so the caller can launch the
    /// standard RecognizerIntent activity instead.
    fun start(target: Target): Boolean {
        if (phase is Phase.Recording || phase is Phase.Working) return true
        cleanupMedia()
        savedText = null
        liveTranscript = ""
        waitingFinal = false

        val wantsRawAudio = target is Target.Agent && target.session.voice == "audio"
        if (wantsRawAudio) {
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
            phase = Phase.Failed("录不了音：${e.localizedMessage ?: "麦克风不可用"}", canRetry = false)
            true
        }
    }

    private fun startSpeechRecognizer(): Boolean {
        return try {
            val sr = SpeechRecognizer.createSpeechRecognizer(context)
            val started = System.currentTimeMillis()
            sr.setRecognitionListener(object : RecognitionListener {
                override fun onReadyForSpeech(params: Bundle?) {}
                override fun onBeginningOfSpeech() {}
                override fun onRmsChanged(rmsdB: Float) {
                    val norm = ((rmsdB + 2f) / 12f).coerceIn(0f, 1f)
                    audioLevel = audioLevel * 0.45f + norm * 0.55f
                }
                override fun onBufferReceived(buffer: ByteArray?) {}
                override fun onEndOfSpeech() {}
                override fun onEvent(eventType: Int, params: Bundle?) {}

                override fun onPartialResults(partialResults: Bundle?) {
                    val part = partialResults?.getStringArrayList(SpeechRecognizer.RESULTS_RECOGNITION)?.firstOrNull()?.trim().orEmpty()
                    if (part.isNotEmpty()) {
                        liveTranscript = part
                        if (phase is Phase.Recording) {
                            phase = Phase.Recording(started, part)
                        }
                    }
                }

                override fun onResults(results: Bundle?) {
                    val best = results?.getStringArrayList(SpeechRecognizer.RESULTS_RECOGNITION)?.firstOrNull()?.trim().orEmpty()
                    val finalWords = best.ifEmpty { liveTranscript }
                    destroyRecognizer()
                    val target = pendingSendTarget
                    val core = pendingCore
                    waitingFinal = false
                    if (target != null && core != null) {
                        pendingSendTarget = null
                        pendingCore = null
                        if (finalWords.isEmpty()) {
                            phase = Phase.Failed("没听到说话", canRetry = false)
                        } else {
                            savedText = finalWords
                            dispatchText(finalWords, target, core, force = true)
                        }
                    } else if (finalWords.isNotEmpty()) {
                        savedText = finalWords
                        // Recognizer ended on silence before user tapped send: keep ready to send on tap.
                        phase = Phase.Recording(started, finalWords)
                    }
                }

                override fun onError(error: Int) {
                    destroyRecognizer()
                    val fallback = liveTranscript.trim()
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
                        SpeechRecognizer.ERROR_NO_MATCH, SpeechRecognizer.ERROR_SPEECH_TIMEOUT -> "没听到说话"
                        SpeechRecognizer.ERROR_INSUFFICIENT_PERMISSIONS -> "没有麦克风权限，请在系统设置里打开"
                        else -> "语音识别暂不可用（错误码 $error）"
                    }
                    phase = Phase.Failed(msg, canRetry = false)
                }
            })
            val intent = recognizerIntent(language.tag)
            recognizer = sr
            audioLevel = 0f
            phase = Phase.Recording(started)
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
            phase = Phase.Failed("还没有连接电脑", canRetry = false)
            return
        }
        savedText = clean
        dispatchText(clean, target, core, force = true)
    }

    fun stopAndSend(target: Target, core: Core?, force: Boolean = true) {
        if (phase is Phase.Working) return
        if (core == null) {
            phase = Phase.Failed("还没有连接电脑", canRetry = false)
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
            phase = Phase.Working("正在转成文字…")
            try {
                sr.stopListening()
            } catch (_: Exception) {
                destroyRecognizer()
                val words = liveTranscript.trim()
                if (words.isNotEmpty()) {
                    savedText = words
                    dispatchText(words, target, core, force)
                } else {
                    phase = Phase.Failed("没听到说话", canRetry = false)
                }
            }
            return
        }
        val words = (savedText ?: liveTranscript).trim()
        if (words.isNotEmpty()) {
            savedText = words
            dispatchText(words, target, core, force)
        } else {
            phase = Phase.Failed("没听到说话", canRetry = false)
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
                    phase = Phase.Failed("这个终端需要文字输入，再点一次直接转文字发送", canRetry = false)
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

    private suspend fun autoDismissSent() {
        val shown = phase
        delay(1600)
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
        liveTranscript = ""
        audioLevel = 0f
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
        audioLevel = 0f
    }

    companion object {
        fun recognizerIntent(languageTag: String = Locale.getDefault().toLanguageTag()): Intent =
            Intent(RecognizerIntent.ACTION_RECOGNIZE_SPEECH).apply {
                putExtra(RecognizerIntent.EXTRA_LANGUAGE_MODEL, RecognizerIntent.LANGUAGE_MODEL_FREE_FORM)
                putExtra(RecognizerIntent.EXTRA_PARTIAL_RESULTS, true)
                putExtra(RecognizerIntent.EXTRA_LANGUAGE, languageTag)
                putExtra(RecognizerIntent.EXTRA_PROMPT, "听写")
            }

        @Suppress("UNUSED_PARAMETER")
        fun recognizerIntent(context: Context): Intent = recognizerIntent()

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
    // The microphone never stays on behind another app.
    LifecycleEventEffect(Lifecycle.Event.ON_STOP) { vc.cancelRecording() }
    return vc
}

@Composable
fun DictationBar(
    voice: VoiceController,
    target: VoiceController.Target,
    core: Core?,
    prefs: SharedPreferences? = null,
    onAutoSubmitChanged: () -> Unit = {},
    onRestart: () -> Unit = {},
    modifier: Modifier = Modifier,
) {
    val p = voice.phase
    if (p is VoiceController.Phase.Idle) return

    val toggleAppId = (target as? VoiceController.Target.Window)?.toggleAppId
    val toggleOn = (target as? VoiceController.Target.Window)?.submit == true
    val accent = MaterialTheme.colorScheme.primary

    Column(
        verticalArrangement = Arrangement.spacedBy(10.dp),
        modifier = modifier
            .fillMaxWidth()
            .background(Color(0xFF111113))
            .padding(horizontal = 12.dp, vertical = 10.dp),
    ) {
            when (p) {
                is VoiceController.Phase.Idle -> Unit

                is VoiceController.Phase.Recording -> {
                    Row(
                        verticalAlignment = Alignment.Top,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Text(
                            text = p.partial.ifEmpty { "正在听…" },
                            color = if (p.partial.isEmpty()) Color.White.copy(alpha = 0.62f) else Color.White,
                            fontSize = 16.sp,
                            fontWeight = FontWeight.Medium,
                            maxLines = 3,
                            overflow = TextOverflow.Ellipsis,
                            modifier = Modifier.weight(1f),
                        )
                        ListeningDots(
                            level = voice.audioLevel,
                            color = accent,
                            modifier = Modifier.padding(top = 4.dp),
                        )
                    }
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        SideIconButton("取消", Icons.Filled.Close) { voice.cancel() }
                        FilledTonalIconButton(
                            onClick = { voice.stopAndSend(target, core, force = true) },
                            shape = CircleShape,
                            colors = IconButtonDefaults.filledTonalIconButtonColors(
                                containerColor = accent.copy(alpha = 0.28f),
                            ),
                            modifier = Modifier.size(44.dp),
                        ) {
                            Box(
                                Modifier
                                    .size(14.dp)
                                    .clip(RoundedCornerShape(3.5.dp))
                                    .background(accent),
                            )
                        }
                        FilledTonalButton(
                            onClick = { voice.switchLanguage(prefs, target) },
                            shape = RoundedCornerShape(50),
                            contentPadding = PaddingValues(horizontal = 16.dp),
                            colors = ButtonDefaults.filledTonalButtonColors(
                                containerColor = Color.White.copy(alpha = 0.16f),
                                contentColor = Color.White,
                            ),
                            modifier = Modifier.height(44.dp),
                        ) {
                            Text(voice.language.title, fontSize = 15.sp, fontWeight = FontWeight.Medium)
                        }
                        if (toggleAppId != null && prefs != null) {
                            AutoSubmitPill(isOn = toggleOn) {
                                VoiceController.setAutoSubmit(prefs, toggleAppId, !toggleOn)
                                onAutoSubmitChanged()
                            }
                        }
                    }
                }

                is VoiceController.Phase.Working -> {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        CircularProgressIndicator(color = Color.White, strokeWidth = 2.dp, modifier = Modifier.size(18.dp))
                        Text(p.label, color = Color.White, fontSize = 15.sp, fontWeight = FontWeight.Medium, modifier = Modifier.weight(1f))
                        SideIconButton("取消", Icons.Filled.Close) { voice.cancel() }
                    }
                }

                is VoiceController.Phase.Sent -> {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Icon(Icons.Filled.CheckCircle, null, tint = Color(0xFF30D158), modifier = Modifier.size(18.dp))
                        Text(p.summary, color = Color.White, fontSize = 15.sp, fontWeight = FontWeight.Medium, maxLines = 2, overflow = TextOverflow.Ellipsis)
                    }
                }

                is VoiceController.Phase.Typed -> {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Icon(Icons.Filled.CheckCircle, null, tint = Color(0xFF30D158), modifier = Modifier.size(18.dp))
                        Text(p.text, color = Color.White, fontSize = 15.sp, fontWeight = FontWeight.Medium, maxLines = 2, overflow = TextOverflow.Ellipsis)
                    }
                }

                is VoiceController.Phase.Unsure -> {
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                        modifier = Modifier.fillMaxWidth(),
                    ) {
                        Text(p.text, color = Color.White, style = MaterialTheme.typography.bodySmall, maxLines = 2, overflow = TextOverflow.Ellipsis, modifier = Modifier.weight(1f))
                        SideIconButton("取消", Icons.Filled.Close) { voice.cancel() }
                    }
                }

                is VoiceController.Phase.Failed -> {
                    Text(
                        p.reason,
                        color = Color.White.copy(alpha = 0.9f),
                        fontSize = 14.sp,
                        fontWeight = FontWeight.Medium,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                    )
                    Row(
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(10.dp),
                    ) {
                        SideIconButton("取消", Icons.Filled.Close) { voice.cancel() }
                        if (p.canRetry) {
                            SideIconButton("重试", Icons.Filled.Refresh) { voice.stopAndSend(target, core, force = true) }
                        }
                        Button(
                            onClick = onRestart,
                            shape = RoundedCornerShape(50),
                            contentPadding = PaddingValues(horizontal = 16.dp),
                            modifier = Modifier.height(44.dp),
                        ) {
                            Icon(Icons.Filled.Mic, null, modifier = Modifier.size(16.dp))
                            Spacer(Modifier.width(6.dp))
                            Text("再说一次", fontWeight = FontWeight.SemiBold)
                        }
                    }
                }
            }
        }
}

@Composable
private fun ListeningDots(level: Float, color: Color, modifier: Modifier = Modifier) {
    val weights = remember { floatArrayOf(0.45f, 0.7f, 0.9f, 1.0f, 0.85f, 0.65f, 0.45f) }
    Row(
        horizontalArrangement = Arrangement.spacedBy(4.dp),
        verticalAlignment = Alignment.CenterVertically,
        modifier = modifier.height(20.dp),
    ) {
        weights.forEach { w ->
            val active = (level * w).coerceIn(0f, 1f)
            Box(
                Modifier
                    .width(4.5.dp)
                    .height((5f + active * 14f).dp)
                    .clip(CircleShape)
                    .background(color.copy(alpha = 0.55f + active * 0.45f)),
            )
        }
    }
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
    val speechIntentLauncher = rememberLauncherForActivityResult(ActivityResultContracts.StartActivityForResult()) { res ->
        val words = if (res.resultCode == Activity.RESULT_OK) {
            res.data?.getStringArrayListExtra(RecognizerIntent.EXTRA_RESULTS)?.firstOrNull()
        } else null
        voice.onActivitySpeechResult(words, target, core)
    }

    fun beginListening() {
        if (!voice.start(target)) {
            runCatching { speechIntentLauncher.launch(VoiceController.recognizerIntent()) }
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
    if (p is VoiceController.Phase.Idle && !showIdleButton) return

    val toWindowTypeOnly = target is VoiceController.Target.Window && !target.submit
    val toggleAppId = (target as? VoiceController.Target.Window)?.toggleAppId
    val toggleOn = (target as? VoiceController.Target.Window)?.submit == true

    Row(
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        modifier = modifier
            .fillMaxWidth()
            .background(Color.Black)
            .padding(horizontal = 12.dp, vertical = 6.dp),
    ) {
        when (p) {
            is VoiceController.Phase.Idle -> {
                Button(
                    onClick = { requestAndStart() },
                    shape = RoundedCornerShape(50),
                    colors = ButtonDefaults.buttonColors(containerColor = Color.White.copy(alpha = 0.16f), contentColor = Color.White),
                    modifier = Modifier.fillMaxWidth().height(46.dp),
                ) {
                    Icon(Icons.Filled.Mic, null, modifier = Modifier.size(18.dp))
                    Spacer(Modifier.width(8.dp))
                    Text("说话", fontWeight = FontWeight.SemiBold)
                }
            }

            is VoiceController.Phase.Recording -> {
                var elapsedSec by remember(p.startedAtMs) { mutableLongStateOf(0L) }
                LaunchedEffect(p.startedAtMs) {
                    while (true) {
                        elapsedSec = ((System.currentTimeMillis() - p.startedAtMs) / 1000L).coerceAtLeast(0L)
                        delay(500)
                    }
                }
                SideIconButton("取消", Icons.Filled.Close) { voice.cancel() }
                Button(
                    onClick = { voice.stopAndSend(target, core) },
                    shape = RoundedCornerShape(50),
                    colors = ButtonDefaults.buttonColors(containerColor = Color(0xFFE53935), contentColor = Color.White),
                    modifier = Modifier.weight(1f).height(46.dp),
                ) {
                    val mm = elapsedSec / 60
                    val ss = elapsedSec % 60
                    val clock = "%d:%02d".format(mm, ss)
                    val label = if (p.partial.isNotEmpty()) {
                        "$clock · ${p.partial}"
                    } else {
                        "$clock  ${if (toWindowTypeOnly) "点一下填入" else "点一下发送"}"
                    }
                    Text(label, maxLines = 1, overflow = TextOverflow.Ellipsis, fontWeight = FontWeight.SemiBold)
                }
                if (toggleAppId != null && prefs != null) {
                    AutoSubmitPill(isOn = toggleOn) {
                        VoiceController.setAutoSubmit(prefs, toggleAppId, !toggleOn)
                        onAutoSubmitChanged()
                    }
                }
            }

            is VoiceController.Phase.Working -> {
                SideIconButton("取消", Icons.Filled.Close) { voice.cancel() }
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.Center,
                    modifier = Modifier
                        .weight(1f)
                        .height(46.dp)
                        .background(Color.White.copy(alpha = 0.12f), RoundedCornerShape(50))
                        .padding(horizontal = 16.dp),
                ) {
                    CircularProgressIndicator(color = Color.White, strokeWidth = 2.dp, modifier = Modifier.size(18.dp))
                    Spacer(Modifier.width(10.dp))
                    Text(p.label, color = Color.White, fontWeight = FontWeight.Medium)
                }
            }

            is VoiceController.Phase.Sent -> {
                Button(
                    onClick = { requestAndStart() },
                    shape = RoundedCornerShape(50),
                    colors = ButtonDefaults.buttonColors(containerColor = Color(0xFF30D158).copy(alpha = 0.42f), contentColor = Color.White),
                    modifier = Modifier.fillMaxWidth().height(46.dp),
                ) {
                    Icon(Icons.Filled.CheckCircle, null, modifier = Modifier.size(18.dp))
                    Spacer(Modifier.width(8.dp))
                    Text(p.summary, maxLines = 1, overflow = TextOverflow.Ellipsis, fontWeight = FontWeight.SemiBold)
                }
            }

            is VoiceController.Phase.Typed -> {
                SideIconButton("完成", Icons.Filled.Close) { voice.cancel() }
                Text(
                    p.text,
                    color = Color.White,
                    style = MaterialTheme.typography.bodySmall,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                if (toggleAppId != null && prefs != null && !toggleOn) {
                    AutoSubmitPill(isOn = false) {
                        VoiceController.setAutoSubmit(prefs, toggleAppId, true)
                        onAutoSubmitChanged()
                    }
                }
                Button(
                    onClick = { onPressEnter(); voice.typedSent() },
                    shape = RoundedCornerShape(50),
                    contentPadding = PaddingValues(horizontal = 16.dp),
                    modifier = Modifier.height(46.dp),
                ) {
                    Icon(Icons.AutoMirrored.Filled.Send, null, modifier = Modifier.size(16.dp))
                    Spacer(Modifier.width(6.dp))
                    Text("发送", fontWeight = FontWeight.SemiBold)
                }
            }

            is VoiceController.Phase.Unsure -> {
                SideIconButton("取消", Icons.Filled.Close) { voice.cancel() }
                Text(
                    "看不出光标在不在输入框里：${p.text}",
                    color = Color.White,
                    style = MaterialTheme.typography.bodySmall,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                FilledTonalButton(
                    onClick = { voice.stopAndSend(target, core, force = true) },
                    shape = RoundedCornerShape(50),
                    modifier = Modifier.height(46.dp),
                ) {
                    Text("仍然填入", fontWeight = FontWeight.SemiBold)
                }
            }

            is VoiceController.Phase.Failed -> {
                SideIconButton("取消", Icons.Filled.Close) { voice.cancel() }
                Text(
                    p.reason,
                    color = Color.White,
                    style = MaterialTheme.typography.bodySmall,
                    maxLines = 2,
                    overflow = TextOverflow.Ellipsis,
                    modifier = Modifier.weight(1f),
                )
                if (p.canRetry) {
                    SideIconButton("重试", Icons.Filled.Refresh) { voice.stopAndSend(target, core) }
                }
                SideIconButton("重说", Icons.Filled.Mic) { requestAndStart() }
            }
        }
    }
}

@Composable
private fun SideIconButton(label: String, icon: androidx.compose.ui.graphics.vector.ImageVector, onClick: () -> Unit) {
    FilledTonalIconButton(
        onClick = onClick,
        shape = CircleShape,
        colors = IconButtonDefaults.filledTonalIconButtonColors(
            containerColor = Color.White.copy(alpha = 0.16f),
            contentColor = Color.White,
        ),
        modifier = Modifier.size(46.dp),
    ) {
        Icon(icon, label)
    }
}

@Composable
private fun AutoSubmitPill(isOn: Boolean, onClick: () -> Unit) {
    FilledTonalButton(
        onClick = onClick,
        shape = RoundedCornerShape(50),
        contentPadding = PaddingValues(horizontal = 12.dp),
        colors = ButtonDefaults.filledTonalButtonColors(
            containerColor = if (isOn) MaterialTheme.colorScheme.primary.copy(alpha = 0.78f) else Color.White.copy(alpha = 0.16f),
            contentColor = Color.White,
        ),
        modifier = Modifier.height(46.dp),
    ) {
        Text(if (isOn) "直发" else "仅填", style = MaterialTheme.typography.labelMedium, fontWeight = FontWeight.SemiBold)
    }
}
