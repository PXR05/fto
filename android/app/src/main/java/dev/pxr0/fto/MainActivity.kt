package dev.pxr0.fto

import android.Manifest
import android.content.pm.PackageManager
import android.graphics.Color as AndroidColor
import android.os.Build
import android.os.Bundle
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.compose.setContent
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.animation.AnimatedVisibility
import androidx.compose.animation.animateColorAsState
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.Spring
import androidx.compose.animation.core.animateFloatAsState
import androidx.compose.animation.core.spring
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleIn
import androidx.compose.animation.scaleOut
import androidx.compose.animation.slideInVertically
import androidx.compose.animation.slideOutVertically
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.interaction.MutableInteractionSource
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.ime
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.statusBarsPadding
import androidx.compose.runtime.mutableIntStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.collectAsState
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import androidx.core.content.ContextCompat
import androidx.core.view.WindowInsetsControllerCompat
import androidx.core.view.WindowInsetsCompat
import androidx.core.view.WindowCompat
import dev.pxr0.fto.data.FtoRepository
import dev.pxr0.fto.qr.QrScannerOverlay
import dev.pxr0.fto.ui.OnboardingScreen
import dev.pxr0.fto.ui.PeersScreen
import dev.pxr0.fto.ui.ReceiveScreen
import dev.pxr0.fto.ui.SendScreen
import dev.pxr0.fto.ui.SettingsScreen
import dev.pxr0.fto.ui.components.FtoDivider
import dev.pxr0.fto.ui.theme.FontSatoshi
import dev.pxr0.fto.ui.theme.FtoColors
import dev.pxr0.fto.ui.theme.FtoIcons
import dev.pxr0.fto.ui.theme.FtoTheme
import dev.pxr0.fto.update.AppUpdater
import dev.pxr0.fto.update.UpdateState
import androidx.compose.animation.core.Animatable
import androidx.compose.foundation.gestures.Orientation
import androidx.compose.foundation.gestures.draggable
import androidx.compose.foundation.gestures.rememberDraggableState
import androidx.compose.runtime.mutableFloatStateOf
import androidx.compose.ui.draw.clipToBounds
import androidx.compose.ui.layout.onSizeChanged
import kotlin.math.ceil
import kotlin.math.floor
import kotlin.math.roundToInt
import kotlin.math.abs
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch

private enum class ScanMode { NONE, RECEIVE, PAIR }

class MainActivity : ComponentActivity() {
    override fun onResume() {
        super.onResume()
        FtoRepository.get(this).prewarm()
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        enableEdgeToEdge(
            statusBarStyle = SystemBarStyle.dark(AndroidColor.TRANSPARENT),
            navigationBarStyle = SystemBarStyle.dark(AndroidColor.TRANSPARENT)
        )
        runCatching {
            val supportedModes = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.R) {
                display?.supportedModes
            } else {
                @Suppress("DEPRECATION")
                windowManager.defaultDisplay.supportedModes
            }
            val bestMode = supportedModes?.maxByOrNull { it.refreshRate }
            if (bestMode != null && window.attributes.preferredDisplayModeId != bestMode.modeId) {
                window.attributes = window.attributes.apply {
                    preferredDisplayModeId = bestMode.modeId
                }
            }
        }
        val repo = FtoRepository.get(this)
        val isStress = BuildConfig.DEBUG && intent?.getBooleanExtra("stress_test", false) == true
        val isShowcase = BuildConfig.DEBUG && intent?.getBooleanExtra("showcase", false) == true
        if (isStress) {
            repo.startMockStressLoad(intent?.getIntExtra("stress_count", 24) ?: 24)
        } else if (isShowcase) {
            repo.seedShowcaseData()
            window.decorView.post {
                WindowCompat.getInsetsController(window, window.decorView).apply {
                    systemBarsBehavior = WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE
                    hide(WindowInsetsCompat.Type.systemBars())
                }
            }
        } else {
            repo.ensureStarted()
        }
        val initialTab = if (isShowcase) intent.getIntExtra("showcase_tab", 0).coerceIn(0, 3) else 0
        setContent {
            FtoTheme {
                FtoAppRoot(
                    repo = repo,
                    initialTab = initialTab,
                    skipOnboarding = isShowcase || isStress
                )
            }
        }
    }
}

