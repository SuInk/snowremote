package com.anyremote.app.ui

import com.anyremote.app.core.ComputerPrefs
import com.anyremote.app.stream.PortraitMode
import com.anyremote.app.stream.StreamQuality
import org.junit.Assert.assertEquals
import org.junit.Test

// The same cases as the iPhone app's ComputerEditTests.swift.
class ComputerEditTest {
    private val was = ComputerEdit("Mac", PortraitMode.REFLOW, "native", StreamQuality.AUTO, sound = true, privacy = true)

    @Test fun onlyWhatChangedIsKept() {
        val own = ComputerPrefs(quality = "hd")
        assertEquals(own, was.applied(own, was))
        assertEquals(own.copy(sound = false), was.copy(sound = false).applied(own, was))
        assertEquals(ComputerPrefs(name = "家里的 Mac"), was.copy(name = " 家里的 Mac ").applied(ComputerPrefs(), was))
        assertEquals(ComputerPrefs(), was.copy(name = "").applied(ComputerPrefs(name = "Mac"), was))
    }

    @Test fun theModeIsForDesktopAndWindows() {
        val picked = was.copy(mode = PortraitMode.FIT_WIDTH, screen = "1440x900").applied(ComputerPrefs(), was)
        assertEquals(ComputerPrefs(mode = "FIT_WIDTH", windowMode = "FIT_WIDTH", screen = "1440x900", windowScreen = "1440x900"), picked)
        // Phone-shaped again: no resolution of its own.
        val back = was.copy(mode = PortraitMode.FIT_WIDTH, screen = "1440x900")
        assertEquals(ComputerPrefs(mode = "REFLOW", windowMode = "REFLOW"), back.copy(mode = PortraitMode.REFLOW).applied(picked, back))
    }
}
