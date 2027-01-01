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
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.jsonArray
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import java.io.File
import java.net.HttpURLConnection
import java.net.URL
import java.security.MessageDigest

@Serializable
data class AppRelease(
    val version: String,
    val apkUrl: String,
    val sha256: String,
    val sizeLabel: String?,
    val notes: List<String>,
    val packageName: String,
)

/// Checks the stable GitHub release for Android updates, downloads the
/// APK into cache/updates/ with live progress, and hands it to Android's package installer.
class AppUpdater(private val context: Context, private val scope: CoroutineScope) {
    private val prefs = context.getSharedPreferences("anyremote", Context.MODE_PRIVATE)
    private val json = Json { ignoreUnknownKeys = true }

    var checking by mutableStateOf(false)
        private set
    var available by mutableStateOf<AppRelease?>(null)
        private set
    private var skipped by mutableStateOf(prefs.getString(KEY_SKIPPED, null))
    val reminder: AppRelease? get() = available?.takeUnless { it.version == skipped }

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

    var websiteOnly by mutableStateOf(false)
        private set

    private var downloadJob: Job? = null

    val currentVersion: String
        get() = runCatching {
            context.packageManager.getPackageInfo(context.packageName, 0).versionName.orEmpty()
        }.getOrDefault("")

    @Serializable
    internal data class CachedUpdate(val installed: String, val version: String, val release: AppRelease, val websiteOnly: Boolean) {
        fun appliesTo(id: String, local: String) = id == installed && version == local &&
            shouldOffer(release.version, local, websiteOnly)
    }

    init {
        val cached = prefs.getString(KEY_AVAILABLE, null)?.let {
            runCatching { json.decodeFromString(CachedUpdate.serializer(), it) }.getOrNull()
        }
        if (cached != null && cached.appliesTo(context.packageName, currentVersion)) {
            available = cached.release
            websiteOnly = cached.websiteOnly
        } else {
            prefs.edit().remove(KEY_AVAILABLE).remove(KEY_LAST_CHECK).apply()
        }
    }

    private fun saveUpdate() {
        val cached = available?.let { CachedUpdate(context.packageName, currentVersion, it, websiteOnly) }
        prefs.edit().putString(KEY_AVAILABLE, cached?.let { json.encodeToString(CachedUpdate.serializer(), it) }).apply()
    }

