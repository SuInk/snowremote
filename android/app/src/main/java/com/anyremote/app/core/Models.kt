package com.anyremote.app.core

import mobilecore.Mobilecore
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
    @SerialName("session_disconnected") val sessionDisconnected: Boolean = false,
    /// The computer can unlock its screen with a password from the phone.
    @SerialName("can_unlock") val canUnlock: Boolean = false,
    @SerialName("login_user") val loginUser: String = "",
    @SerialName("resized_windows") val resizedWindows: Int = 0,
    @SerialName("window_voice") val windowVoice: Boolean = false,
    val microphone: Boolean = false,
    @SerialName("privacy_curtain") val privacyCurtain: Boolean = false,
    val skydive: Boolean = false,
    /// It goes between its desktops (Spaces) when asked, and lists its installed apps.
    val spaces: Boolean = false,
    @SerialName("space_count") val spaceCount: Int = 0,
    @SerialName("current_space") val currentSpace: Int = 0,
    @SerialName("space_names") val spaceNames: List<String> = emptyList(),
    @SerialName("app_list") val appList: Boolean = false,
    /// It tells when another window is in front.
    @SerialName("front_window") val frontWindow: Boolean = false,
    /// The window in front when its system lets no mouse or keys through because of it: on Windows,
    /// one that runs as administrator.
    val version: String = "",
    @SerialName("device_group") val deviceGroup: Boolean = false,
    @SerialName("game_input") val gameInput: Boolean = false,
    @SerialName("input_blocked_by") val inputBlockedBy: String = "",
    /// The power actions the computer can do (PowerAction ids).
    val power: List<String> = emptyList(),
    /// How to wake it over its network when it sleeps or is off (远程唤醒).
    val wake: List<WakeTarget> = emptyList(),
) {
    val canStepSpace: Boolean get() = spaces && spaceCount > 1
}

/// One network interface to send Wake-on-LAN packets to (protocol.WakeTarget).
@Serializable
data class WakeTarget(val mac: String = "", val broadcast: String? = null, val wired: Boolean? = null)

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
    /// On a desktop the computer isn't showing now.
    @SerialName("other_space") val otherSpace: Boolean = false,
) {
    /// The phone changed its size; it can go back.
    val resized: Boolean get() = originalBounds != null
}

/// An app the computer can open, running or not.
@Serializable
data class InstalledApp(val id: String = "", val name: String = "")

@Serializable
data class InstalledApps(val apps: List<InstalledApp> = emptyList())

@Serializable
data class AppEntry(
    val id: String = "",
    val name: String = "",
    val subtitle: String = "",
    val category: String = "",
    @SerialName("installed_gui") val installedGui: Boolean = false,
    @SerialName("installed_cli") val installedCli: Boolean = false,
    @SerialName("running_gui") val runningGui: Boolean = false,
    @SerialName("window_voice") val windowVoice: String = "",
    val windows: List<WindowInfo> = emptyList(),
) {
    val isAICoding: Boolean get() = category == "ai_coding"

    val effectiveWindowVoice: String
        get() = when {
            windowVoice.isNotEmpty() -> windowVoice
            id in setOf("claude", "codex", "goose", "opencode") -> "submit"
            isAICoding -> "type"
            else -> ""
        }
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
    val voice: String = "",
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
) {
    /// The app whose window is in front; null from a computer that doesn't tell when that changes.
    val frontApp: AppEntry? get() = if (host.frontWindow) apps.firstOrNull { a -> a.windows.any { it.focused } } else null
}

