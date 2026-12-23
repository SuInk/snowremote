package com.anyremote.app.core

import org.junit.Assert.assertEquals
import org.junit.Test

// The same cases as the iPhone app's ComputerNameTests.swift.
class ComputerNameTest {
    @Test fun whatItCallsItselfComesBeforeTheAccount() {
        assertEquals("plan", computerName("plan", "plan.local", "Mac"))
        assertEquals("plan", computerName(null, "plan.local", "Mac"))
        assertEquals("Mac", computerName("", "", "Mac"))
        assertEquals("miku", computerName(null, "电脑", "miku"))
        assertEquals("电脑", computerName(null, null, ""))
    }
}