@Composable
private fun FtoAppRoot(
    repo: FtoRepository,
    initialTab: Int = 0,
    skipOnboarding: Boolean = false
) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val requestedTab by repo.requestedTab.collectAsState()
    val onboardingCompleted by repo.onboardingCompleted.collectAsState()
    val onboardingSettings by repo.settings.collectAsState()
    val backgroundListenerEnabled by repo.backgroundListenerEnabled.collectAsState()
    val offlineProximityEnabled by repo.offlineProximityEnabled.collectAsState()
    var pendingOpenPairSheet by remember { mutableStateOf(false) }

    val selectedTabState = rememberSaveable { mutableIntStateOf(initialTab) }
    var composedTabs by remember { mutableStateOf(setOf(initialTab)) }
    val pageOffset = remember { Animatable(initialTab.toFloat()) }

    LaunchedEffect(selectedTabState.intValue) {
        delay(150L)
        val cur = selectedTabState.intValue
        val neighbors = setOf((cur - 1).coerceAtLeast(0), cur, (cur + 1).coerceAtMost(3))
        if (!composedTabs.containsAll(neighbors)) {
            composedTabs = composedTabs + neighbors
        }
        if (composedTabs.size < 4) {
            delay(300L)
            composedTabs = setOf(0, 1, 2, 3)
        }
    }
    var pagerWidthPx by remember { mutableFloatStateOf(1f) }
    var scanMode by remember { mutableStateOf(ScanMode.NONE) }

    var notificationsGranted by remember {
        mutableStateOf(
            Build.VERSION.SDK_INT < Build.VERSION_CODES.TIRAMISU ||
                ContextCompat.checkSelfPermission(
                    context,
                    Manifest.permission.POST_NOTIFICATIONS
                ) == PackageManager.PERMISSION_GRANTED
        )
    }
    val notifLauncher = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) { granted ->
        notificationsGranted = granted
    }
    val proximityPermLauncher = rememberLauncherForActivityResult(
        ActivityResultContracts.RequestMultiplePermissions()
    ) { results ->
        if (results.values.all { it }) {
            repo.setOfflineProximityEnabled(true)
        }
    }
    val toggleOfflineProximity: (Boolean) -> Unit = remember(context, repo, proximityPermLauncher) {
        { enabled ->
            if (!enabled) {
                repo.setOfflineProximityEnabled(false)
            } else {
                val needed = (
                    dev.pxr0.fto.ble.BleProximityManager.requiredPermissions() +
                        dev.pxr0.fto.p2p.WifiDirectManager.requiredPermissions()
                    ).distinct().filter {
                    ContextCompat.checkSelfPermission(context, it) != PackageManager.PERMISSION_GRANTED
                }
                if (needed.isEmpty()) {
                    repo.setOfflineProximityEnabled(true)
                } else {
                    proximityPermLauncher.launch(needed.toTypedArray())
                }
            }
        }
    }
    val filePicker = rememberLauncherForActivityResult(ActivityResultContracts.OpenMultipleDocuments()) { uris ->
        if (uris.isNotEmpty()) repo.addDocumentUris(uris)
    }
    val folderPicker = rememberLauncherForActivityResult(ActivityResultContracts.OpenDocumentTree()) { uri ->
        if (uri != null) repo.addTreeUri(uri)
    }

    LaunchedEffect(onboardingCompleted) {
        if (onboardingCompleted && Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            val granted = ContextCompat.checkSelfPermission(
                context,
                Manifest.permission.POST_NOTIFICATIONS
            ) == PackageManager.PERMISSION_GRANTED
            notificationsGranted = granted
            if (!granted) {
                notifLauncher.launch(Manifest.permission.POST_NOTIFICATIONS)
            }
        }
    }

    val navigateToTab = remember(scope) {
        { next: Int ->
            val target = next.coerceIn(0, 3)
            if (target !in composedTabs) composedTabs = composedTabs + target
            selectedTabState.intValue = target
            scope.launch {
                pageOffset.animateTo(
                    targetValue = target.toFloat(),
                    animationSpec = spring(
                        dampingRatio = Spring.DampingRatioNoBouncy,
                        stiffness = 420f
                    )
                )
            }
            Unit
        }
    }
    val dragState = rememberDraggableState { delta ->
        val w = pagerWidthPx.coerceAtLeast(1f)
        val next = (pageOffset.value - delta / w).coerceIn(0f, 3f)
        scope.launch { pageOffset.snapTo(next) }
    }

    LaunchedEffect(requestedTab) {
        requestedTab?.let { target ->
            navigateToTab(target)
            repo.consumeRequestedTab()
        }
    }

    val launchFiles = remember(filePicker) { { filePicker.launch(arrayOf("*/*")) } }
    val launchFolder = remember(folderPicker) { { folderPicker.launch(null) } }
    val openReceiveScanner = remember { { scanMode = ScanMode.RECEIVE } }
    val openPairScanner = remember { { scanMode = ScanMode.PAIR } }

    Box(
        modifier = Modifier
            .fillMaxSize()
            .background(FtoColors.Bg)
    ) {
        val isSendActive = remember { { selectedTabState.intValue == 0 } }
        val isReceiveActive = remember { { selectedTabState.intValue == 1 } }

        Box(
            modifier = Modifier
                .fillMaxSize()
                .statusBarsPadding()
                .clipToBounds()
                .onSizeChanged { sz -> if (sz.width > 0) pagerWidthPx = sz.width.toFloat() }
                .draggable(
                    orientation = Orientation.Horizontal,
                    state = dragState,
                    onDragStopped = { velocity ->
                        val cur = pageOffset.value
                        val target = when {
                            velocity < -450f -> ceil(cur).toInt().coerceIn(0, 3)
                            velocity > 450f -> floor(cur).toInt().coerceIn(0, 3)
                            else -> cur.roundToInt().coerceIn(0, 3)
                        }
                        if (target !in composedTabs) composedTabs = composedTabs + target
                        selectedTabState.intValue = target
                        scope.launch {
                            pageOffset.animateTo(
                                targetValue = target.toFloat(),
                                initialVelocity = (-velocity / pagerWidthPx.coerceAtLeast(1f)).coerceIn(-12f, 12f),
                                animationSpec = spring(
                                    dampingRatio = Spring.DampingRatioNoBouncy,
                                    stiffness = 420f
                                )
                            )
                        }
                    }
                )
        ) {
            for (page in 0..3) {
                if (page !in composedTabs) continue
                Box(
                    modifier = Modifier
                        .fillMaxSize()
                        .graphicsLayer {
                            val delta = page - pageOffset.value
                            translationX = delta * size.width
                            alpha = if (abs(delta) < 1f) 1f else 0f
                        }
                        .background(FtoColors.Bg)
                ) {
                    when (page) {
                        0 -> SendTab(
                            repo = repo,
                            isActiveTabProvider = isSendActive,
                            onLaunchFilePicker = launchFiles,
                            onLaunchFolderPicker = launchFolder
                        )
                        1 -> ReceiveTab(
                            repo = repo,
                            isActiveTabProvider = isReceiveActive,
                            onOpenScanner = openReceiveScanner
                        )
                        2 -> PeersTab(
                            repo = repo,
                            onScanPeerQr = openPairScanner,
                            openPairInitially = pendingOpenPairSheet,
                            onPairOpened = { pendingOpenPairSheet = false }
                        )
                        3 -> SettingsTab(repo = repo)
                    }
                }
            }
        }

        NavBarHost(
            repo = repo,
            activeTabProvider = { selectedTabState.intValue },
            onSelect = navigateToTab,
            modifier = Modifier.align(Alignment.BottomCenter)
        )

        NoticeHost(
            repo = repo,
            modifier = Modifier
                .align(Alignment.TopCenter)
                .statusBarsPadding()
                .padding(horizontal = 16.dp, vertical = 12.dp)
        )

        AnimatedVisibility(
            visible = scanMode != ScanMode.NONE,
            enter = fadeIn(tween(180, easing = FastOutSlowInEasing)) +
                scaleIn(tween(200, easing = FastOutSlowInEasing), initialScale = 0.97f),
            exit = fadeOut(tween(130, easing = FastOutSlowInEasing)) +
                scaleOut(tween(130, easing = FastOutSlowInEasing), targetScale = 0.98f)
        ) {
            val mode = scanMode
            QrScannerOverlay(
                title = if (mode == ScanMode.PAIR) "Scan peer QR" else "Scan QR",
                subtitle = if (mode == ScanMode.PAIR) "Pair a nearby or remote device" else "Point at a transfer code",
                onResult = { rawBytes ->
                    scanMode = ScanMode.NONE
                    scope.launch {
                        runCatching { repo.classifyQrBytes(rawBytes) }
                            .onSuccess { scanned ->
                                when (scanned.kind) {
                                    "pair" -> {
                                        repo.trustPeer(scanned.value, scanned.name)
                                        navigateToTab(2)
                                    }
                                    "offer", "code" -> {
                                        repo.joinOneOff(scanned.value)
                                        navigateToTab(1)
                                    }
                                    else -> {
                                        if (mode == ScanMode.PAIR) {
                                            repo.trustPeer(scanned.value)
                                            navigateToTab(2)
                                        } else {
                                            repo.joinOneOff(scanned.value)
                                            navigateToTab(1)
                                        }
                                    }
                                }
                            }
                            .onFailure {
                                repo.joinOneOff(String(rawBytes, Charsets.UTF_8))
                            }
                    }
                },
                onDismiss = { scanMode = ScanMode.NONE }
            )
        }

        AnimatedVisibility(
            visible = !onboardingCompleted && !skipOnboarding,
            enter = fadeIn(tween(180, easing = FastOutSlowInEasing)),
            exit = fadeOut(tween(180, easing = FastOutSlowInEasing))
        ) {
            OnboardingScreen(
                settings = onboardingSettings,
                notificationsGranted = notificationsGranted,
                backgroundListenerEnabled = backgroundListenerEnabled,
                offlineProximityEnabled = offlineProximityEnabled,
                onRequestNotifications = {
                    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                        notifLauncher.launch(Manifest.permission.POST_NOTIFICATIONS)
                    }
                },
                onSetBackgroundListener = { repo.setBackgroundListenerEnabled(it) },
                onSetOfflineProximity = toggleOfflineProximity,
                onFinish = { updated, openPair ->
                    repo.saveSettings(updated, silent = true)
                    repo.completeOnboarding()
                    if (openPair) {
                        pendingOpenPairSheet = true
                        navigateToTab(2)
                    } else {
                        navigateToTab(0)
                    }
                },
                onSkip = { repo.completeOnboarding() }
            )
        }
    }
}

