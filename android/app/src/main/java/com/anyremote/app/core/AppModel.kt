package com.anyremote.app.core

import android.app.Application
import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.net.wifi.WifiManager
import android.os.Build
import android.os.Handler
import android.os.Looper
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.json.int
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.long
import mobilecore.Core
import mobilecore.Listener
import mobilecore.Mobilecore
import java.io.File

/// The app's state: the connection to one computer, what it has open, and the computers to pick
/// from. The Go core does the work; this keeps what the screens show, on the main thread.
class AppModel(app: Application) : AndroidViewModel(app) {
    enum class Tab { WINDOWS, TERMINALS, DEVICES, SETTINGS }

    var tab by mutableStateOf(Tab.DEVICES)
    var connection by mutableStateOf(ConnectionState())
        private set
    var snapshot by mutableStateOf<StateSnapshot?>(null)
        private set
    var rttMs by mutableStateOf<Int?>(null)
        private set
    var nearby by mutableStateOf<List<NearbyHost>>(emptyList())
        private set
    var saved by mutableStateOf<List<SavedComputer>>(emptyList())
        private set
    var pinPrompt by mutableStateOf<PinPrompt?>(null)
    var alert by mutableStateOf<String?>(null)
    var streaming by mutableStateOf<StreamTarget?>(null)

    val icons = mutableStateMapOf<String, Bitmap>()
    val thumbnails = mutableStateMapOf<Long, Bitmap>()

    /// Finished while you weren't looking: "w:<window>" or "t:<session>", until opened.
    private var unseen by mutableStateOf<Set<String>>(emptySet())
    private var lastAIStatus = mapOf<String, String>()

    val core: Core?
    val account: AccountModel
    /// Servers reached over SSH, beside the computers.
    val ssh: SshModel
    private val main = Handler(Looper.getMainLooper())
    private val prefs = app.getSharedPreferences("anyremote", Context.MODE_PRIVATE)
    private var pendingEndpoints = ""
    private var active = false
    private var reconnectHostId = ""
    private var reconnectTries = 0
    private var reconnectJob: Job? = null
    private var thumbnailsAskedAt = 0L
    private var multicast: WifiManager.MulticastLock? = null

    init {
        val dir = File(app.filesDir, "anyremote").apply { mkdirs() }
        val listener = object : Listener {
            override fun onEvent(kind: String, payload: String) {
                main.post { handle(kind, payload) }
            }
        }
        core = try {
            Mobilecore.newCore(dir.path, deviceName(), listener)
        } catch (e: Exception) {
            alert = "启动失败：${e.message ?: "无法创建本机身份"}"
            null
        }
        account = AccountModel(core, prefs, viewModelScope)
        ssh = SshModel(core, viewModelScope)
        prefs.getString("savedComputers", null)?.let {
            val list = runCatching { json.decodeFromString(ListSerializer(SavedComputer.serializer()), it) }.getOrDefault(emptyList())
            saved = collapseReplaced(list)
            if (saved.size != list.size) persistSaved()
        }
    }

    val deviceId: String get() = core?.deviceID() ?: ""

    private fun deviceName(): String {
        val model = Build.MODEL ?: ""
        val maker = Build.MANUFACTURER ?: ""
        return if (model.startsWith(maker, ignoreCase = true)) model else "$maker $model".trim().ifEmpty { "Android" }
    }

    // region Lifecycle

    /// Starts looking for computers and reconnects to the last one, at launch and on coming back.
    fun becameActive() {
        active = true
        account.becameActive()
        startDiscovery()
        when (connection.phase) {
            ConnectionState.PHASE_CONNECTED, ConnectionState.PHASE_CONNECTING, ConnectionState.PHASE_APPROVAL -> return
            ConnectionState.PHASE_FAILED -> if (connection.errorCode != Mobilecore.ErrCodeLost && reconnectTries == 0) return
        }
        if (reconnectTries > 0 && reconnectHostId.isNotEmpty()) {
            reconnectJob?.cancel()
            reconnectJob = null
            redial(reconnectHostId)
        } else {
            saved.maxByOrNull { it.lastConnected }?.let { connect(it.endpoints, "") }
        }
    }

