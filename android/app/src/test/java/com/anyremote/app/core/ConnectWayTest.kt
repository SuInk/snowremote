package com.anyremote.app.core

import com.anyremote.app.core.ConnectWay.ANYREMOTE
import com.anyremote.app.core.ConnectWay.AUTO
import com.anyremote.app.core.ConnectWay.SSH
import com.anyremote.app.core.ConnectWay.VNC
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

// The same cases as the iPhone app's ConnectWayTests.swift.
class ConnectWayTest {
    private val screen = FoundService(VNC, "miku", listOf("192.168.1.9"), 5900)
    private val shell = FoundService(SSH, "miku", listOf("192.168.1.9"), 22)

    @Test fun routeUsesP2PWhileSignalingStaysOnRelay() {
        val vpn = ConnectionState(phase = "connected", endpoint = "100.64.0.2:24946", route = "tailnet", tailnetPath = "derp")
        assertEquals("Tailscale 中继", vpn.routeLabel())
        assertTrue(vpn.throughRelay)
        val p2p = vpn.copy(p2p = true)
        assertEquals("P2P 直连", p2p.routeLabel())
        assertEquals("P2P", p2p.routeLabel(short = true))
        assertFalse(p2p.throughRelay)
        assertEquals("P2P 直连", p2p.copy(tailnetPath = "direct").routeLabel())
        assertEquals("Tailscale", vpn.copy(tailnetPath = "direct").routeLabel())
        assertEquals("Tailscale", vpn.copy(route = "").routeLabel())
        val relay = vpn.copy(route = "relay")
        assertEquals("跨网中继", relay.routeLabel())
        assertTrue(relay.throughRelay)
        assertEquals("P2P 直连", relay.copy(p2p = true).routeLabel())
    }

    @Test fun autoIsAnyRemoteUnlessOnlyTheSystemsOwnAnswers() {
        assertEquals(ANYREMOTE, ConnectWay.use(AUTO, true, listOf(VNC, SSH)))
        assertEquals(VNC, ConnectWay.use(AUTO, false, listOf(SSH, VNC)))
        assertEquals(SSH, ConnectWay.use(AUTO, false, listOf(SSH)))
        assertEquals(ANYREMOTE, ConnectWay.use(AUTO, false, emptyList()))
    }

    @Test fun thePickedOneIsUsed() {
        assertEquals(VNC, ConnectWay.use(VNC, true, emptyList()))
        assertEquals(SSH, ConnectWay.use(SSH, true, listOf(VNC)))
        assertEquals(ANYREMOTE, ConnectWay.use(ANYREMOTE, false, listOf(VNC)))
    }

    @Test fun aServiceIsKnownByAddressOrName() {
        assertTrue(screen.isOn(listOf("书房"), listOf("100.64.0.2:7890", "192.168.1.9:7890")))
        assertTrue(screen.isOn(listOf("Miku.local"), emptyList()))
        assertFalse(screen.isOn(listOf("miku 2"), listOf("192.168.1.90:7890")))
    }

    @Test fun anAddressWithoutItsPort() {
        assertEquals("192.168.1.9", FoundService.address("192.168.1.9:7890"))
        assertEquals("fe80::1", FoundService.address("[FE80::1]:7890"))
        assertEquals("fe80::1", FoundService.address("fe80::1"))
        assertEquals("a.example.com", FoundService.address("wss://a.example.com/x"))
    }

    @Test fun strangersAreOneEachWithoutThoseListed() {
        val nas = FoundService(SSH, "nas", listOf("192.168.1.7"), 22)
        assertEquals(listOf(screen, nas), FoundService.strangers(listOf(shell, screen, nas), emptyList(), emptyList()))
        assertEquals(emptyList<FoundService>(), FoundService.strangers(listOf(screen, shell, nas), listOf(listOf("miku") to emptyList()), listOf("192.168.1.7")))
    }
}
