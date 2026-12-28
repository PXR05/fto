package dev.pxr0.fto.ui

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.SizeTransform
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.animateDpAsState
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInHorizontally
import androidx.compose.animation.slideOutHorizontally
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxHeight
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.pxr0.fto.ui.components.CodeInputRow
import dev.pxr0.fto.ui.components.FtoPrimaryButton
import dev.pxr0.fto.ui.components.FtoSecondaryButton
import dev.pxr0.fto.ui.components.MonochromeQrBox
import dev.pxr0.fto.ui.theme.FontMono
import dev.pxr0.fto.ui.theme.FontSatoshi
import dev.pxr0.fto.ui.theme.FtoColors
import dev.pxr0.fto.ui.theme.FtoIcons
import dev.pxr0.fto.ui.theme.MonoTracking
import dev.pxr0.fto.util.copyText
import dev.pxr0.fto.util.pasteText

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun PairSheet(
    deviceName: String,
    pairTicket: String,
    pairQrPayload: ByteArray,
    onAddPeer: (ticket: String, alias: String) -> Unit,
    onScanPeerQr: () -> Unit,
    onDismiss: () -> Unit
) {
    val context = LocalContext.current
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    var tab by remember { mutableIntStateOf(0) }
    var ticketInput by remember { mutableStateOf("") }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = FtoColors.Surface,
        contentColor = FtoColors.Ink
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 16.dp)
                .navigationBarsPadding(),
            horizontalAlignment = Alignment.CenterHorizontally
        ) {
            BoxWithConstraints(
                modifier = Modifier
                    .fillMaxWidth()
                    .height(44.dp)
                    .clip(RoundedCornerShape(12.dp))
                    .background(FtoColors.Surface2)
                    .border(1.dp, FtoColors.LineStrong, RoundedCornerShape(12.dp))
                    .padding(4.dp)
            ) {
                val segWidth = maxWidth / 2
                val indicatorOffset by animateDpAsState(
                    targetValue = if (tab == 0) 0.dp else segWidth,
                    animationSpec = spring(
                        dampingRatio = Spring.DampingRatioNoBouncy,
                        stiffness = Spring.StiffnessMediumLow
                    ),
                    label = "pairTabIndicator"
                )
                Box(
                    modifier = Modifier
                        .offset(x = indicatorOffset)
                        .width(segWidth)
                        .fillMaxHeight()
                        .clip(RoundedCornerShape(8.dp))
                        .background(FtoColors.LineStrong)
                )
                Row(modifier = Modifier.fillMaxWidth().fillMaxHeight()) {
                    listOf("My QR", "Add peer").forEachIndexed { index, label ->
                        val active = tab == index
                        val textColor by animateColorAsState(
                            targetValue = if (active) FtoColors.Ink else FtoColors.Muted,
                            animationSpec = tween(160),
                            label = "pairTabText"
                        )
                        val interaction = remember { MutableInteractionSource() }
                        Box(
                            modifier = Modifier
                                .weight(1f)
                                .fillMaxHeight()
                                .clip(RoundedCornerShape(8.dp))
                                .clickable(interactionSource = interaction, indication = null) {
                                    tab = index
                                },
                            contentAlignment = Alignment.Center
                        ) {
                            Text(
                                text = label,
                                fontFamily = FontSatoshi,
                                fontSize = 14.sp,
                                fontWeight = if (active) FontWeight.Bold else FontWeight.Medium,
                                color = textColor
                            )
                        }
                    }
                }
            }

            Spacer(modifier = Modifier.height(20.dp))

            AnimatedContent(
                targetState = tab,
                modifier = Modifier.fillMaxWidth(),
                transitionSpec = {
                    val forward = targetState > initialState
                    val enter = slideInHorizontally(
                        animationSpec = spring(
                            dampingRatio = Spring.DampingRatioNoBouncy,
                            stiffness = Spring.StiffnessMediumLow
                        )
                    ) { w -> if (forward) w / 4 else -w / 4 } +
                        fadeIn(tween(180, easing = FastOutSlowInEasing))
                    val exit = slideOutHorizontally(
                        animationSpec = spring(
                            dampingRatio = Spring.DampingRatioNoBouncy,
                            stiffness = Spring.StiffnessMedium
                        )
                    ) { w -> if (forward) -w / 4 else w / 4 } +
                        fadeOut(tween(120, easing = FastOutSlowInEasing))
                    (enter togetherWith exit).using(
                        SizeTransform(clip = true) { _, _ ->
                            spring(
                                dampingRatio = Spring.DampingRatioNoBouncy,
                                stiffness = Spring.StiffnessMediumLow
                            )
                        }
                    )
                },
                label = "pairSheetTab"
            ) { currentTab ->
                Column(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalAlignment = Alignment.CenterHorizontally
                ) {
                    if (currentTab == 0) {
                        if (pairQrPayload.isNotEmpty()) {
                            MonochromeQrBox(payload = pairQrPayload, size = 232.dp)
                            Spacer(modifier = Modifier.height(12.dp))
                            Text(
                                text = deviceName.ifBlank { "This device" },
                                fontFamily = FontMono,
                                letterSpacing = MonoTracking,
                                fontSize = 12.sp,
                                color = FtoColors.Muted
                            )
                            Spacer(modifier = Modifier.height(16.dp))
                            FtoSecondaryButton(
                                text = "Copy ticket",
                                icon = FtoIcons.Copy,
                                onClick = { context.copyText("FTO pair ticket", pairTicket) },
                                modifier = Modifier.fillMaxWidth()
                            )
                        }
                    } else {
                        FtoPrimaryButton(
                            text = "Scan QR",
                            icon = FtoIcons.Scan,
                            onClick = {
                                onDismiss()
                                onScanPeerQr()
                            },
                            modifier = Modifier.fillMaxWidth()
                        )
                        Spacer(modifier = Modifier.height(12.dp))
                        CodeInputRow(
                            value = ticketInput,
                            onValueChange = { ticketInput = it },
                            placeholder = "ftp:...",
                            onPaste = {
                                val clip = context.pasteText()
                                if (clip.isNotEmpty()) ticketInput = clip
                            },
                            onSubmit = {
                                val t = ticketInput.trim()
                                if (t.isNotEmpty()) {
                                    onAddPeer(t, "")
                                    onDismiss()
                                }
                            }
                        )
                    }
                }
            }

            Spacer(modifier = Modifier.height(20.dp))
        }
    }
}
