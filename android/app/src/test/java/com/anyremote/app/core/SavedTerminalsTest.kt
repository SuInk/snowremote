package com.anyremote.app.core

import org.junit.Assert.assertEquals
import org.junit.Test

// The same cases as the iPhone app's SavedTerminalsTests.swift and the Mac's last_terminals_test.go.
class SavedTerminalsTest {
    private fun session(id: String, title: String, running: Boolean = true) = TermSession(sessionId = id, title = title, running = running)

    @Test fun runningOnesAreKeptAndSameNamesNumbered() {
        val got = SavedTerminal.from(listOf(session("a", "终端"), session("b", "Claude"), session("c", "旧的", false), session("d", "")))
        assertEquals(listOf("a", "b", "d"), got.map { it.id })
        assertEquals(listOf("终端 1", "Claude", "终端 2"), got.map { it.name })
    }

    @Test fun onlyTheNewestAreKept() {
        val got = SavedTerminal.from("abcdefghij".map { session(it.toString(), it.toString()) })
        assertEquals("cdefghij", got.joinToString("") { it.id })
    }
}
