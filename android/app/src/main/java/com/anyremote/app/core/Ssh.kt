package com.anyremote.app.core

import android.os.Handler
import android.os.Looper
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.anyremote.app.term.TerminalEmulator
import com.anyremote.app.term.TerminalHandle
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import kotlinx.serialization.Serializable
import kotlinx.serialization.builtins.ListSerializer
import mobilecore.Core
import mobilecore.TermSink
import kotlinx.coroutines.asCoroutineDispatcher
import kotlinx.serialization.json.Json
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicBoolean

private val sshJson = Json { encodeDefaults = true; ignoreUnknownKeys = true }

/// Opening and closing SSH terminals, one after another: a close never lands on the terminal
/// opened after it.
private val sshThread = Executors.newSingleThreadExecutor { Thread(it, "ssh").apply { isDaemon = true } }.asCoroutineDispatcher()

/// A server reached over SSH, as the core keeps it (mobilecore/ssh.go).
@Serializable
data class SshHost(
    val id: String = "",
    val name: String = "",
    val addr: String = "",
    val port: Int = 22,
    val user: String = "",
    val auth: String = "key", // "key" or "password"
    val label: String = "",
    val target: String = "",
    val kind: String = "ssh", // "ssh", "vnc" or "rdp"
) {
    val usesKey: Boolean get() = auth != "password" && !isDesktop
    /// A remote desktop (VNC or RDP) rather than an SSH terminal.
    val isDesktop: Boolean get() = kind == "vnc" || kind == "rdp"
    val kindLabel: String get() = kind.uppercase()

    val displayTitle: String
        get() {
            val n = name.trim()
            if (n.isNotEmpty()) return n
            val rawHost = addr.trim().ifEmpty {
                val base = label.ifEmpty { target }
                val noUser = base.substringAfter('@', base)
                if (noUser.startsWith("[") && noUser.contains("]")) {
                    noUser.substringAfter('[').substringBefore(']')
                } else if (noUser.count { it == ':' } == 1) {
                    noUser.substringBefore(':')
                } else {
                    noUser
                }
            }
            return maskIp(rawHost)
        }

    val summaryText: String
        get() = if (isDesktop) "$kindLabel · 远程桌面" else if (usesKey) "SSH · 本机密钥" else "SSH · 密码登录"

    companion object {
        private fun maskIp(host: String): String {
            val parts = host.split('.')
            if (parts.size == 4 && parts.all { it.isNotEmpty() && it.all(Char::isDigit) }) {
                return "${parts[0]}.•••.${parts[3]}"
            }
            if (host.contains(':')) {
                val first = host.split(':').firstOrNull { it.isNotEmpty() }.orEmpty()
                return if (first.isEmpty()) "IPv6 主机" else "$first:•••"
            }
            return host.ifEmpty { "服务器" }
        }
    }
}

@Serializable
private data class SshResult(val ok: Boolean = false, val code: String = "", val fingerprint: String = "", val message: String = "")

/// The servers added on this phone, and the one SSH terminal open.
class SshModel(private val core: Core?, private val scope: CoroutineScope) {
    var hosts by mutableStateOf<List<SshHost>>(emptyList())
        private set
    var session by mutableStateOf<SshSession?>(null)
        private set
    /// The remote desktop open (a VNC or RDP server), if any.
    var desktop by mutableStateOf<DesktopSession?>(null)
        private set
    private var key: String? = null

    init { reload() }

    fun reload() {
        val c = core ?: return
        hosts = runCatching { json.decodeFromString(ListSerializer(SshHost.serializer()), c.sshHostsJSON()) }.getOrDefault(emptyList())
    }

    /// Adds or changes a server; the core's message when it won't.
    suspend fun save(h: SshHost): String? {
        val c = core ?: return "AnyRemote 没有启动"
        val body = sshJson.encodeToString(SshHost.serializer(), h)
        val err = withContext(Dispatchers.IO) {
            try { c.saveSSHHost(body); null } catch (e: Exception) { e.message ?: "保存失败" }
        }
        reload()
        return err
    }

    fun remove(h: SshHost) {
        core?.removeSSHHost(h.id)
        reload()
    }

