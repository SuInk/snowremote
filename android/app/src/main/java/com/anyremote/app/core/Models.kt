package com.anyremote.app.core

import androidx.compose.ui.graphics.Color
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.json.Json

// What the Go core sends as JSON (internal/protocol and mobilecore), as far as the app uses it.

val json = Json {
    ignoreUnknownKeys = true
    coerceInputValues = true // Go writes empty lists as null
    explicitNulls = false
}

@Serializable
data class HostInfo(
    @SerialName("host_id") val hostId: String = "",
    val hostname: String = "",
    val os: String = "",
    @SerialName("has_gui") val hasGui: Boolean = false,
    @SerialName("screen_recording_granted") val screenRecordingGranted: Boolean = false,
    @SerialName("accessibility_granted") val accessibilityGranted: Boolean = false,
    @SerialName("screen_locked") val screenLocked: Boolean = false,
    @SerialName("resized_windows") val resizedWindows: Int = 0,
)

@Serializable
data class Rect(val x: Double = 0.0, val y: Double = 0.0, val width: Double = 0.0, val height: Double = 0.0)

@Serializable
data class WindowInfo(
    @SerialName("window_id") val windowId: Long = 0,
    @SerialName("app_id") val appId: String = "",
    @SerialName("app_name") val appName: String = "",
    val title: String = "",
    val bounds: Rect = Rect(),
    @SerialName("original_bounds") val originalBounds: Rect? = null,
    val minimized: Boolean = false,
    val focused: Boolean = false,
    @SerialName("ai_status") val aiStatus: String? = null,
) {
    /// The phone changed its size; it can go back.
    val resized: Boolean get() = originalBounds != null
}

@Serializable
data class AppEntry(
    val id: String = "",
    val name: String = "",
    val subtitle: String = "",
    val category: String = "",
    @SerialName("installed_gui") val installedGui: Boolean = false,
    @SerialName("installed_cli") val installedCli: Boolean = false,
    @SerialName("running_gui") val runningGui: Boolean = false,
    val windows: List<WindowInfo> = emptyList(),
) {
    val isAICoding: Boolean get() = category == "ai_coding"
}

@Serializable
data class TermSession(
    @SerialName("session_id") val sessionId: String = "",
    @SerialName("preset_id") val presetId: String = "",
    val title: String = "",
    val command: String = "",
    val cwd: String = "",
    val running: Boolean = false,
    @SerialName("exit_code") val exitCode: Int = 0,
    @SerialName("ai_status") val aiStatus: String? = null,
)

@Serializable
data class DisplayInfo(
    @SerialName("display_id") val displayId: Long = 0,
    val name: String = "",
    val main: Boolean = false,
    val bounds: Rect = Rect(),
)

@Serializable
data class StateSnapshot(
    val host: HostInfo = HostInfo(),
    val apps: List<AppEntry> = emptyList(),
    val sessions: List<TermSession> = emptyList(),
    val displays: List<DisplayInfo> = emptyList(),
)

@Serializable
data class ConnectionState(
    val phase: String = PHASE_IDLE,
    val endpoint: String = "",
    val host: HostInfo = HostInfo(),
    val p2p: Boolean = false,
    @SerialName("error_code") val errorCode: String = "",
    @SerialName("error_message") val errorMessage: String = "",
    @SerialName("approval_code") val approvalCode: String = "",
) {
    val isRelay: Boolean get() = endpoint.contains("/r/")
    val isForwarded: Boolean get() = endpoint.contains("/f/")
    val connected: Boolean get() = phase == PHASE_CONNECTED
    /// Connecting, or waiting at the computer for 允许.
    val connecting: Boolean get() = phase == PHASE_CONNECTING || phase == PHASE_APPROVAL
    val live: Boolean get() = phase == PHASE_CONNECTED || connecting

    companion object {
        const val PHASE_IDLE = "idle"
        const val PHASE_CONNECTING = "connecting"
        /// The computer's person is asked to allow this phone; approvalCode shows on both screens.
        const val PHASE_APPROVAL = "approval"
        const val PHASE_CONNECTED = "connected"
        const val PHASE_FAILED = "failed"
    }
}

