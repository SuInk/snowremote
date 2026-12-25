package com.anyremote.app.stream

/// The phone keyboard's own way to move the caret (sliding on Gboard's space bar, for one). Such a
/// keyboard moves the caret of the text box, and in an empty one it has nowhere to go. So the box is
/// never quite empty: characters nobody sees lie on both sides of what is typed, and while nothing is,
/// the caret's way over them goes to the computer as arrow keys, and one deleted as a backspace.
object CaretPad {
    const val SIDE = 200
    private const val PAD = '\u200B'
    val blank = PAD.toString().repeat(SIDE * 2)

    /// What was typed.
    fun strip(s: String) = s.filter { it != PAD }

    /// The computer's keys for a change of the box while nothing is typed: its length and where the caret
    /// was, before and after.
    fun keys(lengthWas: Int, caretWas: Int, length: Int, caret: Int): List<String> {
        if (length < lengthWas) return listOf("backspace") // one, however much a keyboard took at once
        val d = caret - caretWas
        // Further at once is a tap in the box, not a slide.
        if (length != lengthWas || d == 0 || d !in -20..20) return emptyList()
        return List(if (d < 0) -d else d) { if (d < 0) "left" else "right" }
    }

    /// The caret kept in what is typed: from its first letter to past its last.
    fun held(s: String, caret: Int): Int {
        val from = s.indexOfFirst { it != PAD }
        return if (from < 0) caret else caret.coerceIn(from, s.indexOfLast { it != PAD } + 1)
    }
}
