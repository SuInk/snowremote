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
}
