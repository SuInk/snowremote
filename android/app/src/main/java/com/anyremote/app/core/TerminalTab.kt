package com.anyremote.app.core

/// The computer's terminals as tabs: a name each, numbered where several are called the same.
data class TerminalTab(val session: TermSession, val name: String) {
    val id: String get() = session.sessionId

    companion object {
        /// The running ones, and the open one even when it has ended.
        fun all(sessions: List<TermSession>, open: TermSession): List<TerminalTab> {
            val shown = sessions.filter { it.running || it.sessionId == open.sessionId }
                .let { l -> if (l.any { it.sessionId == open.sessionId }) l else l + open }
            fun title(s: TermSession) = s.title.ifEmpty { "终端" }
            val counts = shown.groupingBy(::title).eachCount()
            val seen = mutableMapOf<String, Int>()
            return shown.map { s ->
                val t = title(s)
                val n = (seen[t] ?: 0) + 1
                seen[t] = n
                TerminalTab(s, if (counts.getValue(t) > 1) "$t $n" else t)
            }
        }

        /// Where to go when one is ended: the one after it, else the one before, else nowhere.
        fun after(id: String, tabs: List<TerminalTab>): TermSession? {
            val i = tabs.indexOfFirst { it.id == id }
            if (i < 0) return null
            return (tabs.getOrNull(i + 1) ?: tabs.getOrNull(i - 1))?.session
        }
    }
}
