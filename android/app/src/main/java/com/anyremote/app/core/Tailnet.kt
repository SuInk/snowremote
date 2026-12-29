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
    val peers: List<Peer>? = null,
    val error: String? = null,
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

    val running: Boolean get() = state == "running"
    val onlinePeers: List<Peer> get() = peers.orEmpty().filter { it.online }
}

class TailnetModel(private val core: Core?, private val prefs: SharedPreferences, private val scope: CoroutineScope) {
    var status by mutableStateOf(TailnetStatus())
        private set
    var on by mutableStateOf(prefs.getBoolean(KEY_ON, true))
        private set
    var controlURL by mutableStateOf(prefs.getString(KEY_CONTROL, "") ?: "")
        private set
    private var loggedIn: Boolean
        get() = prefs.getBoolean(KEY_LOGGED_IN, false)
        set(v) { prefs.edit().putBoolean(KEY_LOGGED_IN, v).apply() }
    private var wantLogin = false
    private var opened = ""
    private var context: Context? = null
    var remindAnyRemote by mutableStateOf(false)
        private set
    private var remindDismissed = false

    fun dismissAnyRemoteRemind() {
        remindAnyRemote = false
        remindDismissed = true
    }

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
        get() = if (skipLogin) false else when (status.state) {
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

    /// Opens Tailscale's (or Headscale's) sign-in page in a Custom Tab, now or as soon as the node
    /// hands one out. The page doesn't come back to the app: the node going on the tailnet does.
    fun login(context: Context) {
        this.context = context
        wantLogin = true
        opened = ""
        if (!on) turn(true)
        openIfReady()
    }

    fun logout() {
        val c = core ?: return
        wantLogin = false
        loggedIn = false
        scope.launch(Dispatchers.IO) {
            runCatching { c.tailnetLogout() }
            scope.launch(Dispatchers.Main) { startIfOn() } // back to 未登录, ready to sign in again
        }
    }

    /// Another control server is another tailnet: sign in there afresh.
    fun setControl(raw: String) {
        var v = raw.trim().trimEnd('/')
        if (v.isNotEmpty() && "://" !in v) v = "https://$v"
        if (v == controlURL) return
        controlURL = v
        prefs.edit().putString(KEY_CONTROL, v).putBoolean(KEY_LOGGED_IN, false).apply()
        status = status.copy(authURL = null)
        val c = core ?: return
        if (!on) return
        scope.launch(Dispatchers.IO) {
            runCatching { c.tailnetLogout() }
            scope.launch(Dispatchers.Main) { startIfOn() }
        }
    }

    /// EventTailnet. Answers whether the node just got on the tailnet.
    fun changed(payload: String): Boolean {
        val st = runCatching { json.decodeFromString(TailnetStatus.serializer(), payload) }.getOrNull() ?: return false
        val wasRunning = status.running
        val wasWantLogin = wantLogin
        status = st
        if (st.running) {
            loggedIn = true
            wantLogin = false
            context = null
            if (wasWantLogin && !remindDismissed) {
                remindAnyRemote = true
            }
        }
        openIfReady()
        return st.running && !wasRunning
    }

    private fun openIfReady() {
        val ctx = context ?: return
        val s = status.authURL
        if (!wantLogin || s.isNullOrEmpty() || s == opened) return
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
