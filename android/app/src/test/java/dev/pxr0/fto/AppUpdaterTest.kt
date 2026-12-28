package dev.pxr0.fto

import dev.pxr0.fto.update.AppUpdater
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Test

class AppUpdaterTest {

    @Test
    fun versionComparison() {
        assertTrue(AppUpdater.isNewerVersion("2.3.0", "2.2.0"))
        assertTrue(AppUpdater.isNewerVersion("v2.2.1", "2.2.0"))
        assertTrue(AppUpdater.isNewerVersion("3.0.0", "2.9.9"))
        assertFalse(AppUpdater.isNewerVersion("2.2.0", "2.2.0"))
        assertFalse(AppUpdater.isNewerVersion("2.1.9", "2.2.0"))
    }

    @Test
    fun parseReleaseSelectsMatchingAbiApk() {
        val json = """
            {
              "tag_name": "v2.3.0",
              "body": "Android client",
              "assets": [
                {"name": "fto-linux-amd64.tar.gz", "browser_download_url": "https://example.com/fto.tar.gz"},
                {"name": "fto-android-armeabi-v7a.apk", "browser_download_url": "https://example.com/arm.apk"},
                {"name": "fto-android-arm64-v8a.apk", "browser_download_url": "https://example.com/arm64.apk"}
              ]
            }
        """.trimIndent()
        val rel = AppUpdater.parseRelease(json, listOf("arm64-v8a", "armeabi-v7a"))
        assertNotNull(rel)
        assertEquals("2.3.0", rel?.version)
        assertEquals("https://example.com/arm64.apk", rel?.apkUrl)
    }
}