@Composable
private fun SendTab(
    repo: FtoRepository,
    isActiveTabProvider: () -> Boolean,
    onLaunchFilePicker: () -> Unit,
    onLaunchFolderPicker: () -> Unit
) {
    val selectedFiles by repo.selectedFiles.collectAsState()
    val peers by repo.peers.collectAsState()
    val oneOffSession by repo.oneOffSession.collectAsState()
    val oneOffLoading by repo.oneOffLoading.collectAsState()
    val sendingToPeer by repo.sendingToPeer.collectAsState()
    val transfers by repo.transfers.collectAsState()
    val outbound = remember(transfers) {
        transfers.values.filter { it.direction == "send" }.sortedByDescending { it.id }
    }
    val flowProvider = remember(repo) { { id: String -> repo.transferFlow(id) } }
    val onRemoveFile = remember(repo) { { uri: android.net.Uri -> repo.removeSelectedFile(uri) } }
    val onRemoveFolder = remember(repo) { { name: String -> repo.removeSelectedFolder(name) } }
    val onClearFiles = remember(repo) { { repo.clearSelectedFiles() } }
    val onSendToPeer = remember(repo) { { peer: String, compress: Boolean -> repo.sendToPeer(peer, compress) } }
    val onHostOneOff = remember(repo) { { compress: Boolean -> repo.startOneOffHost(compress) } }
    val onCancelOneOff = remember(repo) { { repo.cancelOneOffHost() } }
    val onCancelTransfer = remember(repo) { { id: String -> repo.cancelTransfer(id) } }
    val onHostWebShare = remember(repo) { { repo.hostWebShare() } }

    SendScreen(
        selectedFiles = selectedFiles,
        peers = peers,
        oneOffSession = oneOffSession,
        oneOffLoading = oneOffLoading,
        sendingToPeer = sendingToPeer,
        outboundTransfers = outbound,
        transferFlowProvider = flowProvider,
        isActiveTabProvider = isActiveTabProvider,
        onLaunchFilePicker = onLaunchFilePicker,
        onLaunchFolderPicker = onLaunchFolderPicker,
        onRemoveFile = onRemoveFile,
        onRemoveFolder = onRemoveFolder,
        onClearFiles = onClearFiles,
        onSendToPeer = onSendToPeer,
        onHostOneOff = onHostOneOff,
        onCancelOneOff = onCancelOneOff,
        onCancelTransfer = onCancelTransfer,
        onHostWebShare = onHostWebShare
    )
}