    fun wentToBackground() {
        active = false
        account.wentToBackground()
        reconnectJob?.cancel()
        reconnectJob = null
        core?.stopDiscovery()
        multicast?.let { if (it.isHeld) it.release() }
        if ((snapshot?.host?.resizedWindows ?: 0) > 0) core?.restoreWindow(0)
    }

    private fun startDiscovery() {
        if (multicast == null) {
            val wifi = getApplication<Application>().getSystemService(Context.WIFI_SERVICE) as? WifiManager
            multicast = wifi?.createMulticastLock("anyremote")?.apply { setReferenceCounted(false) }
        }
        runCatching { multicast?.acquire() }
        core?.startDiscovery()
    }

    // endregion

    // region Events

    private fun handle(kind: String, payload: String) {
        when (kind) {
            Mobilecore.EventAccountSession -> account.onSession(payload)
            Mobilecore.EventState -> {
                val s = runCatching { json.decodeFromString(ConnectionState.serializer(), payload) }.getOrNull() ?: return
                val was = connection.phase
                connection = s
                when (s.phase) {
                    ConnectionState.PHASE_CONNECTED -> {
                        remember(s)
                        val reconnected = reconnectTries > 0 && s.host.hostId == reconnectHostId
                        stopReconnecting()
                        if (was != ConnectionState.PHASE_CONNECTED && !reconnected) {
                            // Picked from 设备 (or 设置): on to its windows.
                            if (tab == Tab.SETTINGS || tab == Tab.DEVICES) tab = Tab.WINDOWS
                        }
                    }
                    ConnectionState.PHASE_FAILED -> {
                        when {
                            s.errorCode == Mobilecore.ErrCodeLost -> {
                                reconnectHostId = s.host.hostId
                                scheduleReconnect()
                            }
                            reconnectTries > 0 && s.errorCode == Mobilecore.ErrCodeNetwork -> scheduleReconnect()
                            else -> stopReconnecting()
                        }
                        icons.clear()
                        thumbnails.clear()
                        if (s.errorCode == Mobilecore.ErrCodePINRequired || s.errorCode == Mobilecore.ErrCodePINWrong) {
                            pinPrompt = PinPrompt(
                                endpoint = s.endpoint, hostName = s.host.hostname, message = s.errorMessage,
                                wrong = s.errorCode == Mobilecore.ErrCodePINWrong,
                            )
                        } else if (s.errorCode == Mobilecore.ErrCodeDenied) {
                            // Refused at the computer, or nobody answered: the code still works.
                            pinPrompt = PinPrompt(
                                endpoint = s.endpoint, hostName = s.host.hostname,
                                message = s.errorMessage + "。也可以输入电脑上的配对码。", wrong = true,
                            )
                        }
                        snapshot = null
                        rttMs = null
                    }
                    ConnectionState.PHASE_IDLE -> {
                        snapshot = null
                        rttMs = null
                    }
                }
            }
            Mobilecore.EventSnapshot -> {
                val s = runCatching { json.decodeFromString(StateSnapshot.serializer(), payload) }.getOrNull() ?: return
                noteAIStatus(s)
                snapshot = s
                loadIcons(s)
                loadThumbnails(s)
            }
            Mobilecore.EventAppIcon -> {
                val o = runCatching { json.parseToJsonElement(payload).jsonObject }.getOrNull() ?: return
                val id = o["app_id"]?.jsonPrimitive?.content ?: return
                val path = o["path"]?.jsonPrimitive?.content ?: return
                BitmapFactory.decodeFile(path)?.let { icons[id] = it }
            }
            Mobilecore.EventThumbnail -> {
                val o = runCatching { json.parseToJsonElement(payload).jsonObject }.getOrNull() ?: return
                val id = o["window_id"]?.jsonPrimitive?.long ?: return
                val path = o["path"]?.jsonPrimitive?.content ?: return
                BitmapFactory.decodeFile(path)?.let { thumbnails[id] = it }
            }
            Mobilecore.EventRTT -> {
                rttMs = runCatching { json.parseToJsonElement(payload).jsonObject["ms"]?.jsonPrimitive?.int }.getOrNull()
            }
            Mobilecore.EventNearby -> {
                val list = runCatching { json.decodeFromString(ListSerializer(NearbyHost.serializer()), payload) }.getOrNull() ?: return
                val me = deviceId
                nearby = list.filter { it.hostId != me }.sortedBy { it.name }
            }
        }
    }

