package com.anyremote.app.core

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.os.Handler
import android.os.Looper
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.asCoroutineDispatcher
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import mobilecore.Core
import mobilecore.DesktopSink
import java.util.concurrent.Executors

private val deskJson = Json { ignoreUnknownKeys = true }

/// Opening and closing remote desktops, one after another.
private val deskThread = Executors.newSingleThreadExecutor { Thread(it, "desktop").apply { isDaemon = true } }.asCoroutineDispatcher()

@Serializable
private data class DeskResult(val ok: Boolean = false, val code: String = "", val message: String = "", val width: Int = 0, val height: Int = 0, val hasPassword: Boolean = false)

/// One remote desktop (VNC or RDP), whole screen: connecting, showing, or ended.
class DesktopSession(val host: SshHost, private val core: Core, private val scope: CoroutineScope) {
    enum class Phase { CONNECTING, CONNECTED, CLOSED, FAILED }

    var phase by mutableStateOf(Phase.CONNECTING)
        private set
    var hasPassword by mutableStateOf(false)
        private set
    /// The server wants a password: its message.
    var askPassword by mutableStateOf<String?>(null)
        private set
    var failure by mutableStateOf<String?>(null)
        private set
    /// The newest picture of the screen.
    var frame by mutableStateOf<Bitmap?>(null)
        private set
    var frameVersion by mutableIntStateOf(0)
        private set

    private val main = Handler(Looper.getMainLooper())
    private var generation = 0

    fun connect(password: String = "", remember: Boolean = false) {
        askPassword = null
        failure = null
        phase = Phase.CONNECTING
        val gen = ++generation
        val sink = object : DesktopSink {
            override fun onDesktopFrame(width: Long, height: Long, seq: Long, jpeg: ByteArray) {
                if (gen != generation) return
                val bmp = BitmapFactory.decodeByteArray(jpeg, 0, jpeg.size) ?: return
                main.post {
                    if (gen != generation) return@post
                    frame = bmp
                    frameVersion++
                }
            }

            override fun onDesktopClosed(message: String) {
                main.post {
                    if (gen != generation || phase != Phase.CONNECTED) return@post
                    failure = message.ifEmpty { null }
                    phase = Phase.CLOSED
                }
            }
        }
        scope.launch {
            val out = withContext(deskThread) { core.openDesktop(host.id, password, remember, sink) }
            if (gen != generation) return@launch
            val r = runCatching { deskJson.decodeFromString(DeskResult.serializer(), out) }.getOrDefault(DeskResult(code = "error", message = "连接失败"))
            when {
                r.ok -> {
                    hasPassword = r.hasPassword
                    phase = Phase.CONNECTED
                }
                r.code == "need-password" || r.code == "auth" -> {
                    askPassword = if (r.code == "auth") r.message + "，再输一次" else r.message
                    phase = Phase.FAILED
                }
                else -> {
                    failure = r.message.ifEmpty { "连接失败" }
                    phase = Phase.FAILED
                }
            }
        }
    }

    /// Sends the active session's login password into the focused remote input field.
    fun typePassword(submit: Boolean = true): Boolean =
        phase == Phase.CONNECTED && core.desktopTypePassword(submit)

    /// Sends a protocol.InputEvent (coordinates 0–1 of the screen) as JSON.
    fun input(json: String) {
        if (phase == Phase.CONNECTED) core.desktopInput(json)
    }

    fun cancelPassword() { askPassword = null }

    fun close() {
        generation++
        scope.launch(deskThread) { core.closeDesktop() }
    }
}
