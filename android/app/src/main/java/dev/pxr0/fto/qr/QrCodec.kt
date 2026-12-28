package dev.pxr0.fto.qr

import android.graphics.Bitmap
import android.graphics.ImageFormat
import androidx.camera.core.ImageProxy
import com.google.zxing.BarcodeFormat
import com.google.zxing.BinaryBitmap
import com.google.zxing.DecodeHintType
import com.google.zxing.EncodeHintType
import com.google.zxing.LuminanceSource
import com.google.zxing.PlanarYUVLuminanceSource
import com.google.zxing.Result
import com.google.zxing.ResultMetadataType
import com.google.zxing.common.BitMatrix
import com.google.zxing.common.GlobalHistogramBinarizer
import com.google.zxing.common.HybridBinarizer
import com.google.zxing.qrcode.QRCodeReader
import com.google.zxing.qrcode.QRCodeWriter
import com.google.zxing.qrcode.decoder.ErrorCorrectionLevel
import java.io.ByteArrayOutputStream
import java.nio.charset.StandardCharsets

object QrCodec {

    const val FG_COLOR: Int = 0xFFECEBE6.toInt()
    const val BG_COLOR: Int = 0xFF0B0C0F.toInt()

    private val decodeHints: Map<DecodeHintType, Any> = mapOf(
        DecodeHintType.TRY_HARDER to true,
        DecodeHintType.POSSIBLE_FORMATS to listOf(BarcodeFormat.QR_CODE),
        DecodeHintType.CHARACTER_SET to "ISO-8859-1"
    )

    fun encodeMatrix(payload: ByteArray, quietModules: Int = 2): BitMatrix {
        val text = String(payload, StandardCharsets.ISO_8859_1)
        val hints = mapOf(
            EncodeHintType.ERROR_CORRECTION to ErrorCorrectionLevel.L,
            EncodeHintType.CHARACTER_SET to "ISO-8859-1",
            EncodeHintType.MARGIN to quietModules
        )
        return QRCodeWriter().encode(text, BarcodeFormat.QR_CODE, 0, 0, hints)
    }

    fun encodeMonochromeBitmap(payload: ByteArray, minSizePx: Int = 420): Bitmap {
        val matrix = encodeMatrix(payload, quietModules = 2)
        val mw = matrix.width
        val mh = matrix.height
        val cell = (minSizePx / maxOf(mw, mh)).coerceAtLeast(4)
        val w = mw * cell
        val h = mh * cell
        val pixels = IntArray(w * h)
        for (my in 0 until mh) {
            for (mx in 0 until mw) {
                val color = if (matrix.get(mx, my)) FG_COLOR else BG_COLOR
                val yStart = my * cell
                val xStart = mx * cell
                for (dy in 0 until cell) {
                    val rowOffset = (yStart + dy) * w + xStart
                    for (dx in 0 until cell) {
                        pixels[rowOffset + dx] = color
                    }
                }
            }
        }
        return Bitmap.createBitmap(pixels, w, h, Bitmap.Config.ARGB_8888)
    }

    fun decodeFromImageProxy(image: ImageProxy): ByteArray? {
        if (image.format != ImageFormat.YUV_420_888) return null
        val yPlane = image.planes[0]
        val yBuffer = yPlane.buffer
        val rowStride = yPlane.rowStride
        val pixelStride = yPlane.pixelStride
        val width = image.width
        val height = image.height

        val yBytes = ByteArray(width * height)
        if (pixelStride == 1 && rowStride == width) {
            yBuffer.rewind()
            yBuffer.get(yBytes, 0, yBytes.size)
        } else {
            val rowBuf = ByteArray(rowStride)
            yBuffer.rewind()
            for (row in 0 until height) {
                val toRead = minOf(rowStride, yBuffer.remaining())
                yBuffer.get(rowBuf, 0, toRead)
                var dst = row * width
                var src = 0
                for (col in 0 until width) {
                    yBytes[dst++] = rowBuf[src]
                    src += pixelStride
                }
            }
        }

        val source = PlanarYUVLuminanceSource(
            yBytes,
            width,
            height,
            0,
            0,
            width,
            height,
            false
        )
        return decodeFromLuminance(source)
    }

    fun decodeFromLuminance(source: LuminanceSource): ByteArray? {
        val reader = QRCodeReader()
        val inverted = source.invert()
        val attempts = listOf(
            BinaryBitmap(HybridBinarizer(inverted)),
            BinaryBitmap(HybridBinarizer(source)),
            BinaryBitmap(GlobalHistogramBinarizer(inverted)),
            BinaryBitmap(GlobalHistogramBinarizer(source))
        )
        for (bitmap in attempts) {
            val result = runCatching { reader.decode(bitmap, decodeHints) }.getOrNull()
            reader.reset()
            if (result != null) {
                return extractRawBytes(result)
            }
        }
        return null
    }

    fun extractRawBytes(result: Result): ByteArray {
        val meta = result.resultMetadata
        @Suppress("UNCHECKED_CAST")
        val segments = meta?.get(ResultMetadataType.BYTE_SEGMENTS) as? List<ByteArray>
        if (!segments.isNullOrEmpty()) {
            val out = ByteArrayOutputStream()
            for (seg in segments) {
                out.write(seg)
            }
            val bytes = out.toByteArray()
            if (bytes.isNotEmpty()) return bytes
        }
        return result.text.toByteArray(StandardCharsets.ISO_8859_1)
    }
}
