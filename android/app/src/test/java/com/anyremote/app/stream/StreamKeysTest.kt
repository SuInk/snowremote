package com.anyremote.app.stream

import com.anyremote.app.core.AppEntry
import com.anyremote.app.core.HostInfo
import com.anyremote.app.core.StateSnapshot
import com.anyremote.app.core.WindowInfo
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/// The same cases as the iPhone app's StreamKeysTests.swift.
class StreamKeysTest {
    @Test fun commandIsThirdAndShortcutsComeLast() {
        for ((os, command) in listOf("darwin" to "⌘", "windows" to "Ctrl", "linux" to "Ctrl")) {
            val all = StreamKey.all(os)
            assertEquals(listOf("Esc", "Tab", command), all.take(3).map { it.label })
            assertEquals(1, all.count { it.isCommand })
            assertEquals(all.size, all.map { it.label }.toSet().size)
            assertTrue(all.dropWhile { it.modifiers.isEmpty() }.all { it.modifiers.isNotEmpty() })
        }
    }

    @Test fun aPCHasItsOwnKeys() {
        val windows = StreamKey.all("windows")
        val linux = StreamKey.all("linux")
        assertTrue((windows + linux).none { "⌘" in it.label })
        assertEquals(listOf("alt"), windows.first { it.label == "Alt+Tab" }.modifiers)
        assertEquals(StreamKey("Win", "escape", listOf("ctrl")), windows.last())
        assertTrue(linux.none { it.label == "Win" })
        assertEquals(StreamKey.all("darwin"), StreamKey.all(null))
        assertEquals(StreamKey.all("darwin"), StreamKey.all(""))
    }

    @Test fun commandGoesWithThePlainKeysOnly() {
        assertEquals(listOf("cmd"), StreamKey.held(emptyList()))
        assertEquals(listOf("ctrl"), StreamKey.held(listOf("ctrl")))
        assertEquals(listOf("cmd"), StreamKey.held(listOf("cmd")))
    }

    @Test fun aLetterTypedIsAKeyAndAWordIsNot() {
        assertEquals("s" to listOf("cmd"), StreamKey.typed("s")?.let { it.name to it.modifiers })
        assertEquals("z" to listOf("cmd", "shift"), StreamKey.typed("Z")?.let { it.name to it.modifiers })
        assertEquals("space", StreamKey.typed(" ")?.name)
        assertEquals(",", StreamKey.typed(",")?.name)
        assertNull(StreamKey.typed("你"))
        assertNull(StreamKey.typed("ok"))
        assertNull(StreamKey.typed(""))
    }

    @Test fun theAppInFrontIsTheOneWithTheFocusedWindow() {
        fun snapshot(front: Boolean, focused: String) = StateSnapshot(
            host = HostInfo(frontWindow = front),
            apps = listOf("a", "b").map { AppEntry(id = it, name = it, windows = listOf(WindowInfo(focused = it == focused))) },
        )
        assertEquals("b", snapshot(true, "b").frontApp?.id)
        assertNull(snapshot(true, "").frontApp)
        assertNull(snapshot(false, "b").frontApp) // it doesn't say when that changes
    }
}
