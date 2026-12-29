package dev.pxr0.fto

import dev.pxr0.fto.update.AppUpdater
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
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
    fun parseReleaseSelectsMatchingAbiApkAndChecksums() {
        val json = """
            {
              "tag_name": "v2.4.0",
              "body": "Split ABI release",
              "assets": [
                {"name": "checksums.txt", "browser_download_url": "https://example.com/checksums.txt"},
                {"name": "fto-linux-amd64", "browser_download_url": "https://example.com/fto"},
                {"name": "fto-android-universal.apk", "browser_download_url": "https://example.com/universal.apk"},
                {"name": "fto-android-armeabi-v7a.apk", "browser_download_url": "https://example.com/arm.apk"},
                {"name": "fto-android-arm64-v8a.apk", "browser_download_url": "https://example.com/arm64.apk"},
                {"name": "fto-android-x86_64.apk", "browser_download_url": "https://example.com/x86_64.apk"}
              ]
            }
        """.trimIndent()

        val arm64 = AppUpdater.parseRelease(json, listOf("arm64-v8a", "armeabi-v7a"))
        assertNotNull(arm64)
        assertEquals("2.4.0", arm64?.version)
        assertEquals("fto-android-arm64-v8a.apk", arm64?.fileName)
        assertEquals("https://example.com/arm64.apk", arm64?.apkUrl)
        assertEquals("https://example.com/checksums.txt", arm64?.checksumsUrl)

        val armv7 = AppUpdater.parseRelease(json, listOf("armeabi-v7a"))
        assertEquals("fto-android-armeabi-v7a.apk", armv7?.fileName)

        val x8664 = AppUpdater.parseRelease(json, listOf("x86_64", "x86"))
        assertEquals("fto-android-x86_64.apk", x8664?.fileName)

        val fallback = AppUpdater.parseRelease(json, listOf("x86"))
        assertEquals("fto-android-universal.apk", fallback?.fileName)
    }

    @Test
    fun parseChecksumForAssetMatchesExactFileName() {
        val hash = "a".repeat(64)
        val other = "b".repeat(64)
        val body = """
            $other  fto-android-universal.apk
            $hash  *fto-android-arm64-v8a.apk
        """.trimIndent()

        assertEquals(hash, AppUpdater.parseChecksumForAsset(body, "fto-android-arm64-v8a.apk"))
        assertEquals(other, AppUpdater.parseChecksumForAsset(body, "fto-android-universal.apk"))
        assertNull(AppUpdater.parseChecksumForAsset(body, "fto-android-x86_64.apk"))
    }
}
