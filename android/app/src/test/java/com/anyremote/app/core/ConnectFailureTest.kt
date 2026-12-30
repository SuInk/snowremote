package com.anyremote.app.core

import mobilecore.Mobilecore
import org.junit.Assert.assertEquals
import org.junit.Test

class ConnectFailureTest {
    @Test fun upgradeIsNotShownAsAnOfflineComputer() {
        val state = ConnectionState(errorCode = "upgrade_required", errorMessage = "请升级远端电脑上的 SnowRemote，再重新连接。")
        val failure = ConnectFailure.of(state, signedOut = true)
        assertEquals(state.errorMessage, failure.reason)
        assertEquals(true, failure.answered)
        assertEquals(false, failure.offerSignIn || failure.offerTailscale || failure.offerFeedback)
    }

    @Test fun olderRepliesWithoutDeviceGroupStillDecode() {
        val old = json.decodeFromString(HostInfo.serializer(), """{"version":"3.0.0","host_id":"pc"}""")
        val new = json.decodeFromString(HostInfo.serializer(), """{"version":"3.0.0","device_group":true}""")
        assertEquals("pc", old.hostId)
        assertEquals(false, old.deviceGroup)
        assertEquals(true, new.deviceGroup)
    }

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

    @Test fun authFailuresAlwaysOfferPairingAndAccountActions() {
        val notOnAcct = ConnectionState(phase = ConnectionState.PHASE_FAILED, errorCode = Mobilecore.ErrCodeNotOnAccount, errorMessage = "请登录同一账号，或使用匹配码关联设备")
        assertEquals(true, ConnectFailure.of(notOnAcct, signedOut = false).offerSignIn)
        val denied = ConnectionState(phase = ConnectionState.PHASE_FAILED, errorCode = Mobilecore.ErrCodeDenied, errorMessage = "电脑还没允许这部手机")
        assertEquals(true, ConnectFailure.of(denied, signedOut = false).offerSignIn)
    }
}
