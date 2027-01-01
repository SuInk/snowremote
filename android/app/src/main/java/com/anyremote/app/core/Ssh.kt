package com.anyremote.app.core

import android.content.SharedPreferences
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
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import kotlinx.serialization.builtins.ListSerializer
import mobilecore.Core
import mobilecore.Mobilecore
import mobilecore.SSHSink
import mobilecore.SSHKeyVault
import kotlinx.coroutines.asCoroutineDispatcher
import kotlinx.serialization.json.Json
import java.util.concurrent.Executors
import java.util.concurrent.atomic.AtomicBoolean

private val sshJson = Json { encodeDefaults = true; ignoreUnknownKeys = true }

/// Opening and closing SSH terminals, one after another: a close never lands on the terminal
/// opened after it.
private val sshThread = Executors.newSingleThreadExecutor { Thread(it, "ssh").apply { isDaemon = true } }.asCoroutineDispatcher()

internal class PhoneSSHKeyVault(private val prefs: SharedPreferences) : SSHKeyVault {
    override fun readKey(slot: String): String =
        if (slot.startsWith("ssh.private.")) SessionVault.load(prefs, slot).orEmpty() else ""

    override fun writeKey(slot: String, value: String): Boolean {
        if (!slot.startsWith("ssh.private.")) return false
        return if (value.isEmpty()) prefs.edit().remove(slot).commit() else SessionVault.save(prefs, value, slot)
    }
}

