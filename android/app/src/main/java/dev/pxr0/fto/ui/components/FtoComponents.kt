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
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.OutlinedTextField
import androidx.compose.material3.OutlinedTextFieldDefaults
import androidx.compose.material3.Switch
import androidx.compose.material3.SwitchDefaults
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.State
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.derivedStateOf
import kotlinx.coroutines.flow.StateFlow
import androidx.compose.runtime.getValue
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.ui.draw.shadow
import androidx.compose.ui.graphics.Brush
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.semantics.Role
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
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

private val PillBadgeShape = RoundedCornerShape(4.dp)
private val ActionPillShape = RoundedCornerShape(10.dp)
private val PrimaryBtnShape = RoundedCornerShape(14.dp)
private val DangerBtnShape = RoundedCornerShape(12.dp)

val PrimaryFillBrush: Brush = Brush.verticalGradient(
    0.00f to Color(0xFFE0FF66),
    0.18f to FtoColors.Accent,
    1.00f to Color(0xFFCCE842)
)
val PrimaryBorderBrush: Brush = Brush.verticalGradient(
    0.00f to Color.White.copy(alpha = 0.45f),
    0.22f to Color(0xFFA8CF28),
    1.00f to Color(0xFF9AC21E)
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
    val bg = if (active) FtoColors.Accent.copy(alpha = 0.14f) else FtoColors.Surface2
    val border = if (active) FtoColors.Accent.copy(alpha = 0.45f) else FtoColors.LineStrong
    val fg = if (active) FtoColors.Accent else FtoColors.Muted
    Box(
        modifier = modifier
            .background(bg, PillBadgeShape)
            .border(1.dp, border, PillBadgeShape)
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
    val animatedFill = if (!indeterminate) {
        animateFloatAsState(
            targetValue = clamped,
            animationSpec = tween(durationMillis = 200, easing = LinearEasing),
            label = "ftoProgressFill"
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
        } else {
            val p = animatedFill?.value ?: clamped
            if (p > 0.002f) {
                val fillW = (size.width * p).coerceAtLeast(size.height)
                drawRoundRect(
                    color = color,
                    topLeft = Offset.Zero,
                    size = Size(fillW.coerceAtMost(size.width), size.height),
                    cornerRadius = radius
                )
            }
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
    val contentColor = if (enabled) FtoColors.AccentInk else FtoColors.Dim
    Box(
        modifier = modifier
            .height(height)
            .graphicsLayer {
                scaleX = scale
                scaleY = scale
            }
            .shadow(
                elevation = if (!enabled || pressed) 0.dp else 2.dp,
                shape = PrimaryBtnShape,
                ambientColor = Color.Black,
                spotColor = Color.Black
            )
            .then(
                if (enabled) {
                    Modifier
                        .background(PrimaryFillBrush, PrimaryBtnShape)
                        .border(1.dp, PrimaryBorderBrush, PrimaryBtnShape)
                } else {
                    Modifier
                        .background(FtoColors.Surface2, PrimaryBtnShape)
                        .border(1.dp, FtoColors.Line, PrimaryBtnShape)
                }
            )
            .clip(PrimaryBtnShape)
            .clickable(
                enabled = enabled,
                interactionSource = interaction,
                indication = null,
                role = Role.Button
            ) {
                haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                onClick()
            }
            .padding(horizontal = 16.dp),
        contentAlignment = Alignment.Center
    ) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.Center
        ) {
            if (icon != null) {
                Icon(imageVector = icon, contentDescription = null, tint = contentColor, modifier = Modifier.size(18.dp))
                Spacer(modifier = Modifier.width(8.dp))
            }
            Text(
                text = text,
                fontFamily = FontSatoshi,
                fontWeight = FontWeight.Bold,
                fontSize = 15.sp,
                color = contentColor,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis
            )
        }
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
    val contentColor = if (enabled) FtoColors.Ink else FtoColors.Dim
    val iconColor = if (enabled) FtoColors.Muted else FtoColors.Dim
    Box(
        modifier = modifier
            .height(height)
            .graphicsLayer {
                scaleX = scale
                scaleY = scale
            }
            .then(
                if (enabled) {
                    Modifier
                        .background(FtoColors.Surface2, PrimaryBtnShape)
                        .border(1.dp, FtoColors.LineStrong, PrimaryBtnShape)
                } else {
                    Modifier
                        .background(FtoColors.Surface, PrimaryBtnShape)
                        .border(1.dp, FtoColors.Line, PrimaryBtnShape)
                }
            )
            .clip(PrimaryBtnShape)
            .clickable(
                enabled = enabled,
                interactionSource = interaction,
                indication = null,
                role = Role.Button,
                onClick = onClick
            )
            .padding(horizontal = 14.dp),
        contentAlignment = Alignment.Center
    ) {
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.Center
        ) {
            if (icon != null) {
                Icon(imageVector = icon, contentDescription = null, tint = iconColor, modifier = Modifier.size(18.dp))
                Spacer(modifier = Modifier.width(8.dp))
            }
            Text(
                text = text,
                fontFamily = FontSatoshi,
                fontWeight = FontWeight.Medium,
                fontSize = 14.sp,
                color = contentColor,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis
            )
        }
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
    Box(
        modifier = modifier
            .height(height)
            .graphicsLayer {
                scaleX = scale
                scaleY = scale
            }
            .background(FtoColors.DangerBg, DangerBtnShape)
            .border(1.dp, FtoColors.Danger.copy(alpha = 0.55f), DangerBtnShape)
            .clip(DangerBtnShape)
            .clickable(
                interactionSource = interaction,
                indication = null,
                role = Role.Button,
                onClick = onClick
            )
            .padding(horizontal = 14.dp),
        contentAlignment = Alignment.Center
    ) {
        Text(
            text = text,
            fontFamily = FontSatoshi,
            fontWeight = FontWeight.Medium,
            fontSize = 14.sp,
            color = FtoColors.Danger,
            maxLines = 1
        )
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
    enabled: Boolean = true,
    trailingIcon: @Composable (() -> Unit)? = null
) {
    OutlinedTextField(
        value = value,
        onValueChange = onValueChange,
        modifier = modifier.fillMaxWidth(),
        enabled = enabled,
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
            disabledBorderColor = FtoColors.Line,
            focusedContainerColor = FtoColors.Surface,
            unfocusedContainerColor = FtoColors.Surface,
            disabledContainerColor = FtoColors.Bg,
            cursorColor = FtoColors.Ink,
            focusedTextColor = FtoColors.Ink,
            unfocusedTextColor = FtoColors.Ink,
            disabledTextColor = FtoColors.Dim,
            disabledPlaceholderColor = FtoColors.Dim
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
                .shadow(
                    elevation = if (canSubmit) 2.dp else 0.dp,
                    shape = PrimaryBtnShape,
                    ambientColor = Color.Black,
                    spotColor = Color.Black
                )
                .then(
                    if (canSubmit) {
                        Modifier
                            .background(PrimaryFillBrush, PrimaryBtnShape)
                            .border(1.dp, PrimaryBorderBrush, PrimaryBtnShape)
                    } else {
                        Modifier
                            .background(FtoColors.Surface, PrimaryBtnShape)
                            .border(1.dp, FtoColors.LineStrong, PrimaryBtnShape)
                    }
                )
                .clip(PrimaryBtnShape)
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

private val INDETERMINATE_STATES = setOf("connecting", "handshaking", "waiting_for_peer", "verifying")

@Composable
fun MonochromeQrBox(
    payload: ByteArray,
    size: Dp = 232.dp,
    modifier: Modifier = Modifier
) {
    val payloadKey = remember(payload) { payload.contentHashCode() }
    val imageBitmap by produceState<ImageBitmap?>(initialValue = null, key1 = payloadKey) {
        value = if (payload.isEmpty()) {
            null
        } else {
            withContext(Dispatchers.Default) {
                runCatching { QrCodec.encodeMonochromeBitmap(payload, minSizePx = 480).asImageBitmap() }.getOrNull()
            }
        }
    }
    Box(
        modifier = modifier
            .size(size)
            .clip(RoundedCornerShape(16.dp))
            .background(FtoColors.Surface),
        contentAlignment = Alignment.Center
    ) {
        val bmp = imageBitmap
        if (bmp != null) {
            Image(
                bitmap = bmp,
                contentDescription = "QR code",
                modifier = Modifier.size(size),
                filterQuality = FilterQuality.None
            )
        }
    }
}

private fun formatTransferMetrics(t: TransferProgress): String = when {
    t.state == "completed" -> buildString {
        if (t.peerName.isNotEmpty()) append("${t.peerName} · ")
        append(formatBytes(t.bytesTransferred))
        if (t.sha256.isNotEmpty()) append(" · ${shortHash(t.sha256)}")
    }
    t.state == "reconnecting" -> buildString {
        append("Reconnecting…")
        if (t.totalBytes > 0L) append(" · ${formatBytes(t.bytesTransferred)} / ${formatBytes(t.totalBytes)}")
    }
    t.state == "resuming" -> buildString {
        append("Resuming…")
        if (t.totalBytes > 0L) append(" · ${formatBytes(t.bytesTransferred)} / ${formatBytes(t.totalBytes)}")
    }
    t.error.isNotEmpty() -> t.error
    else -> buildString {
        if (t.peerName.isNotEmpty()) append("${t.peerName} · ")
        append(formatBytes(t.bytesTransferred))
        if (t.totalBytes > 0L) append(" / ${formatBytes(t.totalBytes)}")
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
    val statusColor = when (transfer.state) {
        "completed" -> FtoColors.Good
        "error", "rejected", "cancelled" -> FtoColors.Danger
        else -> FtoColors.Muted
    }
    val title = remember(transfer.fileName, transfer.direction) {
        transfer.fileName.ifBlank { if (transfer.direction == "send") "Sending" else "Receiving" }
    }

    if (!transfer.isActive) {
        val metrics = remember(transfer.state, transfer.peerName, transfer.bytesTransferred, transfer.totalBytes, transfer.sha256, transfer.error) {
            formatTransferMetrics(transfer)
        }
        Row(
            modifier = modifier
                .fillMaxWidth()
                .padding(vertical = 8.dp),
            horizontalArrangement = Arrangement.SpaceBetween,
            verticalAlignment = Alignment.CenterVertically
        ) {
            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(2.dp)
            ) {
                Text(
                    text = title,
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
            if (transfer.state == "completed" && onOpen != null) {
                Spacer(modifier = Modifier.width(10.dp))
                Box(
                    modifier = Modifier
                        .height(32.dp)
                        .background(FtoColors.Surface2, ActionPillShape)
                        .border(1.dp, FtoColors.LineStrong, ActionPillShape)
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
        return
    }

    ActiveTransferProgressContent(
        fallback = transfer,
        title = title,
        statusColor = statusColor,
        liveFlow = liveFlow,
        collectLiveProvider = collectLiveProvider,
        onCancel = onCancel,
        modifier = modifier
    )
}

@Composable
private fun ActiveTransferProgressContent(
    fallback: TransferProgress,
    title: String,
    statusColor: Color,
    liveFlow: StateFlow<TransferProgress>?,
    collectLiveProvider: () -> Boolean,
    onCancel: (String) -> Unit,
    modifier: Modifier = Modifier
) {
    val collectLive by remember(collectLiveProvider) { derivedStateOf { collectLiveProvider() } }
    val liveState = if (collectLive && liveFlow != null) liveFlow.collectAsState() else null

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
                    text = title,
                    fontFamily = FontSatoshi,
                    fontWeight = FontWeight.Bold,
                    fontSize = 14.sp,
                    color = FtoColors.Ink,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis
                )
                LiveTransferMetricsText(
                    fallback = fallback,
                    liveState = liveState,
                    statusColor = statusColor
                )
            }
            Spacer(modifier = Modifier.width(10.dp))
            Box(
                modifier = Modifier
                    .height(32.dp)
                    .background(FtoColors.Danger.copy(alpha = 0.12f), ActionPillShape)
                    .border(1.dp, FtoColors.Danger.copy(alpha = 0.45f), ActionPillShape)
                    .clickable { onCancel(fallback.id) }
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
        }
        Spacer(modifier = Modifier.height(6.dp))
        LiveTransferProgressBar(
            fallback = fallback,
            liveState = liveState
        )
    }
}

@Composable
private fun LiveTransferMetricsText(
    fallback: TransferProgress,
    liveState: State<TransferProgress>?,
    statusColor: Color
) {
    val current = liveState?.value ?: fallback
    Text(
        text = formatTransferMetrics(current),
        fontFamily = FontMono,
        fontSize = 11.sp,
        letterSpacing = MonoTracking,
        color = statusColor,
        maxLines = 1,
        overflow = TextOverflow.Ellipsis
    )
}

@Composable
private fun LiveTransferProgressBar(
    fallback: TransferProgress,
    liveState: State<TransferProgress>?
) {
    val current = liveState?.value ?: fallback
    if (current.totalBytes <= 0L && current.state in INDETERMINATE_STATES) {
        FtoProgressBar(
            progress = -1f,
            height = 3.dp,
            color = FtoColors.Accent,
            trackColor = FtoColors.LineStrong
        )
        return
    }
    val targetProgress = if (current.totalBytes > 0L) current.fraction.coerceIn(0f, 1f) else 0f
    val animatedProgress = animateFloatAsState(
        targetValue = targetProgress,
        animationSpec = tween(durationMillis = 210, easing = LinearEasing),
        label = "txLiveProgress"
    )
    Canvas(
        modifier = Modifier
            .fillMaxWidth()
            .height(3.dp)
    ) {
        val p = animatedProgress.value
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
