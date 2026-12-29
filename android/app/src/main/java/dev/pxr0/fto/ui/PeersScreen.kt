package dev.pxr0.fto.ui

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.SizeTransform
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.animation.expandVertically
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleIn
import androidx.compose.animation.shrinkVertically
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.interaction.collectIsPressedAsState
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
import dev.pxr0.fto.ui.components.FtoSwitch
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
    onScanPeerQr: () -> Unit
) {
    var showPairSheet by remember { mutableStateOf(false) }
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
            .padding(bottom = 92.dp)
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

                        items(peers, key = { it.id.ifBlank { it.fingerprint } }) { peer ->
                            val peerKey = peer.id.ifBlank { peer.fingerprint }
                            val canExpand = peer.trusted || peer.trustState == "pending_outbound"
                            val expanded = canExpand && expandedPeerKey == peerKey
                            CompactPeerRow(
                                peer = peer,
                                showAutoAccept = acceptPolicy != "trusted",
                                expanded = expanded,
                                onToggleExpand = {
                                    if (canExpand) {
                                        haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                        expandedPeerKey = if (expanded) null else peerKey
                                    }
                                },
                                onTrust = { onTrustPeer(peer.id.ifBlank { peer.name }, peer.name) },
                                onSetAutoAccept = { onSetAutoAccept(peer.id.ifBlank { peer.name }, it) },
                                onSetTrustTier = { onSetTrustTier(peer.id.ifBlank { peer.name }, it) },
                                onRespondTrust = { onRespondTrust(peer.id.ifBlank { peer.name }, it) },
                                onRemove = {
                                    if (expandedPeerKey == peerKey) expandedPeerKey = null
                                    onRemovePeer(peer.id.ifBlank { peer.name })
                                },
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
                .padding(horizontal = 20.dp)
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
    val interaction = remember { MutableInteractionSource() }
    val pressed by interaction.collectIsPressedAsState()
    val canExpand = peer.trusted || peer.trustState == "pending_outbound"
    val scale by animateFloatAsState(
        targetValue = if (pressed && canExpand) 0.985f else 1f,
        animationSpec = spring(dampingRatio = 0.7f, stiffness = Spring.StiffnessMediumLow),
        label = "peerRowScale"
    )
    val chevronRotation by animateFloatAsState(
        targetValue = if (expanded) 180f else 0f,
        animationSpec = tween(durationMillis = 140, easing = FastOutSlowInEasing),
        label = "peerChevron"
    )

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
                .graphicsLayer {
                    scaleX = scale
                    scaleY = scale
                }
                .then(
                    if (canExpand) {
                        Modifier.clickable(
                            interactionSource = interaction,
                            indication = null,
                            onClick = onToggleExpand
                        )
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
                    AnimatedVisibility(
                        visible = badgeText.isNotEmpty(),
                        enter = fadeIn(tween(110)) + scaleIn(tween(110), initialScale = 0.85f),
                        exit = fadeOut(tween(90))
                    ) {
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
                    FtoPrimaryButton(
                        text = "Accept",
                        onClick = { onRespondTrust(true) },
                        height = 34.dp
                    )
                    FtoSecondaryButton(
                        text = "Decline",
                        onClick = { onRespondTrust(false) },
                        height = 34.dp
                    )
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
                            .graphicsLayer { rotationZ = chevronRotation }
                    )
                }
            } else {
                FtoSecondaryButton(
                    text = "Trust",
                    onClick = onTrust,
                    modifier = Modifier.minimumInteractiveComponentSize(),
                    height = 36.dp
                )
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
