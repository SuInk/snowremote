package com.anyremote.app.term

import org.junit.Assert.assertEquals
import org.junit.Test

class TerminalUpTest {
    /// 40 lines of 10, of which the keyboard leaves 200 in sight.
    private fun up(now: Float, row: Int, shown: Float = 200f) = terminalUp(now, row, 10f, 400f, shown)

    @Test
    fun movesOnlyAsFarAsTheLineTypedInNeeds() {
        assertEquals(0f, up(0f, 3)) // a few lines at the top: nothing is hidden
        assertEquals(140f, up(0f, 30)) // with three lines below it
        assertEquals(200f, up(0f, 39)) // the last line: no further than the terminal goes
        assertEquals(140f, up(140f, 25)) // still in sight: it stays
        assertEquals(50f, up(140f, 5)) // back up
        assertEquals(0f, up(140f, 30, shown = 400f)) // the keyboard is gone
    }
}
