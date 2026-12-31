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
import androidx.compose.animation.scaleIn
import androidx.compose.animation.shrinkVertically
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.material3.minimumInteractiveComponentSize
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.material3.pulltorefresh.PullToRefreshDefaults
import androidx.compose.material3.pulltorefresh.rememberPullToRefreshState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.pxr0.fto.data.PeerItem
import dev.pxr0.fto.data.shortHash
import dev.pxr0.fto.ui.components.FtoDangerButton
import dev.pxr0.fto.ui.components.FtoDivider
import dev.pxr0.fto.ui.components.FtoOnlineDot
import dev.pxr0.fto.ui.components.FtoPillBadge
import dev.pxr0.fto.ui.components.FtoPrimaryButton
import dev.pxr0.fto.ui.components.FtoSecondaryButton
import dev.pxr0.fto.ui.components.PrimaryBorderBrush
import dev.pxr0.fto.ui.components.PrimaryFillBrush
import dev.pxr0.fto.ui.theme.FontMono
import dev.pxr0.fto.ui.theme.FontSatoshi
import dev.pxr0.fto.ui.theme.FtoColors
import dev.pxr0.fto.ui.theme.FtoIcons
import dev.pxr0.fto.ui.theme.MonoTracking

@OptIn(ExperimentalMaterial3Api::class)
@Composable
fun PeersScreen(
    deviceName: String,
    acceptPolicy: String,
    peers: List<PeerItem>,
    isRefreshing: Boolean,
    pairTicket: String,
    pairQrPayload: ByteArray,
    onRefresh: () -> Unit,
    onTrustPeer: (String, String) -> Unit,
    onRemovePeer: (String) -> Unit,
    onSetAutoAccept: (String, Boolean) -> Unit,
    onSetTrustTier: (String, String) -> Unit = { _, _ -> },
    onRespondTrust: (String, Boolean) -> Unit = { _, _ -> },
    onScanPeerQr: () -> Unit,
    openPairInitially: Boolean = false,
    onPairOpened: () -> Unit = {}
) {
    var showPairSheet by remember { mutableStateOf(false) }
    LaunchedEffect(openPairInitially) {
        if (openPairInitially) {
            showPairSheet = true
            onPairOpened()
        }
    }
    var expandedPeerKey by remember { mutableStateOf<String?>(null) }
    val pullState = rememberPullToRefreshState()
    val haptics = LocalHapticFeedback.current

    val crossedRefresh = pullState.distanceFraction >= 1f
    LaunchedEffect(crossedRefresh) {
        if (crossedRefresh && !isRefreshing) {
            haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
        }
    }

    if (showPairSheet) {
        PairSheet(
            deviceName = deviceName,
            pairTicket = pairTicket,
            pairQrPayload = pairQrPayload,
            onAddPeer = onTrustPeer,
            onScanPeerQr = onScanPeerQr,
            onDismiss = { showPairSheet = false }
        )
    }

    val heroTop = (LocalConfiguration.current.screenHeightDp * 0.26f).dp
    Column(
        modifier = Modifier
            .fillMaxSize()
            .navigationBarsPadding()
            .padding(bottom = 76.dp)
    ) {
        PullToRefreshBox(
            isRefreshing = isRefreshing,
            onRefresh = onRefresh,
            state = pullState,
            modifier = Modifier
                .fillMaxWidth()
                .weight(1f),
            indicator = {
                PullToRefreshDefaults.Indicator(
                    state = pullState,
                    isRefreshing = isRefreshing,
                    modifier = Modifier.align(Alignment.TopCenter),
                    containerColor = FtoColors.Surface2,
                    color = FtoColors.Accent
                )
            }
        ) {
            AnimatedContent(
                targetState = peers.isNotEmpty(),
                modifier = Modifier.fillMaxSize(),
                transitionSpec = {
                    (fadeIn(tween(220, easing = FastOutSlowInEasing)) +
                        scaleIn(tween(220, easing = FastOutSlowInEasing), initialScale = 0.98f) togetherWith
                        fadeOut(tween(140)))
                        .using(SizeTransform(clip = false))
                },
                label = "peersContent"
            ) { hasPeers ->
                if (!hasPeers) {
                    Column(
                        modifier = Modifier
                            .fillMaxSize()
                            .verticalScroll(rememberScrollState())
                            .padding(start = 20.dp, end = 20.dp, top = heroTop),
                        horizontalAlignment = Alignment.CenterHorizontally
                    ) {
                        Icon(
                            imageVector = FtoIcons.Peers,
                            contentDescription = null,
                            tint = FtoColors.Ink,
                            modifier = Modifier.size(48.dp)
                        )
                        Spacer(modifier = Modifier.height(16.dp))
                        Text(
                            text = "No peers",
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
                        item {
                            Text(
                                text = "Peers",
                                fontFamily = FontSatoshi,
                                fontWeight = FontWeight.Bold,
                                fontSize = 24.sp,
                                letterSpacing = (-0.5).sp,
                                color = FtoColors.Ink
                            )
                            Spacer(modifier = Modifier.height(10.dp))
                            FtoDivider()
                        }

                        items(
                            items = peers,
                            key = { it.id.ifBlank { it.fingerprint } },
                            contentType = { "peer" }
                        ) { peer ->
                            val peerKey = peer.id.ifBlank { peer.fingerprint }
                            val peerTarget = peer.id.ifBlank { peer.name }
                            val canExpand = peer.trusted || peer.trustState == "pending_outbound"
                            val expanded = canExpand && expandedPeerKey == peerKey
                            val handleToggle = remember(peerKey, canExpand, expanded) {
                                {
                                    if (canExpand) {
                                        haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                        expandedPeerKey = if (expanded) null else peerKey
                                    }
                                }
                            }
                            val handleTrust = remember(peerTarget, peer.name, onTrustPeer) {
                                { onTrustPeer(peerTarget, peer.name) }
                            }
                            val handleAutoAccept = remember(peerTarget, onSetAutoAccept) {
                                { enabled: Boolean -> onSetAutoAccept(peerTarget, enabled) }
                            }
                            val handleTrustTier = remember(peerTarget, onSetTrustTier) {
                                { tier: String -> onSetTrustTier(peerTarget, tier) }
                            }
                            val handleRespondTrust = remember(peerTarget, onRespondTrust) {
                                { accept: Boolean -> onRespondTrust(peerTarget, accept) }
                            }
                            val handleRemove = remember(peerKey, peerTarget, onRemovePeer) {
                                {
                                    if (expandedPeerKey == peerKey) expandedPeerKey = null
                                    onRemovePeer(peerTarget)
                                }
                            }
                            CompactPeerRow(
                                peer = peer,
                                showAutoAccept = acceptPolicy != "trusted",
                                expanded = expanded,
                                onToggleExpand = handleToggle,
                                onTrust = handleTrust,
                                onSetAutoAccept = handleAutoAccept,
                                onSetTrustTier = handleTrustTier,
                                onRespondTrust = handleRespondTrust,
                                onRemove = handleRemove,
                                modifier = Modifier.animateItem(
                                    fadeInSpec = tween(180, easing = FastOutSlowInEasing),
                                    placementSpec = spring(
                                        dampingRatio = Spring.DampingRatioNoBouncy,
                                        stiffness = Spring.StiffnessMediumLow
                                    ),
                                    fadeOutSpec = tween(130, easing = FastOutSlowInEasing)
                                )
                            )
                            FtoDivider()
                        }
                    }
                }
            }
        }

        Box(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 20.dp, vertical = 10.dp)
        ) {
            FtoPrimaryButton(
                text = "Add peer",
                icon = FtoIcons.Plus,
                onClick = { showPairSheet = true },
                modifier = Modifier.fillMaxWidth()
            )
        }
    }
}

