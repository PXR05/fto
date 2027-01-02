package dev.pxr0.fto.ui

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.SizeTransform
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.shrinkVertically
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.pxr0.fto.data.InboxItem
import dev.pxr0.fto.data.TransferProgress
import dev.pxr0.fto.data.decodeThumbnailBitmap
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.withContext
import dev.pxr0.fto.data.formatBytes
import dev.pxr0.fto.ui.components.CodeInputRow
import dev.pxr0.fto.ui.components.FtoDivider
import dev.pxr0.fto.ui.components.FtoPrimaryButton
import dev.pxr0.fto.ui.components.FtoProgressBar
import dev.pxr0.fto.ui.components.FtoSecondaryButton
import dev.pxr0.fto.ui.components.PrimaryBorderBrush
import dev.pxr0.fto.ui.components.PrimaryFillBrush
import dev.pxr0.fto.ui.components.TransferProgressRow
import dev.pxr0.fto.ui.theme.FontMono
import dev.pxr0.fto.ui.theme.MonoTracking
import dev.pxr0.fto.ui.theme.FontSatoshi
import dev.pxr0.fto.ui.theme.FtoColors
import dev.pxr0.fto.ui.theme.FtoIcons
import dev.pxr0.fto.util.isSafeWebUrl
import dev.pxr0.fto.util.openSafeWebUrl
import dev.pxr0.fto.util.openSavedTransfer
import dev.pxr0.fto.util.pasteText

private val InboxActionShape = RoundedCornerShape(12.dp)

