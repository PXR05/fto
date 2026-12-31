package dev.pxr0.fto.ui

import android.os.Build
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.slideInHorizontally
import androidx.compose.animation.slideOutHorizontally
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
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.pxr0.fto.data.DaemonSettings
import dev.pxr0.fto.ui.components.FtoDivider
import dev.pxr0.fto.ui.components.FtoPillBadge
import dev.pxr0.fto.ui.components.FtoPrimaryButton
import dev.pxr0.fto.ui.components.FtoSecondaryButton
import dev.pxr0.fto.ui.components.FtoTextField
import dev.pxr0.fto.ui.components.FtoTile
import dev.pxr0.fto.ui.components.FtoToggleRow
import dev.pxr0.fto.ui.theme.FontMono
import dev.pxr0.fto.ui.theme.FontSatoshi
import dev.pxr0.fto.ui.theme.FtoBrandMark
import dev.pxr0.fto.ui.theme.FtoColors
import dev.pxr0.fto.ui.theme.FtoIcons
import dev.pxr0.fto.ui.theme.MonoTracking

private const val ONBOARDING_DEFAULT_SIGNAL_URL = "https://signal.fto.pxr0.dev"
private const val TOTAL_ONBOARDING_STEPS = 4
private val WarnColor = Color(0xFFFBBF24)
private val WarnBg = Color(0xFF14190A)
private val OptionShape = RoundedCornerShape(12.dp)

