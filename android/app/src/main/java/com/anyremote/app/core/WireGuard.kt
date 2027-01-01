package com.anyremote.app.core

import android.content.SharedPreferences
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.serialization.Serializable
import mobilecore.Core
import mobilecore.Mobilecore
import java.io.File

/// The app's own WireGuard network (mobilecore WireGuardStart, Go's wireguard-go on a user-space
/// network stack): no WireGuard app and no VPN permission. The configuration's peers are the
/// computers to look for and reach; a computer whose configuration lists this phone lets it in
/// without a code.
@Serializable
data class WireGuardStatus(
    /// off, starting, running, error
    val state: String = "off",
    val error: String? = null,
    val addresses: List<String>? = null,
    val publicKey: String? = null,
    val peers: List<Peer>? = null,
) {
    @Serializable
    data class Peer(
        val name: String = "",
        val publicKey: String = "",
        val allowedIPs: List<String>? = null,
        val endpoint: String? = null,
        val online: Boolean = false,
        val lastHandshake: Long? = null,
    )

    val running: Boolean get() = state == "running"
}

/// file holds the configuration, with this phone's private key: in the app's own files, which no
/// other app reads and no backup takes.
class WireGuardModel(private val core: Core?, private val prefs: SharedPreferences, private val file: File, private val scope: CoroutineScope) {
    var status by mutableStateOf(WireGuardStatus())
        private set
    var on by mutableStateOf(prefs.getBoolean(KEY_ON, false))
        private set
    var config by mutableStateOf(runCatching { file.readText() }.getOrDefault(""))
        private set

    /// It finds and reaches computers too: no need for Tailscale or the account then.
    val inUse: Boolean get() = on && config.isNotBlank()

    fun startIfOn() {
        val c = core ?: return
        val conf = config
        if (!inUse) return
        scope.launch(Dispatchers.IO) { runCatching { c.wireGuardStart(conf) } }
    }

    fun turn(v: Boolean) {
        on = v
        prefs.edit().putBoolean(KEY_ON, v).apply()
        val c = core
        if (v) startIfOn() else scope.launch(Dispatchers.IO) { c?.wireGuardStop() }
    }

    /// Saves the configuration and joins it; the reason it can't be used otherwise.
    fun save(text: String): String? {
        val why = Mobilecore.wireGuardCheck(text)
        if (why.isNotEmpty()) return why
        runCatching {
            val tmp = File(file.path + ".new")
            tmp.writeText(text)
            check(tmp.renameTo(file)) { "无法保存配置" }
        }.onFailure { return it.message ?: "无法保存配置" }
        config = text
        turn(true)
        return null
    }

    /// EventWireGuard. Answers whether the network just came up.
    fun changed(payload: String): Boolean {
        val st = runCatching { json.decodeFromString(WireGuardStatus.serializer(), payload) }.getOrNull() ?: return false
        val was = status.running
        status = st
        return st.running && !was
    }

    companion object {
        private const val KEY_ON = "wireguardOn"

        /// A configuration to fill in, with a fresh key for this phone.
        fun template(): String {
            val keys = Mobilecore.wireGuardNewKey().split(" ")
            return """
                # 本机公钥：${keys.getOrElse(1) { "" }}
                # 请将此公钥添加到远端电脑或服务器 WireGuard 配置的 [Peer] 段中。
                [Interface]
                PrivateKey = ${keys.first()}
                Address = 10.8.0.3/24

                # 我的电脑
                [Peer]
                PublicKey = 电脑或服务器的公钥
                AllowedIPs = 10.8.0.0/24
                Endpoint = 电脑或服务器的地址:51820
                PersistentKeepalive = 25
            """.trimIndent() + "\n"
        }
    }
}
