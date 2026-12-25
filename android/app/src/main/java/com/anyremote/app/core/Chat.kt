package com.anyremote.app.core

import android.app.Application
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.net.Uri
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.long
import mobilecore.Mobilecore
import java.io.File
import java.util.UUID
import java.util.WeakHashMap

// 聊天: everything that goes between this phone and the connected computer, as a conversation: text
// typed here lands on the computer's clipboard; photos and files are saved in its 下载/AnyRemote;
// what the computer copies arrives here, ready to copy. The Mac app has the same (mac_chat.go).
// Kept in memory only: what was copied is never saved.

data class ChatItem(
    val id: Long,
    val hostId: String,
    val kind: Kind,
    val at: Long,
    val text: String = "",
    val name: String = "",
    val size: Long = 0,
    val sent: Long = 0,
    /// Where the computer put a file.
    val savedAs: String = "",
    /// A file that arrived, on this phone.
    val local: Uri? = null,
    val picture: Bitmap? = null,
    val state: State = State.SENDING,
    val error: String = "",
) {
    /// TEXT and FILE were sent from here; CLIP is the computer's clipboard and GOT a file it sent, arrived here.
    enum class Kind { TEXT, CLIP, FILE, GOT }
    enum class State { SENDING, DONE, FAILED }

    val mine: Boolean get() = kind != Kind.CLIP && kind != Kind.GOT
}

/// The conversations' rules, apart from Android and the core.
data class ChatLog(val items: List<ChatItem> = emptyList(), private val nextId: Long = 1, private val lastText: Map<String, String> = emptyMap()) {
    fun of(hostId: String): List<ChatItem> = items.filter { it.hostId == hostId }

    /// Adds an item under an id of its own; the oldest go past MAX.
    fun add(item: ChatItem): Pair<ChatLog, Long> =
        copy(items = (items + item.copy(id = nextId)).takeLast(MAX), nextId = nextId + 1) to nextId

    fun update(id: Long, f: (ChatItem) -> ChatItem): ChatLog = copy(items = items.map { if (it.id == id) f(it) else it })

    /// Takes one away. What the clipboards held stays known, so that it doesn't arrive again.
    fun remove(id: Long): ChatLog = copy(items = items.filter { it.id != id })

    fun clear(hostId: String): ChatLog = copy(items = items.filter { it.hostId != hostId })

    /// The last text either side put on a clipboard, so that an echo isn't shown as an arrival.
    fun sent(hostId: String, text: String): ChatLog = copy(lastText = lastText + (hostId to text))

    /// What the computer copied; null when it is nothing new.
    fun arrived(hostId: String, text: String, at: Long): ChatLog? {
        if (text.isBlank() || lastText[hostId] == text) return null
        return sent(hostId, text).add(ChatItem(0, hostId, ChatItem.Kind.CLIP, at, text = text, state = ChatItem.State.DONE)).first
    }

    companion object {
        const val MAX = 200
    }
}

class ChatModel private constructor(private val model: AppModel) {
    var log by mutableStateOf(ChatLog())
        private set
    /// Something arrived while 聊天 wasn't open.
    var unread by mutableStateOf(false)
        private set
    private val app = model.getApplication<Application>()
    private val clipboard get() = app.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
    /// Files go one after another.
    private val sending = Mutex()
    /// The upload under way and its item.
    private var uploading: Pair<String, Long>? = null
    /// Files on their way here and their items, by offer.
    private val taking = mutableMapOf<String, Long>()
    /// What the computer sent, in a line at the top that opens 传输; clears itself.
    var gotNotice by mutableStateOf<String?>(null)
    private var gotCount = 0
    private var gotAt = 0L
    private var hostId = ""
    /// Until then an arrival is the answer to being asked, copied before: no news.
    private var quietUntil = 0L

