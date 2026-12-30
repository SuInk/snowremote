package com.anyremote.app.core

import android.app.Application
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.os.Handler
import android.os.Looper
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import mobilecore.Mobilecore
import java.security.MessageDigest

/// The clipboard shared with the connected computer, plain text only.
///
/// Computer → phone: as the phone connects or comes back to the front (and, while a window streams,
/// whenever the computer copies), what the computer copied goes on the phone's clipboard — only text
/// not seen before, so an old copy doesn't overwrite the phone's newer one each time.
/// 剪贴板同步 in the computer's 编辑 turns that off; the text still shows in 会话.
/// Phone → computer: only from the conversation with it (Chat.kt), when the user sends something.
/// The text is never logged or saved; only a hash of the last text from the computer is kept.
class ClipboardShare(private val app: Application, private val model: AppModel) {
    /// A short line on what happened to the clipboard; clears itself.
    var notice by mutableStateOf<String?>(null)
        private set
    private val prefs = app.getSharedPreferences("anyremote", Context.MODE_PRIVATE)
    private val cm get() = app.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
    private val main = Handler(Looper.getMainLooper())
    private var wasConnected = false

    init {
        model.onEvent(Mobilecore.EventClipboard) { payload ->
            val text = runCatching { json.parseToJsonElement(payload).jsonObject["text"]?.jsonPrimitive?.content }
                .getOrNull()
            if (!text.isNullOrEmpty()) fromComputer(text)
        }
        model.onEvent(Mobilecore.EventState) {
            val now = model.connection.connected
            if (now && !wasConnected) requestFromComputer()
            wasConnected = now
        }
    }

    /// 剪贴板同步 of a computer, on until turned off. It was one switch for all of them in 设置 before: off
    /// there stays off, until the computer has its own.
    fun syncOf(hostId: String): Boolean = model.prefsOf(hostId).clipboard ?: prefs.getBoolean("clipboardSync", true)

    /// Asks the computer what it has copied; it comes as EventClipboard.
    fun requestFromComputer() {
        if (model.connection.connected) model.core?.requestClipboard()
    }

    /// Text sent from this phone: when the computer reports it, it isn't put back here.
    fun noteOwn(text: String) { prefs.edit().putString(KEY, hash(text)).apply() }

    private fun fromComputer(text: String) {
        val h = hash(text)
        if (prefs.getString(KEY, null) == h) return
        prefs.edit().putString(KEY, h).apply() // off too: turned on again, it takes only what is copied from then on
        if (!syncOf(model.connection.host.hostId)) return
        cm.setPrimaryClip(ClipData.newPlainText("SnowRemote", text))
        show("已拿到电脑上复制的文字")
    }

    private fun show(s: String) {
        notice = s
        main.postDelayed({ if (notice == s) notice = null }, 2000)
    }

    private fun hash(s: String): String =
        MessageDigest.getInstance("SHA-256").digest(s.toByteArray()).joinToString("") { "%02x".format(it) }

    private companion object {
        const val KEY = "clipboard.lastFromComputer"
    }
}
