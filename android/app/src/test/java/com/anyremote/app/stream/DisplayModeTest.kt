package com.anyremote.app.stream

import com.anyremote.app.core.ComputerPrefs
import com.anyremote.app.core.json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

// The same cases as the iPhone app's DisplayModeTests.swift.
class DisplayModeTest {
    @Test fun aRatioFromBeforeIsTheComputersOwnShape() {
        // Up to 0.2.11 there were sizes to pick; their settings still open.
        val own = json.decodeFromString<ComputerPrefs>("""{"mode":"FIT_WIDTH","screen":"1440x900","windowScreen":"1280x720","turned":true}""")
        assertEquals(PortraitMode.FIT_WIDTH, PortraitMode.desktop(own.mode))
        assertEquals("跟随电脑", PortraitMode.FIT_WIDTH.title)
        assertEquals(true, own.turned)
    }

    @Test fun aWayThatIsGoneFollowsThePhone() {
        assertEquals(PortraitMode.REFLOW, PortraitMode.desktop("HANDHELD"))
        assertEquals(PortraitMode.CUSTOM, PortraitMode.desktop("CUSTOM"))
    }

    @Test fun aSizeOfOnesOwn() {
        assertEquals(ScreenSize(1440, 900), ScreenSize.of(null))
        assertEquals(ScreenSize(1500, 1000), ScreenSize.of("1501x1000")) // even, as the computer makes them
        assertEquals("560x1920", ScreenSize.typed("560", "1920")?.saved)
        for ((w, h) in listOf("559" to "900", "1440" to "1921", "" to "900", "1e3" to "900")) assertEquals(null, ScreenSize.typed(w, h))
        assertEquals(ScreenSize.STANDARD, ScreenSize.of("9x9"))
    }

    @Test fun screenRoomShapesSingleWindowReflowAndWideFill() {
        val largeP = ScreenRoom.LARGE.windowReflow(393, 760)
        val mediumP = ScreenRoom.MEDIUM.windowReflow(393, 760)
        val wideP = ScreenRoom.WIDE.windowReflow(393, 760)
        assertEquals(420.0, largeP.first, 0.01)
        assertEquals(500.0, mediumP.first, 0.01)
        assertEquals(600.0, wideP.first, 0.01)
        assertTrue(largeP.second < mediumP.second && mediumP.second < wideP.second)

        val largeL = ScreenRoom.LARGE.windowReflow(852, 393)
        val mediumL = ScreenRoom.MEDIUM.windowReflow(852, 393)
        val wideL = ScreenRoom.WIDE.windowReflow(852, 393)
        assertEquals(520.0, largeL.second, 0.01)
        assertEquals(600.0, mediumL.second, 0.01)
        assertEquals(720.0, wideL.second, 0.01)
        assertTrue(largeL.first < mediumL.first && mediumL.first < wideL.first)

        val largeFill = WideFill.height(800f, 393f, 760f, ScreenRoom.LARGE)
        val mediumFill = WideFill.height(800f, 393f, 760f, ScreenRoom.MEDIUM)
        val wideFill = WideFill.height(800f, 393f, 760f, ScreenRoom.WIDE)
        assertTrue(largeFill < mediumFill && mediumFill < wideFill)
    }
}
