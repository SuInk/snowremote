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
}
