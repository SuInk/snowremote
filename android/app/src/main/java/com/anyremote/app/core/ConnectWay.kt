package com.anyremote.app.core

import android.content.Context
import android.net.nsd.NsdManager
import android.net.nsd.NsdServiceInfo
import android.os.Handler
import android.os.Looper
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue

/// How a computer is connected to: SnowRemote on it, or what the system itself has. The iPhone app's is
/// the same (ConnectWay.swift).
enum class ConnectWay(val id: String, val title: String) {
    AUTO("", "自动"), ANYREMOTE("anyremote", "SnowRemote"), VNC("vnc", "屏幕共享（VNC）"), SSH("ssh", "SSH（只有终端）");

    companion object {
        fun of(id: String?): ConnectWay = entries.firstOrNull { it.id == id } ?: AUTO

        /// The one to use now. 自动 is SnowRemote, unless only the computer's own services answer.
        /// answers: SnowRemote on it was found, or is still being looked for.
        fun use(picked: ConnectWay, answers: Boolean, services: List<ConnectWay>): ConnectWay =
            if (picked != AUTO) picked else if (answers) ANYREMOTE else other(services) ?: ANYREMOTE

        /// What there is besides SnowRemote: the screen before a terminal.
        fun other(services: List<ConnectWay>): ConnectWay? = listOf(VNC, SSH).firstOrNull { it in services }
    }
}

/// Screen sharing or SSH, as a computer announces it on the local network (Bonjour).
data class FoundService(val way: ConnectWay, val name: String, val addrs: List<String>, val port: Int) {
    /// Whether it is that computer's: at one of its addresses, or under its name.
    fun isOn(names: List<String>, endpoints: List<String>): Boolean {
        val at = endpoints.map(::address).toSet()
        return addrs.any { it.lowercase() in at } || names.any { it.removeSuffix(".local").equals(name, ignoreCase = true) }
    }

    companion object {
        /// An endpoint's address, without scheme, port and brackets.
        fun address(endpoint: String): String {
            val s = endpoint.lowercase().substringAfter("://").substringBefore('/')
            return if (s.startsWith("[")) s.drop(1).substringBefore(']') else if (s.count { it == ':' } == 1) s.substringBefore(':') else s
        }

        /// Those of computers in neither list, one for each: its screen before a terminal.
        fun strangers(found: List<FoundService>, computers: List<Pair<List<String>, List<String>>>, servers: List<String>): List<FoundService> =
            found.filter { s -> computers.none { s.isOn(it.first, it.second) } && !s.isOn(emptyList(), servers) }
                .groupBy { it.name }.map { (_, of) -> of.firstOrNull { it.way == ConnectWay.VNC } ?: of.first() }
                .sortedBy { it.name.lowercase() }
    }
}

/// Finds them, and where each is. On the main thread.
@Suppress("DEPRECATION") // resolveService and host: their successors need Android 14
class ServiceBrowser(context: Context) {
    var found by mutableStateOf<List<FoundService>>(emptyList())
        private set
    private val nsd = context.getSystemService(Context.NSD_SERVICE) as? NsdManager
    private val main = Handler(Looper.getMainLooper())
    private val looking = mutableListOf<NsdManager.DiscoveryListener>()
    /// Resolved one after another: older Androids refuse a second meanwhile.
    private val waiting = ArrayDeque<Pair<ConnectWay, NsdServiceInfo>>()
    private var resolving = false

    fun start() {
        if (looking.isNotEmpty()) return
        browse(ConnectWay.VNC, "_rfb._tcp")
        browse(ConnectWay.SSH, "_ssh._tcp")
    }

    fun stop() {
        looking.forEach { runCatching { nsd?.stopServiceDiscovery(it) } }
        looking.clear()
        waiting.clear()
    }

    private fun browse(way: ConnectWay, type: String) {
        val l = object : NsdManager.DiscoveryListener {
            override fun onServiceFound(s: NsdServiceInfo) { main.post { if (this in looking) { waiting.add(way to s); next() } } }
            override fun onServiceLost(s: NsdServiceInfo) { main.post { found = found.filter { it.way != way || it.name != s.serviceName } } }
            override fun onDiscoveryStarted(type: String) {}
            override fun onDiscoveryStopped(type: String) {}
            override fun onStartDiscoveryFailed(type: String, error: Int) { main.post { looking.remove(this) } }
            override fun onStopDiscoveryFailed(type: String, error: Int) {}
        }
        looking.add(l)
        runCatching { nsd?.discoverServices(type, NsdManager.PROTOCOL_DNS_SD, l) }.onFailure { looking.remove(l) }
    }

    private fun next() {
        if (resolving) return
        val (way, info) = waiting.removeFirstOrNull() ?: return
        resolving = true
        val done = { s: NsdServiceInfo? ->
            main.post {
                resolving = false
                val at = s?.host?.hostAddress
                if (at != null && looking.isNotEmpty()) {
                    found = (found.filter { it.way != way || it.name != s.serviceName } + FoundService(way, s.serviceName, listOf(at), s.port)).sortedBy { it.name }
                }
                next()
            }
        }
        val l = object : NsdManager.ResolveListener {
            override fun onServiceResolved(s: NsdServiceInfo) { done(s) }
            override fun onResolveFailed(s: NsdServiceInfo, error: Int) { done(null) }
        }
        runCatching { nsd?.resolveService(info, l) ?: done(null) }.onFailure { done(null) }
    }
}