@Composable
fun OnboardingScreen(
    settings: DaemonSettings,
    notificationsGranted: Boolean,
    backgroundListenerEnabled: Boolean,
    offlineProximityEnabled: Boolean,
    onRequestNotifications: () -> Unit,
    onSetBackgroundListener: (Boolean) -> Unit,
    onSetOfflineProximity: (Boolean) -> Unit,
    onFinish: (updatedSettings: DaemonSettings, openPair: Boolean) -> Unit,
    onSkip: () -> Unit
) {
    var step by remember { mutableIntStateOf(0) }
    var draftEdited by remember { mutableStateOf(false) }

    var deviceName by remember {
        mutableStateOf(settings.deviceName.ifBlank { Build.MODEL.ifBlank { "android" } })
    }
    var policy by remember {
        mutableStateOf(if (settings.policy == "trusted") "trusted" else "ask")
    }
    var signalEnabled by remember {
        mutableStateOf(settings.signalUrl.trim().isNotEmpty())
    }
    var signalUrl by remember {
        mutableStateOf(settings.signalUrl.trim().ifEmpty { ONBOARDING_DEFAULT_SIGNAL_URL })
    }
    var signalUrlError by remember { mutableStateOf(false) }

    LaunchedEffect(settings) {
        if (!draftEdited) {
            if (settings.deviceName.isNotBlank()) deviceName = settings.deviceName
            policy = if (settings.policy == "trusted") "trusted" else "ask"
            signalEnabled = settings.signalUrl.trim().isNotEmpty()
            signalUrl = settings.signalUrl.trim().ifEmpty { ONBOARDING_DEFAULT_SIGNAL_URL }
        }
    }

    fun buildUpdatedSettings(): DaemonSettings = settings.copy(
        deviceName = deviceName.trim().ifBlank { settings.deviceName.ifBlank { Build.MODEL.ifBlank { "android" } } },
        policy = policy,
        signalUrl = if (signalEnabled) signalUrl.trim() else ""
    )

    Column(
        modifier = Modifier
            .fillMaxSize()
            .background(FtoColors.Bg)
            .statusBarsPadding()
            .navigationBarsPadding()
            .imePadding()
    ) {
        // Header: 4-bar progress indicator + Skip
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 20.dp, vertical = 14.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp)
        ) {
            Row(
                modifier = Modifier.weight(1f),
                horizontalArrangement = Arrangement.spacedBy(6.dp)
            ) {
                for (i in 0 until TOTAL_ONBOARDING_STEPS) {
                    Box(
                        modifier = Modifier
                            .weight(1f)
                            .height(4.dp)
                            .clip(CircleShape)
                            .background(if (step >= i) FtoColors.Accent else FtoColors.LineStrong)
                    )
                }
            }
            Text(
                text = "Skip",
                fontFamily = FontSatoshi,
                fontWeight = FontWeight.Medium,
                fontSize = 13.sp,
                color = FtoColors.Muted,
                modifier = Modifier
                    .clip(RoundedCornerShape(8.dp))
                    .clickable { onSkip() }
                    .padding(horizontal = 8.dp, vertical = 4.dp)
            )
        }

        // Step content
        Box(
            modifier = Modifier
                .weight(1f)
                .fillMaxWidth()
        ) {
            AnimatedContent(
                targetState = step,
                transitionSpec = {
                    val forward = targetState >= initialState
                    (fadeIn(tween(220, easing = FastOutSlowInEasing)) +
                        slideInHorizontally(tween(220, easing = FastOutSlowInEasing)) { w ->
                            if (forward) w / 6 else -w / 6
                        }) togetherWith
                        (fadeOut(tween(150)) +
                            slideOutHorizontally(tween(150)) { w ->
                                if (forward) -w / 6 else w / 6
                            })
                },
                label = "onboardingStep"
            ) { currentStep ->
                if (currentStep == TOTAL_ONBOARDING_STEPS - 1) {
                    ReadyStep(
                        onPair = { onFinish(buildUpdatedSettings(), true) },
                        onStart = { onFinish(buildUpdatedSettings(), false) }
                    )
                } else {
                    Column(
                        modifier = Modifier
                            .fillMaxSize()
                            .verticalScroll(rememberScrollState())
                            .padding(horizontal = 20.dp, vertical = 12.dp),
                        verticalArrangement = Arrangement.spacedBy(16.dp)
                    ) {
                        when (currentStep) {
                            0 -> WelcomeStep()
                            1 -> SignalingStep(
                                signalEnabled = signalEnabled,
                                signalUrl = signalUrl,
                                showError = signalUrlError,
                                onToggleEnabled = {
                                    draftEdited = true
                                    signalEnabled = it
                                    signalUrlError = false
                                },
                                onUrlChange = {
                                    draftEdited = true
                                    signalUrl = it
                                    signalUrlError = false
                                }
                            )
                            2 -> DeviceAndPermissionsStep(
                                deviceName = deviceName,
                                policy = policy,
                                notificationsGranted = notificationsGranted,
                                backgroundListenerEnabled = backgroundListenerEnabled,
                                offlineProximityEnabled = offlineProximityEnabled,
                                onDeviceNameChange = {
                                    draftEdited = true
                                    deviceName = it
                                },
                                onPolicyChange = {
                                    draftEdited = true
                                    policy = it
                                },
                                onRequestNotifications = onRequestNotifications,
                                onSetBackgroundListener = onSetBackgroundListener,
                                onSetOfflineProximity = onSetOfflineProximity
                            )
                        }
                        Spacer(modifier = Modifier.height(12.dp))
                    }
                }
            }
        }

        // Bottom navigation bar (steps 0..2)
        if (step < TOTAL_ONBOARDING_STEPS - 1) {
            FtoDivider()
            Row(
                modifier = Modifier
                    .fillMaxWidth()
                    .padding(horizontal = 20.dp, vertical = 14.dp),
                horizontalArrangement = Arrangement.spacedBy(10.dp),
                verticalAlignment = Alignment.CenterVertically
            ) {
                if (step > 0) {
                    FtoSecondaryButton(
                        text = "Back",
                        onClick = { step -= 1 },
                        modifier = Modifier.weight(1f)
                    )
                }
                FtoPrimaryButton(
                    text = "Continue",
                    onClick = {
                        if (step == 1 && signalEnabled && signalUrl.trim().isEmpty()) {
                            signalUrlError = true
                            return@FtoPrimaryButton
                        }
                        step += 1
                    },
                    modifier = Modifier.weight(if (step > 0) 1.6f else 1f)
                )
            }
        }
    }
}

