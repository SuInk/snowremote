package com.anyremote.app.core

import mobilecore.Mobilecore
import org.junit.Assert.assertEquals
import org.junit.Test

class ConnectFailureTest {
    /// 反馈 is offered where nobody can tell what to do, and not where the panel says it.
    @Test fun feedbackOnlyWhenPuzzling() {
        for ((code, offered) in listOf(
            Mobilecore.ErrCodeNetwork to true, Mobilecore.ErrCodeWrongHost to true, Mobilecore.ErrCodeDenied to false,
            Mobilecore.ErrCodeNotOnAccount to false, Mobilecore.ErrCodeSelf to false, Mobilecore.ErrCodeHostDisconnected to false,
        )) {
            val s = ConnectionState(phase = ConnectionState.PHASE_FAILED, errorCode = code, errorMessage = "连不上：没有回应")
            assertEquals(code, offered, ConnectFailure.of(s, signedOut = false).offerFeedback)
        }
    }

    @Test fun tailscaleAddresses() {
        assertEquals(true, ConnectFailure.tailscaleAddress("100.101.102.103:7890"))
        assertEquals(true, ConnectFailure.tailscaleAddress("ws://100.64.0.1:7890/ws"))
        assertEquals(false, ConnectFailure.tailscaleAddress("100.128.0.1:7890"))
        assertEquals(false, ConnectFailure.tailscaleAddress("ws://192.168.1.20:7890/ws"))
        assertEquals(false, ConnectFailure.tailscaleAddress(""))
    }
}
