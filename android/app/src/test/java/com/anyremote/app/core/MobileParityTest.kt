package com.anyremote.app.core

import org.junit.Assert.*
import org.junit.Test

class MobileParityTest {
    private val lan = "192.168.0.11:24946"
    private val vpn = "100.64.1.2:24946"
    private val computer = SavedComputer("host", "Mac", "$lan,$vpn", 0)
    private val direct = ConnectionState(phase = "connected", endpoint = lan, host = HostInfo(hostId = "host"))

    @Test fun preferredRouteOnlyReordersExistingCandidatesForThisComputer() {
        val remembered = computer.noteRoute(direct)
        assertEquals(lan, remembered.preferredEndpoint("$vpn,$lan"))
        assertEquals("", remembered.preferredEndpoint(vpn))
        assertEquals(computer, computer.noteRoute(direct.copy(host = HostInfo(hostId = "other"))))
        assertEquals(computer, computer.noteRoute(direct.copy(checking = true)))
        assertEquals(computer, computer.noteRoute(direct.copy(endpoint = "10.2.3.4:1234")))
        val encoded = json.encodeToString(SavedComputer.serializer(), remembered)
        assertEquals(remembered, json.decodeFromString(SavedComputer.serializer(), encoded))
    }

    @Test fun relayedControlWithDirectMediaDoesNotOverwriteDirectHint() {
        val remembered = computer.noteRoute(direct)
        val relay = direct.copy(endpoint = vpn, route = "tailnet", tailnetPath = "derp", p2p = true)
        assertEquals(remembered, remembered.noteRoute(relay))
        assertEquals(vpn, remembered.noteRoute(relay.copy(tailnetPath = "direct")).directHint)
        assertEquals(vpn, computer.noteRoute(direct.copy(endpoint = vpn, route = "wireguard")).directHint)
    }

    @Test fun fallbackLoginAndRecoveryRespectServiceCapabilities() {
        assertFalse(json.decodeFromString(SignInProviders.serializer(), "{}").email)
        assertTrue(json.decodeFromString(SignInProviders.serializer(), """{"email":true}""").email)
        assertFalse(credentialsReady(true, "abc@", "", "", PasswordMode.RESET))
        assertFalse(credentialsReady(false, "username", "", "", PasswordMode.RESET))
        assertTrue(credentialsReady(true, "a@example.com", "", "", PasswordMode.RESET))
        assertFalse(credentialsReady(true, "a@example.com", "abcdefgh", "abcdefgi", PasswordMode.REGISTER))
        assertTrue(credentialsReady(true, "a@example.com", "abcdefgh", "abcdefgh", PasswordMode.REGISTER))
        assertTrue(credentialsReady(false, "user", "abcdefgh", "", PasswordMode.LOGIN))
    }

    @Test fun sshStatsHandleInitialSampleAndMissingMetrics() {
        val stats = json.decodeFromString(SshStats.serializer(), """{"ok":true,"usage":true,"cpu":-1,"cores":4,"load1":0.42,"uptime_s":93600,"mem_used":50,"mem_total":100,"rx_rate":537,"extra":true}""")
        assertTrue(stats.hasLiveMetrics)
        assertNull(stats.cpuFraction)
        assertEquals(0.5f, stats.memFraction!!, 0.001f)
        assertNull(stats.diskFraction)
        assertEquals("537 B/s", SshStats.formatRate(stats.rx_rate))
        assertEquals("1.5 GB", SshStats.formatBytes(1.5 * 1024 * 1024 * 1024))
        assertTrue(SshStats.formatUptime(stats.uptime_s).contains("1"))
        assertTrue(stats.summary().contains("CPU —"))
        assertTrue(stats.summary().contains("内存 50%"))
        assertTrue(stats.summary().contains("磁盘 —"))
        assertTrue(stats.summary().contains("537 B/s"))
        assertTrue(stats.copy(cpu = 25.2).summary().contains("CPU 25%"))
        assertFalse(SshStats(ok = true, usage = false).hasLiveMetrics)
        assertTrue(SshStats(error = "断开").summary().contains("断开"))
    }

    @Test fun sshSnippetsAddAndRemovePreserveCustomCommands() {
        val initial = SshSnippets.decode("")
        assertTrue(initial.isNotEmpty())
        val addedRaw = SshSnippets.add("查看容器日志", "docker logs -f web", "")
        val afterAdd = SshSnippets.decode(addedRaw)
        assertEquals(initial.size + 1, afterAdd.size)
        val created = afterAdd.last()
        assertEquals("查看容器日志", created.title)
        assertEquals("docker logs -f web", created.command)
        val removedRaw = SshSnippets.remove(created.id, addedRaw)
        assertEquals(initial.size, SshSnippets.decode(removedRaw).size)
    }

    @Test fun terminalHandleStickyModifiersAndWordJumpArrows() {
        val sent = mutableListOf<String>()
        val handle = com.anyremote.app.term.TerminalHandle(
            com.anyremote.app.term.TerminalEmulator(80, 24) {},
        ) { sent += it.decodeToString() }

        handle.alt = true
        handle.type("b")
        assertFalse(handle.alt)
        assertEquals("\u001bb", sent.last())

        handle.alt = true
        handle.arrow('D')
        assertFalse(handle.alt)
        assertEquals("\u001b[1;3D", sent.last())

        handle.ctrl = true
        handle.arrow('C')
        assertFalse(handle.ctrl)
        assertEquals("\u001b[1;5C", sent.last())
    }
}
