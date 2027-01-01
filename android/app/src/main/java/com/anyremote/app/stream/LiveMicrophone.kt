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
import com.anyremote.app.core.HostInfo
import com.anyremote.app.core.say
import kotlinx.coroutines.*
import mobilecore.Core

internal fun HostInfo.canShareMic(connected: Boolean, voiceIdle: Boolean, sharing: Boolean) =
    connected && hostId.isNotBlank() && os == "windows" && microphone && voiceIdle && !sharing

// The service owns capture. A reconnect, process restart or activity restoration
// must never start recording. Only the explicit on-screen action arms it.
class LiveMicrophone : Service() {
    companion object {
        private const val CHANNEL = "phone-microphone"
        private var pending: Pair<Core, String>? = null
        var active by mutableStateOf(false)
            private set
        var destination by mutableStateOf("")
            private set
        var sending by mutableStateOf(false)
            private set
        var error by mutableStateOf<String?>(null)

        fun start(context: Context, core: Core, hostId: String) {
            if (active) return
            active = true
            pending = core to hostId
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
        val request = pending
        pending = null
        if (intent?.action == "stop" || request == null) {
            stopSelf()
            return START_NOT_STICKY
        }
        val manager = getSystemService(NotificationManager::class.java)
        manager.createNotificationChannel(NotificationChannel(CHANNEL, say("麦克风", "Microphone"), NotificationManager.IMPORTANCE_LOW))
        val stop = PendingIntent.getService(this, 0, Intent(this, LiveMicrophone::class.java).setAction("stop"), PendingIntent.FLAG_IMMUTABLE)
        val notification = Notification.Builder(this, CHANNEL)
            .setSmallIcon(android.R.drawable.ic_btn_speak_now)
            .setContentTitle(say("SnowRemote 正在共享麦克风", "SnowRemote is sharing your microphone"))
            .setContentText(say("正在向远端电脑实时传输麦克风音频", "Streaming audio to your computer"))
            .addAction(Notification.Action.Builder(null, say("停止传音", "Stop sharing"), stop).build())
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
                withContext(Dispatchers.IO) { capture(request.first, request.second) }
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
    private suspend fun capture(core: Core, hostId: String) {
        val rate = 48000
        val channel = AudioFormat.CHANNEL_IN_MONO
        val encoding = AudioFormat.ENCODING_PCM_16BIT
        val frame = ByteArray(rate / 50 * 2)
        val mic = core.startHostMicrophone(hostId, rate.toLong())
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
internal fun LiveMicControls(model: AppModel, ask: Boolean, available: Boolean, dismiss: () -> Unit) {
    val context = LocalContext.current
    val id = model.connection.host.hostId
    val connected = model.connection.connected
    val host = model.snapshot?.host?.takeIf { it.hostId == id } ?: model.connection.host
    var requested by remember(id, connected, available) { mutableStateOf<String?>(null) }
    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { allowed ->
        val target = requested
        requested = null
        if (!allowed) model.alert = say("请在系统设置中开启麦克风权限", "Allow microphone access in Settings.")
        else if (target == id && host.canShareMic(connected, available, LiveMicrophone.active)) {
            model.core?.let { LiveMicrophone.start(context, it, id) }
        }
    }
    DisposableEffect(id) { onDispose { LiveMicrophone.stop(context) } }
    LaunchedEffect(model.connection.connected) { if (!model.connection.connected) LiveMicrophone.stop(context) }
    LaunchedEffect(LiveMicrophone.error) {
        LiveMicrophone.error?.let { model.alert = it; LiveMicrophone.error = null }
    }
    if (ask && host.canShareMic(connected, available, LiveMicrophone.active)) AlertDialog(
        onDismissRequest = dismiss,
        title = { Text(say("将麦克风共享给 ${host.hostname}？", "Share microphone with ${host.hostname}?")) },
        text = { Text(say(
            "Windows 已安装 VB-CABLE 时，语音应用请选择 CABLE Output。否则仅支持当前账户下能读取 WAV 管道的应用。锁屏或切换应用后仍会传音，点「停止传音」或退出远程画面即可结束。",
            "Select CABLE Output in your Windows app if VB-CABLE is installed. Otherwise only apps reading the local WAV pipe can listen. Audio continues in the background and while locked. Stop sharing or leave the remote screen to end it.",
        )) },
        confirmButton = { TextButton(onClick = { requested = id; dismiss(); permission.launch(Manifest.permission.RECORD_AUDIO) }) { Text(say("开始传音", "Share audio")) } },
        dismissButton = { TextButton(onClick = dismiss) { Text(say("取消", "Cancel")) } },
    )
    if (LiveMicrophone.active) {
        Row(Modifier.fillMaxWidth().background(Color(0xFFB5282B)).padding(horizontal = 12.dp),
            verticalAlignment = Alignment.CenterVertically) {
            if (LiveMicrophone.sending) Text(say("正在传音", "Sharing audio") + " · ${LiveMicrophone.destination}", modifier = Modifier.weight(1f), color = Color.White)
            else Box(Modifier.weight(1f)) { CircularProgressIndicator(Modifier.size(18.dp), color = Color.White, strokeWidth = 2.dp) }
            TextButton(onClick = { LiveMicrophone.stop(context) }) { Text(say("停止传音", "Stop sharing"), color = Color.White) }
        }
    }
}
