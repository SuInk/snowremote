package com.anyremote.app.core

import androidx.compose.ui.graphics.Color
import com.anyremote.app.ui.announcementText
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class AnnouncementsTest {
    @Test fun alertCategories() {
        val list = listOf(Announcement("reply", isReply = true), Announcement("news"))
        assertEquals("news", shownAnnouncement(list, emptyList(), 100, replies = false)?.id)
        assertEquals("reply", shownAnnouncement(list, emptyList(), 100, announcements = false)?.id)
        assertNull(shownAnnouncement(list, emptyList(), 100, announcements = false, replies = false))
    }

    @Test fun newestNotClosedNorOver() {
        val list = json.decodeFromString(
            AnnouncementList.serializer(),
            """{"announcements":[{"id":"a","title":"A","body":"","notify":true,"created_at":3,"expires_at":100},{"id":"b","title":"B","body":"x","created_at":2},{"id":"c","title":"C","body":"","created_at":1}]}""",
        ).announcements
        assertEquals("a", shownAnnouncement(list, emptyList(), 99)?.id)
        assertEquals("b", shownAnnouncement(list, emptyList(), 100)?.id)
        assertEquals("c", shownAnnouncement(list, listOf("a", "b"), 50)?.id)
        assertNull(shownAnnouncement(list, listOf("b", "c"), 100))
        assertNull(list[1].blocks)
    }

    @Test fun privateReplyIsReadableWithoutMarkdown() {
        val reply = json.decodeFromString(
            Announcement.serializer(),
            """{"id":"reply-1","is_reply":true,"title":"反馈回复","body":"已修复","created_at":77}""",
        )
        assertEquals(true, reply.isReply)
        assertEquals(77L, reply.createdAt)
        assertNull(reply.blocks)
        assertNull(shownAnnouncement(listOf(reply), listOf(reply.id), 80))
    }

    @Test fun blocks() {
        val a = json.decodeFromString(
            Announcement.serializer(),
            """{"id":"a","title":"A","body":"看说明","md":"x","blocks":[{"kind":"text","indent":1,"marker":"•","runs":[{"text":"看","bold":true},{"text":"说明","url":"https://example.com"},{"text":"坏","url":"javascript:x"}]},{"kind":"image","url":"https://example.com/a.png"}]}""",
        )
        val blocks = a.blocks!!
        assertEquals(listOf("text", "image"), blocks.map { it.kind })
        val text = announcementText(blocks[0].runs, Color.Blue, Color.Gray)
        assertEquals("看说明坏", text.text)
        assertEquals(listOf(1 to 3), text.getLinkAnnotations(0, text.length).map { it.start to it.end })
    }
}
