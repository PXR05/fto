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
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.navigationBars
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.ExperimentalMaterial3Api
import androidx.compose.material3.Icon
import androidx.compose.material3.LocalTextStyle
import androidx.compose.material3.ModalBottomSheet
import androidx.compose.material3.Text
import androidx.compose.material3.rememberModalBottomSheetState
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.graphicsLayer
import android.content.Intent
import android.net.Uri
import android.provider.Settings
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.text.PlatformTextStyle
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.LineHeightStyle
import androidx.compose.ui.text.style.TextOverflow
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
import dev.pxr0.fto.ui.components.FtoTile
import dev.pxr0.fto.ui.components.FtoToggleRow
import dev.pxr0.fto.ui.theme.FontMono
import dev.pxr0.fto.ui.theme.FontSatoshi
import dev.pxr0.fto.ui.theme.FtoBrandMark
import dev.pxr0.fto.ui.theme.FtoColors
import dev.pxr0.fto.ui.theme.FtoIcons
import dev.pxr0.fto.ui.theme.MonoTracking
import dev.pxr0.fto.update.ReleaseInfo
import dev.pxr0.fto.update.UpdateState
import java.io.File

private const val DEFAULT_SIGNAL_URL = "https://signal.fto.pxr0.dev"
private val SsidChipShape = RoundedCornerShape(8.dp)
private val SheetOptionShape = RoundedCornerShape(12.dp)

private enum class SettingsSheet { NONE, DEVICE_NAME, POLICY, SIGNAL_URL, TRUSTED_WIFI }

private fun normalizePolicy(raw: String): String = if (raw == "trusted") "trusted" else "ask"

private fun displaySignalUrl(raw: String): String {
    val clean = raw.trim().removePrefix("https://").removePrefix("http://").trimEnd('/')
    return clean.ifEmpty { "Off" }
}