    /// How the connection gets there.
    fun route(short: Boolean = false): String {
        val c = connection
        return when {
            c.p2p -> if (short) "P2P" else "P2P 直连"
            c.isRelay -> "经网关"
            c.isForwarded -> {
                val via = nearby.firstOrNull { it.hostId == c.host.hostId && it.source == "relay" }?.via
                via?.let { if (short) "经 $it" else "经 $it 转接" } ?: "经其他电脑转接"
            }
            else -> if (short) "局域网" else "局域网直连"
        }
    }

    // endregion

    // region AI status

    private fun noteAIStatus(s: StateSnapshot) {
        val now = mutableMapOf<String, String>()
        s.apps.flatMap { it.windows }.forEach { w -> w.aiStatus?.let { now["w:${w.windowId}"] = it } }
        s.sessions.forEach { t -> t.aiStatus?.let { now["t:${t.sessionId}"] = it } }
        val open = streaming?.let { "w:${it.windowId}" }
        val next = unseen.toMutableSet()
        for ((key, st) in now) {
            if (st == "working" || st == "approval") next.remove(key)
            else if (lastAIStatus[key] == "working" && key != open) next.add(key)
        }
        unseen = next.filter { now.containsKey(it) }.toSet()
        lastAIStatus = now
    }

    fun status(w: WindowInfo): AIStatus? {
        val st = AIStatus.of(w.aiStatus) ?: return null
        return if (st == AIStatus.IDLE && "w:${w.windowId}" in unseen) AIStatus.WAITING else st
    }

    fun status(t: TermSession): AIStatus? {
        val st = AIStatus.of(t.aiStatus) ?: return null
        return if (st == AIStatus.IDLE && "t:${t.sessionId}" in unseen) AIStatus.WAITING else st
    }

    val windowsNeedingYou: Int
        get() = snapshot?.apps?.flatMap { it.windows }?.count { status(it)?.needsYou == true } ?: 0

    val terminalsNeedingYou: Int
        get() = snapshot?.sessions?.count { status(it)?.needsYou == true } ?: 0

    // endregion

    // region Connecting

    fun connect(endpoints: String, pin: String) {
        stopReconnecting()
        pendingEndpoints = endpoints
        core?.connect(endpoints, pin)
    }

    /// Switching computers from the panel: the one already connected (or connecting) is skipped;
    /// after a failure tapping it again tries again.
    fun switchTo(c: Computer) {
        if (connection.live && c.id == connection.host.hostId) {
            tab = Tab.WINDOWS
            return
        }
        streaming = null
        connect(endpoints(c), "")
    }

    /// Why the last try failed, when it was this computer it tried.
    fun failure(c: Computer): String? {
        val s = connection
        if (s.phase != ConnectionState.PHASE_FAILED || s.errorMessage.isEmpty() || s.errorCode == "pin_required" || s.errorCode == "denied") return null
        val tried = (s.host.hostId.isNotEmpty() && s.host.hostId == c.id) ||
            (s.endpoint.isNotEmpty() && s.endpoint in endpoints(c).split(","))
        return if (tried) s.errorMessage else null
    }

    private fun endpoints(c: Computer): String {
        val eps = mutableListOf<String>()
        c.nearby?.endpoint?.split(",")?.filter { it.isNotBlank() }?.let { eps.addAll(it) }
        c.saved?.endpoints?.split(",")?.forEach { if (it.isNotBlank() && it !in eps) eps.add(it) }
        // The account's computers, last: through the built-in gateway, from any network.
        if (c.onAccount || account.gatewayHosts.containsKey(c.id)) {
            val gw = Mobilecore.relayEndpoint(Mobilecore.DefaultGateway, c.id)
            if (gw !in eps) eps.add(gw)
        }
        return eps.joinToString(",")
    }

    /// Connects with a pairing link (a QR code or a deep link). False when text isn't one.
    fun connectLink(link: String): Boolean {
        val core = core ?: return false
        if (!Mobilecore.isPairingLink(link)) return false
        pendingEndpoints = Mobilecore.linkEndpoints(link)
        return core.connectLink(link)
    }

    /// An address typed by hand: "192.168.1.5" or "192.168.1.5:7890".
    fun connectAddress(address: String): Boolean {
        val a = address.trim()
        if (a.isEmpty()) return false
        if (connectLink(a)) return true
        val ep = if (a.contains("://") || Regex(":\\d+$").containsMatchIn(a)) a else "$a:7890"
        connect(ep, "")
        return true
    }

