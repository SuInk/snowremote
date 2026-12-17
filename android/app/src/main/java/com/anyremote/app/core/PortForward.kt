package com.anyremote.app.core

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import mobilecore.Core

/// A port on the computer forwarded to this phone, as the core lists it.
@Serializable
data class PortForward(
    @SerialName("host_id") val hostId: String = "",
    @SerialName("host_name") val hostName: String = "",
    @SerialName("remote_port") val remotePort: Int = 0,
    @SerialName("local_port") val localPort: Int = 0,
    val connections: Int = 0,
    @SerialName("last_error") val lastError: String = "",
) {
    val url: String get() = "http://127.0.0.1:$localPort"
}

@Serializable
private data class ForwardResult(
    @SerialName("local_port") val localPort: Int = 0,
    val error: String = "",
)

/// Opens what a computer serves to itself on this phone, through the encrypted connection.
class PortForwardModel(private val core: Core?) {
    var sheet by mutableStateOf(false)
    var forwards by mutableStateOf<List<PortForward>>(emptyList())
        private set

    /// Forwards remotePort; the new local port, or the error.
    fun add(remotePort: Int): Result<Int> {
        val core = core ?: return Result.failure(Exception("未连接"))
        val r = runCatching { json.decodeFromString(ForwardResult.serializer(), core.forwardPort(remotePort.toLong())) }
            .getOrElse { return Result.failure(it) }
        if (r.error.isNotEmpty()) return Result.failure(Exception(r.error))
        reload()
        return Result.success(r.localPort)
    }

    fun stop(f: PortForward) { core?.stopForward(f.localPort.toLong()); reload() }

    /// Forwarded ports listen on this phone's loopback, where other apps could reach them.
    fun stopAll() { core?.stopAllForwards(); forwards = emptyList() }

    fun reload() {
        val list = runCatching { json.decodeFromString(ListSerializerPF, core?.forwardsJSON() ?: return) }.getOrNull() ?: return
        if (list != forwards) forwards = list
    }
}

private val ListSerializerPF = kotlinx.serialization.builtins.ListSerializer(PortForward.serializer())