@Composable
private fun ReceiveTab(
    repo: FtoRepository,
    isActiveTabProvider: () -> Boolean,
    onOpenScanner: () -> Unit
) {
    val inbox by repo.inbox.collectAsState()
    val transfers by repo.transfers.collectAsState()
    val joiningOneOff by repo.joiningOneOff.collectAsState()
    val inbound = remember(transfers) {
        transfers.values.filter { it.direction == "receive" }.sortedByDescending { it.id }
    }
    val flowProvider = remember(repo) { { id: String -> repo.transferFlow(id) } }
    val onRespondInbox = remember(repo) { { id: String, accept: Boolean -> repo.respondInbox(id, accept) } }
    val onJoinOneOff = remember(repo) { { code: String -> repo.joinOneOff(code) } }
    val onCancelTransfer = remember(repo) { { id: String -> repo.cancelTransfer(id) } }

    ReceiveScreen(
        inbox = inbox,
        inboundTransfers = inbound,
        transferFlowProvider = flowProvider,
        isActiveTabProvider = isActiveTabProvider,
        joiningOneOff = joiningOneOff,
        onRespondInbox = onRespondInbox,
        onJoinOneOff = onJoinOneOff,
        onOpenScanner = onOpenScanner,
        onCancelTransfer = onCancelTransfer
    )
}

