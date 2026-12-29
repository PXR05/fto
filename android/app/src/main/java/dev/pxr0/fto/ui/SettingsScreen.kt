package dev.pxr0.fto.ui

import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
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
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.LocalTextStyle
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.PlatformTextStyle
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.LineHeightStyle
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.em
import androidx.compose.ui.unit.sp
import dev.pxr0.fto.BuildConfig
import dev.pxr0.fto.data.DaemonSettings
import dev.pxr0.fto.ui.components.FtoDivider
import dev.pxr0.fto.ui.components.FtoPrimaryButton
import dev.pxr0.fto.ui.components.FtoProgressBar
import dev.pxr0.fto.ui.components.FtoSecondaryButton
import dev.pxr0.fto.ui.components.FtoTextField
import dev.pxr0.fto.ui.components.FtoToggleRow
import dev.pxr0.fto.ui.theme.FontMono
import dev.pxr0.fto.ui.theme.MonoTracking
import dev.pxr0.fto.ui.theme.FontSatoshi
import dev.pxr0.fto.ui.theme.FtoBrandMark
import dev.pxr0.fto.ui.theme.FtoColors
import dev.pxr0.fto.update.ReleaseInfo
import dev.pxr0.fto.update.UpdateState
import java.io.File

@Composable
fun SettingsScreen(
    signalConnected: Boolean,
    hasSavedPeers: Boolean,
    settings: DaemonSettings,
    updateState: UpdateState,
    backgroundListenerEnabled: Boolean = false,
    trustedSsids: List<String> = emptyList(),
    pushStatus: String = "Not registered",
    offlineProximityEnabled: Boolean = false,
    onSetBackgroundListener: (Boolean) -> Unit = {},
    onAddTrustedSsid: (String) -> Unit = {},
    onRemoveTrustedSsid: (String) -> Unit = {},
    onSetOfflineProximity: (Boolean) -> Unit = {},
    onRetrySignal: () -> Unit,
    onCheckUpdate: () -> Unit,
    onDownloadUpdate: (ReleaseInfo) -> Unit,
    onInstallUpdate: (File) -> Unit,
    onSave: (DaemonSettings) -> Unit
) {
    var deviceName by remember { mutableStateOf(settings.deviceName) }
    var policy by remember { mutableStateOf(settings.policy) }
    var signalUrl by remember { mutableStateOf(settings.signalUrl) }
    var discoverable by remember { mutableStateOf(settings.discoverable) }
    var enableLan by remember { mutableStateOf(settings.enableLan) }
    var newSsid by remember { mutableStateOf("") }

    LaunchedEffect(settings) {
        deviceName = settings.deviceName
        policy = settings.policy
        signalUrl = settings.signalUrl
        discoverable = settings.discoverable
        enableLan = settings.enableLan
    }

    val density = LocalDensity.current
    val imeBottom = with(density) { WindowInsets.ime.getBottom(this).toDp() }
    val navBottom = with(density) { WindowInsets.navigationBars.getBottom(this).toDp() }
    val bottomInset = maxOf(navBottom + 92.dp, imeBottom + 12.dp)

    Column(
        modifier = Modifier
            .fillMaxSize()
            .padding(bottom = bottomInset)
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .weight(1f)
                .verticalScroll(rememberScrollState())
                .padding(horizontal = 20.dp, vertical = 16.dp)
        ) {
            Text(
                text = "Device",
                fontFamily = FontSatoshi,
                fontWeight = FontWeight.Bold,
                fontSize = 18.sp,
                color = FtoColors.Ink
            )
            Spacer(modifier = Modifier.height(12.dp))
            FtoTextField(
                value = deviceName,
                onValueChange = { deviceName = it },
                placeholder = "Device name"
            )
            Spacer(modifier = Modifier.height(16.dp))
            Text(
                text = "Accept policy",
                fontFamily = FontSatoshi,
                fontWeight = FontWeight.Medium,
                fontSize = 13.sp,
                color = FtoColors.Muted
            )
            Spacer(modifier = Modifier.height(8.dp))
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                listOf("ask" to "Ask", "trusted" to "Trusted", "manual" to "Manual").forEach { (key, label) ->
                    val active = policy == key
                    Box(
                        modifier = Modifier
                            .weight(1f)
                            .clip(RoundedCornerShape(12.dp))
                            .background(if (active) FtoColors.LineStrong else FtoColors.Surface)
                            .border(
                                1.dp,
                                if (active) FtoColors.Muted else FtoColors.Line,
                                RoundedCornerShape(12.dp)
                            )
                            .clickable { policy = key }
                            .padding(vertical = 12.dp),
                        contentAlignment = Alignment.Center
                    ) {
                        Text(
                            text = label,
                            fontFamily = FontSatoshi,
                            fontSize = 14.sp,
                            fontWeight = if (active) FontWeight.Bold else FontWeight.Medium,
                            color = if (active) FtoColors.Ink else FtoColors.Muted
                        )
                    }
                }
            }

            Spacer(modifier = Modifier.height(24.dp))
            FtoDivider()
            Spacer(modifier = Modifier.height(20.dp))

            val canRetrySignal = !signalConnected && signalUrl.isNotBlank() && hasSavedPeers
            val signalStatusText = when {
                signalConnected -> "Connected"
                signalUrl.isBlank() -> "Off"
                !hasSavedPeers -> "Idle · no saved peers"
                else -> "Offline · Retry"
            }
            val signalColor by animateColorAsState(
                targetValue = when {
                    signalConnected -> FtoColors.Good
                    canRetrySignal -> FtoColors.Accent
                    else -> FtoColors.Dim
                },
                animationSpec = tween(220),
                label = "signalColor"
            )
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically
            ) {
                Text(
                    text = "Network",
                    fontFamily = FontSatoshi,
                    fontWeight = FontWeight.Bold,
                    fontSize = 18.sp,
                    color = FtoColors.Ink
                )
                Row(
                    modifier = Modifier
                        .clip(RoundedCornerShape(8.dp))
                        .clickable(enabled = canRetrySignal) { onRetrySignal() }
                        .padding(horizontal = 6.dp, vertical = 4.dp),
                    horizontalArrangement = Arrangement.spacedBy(6.dp),
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    Box(
                        modifier = Modifier
                            .size(7.dp)
                            .clip(CircleShape)
                            .background(signalColor)
                    )
                    Text(
                        text = signalStatusText,
                        fontFamily = FontMono,
                        fontSize = 11.sp,
                        color = if (canRetrySignal) FtoColors.Accent else FtoColors.Muted
                    )
                }
            }
            Spacer(modifier = Modifier.height(12.dp))
            FtoTextField(
                value = signalUrl,
                onValueChange = { signalUrl = it },
                placeholder = "https://signal.fto.pxr0.dev",
                mono = true
            )
            Spacer(modifier = Modifier.height(12.dp))
            FtoToggleRow("LAN discovery", enableLan) { enableLan = it }
            FtoToggleRow("Discoverable", discoverable) { discoverable = it }

            Spacer(modifier = Modifier.height(24.dp))
            FtoDivider()
            Spacer(modifier = Modifier.height(20.dp))

            Text(
                text = "Background reachability",
                fontFamily = FontSatoshi,
                fontWeight = FontWeight.Bold,
                fontSize = 18.sp,
                color = FtoColors.Ink
            )
            Spacer(modifier = Modifier.height(8.dp))
            FtoToggleRow("Background listener", backgroundListenerEnabled, onSetBackgroundListener)
            Spacer(modifier = Modifier.height(6.dp))
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically
            ) {
                Text(
                    text = "Push wake-up",
                    fontFamily = FontSatoshi,
                    fontSize = 14.sp,
                    color = FtoColors.Muted
                )
                Text(
                    text = pushStatus,
                    fontFamily = FontMono,
                    fontSize = 11.sp,
                    color = FtoColors.Dim
                )
            }
            if (backgroundListenerEnabled) {
                Spacer(modifier = Modifier.height(10.dp))
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    Box(modifier = Modifier.weight(1f)) {
                        FtoTextField(
                            value = newSsid,
                            onValueChange = { newSsid = it },
                            placeholder = "Trusted Wi-Fi SSID"
                        )
                    }
                    FtoSecondaryButton(
                        text = "Add",
                        onClick = {
                            if (newSsid.isNotBlank()) {
                                onAddTrustedSsid(newSsid)
                                newSsid = ""
                            }
                        },
                        height = 44.dp
                    )
                }
                trustedSsids.forEach { ssid ->
                    Spacer(modifier = Modifier.height(6.dp))
                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.SpaceBetween,
                        verticalAlignment = Alignment.CenterVertically
                    ) {
                        Text(
                            text = ssid,
                            fontFamily = FontMono,
                            fontSize = 12.sp,
                            color = FtoColors.Ink
                        )
                        FtoSecondaryButton(
                            text = "Remove",
                            onClick = { onRemoveTrustedSsid(ssid) },
                            height = 32.dp
                        )
                    }
                }
            }

            Spacer(modifier = Modifier.height(24.dp))
            FtoDivider()
            Spacer(modifier = Modifier.height(20.dp))

            Text(
                text = "Offline proximity",
                fontFamily = FontSatoshi,
                fontWeight = FontWeight.Bold,
                fontSize = 18.sp,
                color = FtoColors.Ink
            )
            Spacer(modifier = Modifier.height(8.dp))
            FtoToggleRow("Offline proximity (BLE & Wi-Fi Direct)", offlineProximityEnabled, onSetOfflineProximity)

            Spacer(modifier = Modifier.height(24.dp))
            FtoDivider()
            Spacer(modifier = Modifier.height(20.dp))

            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.SpaceBetween,
                verticalAlignment = Alignment.CenterVertically
            ) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(10.dp)
                ) {
                    FtoBrandMark(size = 36.dp)
                    Column {
                        Row(
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(6.dp)
                        ) {
                            Text(
                                text = "FTO",
                                fontFamily = FontSatoshi,
                                fontWeight = FontWeight.Bold,
                                fontSize = 15.sp,
                                color = FtoColors.Ink,
                                style = LocalTextStyle.current.merge(
                                    TextStyle(
                                        lineHeight = 1.em,
                                        platformStyle = PlatformTextStyle(
                                            includeFontPadding = false
                                        ),
                                        lineHeightStyle = LineHeightStyle(
                                            alignment = LineHeightStyle.Alignment.Center,
                                            trim = LineHeightStyle.Trim.Both
                                        )
                                    )
                                )
                            )
                        }
                        Text(
                            text = "v${BuildConfig.VERSION_NAME}",
                            fontFamily = FontMono,
                            fontSize = 11.sp,
                            letterSpacing = MonoTracking,
                            color = FtoColors.Dim,
                            style = LocalTextStyle.current.merge(
                                TextStyle(
                                    lineHeight = 1.em,
                                    platformStyle = PlatformTextStyle(
                                        includeFontPadding = false
                                    ),
                                    lineHeightStyle = LineHeightStyle(
                                        alignment = LineHeightStyle.Alignment.Center,
                                        trim = LineHeightStyle.Trim.Both
                                    )
                                )
                            )
                        )
                    }
                }

                AnimatedContent(
                    targetState = updateState,
                    transitionSpec = { fadeIn(tween(180)) togetherWith fadeOut(tween(120)) },
                    label = "updateState"
                ) { state ->
                    when (state) {
                        is UpdateState.Idle -> FtoSecondaryButton(
                            text = "Check update",
                            onClick = onCheckUpdate,
                            height = 40.dp
                        )
                        is UpdateState.Checking -> FtoSecondaryButton(
                            text = "Checking...",
                            onClick = {},
                            enabled = false,
                            height = 40.dp
                        )
                        is UpdateState.UpToDate -> FtoSecondaryButton(
                            text = "Check update",
                            onClick = onCheckUpdate,
                            height = 40.dp
                        )
                        is UpdateState.Available -> FtoSecondaryButton(
                            text = "Update v${state.release.version}",
                            onClick = { onDownloadUpdate(state.release) },
                            height = 40.dp
                        )
                        is UpdateState.Downloading -> FtoSecondaryButton(
                            text = "${(state.progress * 100).toInt()}%",
                            onClick = {},
                            enabled = false,
                            height = 40.dp
                        )
                        is UpdateState.ReadyToInstall -> FtoSecondaryButton(
                            text = "Install",
                            onClick = { onInstallUpdate(state.apkFile) },
                            height = 40.dp
                        )
                        is UpdateState.Error -> FtoSecondaryButton(
                            text = "Retry",
                            onClick = onCheckUpdate,
                            height = 40.dp
                        )
                    }
                }
            }

            if (updateState is UpdateState.Downloading) {
                Spacer(modifier = Modifier.height(12.dp))
                FtoProgressBar(progress = updateState.progress)
            } else if (updateState is UpdateState.UpToDate) {
                Spacer(modifier = Modifier.height(8.dp))
                Text(
                    text = "Up to date",
                    fontFamily = FontMono,
                    fontSize = 11.sp,
                    letterSpacing = MonoTracking,
                    color = FtoColors.Good
                )
            } else if (updateState is UpdateState.Error) {
                Spacer(modifier = Modifier.height(8.dp))
                Text(
                    text = updateState.message,
                    fontFamily = FontMono,
                    fontSize = 11.sp,
                    letterSpacing = MonoTracking,
                    color = FtoColors.Danger
                )
            }
        }

        Box(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 20.dp)
        ) {
            FtoPrimaryButton(
                text = "Save",
                onClick = {
                    onSave(
                        settings.copy(
                            deviceName = deviceName.trim().ifBlank { settings.deviceName },
                            policy = policy,
                            signalUrl = signalUrl.trim(),
                            discoverable = discoverable,
                            enableLan = enableLan
                        )
                    )
                },
                modifier = Modifier.fillMaxWidth()
            )
        }
    }
}