@OptIn(ExperimentalMaterial3Api::class)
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
    onConfigurePush: () -> Unit = {},
    onRetrySignal: () -> Unit,
    onCheckUpdate: () -> Unit,
    onDownloadUpdate: (ReleaseInfo) -> Unit,
    onInstallUpdate: (File) -> Unit,
    onOpenOnboarding: () -> Unit = {},
    onSave: (DaemonSettings) -> Unit
) {
    var activeSheet by remember { mutableStateOf(SettingsSheet.NONE) }
    val policy = normalizePolicy(settings.policy)

    val context = LocalContext.current
    val density = LocalDensity.current
    val imeBottom = with(density) { WindowInsets.ime.getBottom(this).toDp() }
    val navBottom = with(density) { WindowInsets.navigationBars.getBottom(this).toDp() }
    val bottomInset = maxOf(navBottom + 76.dp, imeBottom + 12.dp)

    LazyColumn(
        modifier = Modifier
            .fillMaxSize()
            .padding(bottom = bottomInset),
        contentPadding = PaddingValues(start = 20.dp, end = 20.dp, top = 16.dp, bottom = 24.dp),
        verticalArrangement = Arrangement.spacedBy(20.dp)
    ) {
        item(key = "header", contentType = "header") {
            Text(
                text = "Settings",
                fontFamily = FontSatoshi,
                fontWeight = FontWeight.Bold,
                fontSize = 24.sp,
                letterSpacing = (-0.5).sp,
                color = FtoColors.Ink
            )
        }

        item(key = "device", contentType = "section") {
            Column(modifier = Modifier.fillMaxWidth()) {
                SectionTitle("Device")
                Spacer(modifier = Modifier.height(6.dp))
                SettingsValueRow(
                    label = "Device name",
                    value = settings.deviceName.ifBlank { "Unnamed" },
                    onClick = { activeSheet = SettingsSheet.DEVICE_NAME }
                )
                SettingsValueRow(
                    label = "Incoming transfers",
                    value = if (policy == "trusted") "Trusted" else "Ask",
                    onClick = { activeSheet = SettingsSheet.POLICY }
                )
            }
        }

        item(key = "divider_network", contentType = "divider") {
            FtoDivider()
        }

        item(key = "network", contentType = "section") {
            val canRetrySignal = !signalConnected && settings.signalUrl.isNotBlank() && hasSavedPeers
            val signalStatusText = when {
                signalConnected -> "Connected"
                settings.signalUrl.isBlank() -> "Off"
                !hasSavedPeers -> "Idle"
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

            Column(modifier = Modifier.fillMaxWidth()) {
                Row(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    SectionTitle("Network")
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
                            color = if (canRetrySignal) FtoColors.Accent else FtoColors.Muted,
                            maxLines = 1
                        )
                    }
                }
                Spacer(modifier = Modifier.height(6.dp))
                SettingsValueRow(
                    label = "Signal server",
                    value = displaySignalUrl(settings.signalUrl),
                    monoValue = true,
                    onClick = { activeSheet = SettingsSheet.SIGNAL_URL }
                )
                FtoToggleRow("LAN discovery", settings.enableLan) {
                    onSave(settings.copy(enableLan = it))
                }
                FtoToggleRow("Discoverable", settings.discoverable) {
                    onSave(settings.copy(discoverable = it))
                }
                FtoToggleRow("Offline proximity (BLE & Wi-Fi Direct)", offlineProximityEnabled, onSetOfflineProximity)
                FtoToggleRow("Background listener", backgroundListenerEnabled, onSetBackgroundListener)
                if (backgroundListenerEnabled) {
                    SettingsValueRow(
                        label = "Trusted Wi-Fi",
                        value = if (trustedSsids.isEmpty()) "Any network" else "${trustedSsids.size} saved",
                        monoValue = true,
                        onClick = { activeSheet = SettingsSheet.TRUSTED_WIFI }
                    )
                }
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .defaultMinSize(minHeight = 44.dp)
                        .clip(RoundedCornerShape(10.dp))
                        .clickable { onConfigurePush() }
                        .padding(vertical = 4.dp),
                    horizontalArrangement = Arrangement.SpaceBetween,
                    verticalAlignment = Alignment.CenterVertically
                ) {
                    Text(
                        text = "Push wake-up",
                        fontFamily = FontSatoshi,
                        fontSize = 15.sp,
                        color = FtoColors.Muted
                    )
                    Text(
                        text = pushStatus,
                        fontFamily = FontMono,
                        fontSize = 11.sp,
                        color = FtoColors.Dim,
                        maxLines = 1
                    )
                }
                SettingsValueRow(
                    label = "Background access",
                    value = "App settings",
                    onClick = {
                        runCatching {
                            val intent = Intent(Settings.ACTION_APPLICATION_DETAILS_SETTINGS).apply {
                                data = Uri.fromParts("package", context.packageName, null)
                                addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
                            }
                            context.startActivity(intent)
                        }
                    }
                )
            }
        }

        item(key = "divider_about", contentType = "divider") {
            FtoDivider()
        }

        item(key = "about", contentType = "card") {
            FtoTile(padding = 14.dp) {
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
                            Text(
                                text = "FTO",
                                fontFamily = FontSatoshi,
                                fontWeight = FontWeight.Bold,
                                fontSize = 15.sp,
                                color = FtoColors.Ink,
                                style = LocalTextStyle.current.merge(
                                    TextStyle(
                                        lineHeight = 1.em,
                                        platformStyle = PlatformTextStyle(includeFontPadding = false),
                                        lineHeightStyle = LineHeightStyle(
                                            alignment = LineHeightStyle.Alignment.Center,
                                            trim = LineHeightStyle.Trim.Both
                                        )
                                    )
                                )
                            )
                            Text(
                                text = "v${BuildConfig.VERSION_NAME}",
                                fontFamily = FontMono,
                                fontSize = 11.sp,
                                letterSpacing = MonoTracking,
                                color = FtoColors.Dim,
                                style = LocalTextStyle.current.merge(
                                    TextStyle(
                                        lineHeight = 1.em,
                                        platformStyle = PlatformTextStyle(includeFontPadding = false),
                                        lineHeightStyle = LineHeightStyle(
                                            alignment = LineHeightStyle.Alignment.Center,
                                            trim = LineHeightStyle.Trim.Both
                                        )
                                    )
                                )
                            )
                        }
                    }

                    if (BuildConfig.ENABLE_SELF_UPDATE) {
                        AnimatedContent(
                            targetState = updateState,
                            transitionSpec = { fadeIn(tween(180)) togetherWith fadeOut(tween(120)) },
                            label = "updateState"
                        ) { state ->
                            when (state) {
                                is UpdateState.Idle,
                                is UpdateState.UpToDate -> FtoSecondaryButton(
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
                }

                if (BuildConfig.ENABLE_SELF_UPDATE) {
                    when (updateState) {
                        is UpdateState.Downloading -> {
                            Spacer(modifier = Modifier.height(12.dp))
                            FtoProgressBar(progress = updateState.progress)
                        }
                        is UpdateState.UpToDate -> {
                            Spacer(modifier = Modifier.height(8.dp))
                            Text(
                                text = "Up to date",
                                fontFamily = FontMono,
                                fontSize = 11.sp,
                                letterSpacing = MonoTracking,
                                color = FtoColors.Good
                            )
                        }
                        is UpdateState.Error -> {
                            Spacer(modifier = Modifier.height(8.dp))
                            Text(
                                text = updateState.message,
                                fontFamily = FontMono,
                                fontSize = 11.sp,
                                letterSpacing = MonoTracking,
                                color = FtoColors.Danger
                            )
                        }
                        else -> Unit
                    }
                }
                Spacer(modifier = Modifier.height(10.dp))
                FtoDivider()
                Spacer(modifier = Modifier.height(6.dp))
                SettingsValueRow(
                    label = "Setup guide",
                    value = "Open",
                    onClick = onOpenOnboarding
                )
            }
        }
    }

    when (activeSheet) {
        SettingsSheet.DEVICE_NAME -> {
            DeviceNameSheet(
                initialName = settings.deviceName,
                onSave = { name ->
                    val trimmed = name.trim()
                    if (trimmed.isNotEmpty() && trimmed != settings.deviceName) {
                        onSave(settings.copy(deviceName = trimmed))
                    }
                    activeSheet = SettingsSheet.NONE
                },
                onDismiss = { activeSheet = SettingsSheet.NONE }
            )
        }
        SettingsSheet.POLICY -> {
            PolicySheet(
                selectedPolicy = policy,
                onSelect = { next ->
                    if (next != policy) {
                        onSave(settings.copy(policy = next))
                    }
                    activeSheet = SettingsSheet.NONE
                },
                onDismiss = { activeSheet = SettingsSheet.NONE }
            )
        }
        SettingsSheet.SIGNAL_URL -> {
            SignalUrlSheet(
                initialUrl = settings.signalUrl,
                onSave = { url ->
                    val trimmed = url.trim()
                    if (trimmed != settings.signalUrl) {
                        onSave(settings.copy(signalUrl = trimmed))
                    }
                    activeSheet = SettingsSheet.NONE
                },
                onDismiss = { activeSheet = SettingsSheet.NONE }
            )
        }
        SettingsSheet.TRUSTED_WIFI -> {
            TrustedWifiSheet(
                trustedSsids = trustedSsids,
                onAdd = onAddTrustedSsid,
                onRemove = onRemoveTrustedSsid,
                onDismiss = { activeSheet = SettingsSheet.NONE }
            )
        }
        SettingsSheet.NONE -> Unit
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun DeviceNameSheet(
    initialName: String,
    onSave: (String) -> Unit,
    onDismiss: () -> Unit
) {
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    var value by remember(initialName) { mutableStateOf(initialName) }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = FtoColors.Surface,
        contentColor = FtoColors.Ink
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 20.dp)
                .navigationBarsPadding()
                .imePadding(),
            verticalArrangement = Arrangement.spacedBy(14.dp)
        ) {
            SectionTitle("Device name")
            FtoTextField(
                value = value,
                onValueChange = { value = it },
                placeholder = "Device name"
            )
            FtoPrimaryButton(
                text = "Save",
                onClick = { onSave(value) },
                enabled = value.trim().isNotEmpty(),
                modifier = Modifier.fillMaxWidth()
            )
            Spacer(modifier = Modifier.height(12.dp))
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun PolicySheet(
    selectedPolicy: String,
    onSelect: (String) -> Unit,
    onDismiss: () -> Unit
) {
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = FtoColors.Surface,
        contentColor = FtoColors.Ink
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 20.dp)
                .navigationBarsPadding(),
            verticalArrangement = Arrangement.spacedBy(10.dp)
        ) {
            SectionTitle("Incoming transfers")
            Spacer(modifier = Modifier.height(2.dp))
            listOf(
                Triple("ask", "Ask", "Ask before saving incoming transfers from peers"),
                Triple("trusted", "Trusted", "Auto-accept transfers from saved trusted peers")
            ).forEach { (id, title, subtitle) ->
                val selected = selectedPolicy == id
                Row(
                    modifier = Modifier
                        .fillMaxWidth()
                        .background(
                            if (selected) FtoColors.Surface2 else FtoColors.Bg,
                            SheetOptionShape
                        )
                        .border(
                            1.dp,
                            if (selected) FtoColors.Accent.copy(alpha = 0.6f) else FtoColors.Line,
                            SheetOptionShape
                        )
                        .clip(SheetOptionShape)
                        .clickable { onSelect(id) }
                        .padding(horizontal = 14.dp, vertical = 14.dp),
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(12.dp)
                ) {
                    Column(
                        modifier = Modifier.weight(1f),
                        verticalArrangement = Arrangement.spacedBy(2.dp)
                    ) {
                        Text(
                            text = title,
                            fontFamily = FontSatoshi,
                            fontWeight = FontWeight.Bold,
                            fontSize = 15.sp,
                            color = FtoColors.Ink
                        )
                        Text(
                            text = subtitle,
                            fontFamily = FontSatoshi,
                            fontSize = 13.sp,
                            color = FtoColors.Muted
                        )
                    }
                    Box(
                        modifier = Modifier
                            .size(10.dp)
                            .clip(CircleShape)
                            .background(if (selected) FtoColors.Accent else FtoColors.LineStrong)
                    )
                }
            }
            Spacer(modifier = Modifier.height(14.dp))
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun SignalUrlSheet(
    initialUrl: String,
    onSave: (String) -> Unit,
    onDismiss: () -> Unit
) {
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    var value by remember(initialUrl) { mutableStateOf(initialUrl) }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = FtoColors.Surface,
        contentColor = FtoColors.Ink
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 20.dp)
                .navigationBarsPadding()
                .imePadding(),
            verticalArrangement = Arrangement.spacedBy(14.dp)
        ) {
            SectionTitle("Signal server")
            FtoTextField(
                value = value,
                onValueChange = { value = it },
                placeholder = DEFAULT_SIGNAL_URL,
                mono = true
            )
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(10.dp)
            ) {
                FtoSecondaryButton(
                    text = "Default",
                    onClick = { value = DEFAULT_SIGNAL_URL },
                    modifier = Modifier.weight(1f)
                )
                FtoPrimaryButton(
                    text = "Save",
                    onClick = { onSave(value) },
                    modifier = Modifier.weight(1f)
                )
            }
            Spacer(modifier = Modifier.height(12.dp))
        }
    }
}

