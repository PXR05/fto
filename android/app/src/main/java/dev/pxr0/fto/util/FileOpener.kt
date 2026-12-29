package dev.pxr0.fto.util

import android.app.DownloadManager
import android.content.ContentUris
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Build
import android.provider.MediaStore
import android.webkit.MimeTypeMap
import androidx.core.content.FileProvider
import java.io.File

fun isSafeWebUrl(raw: String): Boolean {
    val u = runCatching { Uri.parse(raw.trim()) }.getOrNull() ?: return false
    val scheme = u.scheme?.lowercase() ?: return false
    return (scheme == "http" || scheme == "https") && !u.host.isNullOrBlank()
}

fun openSafeWebUrl(context: Context, raw: String): Boolean {
    if (!isSafeWebUrl(raw)) return false
    return runCatching {
        val intent = Intent(Intent.ACTION_VIEW, Uri.parse(raw.trim())).apply {
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        }
        context.startActivity(intent)
        true
    }.getOrDefault(false)
}

fun resolveSavedContentUri(context: Context, savedPath: String, fileName: String): Pair<Uri, String>? {
    val trimmed = savedPath.trim()
    val localFile = if (trimmed.isNotEmpty()) File(trimmed) else null
    if (localFile != null && localFile.exists() && localFile.isFile) {
        val uri = runCatching {
            FileProvider.getUriForFile(context, "${context.packageName}.fileprovider", localFile)
        }.getOrNull()
        if (uri != null) return uri to guessMime(localFile.name)
    }

    val lookupName = fileName.trim().ifEmpty {
        trimmed.substringAfterLast('/').substringAfterLast('\\')
    }
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q && lookupName.isNotEmpty()) {
        val collections = when {
            trimmed.startsWith("Pictures/", ignoreCase = true) -> listOf(
                MediaStore.Images.Media.EXTERNAL_CONTENT_URI,
                MediaStore.Downloads.EXTERNAL_CONTENT_URI
            )
            trimmed.startsWith("Movies/", ignoreCase = true) -> listOf(
                MediaStore.Video.Media.EXTERNAL_CONTENT_URI,
                MediaStore.Downloads.EXTERNAL_CONTENT_URI
            )
            else -> listOf(
                MediaStore.Downloads.EXTERNAL_CONTENT_URI,
                MediaStore.Images.Media.EXTERNAL_CONTENT_URI,
                MediaStore.Video.Media.EXTERNAL_CONTENT_URI
            )
        }
        for (collection in collections) {
            val hit = queryMediaUri(context, collection, lookupName)
            if (hit != null) return hit
        }
    }
    return null
}

fun openSavedTransfer(context: Context, savedPath: String, fileName: String): Boolean {
    val resolved = resolveSavedContentUri(context, savedPath, fileName)
    if (resolved != null && launchViewIntent(context, resolved.first, resolved.second)) {
        return true
    }
    return runCatching {
        val intent = Intent(DownloadManager.ACTION_VIEW_DOWNLOADS).apply {
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        }
        context.startActivity(intent)
        true
    }.getOrDefault(false)
}

fun shareSavedTransfer(context: Context, savedPath: String, fileName: String): Boolean {
    val resolved = resolveSavedContentUri(context, savedPath, fileName) ?: return false
    return runCatching {
        val share = Intent(Intent.ACTION_SEND).apply {
            type = resolved.second
            putExtra(Intent.EXTRA_STREAM, resolved.first)
            addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
        }
        val chooser = Intent.createChooser(share, "Share ${fileName.ifBlank { "file" }}").apply {
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        }
        context.startActivity(chooser)
        true
    }.getOrDefault(false)
}

private fun queryMediaUri(context: Context, collection: Uri, displayName: String): Pair<Uri, String>? {
    if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q) return null
    val projection = arrayOf(
        MediaStore.MediaColumns._ID,
        MediaStore.MediaColumns.MIME_TYPE
    )
    val selection = "${MediaStore.MediaColumns.DISPLAY_NAME} = ?"
    val args = arrayOf(displayName)
    return runCatching {
        context.contentResolver.query(
            collection,
            projection,
            selection,
            args,
            "${MediaStore.MediaColumns.DATE_ADDED} DESC"
        )?.use { cursor ->
            if (cursor.moveToFirst()) {
                val id = cursor.getLong(0)
                val mime = cursor.getString(1)?.takeIf { it.isNotBlank() } ?: guessMime(displayName)
                ContentUris.withAppendedId(collection, id) to mime
            } else {
                null
            }
        }
    }.getOrNull()
}

private fun launchViewIntent(context: Context, uri: Uri, mime: String): Boolean {
    return runCatching {
        val intent = Intent(Intent.ACTION_VIEW).apply {
            setDataAndType(uri, mime)
            addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION or Intent.FLAG_ACTIVITY_NEW_TASK)
        }
        context.startActivity(intent)
        true
    }.getOrDefault(false)
}

private fun guessMime(name: String): String {
    val ext = name.substringAfterLast('.', "").lowercase()
    if (ext.isEmpty()) return "*/*"
    return MimeTypeMap.getSingleton().getMimeTypeFromExtension(ext) ?: "*/*"
}
