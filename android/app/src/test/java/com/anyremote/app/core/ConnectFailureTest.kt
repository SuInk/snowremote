package com.anyremote.app.core

import mobilecore.Mobilecore
import org.junit.Assert.assertEquals
import org.junit.Test

class ConnectFailureTest {
    @Test fun upgradeIsNotShownAsAnOfflineComputer() {
        val state = ConnectionState(errorCode = "upgrade_required", errorMessage = "请升级远端电脑上的 SnowRemote，再重新连接。")
        val failure = ConnectFailure.of(state, signedOut = true)
        assertEquals(ConnectFailure.Download.DESKTOP, failure.download)
        assertEquals(true, failure.tip.contains("snowremote.com"))
        assertEquals(true, failure.answered)
        assertEquals(false, failure.offerSignIn || failure.offerTailscale || failure.offerFeedback)
    }

    @Test fun downloadMatchesTheOutdatedDevice() {
        for ((target, expected) in listOf("host" to ConnectFailure.Download.DESKTOP, "client" to ConnectFailure.Download.ANDROID)) {
            val s = json.decodeFromString(ConnectionState.serializer(), """{"error_code":"upgrade_required","update_target":"$target","error_message":"AnyRemote 太旧，请在 TestFlight 更新"}""")
            val f = ConnectFailure.of(s, true)
            assertEquals(expected, f.download)
            assertEquals(false, "TestFlight" in f.reason || f.offerSignIn || f.offerTailscale)
        }
    }

    @Test fun approvalAndVerificationNeverAskForAPairingCode() {
        for ((detail, signIn) in listOf(
            Mobilecore.ErrDetailApprovalRequired to true,
            Mobilecore.ErrDetailVerifyFailed to false,
            Mobilecore.ErrDetailApprovalTimeout to false,
        )) {
            val f = ConnectFailure.of(ConnectionState(errorCode = "denied", errorDetail = detail, errorMessage = "ignored arbitrary message"), true)
            assertEquals(ConnectFailure.Download.DESKTOP, f.download)
            assertEquals(signIn, f.offerSignIn)
            assertEquals(false, "匹配码" in f.reason || "配对码" in f.reason)
        }
    }

    @Test fun noUpdateForNetworkIdentityOrExplicitRefusal() {
        for ((code, detail) in listOf("network" to Mobilecore.ErrDetailUnreachable, "wrong_host" to "", "denied" to Mobilecore.ErrDetailRejected, "host_disconnected" to "")) {
            val f = ConnectFailure.of(ConnectionState(endpoint = "local-test-mac.local:24946", errorCode = code, errorDetail = detail, errorMessage = "arbitrary failure message"), true)
            assertEquals(null, f.download)
            assertEquals(false, "匹配码" in f.tip)
        }
    }

    @Test fun appNotRunningUsesErrorDetailNotMessageKeywords() {
        val reached = ConnectFailure.of(ConnectionState(endpoint = "192.168.1.20:7890", errorCode = "network", errorDetail = Mobilecore.ErrDetailAppNotRunning, errorMessage = "custom detail text"), signedOut = true)
        val unreachable = ConnectFailure.of(ConnectionState(endpoint = "192.168.1.20:7890", errorCode = "network", errorDetail = Mobilecore.ErrDetailUnreachable, errorMessage = "custom detail text"), signedOut = true)
        assertEquals(false, reached.reason == unreachable.reason)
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
        val notOnAcct = ConnectionState(phase = ConnectionState.PHASE_FAILED, errorCode = Mobilecore.ErrCodeNotOnAccount, errorDetail = Mobilecore.ErrDetailApprovalRequired)
        assertEquals(true, ConnectFailure.of(notOnAcct, signedOut = false).offerSignIn)
        val denied = ConnectionState(phase = ConnectionState.PHASE_FAILED, errorCode = Mobilecore.ErrCodeDenied, errorDetail = Mobilecore.ErrDetailApprovalRequired)
        assertEquals(true, ConnectFailure.of(denied, signedOut = false).offerSignIn)
    }
}
