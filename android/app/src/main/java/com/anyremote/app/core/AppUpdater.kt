package com.anyremote.app.core

import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.provider.Settings
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.core.content.FileProvider
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import java.io.File
import java.net.HttpURLConnection
import java.net.URL
import java.net.URLEncoder

data class AppRelease(
    val version: String,
    val apkUrl: String,
    val sizeLabel: String?,
    val notes: List<String>,
)

/// Checks https://snowremote.com/download/releases.json for newer Android APK releases, downloads the
/// APK into cache/updates/ with live progress, and hands it to Android's package installer.
class AppUpdater(private val context: Context, private val scope: CoroutineScope) {
    private val prefs = context.getSharedPreferences("anyremote", Context.MODE_PRIVATE)
    private val json = Json { ignoreUnknownKeys = true }

    var checking by mutableStateOf(false)
        private set
    var available by mutableStateOf<AppRelease?>(null)
        private set
    var dialogShown by mutableStateOf(false)
        private set
    var downloading by mutableStateOf(false)
        private set
    var progress by mutableStateOf<Float?>(null)
        private set
    var downloadedBytes by mutableStateOf(0L)
        private set
    var totalBytes by mutableStateOf(0L)
        private set
    var readyApk by mutableStateOf<File?>(null)
        private set
    var needsInstallPermission by mutableStateOf(false)
        private set
    var statusMessage by mutableStateOf<String?>(null)
        private set

    private var downloadJob: Job? = null

    val currentVersion: String
        get() = runCatching {
            context.packageManager.getPackageInfo(context.packageName, 0).versionName.orEmpty()
        }.getOrDefault("")

    fun check(manual: Boolean) {
        if (checking || downloading) return
        val now = System.currentTimeMillis()
        if (!manual) {
            val lastCheck = prefs.getLong(KEY_LAST_CHECK, 0L)
            if (now - lastCheck < AUTO_CHECK_INTERVAL_MS) return
        }
        checking = true
        if (manual) statusMessage = null
        scope.launch {
            val result = withContext(Dispatchers.IO) { fetchLatestRelease(json) }
            checking = false
            prefs.edit().putLong(KEY_LAST_CHECK, System.currentTimeMillis()).apply()
            result.onSuccess { rel ->
                if (rel != null && isNewerVersion(rel.version, currentVersion)) {
                    available = rel
                    val skipped = prefs.getString(KEY_SKIPPED, null)
                    if (manual || skipped != rel.version) {
                        dialogShown = true
                    }
                    if (manual) statusMessage = null
                } else {
                    available = null
                    if (manual) statusMessage = "当前已是最新版本（v$currentVersion）"
                }
            }.onFailure { err ->
                if (manual) statusMessage = "检查更新失败：${err.message ?: "请检查网络"}"
            }
        }
    }

    fun openDialog() {
        if (available != null) dialogShown = true
    }

    fun dismissDialog() {
        if (downloading) return
        dialogShown = false
        needsInstallPermission = false
    }

    fun skipCurrent() {
        val ver = available?.version ?: return
        prefs.edit().putString(KEY_SKIPPED, ver).apply()
        dialogShown = false
        needsInstallPermission = false
    }

    fun startDownload() {
        val rel = available ?: return
        if (downloading) return
        val dir = File(context.cacheDir, "updates").apply { mkdirs() }
        val target = File(dir, "snowremote-${rel.version}.apk")
        // Reuse an already downloaded APK of the exact same version.
        if (target.exists() && target.length() > 100_000L) {
            readyApk = target
            triggerInstall(target)
            return
        }
        // Clean older cached APKs.
        dir.listFiles()?.forEach { if (it.name != target.name) it.delete() }

        downloading = true
        progress = null
        downloadedBytes = 0L
        totalBytes = 0L
        statusMessage = null
        needsInstallPermission = false

        downloadJob = scope.launch {
            val part = File(dir, "snowremote-${rel.version}.apk.part")
            val result = withContext(Dispatchers.IO) {
                runCatching {
                    val conn = (URL(rel.apkUrl).openConnection() as HttpURLConnection).apply {
                        instanceFollowRedirects = true
                        connectTimeout = 12_000
                        readTimeout = 30_000
                        setRequestProperty("User-Agent", "SnowRemote-Android/$currentVersion")
                    }
                    try {
                        val code = conn.responseCode
                        if (code !in 200..299) error("HTTP $code")
                        val total = conn.contentLengthLong
                        withContext(Dispatchers.Main) { totalBytes = total }
                        conn.inputStream.use { input ->
                            part.outputStream().use { output ->
                                val buf = ByteArray(32 * 1024)
                                var got = 0L
                                var lastNotify = 0L
                                while (true) {
                                    val n = input.read(buf)
                                    if (n < 0) break
                                    output.write(buf, 0, n)
                                    got += n
                                    val now = System.currentTimeMillis()
                                    if (now - lastNotify >= 100L || (total > 0 && got >= total)) {
                                        lastNotify = now
                                        val frac = if (total > 0) (got.toFloat() / total.toFloat()).coerceIn(0f, 1f) else null
                                        withContext(Dispatchers.Main) {
                                            downloadedBytes = got
                                            progress = frac
                                        }
                                    }
                                }
                            }
                        }
                        if (part.length() < 100_000L) error("安装包不完整")
                        if (target.exists()) target.delete()
                        if (!part.renameTo(target)) error("保存安装包失败")
                        target
                    } finally {
                        conn.disconnect()
                    }
                }
            }
            downloading = false
            downloadJob = null
            result.onSuccess { file ->
                readyApk = file
                progress = 1f
                triggerInstall(file)
            }.onFailure { err ->
                part.delete()
                progress = null
                val detail = err.message ?: "请稍后重试"
                statusMessage = if ("404" in detail) {
                    "下载失败（$detail），可点「前往官网」下载最新版本"
                } else {
                    "下载失败：$detail（也可前往官网下载）"
                }
            }
        }
    }

