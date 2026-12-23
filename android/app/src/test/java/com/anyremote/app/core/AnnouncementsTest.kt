package com.anyremote.app.core

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class AnnouncementsTest {
    @Test fun newestNotClosedNorOver() {
        val list = json.decodeFromString(
            AnnouncementList.serializer(),
            """{"announcements":[{"id":"a","title":"A","body":"","notify":true,"created_at":3,"expires_at":100},{"id":"b","title":"B","body":"x","created_at":2},{"id":"c","title":"C","body":"","created_at":1}]}""",
        ).announcements
        assertEquals("a", shownAnnouncement(list, emptyList(), 99)?.id)
        assertEquals("b", shownAnnouncement(list, emptyList(), 100)?.id)
        assertEquals("c", shownAnnouncement(list, listOf("a", "b"), 50)?.id)
        assertNull(shownAnnouncement(list, listOf("b", "c"), 100))
    }
}
