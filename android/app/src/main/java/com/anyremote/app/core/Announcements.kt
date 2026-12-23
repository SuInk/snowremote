package com.anyremote.app.core

import android.content.SharedPreferences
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
    val body: String = "",
    val link: String = "",
    /// Unix seconds; 0: until deleted.
    @SerialName("expires_at") val expiresAt: Long = 0,
)

@Serializable
data class AnnouncementList(val announcements: List<Announcement> = emptyList())

/// The newest of list (newest first) neither closed nor over.
fun shownAnnouncement(list: List<Announcement>, closed: List<String>, nowSeconds: Long): Announcement? =
    list.firstOrNull { it.id !in closed && (it.expiresAt == 0L || it.expiresAt > nowSeconds) }

/// Fetches the announcements while the app is in front, and remembers those closed. No sign-in is needed.
class AnnouncementsModel(private val prefs: SharedPreferences, private val scope: CoroutineScope) {
    var shown by mutableStateOf<Announcement?>(null)
        private set
    private var list = emptyList<Announcement>()
    private var fetchedAt = 0L
    private var fetching = false

    /// Asked each time the app comes to the front; it looks at most every 10 minutes.
    fun refresh() {
        update()
        val now = System.currentTimeMillis()
        if (fetching || fetchedAt > 0 && now - fetchedAt in 0 until 600_000L) return
        fetching = true
        scope.launch {
            withContext(Dispatchers.IO) { runCatching(::fetch) }.onSuccess { // offline: tried again next time
                fetchedAt = System.currentTimeMillis()
                list = it
                update()
            }
            fetching = false
        }
    }

    fun close(a: Announcement) {
        prefs.edit().putString(KEY, (closed() + a.id).takeLast(200).joinToString(",")).apply()
        update()
    }

    private fun fetch(): List<Announcement> {
        val c = URL("$ACCOUNT_SERVICE/v1/announcements?platform=android").openConnection() as HttpURLConnection
        try {
            c.connectTimeout = 20_000
            c.readTimeout = 20_000
            check(c.responseCode == 200) { "HTTP ${c.responseCode}" }
            return json.decodeFromString(AnnouncementList.serializer(), c.inputStream.bufferedReader().readText()).announcements
        } finally {
            c.disconnect()
        }
    }

    private fun closed(): List<String> = prefs.getString(KEY, "").orEmpty().split(",").filter { it.isNotEmpty() }

    private fun update() { shown = shownAnnouncement(list, closed(), System.currentTimeMillis() / 1000) }

    private companion object { const val KEY = "closedAnnouncements" }
}
