package com.anyremote.app.core

import android.content.Context
import android.content.SharedPreferences
import android.net.Uri
import androidx.browser.customtabs.CustomTabsIntent
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import mobilecore.Core
import mobilecore.InterfaceSource
import mobilecore.Mobilecore
import java.net.Inet6Address
import java.net.NetworkInterface

/// The app's own Tailscale node (mobilecore TailnetStart, Go's tsnet): no Tailscale app and no VPN
/// permission. Computers on the same tailnet are found and reached through it.
@Serializable
data class TailnetStatus(
    /// off, starting, needs_login, running, error
    val state: String = "off",
    val controlURL: String? = null,
    val authURL: String? = null,
    val name: String? = null,
    val dnsName: String? = null,
    val ips: List<String>? = null,
    val tailnet: String? = null,
    val login: String? = null,
    /// The account's own, as Tailscale has them; the picture is an address.
    val displayName: String? = null,
    val picture: String? = null,
    val peers: List<Peer>? = null,
    val error: String? = null,
    /// Every account signed in to on this phone, and the one in use (empty while another is being added).
    val accounts: List<TailnetAccount>? = null,
    val active: String? = null,
) {
    @Serializable
    data class Peer(
        val name: String = "",
        val dnsName: String? = null,
        val os: String? = null,
        val ips: List<String> = emptyList(),
        val online: Boolean = false,
        /// "direct", "derp" (through a Tailscale relay) or null before anything went to it.
        val path: String? = null,
        val pathAddr: String? = null,
    )

    /// Another account is being added; the ones there are stay signed in.
    val adding: Boolean get() = !accounts.isNullOrEmpty() && active.isNullOrEmpty()

    /// The account to show: the one in use, else (one is being added) the first.
    val shown: TailnetAccount?
        get() = accounts?.firstOrNull { it.id == active } ?: accounts?.firstOrNull()
            ?: if (running) TailnetAccount("", controlURL, login, displayName, picture, tailnet) else null

    val running: Boolean get() = state == "running"
    val onlinePeers: List<Peer> get() = peers.orEmpty().filter { it.online }
}

/// One Tailscale or Headscale sign-in kept on this phone (Go's tailnet.Account).
@Serializable
data class TailnetAccount(
    val id: String,
    /// Headscale's address, null for Tailscale's own.
    val controlURL: String? = null,
    val login: String? = null,
    val name: String? = null,
    val picture: String? = null,
    val tailnet: String? = null,
) {
    val service: String get() = if (controlURL.isNullOrEmpty()) "Tailscale" else "Headscale"

    /// Headscale's address without its scheme.
    val server: String get() = controlURL.orEmpty().substringAfter("://")
    val title: String get() = listOf(name, login, tailnet).firstOrNull { !it.isNullOrEmpty() } ?: service

    /// Under the title: whose server, and who is signed in there, when the title doesn't say so.
    val detail: String
        get() = if (server.isNotEmpty()) "$service · $server" else if (login.isNullOrEmpty() || login == title) service else "$service · $login"
}

class TailnetModel(private val core: Core?, private val prefs: SharedPreferences, private val scope: CoroutineScope) {
    var status by mutableStateOf(TailnetStatus())
        private set
    var on by mutableStateOf(prefs.getBoolean(KEY_ON, true))
        private set
    /// The account being switched to, or signed out.
    var switching by mutableStateOf<String?>(null)
        private set
    /// The control server set up to 0.2.6, when there was one account: for the first start since.
    private val controlURL = prefs.getString(KEY_CONTROL, "") ?: ""
    private var loggedIn: Boolean
        get() = prefs.getBoolean(KEY_LOGGED_IN, false)
        set(v) { prefs.edit().putBoolean(KEY_LOGGED_IN, v).apply() }
    private var wantLogin = false
    /// Whose sign-in page is wanted: Headscale's address, "" for Tailscale's.
    private var wantControl = ""
    private var opened = ""
    private var context: Context? = null

    init {
        // Android denies Go the netlink socket net.Interfaces needs: list them from Java instead.
        Mobilecore.setInterfaceSource(object : InterfaceSource {
            override fun interfaces(): String = interfacesText()
        })
    }

    /// Debug builds only: skip the sign-in to test over the LAN against a computer started with -pin.
    var skipLogin by mutableStateOf(false)

    /// The welcome (登录 Tailscale) instead of the computers: not on a tailnet, and not just starting
    /// up after having been on one.
    val needsLogin: Boolean
        get() = if (skipLogin || status.adding) false else when (status.state) {
            "running" -> false
            // "off" is also how it stands at launch, before the node said anything.
            "off", "starting" -> !(on && loggedIn)
            // Without a page to sign in at yet, it may still be starting up.
            "needs_login" -> !(on && loggedIn && status.authURL.isNullOrEmpty())
            else -> true
        }