@Composable
private fun WelcomeStep() {
    Column(verticalArrangement = Arrangement.spacedBy(18.dp)) {
        Spacer(modifier = Modifier.height(8.dp))
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(14.dp)
        ) {
            FtoBrandMark(size = 44.dp)
            Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Text(
                    text = "FTO",
                    fontFamily = FontSatoshi,
                    fontWeight = FontWeight.Bold,
                    fontSize = 26.sp,
                    letterSpacing = (-0.5).sp,
                    color = FtoColors.Ink
                )
                Text(
                    text = "Direct file transfers between your devices.",
                    fontFamily = FontSatoshi,
                    fontSize = 14.sp,
                    color = FtoColors.Muted
                )
            }
        }

        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
            FeatureCard(
                icon = FtoIcons.Send,
                title = "Quick transfer",
                description = "Send with a short code or QR. Works without pairing."
            )
            FeatureCard(
                icon = FtoIcons.Peers,
                title = "Paired devices",
                description = "Save your phone or computer once to send in one tap."
            )
        }
    }
}

@Composable
private fun FeatureCard(
    icon: ImageVector,
    title: String,
    description: String
) {
    FtoTile(padding = 14.dp) {
        Row(
            horizontalArrangement = Arrangement.spacedBy(12.dp),
            verticalAlignment = Alignment.Top
        ) {
            Box(
                modifier = Modifier
                    .size(36.dp)
                    .clip(RoundedCornerShape(8.dp))
                    .background(FtoColors.Surface2)
                    .border(1.dp, FtoColors.LineStrong, RoundedCornerShape(8.dp)),
                contentAlignment = Alignment.Center
            ) {
                Icon(
                    imageVector = icon,
                    contentDescription = null,
                    tint = FtoColors.Accent,
                    modifier = Modifier.size(18.dp)
                )
            }
            Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                Text(
                    text = title,
                    fontFamily = FontSatoshi,
                    fontWeight = FontWeight.SemiBold,
                    fontSize = 15.sp,
                    color = FtoColors.Ink
                )
                Text(
                    text = description,
                    fontFamily = FontSatoshi,
                    fontSize = 13.sp,
                    lineHeight = 19.sp,
                    color = FtoColors.Muted
                )
            }
        }
    }
}