@Composable
fun ReceiveScreen(
    inbox: List<InboxItem>,
    inboundTransfers: List<TransferProgress>,
    transferFlowProvider: (String) -> StateFlow<TransferProgress>? = { null },
    isActiveTabProvider: () -> Boolean = { true },
    joiningOneOff: Boolean,
    onRespondInbox: (String, Boolean) -> Unit,
    onJoinOneOff: (String) -> Unit,
    onOpenScanner: () -> Unit,
    onCancelTransfer: (String) -> Unit
) {
    val context = LocalContext.current
    var input by remember { mutableStateOf("") }

    fun pasteClipboard() {
        val clip = context.pasteText()
        if (clip.isNotEmpty()) input = clip
    }

    fun submitCode() {
        val trimmed = input.trim()
        if (trimmed.isNotEmpty()) {
            onJoinOneOff(trimmed)
            input = ""
        }
    }

    val hasItems = inbox.isNotEmpty() || inboundTransfers.isNotEmpty()
    val onOpenTransfer = remember<(TransferProgress) -> Unit>(context) {
        { it ->
            when {
                it.payloadType == "url" && isSafeWebUrl(it.textContent) -> openSafeWebUrl(context, it.textContent)
                it.payloadType == "text" && it.textContent.isNotBlank() -> {
                    val cm = context.getSystemService(android.content.Context.CLIPBOARD_SERVICE) as android.content.ClipboardManager
                    cm.setPrimaryClip(android.content.ClipData.newPlainText("FTO", it.textContent))
                }
                else -> openSavedTransfer(context, it.savedPath, it.fileName)
            }
        }
    }
    val density = LocalDensity.current
    val imeBottom = with(density) { WindowInsets.ime.getBottom(this).toDp() }
    val navBottom = with(density) { WindowInsets.navigationBars.getBottom(this).toDp() }
    val bottomInset = maxOf(navBottom + 76.dp, imeBottom + 12.dp)

    val heroTop = (LocalConfiguration.current.screenHeightDp * 0.26f).dp
    Column(
        modifier = Modifier
            .fillMaxSize()
            .padding(bottom = bottomInset)
    ) {
        AnimatedContent(
            targetState = hasItems,
            modifier = Modifier
                .fillMaxWidth()
                .weight(1f),
            transitionSpec = {
                (fadeIn(tween(180, easing = FastOutSlowInEasing)) togetherWith
                    fadeOut(tween(120, easing = FastOutSlowInEasing)))
                    .using(SizeTransform(clip = false))
            },
            label = "receiveContent"
        ) { populated ->
            if (!populated) {
                Column(
                    modifier = Modifier
                        .fillMaxSize()
                        .padding(start = 20.dp, end = 20.dp, top = heroTop),
                    horizontalAlignment = Alignment.CenterHorizontally
                ) {
                    Icon(
                        imageVector = FtoIcons.Receive,
                        contentDescription = null,
                        tint = FtoColors.Ink,
                        modifier = Modifier.size(48.dp)
                    )
                    Spacer(modifier = Modifier.height(16.dp))
                    Text(
                        text = "Receive",
                        fontFamily = FontSatoshi,
                        fontWeight = FontWeight.Bold,
                        fontSize = 30.sp,
                        letterSpacing = (-0.8).sp,
                        color = FtoColors.Ink
                    )
                }
            } else {
                LazyColumn(
                    modifier = Modifier.fillMaxSize(),
                    contentPadding = PaddingValues(start = 20.dp, end = 20.dp, top = 16.dp, bottom = 16.dp)
                ) {
                    if (inbox.isNotEmpty()) {
                        item {
                            Text(
                                text = "Incoming",
                                fontFamily = FontSatoshi,
                                fontWeight = FontWeight.Bold,
                                fontSize = 24.sp,
                                letterSpacing = (-0.5).sp,
                                color = FtoColors.Ink
                            )
                            Spacer(modifier = Modifier.height(8.dp))
                            FtoDivider()
                        }
                        items(inbox, key = { it.id }, contentType = { "inbox" }) { item ->
                            val onAccept = remember(item.id, onRespondInbox) { { onRespondInbox(item.id, true) } }
                            val onReject = remember(item.id, onRespondInbox) { { onRespondInbox(item.id, false) } }
                            val thumbBitmap by produceState<ImageBitmap?>(
                                initialValue = null,
                                key1 = item.id,
                                key2 = item.thumbnailB64
                            ) {
                                value = if (item.thumbnailB64.isEmpty()) {
                                    null
                                } else {
                                    withContext(Dispatchers.Default) {
                                        decodeThumbnailBitmap(item.thumbnailB64, item.thumbnailMime)?.asImageBitmap()
                                    }
                                }
                            }
                            Column(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .animateItem(
                                        fadeInSpec = tween(200, easing = FastOutSlowInEasing),
                                        placementSpec = spring(
                                            dampingRatio = Spring.DampingRatioNoBouncy,
                                            stiffness = Spring.StiffnessMediumLow
                                        ),
                                        fadeOutSpec = tween(140, easing = FastOutSlowInEasing)
                                    )
                                    .padding(vertical = 8.dp)
                            ) {
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    horizontalArrangement = Arrangement.spacedBy(12.dp),
                                    verticalAlignment = Alignment.CenterVertically
                                ) {
                                    val bmp = thumbBitmap
                                    if (bmp != null) {
                                        Image(
                                            bitmap = bmp,
                                            contentDescription = item.name,
                                            contentScale = ContentScale.Crop,
                                            modifier = Modifier
                                                .size(56.dp)
                                                .clip(RoundedCornerShape(10.dp))
                                                .border(1.dp, FtoColors.LineStrong, RoundedCornerShape(10.dp))
                                        )
                                    }
                                    Column(modifier = Modifier.weight(1f)) {
                                        Text(
                                            text = item.peerName,
                                            fontFamily = FontSatoshi,
                                            fontWeight = FontWeight.Bold,
                                            fontSize = 15.sp,
                                            color = FtoColors.Ink
                                        )
                                        val meta = remember(item.name, item.totalSize, item.isArchive, item.entryCount) {
                                            buildString {
                                                append("${item.name} · ${formatBytes(item.totalSize)}")
                                                if (item.isArchive && item.entryCount > 0) append(" · ${item.entryCount} files")
                                            }
                                        }
                                        Text(
                                            text = meta,
                                            fontFamily = FontMono,
                                            fontSize = 11.sp,
                                            letterSpacing = MonoTracking,
                                            color = FtoColors.Muted,
                                            maxLines = 1,
                                            overflow = TextOverflow.Ellipsis
                                        )
                                    }
                                }
                                Spacer(modifier = Modifier.height(8.dp))
                                Row(
                                    modifier = Modifier.fillMaxWidth(),
                                    horizontalArrangement = Arrangement.spacedBy(8.dp)
                                ) {
                                    Box(
                                        modifier = Modifier
                                            .weight(1f)
                                            .height(40.dp)
                                            .background(PrimaryFillBrush, InboxActionShape)
                                            .border(1.dp, PrimaryBorderBrush, InboxActionShape)
                                            .clickable(onClick = onAccept),
                                        contentAlignment = Alignment.Center
                                    ) {
                                        Text(
                                            text = "Accept",
                                            fontFamily = FontSatoshi,
                                            fontWeight = FontWeight.Bold,
                                            fontSize = 14.sp,
                                            color = FtoColors.AccentInk,
                                            maxLines = 1
                                        )
                                    }
                                    Box(
                                        modifier = Modifier
                                            .height(40.dp)
                                            .background(FtoColors.DangerBg, InboxActionShape)
                                            .border(1.dp, FtoColors.Danger.copy(alpha = 0.55f), InboxActionShape)
                                            .clickable(onClick = onReject)
                                            .padding(horizontal = 16.dp),
                                        contentAlignment = Alignment.Center
                                    ) {
                                        Text(
                                            text = "Reject",
                                            fontFamily = FontSatoshi,
                                            fontWeight = FontWeight.Medium,
                                            fontSize = 14.sp,
                                            color = FtoColors.Danger,
                                            maxLines = 1
                                        )
                                    }
                                }
                            }
                            FtoDivider()
                        }
                    }

                    if (inboundTransfers.isNotEmpty()) {
                        item {
                            if (inbox.isNotEmpty()) Spacer(modifier = Modifier.height(20.dp))
                            Text(
                                text = "Received",
                                fontFamily = FontSatoshi,
                                fontWeight = FontWeight.Bold,
                                fontSize = if (inbox.isEmpty()) 24.sp else 18.sp,
                                letterSpacing = (-0.4).sp,
                                color = FtoColors.Ink
                            )
                            Spacer(modifier = Modifier.height(4.dp))
                        }
                        items(inboundTransfers, key = { it.id }, contentType = { "tx" }) { tx ->
                            val flow = remember(tx.id, transferFlowProvider) { transferFlowProvider(tx.id) }
                            Column(modifier = Modifier.fillMaxWidth()) {
                                TransferProgressRow(
                                    transfer = tx,
                                    onCancel = onCancelTransfer,
                                    liveFlow = flow,
                                    collectLiveProvider = isActiveTabProvider,
                                    onOpen = onOpenTransfer
                                )
                                FtoDivider()
                            }
                        }
                    }
                }
            }
        }

        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 20.dp, vertical = 10.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp)
        ) {
            AnimatedVisibility(
                visible = joiningOneOff,
                enter = expandVertically(
                    spring(
                        dampingRatio = Spring.DampingRatioNoBouncy,
                        stiffness = Spring.StiffnessMediumLow
                    )
                ) + fadeIn(tween(180)),
                exit = shrinkVertically(
                    spring(
                        dampingRatio = Spring.DampingRatioNoBouncy,
                        stiffness = Spring.StiffnessMedium
                    )
                ) + fadeOut(tween(130))
            ) {
                Column(
                    modifier = Modifier.fillMaxWidth(),
                    verticalArrangement = Arrangement.spacedBy(6.dp)
                ) {
                    FtoProgressBar(progress = -1f, height = 4.dp)
                    Text(
                        text = "Connecting...",
                        fontFamily = FontSatoshi,
                        fontSize = 12.sp,
                        color = FtoColors.Muted
                    )
                }
            }
            CodeInputRow(
                value = input,
                onValueChange = { input = it },
                placeholder = "ABCD-2345",
                onPaste = { pasteClipboard() },
                onSubmit = { submitCode() }
            )
            if (inbox.isNotEmpty()) {
                FtoSecondaryButton(
                    text = "Scan QR",
                    icon = FtoIcons.Scan,
                    onClick = onOpenScanner,
                    modifier = Modifier.fillMaxWidth()
                )
            } else {
                FtoPrimaryButton(
                    text = "Scan QR",
                    icon = FtoIcons.Scan,
                    onClick = onOpenScanner,
                    modifier = Modifier.fillMaxWidth()
                )
            }
        }
    }
}
