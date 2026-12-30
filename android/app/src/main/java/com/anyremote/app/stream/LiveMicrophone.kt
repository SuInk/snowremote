package com.anyremote.app.stream

import android.Manifest
import android.annotation.SuppressLint
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.media.AudioFormat
import android.media.AudioRecord
import android.media.MediaRecorder
import android.os.IBinder
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.*
import androidx.compose.material3.*
import androidx.compose.runtime.*
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.dp
import com.anyremote.app.core.AppModel
import kotlinx.coroutines.*
import mobilecore.Core

// The service owns capture. A reconnect, process restart or activity restoration
// must never start recording. Only the explicit on-screen action arms it.
class LiveMicrophone : Service() {
    companion object {
        private const val CHANNEL = "phone-microphone"
        private var pending: Core? = null
        var active by mutableStateOf(false)
            private set
        var destination by mutableStateOf("")
            private set
        var sending by mutableStateOf(false)
            private set
        var error by mutableStateOf<String?>(null)

        fun start(context: Context, core: Core) {
            if (active) return
            active = true
            pending = core
            try {
                context.startForegroundService(Intent(context, LiveMicrophone::class.java))
            } catch (e: Exception) {
                pending = null
                active = false
                error = e.localizedMessage
            }
        }

        fun stop(context: Context) {
            pending = null
            if (active) context.stopService(Intent(context, LiveMicrophone::class.java))
        }
    }

    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Main.immediate)
    override fun onBind(intent: Intent?): IBinder? = null

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        val core = pending
        pending = null
        if (intent?.action == "stop" || core == null) {
            stopSelf()
            return START_NOT_STICKY
        }
        val manager = getSystemService(NotificationManager::class.java)
        manager.createNotificationChannel(NotificationChannel(CHANNEL, "说话", NotificationManager.IMPORTANCE_LOW))
        val stop = PendingIntent.getService(this, 0, Intent(this, LiveMicrophone::class.java).setAction("stop"), PendingIntent.FLAG_IMMUTABLE)
        val notification = Notification.Builder(this, CHANNEL)
            .setSmallIcon(android.R.drawable.ic_btn_speak_now)
            .setContentTitle("SnowRemote 正在共享麦克风")
            .setContentText("正在把手机的声音实时传到电脑")
            .addAction(Notification.Action.Builder(null, "停止传音", stop).build())
            .setOngoing(true).build()
        try {
            startForeground(401, notification)
        } catch (e: Exception) {
            error = e.localizedMessage
            stopSelf()
            return START_NOT_STICKY
        }
        scope.launch {
            try {
                withContext(Dispatchers.IO) { capture(core) }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                error = e.localizedMessage ?: "传音已断开"
            } finally {
                stopSelf()
            }
        }
        return START_NOT_STICKY
    }

    @SuppressLint("MissingPermission") // checked before starting the microphone foreground service
    private suspend fun capture(core: Core) {
        val rate = 48000
        val channel = AudioFormat.CHANNEL_IN_MONO
        val encoding = AudioFormat.ENCODING_PCM_16BIT
        val frame = ByteArray(rate / 50 * 2)
        val mic = core.startMicrophone(rate.toLong())
        try {
            currentCoroutineContext().ensureActive()
            val min = AudioRecord.getMinBufferSize(rate, channel, encoding)
            check(min > 0) { "麦克风参数不可用" }
            val input = AudioRecord(MediaRecorder.AudioSource.MIC, rate, channel, encoding, maxOf(min, frame.size * 4))
            try {
                input.startRecording()
                check(input.recordingState == AudioRecord.RECORDSTATE_RECORDING) { "麦克风不可用" }
                withContext(Dispatchers.Main) { destination = mic.destination(); sending = true }
                while (currentCoroutineContext().isActive) {
                    val n = input.read(frame, 0, frame.size)
                    check(n > 0) { "麦克风已断开" }
                    currentCoroutineContext().ensureActive()
                    mic.write(if (n == frame.size) frame else frame.copyOf(n))
                }
            } finally {
                input.release()
            }
        } finally {
            mic.close()
        }
    }

    override fun onDestroy() {
        scope.cancel()
        active = false
        sending = false
        super.onDestroy()
    }
}

@Composable
internal fun LiveMicControls(model: AppModel, ask: Boolean, dismiss: () -> Unit) {
    val context = LocalContext.current
    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { allowed ->
        if (!allowed) model.alert = "请在系统设置中允许麦克风"
        else model.core?.let { LiveMicrophone.start(context, it) }
    }
    DisposableEffect(Unit) { onDispose { LiveMicrophone.stop(context) } }
    LaunchedEffect(model.connection.connected) { if (!model.connection.connected) LiveMicrophone.stop(context) }
    LaunchedEffect(LiveMicrophone.error) {
        LiveMicrophone.error?.let { model.alert = it; LiveMicrophone.error = null }
    }
    if (ask) AlertDialog(
        onDismissRequest = dismiss,
        title = { Text("把手机当电脑的麦克风？") },
        text = { Text((if (model.snapshot?.host?.os == "windows") "Windows 已有 VB-CABLE 时，选择 CABLE Output 的应用可以收听。否则仅支持当前账户下能读取本机 WAV 管道的应用，不会新增系统麦克风。" else "电脑上选择 AnyRemote Mic 的应用都能收听。") + "声音实时传到电脑，锁屏或切换应用时也继续。点「停止传音」或退出远程画面结束。") },
        confirmButton = { TextButton(onClick = { dismiss(); permission.launch(Manifest.permission.RECORD_AUDIO) }) { Text("开始说话") } },
        dismissButton = { TextButton(onClick = dismiss) { Text("取消") } },
    )
    if (LiveMicrophone.active) {
        Row(Modifier.fillMaxWidth().background(Color(0xFFB5282B)).padding(horizontal = 12.dp),
            verticalAlignment = Alignment.CenterVertically) {
            if (LiveMicrophone.sending) Text("正在传音 · ${LiveMicrophone.destination}", modifier = Modifier.weight(1f), color = Color.White)
            else Box(Modifier.weight(1f)) { CircularProgressIndicator(Modifier.size(18.dp), color = Color.White, strokeWidth = 2.dp) }
            TextButton(onClick = { LiveMicrophone.stop(context) }) { Text("停止传音", color = Color.White) }
        }
    }
}
