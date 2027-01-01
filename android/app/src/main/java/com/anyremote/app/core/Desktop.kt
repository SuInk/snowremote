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
import kotlinx.coroutines.Dispatchers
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
private data class DeskResult(val ok: Boolean = false, val code: String = "", val message: String = "", val width: Int = 0, val height: Int = 0, val hasPassword: Boolean = false, val sessionId: Long = 0)

/** One attempt owns its pending unlock. A pause or user input cancels it permanently,
 * while manual password entry remains available after resuming. */
internal class DesktopAttempt {
    private var resumed = false
    private var pending = true
    private var closed = false

    fun resume() { resumed = true }
    fun pause() {
        resumed = false
        cancelAutoUnlock()
    }
    fun close() {
        closed = true
        cancelAutoUnlock()
    }
    fun cancelAutoUnlock() { pending = false }

    fun beginPassword(automatic: Boolean): Boolean {
        if (closed || !resumed || (automatic && !pending)) return false
        cancelAutoUnlock()
        return true
    }
}

/// One remote desktop (VNC or RDP), whole screen: connecting, showing, or ended.
class DesktopSession(
    val host: SshHost, private val core: Core, private val scope: CoroutineScope,
    private var initialPassword: String, remember: Boolean,
) {
    var rememberPw = remember
        private set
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
    internal var attempt by mutableStateOf(DesktopAttempt())
        private set
    private var sessionId = 0L
    var sendingPassword by mutableStateOf(false)
        private set

    private var started = false
    internal var requested = 0 to 0

    fun startOnce(initial: Pair<Int, Int>) {
        if (started) return
        started = true
        requested = initial
        connect(initialPassword)
        initialPassword = ""
    }

    suspend fun resize(size: Pair<Int, Int>): String {
        val id = sessionId
        return withContext(Dispatchers.IO) { core.resizeDesktop(id, size.first.toLong(), size.second.toLong()) }
    }

    fun connect(password: String = "", remember: Boolean = rememberPw) {
        rememberPw = remember
        askPassword = null
        failure = null
        frame = null
        hasPassword = false
        sendingPassword = false
        phase = Phase.CONNECTING
        attempt.close()
        val current = DesktopAttempt()
        attempt = current
        val sink = object : DesktopSink {
            override fun onDesktopFrame(width: Long, height: Long, seq: Long, jpeg: ByteArray) {
                if (current !== attempt) return
                val bmp = BitmapFactory.decodeByteArray(jpeg, 0, jpeg.size) ?: return
                main.post {
                    if (current !== attempt || phase == Phase.CLOSED) return@post
                    frame = bmp
                    frameVersion++
                }
            }

            override fun onDesktopClosed(message: String) {
                main.post {
                    // A fast disconnect can reach main before openDesktop returns.
                    if (current !== attempt || phase == Phase.CLOSED) return@post
                    hasPassword = false
                    current.close()
                    failure = message.ifEmpty { null }
                    phase = Phase.CLOSED
                }
            }
        }
        val (w, h) = requested
        scope.launch {
            val out = withContext(deskThread) { core.openDesktopSized(host.id, password, remember, sink, w.toLong(), h.toLong()) }
            if (current !== attempt || phase != Phase.CONNECTING) return@launch
            val r = runCatching { deskJson.decodeFromString(DeskResult.serializer(), out) }.getOrDefault(DeskResult(code = "error", message = "连接失败"))
            when {
                r.ok -> {
                    sessionId = r.sessionId
                    hasPassword = r.hasPassword
                    phase = Phase.CONNECTED
                }
                r.code == "need-password" || r.code == "auth" -> {
                    askPassword = if (r.code == "auth") r.message + "，请重新输入" else r.message
                    phase = Phase.FAILED
                }
                else -> {
                    failure = r.message.ifEmpty { "连接失败" }
                    phase = Phase.FAILED
                }
            }
        }
    }

    /// A manually entered password is never saved or reused for the next connection.
    fun typePassword(submit: Boolean, manual: String?, done: (Boolean) -> Unit) {
        if (phase != Phase.CONNECTED || frame == null || (manual == null && !hasPassword) || sendingPassword) return
        val current = attempt
        val id = sessionId
        sendingPassword = true
        scope.launch {
            val sent = withContext(Dispatchers.IO) {
                if (manual == null) core.desktopTypePassword(id, submit)
                else core.desktopEnterPassword(id, manual, submit)
            }
            if (current !== attempt) return@launch
            sendingPassword = false
            if (phase == Phase.CONNECTED) done(sent)
        }
    }

    /// Sends a protocol.InputEvent (coordinates 0–1 of the screen) as JSON.
    fun input(json: String) {
        if (phase == Phase.CONNECTED && !sendingPassword) core.desktopInput(json)
    }

    fun cancelPassword() { askPassword = null }

    fun close() {
        initialPassword = ""
        phase = Phase.CLOSED
        attempt.close()
        scope.launch(deskThread) { core.closeDesktop() }
    }
}