@Serializable
data class NearbyHost(
    @SerialName("host_id") val hostId: String = "",
    val name: String = "",
    val endpoint: String = "",
    val source: String = "",
    @SerialName("has_gui") val hasGui: Boolean = false,
    val via: String? = null,
)

/// A computer connected to before, remembered with the addresses that reached it.
@Serializable
data class SavedComputer(
    val hostId: String,
    val name: String,
    val endpoints: String, // comma-separated, raced
    val lastConnected: Long,
)

/// Drops remembered computers that a newer entry replaced: the same computer name at the same
/// address under a new ID means the computer's identity was reset (or a test copy ran), and the old
/// ID will never answer again. An old entry with no usable address left (only a UU tunnel's loopback
/// port) goes the same way. Two different computers that share a name keep their own addresses.
fun collapseReplaced(list: List<SavedComputer>): List<SavedComputer> {
    fun addresses(s: SavedComputer) = s.endpoints.split(",").filter { it.isNotBlank() && !it.startsWith("127.0.0.1:") }.toSet()
    val kept = mutableListOf<SavedComputer>()
    for (s in list.sortedByDescending { it.lastConnected }) {
        val mine = addresses(s)
        if (kept.none { it.name == s.name && (mine.isEmpty() || mine.intersect(addresses(it)).isNotEmpty()) }) kept += s
    }
    return kept
}

/// A computer to list: remembered, found nearby, or both, merged by host ID.
/// A computer of the account's on the built-in gateway (relay.HostStatus).
@Serializable
data class GatewayHost(
    @SerialName("host_id") val hostId: String,
    val hostname: String = "",
    val online: Boolean = false,
)

data class Computer(
    val id: String,
    val name: String,
    val reach: Reach,
    val saved: SavedComputer? = null,
    val nearby: NearbyHost? = null,
    val onAccount: Boolean = false,
) {
    enum class Reach { LAN, TAILSCALE, RELAY, GATEWAY, OFFLINE }

    val reachText: String
        get() = when (reach) {
            Reach.LAN -> "局域网"
            Reach.TAILSCALE -> "Tailscale"
            Reach.RELAY -> nearby?.via?.let { "经 $it 转接" } ?: "经其他电脑转接"
            Reach.GATEWAY -> "经网关"
            Reach.OFFLINE -> "不在线"
        }
}

/// What an AI coding app is doing, plus the phone's own "finished while you weren't looking".
enum class AIStatus(val text: String, val color: Color) {
    WORKING("工作中", Color(0xFF0A84FF)),
    APPROVAL("待确认", Color(0xFFFF9F0A)),
    WAITING("待回复", Color(0xFF30D158)),
    IDLE("空闲", Color(0xFF8E8E93));

    val needsYou: Boolean get() = this == APPROVAL || this == WAITING

    companion object {
        fun of(raw: String?): AIStatus? = when (raw) {
            "working" -> WORKING
            "approval" -> APPROVAL
            "idle" -> IDLE
            else -> null
        }
    }
}

/// Asks for a computer's pairing code, when the computer doesn't know this phone yet.
data class PinPrompt(
    val endpoint: String,
    val hostName: String,
    val message: String,
    val wrong: Boolean,
    val id: Long = System.nanoTime(),
)

/// The window (or whole screen) being shown full screen.
data class StreamTarget(val windowId: Long, val title: String, val appId: String, val bounds: Rect)

/// Pairing codes: 8 letters and digits; spaces and dashes typed along are dropped.
object PairingCode {
    const val LENGTH = 8

    fun normalize(raw: String): String =
        raw.uppercase().filter { it in 'A'..'Z' || it in '0'..'9' }.take(LENGTH)
}
