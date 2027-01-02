package com.anyremote.app.core

import android.app.Application
import android.graphics.BitmapFactory
import android.graphics.Bitmap
import android.util.Base64
import androidx.core.content.FileProvider
import java.io.ByteArrayOutputStream
import java.io.File
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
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

/// The clipboard shared with the connected computer, text and PNG images.
///
/// Computer → phone: as the phone connects or comes back to the front (and, while a window streams,
/// whenever the computer copies), what the computer copied goes on the phone's clipboard — only text
/// not seen before, so an old copy doesn't overwrite the phone's newer one each time.
/// 剪贴板同步 in the computer's 编辑 turns that off; the text still shows in 会话.
/// Phone → computer: by explicit user action only.
/// The text is never logged or saved; only fingerprints of the last text per computer are kept.
class ClipboardShare(private val app: Application, private val model: AppModel) {
    /// A short line on what happened to the clipboard; clears itself.
    var notice by mutableStateOf<String?>(null)
        private set
    private val prefs = app.getSharedPreferences("anyremote", Context.MODE_PRIVATE)
    private val cm get() = app.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
    private val main = Handler(Looper.getMainLooper())

    private val images = CoroutineScope(Dispatchers.Main.immediate)
    private var revision = 0L

    init {
        model.onEvent(Mobilecore.EventClipboard) { payload ->
            val clip = runCatching { json.parseToJsonElement(payload).jsonObject }.getOrNull() ?: return@onEvent
            val text = clip["text"]?.jsonPrimitive?.content.orEmpty()
            val host = model.connection.host.hostId
            if (!model.connection.connected || host.isEmpty()) return@onEvent
            if (host == clip["host_id"]?.jsonPrimitive?.content) {
                clip["image_received"]?.let {
                    show(if (it.jsonPrimitive.content == "true") say("图片已复制到电脑", "Image copied to computer")
                         else say("图片发送失败", "Could not send image"))
                }
                clip["image_png"]?.let { receiveImage(host, it.jsonPrimitive.content) }
            }
            if (text.isNotEmpty() && host.isNotEmpty() && model.connection.connected) {
                revision++
                fromComputer(host, text, clip["chat"]?.jsonPrimitive?.content == "true")
            }
        }
    }

    /// 剪贴板同步 of a computer, on until turned off. It was one switch for all of them in 设置 before: off
    /// there stays off, until the computer has its own.
    fun syncOf(hostId: String): Boolean = model.prefsOf(hostId).clipboard ?: prefs.getBoolean("clipboardSync", true)

    /// Asks the computer what it has copied; it comes as EventClipboard.
    var pullUntil = 0L
        private set

    fun requestFromComputer() {
        if (model.connection.connected) {
            pullUntil = System.currentTimeMillis() + 2500
            model.core?.requestClipboard()
        }
    }

    /// Text sent from this phone: when the computer reports it, it isn't put back here.
    fun noteOwn(host: String, text: String) {
        val fingerprint = hash(text)
        prefs.edit().putString("$KEY.$host", fingerprint).putString(KEY, fingerprint).apply()
    }

    private fun fromComputer(host: String, text: String, explicit: Boolean) {
        val fingerprint = hash(text)
        val hostKey = "$KEY.$host"
        val last = prefs.getString(hostKey, null)
        if (last == fingerprint) return
        if (!shouldWriteClipboard(fingerprint, last, prefs.getString(KEY, null), syncOf(host))) {
            prefs.edit().putString(hostKey, fingerprint).apply()
            return
        }
        cm.setPrimaryClip(ClipData.newPlainText("SnowRemote", text))
        prefs.edit().putString(hostKey, fingerprint).putString(KEY, fingerprint).apply()
        if (!explicit) show("已同步远端电脑剪贴板")
    }

    fun sendImage() {
        val host = model.connection.host.hostId
        val uri = cm.primaryClip?.takeIf { it.itemCount > 0 }?.getItemAt(0)?.uri
        if (uri == null || uri.scheme != "content") {
            show(say("剪贴板没有图片", "No image on clipboard"))
            return
        }
        val ticket = ++revision
        images.launch {
            runCatching {
                val (bytes, key) = withContext(Dispatchers.IO) {
                    val resolver = app.contentResolver
                    require(resolver.getType(uri)?.startsWith("image/") == true)
                    val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
                    resolver.openInputStream(uri)?.use { BitmapFactory.decodeStream(it, null, bounds) }
                    require(bounds.outWidth.toLong() * bounds.outHeight in 1L..(32L shl 20) && bounds.outWidth > 0)
                    val bitmap = requireNotNull(resolver.openInputStream(uri)?.use { BitmapFactory.decodeStream(it) })
                    val output = ByteArrayOutputStream()
                    try {
                        check(bitmap.compress(Bitmap.CompressFormat.PNG, 100, output))
                    } finally { bitmap.recycle() }
                    require(output.size() <= MAX_IMAGE)
                    val png = output.toByteArray()
                    png to imageKey(png)
                }
                if (ticket != revision || host != model.connection.host.hostId) return@launch
                requireNotNull(model.core).copyPNG(host, bytes)
                noteOwn(host, key)
                show(say("正在发送图片", "Sending image"))
            }.onFailure { show(say("图片发送失败，最大 8 MB", "Could not send image (8 MB limit)")) }
        }
    }

    private fun imageKey(bytes: ByteArray) =
        "png:" + Base64.encodeToString(MessageDigest.getInstance("SHA-256").digest(bytes), Base64.NO_WRAP)

    private fun receiveImage(host: String, encoded: String) {
        if (!syncOf(host)) return
        val ticket = ++revision
        images.launch {
            runCatching {
                val (bytes, key) = withContext(Dispatchers.Default) {
                    val png = Base64.decode(encoded, Base64.DEFAULT)
                    require(png.size in 1..MAX_IMAGE)
                    png to imageKey(png)
                }
                if (ticket != revision || !shouldWriteClipboard(hash(key), prefs.getString("$KEY.$host", null),
                        prefs.getString(KEY, null), syncOf(host))) return@launch
                val dir = File(app.cacheDir, "clipboard")
                val file = withContext(Dispatchers.IO) {
                    dir.mkdirs()
                    File.createTempFile("clip", ".png", dir).apply { writeBytes(bytes) }
                }
                if (ticket != revision || !model.connection.connected || model.connection.host.hostId != host || !syncOf(host)) {
                    file.delete()
                    return@launch
                }
                val uri = FileProvider.getUriForFile(app, "${app.packageName}.files", file)
                cm.setPrimaryClip(ClipData.newUri(app.contentResolver, "SnowRemote", uri))
                noteOwn(host, key)
                dir.listFiles()?.filter { it != file }?.forEach { it.delete() }
                show(say("已复制电脑上的图片", "Image copied from computer"))
            }.onFailure { show(say("复制图片失败", "Could not copy image")) }
        }
    }

    private fun show(s: String) {
        notice = s
        main.postDelayed({ if (notice == s) notice = null }, 2000)
    }

    private fun hash(s: String): String =
        MessageDigest.getInstance("SHA-256").digest(s.toByteArray()).joinToString("") { "%02x".format(it) }

    private companion object {
        const val MAX_IMAGE = 8 shl 20
        const val KEY = "clipboard.lastFromComputer"
    }
}

internal fun shouldWriteClipboard(incoming: String, lastOnHost: String?, lastOnPhone: String?, sync: Boolean) =
    sync && incoming != lastOnHost && incoming != lastOnPhone