@OptIn(ExperimentalMaterial3Api::class)
@Composable
private fun TrustedWifiSheet(
    trustedSsids: List<String>,
    onAdd: (String) -> Unit,
    onRemove: (String) -> Unit,
    onDismiss: () -> Unit
) {
    val sheetState = rememberModalBottomSheetState(skipPartiallyExpanded = true)
    var newSsid by remember { mutableStateOf("") }

    ModalBottomSheet(
        onDismissRequest = onDismiss,
        sheetState = sheetState,
        containerColor = FtoColors.Surface,
        contentColor = FtoColors.Ink
    ) {
        Column(
            modifier = Modifier
                .fillMaxWidth()
                .padding(horizontal = 20.dp)
                .navigationBarsPadding()
                .imePadding(),
            verticalArrangement = Arrangement.spacedBy(12.dp)
        ) {
            Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                SectionTitle("Trusted Wi-Fi")
                Text(
                    text = "Only listen on these networks. Leave empty for any Wi-Fi.",
                    fontFamily = FontSatoshi,
                    fontSize = 13.sp,
                    color = FtoColors.Muted
                )
            }
            Row(
                modifier = Modifier.fillMaxWidth(),
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalAlignment = Alignment.CenterVertically
            ) {
                FtoTextField(
                    value = newSsid,
                    onValueChange = { newSsid = it },
                    placeholder = "Wi-Fi SSID",
                    modifier = Modifier.weight(1f)
                )
                FtoSecondaryButton(
                    text = "Add",
                    onClick = {
                        if (newSsid.isNotBlank()) {
                            onAdd(newSsid)
                            newSsid = ""
                        }
                    },
                    height = 56.dp
                )
            }
            if (trustedSsids.isNotEmpty()) {
                FlowRow(
                    modifier = Modifier.fillMaxWidth(),
                    horizontalArrangement = Arrangement.spacedBy(8.dp),
                    verticalArrangement = Arrangement.spacedBy(8.dp)
                ) {
                    trustedSsids.forEach { ssid ->
                        Row(
                            modifier = Modifier
                                .background(FtoColors.Surface2, SsidChipShape)
                                .border(1.dp, FtoColors.LineStrong, SsidChipShape)
                                .clip(SsidChipShape)
                                .clickable { onRemove(ssid) }
                                .padding(horizontal = 10.dp, vertical = 6.dp),
                            verticalAlignment = Alignment.CenterVertically,
                            horizontalArrangement = Arrangement.spacedBy(6.dp)
                        ) {
                            Text(
                                text = ssid,
                                fontFamily = FontMono,
                                fontSize = 12.sp,
                                color = FtoColors.Ink,
                                maxLines = 1,
                                overflow = TextOverflow.Ellipsis
                            )
                            Icon(
                                imageVector = FtoIcons.Close,
                                contentDescription = "Remove $ssid",
                                tint = FtoColors.Muted,
                                modifier = Modifier.size(12.dp)
                            )
                        }
                    }
                }
            }
            Spacer(modifier = Modifier.height(14.dp))
        }
    }
}

