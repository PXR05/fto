package dev.pxr0.fto.ui

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.SizeTransform
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleIn
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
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
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.material3.pulltorefresh.PullToRefreshBox
import androidx.compose.material3.pulltorefresh.PullToRefreshDefaults
import androidx.compose.material3.pulltorefresh.rememberPullToRefreshState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.pxr0.fto.data.PeerItem
import dev.pxr0.fto.data.shortHash
import dev.pxr0.fto.ui.components.FtoDangerButton
import dev.pxr0.fto.ui.components.FtoDivider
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
    peers: List<PeerItem>,
    isRefreshing: Boolean,
    pairTicket: String,
    pairQrPayload: ByteArray,
    onRefresh: () -> Unit,
    onTrustPeer: (String, String) -> Unit,
    onRemovePeer: (String) -> Unit,
    onSetAutoAccept: (String, Boolean) -> Unit,
    onScanPeerQr: () -> Unit
) {
    var showPairSheet by remember { mutableStateOf(false) }
    val pullState = rememberPullToRefreshState()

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
                            Spacer(modifier = Modifier.height(12.dp))
                            FtoDivider()
                        }

                        items(peers, key = { it.id.ifBlank { it.fingerprint } }) { peer ->
                            Column(
                                modifier = Modifier
                                    .fillMaxWidth()
                                    .animateItem()
                                    .padding(vertical = 14.dp)
                            ) {
                                Row(
                                    verticalAlignment = Alignment.CenterVertically,
                                    horizontalArrangement = Arrangement.spacedBy(8.dp)
                                ) {
                                    Text(
                                        text = peer.name.ifBlank { shortHash(peer.fingerprint) },
                                        fontFamily = FontSatoshi,
                                        fontWeight = FontWeight.Bold,
                                        fontSize = 16.sp,
                                        color = FtoColors.Ink,
                                        maxLines = 1,
                                        overflow = TextOverflow.Ellipsis
                                    )
                                    Box(
                                        modifier = Modifier
                                            .size(6.dp)
                                            .clip(CircleShape)
                                            .background(if (peer.online) FtoColors.Good else FtoColors.Dim)
                                    )
                                }
                                Spacer(modifier = Modifier.height(2.dp))
                                Text(
                                    text = peer.addrs.firstOrNull() ?: shortHash(peer.fingerprint),
                                    fontFamily = FontMono,
                                    fontSize = 12.sp,
                                    letterSpacing = MonoTracking,
                                    color = FtoColors.Dim,
                                    maxLines = 1,
                                    overflow = TextOverflow.Ellipsis
                                )

                                Spacer(modifier = Modifier.height(12.dp))

                                if (peer.trusted) {
                                    Row(
                                        modifier = Modifier.fillMaxWidth(),
                                        horizontalArrangement = Arrangement.SpaceBetween,
                                        verticalAlignment = Alignment.CenterVertically
                                    ) {
                                        Row(verticalAlignment = Alignment.CenterVertically) {
                                            Text(
                                                text = "Auto-accept",
                                                fontFamily = FontSatoshi,
                                                fontSize = 14.sp,
                                                color = FtoColors.Muted
                                            )
                                            Spacer(modifier = Modifier.width(8.dp))
                                            FtoSwitch(
                                                checked = peer.autoAccept,
                                                onCheckedChange = { onSetAutoAccept(peer.id.ifBlank { peer.name }, it) },
                                                uncheckedTrack = FtoColors.Surface2
                                            )
                                        }
                                        FtoDangerButton(
                                            text = "Remove",
                                            onClick = { onRemovePeer(peer.id.ifBlank { peer.name }) },
                                            height = 38.dp
                                        )
                                    }
                                } else {
                                    FtoSecondaryButton(
                                        text = "Trust",
                                        onClick = { onTrustPeer(peer.id.ifBlank { peer.name }, peer.name) },
                                        modifier = Modifier.fillMaxWidth(),
                                        height = 44.dp
                                    )
                                }
                            }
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
