package com.anyremote.app.core

import org.junit.Assert.assertEquals
import org.junit.Test

class DeviceGroupListTest {
    @Test fun selfIsFirstBeforeAndAfterPairing() {
        val local = GroupDevice("me", "Android", "android", isSelf = true)
        val pc = GroupDevice("pc", "Studio", "darwin")
        val linked = local.copy(name = "Phone")
        assertEquals(listOf(local), orderedDevices(emptyList(), local))
        assertEquals(listOf(linked, pc), orderedDevices(listOf(pc, linked, local), local))
    }

    @Test fun codesPreserveLeadingZeroesAndAcceptSpaces() {
        assertEquals("001284", matchingDigits("001 284"))
        assertEquals("123456", matchingDigits("123-45 678"))
        assertEquals("4", matchingDigits("三a4"))
    }
}
