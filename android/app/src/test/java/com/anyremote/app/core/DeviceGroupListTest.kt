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

    @Test fun accountAndGroupShareOneRowPerDevice() {
        val paired = GroupDevice("a", "Mac", "mac", online = true)
        val account = listOf(AccountDevice("a", "Old"), AccountDevice("b", "Mac"))
        val both = mergedDevices(listOf(paired), account)
        assertEquals(listOf("a", "b"), both.map { it.deviceId })
        assertEquals(paired, both.first())
        assertEquals(listOf(paired), mergedDevices(listOf(paired), emptyList()))
        assertEquals(2, mergedDevices(emptyList(), account).size)
    }

    @Test fun legacyPromptsDoNotChangeDevices() {
        val old = """{"code":"123456","request":"old","devices":[]}"""
        assertEquals(GroupState(devices = emptyList()), json.decodeFromString(GroupState.serializer(), old))
    }
}