@Composable
private fun PeersTab(
    repo: FtoRepository,
    onScanPeerQr: () -> Unit,
    openPairInitially: Boolean = false,
    onPairOpened: () -> Unit = {}
) {
    val status by repo.status.collectAsState()
    val settings by repo.settings.collectAsState()
    val peers by repo.peers.collectAsState()
    val isRefreshingPeers by repo.isRefreshingPeers.collectAsState()
    val pairTicket by repo.pairTicket.collectAsState()
    val pairQrPayload by repo.pairQrPayload.collectAsState()
    val onRefresh = remember(repo) { { repo.refreshPeers() } }
    val onTrustPeer = remember(repo) { { ticketOrId: String, name: String -> repo.trustPeer(ticketOrId, name) } }
    val onRemovePeer = remember(repo) { { id: String -> repo.removePeer(id) } }
    val onSetAutoAccept = remember(repo) { { id: String, enabled: Boolean -> repo.setAutoAccept(id, enabled) } }
    val onSetTrustTier = remember(repo) { { id: String, tier: String -> repo.setTrustTier(id, tier) } }
    val onRespondTrust = remember(repo) { { id: String, accept: Boolean -> repo.respondTrustRequest(id, accept) } }

    PeersScreen(
        deviceName = status.deviceName.ifBlank { settings.deviceName },
        acceptPolicy = settings.policy,
        peers = peers,
        isRefreshing = isRefreshingPeers,
        pairTicket = pairTicket,
        pairQrPayload = pairQrPayload,
        onRefresh = onRefresh,
        onTrustPeer = onTrustPeer,
        onRemovePeer = onRemovePeer,
        onSetAutoAccept = onSetAutoAccept,
        onSetTrustTier = onSetTrustTier,
        onRespondTrust = onRespondTrust,
        onScanPeerQr = onScanPeerQr,
        openPairInitially = openPairInitially,
        onPairOpened = onPairOpened
    )
}

