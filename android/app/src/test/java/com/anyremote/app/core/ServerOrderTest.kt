package com.anyremote.app.core

import org.junit.Assert.assertEquals
import org.junit.Test

class ServerOrderTest {
    private val hosts = listOf("vnc", "rdp", "ssh").map { SshHost(id = "test-$it", kind = it) }

    @Test fun reorderServersAndKeepHiddenRows() {
        val ids = hosts.map { it.id }
        val placed = cardsPlaced(listOf(null to ids.take(2)), ids[0], null, ids[1])
        val key = ManualOrder.SERVERS
        val order = ManualOrder.keep(mapOf(key to ids), key, placed.map { it.first })
        val restored = ManualOrder.apply(hosts, order.getValue(key)) { it.id }
        assertEquals(listOf("rdp", "vnc", "ssh"), restored.map { it.kind })
    }

    @Test fun moveVncToEmptyGroupWithoutMovingOtherServers() {
        val rows = listOf("Lab" to emptyList(), null to hosts.map { it.id })
        assertEquals(
            listOf("test-vnc" to "Lab", "test-rdp" to null, "test-ssh" to null),
            cardsPlaced(rows, "test-vnc", "Lab", null),
        )
    }

    @Test fun searchByDisplayNameAddressOrProtocol() {
        val host = SshHost(id = "demo", name = "Lab", addr = "192.0.2.1", kind = "vnc")
        assertEquals(true, host.matches("lab"))
        assertEquals(true, host.matches("192.0.2.1"))
        assertEquals(true, host.matches("VNC"))
        assertEquals(false, host.matches("SSH"))
    }
}
