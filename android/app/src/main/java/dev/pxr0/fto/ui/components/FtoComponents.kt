package dev.pxr0.fto.ui.components

import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.tween
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.Canvas
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ColumnScope
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Button
import androidx.compose.material3.ButtonDefaults
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.remember
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.geometry.CornerRadius
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.geometry.Size
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.FilterQuality
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.pxr0.fto.data.TransferProgress
import dev.pxr0.fto.data.formatBytes
import dev.pxr0.fto.data.shortHash
import dev.pxr0.fto.qr.QrCodec
import dev.pxr0.fto.ui.theme.FontMono
import dev.pxr0.fto.ui.theme.MonoTracking
import dev.pxr0.fto.ui.theme.FontSatoshi
import dev.pxr0.fto.ui.theme.FtoColors
import dev.pxr0.fto.ui.theme.FtoIcons

@Composable
fun FtoDivider(modifier: Modifier = Modifier) {
    Box(
        modifier = modifier
            .fillMaxWidth()
            .height(1.dp)
            .background(FtoColors.Line)
    )
}

@Composable
fun FtoProgressBar(
    progress: Float,
    modifier: Modifier = Modifier,
    height: Dp = 6.dp,
    color: Color = FtoColors.Accent,
    trackColor: Color = FtoColors.LineStrong
) {
    val indeterminate = progress < 0f
    val clamped = progress.coerceIn(0f, 1f)
    val animatedProgress by animateFloatAsState(
        targetValue = clamped,
        animationSpec = tween(durationMillis = 180, easing = FastOutSlowInEasing),
        label = "ftoProgress"
    )
    val sweep = if (indeterminate) {
        val infinite = rememberInfiniteTransition(label = "ftoProgressSweep")
        val value by infinite.animateFloat(
            initialValue = -0.35f,
            targetValue = 1.0f,
            animationSpec = infiniteRepeatable(
                animation = tween(durationMillis = 1100, easing = LinearEasing),
                repeatMode = RepeatMode.Restart
            ),
            label = "ftoSweepPos"
        )
        value
    } else {
        0f
    }

    Canvas(
        modifier = modifier
            .fillMaxWidth()
            .height(height)
            .clip(RoundedCornerShape(height))
    ) {
        val radius = CornerRadius(size.height / 2f, size.height / 2f)
        drawRoundRect(
            color = trackColor,
            topLeft = Offset.Zero,
            size = size,
            cornerRadius = radius
        )
        if (indeterminate) {
            val segW = size.width * 0.35f
            val left = (size.width * sweep).coerceAtLeast(0f)
            val right = (size.width * sweep + segW).coerceAtMost(size.width)
            if (right > left) {
                drawRoundRect(
                    color = color,
                    topLeft = Offset(left, 0f),
                    size = Size(right - left, size.height),
                    cornerRadius = radius
                )
            }
        } else if (animatedProgress > 0.002f) {
            val fillW = (size.width * animatedProgress).coerceAtLeast(size.height)
            drawRoundRect(
                color = color,
                topLeft = Offset.Zero,
                size = Size(fillW.coerceAtMost(size.width), size.height),
                cornerRadius = radius
            )
        }
    }
}

@Composable
fun FtoTile(
    modifier: Modifier = Modifier,
    surface: Color = FtoColors.Surface,
    border: Color = FtoColors.Line,
    padding: Dp = 16.dp,
    content: @Composable ColumnScope.() -> Unit
) {
    Column(
        modifier = modifier
            .fillMaxWidth()
            .clip(RoundedCornerShape(16.dp))
            .background(surface)
            .border(1.dp, border, RoundedCornerShape(16.dp))
            .padding(padding),
        content = content
    )
}

