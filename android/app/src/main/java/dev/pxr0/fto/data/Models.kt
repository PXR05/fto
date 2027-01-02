package dev.pxr0.fto.data

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.net.Uri
import androidx.compose.runtime.Immutable
import org.json.JSONArray
import org.json.JSONObject
import java.util.Base64

@Immutable
data class EngineStatus(
    val running: Boolean = false,
    val peerId: String = "",
    val shortId: String = "",
    val deviceName: String = "",
    val listenAddr: String = "",
    val lanEnabled: Boolean = true,
    val signalUrl: String = "",
    val signalWsConnected: Boolean = false,
    val onlinePeers: Int = 0,
    val inboxCount: Int = 0
)

@Immutable
data class PeerItem(
    val id: String,
    val name: String,
    val fingerprint: String,
    val publicKey: String = "",
    val addrs: List<String> = emptyList(),
    val source: String = "",
    val trusted: Boolean = false,
    val autoAccept: Boolean = false,
    val trustTier: String = "",
    val trustState: String = "",
    val online: Boolean = false,
    val lastSeen: String = ""
)

@Immutable
data class InboxItem(
    val id: String,
    val peerId: String,
    val peerName: String,
    val name: String,
    val totalSize: Long,
    val isArchive: Boolean,
    val entryCount: Int = 1,
    val payloadType: String = "",
    val mimeType: String = "",
    val inlineText: String = "",
    val thumbnailB64: String = "",
    val thumbnailMime: String = "",
    val receivedAt: String = ""
)

private val ACTIVE_TRANSFER_STATES = setOf(
    "preparing",
    "waiting_for_peer",
    "connecting",
    "handshaking",
    "waiting_approval",
    "transferring",
    "reconnecting",
    "resuming",
    "verifying"
)

private val TERMINAL_TRANSFER_STATES = setOf("completed", "rejected", "cancelled", "error")

@Immutable
data class TransferProgress(
    val id: String,
    val direction: String,
    val peerName: String = "",
    val fileName: String = "",
    val state: String = "",
    val bytesTransferred: Long = 0L,
    val totalBytes: Long = 0L,
    val resumedFrom: Long = 0L,
    val speedBps: Double = 0.0,
    val etaMs: Long = 0L,
    val pathType: String = "",
    val sha256: String = "",
    val savedPath: String = "",
    val payloadType: String = "",
    val mimeType: String = "",
    val textContent: String = "",
    val peerTrustTier: String = "",
    val error: String = ""
) {
    val isActive: Boolean
        get() = state in ACTIVE_TRANSFER_STATES

    val isTerminal: Boolean
        get() = state in TERMINAL_TRANSFER_STATES

    val fraction: Float
        get() = if (totalBytes > 0L) (bytesTransferred.toDouble() / totalBytes.toDouble()).toFloat().coerceIn(0f, 1f) else 0f
}

@Immutable
data class DaemonSettings(
    val deviceName: String = "",
    val listenPort: Int = 45872,
    val lanDiscoveryPort: Int = 45871,
    val outputDir: String = "",
    val policy: String = "ask",
    val discoverable: Boolean = true,
    val enableLan: Boolean = true,
    val enableNatMap: Boolean = true,
    val enableBirthdayPunch: Boolean = true,
    val birthdaySockets: Int = 64,
    val signalUrl: String = ""
)

@Immutable
data class SelectedFile(
    val uri: Uri,
    val name: String,
    val relPath: String,
    val size: Long,
    val folderName: String? = null
)

data class OneOffSessionState(
    val transferId: String,
    val code: String,
    val ticket: String,
    val qrPayload: ByteArray
)

data class ScannedQr(
    val kind: String,
    val value: String,
    val name: String = ""
)

@Immutable
data class LocalInterfaceInfo(
    val ip: String,
    val kind: String,
    val iface: String
)

object FtoJson {
    fun parseStatus(raw: String): EngineStatus {
        if (raw.isBlank()) return EngineStatus()
        val o = JSONObject(raw)
        return EngineStatus(
            running = o.optBoolean("running"),
            peerId = o.optString("peer_id"),
            shortId = o.optString("short_id"),
            deviceName = o.optString("device_name"),
            listenAddr = o.optString("listen_addr"),
            lanEnabled = o.optBoolean("lan_enabled", true),
            signalUrl = o.optString("signal_url"),
            signalWsConnected = o.optBoolean("signal_ws_connected"),
            onlinePeers = o.optInt("online_peers"),
            inboxCount = o.optInt("inbox_count")
        )
    }