    fun submitPin(pin: String, prompt: PinPrompt) {
        pinPrompt = null
        connect(pendingEndpoints.ifEmpty { prompt.endpoint }, pin)
    }

    fun disconnect() {
        stopReconnecting()
        core?.disconnect()
    }

    /// Stops waiting for 允许 at the computer and asks for its pairing code instead.
    fun usePairingCode() {
        val s = connection
        val eps = pendingEndpoints.ifEmpty { s.endpoint }
        disconnect()
        pinPrompt = PinPrompt(endpoint = eps, hostName = s.host.hostname, message = "输入电脑上「本机被控」页显示的配对码。", wrong = false)
    }

    private fun scheduleReconnect() {
        if (!active || reconnectHostId.isEmpty() || reconnectJob != null) return
        val delays = listOf(0.5, 1.0, 2.0, 3.0, 5.0, 8.0)
        val wait = delays.getOrElse(reconnectTries) { 10.0 }
        reconnectTries++
        val hostId = reconnectHostId
        reconnectJob = viewModelScope.launch {
            delay((wait * 1000).toLong())
            reconnectJob = null
            if (active && connection.phase == ConnectionState.PHASE_FAILED && reconnectHostId == hostId) redial(hostId)
        }
    }

    private fun redial(hostId: String) {
        val all = computers.let { it.first + it.second }
        all.firstOrNull { it.id == hostId }?.let { pendingEndpoints = endpoints(it) }
            ?: saved.firstOrNull { it.hostId == hostId }?.let { pendingEndpoints = it.endpoints }
        if (pendingEndpoints.isNotEmpty()) core?.connect(pendingEndpoints, "")
    }

    private fun stopReconnecting() {
        reconnectJob?.cancel()
        reconnectJob = null
        reconnectTries = 0
        reconnectHostId = ""
    }

    // endregion

    // region What the computer has open

    fun refreshState() = core?.refreshState()

    fun launchApp(app: AppEntry) {
        core?.launchApp(app.id)
        refreshSoon()
    }

    fun focus(w: WindowInfo) {
        core?.focusWindow(w.windowId)
        refreshSoon()
    }

    fun resize(windowId: Long, width: Double, height: Double) {
        core?.resizeWindow(windowId, width, height)
        refreshSoon()
    }

    /// The window as the computer last reported it (its size changes with reflow).
    fun liveWindow(id: Long): WindowInfo? = snapshot?.apps?.firstNotNullOfOrNull { a -> a.windows.firstOrNull { it.windowId == id } }

    fun restoreWindow(id: Long) {
        core?.restoreWindow(id)
        refreshSoon()
    }

    fun restore(w: WindowInfo?) {
        core?.restoreWindow(w?.windowId ?: 0)
        refreshSoon()
    }

    fun open(w: WindowInfo) {
        unseen = unseen - "w:${w.windowId}"
        streaming = StreamTarget(w.windowId, w.title.ifEmpty { w.appName }, w.appId, w.bounds)
    }

    fun open(d: DisplayInfo) {
        streaming = StreamTarget(d.displayId, d.name.ifEmpty { "整个桌面" }, "", d.bounds)
    }

    fun createTerminal(preset: String, title: String) = core?.createTerminal(preset, title, 80, 24)

    fun killTerminal(t: TermSession) {
        core?.killTerminal(t.sessionId)
        refreshSoon()
    }

    fun markSeen(t: TermSession) {
        unseen = unseen - "t:${t.sessionId}"
    }

    private fun refreshSoon() {
        viewModelScope.launch {
            delay(400)
            core?.refreshState()
        }
    }

    private fun loadIcons(s: StateSnapshot) {
        val core = core ?: return
        val missing = mutableListOf<String>()
        for (app in s.apps) {
            if (icons.containsKey(app.id)) continue
            val path = core.iconPath(app.id)
            val bmp = if (path.isNotEmpty()) BitmapFactory.decodeFile(path) else null
            if (bmp != null) icons[app.id] = bmp else missing.add(app.id)
        }
        if (missing.isNotEmpty()) core.requestAppIcons(missing.joinToString(","))
    }

