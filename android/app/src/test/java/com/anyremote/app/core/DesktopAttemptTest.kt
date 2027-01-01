package com.anyremote.app.core

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class DesktopAttemptTest {
    @Test fun autoUnlockRequiresForegroundAndOnlyRunsOnce() {
        val attempt = DesktopAttempt()
        assertFalse(attempt.beginPassword(automatic = true))
        attempt.resume()
        assertTrue(attempt.beginPassword(automatic = true))
        assertFalse(attempt.beginPassword(automatic = true))
    }

    @Test fun returningFromBackgroundRequiresManualEntry() {
        val attempt = DesktopAttempt()
        attempt.resume()
        attempt.pause()
        assertFalse(attempt.beginPassword(automatic = false))
        attempt.resume()
        assertFalse(attempt.beginPassword(automatic = true))
        assertTrue(attempt.beginPassword(automatic = false))
    }

    @Test fun inputOrManualFillCancelsTheTimer() {
        val attempt = DesktopAttempt()
        attempt.resume()
        attempt.cancelAutoUnlock()
        assertFalse(attempt.beginPassword(automatic = true))
        val manual = DesktopAttempt()
        manual.resume()
        assertTrue(manual.beginPassword(automatic = false))
        assertFalse(manual.beginPassword(automatic = true))
    }

    @Test fun delayedActionsCannotUseAReplacementConnection() {
        val old = DesktopAttempt()
        old.resume()
        old.close()
        val replacement = DesktopAttempt()
        replacement.resume()
        old.resume()
        assertFalse(old.beginPassword(automatic = true))
        assertFalse(old.beginPassword(automatic = false))
        assertTrue(replacement.beginPassword(automatic = true))
    }
}
