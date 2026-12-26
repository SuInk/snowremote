package com.anyremote.app.stream

import com.anyremote.app.core.ComputerPrefs
import com.anyremote.app.core.json
import org.junit.Assert.assertEquals
import org.junit.Test

// The same cases as the iPhone app's DisplayModeTests.swift.
class DisplayModeTest {
    @Test fun aRatioFromBeforeIsTheComputersOwnShape() {
        // Up to 0.2.11 there were sizes to pick; their settings still open.
        val own = json.decodeFromString<ComputerPrefs>("""{"mode":"FIT_WIDTH","screen":"1440x900","windowScreen":"1280x720","turned":true}""")
        assertEquals(PortraitMode.FIT_WIDTH, PortraitMode.desktop(own.mode))
        assertEquals("跟随电脑", PortraitMode.FIT_WIDTH.title)
        assertEquals(true, own.turned)
        assertEquals(listOf(DisplayItem.REFLOW, DisplayItem.FILL, DisplayItem.ROOM, DisplayItem.TURN), DisplayLayout.of("reflow,-fitWidth,ratio,turn,-quality").visible)
    }
}
