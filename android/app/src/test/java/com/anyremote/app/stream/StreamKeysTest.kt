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
        assertEquals(listOf("Esc", "Tab", "⌘"), StreamKey.all.take(3).map { it.label })
        assertTrue(StreamKey.all.dropWhile { it.modifiers.isEmpty() }.all { it.modifiers.isNotEmpty() })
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