private val PeerActionShape = RoundedCornerShape(10.dp)

@Composable
private fun CompactPeerRow(
    peer: PeerItem,
    showAutoAccept: Boolean,
    expanded: Boolean,
    onToggleExpand: () -> Unit,
    onTrust: () -> Unit,
    onSetAutoAccept: (Boolean) -> Unit,
    onSetTrustTier: (String) -> Unit,
    onRespondTrust: (Boolean) -> Unit,
    onRemove: () -> Unit,
    modifier: Modifier = Modifier
) {
    val canExpand = peer.trusted || peer.trustState == "pending_outbound"

    val subtitle = remember(peer.addrs, peer.fingerprint, peer.source, peer.online) {
        val primary = peer.addrs.firstOrNull() ?: shortHash(peer.fingerprint)
        val tag = when {
            peer.online && peer.source.isNotBlank() -> peer.source
            peer.online -> "Online"
            else -> "Offline"
        }
        "$primary · $tag"
    }

    Column(
        modifier = modifier.fillMaxWidth()
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .defaultMinSize(minHeight = 56.dp)
                .then(
                    if (canExpand) {
                        Modifier.clickable(onClick = onToggleExpand)
                    } else {
                        Modifier
                    }
                )
                .padding(vertical = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(10.dp)
        ) {
            FtoOnlineDot(online = peer.online)

            Column(
                modifier = Modifier.weight(1f),
                verticalArrangement = Arrangement.spacedBy(2.dp)
            ) {
                Row(
                    modifier = Modifier.height(20.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp)
                ) {
                    Text(
                        text = peer.name.ifBlank { shortHash(peer.fingerprint) },
                        fontFamily = FontSatoshi,
                        fontWeight = FontWeight.Bold,
                        fontSize = 15.sp,
                        lineHeight = 18.sp,
                        color = FtoColors.Ink,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f, fill = false)
                    )
                    val badgeText = when {
                        peer.trustState == "pending_inbound" -> "REQUEST"
                        peer.trustState == "pending_outbound" -> "PENDING"
                        peer.trusted && peer.trustTier == "self" -> "SELF"
                        peer.trusted && (peer.trustTier == "trusted" || peer.autoAccept) -> "TRUSTED"
                        else -> ""
                    }
                    if (badgeText.isNotEmpty()) {
                        FtoPillBadge(text = badgeText, active = peer.trusted)
                    }
                }
                Text(
                    text = subtitle,
                    fontFamily = FontMono,
                    fontSize = 11.sp,
                    letterSpacing = MonoTracking,
                    color = FtoColors.Dim,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis
                )
            }

            if (peer.trustState == "pending_inbound") {
                Row(horizontalArrangement = Arrangement.spacedBy(6.dp)) {
                    Box(
                        modifier = Modifier
                            .height(34.dp)
                            .background(PrimaryFillBrush, PeerActionShape)
                            .border(1.dp, PrimaryBorderBrush, PeerActionShape)
                            .clickable { onRespondTrust(true) }
                            .padding(horizontal = 12.dp),
                        contentAlignment = Alignment.Center
                    ) {
                        Text(
                            text = "Accept",
                            fontFamily = FontSatoshi,
                            fontWeight = FontWeight.Bold,
                            fontSize = 13.sp,
                            color = FtoColors.AccentInk,
                            maxLines = 1
                        )
                    }
                    Box(
                        modifier = Modifier
                            .height(34.dp)
                            .background(FtoColors.Surface2, PeerActionShape)
                            .border(1.dp, FtoColors.LineStrong, PeerActionShape)
                            .clickable { onRespondTrust(false) }
                            .padding(horizontal = 12.dp),
                        contentAlignment = Alignment.Center
                    ) {
                        Text(
                            text = "Decline",
                            fontFamily = FontSatoshi,
                            fontWeight = FontWeight.Medium,
                            fontSize = 13.sp,
                            color = FtoColors.Ink,
                            maxLines = 1
                        )
                    }
                }
            } else if (peer.trusted || peer.trustState == "pending_outbound") {
                Box(
                    modifier = Modifier
                        .minimumInteractiveComponentSize()
                        .size(36.dp),
                    contentAlignment = Alignment.Center
                ) {
                    Icon(
                        imageVector = FtoIcons.ChevronDown,
                        contentDescription = if (expanded) "Collapse peer actions" else "Expand peer actions",
                        tint = FtoColors.Muted,
                        modifier = Modifier
                            .size(18.dp)
                            .graphicsLayer { rotationZ = if (expanded) 180f else 0f }
                    )
                }
            } else {
                Box(
                    modifier = Modifier
                        .minimumInteractiveComponentSize()
                        .height(36.dp)
                        .background(FtoColors.Surface2, PeerActionShape)
                        .border(1.dp, FtoColors.LineStrong, PeerActionShape)
                        .clickable(onClick = onTrust)
                        .padding(horizontal = 14.dp),
                    contentAlignment = Alignment.Center
                ) {
                    Text(
                        text = "Trust",
                        fontFamily = FontSatoshi,
                        fontWeight = FontWeight.Medium,
                        fontSize = 13.sp,
                        color = FtoColors.Ink,
                        maxLines = 1
                    )
                }
            }
        }

        AnimatedVisibility(
            visible = expanded,
            enter = expandVertically(
                animationSpec = tween(durationMillis = 140, easing = FastOutSlowInEasing),
                expandFrom = Alignment.Top
            ) + fadeIn(tween(110)),
            exit = shrinkVertically(
                animationSpec = tween(durationMillis = 120, easing = FastOutSlowInEasing),
                shrinkTowards = Alignment.Top
            ) + fadeOut(tween(80))
        ) {
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(start = 22.dp, bottom = 10.dp),
                horizontalArrangement = if (showAutoAccept) Arrangement.SpaceBetween else Arrangement.End,
                verticalAlignment = Alignment.CenterVertically
            ) {
                val activeTier = peer.trustTier.ifBlank { if (peer.autoAccept) "trusted" else "ask" }
                Row(
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    listOf("self" to "Self", "trusted" to "Trusted", "ask" to "Ask").forEach { (id, label) ->
                        val selected = activeTier == id
                        if (selected) {
                            FtoPrimaryButton(
                                text = label,
                                onClick = {},
                                height = 32.dp
                            )
                        } else {
                            FtoSecondaryButton(
                                text = label,
                                onClick = { onSetTrustTier(id) },
                                height = 32.dp
                            )
                        }
                    }
                }
                FtoDangerButton(
                    text = "Remove",
                    onClick = onRemove,
                    height = 36.dp
                )
            }
        }
    }
}
