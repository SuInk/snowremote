package com.anyremote.app.core

import org.junit.Assert.assertEquals
import org.junit.Test

class ConnectFailureTest {
    @Test fun tailscaleAddresses() {
        assertEquals(true, ConnectFailure.tailscaleAddress("100.101.102.103:7890"))
        assertEquals(true, ConnectFailure.tailscaleAddress("ws://100.64.0.1:7890/ws"))
        assertEquals(false, ConnectFailure.tailscaleAddress("100.128.0.1:7890"))
        assertEquals(false, ConnectFailure.tailscaleAddress("ws://192.168.1.20:7890/ws"))
        assertEquals(false, ConnectFailure.tailscaleAddress(""))
    }
}
