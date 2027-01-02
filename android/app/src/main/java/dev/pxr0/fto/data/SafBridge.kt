package dev.pxr0.fto.data
import android.content.ContentValues
import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.media.MediaMetadataRetriever
import android.net.Uri
import android.os.Build
import android.os.Environment
import android.provider.MediaStore
import android.provider.OpenableColumns
import android.util.Base64
import android.util.Size
import android.webkit.MimeTypeMap
import androidx.documentfile.provider.DocumentFile
import mobile.FileSinkProvider
import mobile.FileSinkTarget
import mobile.Mobile
import mobile.TransferBatch
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.FileInputStream
import java.util.concurrent.ConcurrentHashMap
import kotlin.math.max
import kotlin.math.roundToInt
class SafBridge(private val context: Context) {
    private val pendingUris = ConcurrentHashMap<String, Uri>()
    fun resolveDocumentUris(uris: List<Uri>): List<SelectedFile> {
        val out = ArrayList<SelectedFile>(uris.size)
        for (uri in uris) {
            val info = queryFileMeta(uri)
            out.add(
                SelectedFile(
                    uri = uri,
                    name = info.first,
                    relPath = info.first,
                    size = info.second
                )
            )
        }
        return out
    }
    fun resolveTreeUri(treeUri: Uri): List<SelectedFile> {
        val root = DocumentFile.fromTreeUri(context, treeUri) ?: return emptyList()
        val rootName = sanitizeSegment(root.name ?: "folder")
        val out = ArrayList<SelectedFile>()
        walkTree(root, rootName, rootName, out)
        return out
    }
    private fun walkTree(node: DocumentFile, rootName: String, prefix: String, out: MutableList<SelectedFile>) {
        for (child in node.listFiles()) {
            val seg = sanitizeSegment(child.name ?: "file")
            val rel = "$prefix/$seg"
            if (child.isDirectory) {
                walkTree(child, rootName, rel, out)
            } else if (child.isFile) {
                out.add(
                    SelectedFile(
                        uri = child.uri,
                        name = seg,
                        relPath = rel,
                        size = child.length().coerceAtLeast(0L),
                        folderName = rootName
                    )
                )
            }
        }
    }
    fun buildTransferBatch(files: List<SelectedFile>): TransferBatch {
        val batch = Mobile.newTransferBatch()
        try {
            for (file in files) {
                val pfd = context.contentResolver.openFileDescriptor(file.uri, "r")
                    ?: throw IllegalStateException("Cannot open ${file.name}")
                val size = if (file.size >= 0L) file.size else pfd.statSize
                val fd = pfd.detachFd().toLong()
                batch.addFD(fd, file.relPath, size)
            }
            val firstMedia = files.firstOrNull { f ->
                val mime = resolveMimeType(f.uri, f.name)
                mime.startsWith("image/") || mime.startsWith("video/")
            }
            if (firstMedia != null) {
                runCatching {
                    val mime = resolveMimeType(firstMedia.uri, firstMedia.name)
                    generateThumbnailBase64(firstMedia.uri, mime)?.let { (b64, outMime) ->
                        batch.setThumbnail(b64, outMime)
                    }
                }
            }
            return batch
        } catch (t: Throwable) {
            runCatching { batch.close() }
            throw t
        }
    }

    private fun resolveMimeType(uri: Uri, name: String): String {
        val resolved = runCatching { context.contentResolver.getType(uri) }.getOrNull()
        return if (!resolved.isNullOrBlank()) resolved.lowercase() else guessMimeType(name).lowercase()
    }

