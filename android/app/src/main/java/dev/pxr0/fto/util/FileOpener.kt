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

fun openSavedTransfer(context: Context, savedPath: String, fileName: String): Boolean {
    val trimmed = savedPath.trim()
    val localFile = if (trimmed.isNotEmpty()) File(trimmed) else null
    if (localFile != null && localFile.exists() && localFile.isFile) {
        val uri = runCatching {
            FileProvider.getUriForFile(context, "${context.packageName}.fileprovider", localFile)
        }.getOrNull()
        if (uri != null && launchViewIntent(context, uri, guessMime(localFile.name))) {
            return true
        }
    }

    val lookupName = fileName.trim().ifEmpty {
        trimmed.substringAfterLast('/').substringAfterLast('\\')
    }
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q && lookupName.isNotEmpty()) {
        val mediaHit = queryDownloadsUri(context, lookupName)
        if (mediaHit != null && launchViewIntent(context, mediaHit.first, mediaHit.second)) {
            return true
        }
    }

    return runCatching {
        val intent = Intent(DownloadManager.ACTION_VIEW_DOWNLOADS).apply {
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        }
        context.startActivity(intent)
        true
    }.getOrDefault(false)
}

private fun queryDownloadsUri(context: Context, displayName: String): Pair<Uri, String>? {
    if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q) return null
    val projection = arrayOf(
        MediaStore.Downloads._ID,
        MediaStore.Downloads.MIME_TYPE
    )
    val selection = "${MediaStore.Downloads.DISPLAY_NAME} = ?"
    val args = arrayOf(displayName)
    return runCatching {
        context.contentResolver.query(
            MediaStore.Downloads.EXTERNAL_CONTENT_URI,
            projection,
            selection,
            args,
            "${MediaStore.Downloads.DATE_ADDED} DESC"
        )?.use { cursor ->
            if (cursor.moveToFirst()) {
                val id = cursor.getLong(0)
                val mime = cursor.getString(1)?.takeIf { it.isNotBlank() } ?: guessMime(displayName)
                ContentUris.withAppendedId(MediaStore.Downloads.EXTERNAL_CONTENT_URI, id) to mime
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