    fun check(manual: Boolean) {
        if (checking || downloading) return
        val now = System.currentTimeMillis()
        if (!manual) {
            val lastCheck = prefs.getLong(KEY_LAST_CHECK, 0L)
            if (now - lastCheck in 0 until AUTO_CHECK_INTERVAL_MS) return
        }
        checking = true
        if (manual) statusMessage = null
        scope.launch {
            val result = withContext(Dispatchers.IO) { fetchLatestRelease(json) }
            checking = false
            result.onSuccess { rel ->
                prefs.edit().putLong(KEY_LAST_CHECK, System.currentTimeMillis()).apply()
                if (rel != available) {
                    readyApk = null
                    needsInstallPermission = false
                    websiteOnly = rel != null && requiresWebsite(context.packageName, rel.packageName)
                    statusMessage = null
                }
                if (rel != null && shouldOffer(rel.version, currentVersion, websiteOnly)) {
                    available = rel
                    if (manual || skipped != rel.version) {
                        dialogShown = true
                    }
                    if (manual) statusMessage = null
                } else {
                    available = null
                    dialogShown = false
                    if (manual) statusMessage = "当前已是最新版本（v$currentVersion）"
                }
                saveUpdate()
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
        skipped = ver
        prefs.edit().putString(KEY_SKIPPED, ver).apply()
        dialogShown = false
        needsInstallPermission = false
    }

    fun startDownload() {
        val rel = available ?: return
        if (downloading || websiteOnly) return
        val dir = File(context.cacheDir, "updates").apply { mkdirs() }
        val target = File(dir, "snowremote-${rel.version}.apk")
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
                    if (target.isFile && matchesDigest(target, rel.sha256)) return@runCatching target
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
                        check(matchesDigest(part, rel.sha256)) { "安装包校验失败" }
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
        if (websiteOnly) return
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
        // Check the actual APK, including cached files, before asking for install permission.
        val target = runCatching { context.packageManager.getPackageArchiveInfo(apkFile.absolutePath, 0)?.packageName }.getOrNull()
        if (requiresWebsite(context.packageName, target)) {
            readyApk = null
            needsInstallPermission = false
            websiteOnly = true
            saveUpdate()
            statusMessage = if (target.isNullOrBlank()) "无法识别安装包，请从官网下载。" else null
            apkFile.delete()
            return
        }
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
        const val WEBSITE_URL = "https://snowremote.com/#download"
        internal fun requiresWebsite(installed: String, target: String?): Boolean =
            target.isNullOrBlank() || installed != target
        private const val RELEASES = "https://github.com/SuInk/snowremote/releases"
        const val FEED_URL = "$RELEASES/latest/download/latest.json"
        private const val KEY_AVAILABLE = "androidAvailableUpdate"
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

        private val STABLE_APK_ASSET = Regex("""snowremote(?:-[a-z0-9]+)*\.apk""")

        internal fun deviceArches(abis: Array<String>? = Build.SUPPORTED_ABIS): List<String> =
            abis?.mapNotNull {
                when (it) {
                    "arm64-v8a" -> "arm64"
                    "x86_64" -> "amd64"
                    else -> null
                }
            }?.distinct()?.takeIf { it.isNotEmpty() } ?: listOf("arm64")

        internal fun parseReleasesPayload(
            json: Json,
            body: String,
            arches: List<String> = deviceArches(),
        ): AppRelease? {
            val root = json.parseToJsonElement(body).jsonObject
            require(root["schema"]?.jsonPrimitive?.content == "1")
            val stable = root["releases"]?.jsonArray?.singleOrNull()?.jsonObject ?: error("缺少正式版信息")
            if (stable["prerelease"]?.jsonPrimitive?.content != "false") return null
            val tag = stable["tag"]?.jsonPrimitive?.content ?: error("缺少版本号")
            require(Regex("""v[0-9]+[.][0-9]+[.][0-9]+""").matches(tag))
            val androidPackages = stable["packages"]?.jsonArray?.map { it.jsonObject }?.filter { pkg ->
                val os = pkg["os"]?.jsonPrimitive?.content
                val format = pkg["format"]?.jsonPrimitive?.content
                val asset = pkg["asset"]?.jsonPrimitive?.content.orEmpty()
                os == "android" && (format == null || format == "apk") &&
                    STABLE_APK_ASSET.matches(asset) && "debug" !in asset
            }.orEmpty()
            val apk = arches.firstNotNullOfOrNull { want ->
                androidPackages.firstOrNull { it["arch"]?.jsonPrimitive?.content == want }
            } ?: androidPackages.firstOrNull { it["arch"] == null } ?: return null
            val assetName = apk["asset"]?.jsonPrimitive?.content ?: return null
            val digest = apk["sha256"]?.jsonPrimitive?.content.orEmpty()
            require(Regex("[0-9a-f]{64}").matches(digest))
            val notes = stable["notes"]?.jsonPrimitive?.content.orEmpty().lines().filter { it.isNotBlank() }
            val matchingAsset = stable["assets"]?.jsonArray?.map { it.jsonObject }?.firstOrNull {
                it["name"]?.jsonPrimitive?.content == assetName
            }
            val bytes = matchingAsset?.get("size")?.jsonPrimitive?.content?.toLongOrNull()
            val expectedUrl = "$RELEASES/download/$tag/$assetName"
            val declaredUrl = matchingAsset?.get("url")?.jsonPrimitive?.content
            require(declaredUrl == null || declaredUrl == expectedUrl) { "下载地址不匹配" }
            return AppRelease(tag.removePrefix("v"), expectedUrl, digest,
                bytes?.let { "%.1f MB".format(it / 1_000_000.0) }, notes, "com.snowremote.app")
        }

        internal fun matchesDigest(file: File, expected: String): Boolean {
            val digest = MessageDigest.getInstance("SHA-256")
            file.inputStream().buffered().use { input ->
                val buffer = ByteArray(64 * 1024)
                while (true) {
                    val count = input.read(buffer)
                    if (count < 0) break
                    digest.update(buffer, 0, count)
                }
            }
            return digest.digest().joinToString("") { "%02x".format(it) } == expected
        }

        // A package migration can keep the same version, but a stale feed must not suggest a downgrade.
        internal fun shouldOffer(remote: String, current: String, websiteOnly: Boolean): Boolean =
            isNewerVersion(remote, current) || (websiteOnly && parseVersionParts(remote).isNotEmpty() &&
                parseVersionParts(remote) == parseVersionParts(current))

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

        private fun parseVersionParts(raw: String): List<Int> {
            val clean = raw.trim().removePrefix("v").removePrefix("V").substringBefore('-')
            if (clean.isEmpty()) return emptyList()
            return clean.split('.').mapNotNull { it.toIntOrNull() }
        }
    }
}
