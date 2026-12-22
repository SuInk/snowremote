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
/// Phone → computer: only on 粘贴到电脑, the one place the phone's clipboard is read.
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

    /// Asks the computer what it has copied; it comes as EventClipboard.
    fun requestFromComputer() {
        if (model.connection.connected) model.core?.requestClipboard()
    }

    /// Text sent from this phone: when the computer reports it, it isn't put back here.
    fun noteOwn(text: String) { prefs.edit().putString(KEY, hash(text)).apply() }

    private fun fromComputer(text: String) {
        val h = hash(text)
        if (prefs.getString(KEY, null) == h) return
        prefs.edit().putString(KEY, h).apply()
        cm.setPrimaryClip(ClipData.newPlainText("AnyRemote", text))
        show("已拿到电脑上复制的文字")
    }

    /// 粘贴到电脑: the phone's copied text onto the computer's clipboard, then paste (⌘V into the
    /// window shown), if given.
    fun pasteToComputer(paste: (() -> Unit)? = null) {
        val core = model.core
        if (core == null || !model.connection.connected) {
            model.alert = "先连接一台电脑"
            return
        }
        val text = cm.primaryClip?.takeIf { it.itemCount > 0 }?.getItemAt(0)?.coerceToText(app)?.toString()
        if (text.isNullOrEmpty()) {
            show("手机剪贴板里没有文字")
            return
        }
        try {
            core.sendClipboard(text)
            model.chat.sentElsewhere(text)
            prefs.edit().putString(KEY, hash(text)).apply() // it comes back from the computer: not news
            if (paste != null) main.postDelayed(paste, 150)
            show(if (paste != null) "已粘贴到电脑" else "已放到电脑剪贴板")
        } catch (e: Exception) {
            show("没发出去：${e.message ?: ""}")
        }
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
