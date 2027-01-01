package com.anyremote.app.core

import org.junit.Assert.assertEquals
import org.junit.Test
import java.io.ByteArrayOutputStream
import kotlinx.serialization.json.Json

class FeedbackContactTest {
    @Test fun signedOutItTakesAnEmail() {
        for ((contact, ok) in listOf("" to false, "微信 abc" to false, "a@b" to false, " a@example.com " to true)) {
            assertEquals(contact, ok, feedbackContactOk(contact, signedIn = false))
        }
        assertEquals(true, feedbackContactOk("", signedIn = true))
    }

    @Test fun reportGoesAfterTheWords() {
        assertEquals("想要深色图标", feedbackText("想要深色图标", ""))
        assertEquals("连不上电脑。\n\n—— 诊断日志 ——\n还没连上", feedbackText("连不上电脑。", "还没连上"))
    }

    @Test fun attachmentsRoundTrip() {
        val output = ByteArrayOutputStream()
        val fields = mapOf("message" to "test")
        output.writeFeedback(fields, emptyList())
        assertEquals("""{"message":"test"}""", output.toString("UTF-8"))
        output.reset()
        output.writeFeedback(fields, listOf(
            FeedbackAttachment("截图.png", byteArrayOf(0, -1)),
            FeedbackAttachment("a\"b", byteArrayOf(1)),
        ))
        val expected = """{"message":"test","attachments":[{"name":"截图.png","data":"AP8="},{"name":"a\"b","data":"AQ=="}]}"""
        assertEquals(Json.parseToJsonElement(expected), Json.parseToJsonElement(output.toString("UTF-8")))
    }

    @Test fun draftIsKept() {
        val d = FeedbackDraft(0, "连不上电脑。", "", "还没连上")
        assertEquals(d, FeedbackDraft.decode(d.encoded()))
        assertEquals(null, FeedbackDraft.decode(null))
        assertEquals(null, FeedbackDraft.decode("{"))
    }
}
