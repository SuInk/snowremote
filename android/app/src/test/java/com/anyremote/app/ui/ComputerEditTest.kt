package com.anyremote.app.ui

import com.anyremote.app.core.ComputerPrefs
import com.anyremote.app.stream.ControlMode
import com.anyremote.app.stream.JoystickAction
import com.anyremote.app.stream.PortraitMode
import com.anyremote.app.stream.ScreenSize
import com.anyremote.app.stream.StreamQuality
import org.junit.Assert.assertEquals
import org.junit.Test

// The same cases as the iPhone app's ComputerEditTests.swift.
class ComputerEditTest {
    private val was = ComputerEdit("Mac", PortraitMode.REFLOW)

    @Test fun onlyWhatChangedIsKept() {
        val own = ComputerPrefs(quality = "hd")
        assertEquals(own, was.applied(own, was))
        assertEquals(own.copy(sound = false), was.copy(sound = false).applied(own, was))
        assertEquals(own.copy(clipboard = false), was.copy(clipboard = false).applied(own, was))
        assertEquals(ComputerPrefs(name = "家里的 Mac"), was.copy(name = " 家里的 Mac ").applied(ComputerPrefs(), was))
        assertEquals(ComputerPrefs(), was.copy(name = "").applied(ComputerPrefs(name = "Mac"), was))
    }

    @Test fun followClearsOverridesAndResetClearsAll() {
        val custom = was.copy(
            controlMode = ControlMode.JOYSTICK,
            joystickAction = JoystickAction.WASD,
            quality = StreamQuality.HD,
            sound = false,
        )
        assertEquals(4, custom.overrideCount)
        val saved = custom.applied(ComputerPrefs(), was)
        assertEquals(ComputerPrefs(controlMode = "joystick", joystickAction = "wasd", quality = "hd", sound = false), saved)
        val cleared = custom.clearOverrides()
        assertEquals(0, cleared.overrideCount)
        assertEquals(ComputerPrefs(), cleared.applied(saved, custom))
    }

    @Test fun theModeIsForDesktopAndWindows() {
        val picked = was.copy(mode = PortraitMode.FIT_WIDTH).applied(ComputerPrefs(), was)
        assertEquals(ComputerPrefs(mode = "FIT_WIDTH", windowMode = "FIT_WIDTH"), picked)
    }

    @Test fun customResolutionIsSavedWhenChanged() {
        val picked = was.copy(mode = PortraitMode.CUSTOM, size = ScreenSize(1920, 1080)).applied(ComputerPrefs(), was)
        assertEquals(ComputerPrefs(mode = "CUSTOM", windowMode = "CUSTOM", size = "1920x1080"), picked)
    }
}