@Composable
private fun SignalingStep(
    signalEnabled: Boolean,
    signalUrl: String,
    showError: Boolean,
    onToggleEnabled: (Boolean) -> Unit,
    onUrlChange: (String) -> Unit
) {
    Column(verticalArrangement = Arrangement.spacedBy(16.dp)) {
        Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Text(
                text = "Signaling server",
                fontFamily = FontSatoshi,
                fontWeight = FontWeight.Bold,
                fontSize = 22.sp,
                letterSpacing = (-0.4).sp,
                color = FtoColors.Ink
            )
            Text(
                text = "Optional. Helps devices find each other across different networks.",
                fontFamily = FontSatoshi,
                fontSize = 14.sp,
                color = FtoColors.Muted
            )
        }

        FtoTile(padding = 14.dp) {
            FtoToggleRow(
                label = "Use signaling server",
                checked = signalEnabled,
                onCheckedChange = onToggleEnabled
            )
        }

        Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Text(
                text = "Server URL",
                fontFamily = FontSatoshi,
                fontWeight = FontWeight.Medium,
                fontSize = 12.sp,
                color = if (signalEnabled) FtoColors.Muted else FtoColors.Dim
            )
            FtoTextField(
                value = signalUrl,
                onValueChange = onUrlChange,
                placeholder = ONBOARDING_DEFAULT_SIGNAL_URL,
                mono = true,
                enabled = signalEnabled
            )
            if (showError) {
                Text(
                    text = "Enter a server URL or turn off signaling.",
                    fontFamily = FontMono,
                    fontSize = 11.sp,
                    color = FtoColors.Danger
                )
            }
        }

        Column(
            modifier = Modifier
                .fillMaxWidth()
                .clip(OptionShape)
                .background(WarnBg)
                .border(1.dp, WarnColor.copy(alpha = 0.7f), OptionShape)
                .padding(14.dp),
            verticalArrangement = Arrangement.spacedBy(4.dp)
        ) {
            Text(
                text = "Files never pass through this server",
                fontFamily = FontSatoshi,
                fontWeight = FontWeight.Bold,
                fontSize = 13.sp,
                color = WarnColor
            )
            Text(
                text = "On: internet transfers work, server sees your IP.",
                fontFamily = FontSatoshi,
                fontSize = 12.sp,
                color = FtoColors.Muted
            )
            Text(
                text = "Off: same Wi-Fi only.",
                fontFamily = FontSatoshi,
                fontSize = 12.sp,
                color = FtoColors.Muted
            )
        }

        Text(
            text = "Change anytime in Settings.",
            fontFamily = FontMono,
            fontSize = 11.sp,
            letterSpacing = MonoTracking,
            color = FtoColors.Dim
        )
    }
}

@Composable
private fun DeviceAndPermissionsStep(
    deviceName: String,
    policy: String,
    notificationsGranted: Boolean,
    backgroundListenerEnabled: Boolean,
    offlineProximityEnabled: Boolean,
    onDeviceNameChange: (String) -> Unit,
    onPolicyChange: (String) -> Unit,
    onRequestNotifications: () -> Unit,
    onSetBackgroundListener: (Boolean) -> Unit,
    onSetOfflineProximity: (Boolean) -> Unit
) {
    Column(verticalArrangement = Arrangement.spacedBy(16.dp)) {
        Text(
            text = "This device",
            fontFamily = FontSatoshi,
            fontWeight = FontWeight.Bold,
            fontSize = 22.sp,
            letterSpacing = (-0.4).sp,
            color = FtoColors.Ink
        )

        Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
            Text(
                text = "Device name",
                fontFamily = FontSatoshi,
                fontWeight = FontWeight.Medium,
                fontSize = 12.sp,
                color = FtoColors.Muted
            )
            FtoTextField(
                value = deviceName,
                onValueChange = onDeviceNameChange,
                placeholder = "My phone"
            )
        }

        Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
            Text(
                text = "Incoming transfers",
                fontFamily = FontSatoshi,
                fontWeight = FontWeight.Medium,
                fontSize = 12.sp,
                color = FtoColors.Muted
            )
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp)
            ) {
                PolicyChip(
                    label = "Ask",
                    selected = policy != "trusted",
                    onClick = { onPolicyChange("ask") },
                    modifier = Modifier.weight(1f)
                )
                PolicyChip(
                    label = "Trusted",
                    selected = policy == "trusted",
                    onClick = { onPolicyChange("trusted") },
                    modifier = Modifier.weight(1f)
                )
            }
        }

        FtoDivider()

        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            FtoTile(padding = 14.dp) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(12.dp)
                ) {
                    Column(
                        modifier = Modifier.weight(1f),
                        verticalArrangement = Arrangement.spacedBy(2.dp)
                    ) {
                        Text(
                            text = "Notifications",
                            fontFamily = FontSatoshi,
                            fontWeight = FontWeight.SemiBold,
                            fontSize = 14.sp,
                            color = FtoColors.Ink
                        )
                        Text(
                            text = "Alerts for incoming files and progress",
                            fontFamily = FontSatoshi,
                            fontSize = 12.sp,
                            color = FtoColors.Muted
                        )
                    }
                    if (notificationsGranted) {
                        FtoPillBadge(text = "Enabled", active = true)
                    } else {
                        FtoSecondaryButton(
                            text = "Allow",
                            onClick = onRequestNotifications,
                            height = 36.dp
                        )
                    }
                }
            }
        }

        Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
            ToggleCard(
                label = "Background listener",
                subtitle = "Stay reachable when the app is closed.",
                checked = backgroundListenerEnabled,
                onCheckedChange = onSetBackgroundListener
            )
            ToggleCard(
                label = "Offline nearby discovery",
                subtitle = "Find devices nearby without Wi-Fi.",
                checked = offlineProximityEnabled,
                onCheckedChange = onSetOfflineProximity
            )
        }
    }
}

