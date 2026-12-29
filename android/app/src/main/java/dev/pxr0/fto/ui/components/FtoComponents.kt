package dev.pxr0.fto.ui.components

import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.LinearEasing
import androidx.compose.animation.core.RepeatMode
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.animateFloat
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.infiniteRepeatable
import androidx.compose.animation.core.rememberInfiniteTransition
import androidx.compose.animation.core.spring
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
import androidx.compose.foundation.shape.CircleShape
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
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.derivedStateOf
import kotlinx.coroutines.flow.StateFlow
import androidx.compose.runtime.LaunchedEffect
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
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalHapticFeedback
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
import dev.pxr0.fto.ui.theme.FontSatoshi
import dev.pxr0.fto.ui.theme.FtoColors
import dev.pxr0.fto.ui.theme.FtoIcons
import dev.pxr0.fto.ui.theme.MonoTracking

private val PressSpring = spring<Float>(
    dampingRatio = 0.65f,
    stiffness = Spring.StiffnessMediumLow
)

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
fun FtoOnlineDot(
    online: Boolean,
    modifier: Modifier = Modifier,
    dotSize: Dp = 7.dp
) {
    val dotColor = if (online) FtoColors.Good else FtoColors.Dim
    Box(
        modifier = modifier
            .size(dotSize)
            .background(dotColor, CircleShape)
    )
}

