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
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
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
/** The window ID that asks for the computer's desktop picture (protocol.WallpaperStillID). */
const val WALLPAPER_ID = 0xFFFF_FFFFL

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
    var alert by mutableStateOf<String?>(null)
    var streaming by mutableStateOf<StreamTarget?>(null)

    val icons = mutableStateMapOf<String, Bitmap>()
    val thumbnails = mutableStateMapOf<Long, Bitmap>()

    /// Finished while you weren't looking: "w:<window>" or "t:<session>", until opened.
    private var unseen by mutableStateOf<Set<String>>(emptySet())
    private var lastAIStatus = mapOf<String, String>()

    val core: Core?
    /// The app's own Tailscale node: how this phone finds and reaches its computers.
    val tailnet: TailnetModel
    /// The AnyRemote account (Passkey, Apple, Google, GitHub, Discord, Vercel): the other account a
    /// computer lets this phone in on.
    val account: AccountModel
    /// Servers reached over SSH, beside the computers.
    val ssh: SshModel
    /// Unlocking the computer's screen, and ports forwarded from it.
    val unlock: UnlockModel
    val forwards: PortForwardModel
    /// The clipboard shared with the connected computer (ClipboardShare.kt).
    val clipboard: ClipboardShare
    private val main = Handler(Looper.getMainLooper())
    /// Other parts of the app (unlock, port forwarding, file sending…) listen for their own core events.
    /// Declared before init: the models built there subscribe at once.
    private val listeners = mutableMapOf<String, MutableList<(String) -> Unit>>()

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
        tailnet = TailnetModel(core, prefs, viewModelScope)
        account = AccountModel(core, prefs, viewModelScope)
        ssh = SshModel(core, viewModelScope)
        unlock = UnlockModel(core, this)
        forwards = PortForwardModel(core)
        clipboard = ClipboardShare(app, this)
        prefs.getString("savedComputers", null)?.let {
            val list = runCatching { json.decodeFromString(ListSerializer(SavedComputer.serializer()), it) }.getOrDefault(emptyList())
            saved = collapseReplaced(list)
            if (saved.size != list.size) persistSaved()
        }
        tailnet.startIfOn()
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
        tailnet.startIfOn()
        account.becameActive()
        startDiscovery()
        when (connection.phase) {
            ConnectionState.PHASE_CONNECTED -> {
                clipboard.requestFromComputer() // what was copied on the computer while away
                return
            }
            ConnectionState.PHASE_CONNECTING -> return
            ConnectionState.PHASE_FAILED -> if (connection.errorCode != Mobilecore.ErrCodeLost && reconnectTries == 0) return
        }
        if (reconnectTries > 0 && reconnectHostId.isNotEmpty()) {
            reconnectJob?.cancel()
            reconnectJob = null
            redial(reconnectHostId)
        } else {
            // Connecting by itself: the app stays on 电脑.
            saved.maxByOrNull { it.lastConnected }?.let { autoConnecting = true; connect(it.endpoints) }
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
        forwards.stopAll() // forwarded ports listen on loopback, where other apps could reach them
    }

    /** The refresh on the computers page: looks for computers afresh, and updates the connected one. */
    fun refreshComputers() {
        core?.stopDiscovery()
        startDiscovery()
        if (connection.connected) {
            core?.refreshState()
            core?.requestThumbnails(WALLPAPER_ID.toString(), 640)
        }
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

    /// Calls f on the main thread with the payload of every core event of this kind.
    fun onEvent(kind: String, f: (String) -> Unit) {
        listeners.getOrPut(kind) { mutableListOf() }.add(f)
    }

    private fun handle(kind: String, payload: String) {
        listeners[kind]?.forEach { it(payload) }
        when (kind) {
            Mobilecore.EventAccountSession -> account.onSession(payload)
            Mobilecore.EventTailnet -> if (tailnet.changed(payload)) startDiscovery() // look on the tailnet now
            Mobilecore.EventState -> {
                val s = runCatching { json.decodeFromString(ConnectionState.serializer(), payload) }.getOrNull() ?: return
                val was = connection.phase
                connection = s
                when (s.phase) {
                    ConnectionState.PHASE_CONNECTED -> {
                        remember(s)
                        val reconnected = reconnectTries > 0 && s.host.hostId == reconnectHostId
                        stopReconnecting()
                        val auto = autoConnecting
                        autoConnecting = false
                        if (was != ConnectionState.PHASE_CONNECTED && !reconnected && !auto) {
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
                // The first picture of a connection: ask for the desktop picture, shown while it's offline.
                if (snapshot == null) core?.requestThumbnails(WALLPAPER_ID.toString(), 640)
                snapshot = s
                openCreated(s)
                loadIcons(s)
                loadThumbnails(s)
            }
            Mobilecore.EventAppIcon -> {
                val o = runCatching { json.parseToJsonElement(payload).jsonObject }.getOrNull() ?: return
                val id = o["app_id"]?.jsonPrimitive?.content ?: return
                val path = o["path"]?.jsonPrimitive?.content ?: return
                val hostId = connection.host.hostId
                viewModelScope.launch(Dispatchers.IO) {
                    val bmp = BitmapFactory.decodeFile(path) ?: return@launch
                    withContext(Dispatchers.Main) {
                        if (connection.host.hostId == hostId) icons[id] = bmp
                    }
                }
            }
            Mobilecore.EventThumbnail -> {
                val o = runCatching { json.parseToJsonElement(payload).jsonObject }.getOrNull() ?: return
                val id = o["window_id"]?.jsonPrimitive?.long ?: return
                val path = o["path"]?.jsonPrimitive?.content ?: return
                val hostId = connection.host.hostId
                viewModelScope.launch(Dispatchers.IO) {
                    val bmp = BitmapFactory.decodeFile(path) ?: return@launch
                    withContext(Dispatchers.Main) {
                        if (id == WALLPAPER_ID || connection.host.hostId == hostId) thumbnails[id] = bmp
                    }
                }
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
        if (c.route == "tailnet") {
            return when (c.tailnetPath) {
                "direct" -> if (short) "Tailscale 直连" else "Tailscale 直连"
                "derp" -> if (short) "Tailscale 中继" else "经 Tailscale 中继（${c.tailnetAddr}）"
                else -> "Tailscale"
            }
        }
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

    /// The connection under way was started by the app itself (at launch), not by a tap.
    private var autoConnecting = false

    fun connect(endpoints: String) {
        stopReconnecting()
        pendingEndpoints = endpoints
        core?.connect(endpoints)
    }

    /// Switching computers from the panel: the one already connected (or connecting) is skipped;
    /// after a failure tapping it again tries again.
    fun switchTo(c: Computer) {
        autoConnecting = false
        if (connection.live && c.id == connection.host.hostId) {
            tab = Tab.WINDOWS
            return
        }
        streaming = null
        connect(endpoints(c))
    }

    /// Why the last try failed, when it was this computer it tried.
    fun failure(c: Computer): String? {
        val s = connection
        if (s.phase != ConnectionState.PHASE_FAILED || s.errorMessage.isEmpty()) return null
        val tried = (s.host.hostId.isNotEmpty() && s.host.hostId == c.id) ||
            (s.endpoint.isNotEmpty() && s.endpoint in endpoints(c).split(","))
        return if (tried) s.errorMessage else null
    }

    private fun endpoints(c: Computer): String {
        val eps = mutableListOf<String>()
        c.nearby?.endpoint?.split(",")?.filter { it.isNotBlank() }?.let { eps.addAll(it) }
        c.saved?.endpoints?.split(",")?.forEach { if (it.isNotBlank() && it !in eps) eps.add(it) }
        return eps.joinToString(",")
    }

    fun disconnect() {
        stopReconnecting()
        core?.disconnect()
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
        if (pendingEndpoints.isNotEmpty()) core?.connect(pendingEndpoints)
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

    /// The computer's terminal open on this phone, if any.
    var terminal by mutableStateOf<RemoteTerminal?>(null)
        private set
    // Sessions there were when one was created: the new one opens when it shows up.
    private var openNewAfter: Set<String>? = null

    fun openTerminal(t: TermSession) {
        val c = core ?: return
        markSeen(t)
        terminal?.close()
        terminal = RemoteTerminal(t, c, viewModelScope)
    }

    fun closeTerminal() {
        terminal?.close()
        terminal = null
        refreshSoon()
    }

    fun createTerminal(preset: String, title: String) {
        openNewAfter = snapshot?.sessions?.map { it.sessionId }?.toSet() ?: emptySet()
        core?.createTerminal(preset, title, 80, 24)
    }

    private fun openCreated(s: StateSnapshot) {
        val before = openNewAfter ?: return
        val made = s.sessions.firstOrNull { it.running && it.sessionId !in before } ?: return
        openNewAfter = null
        if (terminal == null) openTerminal(made)
    }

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
        val hostId = s.host.hostId
        val toCheck = s.apps.map { it.id }.filter { !icons.containsKey(it) }
        if (toCheck.isEmpty()) return
        viewModelScope.launch(Dispatchers.IO) {
            val loaded = mutableMapOf<String, Bitmap>()
            val missing = mutableListOf<String>()
            for (id in toCheck) {
                val path = core.iconPath(id)
                val bmp = if (path.isNotEmpty()) BitmapFactory.decodeFile(path) else null
                if (bmp != null) loaded[id] = bmp else missing.add(id)
            }
            if (missing.isNotEmpty()) core.requestAppIcons(missing.joinToString(","))
            if (loaded.isNotEmpty()) {
                withContext(Dispatchers.Main) {
                    if (connection.host.hostId == hostId) {
                        for ((id, bmp) in loaded) if (!icons.containsKey(id)) icons[id] = bmp
                    }
                }
            }
        }
    }

    /// The windows that get a still: every app window but the terminals'.
    private fun thumbnailWindows(s: StateSnapshot): List<Long> =
        s.apps.filter { it.category != "terminal" }.flatMap { a -> a.windows.map { it.windowId } }

    private fun loadThumbnails(s: StateSnapshot) {
        val core = core ?: return
        val hostId = s.host.hostId
        val ids = thumbnailWindows(s).toSet()
        thumbnails.keys.filter { it != WALLPAPER_ID && it !in ids }.forEach { thumbnails.remove(it) }
        val toLoad = ids.filter { !thumbnails.containsKey(it) }
        if (toLoad.isEmpty()) return
        viewModelScope.launch(Dispatchers.IO) {
            val loaded = mutableMapOf<Long, Bitmap>()
            for (id in toLoad) {
                val path = core.thumbnailPath(id)
                if (path.isNotEmpty()) BitmapFactory.decodeFile(path)?.let { loaded[id] = it }
            }
            if (loaded.isNotEmpty()) {
                withContext(Dispatchers.Main) {
                    if (connection.host.hostId == hostId) {
                        for ((id, bmp) in loaded) if (!thumbnails.containsKey(id)) thumbnails[id] = bmp
                    }
                }
            }
        }
    }

    /** The apps whose windows show a still in the windows list. None by default, to save data; each is added from its row's menu. */
    var stillApps by mutableStateOf(prefs.getStringSet("stillApps", emptySet())!!.toSet())
        private set

    /** Shows or hides the stills of an app's windows; a newly shown one gets fresh stills at once. */
    fun setStills(on: Boolean, app: String) {
        stillApps = if (on) stillApps + app else stillApps - app
        prefs.edit().putStringSet("stillApps", stillApps).apply()
        if (on) requestThumbnails(force = true)
    }

    /// Asks the computer for fresh stills of its windows; not more than once every few seconds.
    fun requestThumbnails(force: Boolean = false) {
        if (stillApps.isEmpty()) return
        val core = core ?: return
        val s = snapshot ?: return
        if (!connection.connected) return
        val now = System.currentTimeMillis()
        if (!force && now - thumbnailsAskedAt < 5000) return
        // Only the rows on screen (the first dozen before any has shown); the computer leaves out
        // stills that haven't changed since it last sent them.
        val all = s.apps.filter { it.id in stillApps }.flatMap { a -> a.windows.map { it.windowId } }
        val ids = if (visibleThumbnailRows.isEmpty()) all.take(12) else all.filter { it in visibleThumbnailRows }
        if (ids.isEmpty()) return
        thumbnailsAskedAt = now
        core.requestThumbnails(ids.joinToString(","), 360)
    }

    private val visibleThumbnailRows = mutableSetOf<Long>()

    /** A window row came on screen (true) or left it. One that comes with no still yet gets its own right away. */
    fun thumbnailRow(id: Long, app: String, visible: Boolean) {
        if (!visible) { visibleThumbnailRows.remove(id); return }
        visibleThumbnailRows.add(id)
        val core = core ?: return
        if (app in stillApps && thumbnails[id] == null && connection.connected) core.requestThumbnails(id.toString(), 360)
    }

    /** How long the windows page waits between fresh stills: longer on cellular or a hotspot. */
    val thumbnailIntervalMs: Long
        get() {
            val cm = getApplication<Application>().getSystemService(Context.CONNECTIVITY_SERVICE) as? android.net.ConnectivityManager
            return if (cm?.isActiveNetworkMetered == true) 60_000 else 15_000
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
            val nearbyOnly = mutableListOf<Computer>()
            for (n in nearby) {
                val reach = when (n.source) {
                    "tailscale" -> Computer.Reach.TAILSCALE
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