    fun parsePeers(raw: String): List<PeerItem> {
        if (raw.isBlank() || raw == "null") return emptyList()
        val arr = JSONArray(raw)
        val out = ArrayList<PeerItem>(arr.length())
        for (i in 0 until arr.length()) {
            val o = arr.getJSONObject(i)
            val addrsArr = o.optJSONArray("addrs")
            val addrs = ArrayList<String>()
            if (addrsArr != null) {
                for (j in 0 until addrsArr.length()) {
                    addrs.add(addrsArr.optString(j))
                }
            }
            out.add(
                PeerItem(
                    id = o.optString("id"),
                    name = o.optString("name"),
                    fingerprint = o.optString("fingerprint"),
                    publicKey = o.optString("public_key"),
                    addrs = addrs,
                    source = o.optString("source"),
                    trusted = o.optBoolean("trusted"),
                    autoAccept = o.optBoolean("auto_accept"),
                    trustTier = o.optString("trust_tier"),
                    trustState = o.optString("trust_state"),
                    online = o.optBoolean("online"),
                    lastSeen = o.optString("last_seen")
                )
            )
        }
        return out
    }

    fun parseInbox(raw: String): List<InboxItem> {
        if (raw.isBlank() || raw == "null") return emptyList()
        val arr = JSONArray(raw)
        val out = ArrayList<InboxItem>(arr.length())
        for (i in 0 until arr.length()) {
            val o = arr.getJSONObject(i)
            out.add(
                InboxItem(
                    id = o.optString("id"),
                    peerId = o.optString("peer_id"),
                    peerName = o.optString("peer_name"),
                    name = o.optString("name"),
                    totalSize = o.optLong("total_size"),
                    isArchive = o.optBoolean("is_archive"),
                    entryCount = o.optInt("entry_count", 1),
                    payloadType = o.optString("payload_type"),
                    mimeType = o.optString("mime_type"),
                    inlineText = o.optString("inline_text"),
                    thumbnailB64 = o.optString("thumbnail_b64"),
                    thumbnailMime = o.optString("thumbnail_mime"),
                    receivedAt = o.optString("received_at")
                )
            )
        }
        return out
    }

    fun parseTransferProgress(o: JSONObject): TransferProgress {
        return TransferProgress(
            id = o.optString("id"),
            direction = o.optString("direction"),
            peerName = o.optString("peer_name"),
            fileName = o.optString("file_name"),
            state = o.optString("state"),
            bytesTransferred = o.optLong("bytes_transferred"),
            totalBytes = o.optLong("total_bytes"),
            resumedFrom = o.optLong("resumed_from"),
            speedBps = o.optDouble("speed_bps", 0.0),
            etaMs = o.optLong("eta_ms"),
            pathType = o.optString("path_type"),
            sha256 = o.optString("sha256"),
            savedPath = o.optString("saved_path"),
            payloadType = o.optString("payload_type"),
            mimeType = o.optString("mime_type"),
            textContent = o.optString("text_content"),
            peerTrustTier = o.optString("peer_trust_tier"),
            error = o.optString("error")
        )
    }

    fun parseSettings(raw: String): DaemonSettings {
        if (raw.isBlank()) return DaemonSettings()
        val o = JSONObject(raw)
        return DaemonSettings(
            deviceName = o.optString("device_name"),
            listenPort = o.optInt("listen_port", 45872),
            lanDiscoveryPort = o.optInt("lan_discovery_port", 45871),
            outputDir = o.optString("output_dir"),
            policy = o.optString("policy", "ask"),
            discoverable = o.optBoolean("discoverable", true),
            enableLan = o.optBoolean("enable_lan", true),
            enableNatMap = o.optBoolean("enable_nat_map", true),
            enableBirthdayPunch = o.optBoolean("enable_birthday_punch", true),
            birthdaySockets = o.optInt("birthday_sockets", 64),
            signalUrl = o.optString("signal_url")
        )
    }

    fun encodeSettings(s: DaemonSettings): String {
        return JSONObject().apply {
            put("device_name", s.deviceName)
            put("listen_port", s.listenPort)
            put("lan_discovery_port", s.lanDiscoveryPort)
            put("output_dir", s.outputDir)
            put("policy", s.policy)
            put("discoverable", s.discoverable)
            put("enable_lan", s.enableLan)
            put("enable_nat_map", s.enableNatMap)
            put("enable_birthday_punch", s.enableBirthdayPunch)
            put("birthday_sockets", s.birthdaySockets)
            put("signal_url", s.signalUrl)
        }.toString()
    }

