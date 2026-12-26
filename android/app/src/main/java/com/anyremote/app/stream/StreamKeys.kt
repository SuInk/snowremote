package com.anyremote.app.stream

/// A key of 快捷键. The iPhone app has the same ones in the same order (StreamKeys.swift).
data class StreamKey(val label: String, val name: String, val modifiers: List<String> = emptyList()) {
    companion object {
        private val CMD = listOf("cmd")

        /// ⌘ by itself: pressed, it stays down for the next key.
        val COMMAND = StreamKey("⌘", "cmd")

        /// The keys a phone lacks, ⌘ third, and the shortcuts after them.
        val all = listOf(
            StreamKey("Esc", "escape"), StreamKey("Tab", "tab"), COMMAND,
            StreamKey("⌫", "backspace"), StreamKey("↩", "enter"),
            StreamKey("←", "left"), StreamKey("↑", "up"), StreamKey("↓", "down"), StreamKey("→", "right"),
            StreamKey("⌘C", "c", CMD), StreamKey("⌘V", "v", CMD), StreamKey("⌘Z", "z", CMD), StreamKey("⌘A", "a", CMD),
            StreamKey("⌘K", "k", CMD), StreamKey("⌘Tab", "tab", CMD), StreamKey("⌘↩", "enter", CMD),
            StreamKey("^C", "c", listOf("ctrl")),
        )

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
