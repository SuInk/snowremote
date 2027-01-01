package com.anyremote.app.stream

import com.anyremote.app.core.HostInfo
import com.anyremote.app.core.json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class InputBlockedTest {
    @Test
    fun readsWhatBlocksTheInput() {
        assertEquals("白银之城", json.decodeFromString<HostInfo>("""{"host_id":"a","input_blocked_by":"白银之城"}""").inputBlockedBy)
        assertEquals("", json.decodeFromString<HostInfo>("""{"host_id":"a"}""").inputBlockedBy) // an older computer
    }

    @Test
    fun saysWhichWindow() {
        assertTrue(!blockedReason("?").contains("?"))
        assertTrue(blockedReason("白银之城").contains("「白银之城」"))
        assertTrue(blockedReason("长".repeat(40)).contains("「" + "长".repeat(23) + "…」"))
    }
}