@Composable
private fun SettingsTab(repo: FtoRepository) {
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    val status by repo.status.collectAsState()
    val settings by repo.settings.collectAsState()
    val peers by repo.peers.collectAsState()
    val backgroundListenerEnabled by repo.backgroundListenerEnabled.collectAsState()
    val trustedSsids by repo.trustedSsids.collectAsState()
    val pushStatus by repo.pushStatus.collectAsState()
    val offlineProximityEnabled by repo.offlineProximityEnabled.collectAsState()
    val hasSavedPeers = peers.any { it.trusted || it.trustState == "pending_outbound" || it.trustState == "pending_inbound" }
    var updateState by remember { mutableStateOf<UpdateState>(UpdateState.Idle) }

    val proximityPermLauncher = rememberLauncherForActivityResult(
        ActivityResultContracts.RequestMultiplePermissions()
    ) { results ->
        if (results.values.all { it }) {
            repo.setOfflineProximityEnabled(true)
        }
    }

    SettingsScreen(
        signalConnected = status.signalWsConnected,
        hasSavedPeers = hasSavedPeers,
        settings = settings,
        updateState = updateState,
        backgroundListenerEnabled = backgroundListenerEnabled,
        trustedSsids = trustedSsids,
        pushStatus = pushStatus,
        offlineProximityEnabled = offlineProximityEnabled,
        onSetBackgroundListener = { repo.setBackgroundListenerEnabled(it) },
        onAddTrustedSsid = { repo.addTrustedSsid(it) },
        onRemoveTrustedSsid = { repo.removeTrustedSsid(it) },
        onSetOfflineProximity = { enabled ->
            if (!enabled) {
                repo.setOfflineProximityEnabled(false)
            } else {
                val needed = (
                    dev.pxr0.fto.ble.BleProximityManager.requiredPermissions() +
                        dev.pxr0.fto.p2p.WifiDirectManager.requiredPermissions()
                    ).distinct().filter {
                    ContextCompat.checkSelfPermission(context, it) != PackageManager.PERMISSION_GRANTED
                }
                if (needed.isEmpty()) {
                    repo.setOfflineProximityEnabled(true)
                } else {
                    proximityPermLauncher.launch(needed.toTypedArray())
                }
            }
        },
        onConfigurePush = { repo.registerPushWakeup(context as? android.app.Activity) },
        onRetrySignal = { repo.reconnectSignal() },
        onCheckUpdate = {
            if (BuildConfig.ENABLE_SELF_UPDATE) {
                scope.launch {
                    updateState = UpdateState.Checking
                    updateState = AppUpdater.checkForUpdate(BuildConfig.VERSION_NAME)
                }
            }
        },
        onDownloadUpdate = { release ->
            if (BuildConfig.ENABLE_SELF_UPDATE) {
                scope.launch {
                    updateState = UpdateState.Downloading(release, 0f)
                    val result = AppUpdater.downloadApk(
                        context = context,
                        release = release,
                        currentVersion = BuildConfig.VERSION_NAME
                    ) { progress ->
                        updateState = UpdateState.Downloading(release, progress)
                    }
                    updateState = result.fold(
                        onSuccess = { apk ->
                            AppUpdater.installApk(context, apk)
                            UpdateState.ReadyToInstall(release, apk)
                        },
                        onFailure = { err ->
                            UpdateState.Error(err.message ?: "Download failed")
                        }
                    )
                }
            }
        },
        onInstallUpdate = { apk ->
            if (BuildConfig.ENABLE_SELF_UPDATE) {
                AppUpdater.installApk(context, apk)
            }
        },
        onOpenOnboarding = { repo.reopenOnboarding() },
        onSave = { repo.saveSettings(it, silent = true) }
    )
}

@Composable
private fun NavBarHost(
    repo: FtoRepository,
    activeTabProvider: () -> Int,
    onSelect: (Int) -> Unit,
    modifier: Modifier = Modifier
) {
    val inbox by repo.inbox.collectAsState()
    val activeTab = activeTabProvider()
    val imeVisible = WindowInsets.ime.getBottom(LocalDensity.current) > 0
    AnimatedVisibility(
        visible = !imeVisible,
        enter = fadeIn(tween(150, easing = FastOutSlowInEasing)),
        exit = fadeOut(tween(90, easing = FastOutSlowInEasing)),
        modifier = modifier
    ) {
        FtoOverlayNavBar(
            activeTab = activeTab,
            inboxCount = inbox.size,
            onSelect = onSelect
        )
    }
}

