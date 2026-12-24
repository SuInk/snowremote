package com.anyremote.app.core

import com.anyremote.app.core.ComputerMenuItem.*
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Test

class ComputerMenuTest {
    private fun menu(live: Boolean, failed: Boolean = false, gui: Boolean = true, power: Boolean = false, wakes: Boolean = false, saved: Boolean = true) =
        ComputerMenuItem.sections(live, failed, gui, power, wakes, saved)

    @Test
    fun theSameConnectedOrNot() {
        val on = menu(live = true)
        val off = menu(live = false)
        assertEquals(on.dropLast(1), off.dropLast(1))
        assertEquals(listOf(DISCONNECT), on.last())
        assertEquals(listOf(FORGET), off.last())
        assertEquals(listOf(DESKTOP, WINDOWS, TERMINALS, SEND, CHAT, BROWSE, FORWARDS), on.first())
    }

    @Test
    fun wakingIsWherePowerIs() {
        assertEquals(menu(live = true, power = true)[0].indexOf(POWER), menu(live = false, wakes = true)[0].indexOf(WAKE))
        assertFalse(WAKE in menu(live = true, power = true, wakes = true)[0])
    }

    @Test
    fun reconnectingComesFirst() {
        assertEquals(listOf(RECONNECT), menu(live = false, failed = true).first())
        assertEquals(menu(live = false), menu(live = false, failed = true).drop(1))
    }

    @Test
    fun oneFoundButNeverConnectedHasNothingToForget() {
        assertEquals(listOf(EDIT, GROUP), menu(live = false, saved = false).last())
        assertEquals(TERMINALS, menu(live = false, gui = false)[0].first())
    }
}