@Composable
fun FtoPillBadge(
    text: String,
    active: Boolean = false,
    modifier: Modifier = Modifier
) {
    val bg by animateColorAsState(
        targetValue = if (active) FtoColors.Accent.copy(alpha = 0.14f) else FtoColors.Surface2,
        animationSpec = tween(160),
        label = "pillBg"
    )
    val border by animateColorAsState(
        targetValue = if (active) FtoColors.Accent.copy(alpha = 0.45f) else FtoColors.LineStrong,
        animationSpec = tween(160),
        label = "pillBorder"
    )
    val fg by animateColorAsState(
        targetValue = if (active) FtoColors.Accent else FtoColors.Muted,
        animationSpec = tween(160),
        label = "pillFg"
    )
    Box(
        modifier = modifier
            .clip(RoundedCornerShape(4.dp))
            .background(bg)
            .border(1.dp, border, RoundedCornerShape(4.dp))
            .padding(horizontal = 5.dp, vertical = 1.dp),
        contentAlignment = Alignment.Center
    ) {
        Text(
            text = text,
            fontFamily = FontMono,
            fontWeight = FontWeight.Medium,
            fontSize = 9.sp,
            lineHeight = 11.sp,
            letterSpacing = MonoTracking,
            color = fg,
            maxLines = 1
        )
    }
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
    val sweepState = if (indeterminate) {
        val infinite = rememberInfiniteTransition(label = "ftoProgressSweep")
        infinite.animateFloat(
            initialValue = -0.35f,
            targetValue = 1.0f,
            animationSpec = infiniteRepeatable(
                animation = tween(durationMillis = 1100, easing = LinearEasing),
                repeatMode = RepeatMode.Restart
            ),
            label = "ftoSweepPos"
        )
    } else {
        null
    }

    Canvas(
        modifier = modifier
            .fillMaxWidth()
            .height(height)
    ) {
        val radius = CornerRadius(size.height / 2f, size.height / 2f)
        drawRoundRect(
            color = trackColor,
            topLeft = Offset.Zero,
            size = size,
            cornerRadius = radius
        )
        if (sweepState != null) {
            val sweep = sweepState.value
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
        } else if (clamped > 0.002f) {
            val fillW = (size.width * clamped).coerceAtLeast(size.height)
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
    val haptics = LocalHapticFeedback.current
    val interaction = remember { MutableInteractionSource() }
    val pressed by interaction.collectIsPressedAsState()
    val scale by animateFloatAsState(
        targetValue = if (pressed && enabled) 0.965f else 1f,
        animationSpec = PressSpring,
        label = "btnScale"
    )
    Button(
        onClick = {
            haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
            onClick()
        },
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
        targetValue = if (pressed && enabled) 0.965f else 1f,
        animationSpec = PressSpring,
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
        contentPadding = PaddingValues(horizontal = 14.dp, vertical = 0.dp),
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
            fontSize = 14.sp,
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
        targetValue = if (pressed) 0.965f else 1f,
        animationSpec = PressSpring,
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
    val haptics = LocalHapticFeedback.current
    Switch(
        checked = checked,
        onCheckedChange = { next ->
            haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
            onCheckedChange(next)
        },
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
    liveFlow: StateFlow<TransferProgress>? = null,
    collectLiveProvider: () -> Boolean = { true },
    modifier: Modifier = Modifier
) {
    val haptics = LocalHapticFeedback.current
    LaunchedEffect(transfer.id, transfer.state) {
        if (transfer.state == "completed") {
            haptics.performHapticFeedback(HapticFeedbackType.LongPress)
        }
    }

    val statusColor = when (transfer.state) {
        "completed" -> FtoColors.Good
        "error", "rejected", "cancelled" -> FtoColors.Danger
        else -> FtoColors.Muted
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
                TransferMetricsText(
                    fallback = transfer,
                    liveFlow = liveFlow,
                    collectLiveProvider = collectLiveProvider,
                    color = statusColor
                )
            }
            if (transfer.isActive) {
                Spacer(modifier = Modifier.width(10.dp))
                Box(
                    modifier = Modifier
                        .height(32.dp)
                        .clip(RoundedCornerShape(10.dp))
                        .background(FtoColors.Danger.copy(alpha = 0.12f))
                        .border(1.dp, FtoColors.Danger.copy(alpha = 0.45f), RoundedCornerShape(10.dp))
                        .clickable { onCancel(transfer.id) }
                        .padding(horizontal = 12.dp),
                    contentAlignment = Alignment.Center
                ) {
                    Text(
                        text = "Cancel",
                        fontFamily = FontSatoshi,
                        fontWeight = FontWeight.SemiBold,
                        fontSize = 13.sp,
                        color = FtoColors.Danger,
                        maxLines = 1
                    )
                }
            } else if (transfer.state == "completed" && onOpen != null) {
                Spacer(modifier = Modifier.width(10.dp))
                Box(
                    modifier = Modifier
                        .height(32.dp)
                        .clip(RoundedCornerShape(10.dp))
                        .background(FtoColors.Surface2)
                        .border(1.dp, FtoColors.LineStrong, RoundedCornerShape(10.dp))
                        .clickable { onOpen.invoke(transfer) }
                        .padding(horizontal = 12.dp),
                    contentAlignment = Alignment.Center
                ) {
                    Text(
                        text = "Open",
                        fontFamily = FontSatoshi,
                        fontWeight = FontWeight.SemiBold,
                        fontSize = 13.sp,
                        color = FtoColors.Ink,
                        maxLines = 1
                    )
                }
            }
        }

        if (transfer.isActive) {
            Spacer(modifier = Modifier.height(6.dp))
            TransferLiveProgressBar(
                fallback = transfer,
                liveFlow = liveFlow,
                collectLiveProvider = collectLiveProvider
            )
        }
    }
}

@Composable
private fun TransferMetricsText(
    fallback: TransferProgress,
    liveFlow: StateFlow<TransferProgress>?,
    collectLiveProvider: () -> Boolean,
    color: Color
) {
    val collectLive by remember(collectLiveProvider) { derivedStateOf { collectLiveProvider() } }
    val t = if (collectLive && liveFlow != null) liveFlow.collectAsState().value else fallback
    val metrics = when {
        t.state == "completed" -> buildString {
            if (t.peerName.isNotEmpty()) append("${t.peerName} · ")
            append(formatBytes(t.bytesTransferred))
            if (t.sha256.isNotEmpty()) append(" · ${shortHash(t.sha256)}")
        }
        t.error.isNotEmpty() -> t.error
        else -> buildString {
            if (t.peerName.isNotEmpty()) append("${t.peerName} · ")
            append(formatBytes(t.bytesTransferred))
            if (t.totalBytes > 0L) append(" / ${formatBytes(t.totalBytes)}")
        }
    }
    Text(
        text = metrics,
        fontFamily = FontMono,
        fontSize = 11.sp,
        letterSpacing = MonoTracking,
        color = color,
        maxLines = 1,
        overflow = TextOverflow.Ellipsis
    )
}

@Composable
private fun TransferLiveProgressBar(
    fallback: TransferProgress,
    liveFlow: StateFlow<TransferProgress>?,
    collectLiveProvider: () -> Boolean
) {
    val collectLive by remember(collectLiveProvider) { derivedStateOf { collectLiveProvider() } }
    val liveState = if (collectLive && liveFlow != null) liveFlow.collectAsState() else null
    val initialIndeterminate = fallback.totalBytes <= 0L &&
        fallback.state in setOf("connecting", "handshaking", "waiting_for_peer", "verifying")
    if (initialIndeterminate && (liveState?.value?.totalBytes ?: fallback.totalBytes) <= 0L) {
        FtoProgressBar(
            progress = -1f,
            height = 3.dp,
            color = FtoColors.Accent,
            trackColor = FtoColors.LineStrong
        )
        return
    }
    Canvas(
        modifier = Modifier
            .fillMaxWidth()
            .height(3.dp)
    ) {
        val t = liveState?.value ?: fallback
        val p = if (t.totalBytes > 0L) t.fraction.coerceIn(0f, 1f) else 0f
        val radius = CornerRadius(size.height / 2f, size.height / 2f)
        drawRoundRect(
            color = FtoColors.LineStrong,
            topLeft = Offset.Zero,
            size = size,
            cornerRadius = radius
        )
        if (p > 0.002f) {
            val fillW = (size.width * p).coerceAtLeast(size.height)
            drawRoundRect(
                color = FtoColors.Accent,
                topLeft = Offset.Zero,
                size = Size(fillW.coerceAtMost(size.width), size.height),
                cornerRadius = radius
            )
        }
    }
}
