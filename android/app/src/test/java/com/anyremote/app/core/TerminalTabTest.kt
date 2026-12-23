package com.anyremote.app.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

// The same cases as the iPhone app's TerminalTabTests.swift.
class TerminalTabTest {
    private fun session(id: String, title: String, running: Boolean = true) = TermSession(sessionId = id, title = title, running = running)

    @Test fun sameNamesAreNumbered() {
        val all = listOf(session("a", "终端"), session("b", "Claude"), session("c", ""))
        assertEquals(listOf("终端 1", "Claude", "终端 2"), TerminalTab.all(all, all[0]).map { it.name })
    }

    @Test fun endedOnesAreLeftOutButTheOpenOneStays() {
        val all = listOf(session("a", "A", false), session("b", "B", false), session("c", "C"))
        assertEquals(listOf("b", "c"), TerminalTab.all(all, all[1]).map { it.id })
        assertEquals(listOf("c"), TerminalTab.all(emptyList(), all[2]).map { it.id })
    }

    @Test fun endingOneGoesToItsNeighbour() {
        val all = listOf(session("a", "A"), session("b", "B"), session("c", "C"))
        val tabs = TerminalTab.all(all, all[0])
        assertEquals("b", TerminalTab.after("a", tabs)?.sessionId)
        assertEquals("b", TerminalTab.after("c", tabs)?.sessionId)
        assertNull(TerminalTab.after("a", tabs.take(1)))
    }
}
