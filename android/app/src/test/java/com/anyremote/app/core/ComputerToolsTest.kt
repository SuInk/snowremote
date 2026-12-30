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

    @Test fun `sign-in times`() {
        val zone = ZoneId.of("Asia/Shanghai")
        val today = LocalDate.of(2026, 3, 5)
        fun t(at: String) = SignInRecord(at = at).time(zone, today)
        assertEquals("今天 09:05", t("2026-03-05T01:05:00.123456Z"))
        assertEquals("昨天 23:00", t("2026-03-04T15:00:00Z"))
        assertEquals("1月2日 08:00", t("2026-01-02T08:00:00+08:00"))
        assertEquals("2025年1月2日 08:00", t("2025-01-02T00:00:00Z"))
        assertEquals("", t("?"))
    }
}