    fun generateThumbnailBase64(uri: Uri, mimeType: String): Pair<String, String>? {
        val lowerMime = mimeType.lowercase()
        if (!lowerMime.startsWith("image/") && !lowerMime.startsWith("video/")) return null

        var source: Bitmap? = null
        try {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                source = runCatching {
                    context.contentResolver.loadThumbnail(uri, Size(256, 256), null)
                }.getOrNull()
            }
            if (source == null) {
                source = if (lowerMime.startsWith("video/")) {
                    loadVideoFrameBitmap(uri)
                } else {
                    loadScaledImageBitmap(uri, 256)
                }
            }
            val rawBmp = source ?: return null
            val scaled = scaleDownToEdge(rawBmp, 256)
            if (scaled !== rawBmp) {
                rawBmp.recycle()
                source = scaled
            }
            val out = ByteArrayOutputStream()
            for (q in intArrayOf(72, 50, 35)) {
                out.reset()
                if (!scaled.compress(Bitmap.CompressFormat.JPEG, q, out)) continue
                val bytes = out.toByteArray()
                if (bytes.size <= MAX_THUMBNAIL_BYTES) {
                    return Base64.encodeToString(bytes, Base64.NO_WRAP) to "image/jpeg"
                }
            }
            return null
        } finally {
            runCatching { source?.recycle() }
        }
    }

    private fun loadVideoFrameBitmap(uri: Uri): Bitmap? {
        val retriever = MediaMetadataRetriever()
        return try {
            retriever.setDataSource(context, uri)
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O_MR1) {
                retriever.getScaledFrameAtTime(-1L, MediaMetadataRetriever.OPTION_CLOSEST_SYNC, 256, 256)
            } else {
                retriever.getFrameAtTime()
            }
        } catch (_: Throwable) {
            null
        } finally {
            runCatching { retriever.release() }
        }
    }

    private fun loadScaledImageBitmap(uri: Uri, maxEdge: Int): Bitmap? {
        val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        context.contentResolver.openInputStream(uri)?.use { stream ->
            BitmapFactory.decodeStream(stream, null, bounds)
        }
        val w = bounds.outWidth
        val h = bounds.outHeight
        if (w <= 0 || h <= 0 || w > 16384 || h > 16384) return null
        var sample = 1
        while (max(w / sample, h / sample) > maxEdge * 2) {
            sample *= 2
        }
        val opts = BitmapFactory.Options().apply { inSampleSize = sample }
        return context.contentResolver.openInputStream(uri)?.use { stream ->
            BitmapFactory.decodeStream(stream, null, opts)
        }
    }

    private fun scaleDownToEdge(bmp: Bitmap, maxEdge: Int): Bitmap {
        val w = bmp.width
        val h = bmp.height
        val longest = max(w, h)
        if (longest <= maxEdge || w <= 0 || h <= 0) return bmp
        val ratio = maxEdge.toFloat() / longest.toFloat()
        val nw = (w * ratio).roundToInt().coerceAtLeast(1)
        val nh = (h * ratio).roundToInt().coerceAtLeast(1)
        return Bitmap.createScaledBitmap(bmp, nw, nh, true)
    }
    fun createFileSinkProvider(): FileSinkProvider {
        return object : FileSinkProvider {
            override fun openSingleFile(name: String, size: Long): FileSinkTarget {
                return openSingleFileTyped(name, "file", "", size)
            }

            override fun openSingleFileTyped(name: String, payloadType: String, mimeType: String, size: Long): FileSinkTarget {
                val cleanName = sanitizeSegment(name)
                val resolvedMime = mimeType.ifBlank { guessMimeType(cleanName) }
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                    val (collectionUri, relDir, displayPrefix) = when {
                        payloadType == "media" && resolvedMime.startsWith("image/") -> Triple(
                            MediaStore.Images.Media.EXTERNAL_CONTENT_URI,
                            "${Environment.DIRECTORY_PICTURES}/FTO",
                            "Pictures/FTO"
                        )
                        payloadType == "media" && resolvedMime.startsWith("video/") -> Triple(
                            MediaStore.Video.Media.EXTERNAL_CONTENT_URI,
                            "${Environment.DIRECTORY_MOVIES}/FTO",
                            "Movies/FTO"
                        )
                        else -> Triple(
                            MediaStore.Downloads.EXTERNAL_CONTENT_URI,
                            "${Environment.DIRECTORY_DOWNLOADS}/FTO",
                            "Downloads/FTO"
                        )
                    }
                    val values = ContentValues().apply {
                        put(MediaStore.MediaColumns.DISPLAY_NAME, cleanName)
                        put(MediaStore.MediaColumns.MIME_TYPE, resolvedMime)
                        put(MediaStore.MediaColumns.RELATIVE_PATH, relDir)
                        put(MediaStore.MediaColumns.IS_PENDING, 1)
                    }
                    val uri = context.contentResolver.insert(collectionUri, values)
                        ?: throw IllegalStateException("Failed to create MediaStore entry for $cleanName")
                    val pfd = try {
                        context.contentResolver.openFileDescriptor(uri, "w")
                            ?: throw IllegalStateException("Failed to open descriptor for $cleanName")
                    } catch (t: Throwable) {
                        context.contentResolver.delete(uri, null, null)
                        throw t
                    }
                    val displayPath = "$displayPrefix/$cleanName"
                    pendingUris[displayPath] = uri
                    return FileSinkTarget().apply {
                        setFD(pfd.detachFd().toLong())
                        setDisplayPath(displayPath)
                    }
                } else {
                    val dir = File(context.getExternalFilesDir(Environment.DIRECTORY_DOWNLOADS), "fto")
                    dir.mkdirs()
                    val target = uniqueFile(dir, cleanName)
                    val pfd = android.os.ParcelFileDescriptor.open(
                        target,
                        android.os.ParcelFileDescriptor.MODE_CREATE or
                            android.os.ParcelFileDescriptor.MODE_TRUNCATE or
                            android.os.ParcelFileDescriptor.MODE_WRITE_ONLY
                    )
                    return FileSinkTarget().apply {
                        setFD(pfd.detachFd().toLong())
                        setDisplayPath(target.absolutePath)
                    }
                }
            }
            override fun commitSingleFile(displayPath: String) {
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                    val uri = pendingUris.remove(displayPath) ?: return
                    val values = ContentValues().apply {
                        put(MediaStore.Downloads.IS_PENDING, 0)
                    }
                    context.contentResolver.update(uri, values, null, null)
                }
            }
            override fun abortSingleFile(displayPath: String) {
                if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                    val uri = pendingUris.remove(displayPath) ?: return
                    context.contentResolver.delete(uri, null, null)
                } else {
                    runCatching { File(displayPath).delete() }
                }
            }
        }
    }
    fun publishStagedArchive(stagedDir: File): String {
        if (!stagedDir.exists()) return stagedDir.absolutePath
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q) {
            return stagedDir.absolutePath
        }
        val folderName = sanitizeSegment(stagedDir.name)
        val baseRelPath = "${Environment.DIRECTORY_DOWNLOADS}/FTO/$folderName"
        stagedDir.walkTopDown().filter { it.isFile }.forEach { file ->
            val relParent = file.parentFile?.relativeTo(stagedDir)?.path
                ?.replace('\\', '/')
                ?.trim('/')
                .orEmpty()
            val relDir = if (relParent.isEmpty()) baseRelPath else "$baseRelPath/$relParent"
            val values = ContentValues().apply {
                put(MediaStore.Downloads.DISPLAY_NAME, sanitizeSegment(file.name))
                put(MediaStore.Downloads.MIME_TYPE, guessMimeType(file.name))
                put(MediaStore.Downloads.RELATIVE_PATH, relDir)
                put(MediaStore.Downloads.IS_PENDING, 1)
            }
            val uri = context.contentResolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values)
            if (uri != null) {
                try {
                    context.contentResolver.openOutputStream(uri)?.use { out ->
                        FileInputStream(file).use { input ->
                            input.copyTo(out, 64 * 1024)
                        }
                    }
                    val done = ContentValues().apply {
                        put(MediaStore.Downloads.IS_PENDING, 0)
                    }
                    context.contentResolver.update(uri, done, null, null)
                } catch (_: Throwable) {
                    context.contentResolver.delete(uri, null, null)
                }
            }
        }
        runCatching { stagedDir.deleteRecursively() }
        return "Downloads/FTO/$folderName"
    }
    private fun queryFileMeta(uri: Uri): Pair<String, Long> {
        var name = uri.lastPathSegment?.substringAfterLast('/') ?: "file"
        var size = -1L
        context.contentResolver.query(
            uri,
            arrayOf(OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE),
            null,
            null,
            null
        )?.use { cursor ->
            if (cursor.moveToFirst()) {
                val nameIdx = cursor.getColumnIndex(OpenableColumns.DISPLAY_NAME)
                val sizeIdx = cursor.getColumnIndex(OpenableColumns.SIZE)
                if (nameIdx >= 0 && !cursor.isNull(nameIdx)) {
                    name = cursor.getString(nameIdx)
                }
                if (sizeIdx >= 0 && !cursor.isNull(sizeIdx)) {
                    size = cursor.getLong(sizeIdx)
                }
            }
        }
        return sanitizeSegment(name) to size
    }
    private fun guessMimeType(name: String): String {
        val ext = name.substringAfterLast('.', "").lowercase()
        if (ext.isEmpty()) return "application/octet-stream"
        return MimeTypeMap.getSingleton().getMimeTypeFromExtension(ext) ?: "application/octet-stream"
    }
    private fun uniqueFile(dir: File, name: String): File {
        var candidate = File(dir, name)
        if (!candidate.exists()) return candidate
        val dot = name.lastIndexOf('.')
        val stem = if (dot > 0) name.substring(0, dot) else name
        val ext = if (dot > 0) name.substring(dot) else ""
        var i = 1
        while (candidate.exists()) {
            candidate = File(dir, "$stem ($i)$ext")
            i++
        }
        return candidate
    }
    companion object {
        fun sanitizeSegment(raw: String): String {
            val cleaned = raw.trim().replace('/', '_').replace('\\', '_')
            return if (cleaned.isEmpty() || cleaned == "." || cleaned == "..") "file" else cleaned
        }
    }
}