@Composable
private fun ToggleCard(
    label: String,
    subtitle: String,
    checked: Boolean,
    onCheckedChange: (Boolean) -> Unit
) {
    FtoTile(padding = 14.dp) {
        FtoToggleRow(
            label = label,
            checked = checked,
            onCheckedChange = onCheckedChange
        )
        Text(
            text = subtitle,
            fontFamily = FontSatoshi,
            fontSize = 12.sp,
            color = FtoColors.Dim
        )
    }
}

@Composable
private fun PolicyChip(
    label: String,
    selected: Boolean,
    onClick: () -> Unit,
    modifier: Modifier = Modifier
) {
    Box(
        modifier = modifier
            .clip(RoundedCornerShape(10.dp))
            .background(if (selected) FtoColors.Accent.copy(alpha = 0.14f) else FtoColors.Surface)
            .border(
                if (selected) 1.5.dp else 1.dp,
                if (selected) FtoColors.Accent else FtoColors.LineStrong,
                RoundedCornerShape(10.dp)
            )
            .clickable(onClick = onClick)
            .padding(vertical = 12.dp, horizontal = 12.dp),
        contentAlignment = Alignment.Center
    ) {
        Text(
            text = label,
            fontFamily = FontSatoshi,
            fontWeight = FontWeight.SemiBold,
            fontSize = 13.sp,
            color = if (selected) FtoColors.Accent else FtoColors.Muted
        )
    }
}

@Composable
private fun ReadyStep(
    onPair: () -> Unit,
    onStart: () -> Unit
) {
    Column(
        modifier = Modifier
            .fillMaxSize()
            .padding(horizontal = 24.dp),
        horizontalAlignment = Alignment.CenterHorizontally,
        verticalArrangement = Arrangement.Center
    ) {
        FtoBrandMark(size = 48.dp)
        Spacer(modifier = Modifier.height(20.dp))
        Text(
            text = "Ready to transfer.",
            fontFamily = FontSatoshi,
            fontWeight = FontWeight.Bold,
            fontSize = 32.sp,
            letterSpacing = (-0.7).sp,
            color = FtoColors.Ink,
            textAlign = TextAlign.Center
        )
        Spacer(modifier = Modifier.height(8.dp))
        Text(
            text = "Pair another device now, or start using FTO.",
            fontFamily = FontSatoshi,
            fontSize = 15.sp,
            color = FtoColors.Muted,
            textAlign = TextAlign.Center
        )
        Spacer(modifier = Modifier.height(32.dp))
        FtoPrimaryButton(
            text = "Pair a device",
            onClick = onPair,
            modifier = Modifier.fillMaxWidth()
        )
        Spacer(modifier = Modifier.height(10.dp))
        FtoSecondaryButton(
            text = "Done",
            onClick = onStart,
            modifier = Modifier.fillMaxWidth()
        )
        Spacer(modifier = Modifier.height(20.dp))
        Text(
            text = "FTO also appears in Android's share menu from other apps.",
            fontFamily = FontSatoshi,
            fontSize = 12.sp,
            color = FtoColors.Dim,
            textAlign = TextAlign.Center
        )
    }
}
