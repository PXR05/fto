package dev.pxr0.fto

import com.google.zxing.RGBLuminanceSource
import dev.pxr0.fto.qr.QrCodec
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertNotNull
import org.junit.Test

class QrCodecTest {

    private fun renderPixels(payload: ByteArray, fg: Int, bg: Int): Triple<IntArray, Int, Int> {
        val matrix = QrCodec.encodeMatrix(payload, quietModules = 2)
        val cell = 4
        val w = matrix.width * cell
        val h = matrix.height * cell
        val pixels = IntArray(w * h)
        for (my in 0 until matrix.height) {
            for (mx in 0 until matrix.width) {
                val c = if (matrix.get(mx, my)) fg else bg
                for (dy in 0 until cell) {
                    val row = (my * cell + dy) * w + mx * cell
                    for (dx in 0 until cell) {
                        pixels[row + dx] = c
                    }
                }
            }
        }
        return Triple(pixels, w, h)
    }

    @Test
    fun decodesInvertedBinaryPairPayload() {
        val payload = byteArrayOf(
            'f'.code.toByte(), 't'.code.toByte(), 'p'.code.toByte(), 0x00,
            0x02, 0x03, 0x04, 0xFF.toByte(), 0x80.toByte(), 0xFE.toByte(), 0x01,
            0x00, 0xAA.toByte(), 0x55
        )
        val (pixels, w, h) = renderPixels(payload, QrCodec.FG_COLOR, QrCodec.BG_COLOR)
        val decoded = QrCodec.decodeFromLuminance(RGBLuminanceSource(w, h, pixels))
        assertNotNull(decoded)
        assertArrayEquals(payload, decoded)
    }

    @Test
    fun decodesInvertedBinaryOfferPayload() {
        val payload = byteArrayOf(
            'f'.code.toByte(), 't'.code.toByte(), 'o'.code.toByte(), 0x00,
            0x02, 0x10, 0xDE.toByte(), 0xAD.toByte(), 0xBE.toByte(), 0xEF.toByte(),
            0x00, 0x7F, 0x81.toByte(), 0xC0.toByte()
        )
        val (pixels, w, h) = renderPixels(payload, QrCodec.FG_COLOR, QrCodec.BG_COLOR)
        val decoded = QrCodec.decodeFromLuminance(RGBLuminanceSource(w, h, pixels))
        assertNotNull(decoded)
        assertArrayEquals(payload, decoded)
    }

    @Test
    fun decodesStandardDarkOnLightQr() {
        val payload = "ABCD-2345".toByteArray()
        val (pixels, w, h) = renderPixels(payload, 0xFF000000.toInt(), 0xFFFFFFFF.toInt())
        val decoded = QrCodec.decodeFromLuminance(RGBLuminanceSource(w, h, pixels))
        assertNotNull(decoded)
        assertArrayEquals(payload, decoded)
    }
}
