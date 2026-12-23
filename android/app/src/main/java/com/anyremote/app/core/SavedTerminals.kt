package com.anyremote.app.core

import kotlinx.serialization.Serializable
import kotlinx.serialization.builtins.ListSerializer
import kotlinx.serialization.builtins.MapSerializer
import kotlinx.serialization.builtins.serializer

/// Every computer's, by host ID, as kept on the phone.
internal val savedTerminalsJson = MapSerializer(String.serializer(), ListSerializer(SavedTerminal.serializer()))

/// A terminal that ran on a computer when it was last connected. 终端 lists them while no computer is
/// connected, so going back to one is a single tap. The iPhone app (SavedTerminals.swift) and the Mac
/// (last_terminals.go) keep the same.
@Serializable
data class SavedTerminal(val id: String, val name: String) {
    companion object {
        /// How many are kept of a computer, the newest ones.
        const val LIMIT = 8

        /// What to keep of a computer's sessions: the running ones, names told apart by number.
        fun from(sessions: List<TermSession>): List<SavedTerminal> {
            val list = sessions.filter { it.running }.map { SavedTerminal(it.sessionId, it.title.ifEmpty { "终端" }) }
            val count = list.groupingBy { it.name }.eachCount()
            val at = mutableMapOf<String, Int>()
            return list.map { t ->
                if (count.getValue(t.name) < 2) return@map t
                val n = (at[t.name] ?: 0) + 1
                at[t.name] = n
                t.copy(name = "${t.name} $n")
            }.takeLast(LIMIT)
        }
    }
}
