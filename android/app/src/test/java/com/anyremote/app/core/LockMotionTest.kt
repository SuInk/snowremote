package com.anyremote.app.core

import com.anyremote.app.ui.LockMotion
import com.anyremote.app.ui.LockPhase
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import kotlin.math.abs

class LockMotionTest {
    @Test
    fun shakeSettles() {
        assertEquals(0f, LockMotion.shakeOffset(0f), 0f)
        assertEquals(0f, LockMotion.shakeOffset(LockMotion.SHAKE.toFloat()), 0f)
        assertEquals(0f, LockMotion.shakeOffset(-1f), 0f)
        val most = (0 until LockMotion.SHAKE).maxOf { abs(LockMotion.shakeOffset(it.toFloat())) }
        assertTrue("$most", most > 6f && most <= 12f)
    }

    @Test
    fun opensOnlyOnceTheComputerSaysSo() {
        val working = UnlockStatus(phase = "working")
        assertEquals(LockPhase.LOCKED, LockPhase.of(null, null))
        assertEquals(LockPhase.LOCKED, LockPhase.of(HostInfo(screenLocked = true), null))
        assertEquals(LockPhase.WORKING, LockPhase.of(HostInfo(screenLocked = true), working))
        assertEquals(LockPhase.OPENED, LockPhase.of(HostInfo(screenLocked = false), working))
        assertEquals(LockPhase.OPENED, LockPhase.of(HostInfo(screenLocked = true), UnlockStatus(phase = "done"))) // its state comes a moment later
    }
}
