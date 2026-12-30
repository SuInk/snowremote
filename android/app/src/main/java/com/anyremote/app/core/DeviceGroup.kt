package com.anyremote.app.core

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable
import mobilecore.Core

const val ACCOUNT_SERVICE = "https://anyremote.0oq.net"

@Serializable
data class GroupDevice(
    @SerialName("device_id") val deviceId: String,
    @SerialName("device_name") val name: String,
    val platform: String,
    @SerialName("is_self") val isSelf: Boolean = false,
    val online: Boolean = false,
) {
    val isPhone: Boolean get() = platform == "ios" || platform == "android"
}

internal fun mergedDevices(members: List<GroupDevice>, account: List<AccountDevice>): List<GroupDevice> =
    (members + account.filter { it.deviceId.isNotEmpty() }.map {
        GroupDevice(it.deviceId, it.name, it.platform, it.isSelf)
    }).distinctBy { it.deviceId }

internal fun orderedDevices(devices: List<GroupDevice>, local: GroupDevice): List<GroupDevice> {
    val me = devices.firstOrNull { it.isSelf } ?: local
    return listOf(me) + devices.filterNot { it.isSelf || it.deviceId == me.deviceId || it.deviceId == local.deviceId }
        .sortedWith(compareBy<GroupDevice> { it.name }.thenBy { it.deviceId })
}

internal fun matchingDigits(raw: String) = raw.filter { it in '0'..'9' }.take(6)

@Serializable
data class GroupState(
    val phase: String = "",
    val expires: Long = 0,
    val devices: List<GroupDevice>? = null,
    val code: String = "",
    val request: String = "",
    val name: String = "",
    val message: String = "",
    val connected: Boolean = false,
)

class DeviceGroup(private val core: Core?) {
    var state by mutableStateOf<GroupState?>(null)
        private set
    val joined get() = !state?.devices.isNullOrEmpty()
    val online get() = joined && state?.connected == true

    init { core?.groupJSON()?.let(::update) }

    fun update(raw: String) {
        state = runCatching { json.decodeFromString(GroupState.serializer(), raw) }.getOrNull() ?: return
    }

    fun command(op: String, value: String = "") { core?.groupCommand(op, value) }
    fun removeDevice(device: GroupDevice) = command("remove", device.deviceId)
}
