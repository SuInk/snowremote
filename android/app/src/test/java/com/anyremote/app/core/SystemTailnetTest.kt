package com.anyremote.app.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class SystemTailnetTest {
    @Test fun rememberedTailnetIsOnlyADiscoveryHint() {
        val state = json.decodeFromString(ConnectionState.serializer(), """{"phase":"connected","tailnet_endpoint":"100.70.1.2:24946"}""")
        val old = json.decodeFromString(SavedComputer.serializer(), """{"hostId":"pc","name":"Mac","endpoints":"192.168.1.2:24946","lastConnected":1}""")
        assertEquals(old.endpoints, old.discoveryEndpoints)
        assertEquals("", old.magicDNS)
        val pc = old.copy(tailnetEndpoint = state.tailnetEndpoint, magicDNS = "desk.home.ts.net")
        val saved = json.decodeFromString(SavedComputer.serializer(), json.encodeToString(SavedComputer.serializer(), pc))
        assertEquals("desk.home.ts.net", saved.magicDNS)
        assertEquals("192.168.1.2:24946,100.70.1.2:24946", saved.discoveryEndpoints)
        assertEquals("192.168.1.2:24946", saved.endpoints)
        assertEquals(saved.discoveryEndpoints, pc.copy(endpoints = saved.discoveryEndpoints).discoveryEndpoints)
    }

    @Test fun missingAddressExplainsSystemTailscale() {
        val state = ConnectionState(phase = "failed", errorCode = "network")
        val missing = ConnectFailure.of(state, signedOut = false)
        val known = ConnectFailure.of(state.copy(endpoint = "192.168.1.2:24946"), signedOut = false)
        assertTrue(missing.tip.contains("系统 Tailscale"))
        assertTrue(missing.offerManualAddress)
        assertFalse(known.tip.contains("系统 Tailscale"))
        assertFalse(known.offerManualAddress)
        assertTrue(known.tip.contains("内置 Tailscale"))
    }
}