@Composable
private fun SettingsValueRow(
    label: String,
    value: String,
    monoValue: Boolean = false,
    onClick: () -> Unit
) {
    Row(
        modifier = Modifier
            .fillMaxWidth()
            .defaultMinSize(minHeight = 52.dp)
            .clip(RoundedCornerShape(10.dp))
            .clickable(onClick = onClick)
            .padding(vertical = 8.dp),
        horizontalArrangement = Arrangement.SpaceBetween,
        verticalAlignment = Alignment.CenterVertically
    ) {
        Text(
            text = label,
            fontFamily = FontSatoshi,
            fontSize = 15.sp,
            color = FtoColors.Ink
        )
        Spacer(modifier = Modifier.size(12.dp))
        Row(
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(6.dp),
            modifier = Modifier.weight(1f, fill = false)
        ) {
            Text(
                text = value,
                fontFamily = if (monoValue) FontMono else FontSatoshi,
                fontSize = if (monoValue) 12.sp else 14.sp,
                color = FtoColors.Muted,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis
            )
            Icon(
                imageVector = FtoIcons.ChevronDown,
                contentDescription = null,
                tint = FtoColors.Dim,
                modifier = Modifier
                    .size(16.dp)
                    .graphicsLayer { rotationZ = -90f }
            )
        }
    }
}

@Composable
private fun SectionTitle(text: String) {
    Text(
        text = text,
        fontFamily = FontSatoshi,
        fontWeight = FontWeight.Bold,
        fontSize = 17.sp,
        color = FtoColors.Ink
    )
}