    /// This phone's key as a line for ~/.ssh/authorized_keys (made the first time it's asked).
    suspend fun publicKey(): String {
        key?.let { return it }
        val c = core ?: return ""
        val k = withContext(Dispatchers.IO) { c.sshPublicKey() }
        if (k.isNotEmpty()) key = k
        return k
    }

    fun open(h: SshHost) {
        val c = core ?: return
        session?.close()
        session = null
        desktop?.close()
        desktop = null
        if (h.isDesktop) desktop = DesktopSession(h, c, scope).also { it.connect() }
        else session = SshSession(h, c, scope)
    }

    fun close() {
        session?.close()
        session = null
        desktop?.close()
        desktop = null
    }
}

/// One SSH terminal: connecting (with the questions that takes), connected, or ended.
class SshSession(val host: SshHost, private val core: Core, private val scope: CoroutineScope) {
    enum class Phase { WAITING, CONNECTING, CONNECTED, CLOSED, FAILED }

    sealed interface Ask {
        data class Password(val message: String) : Ask
        data class UnknownHost(val fingerprint: String, val message: String) : Ask
        data class HostChanged(val fingerprint: String, val message: String) : Ask
    }

    var phase by mutableStateOf(Phase.WAITING)
        private set
    var ask by mutableStateOf<Ask?>(null)
        private set
    var failure by mutableStateOf<String?>(null)
        private set
    /// The key was refused: offer to show it.
    var keyRefused by mutableStateOf(false)
        private set

    val terminal = TerminalHandle(TerminalEmulator(80, 24) { core.sshWrite(it) }) { core.sshWrite(it) }
    private val main = Handler(Looper.getMainLooper())
    private val redrawPending = AtomicBoolean(false)
    private var generation = 0
    private var cols = 0
    private var rows = 0
    // Only for the questions of one connect (a password asked, then the fingerprint): never kept.
    private var password = ""
    private var rememberPw = false

    /// The terminal's size, from its view; the first one starts connecting.
    fun sized(c: Int, r: Int) {
        if (c == cols && r == rows) return
        cols = c; rows = r
        terminal.emulator.resize(c, r)
        terminal.version++
        if (phase == Phase.CONNECTED) core.sshResize(c.toLong(), r.toLong())
        if (phase == Phase.WAITING) connect()
    }

    fun connect(trust: String = "") {
        if (cols == 0) return
        ask = null
        failure = null
        keyRefused = false
        phase = Phase.CONNECTING
        val gen = ++generation
        val sink = object : TermSink {
            override fun onOutput(data: ByteArray) {
                if (gen != generation) return
                terminal.emulator.feed(data)
                if (redrawPending.compareAndSet(false, true)) main.post {
                    redrawPending.set(false)
                    terminal.version++
                }
            }

            override fun onClosed() {
                main.post { if (gen == generation && phase == Phase.CONNECTED) phase = Phase.CLOSED }
            }
        }
        val pw = password
        val rem = rememberPw
        scope.launch {
            val out = withContext(sshThread) { core.openSSH(host.id, pw, trust, rem, cols.toLong(), rows.toLong(), sink) }
            if (gen != generation) return@launch
            val r = runCatching { json.decodeFromString(SshResult.serializer(), out) }.getOrDefault(SshResult(code = "error", message = "连接失败"))
            if (r.ok) {
                password = ""
                rememberPw = false
                phase = Phase.CONNECTED
                core.sshResize(cols.toLong(), rows.toLong())
                return@launch
            }
            when (r.code) {
                "need-password" -> ask = Ask.Password(r.message)
                "unknown-host" -> ask = Ask.UnknownHost(r.fingerprint, r.message)
                "host-changed" -> ask = Ask.HostChanged(r.fingerprint, r.message)
                else -> {
                    password = ""
                    rememberPw = false
                    keyRefused = r.code == "auth" && host.usesKey
                    failure = r.message.ifEmpty { "连接失败" }
                    phase = Phase.FAILED
                }
            }
        }
    }

    fun withPassword(pw: String, remember: Boolean = false) {
        password = pw
        rememberPw = remember
        connect()
    }

    fun trust(fingerprint: String) = connect(trust = fingerprint)

    fun forgetKeyAndRetry() {
        core.forgetSSHHostKey(host.id)
        connect()
    }

    fun close() {
        generation++
        password = ""
        rememberPw = false
        scope.launch(sshThread) { core.closeSSH() }
    }
}