@Composable
fun FtoPrimaryButton(
    text: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    icon: ImageVector? = null,
    enabled: Boolean = true,
    height: Dp = 52.dp
) {
    val interaction = remember { MutableInteractionSource() }
    val pressed by interaction.collectIsPressedAsState()
    val scale by animateFloatAsState(
        targetValue = if (pressed && enabled) 0.97f else 1f,
        animationSpec = tween(durationMillis = 90),
        label = "btnScale"
    )
    Button(
        onClick = onClick,
        enabled = enabled,
        interactionSource = interaction,
        modifier = modifier
            .height(height)
            .graphicsLayer {
                scaleX = scale
                scaleY = scale
            },
        shape = RoundedCornerShape(14.dp),
        contentPadding = PaddingValues(horizontal = 16.dp, vertical = 0.dp),
        colors = ButtonDefaults.buttonColors(
            containerColor = FtoColors.Accent,
            contentColor = FtoColors.AccentInk,
            disabledContainerColor = FtoColors.Surface2,
            disabledContentColor = FtoColors.Dim
        )
    ) {
        if (icon != null) {
            Icon(imageVector = icon, contentDescription = null, modifier = Modifier.size(18.dp))
            Spacer(modifier = Modifier.width(8.dp))
        }
        Text(
            text = text,
            fontFamily = FontSatoshi,
            fontWeight = FontWeight.Bold,
            fontSize = 15.sp,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis
        )
    }
}

@Composable
fun FtoSecondaryButton(
    text: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    icon: ImageVector? = null,
    enabled: Boolean = true,
    height: Dp = 52.dp
) {
    val interaction = remember { MutableInteractionSource() }
    val pressed by interaction.collectIsPressedAsState()
    val scale by animateFloatAsState(
        targetValue = if (pressed && enabled) 0.97f else 1f,
        animationSpec = tween(durationMillis = 90),
        label = "secBtnScale"
    )
    OutlinedButton(
        onClick = onClick,
        enabled = enabled,
        interactionSource = interaction,
        modifier = modifier
            .height(height)
            .graphicsLayer {
                scaleX = scale
                scaleY = scale
            },
        shape = RoundedCornerShape(14.dp),
        border = BorderStroke(1.dp, FtoColors.LineStrong),
        contentPadding = PaddingValues(horizontal = 16.dp, vertical = 0.dp),
        colors = ButtonDefaults.outlinedButtonColors(
            containerColor = FtoColors.Surface2,
            contentColor = FtoColors.Ink,
            disabledContentColor = FtoColors.Dim
        )
    ) {
        if (icon != null) {
            Icon(imageVector = icon, contentDescription = null, tint = FtoColors.Muted, modifier = Modifier.size(18.dp))
            Spacer(modifier = Modifier.width(8.dp))
        }
        Text(
            text = text,
            fontFamily = FontSatoshi,
            fontWeight = FontWeight.Medium,
            fontSize = 15.sp,
            maxLines = 1,
            overflow = TextOverflow.Ellipsis
        )
    }
}

@Composable
fun FtoDangerButton(
    text: String,
    onClick: () -> Unit,
    modifier: Modifier = Modifier,
    height: Dp = 44.dp
) {
    val interaction = remember { MutableInteractionSource() }
    val pressed by interaction.collectIsPressedAsState()
    val scale by animateFloatAsState(
        targetValue = if (pressed) 0.97f else 1f,
        animationSpec = tween(durationMillis = 90),
        label = "dangerBtnScale"
    )
    OutlinedButton(
        onClick = onClick,
        interactionSource = interaction,
        modifier = modifier
            .height(height)
            .graphicsLayer {
                scaleX = scale
                scaleY = scale
            },
        shape = RoundedCornerShape(12.dp),
        border = BorderStroke(1.dp, FtoColors.Danger.copy(alpha = 0.55f)),
        contentPadding = PaddingValues(horizontal = 14.dp, vertical = 0.dp),
        colors = ButtonDefaults.outlinedButtonColors(
            containerColor = FtoColors.DangerBg,
            contentColor = FtoColors.Danger
        )
    ) {
        Text(text = text, fontFamily = FontSatoshi, fontWeight = FontWeight.Medium, fontSize = 14.sp, maxLines = 1)
    }
}