/// A server reached over SSH, as the core keeps it (mobilecore/ssh.go).
@Serializable
data class SshHost(
    val id: String = "",
    val name: String = "",
    val addr: String = "",
    val port: Int = 22,
    val user: String = "",
    val auth: String = "key", // "key", "private" or "password"
    val label: String = "",
    val target: String = "",
    val kind: String = "ssh", // "ssh", "vnc" or "rdp"
) {
    val usesKey: Boolean get() = auth == "key" && !isDesktop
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

    fun matches(query: String) = query.isEmpty() || displayTitle.contains(query, true) ||
        label.contains(query, true) || addr.contains(query, true) || kind.contains(query, true)

    val summaryText: String
        get() = when {
            isDesktop -> say("$kindLabel · 远程桌面", "$kindLabel · Remote desktop")
            auth == "private" -> say("SSH · 私钥", "SSH · Private key")
            usesKey -> say("SSH · 本机密钥", "SSH · Local key")
            else -> say("SSH · 密码登录", "SSH · Password")
        }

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

/// What an ssh command pasted into the add-server form says (mobilecore.ParseSSHCommand).
@Serializable
data class SshCommandTarget(
    val ok: Boolean = false,
    val addr: String = "",
    val port: Int = 0,
    val user: String = "",
    @kotlinx.serialization.SerialName("key_file") val keyFile: String = "",
    val message: String = "",
) {
    companion object {
        fun parse(text: String): SshCommandTarget =
            runCatching { sshJson.decodeFromString(serializer(), Mobilecore.parseSSHCommand(text)) }.getOrDefault(SshCommandTarget())
    }
}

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
    suspend fun save(h: SshHost, privateKey: String, passphrase: String, saved: (SshHost) -> Unit = {}): String? {
        val c = core ?: return "SnowRemote 核心未就绪"
        val body = sshJson.encodeToString(SshHost.serializer(), h)
        var kept = ""
        val err = withContext(Dispatchers.IO) {
            try { kept = c.saveSSHHostWithKey(body, privateKey, passphrase); null } catch (e: Exception) { e.message ?: "保存失败" }
        }
        reload()
        if (err == null) runCatching { sshJson.decodeFromString(SshHost.serializer(), kept) }.onSuccess(saved)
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

    /// Installs this device's SSH public key onto the currently connected SSH server.
    suspend fun installPublicKey(): SshInstallKeyResult {
        val c = core ?: return SshInstallKeyResult(message = say("未连接到服务器", "Not connected to server"))
        return withContext(Dispatchers.IO) {
            val raw = c.installSSHPublicKey()
            runCatching { sshJson.decodeFromString(SshInstallKeyResult.serializer(), raw) }
                .getOrElse { SshInstallKeyResult(message = raw.ifBlank { say("添加失败", "Failed to add public key") }) }
        }
    }

    fun open(h: SshHost, password: String = "", remember: Boolean = true) {
        val c = core ?: return
        session?.close()
        session = null
        desktop?.close()
        desktop = null
        if (h.isDesktop) desktop = DesktopSession(h, c, scope, password, remember)
        else session = SshSession(h, c, scope, password, remember)
    }

    fun close() {
        session?.close()
        session = null
        desktop?.close()
        desktop = null
    }
}

@Serializable
data class SshInstallKeyResult(
    val ok: Boolean = false,
    @SerialName("already_exists") val alreadyExists: Boolean = false,
    val path: String = "",
    val message: String = "",
)

/// Quick reusable SSH command snippet stored locally on the phone.
@Serializable
data class SshSnippet(
    val id: String,
    val title: String,
    val command: String,
)

object SshSnippets {
    const val KEY = "sshSnippets"

    val defaults: List<SshSnippet>
        get() = listOf(
            SshSnippet("tmux", "tmux", "tmux attach || tmux"),
            SshSnippet("top", say("进程监控", "Processes"), "htop || top"),
            SshSnippet("docker", "Docker", "docker ps"),
            SshSnippet("disk", say("磁盘空间", "Disk free"), "df -h"),
            SshSnippet("git", "Git Status", "git status -sb"),
            SshSnippet("ports", say("监听端口", "Listening ports"), "ss -tulpn 2>/dev/null || netstat -an | head -n 30"),
        )

    fun decode(raw: String): List<SshSnippet> {
        if (raw.isBlank()) return defaults
        return runCatching { sshJson.decodeFromString(ListSerializer(SshSnippet.serializer()), raw) }
            .getOrElse { defaults }
    }

    fun encode(list: List<SshSnippet>): String =
        runCatching { sshJson.encodeToString(ListSerializer(SshSnippet.serializer()), list) }.getOrDefault("")

    fun add(title: String, command: String, raw: String): String {
        val cleanCmd = command.trim()
        if (cleanCmd.isEmpty()) return raw
        val cleanTitle = title.trim().ifEmpty { cleanCmd }
        val next = decode(raw) + SshSnippet(java.util.UUID.randomUUID().toString(), cleanTitle, cleanCmd)
        return encode(next)
    }

    fun remove(id: String, raw: String): String =
        encode(decode(raw).filterNot { it.id == id })
}

/// One SSH terminal: connecting (with the questions that takes), connected, or ended.
@Serializable
internal data class SshStats(
    val ok: Boolean = false,
    val error: String = "",
    val hostname: String = "",
    val system: String = "",
    val usage: Boolean = false,
    val uptime_s: Double = 0.0,
    val cpu: Double = -1.0,
    val cores: Int = 0,
    val load1: Double = 0.0,
    val load5: Double = 0.0,
    val load15: Double = 0.0,
    val mem_used: Long = 0,
    val mem_total: Long = 0,
    val swap_used: Long = 0,
    val swap_total: Long = 0,
    val disk_used: Long = 0,
    val disk_total: Long = 0,
    val rx_rate: Double = 0.0,
    val tx_rate: Double = 0.0,
    val rx_total: Long = 0,
    val tx_total: Long = 0,
) {
    val hasLiveMetrics: Boolean get() = ok && usage

    val cpuFraction: Float?
        get() = if (cpu.isFinite() && cpu >= 0.0) (cpu / 100.0).toFloat().coerceIn(0f, 1f) else null

    val memFraction: Float?
        get() = fraction(mem_used, mem_total)

    val diskFraction: Float?
        get() = fraction(disk_used, disk_total)

    fun summary(): String {
        if (!ok) return "无法获取服务器状态：$error"
        if (!usage) return "仅支持显示 Linux 与 macOS 服务器的资源占用"
        fun percent(value: Double) = if (!value.isFinite() || value < 0) "—" else "${value.toInt().coerceAtMost(100)}%"
        fun fracStr(used: Long, total: Long) = if (total > 0) percent(used * 100.0 / total) else "—"
        return "CPU ${percent(cpu)}   内存 ${fracStr(mem_used, mem_total)}   磁盘 ${fracStr(disk_used, disk_total)}   ↓ ${formatRate(rx_rate)}   ↑ ${formatRate(tx_rate)}"
    }

    companion object {
        fun fraction(used: Long, total: Long): Float? =
            if (total > 0L) (used.toDouble() / total.toDouble()).toFloat().coerceIn(0f, 1f) else null

        fun formatBytes(bytes: Double): String {
            val clamped = if (bytes.isFinite() && bytes > 0.0) bytes else 0.0
            if (clamped < 1024.0) return "${clamped.toLong()} B"
            val units = arrayOf("KB", "MB", "GB", "TB")
            var v = clamped / 1024.0
            var idx = 0
            while (v >= 1024.0 && idx < units.lastIndex) {
                v /= 1024.0
                idx++
            }
            return if (v >= 100.0) "%.0f %s".format(v, units[idx]) else "%.1f %s".format(v, units[idx])
        }

        fun formatRate(bytesPerSec: Double): String = formatBytes(bytesPerSec) + "/s"

        fun formatUptime(seconds: Double): String {
            val total = if (seconds.isFinite() && seconds > 0.0) seconds.toLong() else 0L
            if (total <= 0L) return "—"
            val days = total / 86400L
            val hours = (total % 86400L) / 3600L
            val mins = (total % 3600L) / 60L
            return when {
                days > 0L -> say("$days 天 $hours 小时", "${days}d ${hours}h")
                hours > 0L -> say("$hours 小时 $mins 分", "${hours}h ${mins}m")
                else -> say("${maxOf(1L, mins)} 分钟", "${maxOf(1L, mins)}m")
            }
        }
    }
}

class SshSession(
    val host: SshHost, private val core: Core, private val scope: CoroutineScope,
    initialPassword: String, remember: Boolean,
) {
    enum class Phase { WAITING, CONNECTING, CONNECTED, RECONNECTING, CLOSED, FAILED }

    internal suspend fun stats(): SshStats = withContext(Dispatchers.IO) {
        runCatching { sshJson.decodeFromString(SshStats.serializer(), core.sshStatsJSON()) }
            .getOrElse { SshStats(error = "请稍后重试") }
    }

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
    /// Which try to reconnect is next or under way, while RECONNECTING.
    var attempt by mutableStateOf(0)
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
    private var pendingTrust = ""
    // Only for the questions of one connect (a password asked, then the fingerprint): never kept.
    private var password = initialPassword
    var rememberPw = remember
        private set

    /// The terminal's size, from its view; the first one starts connecting.
    fun sized(c: Int, r: Int) {
        if (c == cols && r == rows) return
        cols = c; rows = r
        terminal.emulator.resize(c, r)
        terminal.version++
        if (phase == Phase.CONNECTED || phase == Phase.RECONNECTING) core.sshResize(c.toLong(), r.toLong())
        if (phase == Phase.WAITING) {
            val t = pendingTrust
            pendingTrust = ""
            connect(t)
        }
    }

    fun connect(trust: String = "") {
        if (cols == 0) {
            pendingTrust = trust
            ask = null
            phase = Phase.WAITING
            return
        }
        ask = null
        failure = null
        keyRefused = false
        phase = Phase.CONNECTING
        val gen = ++generation
        var early: (() -> Unit)? = null // heard before openSSH returned
        val sink = object : SSHSink {
            override fun onOutput(data: ByteArray) {
                if (gen != generation) return
                terminal.emulator.feed(data)
                if (redrawPending.compareAndSet(false, true)) main.post {
                    redrawPending.set(false)
                    terminal.version++
                }
            }

            override fun onState(name: String, tries: Long, result: String) {
                main.post {
                    if (gen != generation) return@post
                    val apply = { linkChanged(name, tries.toInt(), result) }
                    if (phase == Phase.CONNECTING) early = apply else apply()
                }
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
                phase = Phase.CONNECTED
                core.sshResize(cols.toLong(), rows.toLong())
                early?.invoke()
                return@launch
            }
            refused(r)
        }
    }

    private fun refused(r: SshResult) {
        when (r.code) {
            "need-password" -> {
                password = ""
                ask = Ask.Password(r.message)
            }
            "unknown-host" -> ask = Ask.UnknownHost(r.fingerprint, r.message)
            "host-changed" -> ask = Ask.HostChanged(r.fingerprint, r.message)
            else -> {
                password = ""
                keyRefused = r.code == "auth" && host.usesKey
                failure = r.message.ifEmpty { "连接失败" }
                phase = Phase.FAILED
            }
        }
    }

    /// The open terminal's connection dropped, is back, or ended for good (mobilecore.SSHSink).
    private fun linkChanged(name: String, tries: Int, result: String) {
        if (phase != Phase.CONNECTED && phase != Phase.RECONNECTING) return
        when (name) {
            "open" -> phase = Phase.CONNECTED
            "reconnecting" -> { attempt = tries; phase = Phase.RECONNECTING }
            else -> {
                val r = runCatching { json.decodeFromString(SshResult.serializer(), result) }.getOrNull()
                if (r != null && r.code != "error") {
                    phase = Phase.CONNECTING // as the first time: the questions show over it
                    refused(r)
                } else {
                    // Out of reach, or the shell ended: what the terminal printed stays readable.
                    failure = r?.message
                    phase = Phase.CLOSED
                }
            }
        }
    }

    /// The app is back in front, or the user asks to reconnect now.
    fun wake() {
        if (phase == Phase.CONNECTED || phase == Phase.RECONNECTING) core.wakeSSH()
    }

    /// Gives up on reconnecting.
    fun stopReconnecting() {
        scope.launch(sshThread) { core.closeSSH() }
    }

    fun runSnippet(command: String, execute: Boolean = true) {
        if (phase != Phase.CONNECTED) return
        terminal.ctrl = false
        terminal.alt = false
        val payload = if (execute) "$command\r" else command
        core.sshWrite(payload.toByteArray())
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
