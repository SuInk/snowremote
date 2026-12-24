package com.anyremote.app.core

import kotlinx.serialization.Serializable
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.builtins.MapSerializer
import kotlinx.serialization.builtins.serializer

/// Every computer's, by host ID, as kept on the phone.
internal val savedTerminalsJson = MapSerializer(String.serializer(), ListSerializer(SavedTerminal.serializer()))

/// A terminal kept in the list: one started from this phone, or picked with 留在列表. 终端 lists them while
/// their computer isn't connected, so going back to one is a single tap. The iPhone app
/// (SavedTerminals.swift) does the same.
@Serializable
data class SavedTerminal(val id: String, val name: String) {
    companion object {
        /// The kept ones as they are now: those still running, names told apart by number.
        fun from(sessions: List<TermSession>, kept: Set<String>): List<SavedTerminal> {
            val list = sessions.filter { it.running }.map { SavedTerminal(it.sessionId, it.title.ifEmpty { "终端" }) }
            val count = list.groupingBy { it.name }.eachCount()
            val at = mutableMapOf<String, Int>()
            return list.map { t ->
                if (count.getValue(t.name) < 2) return@map t
                val n = (at[t.name] ?: 0) + 1
                at[t.name] = n
                t.copy(name = "${t.name} $n")
            }.filter { it.id in kept }
        }
    }
}
