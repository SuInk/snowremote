package com.anyremote.app.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import java.time.LocalDate
import java.time.ZoneId

class ComputerToolsTest {
    @Test fun `power and wake as the computer says`() {
        val h = json.decodeFromString(HostInfo.serializer(), """{"power":["restart","lock","new"],"wake":[{"mac":"aa:bb","broadcast":"10.0.0.255","wired":true}]}""")
        assertEquals(listOf(PowerAction.LOCK, PowerAction.RESTART), PowerAction.of(h))
        assertEquals("10.0.0.255", h.wake.single().broadcast)
        assertTrue(json.decodeFromString(HostInfo.serializer(), """{"power":null,"wake":null}""").wake.isEmpty())
    }

    @Test fun `a computer saved before wake was kept still reads`() {
        val s = json.decodeFromString(SavedComputer.serializer(), """{"hostId":"a","name":"Mac","endpoints":"1.2.3.4:1","lastConnected":5}""")
        assertTrue(s.wake.isEmpty())
    }

    @Test fun `folder paths`() {
        val f = RemoteFolder("/Users/me/Desktop", "/Users/me", "/Users/me")
        assertEquals("~/Desktop", f.display())
        assertEquals("~", f.display("/Users/me"))
        assertEquals("/Users/me2", f.display("/Users/me2"))
        assertEquals("/Users/me/Desktop/a", f.child("a"))
        assertEquals("/a", RemoteFolder("/").child("a"))
        val w = RemoteFolder("C:\\Users\\me", "C:\\Users", "C:\\Users\\me")
        assertEquals("C:\\Users\\me\\a.txt", w.child("a.txt"))
    }
}
