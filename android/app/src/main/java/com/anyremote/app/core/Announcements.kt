package com.anyremote.app.core

import android.content.SharedPreferences
import android.net.Uri
import java.security.SecureRandom
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import java.net.HttpURLConnection
import java.net.URL

/// What whoever runs the account service tells everyone (internal/account/announcements.go).
@Serializable
data class Announcement(
    val id: String,
    val title: String = "",
    /// The words alone. blocks has them with their looks; null from a service from before Markdown.
    val body: String = "",
    val blocks: List<AnnouncementBlock>? = null,
    val link: String = "",
    /// Unix seconds; 0: until deleted.
    @SerialName("created_at") val createdAt: Long = 0,
    @SerialName("is_reply") val isReply: Boolean = false,
    @SerialName("expires_at") val expiresAt: Long = 0,
)

/// A piece of the body, which the service reads from Markdown (internal/account/announcemd.go).
@Serializable
data class AnnouncementBlock(
    val kind: String, // text, heading, code, image or rule; others are skipped
    val level: Int = 0,
    val indent: Int = 0,
    val marker: String = "",
    val quote: Boolean = false,
    val runs: List<AnnouncementRun> = emptyList(),
    val text: String = "",
    val url: String = "",
)

@Serializable
data class AnnouncementRun(
    val text: String,
    val bold: Boolean = false,
    val italic: Boolean = false,
    val strike: Boolean = false,
    val code: Boolean = false,
    val url: String = "",
)

@Serializable
data class AnnouncementList(val announcements: List<Announcement> = emptyList())

/// The newest of list (newest first) neither closed nor over.
fun shownAnnouncement(
    list: List<Announcement>, closed: List<String>, nowSeconds: Long,
    announcements: Boolean = true, replies: Boolean = true,
): Announcement? = list.firstOrNull {
    (if (it.isReply) replies else announcements) && it.id !in closed && (it.expiresAt == 0L || it.expiresAt > nowSeconds)
}

/// Fetches the announcements while the app is in front, and remembers those closed. No sign-in is needed.
class AnnouncementsModel(private val prefs: SharedPreferences, private val scope: CoroutineScope) {
    var shown by mutableStateOf<Announcement?>(null)
        private set
    var list by mutableStateOf(emptyList<Announcement>())
        private set
    var failed by mutableStateOf(false)
        private set
    var read by mutableStateOf(prefs.getString("closedAnnouncements", null).orEmpty().split(",").filter(String::isNotEmpty))
        private set
    var announceAlerts by mutableStateOf(prefs.getBoolean("notifyAnnouncements", true))
        private set
    var replyAlerts by mutableStateOf(prefs.getBoolean("notifyFeedbackReplies", true))
        private set

    fun setAlerts(announcements: Boolean = announceAlerts, replies: Boolean = replyAlerts) {
        announceAlerts = announcements
        replyAlerts = replies
        prefs.edit().putBoolean("notifyAnnouncements", announcements).putBoolean("notifyFeedbackReplies", replies).apply()
        update()
    }

    val unread get() = list.count { it.id !in read }
    private var current: String? = null
    private var generation = 0

    fun feedbackToken(identity: String): String? {
        if (identity == "user.") return null
        val key = "feedback-inbox.$identity"
        if (prefs.contains(key)) return SessionVault.load(prefs, key)
        val token = ByteArray(32).also { SecureRandom().nextBytes(it) }.joinToString("") { "%02x".format(it) }
        return token.takeIf { SessionVault.save(prefs, it, key) }
    }

    fun refresh(identity: String, version: String, features: List<String>) {
        if (identity != current) {
            current = identity
            list = emptyList()
        }
        update()
        val serial = ++generation
        val url = Uri.parse("$ACCOUNT_SERVICE/v1/announcements").buildUpon()
            .appendQueryParameter("platform", "android").appendQueryParameter("inbox", "1")
            .appendQueryParameter("version", version).appendQueryParameter("features", features.joinToString(",")).build().toString()
        scope.launch {
            val answer = withContext(Dispatchers.IO) { runCatching {
                val key = "feedback-inbox.$identity"
                val token = if (prefs.contains(key)) checkNotNull(SessionVault.load(prefs, key)) else null
                fetch(url, token)
            } }
            if (serial != generation) return@launch
            failed = answer.isFailure
            answer.onSuccess { list = it; update() }
        }
    }

    fun close(a: Announcement) = markRead(listOf(a.id))
    fun markAllRead() = markRead(list.map { it.id })

    private fun markRead(ids: List<String>) {
        read = (read.filterNot { it in ids } + ids).takeLast(500)
        prefs.edit().putString("closedAnnouncements", read.joinToString(",")).apply()
        update()
    }

    private fun fetch(url: String, token: String?): List<Announcement> {
        val c = URL(url).openConnection() as HttpURLConnection
        try {
            c.connectTimeout = 20_000
            c.readTimeout = 20_000
            c.instanceFollowRedirects = false
            c.useCaches = false
            if (token != null) c.setRequestProperty("Authorization", "Bearer $token")
            check(c.responseCode == 200) { "HTTP ${c.responseCode}" }
            return json.decodeFromString(AnnouncementList.serializer(), c.inputStream.bufferedReader().use { it.readText() }).announcements
        } finally {
            c.disconnect()
        }
    }

    private fun update() {
        val now = System.currentTimeMillis() / 1000
        list = list.filter { it.expiresAt == 0L || it.expiresAt > now }
        shown = shownAnnouncement(list, read, now, announceAlerts, replyAlerts)
    }
}