    fun startIfOn() {
        if (!on) return
        val c = core ?: return
        val url = controlURL
        scope.launch(Dispatchers.IO) { runCatching { c.tailnetStart(url) } }
    }

    fun turn(v: Boolean) {
        on = v
        prefs.edit().putBoolean(KEY_ON, v).apply()
        if (v) startIfOn() else {
            wantLogin = false
            val c = core
            scope.launch(Dispatchers.IO) { c?.tailnetStop() }
        }
    }

    private fun keepOn() {
        on = true
        prefs.edit().putBoolean(KEY_ON, true).apply()
    }

    /// Opens Tailscale's (or the Headscale at control's) sign-in page in a Custom Tab, now or as soon as
    /// the node hands one out. The page doesn't come back to the app: the node going on the tailnet does.
    /// another: beside the account in use, not in it.
    fun login(context: Context, control: String = "", another: Boolean = false) {
        val c = core ?: return
        val server = Mobilecore.cleanControlURL(control)
        this.context = context
        wantLogin = true
        wantControl = server
        opened = ""
        keepOn()
        // Waiting to be signed in there already, as at the first start.
        val there = if (status.state == "off") controlURL else status.controlURL.orEmpty()
        if (!another && there == server) {
            startIfOn()
            openIfReady()
            return
        }
        status = status.copy(authURL = null) // the old server's page: wait for the new one's
        scope.launch(Dispatchers.IO) { runCatching { c.tailnetAdd(server) } }
    }

    /// The account in use has to sign in again (its key ran out).
    fun signInAgain(context: Context) {
        this.context = context
        wantLogin = true
        wantControl = status.controlURL.orEmpty()
        opened = ""
        openIfReady()
    }

    /// Back to the account used before, when adding another was given up.
    fun cancelAdd() {
        wantLogin = false
        context = null
        val c = core ?: return
        if (status.adding) scope.launch(Dispatchers.IO) { runCatching { c.tailnetCancelAdd() } }
    }

    fun use(id: String) {
        val c = core ?: return
        if (id == status.active && on) return
        keepOn()
        change(id) { c.tailnetUse(id) }
    }

    /// Signs an account out and forgets it; another one, if there is one, takes its place.
    fun remove(id: String) {
        val c = core ?: return
        loggedIn = status.accounts.orEmpty().any { it.id != id }
        val stay = on
        change(id) {
            c.tailnetRemove(id)
            if (!stay) c.tailnetStop() // it runs again after signing out
        }
    }

    private fun change(id: String, f: () -> Unit) {
        wantLogin = false
        switching = id
        scope.launch(Dispatchers.IO) {
            runCatching(f)
            scope.launch(Dispatchers.Main) { if (switching == id) switching = null }
        }
    }

    /// EventTailnet. Answers whether the node just got on the tailnet.
    fun changed(payload: String): Boolean {
        val st = runCatching { json.decodeFromString(TailnetStatus.serializer(), payload) }.getOrNull() ?: return false
        val wasRunning = status.running
        status = st
        if (st.running) {
            loggedIn = true
            wantLogin = false
            context = null
        }
        openIfReady()
        return st.running && !wasRunning
    }

    private fun openIfReady() {
        val ctx = context ?: return
        val s = status.authURL
        if (!wantLogin || status.controlURL.orEmpty() != wantControl || s.isNullOrEmpty() || s == opened) return
        opened = s
        runCatching { CustomTabsIntent.Builder().build().launchUrl(ctx, Uri.parse(s)) }
    }

    private companion object {
        const val KEY_ON = "tailnetOn"
        const val KEY_CONTROL = "tailnetControlURL"
        const val KEY_LOGGED_IN = "tailnetLoggedIn"

        /// mobilecore.InterfaceSource's format: "name index mtu up broadcast loopback p2p multicast | addr/prefix …".
        fun interfacesText(): String = buildString {
            val all = runCatching { NetworkInterface.getNetworkInterfaces()?.toList() }.getOrNull().orEmpty()
            for (nif in all) {
                runCatching {
                    append(nif.name).append(' ').append(nif.index).append(' ').append(nif.mtu).append(' ')
                    append(nif.isUp).append(' ').append(nif.supportsMulticast() && !nif.isPointToPoint).append(' ')
                    append(nif.isLoopback).append(' ').append(nif.isPointToPoint).append(' ').append(nif.supportsMulticast())
                    append(" |")
                    for (a in nif.interfaceAddresses) {
                        val host = a.address.hostAddress?.substringBefore('%') ?: continue
                        if (a.address is Inet6Address && a.address.isLinkLocalAddress) continue
                        append(' ').append(host).append('/').append(a.networkPrefixLength)
                    }
                    append('\n')
                }
            }
        }
    }
}
