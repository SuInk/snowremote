package com.anyremote.app.core

import android.app.Application
import android.net.Uri
import android.provider.OpenableColumns
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.long
import mobilecore.Mobilecore
import java.io.File
import java.util.UUID
import java.util.WeakHashMap

/// A file on its way to the computer, for the progress capsule.
data class Upload(
    val name: String,
    val sent: Long = 0,
    val total: Long = 0,
    val done: Boolean = false,
    val pasted: Boolean = false,
    val savedAs: String = "",
    val error: String? = null,
) {
    val fraction: Float get() = if (total > 0) sent.toFloat() / total else 0f
}

/// Sends files to the connected computer, one after another: from the remote screen's 发送文件
/// (pasted into the window shown) and from Android's share sheet (saved in ~/Downloads/SnowRemote,
/// or pasted into the window shown when one is). Files shared before a computer is connected wait
/// for one.
class FileSender private constructor(private val model: AppModel) {
    var upload by mutableStateOf<Upload?>(null)
        private set
    private var currentId = ""
    private var pending: List<Uri> = emptyList()
    private var busy = false

    init {
        model.onEvent(Mobilecore.EventFileProgress) { payload ->
            val o = runCatching { json.parseToJsonElement(payload).jsonObject }.getOrNull() ?: return@onEvent
            if (o["upload_id"]?.jsonPrimitive?.content != currentId) return@onEvent
            upload = upload?.copy(
                sent = o["sent"]?.jsonPrimitive?.long ?: 0,
                total = o["total"]?.jsonPrimitive?.long ?: 0,
            )
        }
        model.onEvent(Mobilecore.EventState) {
            // Shared while not connected: off they go once a computer is.
            if (pending.isNotEmpty() && model.connection.connected) {
                val list = pending
                pending = emptyList()
                send(list, model.streaming?.takeIf { it.appId.isNotEmpty() }?.windowId)
            }
        }
    }

    /// Files from the share sheet: pasted into the window being shown, else only saved.
    fun shared(uris: List<Uri>) {
        if (uris.isEmpty()) return
        if (!model.connection.connected) {
            pending = pending + uris
            if (!model.connection.connecting) model.alert = "先连接一台电脑，连上后会把文件发过去"
            return
        }
        send(uris, model.streaming?.takeIf { it.appId.isNotEmpty() }?.windowId)
    }

    /// Sends files; with pasteInto, each is pasted into that window (a picture lands in a chat box).
    /// done gets where they were saved on the computer.
    fun send(uris: List<Uri>, pasteInto: Long?, done: ((List<String>) -> Unit)? = null) {
        val core = model.core
        if (core == null || !model.connection.connected) {
            model.alert = "先连接一台电脑，再发送文件"
            return
        }
        if (busy) {
            if (done != null) model.alert = "上一个文件还没发完，等它发完再试"
            else pending = pending + uris
            return
        }
        busy = true
        val app = model.getApplication<Application>()
        model.viewModelScope.launch {
            val saved = mutableListOf<String>()
            for (uri in uris) {
                val id = UUID.randomUUID().toString()
                currentId = id
                val name = displayName(app, uri)
                upload = Upload(name)
                val result = withContext(Dispatchers.IO) {
                    withCopy(app, uri, id, name) { core.sendFile(id, it.path, name, pasteInto ?: 0, pasteInto != null) }
                }
                result.onSuccess { js ->
                    val o = runCatching { json.parseToJsonElement(js).jsonObject }.getOrNull()
                    upload = upload?.copy(
                        done = true,
                        pasted = o?.get("pasted")?.jsonPrimitive?.boolean ?: false,
                        savedAs = o?.get("path")?.jsonPrimitive?.content ?: "",
                    )
                    upload?.savedAs?.takeIf { it.isNotEmpty() }?.let { saved += it }
                }.onFailure { upload = upload?.copy(error = it.message ?: "发送失败") }
                if (upload?.error != null) break
            }
            busy = false
            done?.invoke(saved)
            val shown = upload
            delay(if (shown?.error == null) 2500 else 5000)
            if (upload == shown) upload = null
            if (pending.isNotEmpty() && model.connection.connected) {
                val list = pending
                pending = emptyList()
                send(list, pasteInto)
            }
        }
    }

    companion object {
        private val all = WeakHashMap<AppModel, FileSender>()
        fun of(model: AppModel): FileSender = all.getOrPut(model) { FileSender(model) }
    }
}

val AppModel.files: FileSender get() = FileSender.of(this)

/// The name another app gives a file it hands over.
internal fun displayName(app: Application, uri: Uri): String {
    val n = runCatching {
        app.contentResolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME), null, null, null)?.use { c ->
            if (c.moveToFirst()) c.getString(0) else null
        }
    }.getOrNull() ?: uri.lastPathSegment?.substringAfterLast('/')
    return (n ?: "file").replace('/', '_').ifBlank { "file" }
}

/// Copies a file another app handed over to where the core can read it, for the time f takes.
internal fun <T> withCopy(app: Application, uri: Uri, id: String, name: String, f: (File) -> T): Result<T> {
    val dir = File(app.cacheDir, "outgoing/$id")
    return try {
        dir.mkdirs()
        val tmp = File(dir, name)
        app.contentResolver.openInputStream(uri)?.use { input -> tmp.outputStream().use { input.copyTo(it) } }
            ?: error("读不到这个文件")
        Result.success(f(tmp))
    } catch (e: Exception) {
        Result.failure(e)
    } finally {
        dir.deleteRecursively()
    }
}