@Composable
fun FtoTextField(
    value: String,
    onValueChange: (String) -> Unit,
    placeholder: String,
    modifier: Modifier = Modifier,
    singleLine: Boolean = true,
    mono: Boolean = false,
    trailingIcon: @Composable (() -> Unit)? = null
) {
    OutlinedTextField(
        value = value,
        onValueChange = onValueChange,
        modifier = modifier.fillMaxWidth(),
        singleLine = singleLine,
        trailingIcon = trailingIcon,
        textStyle = TextStyle(
            fontFamily = if (mono) FontMono else FontSatoshi,
            letterSpacing = if (mono) MonoTracking else 0.sp,
            fontSize = 15.sp,
            color = FtoColors.Ink
        ),
        placeholder = {
            Text(
                text = placeholder,
                fontFamily = if (mono) FontMono else FontSatoshi,
            letterSpacing = if (mono) MonoTracking else 0.sp,
                fontSize = 14.sp,
                color = FtoColors.Dim
            )
        },
        shape = RoundedCornerShape(14.dp),
        colors = OutlinedTextFieldDefaults.colors(
            focusedBorderColor = FtoColors.Muted,
            unfocusedBorderColor = FtoColors.LineStrong,
            focusedContainerColor = FtoColors.Surface,
            unfocusedContainerColor = FtoColors.Surface,
            cursorColor = FtoColors.Ink,
            focusedTextColor = FtoColors.Ink,
            unfocusedTextColor = FtoColors.Ink
        )
    )
}

@Composable
fun FtoSwitch(
    checked: Boolean,
    onCheckedChange: (Boolean) -> Unit,
    uncheckedTrack: Color = FtoColors.Surface2
) {
    Switch(
        checked = checked,
        onCheckedChange = onCheckedChange,
        colors = SwitchDefaults.colors(
            checkedThumbColor = FtoColors.Bg,
            checkedTrackColor = FtoColors.Ink,
            uncheckedThumbColor = FtoColors.Muted,
            uncheckedTrackColor = uncheckedTrack
        )
    )
}

@Composable
fun FtoToggleRow(
    label: String,
    checked: Boolean,
    onCheckedChange: (Boolean) -> Unit
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .padding(vertical = 4.dp),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically
    ) {
        Text(
            text = label,
            fontFamily = FontSatoshi,
            fontSize = 15.sp,
            color = FtoColors.Ink,
            modifier = Modifier.weight(1f)
        )
        FtoSwitch(checked = checked, onCheckedChange = onCheckedChange)
    }
}

@Composable
fun CodeInputRow(
    value: String,
    onValueChange: (String) -> Unit,
    placeholder: String,
    onPaste: () -> Unit,
    onSubmit: () -> Unit
) {
    val canSubmit = value.trim().isNotEmpty()
    val bg by animateColorAsState(
        targetValue = if (canSubmit) FtoColors.Accent else FtoColors.Surface,
        animationSpec = tween(durationMillis = 150),
        label = "goBg"
    )
    val border by animateColorAsState(
        targetValue = if (canSubmit) FtoColors.Accent else FtoColors.LineStrong,
        animationSpec = tween(durationMillis = 150),
        label = "goBorder"
    )
    val iconTint by animateColorAsState(
        targetValue = if (canSubmit) FtoColors.AccentInk else FtoColors.Dim,
        animationSpec = tween(durationMillis = 150),
        label = "goTint"
    )
    Row(
        modifier = Modifier.fillMaxWidth(),
        horizontalArrangement = Arrangement.spacedBy(8.dp),
        verticalAlignment = Alignment.CenterVertically
    ) {
        FtoTextField(
            value = value,
            onValueChange = onValueChange,
            placeholder = placeholder,
            mono = true,
            modifier = Modifier.weight(1f),
            trailingIcon = {
                IconButton(onClick = onPaste) {
                    Icon(
                        imageVector = FtoIcons.Paste,
                        contentDescription = "Paste",
                        tint = FtoColors.Muted,
                        modifier = Modifier.size(18.dp)
                    )
                }
            }
        )
        Box(
            modifier = Modifier
                .size(56.dp)
                .clip(RoundedCornerShape(14.dp))
                .background(bg)
                .border(1.dp, border, RoundedCornerShape(14.dp))
                .clickable(enabled = canSubmit, onClick = onSubmit),
            contentAlignment = Alignment.Center
        ) {
            Icon(
                imageVector = FtoIcons.ArrowRight,
                contentDescription = "Go",
                tint = iconTint,
                modifier = Modifier.size(22.dp)
            )
        }
    }
}

