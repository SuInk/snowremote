package com.anyremote.app.stream

import android.os.Handler
import android.os.Looper
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import com.anyremote.app.core.ConnectionState
import com.anyremote.app.core.StateSnapshot
import com.anyremote.app.core.json
import kotlinx.serialization.json.jsonObject
import kotlinx.serialization.json.jsonPrimitive
import kotlinx.serialization.json.long
import mobilecore.Core
import mobilecore.Listener
import mobilecore.Mobilecore

// A separate Go session and decoder for the second computer. Never forward
// clipboard, unlock, file or account events into the foreground model.
internal class SplitComputer(parent: Core, initial: StateSnapshot) {
    var snapshot by mutableStateOf(initial)
        private set
    var connected by mutableStateOf(true)
        private set
    var arranging by mutableStateOf(emptySet<Long>())
        private set
    var focusClicks by mutableStateOf(0)
        private set
    private val main = Handler(Looper.getMainLooper())
    private val listener = object : Listener {
        override fun onEvent(kind: String, payload: String) {
            main.post {
                runCatching {
                    when (kind) {
                        Mobilecore.EventSnapshot -> snapshot = json.decodeFromString(StateSnapshot.serializer(), payload)
                        Mobilecore.EventState -> connected = json.decodeFromString(ConnectionState.serializer(), payload).connected
                        Mobilecore.EventArranging -> {
                            val o = json.parseToJsonElement(payload).jsonObject
                            val id = o.getValue("window_id").jsonPrimitive.long
                            arranging = if (o["on"]?.jsonPrimitive?.content == "true") arranging + id else arranging - id
                        }
                        Mobilecore.EventTextFocus -> {
                            if (json.parseToJsonElement(payload).jsonObject["editable"]?.jsonPrimitive?.content == "true") focusClicks++
                        }
                        else -> Unit
                    }
                }
            }
        }
    }
    val core: Core? = parent.openSplit(initial.host.hostId, listener)?.let { split ->
        val state = runCatching { json.decodeFromString(ConnectionState.serializer(), split.stateJSON()) }.getOrNull()
        if (state?.connected == true && state.host.hostId == initial.host.hostId) split else {
            connected = false
            split.closeSplit()
            null
        }
    }
    fun close() { core?.closeSplit() }
}
