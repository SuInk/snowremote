package com.anyremote.app.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Test

class ChatLogTest {
    private fun text(host: String, s: String) = ChatItem(0, host, ChatItem.Kind.TEXT, 1, text = s)

    @Test fun `text just sent does not come back as an arrival`() {
        val log = ChatLog().sent("a", "hi").add(text("a", "hi")).first
        assertNull(log.arrived("a", "hi", 2))
        val next = log.arrived("a", "other", 3)!!
        assertEquals(listOf("hi", "other"), next.of("a").map { it.text })
        assertNull(next.arrived("a", "other", 4)) // asked again: the same
        assertNotNull(next.arrived("a", "hi", 5)) // copied anew on the computer
    }

    @Test fun clipboardRefreshCannotRepeatAcrossHostsOrEchoAnOwnSend() {
        assertEquals(false, shouldWriteClipboard("A", "A", "B", true))
        assertEquals(false, shouldWriteClipboard("B", null, "B", true))
        assertEquals(false, shouldWriteClipboard("A", "A", "A", true))
        assertEquals(false, shouldWriteClipboard("C", "A", "B", false))
        assertEquals(true, shouldWriteClipboard("C", "A", "B", true))
    }

    @Test fun repeatedChatMessagesAreDistinctAndClipboardPullsAreSilent() {
        val pulled = ChatLog().arrived("a", "same", 1, pulled = true)!!
        assertEquals(0, pulled.items.size)
        assertNull(pulled.arrived("a", "same", 2))
        val first = pulled.arrived("a", "same", 3, explicit = true, pulled = true)!!
        val second = first.arrived("a", "same", 4, explicit = true)!!
        assertEquals(2, second.of("a").size)
        assertNull(second.arrived("a", "same", 5))
    }

    @Test fun `each computer has its own conversation`() {
        val log = ChatLog().arrived("a", "x", 1)!!.arrived("b", "x", 2)!!
        assertEquals(1, log.of("a").size)
        assertEquals(1, log.of("b").size)
        assertNull(log.arrived("a", " \n", 3))
    }

    @Test fun `the oldest go, and updates find their item`() {
        var log = ChatLog()
        var last = 0L
        repeat(ChatLog.MAX + 5) { val (l, id) = log.add(text("a", "$it")); log = l; last = id }
        assertEquals(ChatLog.MAX, log.items.size)
        assertEquals("5", log.items.first().text)
        log = log.update(last) { it.copy(state = ChatItem.State.DONE) }
        assertEquals(1, log.items.count { it.state == ChatItem.State.DONE })
    }

    @Test fun `deleting and clearing`() {
        val (two, id) = ChatLog().arrived("a", "x", 1)!!.add(text("a", "mine"))
        val log = two.arrived("b", "y", 2)!!.remove(id)
        assertEquals(listOf("x"), log.of("a").map { it.text })
        val cleared = log.clear("a")
        assertEquals(0, cleared.of("a").size)
        assertEquals(1, cleared.of("b").size)
        assertNull(cleared.arrived("a", "x", 3)) // still on the clipboard: stays deleted
    }

    @Test fun `paths and sizes`() {
        assertEquals("~/Downloads/SnowRemote/a.png", shortHomePath("/Users/me/Downloads/SnowRemote/a.png"))
        assertEquals("/tmp/a", shortHomePath("/tmp/a"))
        assertEquals("2 KB", humanSize(2048))
        assertEquals("12 B", humanSize(12))
    }

    @Test fun `a file that arrived is not mine, and is told of with the others`() {
        assertEquals(false, ChatItem(0, "a", ChatItem.Kind.GOT, 1).mine)
        assertEquals("Mac 发来 a.txt", ChatModel.gotLine("Mac", "a.txt", 1))
        assertEquals("Mac 发来 3 个文件", ChatModel.gotLine("Mac", "a.txt", 3))
        val dir = java.nio.file.Files.createTempDirectory("got").toFile()
        java.io.File(dir, "照片.jpg").writeText("1")
        assertEquals("照片 (2).jpg", freeFile(dir, "照片.jpg").name)
        java.io.File(dir, "README").writeText("1")
        assertEquals("README (2)", freeFile(dir, "README").name)
        dir.deleteRecursively()
    }
}
