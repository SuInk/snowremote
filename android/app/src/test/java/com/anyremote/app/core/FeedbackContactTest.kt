package com.anyremote.app.core

import org.junit.Assert.assertEquals
import org.junit.Test

class FeedbackContactTest {
    @Test fun signedOutItTakesAnEmail() {
        for ((contact, ok) in listOf("" to false, "微信 abc" to false, "a@b" to false, " a@example.com " to true)) {
            assertEquals(contact, ok, feedbackContactOk(contact, signedIn = false))
        }
        assertEquals(true, feedbackContactOk("", signedIn = true))
    }

    @Test fun reportGoesAfterTheWords() {
        assertEquals("想要深色图标", feedbackText("想要深色图标", ""))
        assertEquals("连不上电脑。\n\n—— 连接经过 ——\n还没连上", feedbackText("连不上电脑。", "还没连上"))
    }

    @Test fun draftIsKept() {
        val d = FeedbackDraft(0, "连不上电脑。", "", "还没连上")
        assertEquals(d, FeedbackDraft.decode(d.encoded()))
        assertEquals(null, FeedbackDraft.decode(null))
        assertEquals(null, FeedbackDraft.decode("{"))
    }
}
