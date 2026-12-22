package com.anyremote.app.stream

import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class SoundTest {
    @Test fun `aac configs`() {
        assertArrayEquals(byteArrayOf(0x11, 0x90.toByte()), aacConfig(48000, 2))
        assertArrayEquals(byteArrayOf(0x12, 0x10), aacConfig(44100, 2))
        assertNull(aacConfig(47000, 2))
    }

    @Test fun `gathers, skips a backlog, and gathers again once dry`() {
        val p = SoundPacer(1)
        assertFalse(p.start(2))
        assertTrue(p.start(3))
        assertFalse(p.start(4)) // playing already
        assertTrue(p.take(7))
        assertFalse(p.take(8))
        assertFalse(p.take(5)) // still catching up
        assertTrue(p.take(4))
        assertTrue(p.take(5))
        assertFalse(p.ranDry(1))
        assertTrue(p.ranDry(0))
        assertFalse(p.ranDry(0)) // paused already
        assertTrue(p.start(3))
    }

    @Test fun `quality ids`() {
        assertEquals(StreamQuality.AUTO, StreamQuality.of(null))
        assertEquals(StreamQuality.AUTO, StreamQuality.of("gone"))
        assertEquals(StreamQuality.HD, StreamQuality.of("hd"))
    }
}