@Composable
private fun NoticeHost(
    repo: FtoRepository,
    modifier: Modifier = Modifier
) {
    val notice by repo.notice.collectAsState()
    LaunchedEffect(notice) {
        if (notice != null) {
            delay(4200)
            repo.clearNotice()
        }
    }
    AnimatedVisibility(
        visible = notice != null,
        enter = slideInVertically(
            spring(dampingRatio = Spring.DampingRatioNoBouncy, stiffness = Spring.StiffnessMediumLow)
        ) { -it } + fadeIn(tween(180)),
        exit = slideOutVertically(
            spring(dampingRatio = Spring.DampingRatioNoBouncy, stiffness = Spring.StiffnessMedium)
        ) { -it } + fadeOut(tween(140)),
        modifier = modifier
    ) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .clip(RoundedCornerShape(12.dp))
                .background(FtoColors.Surface2)
                .border(1.dp, FtoColors.LineStrong, RoundedCornerShape(12.dp))
                .padding(start = 14.dp, end = 6.dp, top = 8.dp, bottom = 8.dp),
            verticalAlignment = Alignment.CenterVertically
        ) {
            Text(
                text = notice.orEmpty(),
                fontFamily = FontSatoshi,
                fontSize = 13.sp,
                color = FtoColors.Ink,
                modifier = Modifier.weight(1f),
                maxLines = 2,
                overflow = TextOverflow.Ellipsis
            )
            IconButton(onClick = { repo.clearNotice() }, modifier = Modifier.size(28.dp)) {
                Icon(
                    imageVector = FtoIcons.Close,
                    contentDescription = "Dismiss",
                    tint = FtoColors.Muted,
                    modifier = Modifier.size(14.dp)
                )
            }
        }
    }
}

private data class NavTab(val label: String, val icon: ImageVector)

@Composable
private fun FtoOverlayNavBar(
    activeTab: Int,
    inboxCount: Int,
    onSelect: (Int) -> Unit,
    modifier: Modifier = Modifier
) {
    val haptic = LocalHapticFeedback.current
    val tabs = remember {
        listOf(
            NavTab("Send", FtoIcons.Send),
            NavTab("Receive", FtoIcons.Receive),
            NavTab("Peers", FtoIcons.Peers),
            NavTab("Settings", FtoIcons.Settings)
        )
    }

    Column(
        modifier = modifier
            .fillMaxWidth()
            .background(FtoColors.Bg)
            .navigationBarsPadding()
            .padding(bottom = 6.dp)
    ) {
        FtoDivider()
        Spacer(modifier = Modifier.height(4.dp))
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .height(60.dp)
                .padding(horizontal = 8.dp),
            horizontalArrangement = Arrangement.SpaceEvenly,
            verticalAlignment = Alignment.CenterVertically
        ) {
            tabs.forEachIndexed { index, tab ->
                val selected = activeTab == index
                val tint by animateColorAsState(
                    targetValue = if (selected) FtoColors.Ink else FtoColors.Dim,
                    animationSpec = tween(durationMillis = 150),
                    label = "navTint"
                )
                val iconScale by animateFloatAsState(
                    targetValue = if (selected) 1.08f else 1f,
                    animationSpec = spring(
                        dampingRatio = Spring.DampingRatioNoBouncy,
                        stiffness = Spring.StiffnessMedium
                    ),
                    label = "navScale"
                )
                val interaction = remember { MutableInteractionSource() }
                Column(
                    modifier = Modifier
                        .weight(1f)
                        .height(56.dp)
                        .clip(RoundedCornerShape(14.dp))
                        .clickable(
                            interactionSource = interaction,
                            indication = null
                        ) {
                            if (!selected) {
                                haptic.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                                onSelect(index)
                            }
                        },
                    horizontalAlignment = Alignment.CenterHorizontally,
                    verticalArrangement = Arrangement.Center
                ) {
                    Box(
                        modifier = Modifier.graphicsLayer {
                            scaleX = iconScale
                            scaleY = iconScale
                        }
                    ) {
                        Icon(
                            imageVector = tab.icon,
                            contentDescription = tab.label,
                            tint = tint,
                            modifier = Modifier.size(21.dp)
                        )
                        if (index == 1 && inboxCount > 0 && !selected) {
                            Box(
                                modifier = Modifier
                                    .size(7.dp)
                                    .align(Alignment.TopEnd)
                                    .clip(CircleShape)
                                    .background(FtoColors.Accent)
                            )
                        }
                    }
                    Spacer(modifier = Modifier.height(4.dp))
                    Text(
                        text = tab.label,
                        fontFamily = FontSatoshi,
                        fontSize = 11.sp,
                        fontWeight = if (selected) FontWeight.Bold else FontWeight.Medium,
                        color = tint,
                        maxLines = 1
                    )
                }
            }
        }
    }
}