@Composable
fun MonochromeQrBox(
    payload: ByteArray,
    size: Dp = 232.dp,
    modifier: Modifier = Modifier
) {
    val bitmap = remember(payload.contentHashCode()) {
        runCatching { QrCodec.encodeMonochromeBitmap(payload, minSizePx = 480) }.getOrNull()
    }
    Box(
        modifier = modifier
            .size(size)
            .clip(RoundedCornerShape(16.dp))
            .background(FtoColors.Surface),
        contentAlignment = Alignment.Center
    ) {
        if (bitmap != null) {
            Image(
                bitmap = bitmap.asImageBitmap(),
                contentDescription = "QR code",
                modifier = Modifier.size(size),
                filterQuality = FilterQuality.None
            )
        }
    }
}

@Composable
fun TransferProgressRow(
    transfer: TransferProgress,
    onCancel: (String) -> Unit,
    onOpen: ((TransferProgress) -> Unit)? = null,
    modifier: Modifier = Modifier
) {
    val statusColor = when (transfer.state) {
        "completed" -> FtoColors.Good
        "error", "rejected", "cancelled" -> FtoColors.Danger
        else -> FtoColors.Muted
    }
    val progress = when {
        transfer.totalBytes > 0L -> transfer.fraction
        transfer.state in setOf("connecting", "handshaking", "waiting_for_peer", "verifying") -> -1f
        else -> 0f
    }
    val metrics = when {
        transfer.state == "completed" -> buildString {
            if (transfer.peerName.isNotEmpty()) append("${transfer.peerName} · ")
            append(formatBytes(transfer.bytesTransferred))
            if (transfer.sha256.isNotEmpty()) append(" · ${shortHash(transfer.sha256)}")
        }
        transfer.error.isNotEmpty() -> transfer.error
        else -> buildString {
            if (transfer.peerName.isNotEmpty()) append("${transfer.peerName} · ")
            append(formatBytes(transfer.bytesTransferred))
            if (transfer.totalBytes > 0L) append(" / ${formatBytes(transfer.totalBytes)}")
        }
    }
    Column(
        modifier = modifier
            .fillMaxWidth()
            .padding(vertical = 8.dp)
    ) {
        Row(
            modifier = Modifier.fillMaxWidth(),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically
        ) {
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(2.dp)
            ) {
                Text(
                    text = transfer.fileName.ifBlank { if (transfer.direction == "send") "Sending" else "Receiving" },
                    fontFamily = FontSatoshi,
                    fontWeight = FontWeight.Bold,
                    fontSize = 14.sp,
                    color = FtoColors.Ink,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis
                )
                Text(
                    text = metrics,
                    fontFamily = FontMono,
                    fontSize = 11.sp,
                    letterSpacing = MonoTracking,
                    color = statusColor,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis
                )
            }
            if (transfer.isActive) {
                Spacer(modifier = Modifier.width(10.dp))
                FtoDangerButton(
                    text = "Cancel",
                    onClick = { onCancel(transfer.id) },
                    height = 32.dp
                )
            } else if (transfer.state == "completed" && onOpen != null) {
                Spacer(modifier = Modifier.width(10.dp))
                FtoSecondaryButton(
                    text = "Open",
                    onClick = { onOpen(transfer) },
                    height = 32.dp
                )
            }
        }

        if (transfer.isActive) {
            Spacer(modifier = Modifier.height(6.dp))
            FtoProgressBar(
                progress = progress,
                height = 3.dp,
                color = FtoColors.Accent,
                trackColor = FtoColors.LineStrong
            )
        }
    }
}
