package com.anyremote.app.core

import kotlinx.serialization.json.Json
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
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

    @Test fun packageMigrationDoesNotOfferADowngrade() {
        assertTrue(AppUpdater.shouldOffer("v0.2.28", "0.2.28", true))
        assertFalse(AppUpdater.shouldOffer("0.2.28", "0.2.28", false))
        assertFalse(AppUpdater.shouldOffer("0.2.23", "0.2.28", true))
        assertFalse(AppUpdater.shouldOffer("", "", true))
    }

    @Test fun differentOrUnreadablePackageCannotUseTheInstaller() {
        val current = "com.snowremote.app"
        assertTrue(AppUpdater.requiresWebsite("com.anyremote.app", current))
        assertTrue(AppUpdater.requiresWebsite(current, "net.sr0oq.snowremote"))
        assertTrue(AppUpdater.requiresWebsite(current, null))
        assertFalse(AppUpdater.requiresWebsite(current, current))
    }

    private val payload = """
        {"schema":1,"releases":[{"tag":"v1.0.4","prerelease":false,"notes":"修复连接",
        "assets":[{"name":"snowremote-android-arm64.apk","url":"https://github.com/SuInk/snowremote/releases/download/v1.0.4/snowremote-android-arm64.apk","size":13277814,"sha256":"${"a".repeat(64)}"}],
        "packages":[{"os":"android","arch":"arm64","format":"apk","asset":"snowremote-android-arm64.apk","sha256":"${"a".repeat(64)}"}]}]}
    """.trimIndent()

    @Test fun updateSurvivesRestartButNotAChangedInstallation() {
        val offer = AppUpdater.parseReleasesPayload(json, payload, listOf("arm64"))!!
        val cached = AppUpdater.CachedUpdate("com.snowremote.app", "0.2.28", offer, false)
        val serializer = AppUpdater.CachedUpdate.serializer()
        val restored = json.decodeFromString(serializer, json.encodeToString(serializer, cached))
        assertEquals(cached, restored)
        assertTrue(restored.appliesTo("com.snowremote.app", "0.2.28"))
        assertFalse(restored.appliesTo("com.snowremote.app", "1.0.4"))
        assertFalse(restored.appliesTo("com.anyremote.app", "0.2.28"))
    }

    @Test fun matchesDeviceArchitectureAndRejectsDebugOrMismatchedApk() {
        val release = AppUpdater.parseReleasesPayload(json, payload, listOf("arm64"))!!
        assertEquals("https://github.com/SuInk/snowremote/releases/download/v1.0.4/snowremote-android-arm64.apk", release.apkUrl)
        assertEquals("13.3 MB", release.sizeLabel)
        assertEquals(listOf("修复连接"), release.notes)
        assertEquals("a".repeat(64), release.sha256)
        assertNull(AppUpdater.parseReleasesPayload(json, payload, listOf("amd64")))
        assertNull(AppUpdater.parseReleasesPayload(json, payload.replace("false", "true"), listOf("arm64")))
        assertNull(AppUpdater.parseReleasesPayload(json, payload.replace("snowremote-android-arm64.apk", "snowremote-android-debug-1.0.4.apk"), listOf("arm64")))
        assertNull(AppUpdater.parseReleasesPayload(json, payload.replace("snowremote-android-arm64.apk", "../evil.apk"), listOf("arm64")))

        val multiArch = """
            {"schema":1,"releases":[{"tag":"v1.0.5","prerelease":false,"notes":"多架构",
            "packages":[
              {"os":"android","arch":"amd64","format":"apk","asset":"snowremote-android-amd64.apk","sha256":"${"b".repeat(64)}"},
              {"os":"android","arch":"arm64","format":"apk","asset":"snowremote-android-arm64.apk","sha256":"${"c".repeat(64)}"}
            ]}]}
        """.trimIndent()
        assertEquals(
            "https://github.com/SuInk/snowremote/releases/download/v1.0.5/snowremote-android-amd64.apk",
            AppUpdater.parseReleasesPayload(json, multiArch, listOf("amd64"))?.apkUrl,
        )
        assertEquals(listOf("arm64", "amd64"), AppUpdater.deviceArches(arrayOf("arm64-v8a", "armeabi-v7a", "x86_64")))
    }

    @Test fun verifiesDownloadedBytes() {
        val file = java.io.File.createTempFile("snowremote", ".apk")
        try {
            val empty = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"
            assertTrue(AppUpdater.matchesDigest(file, empty))
            file.writeText("changed")
            assertFalse(AppUpdater.matchesDigest(file, empty))
        } finally {
            file.delete()
        }
    }
}
