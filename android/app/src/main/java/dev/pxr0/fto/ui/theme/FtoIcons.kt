package dev.pxr0.fto.ui.theme

import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.SolidColor
import androidx.compose.ui.graphics.StrokeCap
import androidx.compose.ui.graphics.StrokeJoin
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.graphics.vector.PathBuilder
import androidx.compose.ui.graphics.vector.path
import androidx.compose.ui.unit.dp

object FtoIcons {
    private val strokeColor = SolidColor(Color.White)

    private fun icon(name: String, strokeWidth: Float = 1.9f, build: PathBuilder.() -> Unit): ImageVector {
        return ImageVector.Builder(
            name = name,
            defaultWidth = 24.dp,
            defaultHeight = 24.dp,
            viewportWidth = 24f,
            viewportHeight = 24f
        ).apply {
            path(
                fill = null,
                stroke = strokeColor,
                strokeLineWidth = strokeWidth,
                strokeLineCap = StrokeCap.Round,
                strokeLineJoin = StrokeJoin.Round,
                pathBuilder = build
            )
        }.build()
    }

    val Send: ImageVector by lazy {
        icon("FtoSend", 2.0f) {
            moveTo(7f, 17f)
            lineTo(17f, 7f)
            moveTo(7f, 7f)
            horizontalLineTo(17f)
            verticalLineTo(17f)
        }
    }

    val Receive: ImageVector by lazy {
        icon("FtoReceive", 2.0f) {
            moveTo(17f, 7f)
            lineTo(7f, 17f)
            moveTo(17f, 17f)
            horizontalLineTo(7f)
            verticalLineTo(7f)
        }
    }

    val Peers: ImageVector by lazy {
        icon("FtoPeers", 1.9f) {
            moveTo(5f, 4f)
            horizontalLineTo(19f)
            arcTo(2f, 2f, 0f, false, true, 21f, 6f)
            verticalLineTo(14f)
            arcTo(2f, 2f, 0f, false, true, 19f, 16f)
            horizontalLineTo(5f)
            arcTo(2f, 2f, 0f, false, true, 3f, 14f)
            verticalLineTo(6f)
            arcTo(2f, 2f, 0f, false, true, 5f, 4f)
            close()
            moveTo(2f, 20f)
            horizontalLineTo(22f)
        }
    }

    val Settings: ImageVector by lazy {
        icon("FtoSettings", 1.9f) {
            moveTo(4f, 7f)
            horizontalLineTo(7f)
            moveTo(11f, 7f)
            horizontalLineTo(20f)
            moveTo(9f, 5f)
            arcTo(2f, 2f, 0f, true, true, 9f, 9f)
            arcTo(2f, 2f, 0f, true, true, 9f, 5f)
            moveTo(4f, 17f)
            horizontalLineTo(13f)
            moveTo(17f, 17f)
            horizontalLineTo(20f)
            moveTo(15f, 15f)
            arcTo(2f, 2f, 0f, true, true, 15f, 19f)
            arcTo(2f, 2f, 0f, true, true, 15f, 15f)
        }
    }

    val Upload: ImageVector by lazy {
        icon("FtoUpload", 1.8f) {
            moveTo(12f, 16f)
            verticalLineTo(4f)
            moveTo(7f, 9f)
            lineTo(12f, 4f)
            lineTo(17f, 9f)
            moveTo(4f, 20f)
            horizontalLineTo(20f)
        }
    }

    val File: ImageVector by lazy {
        icon("FtoFile", 1.8f) {
            moveTo(14f, 2f)
            horizontalLineTo(6f)
            arcTo(2f, 2f, 0f, false, false, 4f, 4f)
            verticalLineTo(20f)
            arcTo(2f, 2f, 0f, false, false, 6f, 22f)
            horizontalLineTo(18f)
            arcTo(2f, 2f, 0f, false, false, 20f, 20f)
            verticalLineTo(8f)
            close()
            moveTo(14f, 2f)
            verticalLineTo(8f)
            horizontalLineTo(20f)
        }
    }

