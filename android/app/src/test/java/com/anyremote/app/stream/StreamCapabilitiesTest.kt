package com.anyremote.app.stream

import com.anyremote.app.core.HostInfo
import com.anyremote.app.core.json
import org.junit.Assert.*
import org.junit.Test

class StreamCapabilitiesTest {
    @Test fun microphoneNeedsAnIdleRecorderAndAConnectedWindowsSink() {
        val pc = HostInfo(hostId = "test-pc", os = "windows", microphone = true)
        assertTrue(pc.canShareMic(true, true, false))
        assertFalse(pc.canShareMic(false, true, false))
        assertFalse(pc.canShareMic(true, false, false))
        assertFalse(pc.canShareMic(true, true, true))
        assertFalse(pc.copy(hostId = "").canShareMic(true, true, false))
        assertFalse(pc.copy(os = "darwin").canShareMic(true, true, false))
        assertFalse(pc.copy(microphone = false).canShareMic(true, true, false))
        assertTrue(StreamBarItem.MICROPHONE in StreamBarItem.more(listOf(StreamBarItem.MICROPHONE)))
    }

    @Test fun oldWindowsHostsDoNotClaimCurtainSupport() {
        assertFalse(json.decodeFromString(HostInfo.serializer(), """{"os":"windows"}""").privacyCurtain)
        assertTrue(json.decodeFromString(HostInfo.serializer(), """{"os":"windows","privacy_curtain":true}""").privacyCurtain)
    }
}
