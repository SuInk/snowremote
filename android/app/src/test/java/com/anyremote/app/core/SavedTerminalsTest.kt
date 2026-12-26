package com.anyremote.app.core

import org.junit.Assert.assertEquals
import org.junit.Test

// The same cases as the iPhone app's SavedTerminalsTests.swift.
class SavedTerminalsTest {
    private fun session(id: String, title: String, running: Boolean = true) = TermSession(sessionId = id, title = title, running = running)

    @Test fun runningOnesAreKeptAndSameNamesNumbered() {
        val got = SavedTerminal.from(listOf(session("a", "终端"), session("b", "Claude"), session("c", "旧的", false), session("d", "")), setOf("a", "b", "c", "d"))
        assertEquals(listOf("a", "b", "d"), got.map { it.id })
        assertEquals(listOf("终端 1", "Claude", "终端 2"), got.map { it.name })
    }

    @Test fun onlyTheAddedAreKept() {
        val now = listOf(session("a", "终端"), session("b", "终端"), session("c", "Claude"))
        assertEquals(emptyList<SavedTerminal>(), SavedTerminal.from(now, emptySet()))
        // Named as the list names it while connected; one that ended elsewhere is gone.
        assertEquals(listOf(SavedTerminal("b", "终端 2")), SavedTerminal.from(now, setOf("b", "ended")))
    }

    @Test fun addedAppsStayListedWhenClosed() {
        val open = listOf(SeenApp("qq", "QQ"))
        val before = listOf(SeenApp("qq", "QQ"), SeenApp("word", "Word"), SeenApp("mail", "邮件"))
        assertEquals(listOf("qq", "word"), SeenApp.keeping(open, before, listOf("word")).map { it.id })
    }

    @Test fun lastOpenComesBeforeTheTitle() {
        assertEquals("上次开着", SeenApp("qq", "QQ").lastOpen)
        assertEquals("上次开着 · 收件箱", SeenApp("mail", "邮件", "收件箱").lastOpen)
    }
}
