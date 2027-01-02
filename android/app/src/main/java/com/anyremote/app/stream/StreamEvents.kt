package com.anyremote.app.stream

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.anyremote.app.core.AppModel
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json
import kotlinx.serialization.json.boolean
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.long
import mobilecore.Mobilecore
import java.util.WeakHashMap

/// How the picture is doing: what the computer sent in the last second.
@Serializable
data class StreamStats(
    val fps: Double = 0.0,
    @SerialName("kb_per_frame") val kbPerFrame: Double = 0.0,
    @SerialName("delivery_ms") val deliveryMs: Double = 0.0,
    val width: Int = 0,
    val height: Int = 0,
    val direct: Boolean = false,
    // Older computers send fewer of these.
    val via: String = "",
    @SerialName("media_rtt_ms") val mediaRttMs: Int? = null,
    /// From a picture taken to here, not yet decoded; and what came a second.
    @SerialName("response_ms") val responseMs: Double? = null,
    @SerialName("frame_ms") val frameMs: Double = 0.0,
    @SerialName("recv_fps") val recvFps: Double = 0.0,
    @SerialName("recv_kbps") val recvKBps: Double = 0.0,
    @SerialName("loss_pct") val lossPct: Double? = null,
    val codec: String = "",
    val encoder: String = "",
    @SerialName("encoder_is") val encoderIs: String = "",
    val capture: String = "",
    @SerialName("app_version") val appVersion: String = "",
    val system: String = "",
    @SerialName("client_ip") val clientIp: String = "",
    @SerialName("host_ip") val hostIp: String = "",
    val route: String = "",
    val sealed: Boolean = false,
)

/// The remote screen's share of the core's news: the picture's stats, clicks into text boxes, and
/// each computer's last whole-screen still for the computers list.
class StreamEvents private constructor(private val model: AppModel) {
    var stats by mutableStateOf<StreamStats?>(null)
    /// Nothing came in the last second: the picture doesn't move.
    var still by mutableStateOf(false)
        private set
    /// A click landed in a text box: which window, and a count that changes each time.
    var textBoxClicked by mutableStateOf(0L to 0)
        private set
    /// What the computer's mouse pointer looks like now; null when it doesn't say (an older one).
    var pointerVisible by mutableStateOf(false)
        private set
    var pointerPicture by mutableStateOf<PointerPicture?>(null)
        private set

    /// On another computer: the last one's pointer isn't its.
    fun dropPointer() { pointerPicture = null; pointerVisible = false }

    val screenStills = mutableStateMapOf<String, Bitmap>()
    /** Each computer's desktop picture from when it was last connected: the computers list's pictures. */
    val wallpapers = mutableStateMapOf<String, Bitmap>()

    init {
        model.onEvent(Mobilecore.EventStreamStats) { payload ->
            // A still picture sends nothing: keep showing the last second that had frames.
            val st = runCatching { lenient.decodeFromString(StreamStats.serializer(), payload) }.getOrNull()
            if (st != null) {
                still = st.fps <= 0
                if (!still) stats = st
                else stats = stats?.copy(responseMs = st.responseMs, mediaRttMs = st.mediaRttMs.takeIf { stats?.via == st.via })
            }
        }
        model.onEvent(Mobilecore.EventTextFocus) { payload ->
            val o = runCatching { lenient.parseToJsonElement(payload).jsonObject }.getOrNull() ?: return@onEvent
            val editable = runCatching { o["editable"]?.jsonPrimitive?.boolean }.getOrNull() ?: false
            val id = runCatching { o["window_id"]?.jsonPrimitive?.long }.getOrNull() ?: return@onEvent
            if (editable) textBoxClicked = id to textBoxClicked.second + 1
        }
        model.onEvent(Mobilecore.EventPointerShape) { payload ->
            val hidden = runCatching { lenient.parseToJsonElement(payload).jsonObject["hidden"]?.jsonPrimitive?.boolean }.getOrNull()
            if (hidden != true) pointerPicture = PointerPicture.of(payload)
            pointerVisible = hidden != true && pointerPicture != null
        }
        model.onEvent(Mobilecore.EventThumbnail) { payload ->
            val o = runCatching { lenient.parseToJsonElement(payload).jsonObject }.getOrNull() ?: return@onEvent
            val id = runCatching { o["window_id"]?.jsonPrimitive?.long }.getOrNull() ?: return@onEvent
            val path = o["path"]?.jsonPrimitive?.content ?: return@onEvent
            val host = model.connection.host.hostId
            if (id == com.anyremote.app.core.WALLPAPER_ID && host.isNotEmpty()) {
                BitmapFactory.decodeFile(path)?.let { wallpapers[host] = it }
            } else if (id and 0x8000_0000L != 0L && host.isNotEmpty()) {
                BitmapFactory.decodeFile(path)?.let { screenStills[host] = it }
            }
        }
    }

    /// A computer's picture in the computers list: its desktop picture, or, when it sends none, its screen.
    fun cardPicture(hostId: String): Bitmap? = wallpapers[hostId] ?: screenStills[hostId]

    /// The computer's desktop picture and last whole-screen still, loaded from disk the first time they're asked for.
    fun loadStill(hostId: String) {
        if (hostId.isEmpty()) return
        val core = model.core ?: return
        if (!screenStills.containsKey(hostId)) {
            val path = core.screenStillPath(hostId)
            if (path.isNotEmpty()) BitmapFactory.decodeFile(path)?.let { screenStills[hostId] = it }
        }
        if (!wallpapers.containsKey(hostId)) {
            val path = core.wallpaperPath(hostId)
            if (path.isNotEmpty()) BitmapFactory.decodeFile(path)?.let { wallpapers[hostId] = it }
        }
    }

    companion object {
        private val lenient = Json { ignoreUnknownKeys = true; coerceInputValues = true }
        private val all = WeakHashMap<AppModel, StreamEvents>()
        fun of(model: AppModel): StreamEvents = all.getOrPut(model) { StreamEvents(model) }
    }
}

val AppModel.streamEvents: StreamEvents get() = StreamEvents.of(this)
