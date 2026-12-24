package com.anyremote.app.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

// The same cases as the iPhone app's TailnetAccountTests.swift.
class TailnetAccountTest {
    @Test fun saysWhoAndWhere() {
        val named = TailnetAccount("1", login = "me@example.com", name = "Me")
        assertEquals(listOf("Me", "Tailscale · me@example.com"), listOf(named.title, named.detail))
        val login = TailnetAccount("1", login = "me@example.com")
        assertEquals(listOf("me@example.com", "Tailscale"), listOf(login.title, login.detail))
        val own = TailnetAccount("2", controlURL = "https://hs.example.com:8443", login = "me", name = "")
        assertEquals(listOf("me", "Headscale · hs.example.com:8443"), listOf(own.title, own.detail))
        assertEquals("Headscale", TailnetAccount("3", controlURL = "https://hs.example.com").title)
    }

    @Test fun showsTheAccountInUse() {
        val a = TailnetAccount("1", name = "A")
        val b = TailnetAccount("2", name = "B")
        val st = TailnetStatus(state = "running", accounts = listOf(a, b), active = "2")
        assertEquals(b, st.shown)
        assertFalse(st.adding)
        // Another is being added: the first of those there.
        val adding = st.copy(state = "needs_login", active = "")
        assertTrue(adding.adding)
        assertEquals(a, adding.shown)
        assertNull(TailnetStatus().shown)
    }
}