    val Folder: ImageVector by lazy {
        icon("FtoFolder", 1.8f) {
            moveTo(3f, 6f)
            arcTo(2f, 2f, 0f, false, true, 5f, 4f)
            horizontalLineTo(10f)
            lineTo(12f, 6f)
            horizontalLineTo(19f)
            arcTo(2f, 2f, 0f, false, true, 21f, 8f)
            verticalLineTo(18f)
            arcTo(2f, 2f, 0f, false, true, 19f, 20f)
            horizontalLineTo(5f)
            arcTo(2f, 2f, 0f, false, true, 3f, 18f)
            close()
        }
    }

    val Qr: ImageVector by lazy {
        icon("FtoQr", 1.8f) {
            moveTo(4f, 3f); horizontalLineTo(9f); arcTo(1f, 1f, 0f, false, true, 10f, 4f); verticalLineTo(9f); arcTo(1f, 1f, 0f, false, true, 9f, 10f); horizontalLineTo(4f); arcTo(1f, 1f, 0f, false, true, 3f, 9f); verticalLineTo(4f); arcTo(1f, 1f, 0f, false, true, 4f, 3f); close()
            moveTo(15f, 3f); horizontalLineTo(20f); arcTo(1f, 1f, 0f, false, true, 21f, 4f); verticalLineTo(9f); arcTo(1f, 1f, 0f, false, true, 20f, 10f); horizontalLineTo(15f); arcTo(1f, 1f, 0f, false, true, 14f, 9f); verticalLineTo(4f); arcTo(1f, 1f, 0f, false, true, 15f, 3f); close()
            moveTo(4f, 14f); horizontalLineTo(9f); arcTo(1f, 1f, 0f, false, true, 10f, 15f); verticalLineTo(20f); arcTo(1f, 1f, 0f, false, true, 9f, 21f); horizontalLineTo(4f); arcTo(1f, 1f, 0f, false, true, 3f, 20f); verticalLineTo(15f); arcTo(1f, 1f, 0f, false, true, 4f, 14f); close()
            moveTo(14f, 14f); horizontalLineTo(17f); verticalLineTo(17f); horizontalLineTo(14f); close()
            moveTo(17f, 17f); horizontalLineTo(21f); verticalLineTo(21f); horizontalLineTo(17f); close()
        }
    }

    val Scan: ImageVector by lazy {
        icon("FtoScan", 1.9f) {
            moveTo(4f, 8f); verticalLineTo(5f); arcTo(1f, 1f, 0f, false, true, 5f, 4f); horizontalLineTo(8f)
            moveTo(16f, 4f); horizontalLineTo(19f); arcTo(1f, 1f, 0f, false, true, 20f, 5f); verticalLineTo(8f)
            moveTo(20f, 16f); verticalLineTo(19f); arcTo(1f, 1f, 0f, false, true, 19f, 20f); horizontalLineTo(16f)
            moveTo(8f, 20f); horizontalLineTo(5f); arcTo(1f, 1f, 0f, false, true, 4f, 19f); verticalLineTo(16f)
            moveTo(8f, 12f); horizontalLineTo(16f)
        }
    }

    val Copy: ImageVector by lazy {
        icon("FtoCopy", 1.8f) {
            moveTo(11f, 9f); horizontalLineTo(19f); arcTo(2f, 2f, 0f, false, true, 21f, 11f); verticalLineTo(19f); arcTo(2f, 2f, 0f, false, true, 19f, 21f); horizontalLineTo(11f); arcTo(2f, 2f, 0f, false, true, 9f, 19f); verticalLineTo(11f); arcTo(2f, 2f, 0f, false, true, 11f, 9f); close()
            moveTo(5f, 15f); horizontalLineTo(4f); arcTo(2f, 2f, 0f, false, true, 2f, 13f); verticalLineTo(4f); arcTo(2f, 2f, 0f, false, true, 4f, 2f); horizontalLineTo(13f); arcTo(2f, 2f, 0f, false, true, 15f, 4f); verticalLineTo(5f)
        }
    }

