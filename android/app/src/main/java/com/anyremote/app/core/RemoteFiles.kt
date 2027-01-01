package com.anyremote.app.core

import android.app.Application
import android.net.Uri
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.long
import mobilecore.Mobilecore
import java.io.File
import java.util.UUID
import java.util.WeakHashMap

/// A folder of the computer, as the core lists it.
@Serializable
data class RemoteFolder(val path: String = "", val parent: String = "", val home: String = "", val entries: List<RemoteFile> = emptyList()) {
    /// p with the home folder as ~.
    fun display(p: String = path): String =
        if (home.isNotEmpty() && (p == home || p.startsWith(home.trimEnd('/', '\\') + separator))) "~" + p.removePrefix(home.trimEnd('/', '\\')) else p

    /// Windows computers write C:\Users\…
    private val separator: String get() = if ('\\' in path && '/' !in path) "\\" else "/"

    fun child(name: String): String = path.trimEnd('/', '\\') + separator + name
}

@Serializable
data class RemoteFile(
    val name: String = "",
    val dir: Boolean = false,
    val size: Long = 0,
    @SerialName("mod_time") val modTime: Long = 0,
    val hidden: Boolean = false,
)

/// A file on its way to or from the computer.
data class Transfer(val id: String, val name: String, val down: Boolean, val fraction: Float = 0f)

/// 电脑文件: the connected computer's folders, files taken to this phone, and files sent into the
/// folder shown.
class RemoteFilesModel private constructor(private val model: AppModel) {
    var folder by mutableStateOf<RemoteFolder?>(null)
        private set
    var loading by mutableStateOf(false)
        private set
    var error by mutableStateOf<String?>(null)
        private set
    var transfer by mutableStateOf<Transfer?>(null)
        private set
    /// A file just taken, to save or share.
    var downloaded by mutableStateOf<File?>(null)
        private set
    private val app = model.getApplication<Application>()
    private var hostId = ""
    private var listing: Job? = null

    init {
        model.onEvent(Mobilecore.EventFileProgress) { payload ->
            val t = transfer ?: return@onEvent
            val o = runCatching { json.parseToJsonElement(payload).jsonObject }.getOrNull() ?: return@onEvent
            if (o["upload_id"]?.jsonPrimitive?.content != t.id) return@onEvent
            val total = o["total"]?.jsonPrimitive?.long ?: 0
            if (total > 0) transfer = t.copy(fraction = (o["sent"]?.jsonPrimitive?.long ?: 0).toFloat() / total)
        }
    }

    /// The page came up: where it was on this computer, else its home folder.
    fun opened() {
        val now = model.connection.host.hostId
        if (now != hostId) folder = null
        hostId = now
        load(folder?.path ?: "~")
    }

    fun load(path: String) {
        val core = model.core ?: return
        listing?.cancel()
        loading = true
        listing = model.viewModelScope.launch {
            val r = withContext(Dispatchers.IO) { runCatching { json.decodeFromString(RemoteFolder.serializer(), core.listDir(path)) } }
            loading = false
            r.onSuccess { folder = it; error = null }.onFailure { error = it.message ?: "无法打开该文件夹" }
        }
    }

    fun download(f: RemoteFile) {
        val core = model.core ?: return
        val path = folder?.child(f.name) ?: return
        if (transfer != null) return
        val id = UUID.randomUUID().toString()
        transfer = Transfer(id, f.name, down = true)
        error = null
        model.viewModelScope.launch {
            val r = withContext(Dispatchers.IO) {
                clearDownloads()
                runCatching { File(core.downloadFile(id, path, File(app.cacheDir, "incoming/$id").path)) }
            }
            transfer = null
            r.onSuccess { downloaded = it }.onFailure { if (it.message != "已取消") error = it.message ?: "下载失败" }
        }
    }

    fun cancel() { transfer?.takeIf { it.down }?.let { model.core?.cancelDownload(it.id) } }

    /// Sends files into the folder shown.
    fun upload(uris: List<Uri>) {
        val core = model.core ?: return
        val dir = folder?.path ?: return
        if (uris.isEmpty() || transfer != null) return
        error = null
        model.viewModelScope.launch {
            var failed: String? = null
            for (uri in uris) {
                val id = UUID.randomUUID().toString()
                transfer = Transfer(id, "", down = false)
                val name = withContext(Dispatchers.IO) { displayName(app, uri) }
                transfer = Transfer(id, name, down = false)
                val r = withContext(Dispatchers.IO) { withCopy(app, uri, id, name) { core.sendFileTo(id, it.path, name, dir) } }
                transfer = null
                r.onFailure { failed = it.message ?: "上传失败" }
                if (failed != null) break
            }
            load(dir)
            listing?.join()
            failed?.let { error = it }
        }
    }

    /// Writes the file just taken where the user picked.
    fun save(to: Uri) {
        val f = downloaded ?: return
        model.viewModelScope.launch {
            val r = withContext(Dispatchers.IO) {
                runCatching { (app.contentResolver.openOutputStream(to) ?: error("无法写入目标文件")).use { out -> f.inputStream().use { it.copyTo(out) } } }
            }
            r.onSuccess { downloaded = null }.onFailure { error = "保存失败：${it.message ?: ""}" }
        }
    }

    fun dismissDownloaded() { downloaded = null }

    /// Files taken earlier: they were saved or shared, or not wanted. One an app may still be reading
    /// (shared just now) stays until the next.
    private fun clearDownloads() {
        val old = System.currentTimeMillis() - 3600_000
        File(app.cacheDir, "incoming").listFiles()?.filter { it.lastModified() < old }?.forEach { it.deleteRecursively() }
    }

    companion object {
        private val all = WeakHashMap<AppModel, RemoteFilesModel>()
        fun of(model: AppModel): RemoteFilesModel = all.getOrPut(model) { RemoteFilesModel(model) }
    }
}

val AppModel.remoteFiles: RemoteFilesModel get() = RemoteFilesModel.of(this)
