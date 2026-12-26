package com.anyremote.app.ui

import com.anyremote.app.core.Say
import com.anyremote.app.ui.SetupSteps.Way
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/// The same cases as the iPhone app's SetupGuideTests.swift.
class SetupGuideTest {
    @Test fun chineseAnywhereInTheLanguagesIsChinese() {
        assertFalse(Say.inEnglish(listOf("zh")))
        assertFalse(Say.inEnglish(listOf("en", "zh")))
        assertFalse(Say.inEnglish(emptyList()))
        assertTrue(Say.inEnglish(listOf("en")))
        assertTrue(Say.inEnglish(listOf("fr", "en")))
    }

    @Test fun wayFollowsTheSignIn() {
        assertEquals(Way.WIFI, SetupSteps.way(signedIn = false, tailscale = false))
        assertEquals(Way.ACCOUNT, SetupSteps.way(signedIn = true, tailscale = false))
        assertEquals(Way.ACCOUNT, SetupSteps.way(signedIn = true, tailscale = true))
        assertEquals(Way.TAILSCALE, SetupSteps.way(signedIn = false, tailscale = true))
    }

    @Test fun secondStep() {
        assertEquals("电脑和手机连同一个 Wi-Fi", SetupSteps.second(Way.WIFI, english = false))
        assertEquals("Put both on the same Wi-Fi", SetupSteps.second(Way.WIFI, english = true))
        // Signed in or not, the same Wi-Fi does it too.
        for (way in listOf(Way.ACCOUNT, Way.TAILSCALE)) {
            assertTrue(SetupSteps.second(way, english = false).contains("同一个 Wi-Fi"))
            assertTrue(SetupSteps.second(way, english = true).contains("same Wi-Fi"))
        }
    }
}