    /// The windows that get a still: every app window but the terminals'.
    private fun thumbnailWindows(s: StateSnapshot): List<Long> =
        s.apps.filter { it.category != "terminal" }.flatMap { a -> a.windows.map { it.windowId } }

    private fun loadThumbnails(s: StateSnapshot) {
        val core = core ?: return
        val ids = thumbnailWindows(s).toSet()
        thumbnails.keys.filter { it !in ids }.forEach { thumbnails.remove(it) }
        for (id in ids) {
            if (thumbnails.containsKey(id)) continue
            val path = core.thumbnailPath(id)
            if (path.isNotEmpty()) BitmapFactory.decodeFile(path)?.let { thumbnails[id] = it }
        }
    }

    /// Asks the computer for fresh stills of its windows; not more than once every few seconds.
    fun requestThumbnails(force: Boolean = false) {
        val core = core ?: return
        val s = snapshot ?: return
        if (!connection.connected) return
        val now = System.currentTimeMillis()
        if (!force && now - thumbnailsAskedAt < 5000) return
        val ids = thumbnailWindows(s).take(40)
        if (ids.isEmpty()) return
        thumbnailsAskedAt = now
        core.requestThumbnails(ids.joinToString(","), 480)
    }

    // endregion

    // region Computers

    /// Remembered computers (online first), then the ones only found nearby.
    val computers: Pair<List<Computer>, List<Computer>>
        get() {
            val byId = linkedMapOf<String, Computer>()
            for (s in saved) byId[s.hostId] = Computer(s.hostId, s.name, Computer.Reach.OFFLINE, saved = s)
            // The account's computers let this phone in without a code: they're yours, not new.
            account.status?.takeIf { it.active }?.devices?.filter { !it.isSelf && !it.isPhone }?.forEach { d ->
                val c = byId[d.deviceId] ?: Computer(d.deviceId, d.name, Computer.Reach.OFFLINE)
                byId[d.deviceId] = c.copy(name = d.name.ifEmpty { c.name }, onAccount = true)
            }
            if (account.signedIn) {
                for ((id, h) in account.gatewayHosts) {
                    val c = byId[id] ?: Computer(id, h.hostname.ifEmpty { id }, Computer.Reach.OFFLINE)
                    byId[id] = c.copy(
                        onAccount = true,
                        reach = if (h.online && c.reach == Computer.Reach.OFFLINE) Computer.Reach.GATEWAY else c.reach,
                    )
                }
            }
            val nearbyOnly = mutableListOf<Computer>()
            for (n in nearby) {
                val reach = when (n.source) {
                    "tailscale" -> Computer.Reach.TAILSCALE
                    "relay" -> Computer.Reach.RELAY
                    else -> Computer.Reach.LAN
                }
                val known = byId[n.hostId]
                if (known != null) byId[n.hostId] = known.copy(reach = reach, nearby = n)
                else nearbyOnly.add(Computer(n.hostId, n.name, reach, nearby = n))
            }
            val mine = byId.values.sortedWith(compareBy<Computer> { it.reach == Computer.Reach.OFFLINE }.thenBy { it.name.lowercase() })
            return mine to nearbyOnly
        }

    /// A new computer nearby that hasn't been paired: a dot on the capsule.
    val newNearby: Boolean get() = computers.second.isNotEmpty()

    private fun remember(s: ConnectionState) {
        if (s.host.hostId.isEmpty()) return
        val eps = pendingEndpoints.split(",").filter { it.isNotBlank() }.toMutableList()
        if (s.endpoint.isNotEmpty() && s.endpoint !in eps) eps.add(0, s.endpoint)
        eps.removeAll { it.startsWith("127.0.0.1:") }
        val entry = SavedComputer(s.host.hostId, s.host.hostname.ifEmpty { "电脑" }, eps.joinToString(","), System.currentTimeMillis())
        saved = collapseReplaced(saved.filter { it.hostId != entry.hostId } + entry)
        persistSaved()
    }

    fun forget(c: Computer) {
        saved = saved.filter { it.hostId != c.id }
        persistSaved()
    }

    private fun persistSaved() {
        prefs.edit().putString("savedComputers", json.encodeToString(ListSerializer(SavedComputer.serializer()), saved)).apply()
    }

    // endregion

    override fun onCleared() {
        ssh.close()
        core?.disconnect()
        core?.stopDiscovery()
    }
}
