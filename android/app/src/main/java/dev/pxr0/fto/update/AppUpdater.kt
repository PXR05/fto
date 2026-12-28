package dev.pxr0.fto.update

import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.provider.Settings
import androidx.core.content.FileProvider
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import org.json.JSONObject
import java.io.File
import java.io.FileOutputStream
import java.net.HttpURLConnection
import java.net.URL

data class ReleaseInfo(
    val version: String,
    val apkUrl: String,
    val fileName: String,
    val notes: String = ""
)

sealed interface UpdateState {
    data object Idle : UpdateState
    data object Checking : UpdateState
    data object UpToDate : UpdateState
    data class Available(val release: ReleaseInfo) : UpdateState
    data class Downloading(val release: ReleaseInfo, val progress: Float) : UpdateState
    data class ReadyToInstall(val release: ReleaseInfo, val apkFile: File) : UpdateState
    data class Error(val message: String) : UpdateState
}

object AppUpdater {
    private const val RELEASES_API = "https://api.github.com/repos/PXR05/fto/releases/latest"

    fun parseVersionParts(version: String): List<Int> {
        val core = version.trim().removePrefix("v").removePrefix("V").substringBefore("-")
        return core.split(".").mapNotNull { it.toIntOrNull() }
    }

    fun isNewerVersion(candidate: String, current: String): Boolean {
        val a = parseVersionParts(candidate)
        val b = parseVersionParts(current)
        val max = maxOf(a.size, b.size)
        for (i in 0 until max) {
            val av = a.getOrElse(i) { 0 }
            val bv = b.getOrElse(i) { 0 }
            if (av != bv) return av > bv
        }
        return false
    }

    fun parseRelease(jsonText: String, supportedAbis: List<String> = Build.SUPPORTED_ABIS?.toList().orEmpty()): ReleaseInfo? {
        val root = JSONObject(jsonText)
        val tag = root.optString("tag_name").trim().removePrefix("v").removePrefix("V")
        if (tag.isEmpty()) return null
        val assets = root.optJSONArray("assets") ?: return null
        val apks = mutableListOf<Pair<String, String>>()
        for (i in 0 until assets.length()) {
            val item = assets.optJSONObject(i) ?: continue
            val name = item.optString("name")
            val url = item.optString("browser_download_url")
            if (name.endsWith(".apk", ignoreCase = true) && url.startsWith("https://")) {
                apks += name to url
            }
        }
        if (apks.isEmpty()) return null
        val picked = selectApkAsset(apks, supportedAbis)
        return ReleaseInfo(
            version = tag,
            apkUrl = picked.second,
            fileName = picked.first,
            notes = root.optString("body").trim()
        )
    }

    fun selectApkAsset(apks: List<Pair<String, String>>, supportedAbis: List<String>): Pair<String, String> {
        for (abi in supportedAbis) {
            val key = abi.lowercase()
            apks.firstOrNull { (name, _) ->
                val lower = name.lowercase()
                lower.contains(key) || (key == "arm64-v8a" && lower.contains("arm64"))
            }?.let { return it }
        }
        apks.firstOrNull { (name, _) -> name.lowercase().contains("universal") }?.let { return it }
        return apks.first()
    }

    suspend fun checkForUpdate(currentVersion: String): UpdateState = withContext(Dispatchers.IO) {
        runCatching {
            val conn = (URL(RELEASES_API).openConnection() as HttpURLConnection).apply {
                requestMethod = "GET"
                connectTimeout = 10_000
                readTimeout = 10_000
                setRequestProperty("Accept", "application/vnd.github+json")
                setRequestProperty("User-Agent", "FTO-Android/$currentVersion")
            }
            try {
                if (conn.responseCode !in 200..299) {
                    return@withContext UpdateState.Error("Update check failed (${conn.responseCode})")
                }
                val body = conn.inputStream.bufferedReader().use { it.readText() }
                val release = parseRelease(body)
                    ?: return@withContext UpdateState.UpToDate
                if (isNewerVersion(release.version, currentVersion)) {
                    UpdateState.Available(release)
                } else {
                    UpdateState.UpToDate
                }
            } finally {
                conn.disconnect()
            }
        }.getOrElse { err ->
            UpdateState.Error(err.message ?: "Update check failed")
        }
    }

    suspend fun downloadApk(
        context: Context,
        release: ReleaseInfo,
        currentVersion: String,
        onProgress: (Float) -> Unit
    ): Result<File> = withContext(Dispatchers.IO) {
        runCatching {
            val dir = File(context.cacheDir, "updates").apply { mkdirs() }
            dir.listFiles()?.forEach { it.delete() }
            val outFile = File(dir, "fto-${release.version}.apk")
            val conn = (URL(release.apkUrl).openConnection() as HttpURLConnection).apply {
                requestMethod = "GET"
                instanceFollowRedirects = true
                connectTimeout = 15_000
                readTimeout = 30_000
                setRequestProperty("User-Agent", "FTO-Android/$currentVersion")
            }
            try {
                if (conn.responseCode !in 200..299) {
                    error("Download failed (${conn.responseCode})")
                }
                val total = conn.contentLengthLong
                var downloaded = 0L
                val buf = ByteArray(16 * 1024)
                conn.inputStream.use { input ->
                    FileOutputStream(outFile).use { output ->
                        while (true) {
                            val read = input.read(buf)
                            if (read <= 0) break
                            output.write(buf, 0, read)
                            downloaded += read
                            if (total > 0L) {
                                onProgress((downloaded.toFloat() / total.toFloat()).coerceIn(0f, 1f))
                            }
                        }
                    }
                }
                onProgress(1f)
                outFile
            } finally {
                conn.disconnect()
            }
        }
    }

    fun installApk(context: Context, apkFile: File): Boolean {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O && !context.packageManager.canRequestPackageInstalls()) {
            val settingsIntent = Intent(
                Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
                Uri.parse("package:${context.packageName}")
            ).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            context.startActivity(settingsIntent)
            return false
        }
        val uri = FileProvider.getUriForFile(context, "${context.packageName}.fileprovider", apkFile)
        val installIntent = Intent(Intent.ACTION_VIEW).apply {
            setDataAndType(uri, "application/vnd.android.package-archive")
            addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        }
        context.startActivity(installIntent)
        return true
    }
}