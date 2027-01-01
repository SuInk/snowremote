package com.anyremote.app.core

import com.anyremote.app.core.VoiceController.Companion.joinWords
import org.junit.Assert.assertEquals
import org.junit.Test
import com.anyremote.app.core.VoiceController.Target

class VoiceWordsTest {
    @Test
    fun onlyAudioAgentsCanRecordWithoutDictation() {
        val raw = Target.Agent(TermSession(voice = "audio"))
        assertEquals(true, raw.acceptsAudio())
        assertEquals("录音", raw.buttonLabel())
        for (target in listOf(Target.Agent(TermSession(voice = "text")), Target.Ssh, Target.Draft, Target.Window(1, false))) {
            assertEquals(false, target.acceptsAudio())
            assertEquals("听写", target.buttonLabel())
        }
    }

    @Test
    fun whatWasSaidBeforeAPauseStays() {
        assertEquals("把结账页改好手机上也要好看", joinWords("把结账页改好", "手机上也要好看"))
        assertEquals("run the tests then push", joinWords("run the tests", "then push"))
        assertEquals("先跑 test", joinWords("先跑 ", "test"))
        assertEquals("先跑测试", joinWords("", "先跑测试"))
        assertEquals("先跑测试", joinWords("先跑测试", ""))
    }

    @Test
    fun listensForChineseWhereItIsSpoken() {
        assertEquals("zh-Hans-SG", VoiceController.spoken(listOf("en-SG", "zh-Hans-SG")))
        assertEquals("en-US", VoiceController.spoken(listOf("en-US", "ja-JP")))
        assertEquals("en-US", VoiceController.toUse("en-US", listOf("zh-Hans-SG"))) // picked
        assertEquals("zh-Hans-SG", VoiceController.toUse("", listOf("en-SG", "zh-Hans-SG")))
    }
}