    init {
        model.onEvent(Mobilecore.EventClipboard) { payload ->
            val text = runCatching { json.parseToJsonElement(payload).jsonObject["text"]?.jsonPrimitive?.content }.getOrNull()
            val next = log.arrived(currentHost(), text.orEmpty(), System.currentTimeMillis()) ?: return@onEvent
            log = next
            if (!model.tools.chatSheet && System.currentTimeMillis() > quietUntil) unread = true
        }
        // Called before AppModel takes the state in: model.connection is still the one before.
        model.onEvent(Mobilecore.EventState) { payload ->
            val s = runCatching { json.decodeFromString(ConnectionState.serializer(), payload) }.getOrNull() ?: return@onEvent
            if (!s.connected || s.host.hostId.isEmpty()) return@onEvent
            if (s.host.hostId != hostId) unread = false
            if (s.host.hostId != hostId || !model.connection.connected) quietUntil = System.currentTimeMillis() + 3000
            hostId = s.host.hostId
        }
        model.onEvent(Mobilecore.EventFileOffer) { offered(it) }
        model.onEvent(Mobilecore.EventFileProgress) { payload ->
            val o = runCatching { json.parseToJsonElement(payload).jsonObject }.getOrNull() ?: return@onEvent
            val id = o["upload_id"]?.jsonPrimitive?.content
            val item = taking[id] ?: uploading?.takeIf { it.first == id }?.second ?: return@onEvent
            log = log.update(item) { it.copy(sent = o["sent"]?.jsonPrimitive?.long ?: 0, size = o["total"]?.jsonPrimitive?.long ?: it.size) }
        }
    }

    /// The computer sends a file: it goes in the phone's 下载/AnyRemote, and a notice says so.
    private fun offered(payload: String) {
        val core = model.core ?: return
        val o = runCatching { json.parseToJsonElement(payload).jsonObject }.getOrNull() ?: return
        fun field(k: String) = o[k]?.jsonPrimitive?.content.orEmpty()
        val offer = field("id")
        val name = field("name")
        val from = model.connection.host.hostname
        val (next, id) = log.add(ChatItem(0, currentHost(), ChatItem.Kind.GOT, System.currentTimeMillis(), name = name, size = o["size"]?.jsonPrimitive?.long ?: 0))
        log = next
        taking[offer] = id
        model.viewModelScope.launch {
            val r = withContext(Dispatchers.IO) {
                val part = File(app.cacheDir, "incoming/${UUID.randomUUID()}")
                runCatching {
                    val kept = keepFile(app, File(core.takeOffer(offer, field("path"), name, part.path)))
                    kept to thumbnail(kept.uri)
                }.also { part.deleteRecursively() }
            }
            taking.remove(offer)
            r.onSuccess { (kept, picture) ->
                log = log.update(id) { it.copy(state = ChatItem.State.DONE, local = kept.uri, savedAs = kept.where, picture = picture) }
            }.onFailure { fail(id, it.message ?: "接收失败") }
            if (model.tools.chatSheet) return@launch // it is there to see
            unread = true
            val now = System.currentTimeMillis()
            if (r.isSuccess) {
                gotCount = if (now - gotAt < 60_000) gotCount + 1 else 1
                gotAt = now
            }
            val line = if (r.isSuccess) gotLine(from, name, gotCount) else "没收下 $from 发来的 $name"
            gotNotice = line
            delay(5000)
            if (gotNotice == line) gotNotice = null
        }
    }

    fun currentHost(): String = model.connection.host.hostId.ifEmpty { hostId }

    /// 聊天 came on screen.
    fun opened() {
        unread = false
        quietUntil = System.currentTimeMillis() + 3000
        model.clipboard.requestFromComputer()
    }

    /// Text the phone put on the computer's clipboard some other way (粘贴到电脑).
    fun sentElsewhere(text: String) { log = log.sent(currentHost(), text) }

    /// Puts text on the computer's clipboard.
    fun sendText(text: String) {
        val core = model.core ?: return
        if (text.isBlank()) return
        val host = currentHost()
        val (next, id) = log.sent(host, text).add(ChatItem(0, host, ChatItem.Kind.TEXT, System.currentTimeMillis(), text = text))
        log = next
        model.viewModelScope.launch {
            val r = withContext(Dispatchers.IO) { runCatching { core.sendClipboard(text) } }
            if (r.isSuccess) model.clipboard.noteOwn(text)
            log = log.update(id) {
                r.fold({ _ -> it.copy(state = ChatItem.State.DONE) }, { e -> it.copy(state = ChatItem.State.FAILED, error = e.message ?: "发送失败") })
            }
        }
    }

