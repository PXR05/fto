package dev.pxr0.fto.ui.theme

import androidx.compose.foundation.Canvas
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Typography
import androidx.compose.material3.darkColorScheme
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.Path
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.Font
import androidx.compose.ui.text.font.FontFamily
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.pxr0.fto.R

object FtoColors {
    val Bg = Color(0xFF050507)
    val Surface = Color(0xFF0B0C0F)
    val Surface2 = Color(0xFF111318)
    val Line = Color(0xFF181B22)
    val LineStrong = Color(0xFF242832)
    val Ink = Color(0xFFECEBE6)
    val Muted = Color(0xFF888D98)
    val Dim = Color(0xFF5A5F6C)
    val Accent = Color(0xFFD9FF4D)
    val AccentInk = Color(0xFF050507)
    val Good = Color(0xFF4ADE80)
    val Danger = Color(0xFFF87171)
    val DangerBg = Color(0xFF231215)
}

val FontSatoshi = FontFamily(
    Font(R.font.satoshi_regular, FontWeight.Normal),
    Font(R.font.satoshi_medium, FontWeight.Medium),
    Font(R.font.satoshi_bold, FontWeight.SemiBold),
    Font(R.font.satoshi_bold, FontWeight.Bold)
)
val FontMono = FontFamily(Font(R.font.jetbrains_mono))
val MonoTracking = (-0.75).sp
val MonoCodeTracking = 0.6.sp

private val FtoDarkColors = darkColorScheme(
    primary = FtoColors.Accent,
    onPrimary = FtoColors.AccentInk,
    background = FtoColors.Bg,
    onBackground = FtoColors.Ink,
    surface = FtoColors.Surface,
    onSurface = FtoColors.Ink,
    surfaceVariant = FtoColors.Surface2,
    onSurfaceVariant = FtoColors.Muted,
    outline = FtoColors.LineStrong,
    error = FtoColors.Danger,
    onError = FtoColors.Bg
)

private val FtoTypography = Typography(
    titleLarge = TextStyle(fontFamily = FontSatoshi, fontWeight = FontWeight.Bold, fontSize = 28.sp, letterSpacing = (-0.6).sp, color = FtoColors.Ink),
    titleMedium = TextStyle(fontFamily = FontSatoshi, fontWeight = FontWeight.Bold, fontSize = 18.sp, letterSpacing = (-0.3).sp, color = FtoColors.Ink),
    titleSmall = TextStyle(fontFamily = FontSatoshi, fontWeight = FontWeight.Medium, fontSize = 15.sp, color = FtoColors.Ink),
    bodyMedium = TextStyle(fontFamily = FontSatoshi, fontWeight = FontWeight.Normal, fontSize = 15.sp, color = FtoColors.Ink),
    bodySmall = TextStyle(fontFamily = FontSatoshi, fontWeight = FontWeight.Normal, fontSize = 13.sp, color = FtoColors.Muted),
    labelMedium = TextStyle(fontFamily = FontSatoshi, fontWeight = FontWeight.Medium, fontSize = 12.sp, color = FtoColors.Muted)
)

@Composable
fun FtoTheme(content: @Composable () -> Unit) {
    MaterialTheme(
        colorScheme = FtoDarkColors,
        typography = FtoTypography,
        content = content
    )
}

@Composable
fun FtoBrandMark(size: Dp = 24.dp) {
    Canvas(
        modifier = Modifier
            .size(size)
            .clip(RoundedCornerShape(4.dp))
    ) {
        drawRect(Color(0xFF090A0C))
        val u = this.size.width / 64f
        val fPath = Path().apply {
            moveTo(12f * u, 12f * u)
            lineTo(52f * u, 12f * u)
            lineTo(52f * u, 20f * u)
            lineTo(20f * u, 20f * u)
            lineTo(20f * u, 28f * u)
            lineTo(44f * u, 28f * u)
            lineTo(44f * u, 36f * u)
            lineTo(20f * u, 36f * u)
            lineTo(20f * u, 52f * u)
            lineTo(12f * u, 52f * u)
            close()
        }
        drawPath(fPath, Color(0xFFF3F2EE))
        drawRect(FtoColors.Accent, Offset(44f * u, 44f * u), Size(8f * u, 8f * u))
    }
}