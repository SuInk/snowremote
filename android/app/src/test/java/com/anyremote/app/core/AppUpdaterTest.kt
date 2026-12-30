package com.anyremote.app.core

import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class AppUpdaterTest {
    private val json = Json { ignoreUnknownKeys = true }

    @Test fun comparesSemanticVersions() {
        assertTrue(AppUpdater.isNewerVersion("0.2.16", "0.2.15"))
        assertTrue(AppUpdater.isNewerVersion("v0.3.0", "0.2.99"))
        assertTrue(AppUpdater.isNewerVersion("1.0.0", "0.9.9"))
        assertFalse(AppUpdater.isNewerVersion("0.2.15", "0.2.15"))
        assertFalse(AppUpdater.isNewerVersion("0.2.14", "0.2.15"))
        assertFalse(AppUpdater.isNewerVersion("0.2.15-beta.1", "0.2.15"))
    }

    @Test fun parsesAndroidReleaseFromFeed() {
        val payload = """
            {
              "stable": {
                "version": "0.2.16",
                "notes": ["协议 3 升级", "自定义分辨率"],
                "available": ["/download/mac", "/download/android"],
                "sizes": {"/download/android": "73.9 MB"},
                "revs": {"/download/android": "abc123"}
              }
            }
        """.trimIndent()
        val rel = AppUpdater.parseReleasesPayload(json, payload)
        assertNotNull(rel)
        assertEquals("0.2.16", rel!!.version)
        assertEquals("https://dl.0oq.net/anyremote/download/v0.2.16/anyremote.apk?rev=abc123", rel.apkUrl)
        assertEquals("73.9 MB", rel.sizeLabel)
        assertEquals(listOf("协议 3 升级", "自定义分辨率"), rel.notes)
    }

    @Test fun parsesSnowRemoteAndroidReleaseFromFeed() {
        val payload = """
            {
              "stable": {
                "version": "0.2.24",
                "notes": ["SnowRemote 品牌升级"],
                "available": ["/download/mac", "/download/android"],
                "files": {"/download/android": "snowremote.apk"},
                "sizes": {"/download/android": "12.6 MB"},
                "revs": {"/download/android": "def456"}
              }
            }
        """.trimIndent()
        val rel = AppUpdater.parseReleasesPayload(json, payload)
        assertNotNull(rel)
        assertEquals("0.2.24", rel!!.version)
        assertEquals("https://dl.0oq.net/anyremote/download/v0.2.24/snowremote.apk?rev=def456", rel.apkUrl)
        assertEquals("12.6 MB", rel.sizeLabel)
    }

    @Test fun returnsNullWhenAndroidNotAvailable() {
        val payload = """
            {
              "stable": {
                "version": "0.2.16",
                "available": ["/download/mac"]
              }
            }
        """.trimIndent()
        assertNull(AppUpdater.parseReleasesPayload(json, payload))
    }
}