    fun cancelDownload() {
        downloadJob?.cancel()
        downloadJob = null
        downloading = false
        progress = null
    }

    fun retryInstall() {
        val file = readyApk ?: return
        if (!file.exists()) {
            readyApk = null
            startDownload()
            return
        }
        triggerInstall(file)
    }

    fun openWebsite() {
        val intent = Intent(Intent.ACTION_VIEW, Uri.parse(WEBSITE_URL)).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        runCatching { context.startActivity(intent) }
    }

    fun openInstallPermissionSettings() {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O) return
        val intent = Intent(
            Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
            Uri.parse("package:${context.packageName}"),
        ).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        runCatching { context.startActivity(intent) }
    }

    private fun triggerInstall(apkFile: File) {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O && !context.packageManager.canRequestPackageInstalls()) {
            needsInstallPermission = true
            return
        }
        needsInstallPermission = false
        val uri = FileProvider.getUriForFile(context, "${context.packageName}.files", apkFile)
        val intent = Intent(Intent.ACTION_VIEW).apply {
            setDataAndType(uri, "application/vnd.android.package-archive")
            addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        }
        runCatching { context.startActivity(intent) }
            .onFailure { err -> statusMessage = "无法启动安装器：${err.message}" }
    }

    companion object {
        const val WEBSITE_URL = "https://snowremote.com"
        const val FEED_URL = "https://snowremote.com/download/releases.json"
        const val MIRROR_BASE = "https://dl.0oq.net/anyremote"
        private const val KEY_LAST_CHECK = "androidUpdateLastCheckMs"
        private const val KEY_SKIPPED = "androidUpdateSkippedVer"
        private const val AUTO_CHECK_INTERVAL_MS = 30L * 60 * 1000

        private fun fetchLatestRelease(json: Json): Result<AppRelease?> = runCatching {
            val conn = (URL(FEED_URL).openConnection() as HttpURLConnection).apply {
                connectTimeout = 8_000
                readTimeout = 8_000
                setRequestProperty("Accept", "application/json")
            }
            try {
                if (conn.responseCode !in 200..299) error("HTTP ${conn.responseCode}")
                val body = conn.inputStream.bufferedReader().use { it.readText() }
                parseReleasesPayload(json, body)
            } finally {
                conn.disconnect()
            }
        }

        internal fun parseReleasesPayload(json: Json, body: String): AppRelease? {
            val root = json.parseToJsonElement(body).jsonObject
            val stable = root["stable"]?.jsonObject ?: return null
            val version = stable["version"]?.jsonPrimitive?.content?.trim().orEmpty()
            if (version.isEmpty()) return null
            val available = stable["available"]?.jsonArray?.mapNotNull { it.jsonPrimitive.content }.orEmpty()
            if ("/download/android" !in available) return null
            val sizes = stable["sizes"]?.jsonObject
            val sizeLabel = sizes?.get("/download/android")?.jsonPrimitive?.content?.takeIf { it.isNotBlank() }
            val revs = stable["revs"]?.jsonObject
            val rev = revs?.get("/download/android")?.jsonPrimitive?.content?.takeIf { it.isNotBlank() }
            val notes = stable["notes"]?.jsonArray?.mapNotNull { it.jsonPrimitive.content.takeIf(String::isNotBlank) }.orEmpty()
            val files = stable["files"]?.jsonObject
            val fileName = files?.get("/download/android")?.jsonPrimitive?.content?.takeIf { it.isNotBlank() }
                ?: defaultApkFilename(version)
            val base = "$MIRROR_BASE/download/v$version/$fileName"
            val apkUrl = if (rev != null) "$base?rev=${URLEncoder.encode(rev, "UTF-8")}" else base
            return AppRelease(version = version, apkUrl = apkUrl, sizeLabel = sizeLabel, notes = notes)
        }

        /// Compares semantic versions like "0.2.16" vs "0.2.15". Strips leading "v" and suffixes after "-".
        internal fun isNewerVersion(remote: String, current: String): Boolean {
            val r = parseVersionParts(remote)
            val c = parseVersionParts(current)
            if (r.isEmpty() || c.isEmpty()) return false
            val n = maxOf(r.size, c.size)
            for (i in 0 until n) {
                val rv = r.getOrElse(i) { 0 }
                val cv = c.getOrElse(i) { 0 }
                if (rv != cv) return rv > cv
            }
            return false
        }

        internal fun defaultApkFilename(version: String): String {
            val parts = parseVersionParts(version)
            val maj = parts.getOrElse(0) { 0 }
            val min = parts.getOrElse(1) { 0 }
            val pat = parts.getOrElse(2) { 0 }
            val legacy = maj == 0 && (min < 2 || (min == 2 && pat <= 23))
            return if (legacy) "anyremote.apk" else "snowremote.apk"
        }

        private fun parseVersionParts(raw: String): List<Int> {
            val clean = raw.trim().removePrefix("v").removePrefix("V").substringBefore('-')
            if (clean.isEmpty()) return emptyList()
            return clean.split('.').mapNotNull { it.toIntOrNull() }
        }
    }
}
