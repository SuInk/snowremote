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
        assertEquals("连同一个局域网", SetupSteps.second(Way.WIFI, english = false))
        assertEquals("Put both on the same local network", SetupSteps.second(Way.WIFI, english = true))
        // Signed in or not, the same local network does it too.
        for (way in listOf(Way.ACCOUNT, Way.TAILSCALE)) {
            assertTrue(SetupSteps.second(way, english = false).contains("同一个局域网"))
            assertTrue(SetupSteps.second(way, english = true).contains("same local network"))
        }
    }
}