    fun parseScannedQr(raw: String): ScannedQr {
        val o = JSONObject(raw)
        return ScannedQr(
            kind = o.optString("kind", "unknown"),
            value = o.optString("value"),
            name = o.optString("name")
        )
    }

    fun encodeLocalInterfaces(entries: List<LocalInterfaceInfo>): String {
        val arr = JSONArray()
        for (e in entries) {
            arr.put(
                JSONObject().apply {
                    put("ip", e.ip)
                    put("kind", e.kind)
                    put("interface", e.iface)
                }
            )
        }
        return arr.toString()
    }
}

fun formatBytes(bytes: Long): String {
    if (bytes < 0L) return "0 B"
    val unit = 1024L
    if (bytes < unit) return "$bytes B"
    var div = unit
    var exp = 0
    var v = bytes / unit
    while (v >= unit && exp < 5) {
        div *= unit
        exp++
        v /= unit
    }
    val tenths = ((bytes * 10L) + (div / 2L)) / div
    val whole = tenths / 10L
    val frac = tenths % 10L
    val prefix = "KMGTPE"[exp]
    return "$whole.$frac ${prefix}iB"
}

fun formatSpeed(bps: Double): String {
    if (bps <= 0.0) return "0 B/s"
    return "${formatBytes(bps.toLong())}/s"
}

fun formatEta(ms: Long): String {
    if (ms <= 0L) return "--"
    val secs = (ms + 500L) / 1000L
    if (secs < 1L) return "<1s"
    val mins = secs / 60L
    val remSecs = secs % 60L
    return if (mins > 0L) "${mins}m ${remSecs}s" else "${remSecs}s"
}

fun shortHash(h: String): String {
    val trimmed = h.trim()
    if (trimmed.length <= 16) return trimmed
    return "${trimmed.take(8)}...${trimmed.takeLast(8)}"
}

const val MAX_THUMBNAIL_BYTES = 16 * 1024
const val MAX_THUMBNAIL_B64_LEN = ((MAX_THUMBNAIL_BYTES + 2) / 3) * 4

fun validateThumbnailBytes(b64: String, mime: String): ByteArray? {
    if (b64.isEmpty() || mime.isEmpty()) return null
    val normalizedMime = mime.trim().lowercase()
    if (normalizedMime != "image/jpeg" && normalizedMime != "image/webp") return null
    if (b64.length > MAX_THUMBNAIL_B64_LEN) return null
    val raw = try {
        Base64.getDecoder().decode(b64)
    } catch (_: IllegalArgumentException) {
        return null
    }
    if (raw.isEmpty() || raw.size > MAX_THUMBNAIL_BYTES) return null
    return when (normalizedMime) {
        "image/jpeg" -> {
            if (raw.size >= 3 &&
                (raw[0].toInt() and 0xFF) == 0xFF &&
                (raw[1].toInt() and 0xFF) == 0xD8 &&
                (raw[2].toInt() and 0xFF) == 0xFF
            ) raw else null
        }
        "image/webp" -> {
            if (raw.size >= 12 &&
                raw[0] == 'R'.code.toByte() &&
                raw[1] == 'I'.code.toByte() &&
                raw[2] == 'F'.code.toByte() &&
                raw[3] == 'F'.code.toByte() &&
                raw[8] == 'W'.code.toByte() &&
                raw[9] == 'E'.code.toByte() &&
                raw[10] == 'B'.code.toByte() &&
                raw[11] == 'P'.code.toByte()
            ) raw else null
        }
        else -> null
    }
}

fun decodeThumbnailBitmap(b64: String, mime: String): Bitmap? {
    val raw = validateThumbnailBytes(b64, mime) ?: return null
    return runCatching {
        val boundsOpts = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        BitmapFactory.decodeByteArray(raw, 0, raw.size, boundsOpts)
        val w = boundsOpts.outWidth
        val h = boundsOpts.outHeight
        if (w <= 0 || h <= 0 || w > 512 || h > 512) return@runCatching null
        BitmapFactory.decodeByteArray(raw, 0, raw.size)
    }.getOrNull()
}