@Serializable
data class ConnectionState(
    val phase: String = PHASE_IDLE,
    val endpoint: String = "",
    val host: HostInfo = HostInfo(),
    val p2p: Boolean = false,
    @SerialName("error_code") val errorCode: String = "",
    @SerialName("error_detail") val errorDetail: String = "",
    @SerialName("error_message") val errorMessage: String = "",
    @SerialName("update_target") val updateTarget: String = "",
    /// While connected: back from the background, and the computer hasn't answered yet.
    val checking: Boolean = false,
    /// While connecting: the computer is asking its person to let this phone in, showing these digits too.
    @SerialName("approval_code") val approvalCode: String = "",
    /// While connecting: what is being tried now, when the first way didn't work.
    val note: String = "",
    /// "tailnet" when the connection goes through this app's own Tailscale node.
    val route: String = "",
    /// Through the tailnet: "direct" or "derp" (Tailscale's relay, in region tailnetAddr).
    @SerialName("tailnet_path") val tailnetPath: String = "",
    @SerialName("tailnet_addr") val tailnetAddr: String = "",
    @SerialName("tailnet_endpoint") val tailnetEndpoint: String = "",
) {
    val isRelay: Boolean get() = route == "relay" || endpoint.contains("/r/")
    val throughRelay: Boolean get() = !p2p && (isRelay || (route == "tailnet" && tailnetPath == "derp"))

    // A WebRTC path can coexist with relayed signaling.
    fun routeLabel(short: Boolean = false, via: String? = null): String {
        if (p2p) return if (short) "P2P" else "P2P 直连"
        if (isRelay) return "跨网中继"
        if (route == "wireguard") return "WireGuard"
        if (route == "tailnet" && tailnetPath == "derp") {
            return if (short || tailnetAddr.isEmpty()) "Tailscale 中继" else "Tailscale 中继（$tailnetAddr）"
        }
        val host = FoundService.address(endpoint)
        if (route == "tailnet" || ConnectFailure.tailscaleAddress(endpoint) ||
            host.endsWith(".ts.net") || host.startsWith("fd7a:115c:a1e0:")) return "Tailscale"
        if (isForwarded) return via?.let { if (short) "经 $it" else "经 $it 转接" } ?: "经其他电脑转接"
        return if (short) "局域网" else "局域网直连"
    }

    val isForwarded: Boolean get() = endpoint.contains("/f/")
    val connected: Boolean get() = phase == PHASE_CONNECTED
    val connecting: Boolean get() = phase == PHASE_CONNECTING
    /// Connected, and the computer answers.
    val answers: Boolean get() = connected && !checking
    val live: Boolean get() = phase == PHASE_CONNECTED || connecting

    companion object {
        const val PHASE_IDLE = "idle"
        const val PHASE_CONNECTING = "connecting"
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
    @SerialName("upgrade_for_pairing") val upgradeForPairing: Boolean = false,
)

/// What a computer is called here, unless the user named it: what it calls itself now, else what it did
/// when last connected, else what the account has, which is only its name the day it signed in ("Mac",
/// if a network called it that). A host name's .local isn't part of it.
fun computerName(now: String?, last: String?, account: String?): String =
    listOf(now, last.takeIf { it != "电脑" }, account).firstNotNullOfOrNull { it?.removeSuffix(".local")?.ifEmpty { null } } ?: "电脑"

/// A computer connected to before, remembered with the addresses that reached it.
@Serializable
data class SavedComputer(
    val hostId: String,
    val name: String,
    val endpoints: String, // comma-separated, raced
    val lastConnected: Long,
    /// How to wake it (远程唤醒), as it said when last connected.
    val wake: List<WakeTarget> = emptyList(),
    val tailnetEndpoint: String = "",
    val magicDNS: String = "",
    val directHint: String = "",
) {
    // A hint may change the order, never the set of addresses or the expected identity.
    fun preferredEndpoint(candidates: String): String = directHint.takeIf { it in candidates.split(",") }.orEmpty()

    fun noteRoute(s: ConnectionState): SavedComputer {
        if (!s.answers || s.host.hostId != hostId || s.endpoint.isEmpty() || s.endpoint !in endpoints.split(",")) return this
        val direct = when (s.route) {
            "wireguard" -> true
            "tailnet" -> s.tailnetPath == "direct"
            "" -> !s.isRelay && !s.isForwarded && localAddress(FoundService.address(s.endpoint))
            else -> false
        }
        return if (direct) copy(directHint = s.endpoint) else this
    }

    private fun localAddress(host: String): Boolean {
        if (host.endsWith(".local") || host == "localhost" || host == "::1") return true
        if (':' in host) return !host.startsWith("fd7a:115c:a1e0:") &&
            (host.startsWith("fc") || host.startsWith("fd") || host.startsWith("fe80:"))
        val parts = host.split('.').map { it.toIntOrNull() ?: return false }
        if (parts.size != 4 || parts.any { it !in 0..255 }) return false
        val (a, b) = parts
        return a == 10 || a == 127 || (a == 192 && b == 168) || (a == 172 && b in 16..31) || (a == 169 && b == 254)
    }

    // Discovery asks here first. A hint alone doesn't mark a device online or change its dial order.
    val discoveryEndpoints: String get() =
        if (tailnetEndpoint.isBlank() || tailnetEndpoint in endpoints.split(",")) endpoints
        else listOf(endpoints, tailnetEndpoint).filter { it.isNotBlank() }.joinToString(",")
}

/// A computer's own settings on this phone (编辑); null follows what the app uses for all of them.
@Serializable
data class ComputerPrefs(
    /// 连接方式 (ConnectWay).
    val way: String? = null,
    /// Its name on this phone.
    val name: String? = null,
    /// 隐私屏保 while watching its whole desktop.
    val privacy: Boolean? = null,
    /// How its whole desktop fits the phone (PortraitMode).
    val mode: String? = null,
    /// How a single window of it shows (PortraitMode).
    val windowMode: String? = null,
    /// 显示方向: turned a quarter, for an upright phone held sideways.
    val turned: Boolean? = null,
    /// How much its phone-shaped screen has on it (ScreenRoom).
    val room: String? = null,
    /// The size of its screen with 自定义 (ScreenSize).
    val size: String? = null,
    /// 画质 (StreamQuality).
    val quality: String? = null,
    /// Its sound plays on the phone while its picture is watched.
    val sound: Boolean? = null,
    /// 剪贴板同步: text copied on it goes on the phone's clipboard.
    val clipboard: Boolean? = null,
    /// 操作方式 on its whole desktop (ControlMode).
    val controlMode: String? = null,
    /// 摇杆布局 (JoystickAction).
    val joystickAction: String? = null,
    /// 左摇杆按键 (LeftStickKeys).
    val leftStickKeys: String? = null,
    /// 摇杆指针速度 (JoystickSpeed).
    val joystickSpeed: String? = null,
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
data class Computer(
    val id: String,
    val name: String,
    val reach: Reach,
    val saved: SavedComputer? = null,
    val nearby: NearbyHost? = null,
    val onAccount: Boolean = false,
) {
    /// LOOKING: not found yet, and not looked for long enough to call it offline.
    enum class Reach { LAN, TAILSCALE, RELAY, LOOKING, OFFLINE }

    /// Found where it is now.
    val found: Boolean get() = reach != Reach.LOOKING && reach != Reach.OFFLINE

    val reachText: String
        get() = when (reach) {
            Reach.LAN -> "局域网"
            Reach.TAILSCALE -> "Tailscale"
            Reach.RELAY -> if (nearby?.source == "group") "跨网中继" else nearby?.via?.let { "经 $it 转接" } ?: "经其他电脑转接"
            Reach.LOOKING -> "正在查找…"
            Reach.OFFLINE -> "离线"
        }
}

/// Every computer in its place once `id`, dragged in 编辑, is let go in `group`, under `after` (null: first
/// there). The same as the iPhone app's.
fun cardsPlaced(rows: List<Pair<String?, List<String>>>, id: String, group: String?, after: String?): List<Pair<String, String?>> =
    rows.flatMap { (g, all) ->
        val ids = (all - id).toMutableList()
        if (g == group) ids.add(ids.indexOf(after) + 1, id)
        ids.map { it to g }
    }

/// What 删除 does with the computers picked in 编辑: the ones it lets go of, and what it says first.
/// The one connected, and those only found nearby, stay. passwords: the computers with an unlock password
/// saved here, which goes with them. The same as the iPhone app's.
class DeletePlan(picked: List<Computer>, current: String, passwords: Set<String> = emptySet()) {
    val computers = picked.filter { (it.saved != null || it.onAccount) && it.id != current }
    val title = if (computers.isEmpty()) "没有可删除的电脑" else "删除 ${computers.size} 台电脑？"
    val note = if (computers.isEmpty()) "当前已连接或未保存在本机的电脑无法删除。" else (if (computers.any { it.id in passwords }) PASSWORD_TOO else "") +
        (if (computers.any { it.onAccount }) "会同时从当前账号或设备组中移除。" else "删除后下次访问需重新连接。") +
        (picked.size - computers.size).let { if (it > 0) "另有 $it 台处于连接中或未保存在本机，已跳过。" else "" }

    companion object {
        private const val PASSWORD_TOO = "已保存的登录密码也将一并删除。"

        /// What is said before one computer is deleted.
        fun note(c: Computer, password: Boolean) =
            (if (password) PASSWORD_TOO else "") + if (c.onAccount) "会同时从当前账号或设备组中移除。" else "删除后下次访问需重新连接。"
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

/// The window (or whole screen) being shown full screen.
data class StreamTarget(val windowId: Long, val title: String, val appId: String, val bounds: Rect)

/// What was on screen when the app was put away: a window, or a whole display (no app).
@Serializable
data class LastOpen(val hostId: String, val windowId: Long, val appId: String, val at: Long) {
    /// Within half an hour; later the app starts on 电脑 as usual.
    fun recent(now: Long): Boolean = now - at in 0 until 30 * 60_000L

    /// The display it was, else the main one.
    fun display(s: StateSnapshot): DisplayInfo? =
        if (appId.isNotEmpty()) null
        else s.displays.firstOrNull { it.displayId == windowId } ?: s.displays.firstOrNull { it.main } ?: s.displays.firstOrNull()

    /// The window it was, else another one of its app; none if the app was closed since.
    fun window(s: StateSnapshot): WindowInfo? {
        if (appId.isEmpty()) return null
        val all = s.apps.firstOrNull { it.id == appId }?.windows ?: return null
        return all.firstOrNull { it.windowId == windowId } ?: all.firstOrNull { !it.minimized } ?: all.firstOrNull()
    }
}

/// A computer that was tapped and didn't connect, and why.
data class ConnectPrompt(val name: String, val failure: ConnectFailure, val retry: () -> Unit)

/// Why a computer couldn't be connected to: a word or two for its card, and the whole of it for the
/// panel the card opens.
data class ConnectFailure(
    val label: String,
    val reason: String,
    /// What to do about it.
    val tip: String,
    /// Offer pairing guidance for a phone outside a device group.
    val offerSignIn: Boolean = false,
    /// The computer was reached: it isn't offline, whatever the list knows.
    val answered: Boolean = false,
    /// Not reached, and the phone isn't on Tailscale: away from home that is the way there.
    val offerTailscale: Boolean = false,
    /// No reachable endpoint was discovered for this computer: offer direct IP entry.
    val offerManualAddress: Boolean = false,
    /// Nothing the person can surely put right: 反馈 is offered. One that was refused says what to do.
    val offerFeedback: Boolean = false,
    val download: Download? = null,
) {
    enum class Download { DESKTOP, ANDROID }

    companion object {
        private fun missingPrompt() = say(
            "若电脑没有弹出确认窗口，请先解锁电脑，检查是否允许局域网连接，并将电脑端更新到最新版。",
            "If no prompt appears, unlock the computer, check that local requests are allowed and update SnowRemote on the computer.",
        )

        private fun approvalRequired() = ConnectFailure(
            say("需要授权", "Approval required"),
            say("请登录同一账号，或在同一局域网内重新连接并在电脑上点「允许」。", "Sign in to the same account, or reconnect on the same local network and click Allow on the computer."),
            missingPrompt(), offerSignIn = true, answered = true, download = Download.DESKTOP,
        )

        private fun denied(detail: String, message: String): ConnectFailure = when (detail) {
            Mobilecore.ErrDetailVerifyFailed -> ConnectFailure(
                say("连接校验失败", "Verification failed"),
                say("无法验证本次连接，已停止连接。", "The connection could not be verified and was stopped."),
                say("请确认电脑和本机上的 SnowRemote 都已更新，再重新连接。", "Check that SnowRemote is up to date on both devices, then reconnect."),
                answered = true, download = Download.DESKTOP,
            )
            Mobilecore.ErrDetailApprovalRequired -> approvalRequired()
            Mobilecore.ErrDetailApprovalTimeout -> ConnectFailure(
                say("授权超时", "Approval timed out"),
                say("电脑未在规定时间内确认连接。请重新连接并在电脑上点「允许」。", "No one approved the request in time. Reconnect and click Allow on the computer."),
                missingPrompt(), answered = true, download = Download.DESKTOP,
            )
            else -> ConnectFailure(
                say("连接失败", "Connection failed"), message,
                say("登录同一账号后可直接连接；若使用局域网弹窗确认，请等待 30 秒后点「重新连接」。", "Sign in to the same account to connect directly, or wait 30 seconds before trying again."),
                offerSignIn = true, answered = true,
            )
        }

        fun of(s: ConnectionState, signedOut: Boolean, onTailscale: Boolean = false): ConnectFailure = when (s.errorCode) {
            Mobilecore.ErrCodeUpgradeRequired -> {
                if (s.updateTarget != "client") {
                    ConnectFailure(
                        say("请更新电脑端", "Update desktop app"),
                        say("请在这台电脑上安装最新版 SnowRemote，然后重新连接。", "Install the latest SnowRemote on this computer, then reconnect."),
                        say("在电脑上访问 snowremote.com 下载，无需删除已保存的设备。", "Visit snowremote.com on the computer. You can keep your saved devices."),
                        answered = true, download = Download.DESKTOP,
                    )
                } else {
                    ConnectFailure(
                        say("请更新本机", "Update this device"),
                        say("请在本机更新 SnowRemote，然后重新连接。", "Update SnowRemote on this device, then reconnect."),
                        say("可在「设置」中检查更新。", "Check for updates in Settings."),
                        answered = true, download = Download.ANDROID,
                    )
                }
            }
            Mobilecore.ErrCodeHostDisconnected -> ConnectFailure(
                say("已断开", "Disconnected"), say("对方电脑已断开连接。", "The remote computer ended the connection."), "", answered = true,
            )
            Mobilecore.ErrCodeNotOnAccount -> approvalRequired()
            Mobilecore.ErrCodeWrongHost -> ConnectFailure(
                say("主机身份不匹配", "Host identity mismatch"), say("该地址响应的设备与目标电脑身份不符，已中止连接。", "A different computer responded at this address. Connection stopped."),
                say("若该电脑近期重装过系统或客户端，请将其移除后重新添加。", "If SnowRemote was reinstalled on that computer, remove it here and add it again."),
                offerFeedback = true,
            )
            Mobilecore.ErrCodeDenied -> denied(s.errorDetail, s.errorMessage)
            Mobilecore.ErrCodeSelf -> ConnectFailure(say("连接失败", "Connection failed"), say(s.errorMessage, "Cannot connect to this device itself."), "")
            else -> {
                val reachedHost = s.errorDetail == Mobilecore.ErrDetailAppNotRunning
                if (s.errorCode == Mobilecore.ErrCodeNetwork && s.endpoint.isEmpty()) {
                    ConnectFailure(
                        say("未找到可用地址", "No reachable address"),
                        say("这台电脑可能未打开 SnowRemote，或与手机不在同一网络。", "This computer may not have SnowRemote open, or is on another network."),
                        if (onTailscale) {
                            say("SnowRemote 账号不含中继功能：跨网请确认电脑端也已启用同一「内置 Tailscale」；若使用系统 Tailscale 等其他组网，可点下方直接输入电脑 IP 连接。",
                                "SnowRemote accounts have no relay: make sure built-in Tailscale is enabled on the computer too, or enter its IP below if using system Tailscale / another VPN.")
                        } else {
                            say("SnowRemote 账号不含中继功能：跨网请在两端启用同一「内置 Tailscale」；若使用系统 Tailscale 等其他组网，可点下方直接输入电脑 IP 连接。",
                                "SnowRemote accounts have no relay: enable built-in Tailscale on both devices across networks, or enter its IP below if using system Tailscale / another VPN.")
                        },
                        offerSignIn = signedOut, offerTailscale = !onTailscale, offerManualAddress = true, offerFeedback = true,
                    )
                } else if (signedOut && !reachedHost) {
                    ConnectFailure(
                        label = say("连接失败", "Connection failed"),
                        reason = say("当前网络无法连接电脑。", "The computer is unreachable."),
                        tip = say("请检查电脑是否在线、SnowRemote 是否正在运行，以及两端网络是否互通。", "Check that the computer is online, SnowRemote is running and both devices can reach each other."),
                        offerSignIn = true,
                        offerTailscale = !onTailscale,
                        offerFeedback = true,
                    )
                } else {
                    ConnectFailure(
                        say("连接失败", "Connection failed"), say(s.errorMessage, "Could not reach the computer."),
                        say("请确认电脑已开机并运行 SnowRemote；跨网请开启内置 Tailscale 或处于同一网络。", "Check that the computer is on and running SnowRemote. Across networks, enable built-in Tailscale or join the same network."),
                        offerSignIn = signedOut,
                        offerTailscale = !onTailscale,
                        offerFeedback = true,
                    )
                }
            }
        }

        /// A Tailscale address (100.64.0.0/10), as the Tailscale app's.
        fun tailscaleAddress(endpoint: String): Boolean {
            val parts = endpoint.substringAfter("://").substringBefore('/').substringBefore(':').split('.').mapNotNull { it.toIntOrNull() }
            return parts.size == 4 && parts[0] == 100 && parts[1] in 64..127
        }
    }
}
