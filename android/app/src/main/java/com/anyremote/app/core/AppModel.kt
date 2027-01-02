package com.anyremote.app.core

import android.app.Application
import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.net.ConnectivityManager
import android.net.LinkProperties
import android.net.Network
import android.net.NetworkCapabilities
import android.net.wifi.WifiManager
import android.os.Build
import android.os.Handler
import android.os.Looper
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.lifecycle.AndroidViewModel
import androidx.lifecycle.viewModelScope
import com.anyremote.app.stream.streamEvents
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.builtins.MapSerializer
import kotlinx.serialization.builtins.serializer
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
    var openDevicesPage by mutableStateOf(false)
    var openAccountPage by mutableStateOf(false)
    var showSignInSheet by mutableStateOf(false)
    var emailSignInRequested by mutableStateOf(false)
    fun openDevices() {
        tab = Tab.SETTINGS
        openDevicesPage = true
    }
    fun openAccountFromPrompt() {
        connectPrompt = null
        if (account.signedIn) {
            tab = Tab.SETTINGS
            openAccountPage = true
        } else {
            showSignInSheet = true
        }
    }
    var connection by mutableStateOf(ConnectionState())
        private set
    var retained by mutableStateOf<List<StateSnapshot>>(emptyList())
        private set
    fun upgradeForPairing(id: String): Boolean {
        val host = if (connection.connected && connection.host.hostId == id) connection.host
            else retained.firstOrNull { it.host.hostId == id }?.host
        return if (host != null) host.version.isNotEmpty() && !host.deviceGroup
            else nearby.firstOrNull { it.hostId == id }?.upgradeForPairing == true
    }

    fun retainedHost(id: String) = retained.any { it.host.hostId == id }
    var snapshot by mutableStateOf<StateSnapshot?>(null)
        private set
    var rttMs by mutableStateOf<Int?>(null)
        private set
    var nearby by mutableStateOf<List<NearbyHost>>(emptyList())
        private set
    var saved by mutableStateOf<List<SavedComputer>>(emptyList())
        private set
    var privacyFailures by mutableStateOf(0)
        private set
    var alert by mutableStateOf<String?>(null)
    /// A computer that was tapped and didn't connect: why, over whatever page is open.
    var connectPrompt by mutableStateOf<ConnectPrompt?>(null)
    /// Screen sharing and SSH found on the local network.
    private val services = ServiceBrowser(app)
    /// A server to fill in before it opens (ConnectWay).
    var serverDraft by mutableStateOf<SshHost?>(null)
    /// The digits to compare are up in a panel (AskingSheet), while the computer asks its person.
    var asking by mutableStateOf(false)
    var streaming by mutableStateOf<StreamTarget?>(null)
    /// Counts the connections made: the picture on screen is asked for again with each new one.
    var connects by mutableStateOf(0)
        private set

    val icons = mutableStateMapOf<String, Bitmap>()
    /// The connected computer's installed apps, once 应用 asked for them.
    var installedApps by mutableStateOf<List<InstalledApp>>(emptyList())
        private set
    private val iconsAsked = mutableSetOf<String>()
    /// The watched windows (or displays) the computer is putting in place: no clicks or keys for them now.
    var arranging by mutableStateOf<Set<Long>>(emptySet())
        private set
    /// The watched windows that were closed on the computer: no more pictures come of them.
    var goneWindows by mutableStateOf<Set<Long>>(emptySet())
        private set
    val thumbnails = mutableStateMapOf<Long, Bitmap>()

    /// Finished while you weren't looking: "w:<window>" or "t:<session>", until opened.
    private var unseen by mutableStateOf<Set<String>>(emptySet())
    private var lastAIStatus = mapOf<String, String>()
    private var aiHost = "" // the computer both are about

    val core: Core?
    /// The app's own Tailscale node: how this phone finds and reaches its computers.
    val tailnet: TailnetModel
    /// The user's own WireGuard network, in the app too.
    val wireguard: WireGuardModel
    /// The AnyRemote account (Passkey, Apple, Google, GitHub, Discord, Vercel): the other account a
    /// computer lets this phone in on.
    val account: AccountModel
    val group: DeviceGroup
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
    internal var localNameOverride by mutableStateOf(prefs.getString("localDeviceName", "").orEmpty())
        private set
    internal val defaultDeviceName = runCatching {
        android.provider.Settings.Global.getString(app.contentResolver, android.provider.Settings.Global.DEVICE_NAME)
    }.getOrNull()?.trim().orEmpty().ifBlank { modelName() }
    /// 公告, shown atop the computers (Announcements.kt).
    val announcements = AnnouncementsModel(prefs, viewModelScope)
    /// 应用内自动检查更新与 APK 下载安装 (AppUpdater.kt).
    val updater = AppUpdater(app, viewModelScope)
    private val activityVersion by lazy { app.packageManager.getPackageInfo(app.packageName, 0).versionName.orEmpty() }

    private var messageJob: Job? = null
    val messageIdentity: String get() = if (account.signedIn) "user." + (account.sessionAccountId ?: account.status?.accountId.orEmpty()) else "guest"

    fun refreshMessages() {
        val features = buildList {
            add(if (account.signedIn) "signed-in" else "guest")
            if (group.joined) add("paired")
            if (tailnet.status.running) add("tailscale")
            if (activityVersion.contains("-canary.")) add("canary")
            when (Build.SUPPORTED_ABIS.firstOrNull()) {
                "arm64-v8a" -> add("arm64")
                "x86_64" -> add("amd64")
                else -> Unit
            }
        }
        announcements.refresh(messageIdentity, activityVersion, features)
    }

    private var pendingEndpoints = ""
    /// What ran on each computer when it was last connected, by host ID.
    var savedTerminals by mutableStateOf<Map<String, List<SavedTerminal>>>(emptyMap())
        private set
    /// One of those that was tapped (host ID, terminal), to open once its computer is connected.
    var wantedTerminal by mutableStateOf<Pair<String, SavedTerminal>?>(null)
        private set
    /// What was picked in the ⋮ of a computer not connected yet (its host ID), to open once it is.
    private var wantedPlace: Pair<String, ComputerPlace>? = null
    /// 新建终端 on the connected computer: what it starts with is being picked, over 终端.
    var newTerminalSheet by mutableStateOf(false)
    /// The computer something is to be opened on once it is connected.
    val wantedHost: String? get() = wantedTerminal?.first ?: wantedPlace?.first
    var active by mutableStateOf(false)
        private set
    private val connectivity = app.getSystemService(ConnectivityManager::class.java)
    private var routeJob: Job? = null
    private val routes = object : ConnectivityManager.NetworkCallback() {
        private fun changed() {
            routeJob?.cancel()
            routeJob = viewModelScope.launch {
                delay(150)
                core?.networkChanged()
                if (active && connection.connected) core?.measureLatency()
            }
        }
        private var validatedNetwork: Network? = null

        override fun onAvailable(network: Network) = changed()
        override fun onLost(network: Network) {
            if (validatedNetwork == network) validatedNetwork = null
            changed()
        }
        override fun onCapabilitiesChanged(network: Network, capabilities: NetworkCapabilities) {
            if (capabilities.hasCapability(NetworkCapabilities.NET_CAPABILITY_VALIDATED)) {
                val recovered = validatedNetwork != network
                validatedNetwork = network
                if (recovered && active) core?.accountNetworkAvailable()
            } else if (validatedNetwork == network) {
                validatedNetwork = null
            }
        }
        override fun onLinkPropertiesChanged(network: Network, linkProperties: LinkProperties) = changed()
    }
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
        runCatching { connectivity?.registerDefaultNetworkCallback(routes, main) }
        tailnet = TailnetModel(core, prefs, viewModelScope)
        wireguard = WireGuardModel(core, prefs, File(app.filesDir, "wireguard.conf"), viewModelScope)
        account = AccountModel(core, prefs, viewModelScope)
        group = DeviceGroup(core)
        viewModelScope.launch { snapshotFlow { messageIdentity }.drop(1).collect { if (active) refreshMessages() } }
        core?.setSSHKeyVault(PhoneSSHKeyVault(prefs))
        ssh = SshModel(core, viewModelScope)
        unlock = UnlockModel(core, this)
        forwards = PortForwardModel(core)
        clipboard = ClipboardShare(app, this)
        prefs.getString("keptTerminals", null)?.let {
            savedTerminals = runCatching { json.decodeFromString(savedTerminalsJson, it) }.getOrDefault(emptyMap())
        }
        prefs.getString("savedComputers", null)?.let {
            val list = runCatching { json.decodeFromString(ListSerializer(SavedComputer.serializer()), it) }.getOrDefault(emptyList())
            saved = collapseReplaced(list)
            if (saved.size != list.size) persistSaved()
        }
        // Whoever has connected before isn't taught the gestures.
        if (saved.isNotEmpty() && !prefs.contains(GESTURE_HINT_KEY)) prefs.edit().putBoolean(GESTURE_HINT_KEY, true).apply()
        tailnet.startIfOn()
        wireguard.startIfOn()
        // The account's computers came or changed: the new ones are looked for too.
        viewModelScope.launch { snapshotFlow { account.status }.drop(1).collect { updateOnTop() } }
        viewModelScope.launch { snapshotFlow { group.state }.drop(1).collect { updateOnTop() } }
    }

    val deviceId: String get() = core?.deviceID() ?: ""

    internal fun deviceName() = localNameOverride.ifBlank { defaultDeviceName }

    internal fun setLocalDeviceName(input: String) {
        localNameOverride = input.trim().take(64)
        prefs.edit().putString("localDeviceName", localNameOverride).apply()
        val name = deviceName()
        viewModelScope.launch(Dispatchers.IO) { runCatching { core?.setLocalDeviceName(name) } }
    }

    private fun modelName(): String {
        val model = Build.MODEL ?: ""
        val maker = Build.MANUFACTURER ?: ""
        return if (model.startsWith(maker, ignoreCase = true)) model else "$maker $model".trim().ifEmpty { "Android" }
    }

    // region Lifecycle

    /// Starts looking for computers and reconnects to the last one, at launch and on coming back.
    fun becameActive() {
        active = true
        readLastOpen()
        offlineSince.clear() // nobody looked while the app was away
        away = emptySet()
        lookAtSaved()
        updateOnTop()
        tailnet.startIfOn()
        account.becameActive()
        messageJob?.cancel()
        messageJob = viewModelScope.launch {
            while (active) {
                refreshMessages()
                delay(120_000)
            }
        }
        startDiscovery()
        when (connection.phase) {
            ConnectionState.PHASE_CONNECTED -> {
                clipboard.requestFromComputer() // what was copied on the computer while away
                return
            }
            ConnectionState.PHASE_CONNECTING -> return
            ConnectionState.PHASE_FAILED -> if (connection.errorCode != Mobilecore.ErrCodeLost && connection.errorCode != Mobilecore.ErrCodeNetwork &&
                reconnectTries == 0 && !autoConnecting
            ) return // a refusal, which a retry won't fix
        }
        // Dropped while in use. The news of it can come while the app isn't in front, when nothing is
        // tried yet: at once now.
        if (reconnectHostId.isNotEmpty()) {
            reconnectJob?.cancel()
            reconnectJob = null
            reconnectTries = 1 // the short waits again, should this try fail
            redial(reconnectHostId)
        } else {
            // Connecting by itself: the app stays on 电脑.
            saved.maxByOrNull { it.lastConnected }?.takeIf { it.endpoints.isNotBlank() }?.let { connect(it.endpoints, it.hostId, auto = true) }
        }
    }

    fun wentToBackground() {
        messageJob?.cancel()
        active = false
        watchForStuck() // the wait starts over on coming back
        saveLastOpen()
        account.wentToBackground()
        reconnectJob?.cancel()
        reconnectJob = null
        onTopCheck?.cancel()
        onTopCheck = null
        stopServing()
        if ((snapshot?.host?.resizedWindows ?: 0) > 0) core?.restoreWindow(0)
    }

    /// What is only for an app in front: looking for computers, and forwarded ports, which listen on
    /// loopback, where other apps could reach them.
    private fun stopServing() {
        core?.stopDiscovery()
        services.stop()
        multicast?.let { if (it.isHeld) it.release() }
        forwards.stopAll()
    }

    /// 画中画 opened or closed: the picture and its connection go on in the small window, nothing else does.
    fun pictureInPicture(on: Boolean) {
        if (on) stopServing() else if (active) startDiscovery()
    }

    /** The refresh on the computers page: looks for computers afresh, and updates the connected one. */
    fun refreshComputers() {
        core?.stopDiscovery()
        services.stop()
        startDiscovery()
        if (connection.connected) {
            refreshState()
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
        services.start()
    }

    // endregion

    // region Events

    /// Calls f on the main thread with the payload of every core event of this kind.
    fun onEvent(kind: String, f: (String) -> Unit) {
        listeners.getOrPut(kind) { mutableListOf() }.add(f)
    }

    /// The computer the installed apps, icons and window pictures kept are of.
    private var appsOf = ""

    private fun dropApps() {
        icons.clear()
        installedApps = emptyList()
        iconsAsked.clear()
        thumbnails.clear()
        streamEvents.dropPointer()
    }

    private fun handle(kind: String, payload: String) {
        listeners[kind]?.forEach { it(payload) }
        when (kind) {
            Mobilecore.EventAccountSession -> account.onSession(payload)
            Mobilecore.EventSessions -> {
                retained = runCatching { json.decodeFromString(ListSerializer(StateSnapshot.serializer()), payload) }.getOrDefault(emptyList())
            }
            Mobilecore.EventDeviceGroup -> group.update(payload)
            Mobilecore.EventWireGuard -> if (wireguard.changed(payload)) startDiscovery() // look among its peers now
            Mobilecore.EventTailnet -> if (tailnet.changed(payload)) startDiscovery() // look on the tailnet now
            Mobilecore.EventState -> {
                val s = runCatching { json.decodeFromString(ConnectionState.serializer(), payload) }.getOrNull() ?: return
                val was = connection.phase
                val code = connection.approvalCode
                connection = s
                if (s.phase != was) arranging = emptySet()
                if (s.phase != was) goneWindows = emptySet()
                if (s.approvalCode.isNotEmpty() && s.approvalCode != code) asking = true
                if (s.approvalCode.isEmpty()) asking = false
                updateOnTop()
                if (s.phase == ConnectionState.PHASE_FAILED && s.errorCode == Mobilecore.ErrCodeNetwork && !quietFailure) {
                    // Tapped, and nothing answered at any of its addresses: offline, no more looking.
                    val (mine, others) = computers
                    away = away + (mine + others).filter { !it.found && failure(it) != null }.map { it.id }
                }
                when (s.phase) {
                    ConnectionState.PHASE_CONNECTED -> {
                        if (was != ConnectionState.PHASE_CONNECTED) {
                            connects++
                            ChatNotifications.connected(getApplication())
                            clipboard.requestFromComputer()
                        }
                        if (s.host.hostId != appsOf) { // another computer: not the last one's apps
                            dropApps()
                            appsOf = s.host.hostId
                        }
                        remember(s)
                        val reconnected = reconnectTries > 0 && s.host.hostId == reconnectHostId
                        stopReconnecting()
                        val auto = autoConnecting
                        autoConnecting = false
                        if (wantedName.isNotEmpty()) setPrefs(s.host.hostId, prefsOf(s.host.hostId).copy(name = wantedName))
                        wantedName = ""
                        if (was != ConnectionState.PHASE_CONNECTED && !reconnected && !auto) {
                            // Picked from 设备 (or 设置): on to its windows, unless something else of it was.
                            if (wantedPlace?.first == s.host.hostId) Unit
                            else if (tab == Tab.SETTINGS || tab == Tab.DEVICES) tab = Tab.WINDOWS
                        }
                    }
                    ConnectionState.PHASE_FAILED -> {
                        sayFailure(s)
                        when {
                            s.errorCode == Mobilecore.ErrCodeLost -> {
                                reconnectHostId = s.host.hostId
                                scheduleReconnect()
                            }
                            reconnectTries > 0 && s.errorCode == Mobilecore.ErrCodeNetwork -> {
                                retryReason = ConnectFailure.of(s, !account.signedIn && !group.joined, onTailscale).reason
                                scheduleReconnect()
                            }
                            else -> {
                                // Refused: no use waiting in front of the last picture.
                                stopReconnecting()
                                streaming = null
                                if (s.errorCode == Mobilecore.ErrCodeHostDisconnected) {
                                    autoConnecting = false
                                    forgetLastOpen()
                                    saveLastOpen() // No stream left to restore on the next launch.
                                }
                                // One being woken is tried a few times before it answers.
                                if (wantedHost !in tools.waking) { wantedTerminal = null; wantedPlace = null }
                            }
                        }
                        dropApps()
                        snapshot = null
                        rttMs = null
                    }
                    ConnectionState.PHASE_IDLE -> {
                        streaming = null
                        snapshot = null
                        rttMs = null
                    }
                }
                watchForStuck()
            }
            Mobilecore.EventSnapshot -> {
                val s = runCatching { json.decodeFromString(StateSnapshot.serializer(), payload) }.getOrNull() ?: return
                noteAIStatus(s)
                // The first picture of a connection: ask for the desktop picture, for the computers list.
                if (snapshot == null) core?.requestThumbnails(WALLPAPER_ID.toString(), 640)
                unlock.noteLocked(snapshot?.host, s.host)
                snapshot = s
                keepTerminals(s.host.hostId, SavedTerminal.from(s.sessions, savedTerminals[s.host.hostId].orEmpty().map { it.id }.toSet()))
                lists.saw(s)
                openCreated(s)
                openWanted(s)
                appLinks.openPending(s)
                reopenLast(s)
                loadIcons(s)
                loadThumbnails(s)
            }
            Mobilecore.EventArranging -> {
                val o = runCatching { json.parseToJsonElement(payload).jsonObject }.getOrNull() ?: return
                val id = o["window_id"]?.jsonPrimitive?.long ?: return
                arranging = if (o["on"]?.jsonPrimitive?.content == "true") arranging + id else arranging - id
            }
            Mobilecore.EventWindowGone -> {
                val o = runCatching { json.parseToJsonElement(payload).jsonObject }.getOrNull() ?: return
                val id = o["window_id"]?.jsonPrimitive?.long ?: return
                goneWindows = if (o["gone"]?.jsonPrimitive?.content == "true") goneWindows + id else goneWindows - id
            }
            Mobilecore.EventAppList -> {
                runCatching { json.decodeFromString(InstalledApps.serializer(), payload) }.getOrNull()?.let { installedApps = it.apps }
            }
            Mobilecore.EventTermExit -> core?.refreshState() // its tab and its screen say so now, not at the next refresh
            Mobilecore.EventNotice -> {
                val o = runCatching { json.parseToJsonElement(payload).jsonObject }.getOrNull() ?: return
                val msg = o["message"]?.jsonPrimitive?.content ?: return
                alert = when (o["code"]?.jsonPrimitive?.content) {
                    "privacy_failed" -> {
                        privacyFailures++
                        say(msg, "The privacy screen is off. The desktop is visible on the computer.")
                    }
                    "launch_failed" -> "启动失败：$msg"
                    "stream_start_failed" -> "已连接，画面启动失败。$msg"
                    else -> msg
                }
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
            Mobilecore.EventMagicDNS -> {
                val hint = runCatching { json.parseToJsonElement(payload).jsonObject }.getOrNull() ?: return
                val name = hint["name"]?.jsonPrimitive?.content?.takeIf { it.isNotBlank() } ?: return
                val i = saved.indexOfFirst { it.hostId == hint["hostID"]?.jsonPrimitive?.content &&
                    it.tailnetEndpoint == hint["endpoint"]?.jsonPrimitive?.content }
                if (i >= 0 && saved[i].magicDNS != name) {
                    saved = saved.toMutableList().apply { set(i, get(i).copy(magicDNS = name)) }
                    persistSaved()
                    lookAtSaved()
                }
            }
            Mobilecore.EventNearby -> {
                if (testNearby != null && payload != testNearby) return
                val list = runCatching { json.decodeFromString(ListSerializer(NearbyHost.serializer()), payload) }.getOrNull() ?: return
                val me = deviceId
                nearby = list.filter { it.hostId != me }.sortedBy { it.name }
                // Remembered by the name it has now, for when it is offline.
                val known = saved.map { s ->
                    val n = nearby.firstOrNull { it.hostId == s.hostId }?.name.orEmpty()
                    if (n.isEmpty()) s else s.copy(name = computerName(n, null, null))
                }
                if (known != saved) {
                    saved = known
                    persistSaved()
                }
                updateOnTop()
            }
        }
    }

    /// Debug builds only: these computers instead of what is really found on this network ("[]": none).
    private var testNearby: String? = null

    fun testNearby(list: String) {
        testNearby = list
        handle(Mobilecore.EventNearby, list)
    }

    /// How the connection gets there.
    fun route(short: Boolean = false): String {
        val c = connection
        val via = if (c.isForwarded) nearby.firstOrNull { it.hostId == c.host.hostId && it.source == "relay" }?.via else null
        return c.routeLabel(short, via)
    }

    // endregion

    // region AI status

    private fun noteAIStatus(s: StateSnapshot) {
        if (aiHost != s.host.hostId) { // another computer has the same window numbers
            aiHost = s.host.hostId
            unseen = emptySet()
            lastAIStatus = emptyMap()
        }
        val now = mutableMapOf<String, String>()
        s.apps.flatMap { it.windows }.forEach { w -> w.aiStatus?.let { now["w:${w.windowId}"] = it } }
        s.sessions.forEach { t -> t.aiStatus?.let { now["t:${t.sessionId}"] = it } }
        val open = setOfNotNull(streaming?.let { "w:${it.windowId}" }, terminal?.let { "t:${it.session.sessionId}" })
        val next = unseen.toMutableSet()
        for ((key, st) in now) {
            if (st == "working" || st == "approval") next.remove(key)
            else if ((lastAIStatus[key] == "working" || lastAIStatus[key] == "approval") && key !in open) next.add(key)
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

    /// A computer at an address typed in, as on a ZeroTier or EasyTier network: null, or what is wrong
    /// with it. The first time, the person at the computer is asked; from then on it is in the list.
    /// named: what to call it on this phone, once connected; "" its own name.
    fun connectTo(address: String, named: String = ""): String? {
        val ep = Mobilecore.addressEndpoint(address)
        if (ep.isEmpty()) return "地址格式无效，示例：10.147.17.20"
        streaming = null
        connect(ep, ask = true)
        wantedName = named.trim()
        return null
    }

    /// What to call the computer being connected to by its address, once it answers.
    private var wantedName = ""

    /// In a device group, or with a Tailscale or Headscale one kept on this phone.
    val onSomeAccount: Boolean get() = account.signedIn || group.joined || tailnet.status.running || !tailnet.status.accounts.isNullOrEmpty()

    /// The connection under way was started by the app itself (at launch), not by a tap.
    private var autoConnecting = false

    /// The computer the last connect was for, "" for a typed address.
    var dialedHost = ""
        private set

    /// Whether to suggest pairing for cross-network connections.
    val offAccounts: Boolean get() = tailnet.needsLogin && !account.signedIn && !group.joined && !wireguard.inUse

    /// ask: a computer that doesn't know this phone may ask its person to let it in. Only for one tapped.
    /// keepWanted: on the way to the terminal tapped or what was picked in ⋮, not to another computer.
    /// hostId: the computer this is for; another that answers there is refused. Empty for a typed address.
    fun connect(endpoints: String, hostId: String = "", auto: Boolean = false, ask: Boolean = false, keepWanted: Boolean = false) {
        stopReconnecting()
        wantedName = ""
        if (!keepWanted) { wantedTerminal = null; wantedPlace = null }
        if (connection.connected && connection.host.hostId != hostId) {
            streaming = null
            snapshot = null
        }
        if (!auto) lastOpen = null // another computer picked: not back to the last picture
        autoConnecting = auto
        pendingEndpoints = endpoints
        dialedHost = hostId
        core?.setAskToConnect(ask)
        core?.setExpectedHost(hostId)
        dialKnown(endpoints, hostId)
    }

    private fun dialKnown(endpoints: String, hostId: String) {
        val preferred = saved.firstOrNull { it.hostId == hostId }?.preferredEndpoint(endpoints).orEmpty()
        core?.connectPreferred(endpoints, preferred)
    }

    /// Switching computers from the panel: opens the computer's desktop stream (matching iOS);
    /// headless computers without a display fall back to the workspace tab.
    fun switchTo(c: Computer) {
        val byItself = dialingByItself
        autoConnecting = false
        if (connection.live && c.id == connection.host.hostId && !byItself) {
            if (connection.connected && snapshot != null) {
                go(ComputerPlace.DESKTOP)
            } else {
                wantedTerminal = null
                wantedPlace = c.id to ComputerPlace.DESKTOP
            }
            return
        }
        val way = ConnectWay.use(pickedWay(c.id), c.reach != Computer.Reach.OFFLINE, servicesOf(c).map { it.way })
        if (!retainedHost(c.id) && way != ConnectWay.ANYREMOTE) {
            open(c, way)
            return
        }
        streaming = null
        val wantDesktop = c.nearby?.hasGui != false
        if (wantDesktop) {
            wantedTerminal = null
            wantedPlace = c.id to ComputerPlace.DESKTOP
        }
        connect(endpoints(c), c.id, ask = true, keepWanted = wantDesktop)
    }

    fun pickedWay(hostId: String): ConnectWay = ConnectWay.of(prefsOf(hostId).way)

    private fun namesOf(c: Computer) = listOfNotNull(c.name, c.nearby?.name, c.saved?.name).filter { it.isNotEmpty() && it != "电脑" }

    /// The computer's own screen sharing and SSH, as found on this network.
    private fun servicesOf(c: Computer) = services.found.filter { it.isOn(namesOf(c), endpoints(c).split(",")) }

    /// Screen sharing and SSH of computers without SnowRemote, not added yet.
    val foundServers: List<FoundService>
        get() = if (testNearby != null) emptyList() else FoundService.strangers(services.found, (computers.first + computers.second).map { namesOf(it) to endpoints(it).split(",") }, ssh.hosts.map { it.addr })

    /// Over the computer's own screen sharing or SSH: at once when it was added, else who signs in is asked first.
    private fun open(c: Computer, way: ConnectWay) {
        val eps = endpoints(c).split(",").filter { it.isNotBlank() }.map(FoundService::address)
        val service = servicesOf(c).firstOrNull { it.way == way }
        val at = eps + service?.addrs.orEmpty()
        val known = ssh.hosts.firstOrNull { it.kind == way.id && it.addr.lowercase() in at }
        if (known != null) ssh.open(known)
        else serverDraft = draft(way, c.name, service?.addrs?.firstOrNull() ?: eps.firstOrNull().orEmpty(), service?.port)
    }

    fun add(s: FoundService) { serverDraft = draft(s.way, s.name, s.addrs.firstOrNull().orEmpty(), s.port) }

    private fun draft(way: ConnectWay, name: String, addr: String, port: Int?) =
        SshHost(name = name, addr = addr, port = port ?: if (way == ConnectWay.VNC) 5900 else 22, auth = "password", kind = way.id)

    /// Nobody asked for the try that failed, or it is being tried again right now: nothing to report.
    /// Tapping the computer tries again, and says why if it fails.
    /// A computer that answered and refused otherwise says why: trying again won't change it.
    val quietFailure: Boolean
        get() = (connection.errorCode == Mobilecore.ErrCodeNetwork || connection.errorCode == Mobilecore.ErrCodeLost) &&
            (autoConnecting || reconnectTries in 1..6) ||
            autoConnecting && connection.errorCode == Mobilecore.ErrCodeNotOnAccount // not asked for then: tapped, the computer asks its person

    /// Connecting by itself (at launch, or again after a drop): a tap takes over, and may ask at the computer.
    val dialingByItself: Boolean get() = connection.connecting && connection.approvalCode.isEmpty() && (autoConnecting || reconnectTries > 0)

    /// Why the last of the tries under way failed, "" on the first.
    var retryReason by mutableStateOf("")
        private set

    /// A foreground check and the pauses between retries both belong to the old connection.
    val connectionProgressText: String
        get() = if (connection.checking || reconnectHostId.isNotEmpty()) "正在重新连接…" else "正在连接…"

    /// Keep the specific connection note or failure reason when one is available.
    val connectingText: String get() = connection.note.ifEmpty { retryReason }.ifEmpty { connectionProgressText }

    /// Tapped, and it didn't connect: said at once, not only in small letters on the card.
    private fun sayFailure(s: ConnectionState) {
        // One being woken is tried again and again until it answers.
        // One that was up and dropped is being got back.
        if (s.errorCode == Mobilecore.ErrCodeLost || quietFailure || autoConnecting || reconnectTries > 0 || s.errorMessage.isEmpty() || s.host.hostId.ifEmpty { dialedHost } in tools.waking) return
        val f = ConnectFailure.of(s, !account.signedIn && !group.joined, onTailscale)
        val id = s.host.hostId.ifEmpty { dialedHost }
        val c = (computers.first + computers.second).firstOrNull { it.id == id }
        val name = s.host.hostname.ifEmpty { wantedName.ifEmpty { say("电脑", "Computer") } }
        if (c != null) {
            connectPrompt = ConnectPrompt(c.name, f) { switchTo(c) }
        } else if (f.download != null && s.endpoint.isNotEmpty()) {
            // Discovery may have dropped the computer while approval was pending.
            connectPrompt = ConnectPrompt(name, f) { connect(s.endpoint, id, ask = true) }
        } else {
            alert = "无法连接 $name：${f.reason}" + if (f.tip.isEmpty()) "" else "\n${f.tip}"
        }
    }

    /// Connecting, or trying again by itself, has gone on for so long that the person can only wonder:
    /// there is no error to read then, so 反馈 is offered. Not while the computer asks its person.
    var stuck by mutableStateOf(false)
        private set
    private var stuckJob: Job? = null
    private var stuckOn = ""

    private fun watchForStuck() {
        val trying = active && connection.approvalCode.isEmpty() && (connection.connecting || reconnectTries > 0)
        if (!trying || stuckOn != pendingEndpoints) {
            stuckJob?.cancel()
            stuckJob = null
            stuck = false
        }
        if (!trying || stuckJob != null) return
        stuckOn = pendingEndpoints
        stuckJob = viewModelScope.launch {
            delay(20_000)
            stuck = true
        }
    }

    /// Not connected, and nothing is being tried: a picture still open waits for nothing.
    val gaveUp: Boolean get() = !connection.connected && !connection.connecting && reconnectHostId.isEmpty()

    /// 重新连接 over a picture whose computer is gone.
    fun reconnectPicked() {
        val id = dialedHost.ifEmpty { connection.host.hostId }
        val c = (computers.first + computers.second).firstOrNull { it.id == id }
        if (c == null) streaming = null else switchTo(c) // no such computer: back to the list, to pick one
    }

    /// How the last connection went, to go with a 反馈 about it: no address or name in it.
    val connectReport: String get() = core?.connectReport().orEmpty()

    /// Why the last try failed, when it was this computer it tried.
    fun failure(c: Computer): ConnectFailure? {
        if (quietFailure) return null
        val s = connection
        if (s.phase != ConnectionState.PHASE_FAILED || s.errorMessage.isEmpty()) return null
        val tried = (s.host.hostId.isNotEmpty() && s.host.hostId == c.id) ||
            (s.endpoint.isNotEmpty() && s.endpoint in endpoints(c).split(","))
        return if (tried) ConnectFailure.of(s, !account.signedIn && !group.joined, onTailscale) else null
    }

    /// The last try's failure when it was at an address no computer in the list has.
    val unlistedFailure: ConnectFailure?
        get() {
            val s = connection
            if (quietFailure || s.phase != ConnectionState.PHASE_FAILED || s.errorMessage.isEmpty()) return null
            val (mine, nearby) = computers
            return if ((mine + nearby).none { failure(it) != null }) ConnectFailure.of(s, !account.signedIn && !group.joined, onTailscale) else null
        }

    /// The phone reaches computers over Tailscale: this app's own node, or the last try went to a
    /// Tailscale address, as through the Tailscale app.
    val onTailscale: Boolean get() = tailnet.status.running || ConnectFailure.tailscaleAddress(connection.endpoint)

    internal fun endpoints(c: Computer): String {
        val eps = mutableListOf<String>()
        c.nearby?.endpoint?.split(",")?.filter { it.isNotBlank() }?.let { eps.addAll(it) }
        c.saved?.endpoints?.split(",")?.forEach { if (it.isNotBlank() && it !in eps) eps.add(it) }
        return eps.joinToString(",")
    }

    /// The connection under way goes to this computer; before it says who it is, by the addresses tried.
    fun dialing(c: Computer): Boolean {
        if (!connection.connecting) return false
        if (connection.host.hostId.isNotEmpty()) return connection.host.hostId == c.id
        val tried = pendingEndpoints.split(",").filter { it.isNotBlank() }
        return endpoints(c).split(",").any { it in tried }
    }

    fun disconnect() {
        stopReconnecting()
        wantedTerminal = null
        wantedPlace = null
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
        // Known by no address, it is tried where it was just connected.
        val eps = all.firstOrNull { it.id == hostId }?.let { endpoints(it) } ?: saved.firstOrNull { it.hostId == hostId }?.endpoints
        if (!eps.isNullOrEmpty()) pendingEndpoints = eps
        // Nowhere to try: said to be disconnected, not reconnecting for ever.
        if (pendingEndpoints.isEmpty()) {
            stopReconnecting()
            watchForStuck()
            return
        }
        core?.setAskToConnect(false)
        core?.setExpectedHost(hostId)
        dialKnown(pendingEndpoints, hostId)
    }

    private fun stopReconnecting() {
        reconnectJob?.cancel()
        reconnectJob = null
        reconnectTries = 0
        reconnectHostId = ""
        retryReason = ""
    }

    // endregion

    // region What the computer has open

    fun refreshState() {
        core?.refreshState()
        core?.measureLatency()
    }

    fun launchApp(app: AppEntry) {
        core?.launchApp(app.id)
        refreshSoon()
    }

    fun launchApp(id: String) {
        core?.launchApp(id)
        refreshSoon()
    }

    fun requestInstalledApps() {
        if (snapshot?.host?.appList == true) core?.requestAppList()
    }

    /// The computer's desktop on the left (-1) or right (1), or all its windows (0).
    fun switchSpace(way: Long) = core?.switchSpace(way)

    /// Jumps directly to a 1-based virtual desktop index on the computer.
    fun switchSpaceTo(index: Long) = core?.switchSpaceTo(index)

    /// An installed app's icon came into view: from this phone, else from the computer.
    fun needIcon(id: String) {
        val core = core ?: return
        if (icons.containsKey(id) || !iconsAsked.add(id)) return
        val hostId = connection.host.hostId
        viewModelScope.launch(Dispatchers.IO) {
            val path = core.iconPath(id)
            val bmp = if (path.isNotEmpty()) BitmapFactory.decodeFile(path) else null
            if (bmp == null) core.requestAppIcons(id)
            else withContext(Dispatchers.Main) { if (connection.host.hostId == hostId) icons[id] = bmp }
        }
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
        // Not on screen (minimized, or on another desktop): to the front first, as the computer draws
        // nothing new for it until then.
        if (w.minimized || w.otherSpace) focus(w)
        unseen = unseen - "w:${w.windowId}"
        streaming = StreamTarget(w.windowId, w.title.ifEmpty { w.appName }, w.appId, w.bounds)
    }

    fun open(d: DisplayInfo) {
        streaming = StreamTarget(d.displayId, d.name.ifEmpty { "整个桌面" }, "", d.bounds)
    }

    /// The picture to put back at launch, when the system closed the app while it was away.
    private var lastOpen: LastOpen? = null
    private var lastOpenRead = false

    private fun saveLastOpen() {
        val t = streaming
        val hostId = connection.host.hostId.ifEmpty { reconnectHostId }
        if (t == null || hostId.isEmpty()) {
            prefs.edit().remove("lastOpen").apply()
            return
        }
        val last = LastOpen(hostId, t.windowId, t.appId, System.currentTimeMillis())
        prefs.edit().putString("lastOpen", json.encodeToString(LastOpen.serializer(), last)).apply()
    }

    /// Once, at launch.
    private fun readLastOpen() {
        if (lastOpenRead) return
        lastOpenRead = true
        // Connecting already: a link or a shortcut asked for something else.
        if (streaming != null || connection.phase != ConnectionState.PHASE_IDLE) return
        lastOpen = prefs.getString("lastOpen", null)
            ?.let { runCatching { json.decodeFromString(LastOpen.serializer(), it) }.getOrNull() }
            ?.takeIf { it.recent(System.currentTimeMillis()) }
    }

    /// Something else was asked for.
    fun forgetLastOpen() { lastOpenRead = true; lastOpen = null }

    private fun reopenLast(s: StateSnapshot) {
        val last = lastOpen ?: return
        lastOpen = null
        if (streaming != null || terminal != null || s.host.hostId != last.hostId || !last.recent(System.currentTimeMillis())) return
        last.display(s)?.let { open(it) } ?: last.window(s)?.let { open(it) }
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

    /// Takes a kept terminal off the list. It goes on running on its computer.
    fun removeSaved(id: String, hostId: String) = keepTerminals(hostId, savedTerminals[hostId].orEmpty().filter { it.id != id })

    /// Keeps one of the connected computer's terminals in the list for when it isn't.
    fun keepTerminal(t: TermSession) {
        val s = snapshot ?: return
        val kept = savedTerminals[s.host.hostId].orEmpty().map { it.id }.toSet() + t.sessionId
        keepTerminals(s.host.hostId, SavedTerminal.from(s.sessions, kept))
    }

    fun isKept(t: TermSession) = savedTerminals[snapshot?.host?.hostId].orEmpty().any { it.id == t.sessionId }

    private fun keepTerminals(hostId: String, list: List<SavedTerminal>) {
        if (hostId.isEmpty() || savedTerminals[hostId].orEmpty() == list) return
        savedTerminals = if (list.isEmpty()) savedTerminals - hostId else savedTerminals + (hostId to list)
        prefs.edit().putString("keptTerminals", json.encodeToString(savedTerminalsJson, savedTerminals)).apply()
    }

    /// Goes back to a terminal from last time: connects to its computer (waking it when it sleeps) and
    /// opens it there.
    fun openSaved(t: SavedTerminal, c: Computer) {
        wantedPlace = null
        wantedTerminal = c.id to t
        dialToOpen(c)
    }

    /// Something in a computer's ⋮: at once when it is connected, else once it is (waking it when it
    /// sleeps), so that ⋮ has the same in it either way.
    fun open(place: ComputerPlace, c: Computer) {
        if (connection.connected && connection.host.hostId == c.id && snapshot != null) return go(place)
        wantedTerminal = null
        wantedPlace = c.id to place
        dialToOpen(c)
    }

    /// Something of the computer connected.
    private fun go(place: ComputerPlace) {
        when (place) {
            ComputerPlace.DESKTOP -> {
                val d = snapshot?.displays?.let { list -> list.firstOrNull { it.main } ?: list.firstOrNull() }
                if (d != null) open(d) else tab = Tab.WINDOWS
            }
            ComputerPlace.WINDOWS -> tab = Tab.WINDOWS
            ComputerPlace.TERMINALS -> tab = Tab.TERMINALS
            ComputerPlace.NEW_TERMINAL -> { tab = Tab.TERMINALS; newTerminalSheet = true }
            ComputerPlace.CHAT -> tools.chatSheet = true
            ComputerPlace.BROWSE -> tools.filesSheet = true
            ComputerPlace.FORWARDS -> forwards.sheet = true
        }
    }

    /// Connects for what is to be opened there.
    private fun dialToOpen(c: Computer) {
        lastOpen = null
        when {
            c.reach == Computer.Reach.OFFLINE && tools.canWake(c) -> tools.wake(c)
            dialing(c) -> autoConnecting = false
            else -> connect(endpoints(c), c.id, ask = true, keepWanted = true)
        }
    }

    private fun openWanted(s: StateSnapshot) {
        wantedPlace?.takeIf { it.first == s.host.hostId && connection.connected }?.let { (_, place) ->
            wantedPlace = null
            go(place)
        }
        val (host, want) = wantedTerminal ?: return
        if (host != s.host.hostId) return // the last news of the computer being left
        wantedTerminal = null
        tab = Tab.TERMINALS
        val t = s.sessions.firstOrNull { it.sessionId == want.id && it.running }
        if (t != null) openTerminal(t) else alert = "终端「${want.name}」已结束，请新建终端会话。"
    }

    private fun openCreated(s: StateSnapshot) {
        val before = openNewAfter ?: return
        val made = s.sessions.firstOrNull { it.running && it.sessionId !in before } ?: return
        openNewAfter = null
        keepTerminal(made)
        openTerminal(made) // from a terminal's tabs too: the new one takes its place
    }

    /// Ends a terminal; the open one gives its place to the tab beside it.
    fun killTerminal(t: TermSession) {
        if (terminal?.session?.sessionId == t.sessionId) {
            val next = TerminalTab.after(t.sessionId, TerminalTab.all(snapshot?.sessions.orEmpty(), t))
            if (next != null) openTerminal(next) else closeTerminal()
        }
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
        get() = if (meteredNetwork) 60_000 else 15_000

    val meteredNetwork: Boolean
        get() {
            val cm = getApplication<Application>().getSystemService(Context.CONNECTIVITY_SERVICE) as? android.net.ConnectivityManager
            return cm?.isActiveNetworkMetered == true
        }

    // endregion

    // region Computers

    private var computerPrefs by mutableStateOf(
        prefs.getString("computerPrefs", null)?.let {
            runCatching { json.decodeFromString(MapSerializer(String.serializer(), ComputerPrefs.serializer()), it) }.getOrNull()
        } ?: emptyMap(),
    )

    /// The settings of a computer's own, set in 编辑.
    fun prefsOf(hostId: String): ComputerPrefs = computerPrefs[hostId] ?: ComputerPrefs()

    fun setPrefs(hostId: String, p: ComputerPrefs) {
        if (hostId.isEmpty()) return
        computerPrefs = if (p == ComputerPrefs()) computerPrefs - hostId else computerPrefs + (hostId to p)
        prefs.edit().putString("computerPrefs", json.encodeToString(MapSerializer(String.serializer(), ComputerPrefs.serializer()), computerPrefs)).apply()
    }

    private fun named(c: Computer): Computer = prefsOf(c.id).name?.let { c.copy(name = it) } ?: c

    /// The computers' places in the list, by host ID. Only grows (and drops forgotten ones): connecting
    /// to a computer never moves it, and one back online is where it was (the list puts those on top).
    private var computerOrder: List<String> =
        prefs.getString("computerOrder", null).orEmpty().split(",").filter { it.isNotEmpty() }

    private fun keepOrder(ids: List<String>) {
        computerOrder = ids
        prefs.edit().putString("computerOrder", ids.joinToString(",")).apply()
    }

    /// The user ordered the list by hand: their order is kept as it is, online or not.
    var orderedByHand by mutableStateOf(prefs.getBoolean("computerOrderByHand", false))
        private set

    /// The list's computers in the order the user dragged them to; the others keep their places after.
    fun orderComputers(ids: List<String>) {
        val shown = ids.toSet()
        keepOrder(ids + computerOrder.filter { it !in shown })
        orderedByHand = true
        prefs.edit().putBoolean("computerOrderByHand", true).apply()
        orderVersion++
    }

    /// Bumped on each hand ordering, so a list shown redraws in the new order.
    var orderVersion by mutableStateOf(0)
        private set

    /// The user's groups, in their order; each computer's group (none: 我的设备); the folded ones ("": 我的设备).
    var computerGroups by mutableStateOf(prefs.getString("computerGroups", null).orEmpty().split("\n").filter { it.isNotEmpty() })
        private set
    var groupOf by mutableStateOf(
        prefs.getString("computerGroupOf", null).orEmpty().split("\n").mapNotNull { l ->
            l.split("\t").takeIf { it.size == 2 }?.let { it[0] to it[1] }
        }.toMap(),
    )
        private set
    private var foldedGroups by mutableStateOf(prefs.getStringSet("foldedGroups", emptySet()).orEmpty().toSet())

    private fun saveGroups() {
        prefs.edit()
            .putString("computerGroups", computerGroups.joinToString("\n"))
            .putString("computerGroupOf", groupOf.entries.joinToString("\n") { "${it.key}\t${it.value}" })
            .putStringSet("foldedGroups", foldedGroups)
            .apply()
    }

    fun groupOpen(g: String?) = (g ?: "") !in foldedGroups
    fun setGroupOpen(g: String?, open: Boolean) {
        foldedGroups = if (open) foldedGroups - (g ?: "") else foldedGroups + (g ?: "")
        saveGroups()
    }

    /// A new group, at the end; the computers it was made for go into it.
    fun addGroup(name: String, moving: List<String> = emptyList()) {
        val n = name.trim().replace("\t", " ")
        if (n.isEmpty()) return
        if (n !in computerGroups) computerGroups = computerGroups + n
        groupOf = groupOf + moving.map { it to n }
        saveGroups()
    }

    /// Renamed to the name of another group: the two become one.
    fun renameGroup(old: String, new: String) {
        val n = new.trim().replace("\t", " ")
        if (n.isEmpty() || n == old) return
        computerGroups = if (n in computerGroups) computerGroups - old else computerGroups.map { if (it == old) n else it }
        groupOf = groupOf.mapValues { if (it.value == old) n else it.value }
        if (old in foldedGroups) foldedGroups = foldedGroups - old + n
        saveGroups()
    }

    /// Its computers go back to 我的设备.
    fun deleteGroup(g: String) {
        computerGroups = computerGroups - g
        groupOf = groupOf.filterValues { it != g }
        foldedGroups = foldedGroups - g
        saveGroups()
    }

    fun moveToGroup(ids: List<String>, g: String?) {
        groupOf = if (g == null) groupOf - ids.toSet() else groupOf + ids.map { it to g }
        saveGroups()
    }

    /// 编辑's list let go: each computer's group, and their order.
    fun arrange(placed: List<Pair<String, String?>>) {
        val ids = placed.map { it.first }.toSet()
        groupOf = groupOf.filterKeys { it !in ids } + placed.mapNotNull { (id, g) -> g?.let { id to it } }
        saveGroups()
        orderComputers(placed.map { it.first })
    }

    /// The computers listed on top: the ones online, as kept from last time, so that the list opens
    /// the way it was left. One found or connected goes up at once; one goes down only after it
    /// stayed away a while, and trying to connect moves nothing.
    var onTop by mutableStateOf(prefs.getString("computersOnTop", null).orEmpty().split(",").filter { it.isNotEmpty() }.toSet())
        private set
    private val offlineSince = mutableMapOf<String, Long>()

    /// Looked for all that while and not there: only these are shown as offline.
    private var away by mutableStateOf<Set<String>>(emptySet())

    /// Asks at the addresses remembered too, for the ones found no other way.
    private fun lookAtSaved() {
        core?.setSavedComputers(json.encodeToString(ListSerializer(SavedComputer.serializer()), saved))
    }

    /// Those on top as they were found nearby: at launch they hold their places until found again.
    private var seenNearby: Map<String, NearbyHost> = prefs.getString("seenNearby", null)
        ?.let { runCatching { json.decodeFromString(ListSerializer(NearbyHost.serializer()), it) }.getOrNull() }
        .orEmpty().associateBy { it.hostId }
    private var onTopCheck: Job? = null

    private fun updateOnTop() {
        val online = nearby.map { it.hostId }.toMutableSet()
        if (connection.connected && connection.host.hostId.isNotEmpty()) online += connection.host.hostId
        val top = (onTop + online).toMutableSet()
        val now = android.os.SystemClock.elapsedRealtime()
        var next: Long? = null
        offlineSince.keys.removeAll(online)
        var gone = away - online
        if (active) {
            val listed = saved.map { it.hostId } + linkedDevices.map { it.deviceId }
            for (id in top + listed - online) {
                val due = offlineSince.getOrPut(id) { now } + 20_000
                if (due <= now) {
                    top -= id
                    gone = gone + id
                } else {
                    next = minOf(next ?: due, due)
                }
            }
        }
        away = gone
        if (top != onTop) {
            onTop = top.toSet()
            prefs.edit().putString("computersOnTop", top.sorted().joinToString(",")).apply()
        }
        val seen = seenNearby.filterKeys { it in top } + nearby.associateBy { it.hostId }
        if (seen != seenNearby) {
            seenNearby = seen
            prefs.edit().putString("seenNearby", json.encodeToString(ListSerializer(NearbyHost.serializer()), seen.values.toList())).apply()
        }
        onTopCheck?.cancel()
        onTopCheck = next?.let { due ->
            viewModelScope.launch {
                delay(due - now + 100)
                updateOnTop()
            }
        }
    }

    /// Computers in their fixed places; ones never seen before go last, by name, and stay there.
    fun inOrder(list: List<Computer>): List<Computer> {
        val known = computerOrder.toSet()
        val new = list.filter { it.id !in known }.sortedWith(compareBy({ it.name.lowercase() }, { it.id }))
        if (new.isNotEmpty()) keepOrder(computerOrder + new.map { it.id })
        val place = computerOrder.withIndex().associate { (i, id) -> id to i }
        return list.sortedBy { place[it.id] ?: Int.MAX_VALUE }
    }

    /// What a device on the account is called here: a computer as in 电脑.
    fun title(d: AccountDevice): String =
        if (d.isSelf) deviceName() else if (d.isPhone) d.name else computers.let { it.first + it.second }.firstOrNull { it.id == d.deviceId }?.name ?: d.name

    private var pendingRemovedAccountIds by mutableStateOf(emptySet<String>())

    val linkedDevices: List<GroupDevice>
        get() {
            val members = group.state?.devices.orEmpty().filterNot { it.deviceId in pendingRemovedAccountIds }
            val active = account.status?.takeIf { account.signedIn && it.active } ?: return members
            return mergedDevices(members, active.devices.filterNot { it.deviceId in pendingRemovedAccountIds })
        }

    fun isGroupDevice(id: String): Boolean = group.state?.devices?.any { it.deviceId == id } == true

    fun isAccountDevice(id: String): Boolean =
        account.signedIn && account.status?.active == true && account.status?.devices?.any { it.deviceId == id } == true

    fun isSavedComputer(id: String): Boolean = saved.any { it.hostId == id }

    fun canRemoveDevice(id: String, isSelf: Boolean = false): Boolean =
        if (isSelf) isGroupDevice(id) else (isGroupDevice(id) || isAccountDevice(id) || isSavedComputer(id))

    fun removeDeviceMessage(id: String, isSelf: Boolean): String {
        if (isSelf) return "退出后需重新关联才能使用设备组连接。"
        val inGroup = isGroupDevice(id)
        val inAcct = isAccountDevice(id)
        val pwd = if (id in unlock.savedIds) "开机密码也会删掉。" else ""
        return when {
            inGroup && inAcct -> pwd + "会将该设备移出设备组，并从当前 SnowRemote 账号中移除。"
            inAcct -> pwd + "会将该设备从当前 SnowRemote 账号中移除（该设备会退出账号）。"
            inGroup -> pwd + "会将该设备移出设备组。"
            else -> pwd + "将从本机移除已保存的记录，下次需重新连接。"
        }
    }

    fun removeLinkedDevice(id: String, isSelf: Boolean = false) {
        if (isSelf) {
            if (isGroupDevice(id)) group.removeDevice(id)
            return
        }
        val hadGroup = isGroupDevice(id)
        val hadAcct = account.signedIn && (account.status == null || account.status?.devices?.any { it.deviceId == id } == true)
        if (hadGroup) {
            group.removeDevice(id)
        }
        val comp = (computers.first + computers.second).firstOrNull { it.id == id }
        if (comp != null) {
            forget(comp)
        } else {
            forget(Computer(id = id, name = "", reach = Computer.Reach.OFFLINE))
        }
        if (hadAcct) {
            pendingRemovedAccountIds = pendingRemovedAccountIds + id
            account.removeDeviceById(id) { errMsg ->
                pendingRemovedAccountIds = pendingRemovedAccountIds - id
                if (errMsg != null && account.status?.devices?.any { it.deviceId == id } == true) {
                    alert = errMsg
                }
            }
        }
    }

    fun title(d: GroupDevice): String =
        if (d.isSelf) deviceName() else if (d.isPhone) d.name else computers.let { it.first + it.second }.firstOrNull { it.id == d.deviceId }?.name ?: d.name

    /// Remembered computers and the account's, and apart from them the ones only found nearby; each
    /// in its fixed place.
    val computers: Pair<List<Computer>, List<Computer>>
        get() {
            val byId = linkedMapOf<String, Computer>()
            fun missing(id: String) = if (id in away) Computer.Reach.OFFLINE else Computer.Reach.LOOKING
            for (s in saved) byId[s.hostId] = Computer(s.hostId, computerName(null, s.name, null), missing(s.hostId), saved = s)
            // The account's computers need no code from this phone: they're yours, not new.
            linkedDevices.filter { !it.isSelf && !it.isPhone }.forEach { d ->
                val c = byId[d.deviceId] ?: Computer(d.deviceId, d.name, missing(d.deviceId))
                byId[d.deviceId] = c.copy(name = computerName(seenNearby[d.deviceId]?.name, c.saved?.name, d.name), onAccount = true)
            }
            val nearbyOnly = mutableListOf<Computer>()
            for (n in nearby) {
                val reach = when (n.source) {
                    "group" -> Computer.Reach.RELAY
                    "tailscale" -> Computer.Reach.TAILSCALE
                    else -> Computer.Reach.LAN
                }
                val known = byId[n.hostId]
                if (known != null) byId[n.hostId] = known.copy(name = computerName(n.name, known.name, null), reach = reach, nearby = n)
                else nearbyOnly.add(Computer(n.hostId, computerName(n.name, null, null), reach, nearby = n))
            }
            val found = nearby.map { it.hostId }.toSet()
            for (n in seenNearby.values) {
                if (n.hostId in onTop && n.hostId !in byId && n.hostId !in found && n.hostId != deviceId)
                    nearbyOnly.add(Computer(n.hostId, computerName(n.name, null, null), missing(n.hostId), nearby = n))
            }
            // Yours take their places before strangers' found in the same moment.
            val mine = inOrder(byId.values.map(::named))
            return mine to inOrder(nearbyOnly.map(::named))
        }

    /// A new computer nearby that hasn't been paired: a dot on the capsule.
    val newNearby: Boolean get() = computers.second.any { it.found }

    private fun remember(s: ConnectionState) {
        if (s.host.hostId.isEmpty()) return
        val eps = pendingEndpoints.split(",").filter { it.isNotBlank() }.toMutableList()
        if (s.endpoint.isNotEmpty() && s.endpoint !in eps) eps.add(0, s.endpoint)
        eps.removeAll { it.startsWith("127.0.0.1:") }
        val before = saved.firstOrNull { it.hostId == s.host.hostId }
        val entry = SavedComputer(s.host.hostId, s.host.hostname.ifEmpty { "电脑" }, eps.joinToString(","), System.currentTimeMillis(),
            // How to wake it: what it says now, else what it said before (an older computer says nothing).
            s.host.wake.ifEmpty { before?.wake.orEmpty() },
            tailnetEndpoint = s.tailnetEndpoint.ifEmpty { before?.tailnetEndpoint.orEmpty() },
            magicDNS = before?.magicDNS.orEmpty(), directHint = before?.directHint.orEmpty()).noteRoute(s)
        saved = collapseReplaced(saved.filter { it.hostId != entry.hostId } + entry)
        persistSaved()
        lookAtSaved()
        updateOnTop()
    }

    fun forget(c: Computer) {
        core?.disconnectRetained(c.id)
        unlock.forget(c.id)
        keepTerminals(c.id, emptyList())
        lists.forget(c.id)
        saved = saved.filter { it.hostId != c.id }
        persistSaved()
        lookAtSaved()
        nearby = nearby.filterNot { it.hostId == c.id && it.source == "group" }
        onTop = onTop - c.id
        seenNearby = seenNearby - c.id
        prefs.edit()
            .putString("computersOnTop", onTop.sorted().joinToString(","))
            .putString("seenNearby", json.encodeToString(ListSerializer(NearbyHost.serializer()), seenNearby.values.toList()))
            .apply()
        updateOnTop()
        keepOrder(computerOrder - c.id)
        if (connection.phase == ConnectionState.PHASE_FAILED && (connection.host.hostId == c.id || dialedHost == c.id)) {
            connection = ConnectionState()
            dialedHost = ""
            stopReconnecting()
            core?.disconnect()
        }
    }

    private fun persistSaved() {
        prefs.edit().putString("savedComputers", json.encodeToString(ListSerializer(SavedComputer.serializer()), saved)).apply()
    }

    // endregion

    override fun onCleared() {
        runCatching { connectivity?.unregisterNetworkCallback(routes) }
        ssh.close()
        core?.disconnectRetained("")
        core?.disconnect()
        core?.stopDiscovery()
        services.stop()
    }
}
