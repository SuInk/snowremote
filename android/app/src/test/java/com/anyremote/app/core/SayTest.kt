package com.anyremote.app.core

import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/// The same cases as the iPhone app's GestureHintTests.swift.
class SayTest {
    @Test fun chineseAnywhereInTheLanguagesIsChinese() {
        assertFalse(Say.inEnglish(listOf("zh")))
        assertFalse(Say.inEnglish(listOf("en", "zh")))
        assertFalse(Say.inEnglish(emptyList()))
        assertTrue(Say.inEnglish(listOf("en")))
        assertTrue(Say.inEnglish(listOf("fr", "en")))
    }
}