    /// Sends photos and files to the computer's 下载/AnyRemote, one item each.
    fun sendFiles(uris: List<Uri>) {
        val core = model.core ?: return
        if (!model.connection.connected) {
            model.alert = "先连接一台电脑，再发送文件"
            return
        }
        val host = currentHost()
        for (uri in uris) {
            val (next, id) = log.add(ChatItem(0, host, ChatItem.Kind.FILE, System.currentTimeMillis(), name = uri.lastPathSegment?.substringAfterLast('/') ?: "file"))
            log = next
            model.viewModelScope.launch {
                val (name, picture) = withContext(Dispatchers.IO) { displayName(app, uri) to thumbnail(uri) }
                log = log.update(id) { it.copy(name = name, picture = picture) }
                sending.withLock {
                    // Another computer was picked while it waited: it isn't for that one.
                    if (!model.connection.connected || currentHost() != host) {
                        fail(id, "连接断了")
                        return@withLock
                    }
                    val upload = UUID.randomUUID().toString()
                    uploading = upload to id
                    val r = withContext(Dispatchers.IO) {
                        withCopy(app, uri, upload, name) { f ->
                            f.length() to core.sendFile(upload, f.path, name, 0, false)
                        }
                    }
                    uploading = null
                    r.onFailure { fail(id, it.message ?: "发送失败") }.onSuccess { (size, js) ->
                        val o = runCatching { json.parseToJsonElement(js).jsonObject }.getOrNull()
                        val err = o?.get("error")?.jsonPrimitive?.content.orEmpty()
                        if (err.isNotEmpty() && o?.get("ok")?.jsonPrimitive?.boolean != true) fail(id, err)
                        else log = log.update(id) {
                            it.copy(state = ChatItem.State.DONE, size = size, savedAs = o?.get("path")?.jsonPrimitive?.content.orEmpty())
                        }
                    }
                }
            }
        }
    }

    /// 发送剪贴板: what is copied on this phone, a picture or a file as such, else its text. Answers
    /// whether there was anything.
    fun sendClipboard(): Boolean {
        val clip = clipboard.primaryClip ?: return false
        val uris = (0 until clip.itemCount).mapNotNull { clip.getItemAt(it).uri }.filter { it.scheme == "content" || it.scheme == "file" }
        if (uris.isNotEmpty()) {
            sendFiles(uris)
            return true
        }
        val text = if (clip.itemCount > 0) clip.getItemAt(0).coerceToText(app)?.toString().orEmpty() else ""
        if (text.isBlank()) return false
        sendText(text)
        return true
    }

    /// 删除 and 清空: only what is listed here. Files stay on the computer.
    fun delete(item: ChatItem) { log = log.remove(item.id) }
    fun clear() { log = log.clear(currentHost()) }

    /// 拷贝: an arrived text onto this phone's clipboard.
    fun copy(item: ChatItem) = clipboard.setPrimaryClip(ClipData.newPlainText("AnyRemote", item.text))

    private fun fail(id: Long, why: String) {
        log = log.update(id) { it.copy(state = ChatItem.State.FAILED, error = why) }
    }

    /// A small copy of a picture, to show in its place; null for other files.
    private fun thumbnail(uri: Uri): Bitmap? = runCatching {
        val type = app.contentResolver.getType(uri)
        if (type != null && !type.startsWith("image/")) return null
        val o = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        app.contentResolver.openInputStream(uri)?.use { BitmapFactory.decodeStream(it, null, o) }
        if (o.outWidth <= 0) return null
        val scale = generateSequence(1) { it * 2 }.first { maxOf(o.outWidth, o.outHeight) / it <= 1024 }
        app.contentResolver.openInputStream(uri)?.use {
            BitmapFactory.decodeStream(it, null, BitmapFactory.Options().apply { inSampleSize = scale })
        }
    }.getOrNull()

    companion object {
        fun gotLine(from: String, name: String, count: Int) = if (count > 1) "$from 发来 $count 个文件" else "$from 发来 $name"

        private val all = WeakHashMap<AppModel, ChatModel>()
        fun of(model: AppModel): ChatModel = all.getOrPut(model) { ChatModel(model) }
    }
}

val AppModel.chat: ChatModel get() = ChatModel.of(this)

/// /Users/x/Downloads/… as ~/Downloads/…
fun shortHomePath(p: String): String {
    val parts = p.split("/")
    return if (parts.size > 3 && (parts[1] == "Users" || parts[1] == "home")) "~/" + parts.drop(3).joinToString("/") else p
}

fun humanSize(n: Long): String = when {
    n >= 1L shl 30 -> "%.1f GB".format(n / (1L shl 30).toDouble())
    n >= 1L shl 20 -> "%.1f MB".format(n / (1L shl 20).toDouble())
    n >= 1L shl 10 -> "%.0f KB".format(n / (1L shl 10).toDouble())
    else -> "$n B"
}
