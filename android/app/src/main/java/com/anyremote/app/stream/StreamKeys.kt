package com.anyremote.app.stream

/// A key of 快捷键. The iPhone app has the same ones in the same order (StreamKeys.swift).
data class StreamKey(val label: String, val name: String, val modifiers: List<String> = emptyList()) {
    /// ⌘ by itself, Ctrl on a PC (a Windows or Linux computer reads "cmd" as Ctrl): pressed, it stays
    /// down for the next key.
    val isCommand: Boolean get() = name == "cmd"

    companion object {
        private val CMD = listOf("cmd")

        /// The keys a phone lacks, ⌘ third, and the shortcuts after them, as the keyboard of a computer
        /// with this system has them. One that doesn't say its system is taken for a Mac.
        fun all(os: String?): List<StreamKey> = when (os) { "windows" -> windows; "linux" -> linux; else -> mac }

        /// A computer with this system has Ctrl, Alt and Win, not ⌘.
        fun pc(os: String?): Boolean = os == "windows" || os == "linux"

        private fun plain(command: String) = listOf(
            StreamKey("Esc", "escape"), StreamKey("Tab", "tab"), StreamKey(command, "cmd"),
            StreamKey("⌫", "backspace"), StreamKey("↩", "enter"),
            StreamKey("←", "left"), StreamKey("↑", "up"), StreamKey("↓", "down"), StreamKey("→", "right"),
        )

        private val mac = plain("⌘") + listOf(
            StreamKey("⌘C", "c", CMD), StreamKey("⌘V", "v", CMD), StreamKey("⌘Z", "z", CMD), StreamKey("⌘A", "a", CMD),
            StreamKey("⌘K", "k", CMD), StreamKey("⌘Tab", "tab", CMD), StreamKey("⌘↩", "enter", CMD),
            StreamKey("^C", "c", listOf("ctrl")),
        )

        private val linux = plain("Ctrl") + listOf(
            StreamKey("Ctrl+C", "c", CMD), StreamKey("Ctrl+V", "v", CMD), StreamKey("Ctrl+Z", "z", CMD), StreamKey("Ctrl+A", "a", CMD),
            StreamKey("Ctrl+K", "k", CMD), StreamKey("Alt+Tab", "tab", listOf("alt")), StreamKey("Ctrl+↩", "enter", CMD),
        )

        /// Win opens the Start menu, by Ctrl+Esc: a computer needs no update for it.
        private val windows = linux + StreamKey("Win", "escape", listOf("ctrl"))

        /// What a key is pressed with while ⌘ is held: a shortcut keeps its own.
        fun held(modifiers: List<String>): List<String> = modifiers.ifEmpty { CMD }

        /// The key that text typed while ⌘ is held stands for; null when it is no single key (a word, Chinese).
        fun typed(text: String): StreamKey? {
            val c = text.singleOrNull() ?: return null
            if (c !in ' '..'~') return null
            if (c == ' ') return StreamKey("⌘", "space", CMD)
            return StreamKey("⌘", c.lowercase(), if (c in 'A'..'Z') CMD + "shift" else CMD)
        }
    }
}