    val Paste: ImageVector by lazy {
        icon("FtoPaste", 1.8f) {
            moveTo(9f, 2f); horizontalLineTo(15f); arcTo(1f, 1f, 0f, false, true, 16f, 3f); verticalLineTo(5f); arcTo(1f, 1f, 0f, false, true, 15f, 6f); horizontalLineTo(9f); arcTo(1f, 1f, 0f, false, true, 8f, 5f); verticalLineTo(3f); arcTo(1f, 1f, 0f, false, true, 9f, 2f); close()
            moveTo(16f, 4f); horizontalLineTo(18f); arcTo(2f, 2f, 0f, false, true, 20f, 6f); verticalLineTo(20f); arcTo(2f, 2f, 0f, false, true, 18f, 22f); horizontalLineTo(6f); arcTo(2f, 2f, 0f, false, true, 4f, 20f); verticalLineTo(6f); arcTo(2f, 2f, 0f, false, true, 6f, 4f); horizontalLineTo(8f)
        }
    }

    val Refresh: ImageVector by lazy {
        icon("FtoRefresh", 1.8f) {
            moveTo(21f, 12f)
            arcTo(9f, 9f, 0f, true, true, 18.36f, 5.64f)
            moveTo(21f, 3f)
            verticalLineTo(9f)
            horizontalLineTo(15f)
        }
    }

    val Plus: ImageVector by lazy {
        icon("FtoPlus", 2.0f) {
            moveTo(12f, 5f); verticalLineTo(19f)
            moveTo(5f, 12f); horizontalLineTo(19f)
        }
    }

    val Close: ImageVector by lazy {
        icon("FtoClose", 2.0f) {
            moveTo(18f, 6f); lineTo(6f, 18f)
            moveTo(6f, 6f); lineTo(18f, 18f)
        }
    }

    val ArrowRight: ImageVector by lazy {
        icon("FtoArrowRight", 2.0f) {
            moveTo(5f, 12f); horizontalLineTo(19f)
            moveTo(13f, 6f); lineTo(19f, 12f); lineTo(13f, 18f)
        }
    }

    val FlashOn: ImageVector by lazy {
        icon("FtoFlashOn", 1.85f) {
            moveTo(8f, 7f); horizontalLineTo(16f); verticalLineTo(10f); lineTo(14.5f, 12.2f); verticalLineTo(20f)
            arcTo(1.5f, 1.5f, 0f, false, true, 13f, 21.5f); horizontalLineTo(11f)
            arcTo(1.5f, 1.5f, 0f, false, true, 9.5f, 20f); verticalLineTo(12.2f); lineTo(8f, 10f); close()
            moveTo(12f, 2.5f); verticalLineTo(4.5f)
            moveTo(6.5f, 3.8f); lineTo(7.8f, 5.2f)
            moveTo(17.5f, 3.8f); lineTo(16.2f, 5.2f)
            moveTo(12f, 14.5f); verticalLineTo(16.5f)
        }
    }

    val FlashOff: ImageVector by lazy {
        icon("FtoFlashOff", 1.85f) {
            moveTo(8f, 7f); horizontalLineTo(16f); verticalLineTo(10f); lineTo(14.5f, 12.2f); verticalLineTo(20f)
            arcTo(1.5f, 1.5f, 0f, false, true, 13f, 21.5f); horizontalLineTo(11f)
            arcTo(1.5f, 1.5f, 0f, false, true, 9.5f, 20f); verticalLineTo(12.2f); lineTo(8f, 10f); close()
            moveTo(4f, 4f); lineTo(20f, 20f)
        }
    }

    val Check: ImageVector by lazy {
        icon("FtoCheck", 2.0f) {
            moveTo(5f, 12.5f)
            lineTo(9.5f, 17f)
            lineTo(19f, 7.5f)
        }
    }

    val ChevronDown: ImageVector by lazy {
        icon("FtoChevronDown", 1.9f) {
            moveTo(6f, 9f)
            lineTo(12f, 15f)
            lineTo(18f, 9f)
        }
    }
}
