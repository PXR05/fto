package dev.pxr0.fto.data
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.net.Uri
import android.os.Build
import dev.pxr0.fto.ble.BleProximityManager
import dev.pxr0.fto.p2p.WifiDirectManager
import dev.pxr0.fto.push.PushManager
import dev.pxr0.fto.service.FtoTransferService
import dev.pxr0.fto.util.isSafeWebUrl
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.channels.Channel
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import mobile.Engine
import mobile.EventListener
import mobile.Mobile
import mobile.OneOffHostHandle
import org.json.JSONObject
import java.io.File
class FtoRepository private constructor(private val context: Context) {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    val safBridge = SafBridge(context)
    private var engine: Engine? = null
    private var networkProvider: NetworkInfoProvider? = null
    private var activeOneOffHandle: OneOffHostHandle? = null
    private val _status = MutableStateFlow(EngineStatus())
    val status: StateFlow<EngineStatus> = _status.asStateFlow()
    private val _peers = MutableStateFlow<List<PeerItem>>(emptyList())
    val peers: StateFlow<List<PeerItem>> = _peers.asStateFlow()
    private val _inbox = MutableStateFlow<List<InboxItem>>(emptyList())
    val inbox: StateFlow<List<InboxItem>> = _inbox.asStateFlow()
    private val _transfers = MutableStateFlow<Map<String, TransferProgress>>(emptyMap())
    val transfers: StateFlow<Map<String, TransferProgress>> = _transfers.asStateFlow()
    private val _selectedFiles = MutableStateFlow<List<SelectedFile>>(emptyList())
    val selectedFiles: StateFlow<List<SelectedFile>> = _selectedFiles.asStateFlow()
    private val _oneOffSession = MutableStateFlow<OneOffSessionState?>(null)
    val oneOffSession: StateFlow<OneOffSessionState?> = _oneOffSession.asStateFlow()
    private val _oneOffLoading = MutableStateFlow(false)
    val oneOffLoading: StateFlow<Boolean> = _oneOffLoading.asStateFlow()
    private val _isRefreshingPeers = MutableStateFlow(false)
    val isRefreshingPeers: StateFlow<Boolean> = _isRefreshingPeers.asStateFlow()
    private val _sendingToPeer = MutableStateFlow(false)
    val sendingToPeer: StateFlow<Boolean> = _sendingToPeer.asStateFlow()
    private val _joiningOneOff = MutableStateFlow(false)
    val joiningOneOff: StateFlow<Boolean> = _joiningOneOff.asStateFlow()
    @Volatile
    private var oneOffGen: Long = 0L
    private val _settings = MutableStateFlow(DaemonSettings())
    val settings: StateFlow<DaemonSettings> = _settings.asStateFlow()
    private val _pairTicket = MutableStateFlow("")
    val pairTicket: StateFlow<String> = _pairTicket.asStateFlow()
    private val _pairQrPayload = MutableStateFlow(ByteArray(0))
    val pairQrPayload: StateFlow<ByteArray> = _pairQrPayload.asStateFlow()
    private val _notice = MutableStateFlow<String?>(null)
    val notice: StateFlow<String?> = _notice.asStateFlow()
    private val _pendingSharedText = MutableStateFlow<String?>(null)
    val pendingSharedText: StateFlow<String?> = _pendingSharedText.asStateFlow()
    private val prefs by lazy { context.getSharedPreferences("fto_prefs", Context.MODE_PRIVATE) }
    private val _onboardingCompleted = MutableStateFlow(prefs.getBoolean("onboarding_completed", false))
    val onboardingCompleted: StateFlow<Boolean> = _onboardingCompleted.asStateFlow()
    @Volatile
    private var pendingSettings: DaemonSettings? = null
    private var bleManager: BleProximityManager? = null
    private var wifiDirectManager: WifiDirectManager? = null
    private val _backgroundListenerEnabled = MutableStateFlow(false)
    val backgroundListenerEnabled: StateFlow<Boolean> = _backgroundListenerEnabled.asStateFlow()
    private val _trustedSsids = MutableStateFlow<List<String>>(emptyList())
    val trustedSsids: StateFlow<List<String>> = _trustedSsids.asStateFlow()
    private val _pushStatus = MutableStateFlow("Not registered")
    val pushStatus: StateFlow<String> = _pushStatus.asStateFlow()
    private val _offlineProximityEnabled = MutableStateFlow(false)
    val offlineProximityEnabled: StateFlow<Boolean> = _offlineProximityEnabled.asStateFlow()
    private val _requestedTab = MutableStateFlow<Int?>(null)
    val requestedTab: StateFlow<Int?> = _requestedTab.asStateFlow()
    @Volatile
    private var showcaseMode = false
    @Volatile
    private var activeWebTransferId: String? = null

    private fun clearActiveShareSession(): Pair<mobile.OneOffHostHandle?, String?> {
        oneOffGen++
        val handle = activeOneOffHandle
        val webId = activeWebTransferId
        activeOneOffHandle = null
        activeWebTransferId = null
        return handle to webId
    }

    private suspend fun closeShareResources(handle: mobile.OneOffHostHandle?, webId: String?) {
        runCatching { handle?.close() }
        if (!webId.isNullOrBlank()) {
            runCatching { engine?.cancelTransfer(webId) }
        }
    }

    fun hostWebShare() {
        val files = _selectedFiles.value
        if (files.isEmpty()) {
            _notice.value = "Select files first"
            return
        }
        val (prevHandle, prevWebId) = clearActiveShareSession()
        val gen = oneOffGen
        scope.launch(Dispatchers.IO) {
            closeShareResources(prevHandle, prevWebId)
            _oneOffLoading.value = true
            _oneOffSession.value = null
            runCatching {
                val eng = engine ?: error("Engine unavailable")
                val batch = safBridge.buildTransferBatch(files)
                val raw = eng.hostWebShare(batch)
                val o = JSONObject(raw)
                val url = o.optString("url")
                val code = o.optString("code")
                val tid = o.optString("transfer_id")
                val qr = url.toByteArray(Charsets.UTF_8)
                if (oneOffGen == gen) {
                    activeWebTransferId = tid
                    _oneOffSession.value = OneOffSessionState(
                        transferId = tid,
                        code = code,
                        ticket = url,
                        qrPayload = qr
                    )
                } else if (tid.isNotBlank()) {
                    runCatching { eng.cancelTransfer(tid) }
                }
            }.onFailure {
                _notice.value = it.cause?.message ?: it.message ?: "Web link sharing unavailable"
            }
            if (oneOffGen == gen) {
                _oneOffLoading.value = false
            }
        }
    }
    @Volatile
    private var started = false
    private val pendingTransfers = java.util.concurrent.ConcurrentHashMap<String, TransferProgress>()
    private val transferFlows = java.util.concurrent.ConcurrentHashMap<String, MutableStateFlow<TransferProgress>>()
    private val lastProgressState = java.util.concurrent.ConcurrentHashMap<String, String>()
    private val dirtyTransferIds = java.util.concurrent.ConcurrentHashMap.newKeySet<String>()
    private val flushSignal = Channel<Unit>(Channel.CONFLATED)
    @Volatile
    private var flushLoopStarted = false
    @Volatile
    private var lastOnlinePeerCount = -1

    fun transferFlow(id: String): StateFlow<TransferProgress>? = transferFlows[id]

    private fun updatePairTicket(ticket: String) {
        if (ticket == _pairTicket.value) return
        _pairTicket.value = ticket
        if (ticket.isEmpty()) {
            _pairQrPayload.value = ByteArray(0)
            return
        }
        scope.launch(Dispatchers.Default) {
            val encoded = runCatching { Mobile.encodeCompactQRPayload(ticket) }.getOrDefault(ByteArray(0))
            if (_pairTicket.value == ticket) {
                _pairQrPayload.value = encoded
            }
        }
    }

    private fun pruneTerminalTransfers() {
        if (pendingTransfers.size <= MAX_RETAINED_TRANSFERS) return
        val terminalKeys = pendingTransfers.entries
            .filter { it.value.isTerminal }
            .map { it.key }
            .sorted()
        val toDrop = pendingTransfers.size - MAX_RETAINED_TRANSFERS
        for (i in 0 until minOf(toDrop, terminalKeys.size)) {
            val k = terminalKeys[i]
            pendingTransfers.remove(k)
            transferFlows.remove(k)
            lastProgressState.remove(k)
        }
    }
    fun ensureStarted() {
        if (started) return
        synchronized(this) {
            if (started) return
            started = true
        }
        startTransferFlushLoop()
        scope.launch {
            startEngineInternal()
        }
    }
    private fun startTransferFlushLoop() {
        if (flushLoopStarted) return
        flushLoopStarted = true
        scope.launch {
            for (ignored in flushSignal) {
                delay(200L)
                if (dirtyTransferIds.isNotEmpty()) {
                    val ids = dirtyTransferIds.toList()
                    dirtyTransferIds.clear()
                    for (id in ids) {
                        val tp = pendingTransfers[id] ?: continue
                        transferFlows[id]?.value = tp
                    }
                }
            }
        }
    }
    private fun startEngineInternal() {
        if (showcaseMode) return
        try {
            loadReachabilityPrefs()
            val configDir = File(context.filesDir, "fto").apply { mkdirs() }
            val stagingDir = File(context.cacheDir, "fto-staging").apply { mkdirs() }
            val defaultConfig = JSONObject().apply {
                put("device_name", Build.MODEL.ifBlank { "android" })
                put("birthday_sockets", 64)
            }.toString()
            val listener = EventListener { payloadJSON -> handleEvent(payloadJSON) }
            val eng = Mobile.newEngine(
                configDir.absolutePath,
                stagingDir.absolutePath,
                if (File(configDir, "config.json").exists()) "" else defaultConfig,
                listener
            )
            eng.setFileSinkProvider(safBridge.createFileSinkProvider())
            engine = eng
            val net = NetworkInfoProvider(
                context = context,
                onInterfacesChanged = { json ->
                    runCatching { eng.setLocalInterfaces(json) }
                },
                onNetworkChanged = {
                    notifyNetworkChange()
                }
            )
            networkProvider = net
            net.start()
            eng.start()
            if (showcaseMode) return
            refreshSnapshot(eng)
            pendingSettings?.let { pending ->
                pendingSettings = null
                runCatching {
                    eng.saveConfigJSON(FtoJson.encodeSettings(pending))
                    _settings.value = pending
                    runCatching { _status.value = FtoJson.parseStatus(eng.statusJSON()) }
                    runCatching { eng.pairTicket() }.onSuccess { updatePairTicket(it) }
                }
            }
            initProximityManagers(eng)
            if (_backgroundListenerEnabled.value) {
                FtoTransferService.setListenerMode(context, true)
            }
            if (_offlineProximityEnabled.value) {
                bleManager?.start()
            }
            val savedPush = prefs.getString("push_endpoint", "").orEmpty()
            val savedProvider = prefs.getString("push_provider", "unifiedpush").orEmpty()
            if (savedPush.isNotBlank()) {
                _pushStatus.value = formatPushStatus(savedProvider, synced = true)
                runCatching { eng.registerPushEndpoint(savedProvider, savedPush) }
                    .onFailure { _pushStatus.value = formatPushStatus(savedProvider, synced = false) }
            }
            registerPushWakeup()
        } catch (t: Throwable) {
            _notice.value = "Engine start failed: ${t.message}"
        }
    }

    private fun loadReachabilityPrefs() {
        _backgroundListenerEnabled.value = prefs.getBoolean("bg_listener", false)
        _offlineProximityEnabled.value = prefs.getBoolean("offline_proximity", false)
        val rawSsids = prefs.getString("trusted_ssids", "").orEmpty()
        _trustedSsids.value = rawSsids.split("\n").map { it.trim() }.filter { it.isNotEmpty() }
    }

    private fun initProximityManagers(eng: Engine) {
        if (wifiDirectManager == null) {
            wifiDirectManager = WifiDirectManager(
                context = context,
                onEndpointReady = { ip, port ->
                    networkProvider?.pushSnapshot()
                    val fp = _peers.value.firstOrNull { it.trusted }?.fingerprint.orEmpty()
                    if (fp.isNotBlank()) {
                        runCatching { eng.injectDiscoveredEndpoint(fp, ip, port.toLong(), "p2p") }
                    }
                },
                onNetworkChanged = { networkProvider?.pushSnapshot() }
            )
        }
        if (bleManager == null) {
            bleManager = BleProximityManager(
                context = context,
                beaconHexProvider = { runCatching { eng.currentBLEBeaconHex() }.getOrDefault("") },
                beaconMatcher = { hex -> runCatching { eng.matchBLEBeacon(hex) }.getOrDefault("") },
                onPeerMatched = {}
            )
        }
    }

    fun setBackgroundListenerEnabled(enabled: Boolean) {
        _backgroundListenerEnabled.value = enabled
        prefs.edit().putBoolean("bg_listener", enabled).apply()
        FtoTransferService.setListenerMode(context, enabled)
    }

    fun addTrustedSsid(ssid: String) {
        val clean = ssid.trim()
        if (clean.isEmpty()) return
        val next = (_trustedSsids.value + clean).distinctBy { it.lowercase() }
        _trustedSsids.value = next
        prefs.edit().putString("trusted_ssids", next.joinToString("\n")).apply()
    }

    fun removeTrustedSsid(ssid: String) {
        val next = _trustedSsids.value.filterNot { it.equals(ssid, ignoreCase = true) }
        _trustedSsids.value = next
        prefs.edit().putString("trusted_ssids", next.joinToString("\n")).apply()
    }

    fun setOfflineProximityEnabled(enabled: Boolean) {
        _offlineProximityEnabled.value = enabled
        prefs.edit().putBoolean("offline_proximity", enabled).apply()
        if (enabled) {
            bleManager?.start()
        } else {
            bleManager?.stop()
            wifiDirectManager?.teardownGroup()
        }
    }

    private fun formatPushStatus(provider: String, synced: Boolean): String {
        return if (provider.equals("fcm", ignoreCase = true)) {
            if (synced) "FCM active" else "FCM sync pending"
        } else {
            if (synced) "UnifiedPush active" else "UnifiedPush sync pending"
        }
    }

    fun registerPushWakeup(activity: android.app.Activity? = null) {
        PushManager.register(
            context = context,
            activity = activity,
            onFcmToken = { token -> onPushEndpointUpdated("fcm", token) },
            onUnavailable = {
                if (prefs.getString("push_endpoint", "").isNullOrBlank()) {
                    _pushStatus.value = "Unavailable"
                }
            }
        )
    }

    fun onPushEndpointUpdated(provider: String, endpoint: String) {
        prefs.edit()
            .putString("push_provider", provider)
            .putString("push_endpoint", endpoint)
            .apply()
        _pushStatus.value = formatPushStatus(provider, synced = false)
        scope.launch {
            val eng = engine ?: return@launch
            runCatching { eng.registerPushEndpoint(provider, endpoint) }
                .onSuccess { _pushStatus.value = formatPushStatus(provider, synced = true) }
                .onFailure { _pushStatus.value = formatPushStatus(provider, synced = false) }
        }
    }

    fun onPushRegistrationFailed() {
        val currentProvider = prefs.getString("push_provider", "").orEmpty()
        val hasEndpoint = !prefs.getString("push_endpoint", "").isNullOrBlank()
        if (!(currentProvider.equals("fcm", ignoreCase = true) && hasEndpoint)) {
            _pushStatus.value = "Unavailable"
        }
    }

    fun onPushUnregistered() {
        prefs.edit().remove("push_endpoint").apply()
        _pushStatus.value = "Not registered"
        scope.launch {
            val eng = engine ?: return@launch
            runCatching { eng.unregisterPushEndpoint() }
        }
    }

    suspend fun wakeAndWait(idleTimeoutSec: Int) {
        val eng = engine ?: run {
            startEngineInternal()
            engine
        } ?: return
        runCatching { eng.wakeAndWait(idleTimeoutSec.toLong()) }
    }
    private fun refreshSnapshot(eng: Engine) {
        if (showcaseMode) return
        _status.value = FtoJson.parseStatus(eng.statusJSON())
        val parsedPeers = FtoJson.parsePeers(eng.peersJSON())
        _peers.value = parsedPeers
        DirectShareManager.syncShortcuts(context, parsedPeers)
        _inbox.value = FtoJson.parseInbox(eng.inboxJSON())
        runCatching { eng.loadConfigJSON() }.onSuccess {
            _settings.value = FtoJson.parseSettings(it)
        }
        runCatching { eng.pairTicket() }.onSuccess {
            updatePairTicket(it)
        }
    }
    private fun handleEvent(payloadJSON: String) {
        if (showcaseMode) return
        runCatching {
            val env = JSONObject(payloadJSON)
            val type = env.optString("type")
            val data = env.optJSONObject("data") ?: return
            when (type) {
                "transfer_progress" -> {
                    var tp = FtoJson.parseTransferProgress(data)
                    val prevState = lastProgressState.put(tp.id, tp.state)
                    val stateChanged = prevState != tp.state
                    if (tp.state == "completed" && tp.direction == "receive" && tp.savedPath.isNotEmpty()) {
                        val f = File(tp.savedPath)
                        if (f.isDirectory && f.absolutePath.startsWith(context.cacheDir.absolutePath)) {
                            val published = safBridge.publishStagedArchive(f)
                            tp = tp.copy(savedPath = published)
                        }
                    }
                    pendingTransfers[tp.id] = tp
                    val flow = transferFlows.computeIfAbsent(tp.id) { MutableStateFlow(tp) }
                    if (stateChanged || tp.state != "transferring") {
                        if (tp.isTerminal) pruneTerminalTransfers()
                        flow.value = tp
                        _transfers.value = HashMap(pendingTransfers)
                    } else {
                        dirtyTransferIds.add(tp.id)
                        flushSignal.trySend(Unit)
                    }
                    if (tp.state == "transferring" || tp.state == "verifying" || tp.state == "completed") {
                        if (tp.direction == "send" && _sendingToPeer.value) {
                            _sendingToPeer.value = false
                        }
                        if (tp.direction == "receive" && _joiningOneOff.value) {
                            _joiningOneOff.value = false
                        }
                    }
                    if (stateChanged && tp.isActive) {
                        FtoTransferService.ensureRunning(context)
                    }
                    if (stateChanged && tp.state == "completed" && tp.direction == "receive") {
                        if (tp.payloadType == "text" && tp.peerTrustTier == "self" && tp.textContent.isNotBlank()) {
                            runCatching {
                                val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
                                cm.setPrimaryClip(ClipData.newPlainText("FTO", tp.textContent))
                            }
                            _notice.value = "Copied text from ${tp.peerName}"
                        }
                        FtoTransferService.showCompletedNotification(context, tp)
                    }
                }
                "inbox_updated" -> {
                    val items = FtoJson.parseInbox(data.optJSONArray("items")?.toString().orEmpty())
                    _inbox.value = items
                    if (items.isNotEmpty()) {
                        FtoTransferService.ensureRunning(context)
                    }
                }
                "peers_updated" -> {
                    val list = FtoJson.parsePeers(data.optJSONArray("peers")?.toString().orEmpty())
                    _peers.value = list
                    DirectShareManager.syncShortcuts(context, list)
                    val onlineCount = list.count { it.online }
                    if (onlineCount != lastOnlinePeerCount) {
                        lastOnlinePeerCount = onlineCount
                        engine?.let { _status.value = FtoJson.parseStatus(it.statusJSON()) }
                    }
                }
                "trust_request" -> {
                    val peerId = data.optString("peer_id")
                    val name = data.optString("name").ifBlank { shortHash(peerId) }
                    if (peerId.isNotBlank()) {
                        _notice.value = "Trust request from $name"
                        FtoTransferService.showTrustRequestNotification(context, peerId, name)
                    }
                }
                "daemon_status" -> {
                    _status.value = FtoJson.parseStatus(data.toString())
                }
                "error" -> {
                    val msg = data.optString("message")
                    if (msg.isNotEmpty()) _notice.value = msg
                }
            }
        }.onFailure {
            android.util.Log.e("FtoRepository", "handleEvent failed", it)
        }
    }
    fun addDocumentUris(uris: List<Uri>, switchToSend: Boolean = false) {
        scope.launch {
            val resolved = safBridge.resolveDocumentUris(uris)
            _selectedFiles.update { existing ->
                val seen = existing.map { it.uri }.toHashSet()
                existing + resolved.filter { seen.add(it.uri) }
            }
            if (switchToSend) {
                _requestedTab.value = 0
            }
        }
    }
    fun addTreeUri(treeUri: Uri) {
        scope.launch {
            val resolved = safBridge.resolveTreeUri(treeUri)
            if (resolved.isEmpty()) {
                _notice.value = "Selected folder is empty"
                return@launch
            }
            _selectedFiles.update { it + resolved }
        }
    }
    fun removeSelectedFile(uri: Uri) {
        _selectedFiles.update { list -> list.filterNot { it.uri == uri } }
    }
    fun removeSelectedFolder(folderName: String) {
        _selectedFiles.update { list -> list.filterNot { it.folderName == folderName } }
    }
    fun clearSelectedFiles() {
        _selectedFiles.value = emptyList()
    }
    fun consumeRequestedTab() {
        _requestedTab.value = null
    }
    fun clearNotice() {
        _notice.value = null
    }
    fun sendToPeer(peerIdOrName: String, compress: Boolean) {
        val eng = engine ?: return
        val files = _selectedFiles.value
        if (files.isEmpty()) {
            _notice.value = "Select files first"
            return
        }
        if (_sendingToPeer.value) return
        _sendingToPeer.value = true
        scope.launch {
            FtoTransferService.ensureRunning(context)
            try {
                val batch = safBridge.buildTransferBatch(files)
                eng.sendBatch(peerIdOrName, batch, compress)
                _notice.value = "Sent to $peerIdOrName"
            } catch (t: Throwable) {
                _notice.value = t.message ?: "Send failed"
            } finally {
                _sendingToPeer.value = false
            }
        }
    }
    fun startOneOffHost(compress: Boolean) {
        val eng = engine ?: return
        val files = _selectedFiles.value
        if (files.isEmpty()) {
            _notice.value = "Select files first"
            return
        }
        val (prevHandle, prevWebId) = clearActiveShareSession()
        val gen = oneOffGen
        _oneOffLoading.value = true
        _oneOffSession.value = null
        scope.launch {
            FtoTransferService.ensureRunning(context)
            try {
                closeShareResources(prevHandle, prevWebId)
                val batch = safBridge.buildTransferBatch(files)
                val handle = eng.hostOneOffBatch(batch, compress)
                if (oneOffGen != gen) {
                    runCatching { handle.close() }
                    return@launch
                }
                activeOneOffHandle = handle
                val qrBytes = Mobile.encodeCompactQRPayload(handle.ticket)
                if (oneOffGen != gen) {
                    runCatching { handle.close() }
                    return@launch
                }
                _oneOffLoading.value = false
                _oneOffSession.value = OneOffSessionState(
                    transferId = handle.transferID,
                    code = handle.code,
                    ticket = handle.ticket,
                    qrPayload = qrBytes
                )
                try {
                    handle.awaitCompletion()
                    _notice.value = "Transfer complete"
                } catch (t: Throwable) {
                    if (_oneOffSession.value?.transferId == handle.transferID) {
                        _notice.value = t.message ?: "Transfer ended"
                    }
                } finally {
                    if (activeOneOffHandle === handle) {
                        activeOneOffHandle = null
                        _oneOffSession.value = null
                    }
                }
            } catch (t: Throwable) {
                _notice.value = t.message ?: "Failed to host transfer"
            }
        }
    }
    fun cancelOneOffHost() {
        val (handle, prevWebId) = clearActiveShareSession()
        _oneOffLoading.value = false
        _oneOffSession.value = null
        scope.launch {
            closeShareResources(handle, prevWebId)
        }
    }
    fun joinOneOff(codeOrTicket: String) {
        val eng = engine ?: return
        val trimmed = codeOrTicket.trim()
        if (trimmed.isEmpty()) return
        if (_joiningOneOff.value) return
        _joiningOneOff.value = true
        scope.launch {
            FtoTransferService.ensureRunning(context)
            try {
                val raw = eng.joinOneOff(trimmed)
                val obj = JSONObject(raw)
                val saved = obj.optString("saved_path")
                val name = obj.optString("name")
                val f = File(saved)
                val display = if (f.isDirectory && f.absolutePath.startsWith(context.cacheDir.absolutePath)) {
                    safBridge.publishStagedArchive(f)
                } else {
                    saved
                }
                _notice.value = "Saved $name to $display"
            } catch (t: Throwable) {
                _notice.value = t.message ?: "Receive failed"
            } finally {
                _joiningOneOff.value = false
            }
        }
    }
    fun respondInbox(id: String, accept: Boolean) {
        val eng = engine ?: return
        scope.launch {
            if (accept) FtoTransferService.ensureRunning(context)
            runCatching { eng.respondInbox(id, accept, "") }
                .onFailure { _notice.value = it.message ?: "Failed to respond" }
        }
    }
    fun cancelTransfer(transferId: String) {
        val eng = engine ?: return
        if (activeOneOffHandle?.transferID == transferId) {
            cancelOneOffHost()
        }
        scope.launch {
            runCatching { eng.cancelTransfer(transferId) }
        }
    }
    fun refreshPeers() {
        val eng = engine ?: return
        if (_isRefreshingPeers.value) return
        _isRefreshingPeers.value = true
        scope.launch {
            val startedAt = System.currentTimeMillis()
            try {
                networkProvider?.pushSnapshot()
                _peers.value = FtoJson.parsePeers(eng.refreshPeersJSON())
                _status.value = FtoJson.parseStatus(eng.statusJSON())
                runCatching { eng.pairTicket() }.onSuccess { updatePairTicket(it) }
                val elapsed = System.currentTimeMillis() - startedAt
                if (elapsed < 350L) delay(350L - elapsed)
            } finally {
                _isRefreshingPeers.value = false
            }
        }
    }
    fun trustPeer(ticketOrId: String, name: String = "", autoAccept: Boolean = false) {
        val eng = engine ?: return
        scope.launch {
            try {
                eng.trustPeer(ticketOrId.trim(), name.trim(), autoAccept)
                _peers.value = FtoJson.parsePeers(eng.peersJSON())
                _notice.value = "Peer added"
            } catch (t: Throwable) {
                _notice.value = t.message ?: "Failed to add peer"
            }
        }
    }
    fun removePeer(idOrName: String) {
        val eng = engine ?: return
        scope.launch {
            runCatching { eng.removePeer(idOrName) }
                .onSuccess { _peers.value = FtoJson.parsePeers(eng.peersJSON()) }
                .onFailure { _notice.value = it.message ?: "Remove peer failed" }
        }
    }
    fun setAutoAccept(idOrName: String, enabled: Boolean) {
        val eng = engine ?: return
        scope.launch {
            runCatching { eng.setAutoAccept(idOrName, enabled) }
                .onSuccess { _peers.value = FtoJson.parsePeers(eng.peersJSON()) }
                .onFailure { _notice.value = it.message ?: "Update failed" }
        }
    }
    fun setTrustTier(idOrName: String, tier: String) {
        scope.launch {
            val eng = engine ?: return@launch
            runCatching { eng.setTrustTier(idOrName, tier) }
                .onFailure { _notice.value = it.message ?: "Failed to update trust tier" }
            refreshSnapshot(eng)
        }
    }

    fun respondTrustRequest(peerId: String, accept: Boolean) {
        scope.launch {
            val eng = engine ?: return@launch
            runCatching { eng.respondTrustRequest(peerId, accept) }
                .onSuccess { _notice.value = if (accept) "Accepted trust request" else "Declined trust request" }
                .onFailure { _notice.value = it.message ?: "Failed to respond to trust request" }
            refreshSnapshot(eng)
        }
    }

    fun setPendingSharedText(text: String, switchToSend: Boolean = false) {
        _pendingSharedText.value = text
        if (switchToSend) {
            _requestedTab.value = 0
        }
    }

    fun clearPendingSharedText() {
        _pendingSharedText.value = null
    }

    fun sendTextToPeer(peerIdOrName: String, text: String, isUrl: Boolean = isSafeWebUrl(text)) {
        scope.launch {
            val eng = engine ?: return@launch
            FtoTransferService.ensureRunning(context)
            runCatching { eng.sendText(peerIdOrName, text, isUrl) }
                .onSuccess {
                    _pendingSharedText.value = null
                    _notice.value = if (isUrl) "Link sent" else "Text sent"
                }
                .onFailure { _notice.value = it.message ?: "Failed to send text" }
        }
    }

    fun directSendFromShare(peerId: String, uris: List<Uri>, sharedText: String) {
        scope.launch {
            val eng = engine ?: run {
                startEngineInternal()
                engine
            } ?: return@launch
            FtoTransferService.ensureRunning(context)
            if (uris.isNotEmpty()) {
                runCatching {
                    val files = safBridge.resolveDocumentUris(uris)
                    val batch = safBridge.buildTransferBatch(files)
                    eng.sendBatch(peerId, batch, false)
                }.onFailure {
                    _notice.value = it.message ?: "Share transfer failed"
                }
            } else if (sharedText.isNotBlank()) {
                runCatching {
                    eng.sendText(peerId, sharedText, isSafeWebUrl(sharedText))
                }.onFailure {
                    _notice.value = it.message ?: "Share text failed"
                }
            }
        }
    }

    fun reconnectSignal() {
        val eng = engine ?: return
        scope.launch {
            _notice.value = "Reconnecting to signal..."
            runCatching {
                eng.saveConfigJSON(FtoJson.encodeSettings(_settings.value))
                eng.prewarm()
                _status.value = FtoJson.parseStatus(eng.statusJSON())
                val savedPush = prefs.getString("push_endpoint", "").orEmpty()
                val savedProvider = prefs.getString("push_provider", "unifiedpush").orEmpty()
                if (savedPush.isNotBlank()) {
                    runCatching { eng.registerPushEndpoint(savedProvider, savedPush) }
                        .onSuccess { _pushStatus.value = formatPushStatus(savedProvider, synced = true) }
                        .onFailure { _pushStatus.value = formatPushStatus(savedProvider, synced = false) }
                }
            }.onFailure { err ->
                _notice.value = err.message ?: "Signal reconnect failed"
            }
        }
    }

    fun prewarm() {
        if (showcaseMode) return
        scope.launch {
            val eng = engine ?: return@launch
            runCatching { eng.prewarm() }
        }
    }

    fun notifyNetworkChange() {
        if (showcaseMode) return
        val hasActive = _transfers.value.values.any { it.isActive }
        if (!hasActive) return
        scope.launch {
            val eng = engine ?: return@launch
            runCatching { eng.notifyNetworkChange() }
        }
    }

    fun completeOnboarding() {
        _onboardingCompleted.value = true
        prefs.edit().putBoolean("onboarding_completed", true).apply()
    }

    fun reopenOnboarding() {
        _onboardingCompleted.value = false
    }

    fun saveSettings(updated: DaemonSettings, silent: Boolean = false) {
        if (updated == _settings.value && engine != null) return
        val eng = engine
        if (eng == null) {
            _settings.value = updated
            pendingSettings = updated
            return
        }
        scope.launch {
            try {
                eng.saveConfigJSON(FtoJson.encodeSettings(updated))
                _settings.value = updated
                runCatching { _status.value = FtoJson.parseStatus(eng.statusJSON()) }
                runCatching { eng.pairTicket() }.onSuccess { updatePairTicket(it) }
                if (!silent) _notice.value = "Settings saved"
            } catch (t: Throwable) {
                _notice.value = t.message ?: "Save failed"
            }
        }
    }
    suspend fun classifyQrBytes(raw: ByteArray): ScannedQr = withContext(Dispatchers.Default) {
        val json = Mobile.classifyScannedPayload(raw)
        FtoJson.parseScannedQr(json)
    }
    fun encodeCompactQr(content: String): ByteArray {
        return Mobile.encodeCompactQRPayload(content)
    }
    fun seedShowcaseData() {
        showcaseMode = true
        started = true
        _status.value = EngineStatus(
            running = true,
            peerId = "peer-local",
            shortId = "pxr9-4f2a",
            deviceName = "Pixel 9 Pro",
            listenAddr = ":45872",
            lanEnabled = true,
            signalUrl = "https://signal.fto.pxr0.dev",
            signalWsConnected = true,
            onlinePeers = 2,
            inboxCount = 1
        )
        _settings.value = DaemonSettings(
            deviceName = "Pixel 9 Pro",
            outputDir = "/storage/emulated/0/Download/fto",
            policy = "ask",
            discoverable = true,
            enableLan = true,
            enableNatMap = true,
            enableBirthdayPunch = true,
            signalUrl = "https://signal.fto.pxr0.dev"
        )
        _backgroundListenerEnabled.value = true
        _trustedSsids.value = listOf("Studio-5G", "Home-WiFi")
        _pushStatus.value = "UnifiedPush active"
        _offlineProximityEnabled.value = true
        _peers.value = listOf(
            PeerItem(
                id = "peer-mbp",
                name = "MacBook Pro",
                fingerprint = "9f4b2c8a1e7d6033b41c8e2a5f9d0142",
                source = "lan",
                trusted = true,
                autoAccept = true,
                trustTier = "self",
                trustState = "mutual",
                online = true
            ),
            PeerItem(
                id = "peer-ws",
                name = "Workstation",
                fingerprint = "3d7e1a90c4b28f61e20a7c5d8b1439a0",
                source = "signal",
                trusted = true,
                autoAccept = false,
                trustTier = "trusted",
                trustState = "mutual",
                online = true
            ),
            PeerItem(
                id = "peer-tab",
                name = "Pixel Tablet",
                fingerprint = "a1c85e20f9347b12c6d0e4a89123f7b4",
                source = "signal",
                trusted = true,
                autoAccept = false,
                trustTier = "ask",
                trustState = "mutual",
                online = false
            )
        )
        _selectedFiles.value = listOf(
            SelectedFile(Uri.parse("content://showcase/studio-renders/frame-01.png"), "frame-01.png", "studio-renders/frame-01.png", 22_124_953L, "studio-renders"),
            SelectedFile(Uri.parse("content://showcase/studio-renders/frame-02.png"), "frame-02.png", "studio-renders/frame-02.png", 21_495_808L, "studio-renders"),
            SelectedFile(Uri.parse("content://showcase/studio-renders/frame-03.png"), "frame-03.png", "studio-renders/frame-03.png", 23_068_672L, "studio-renders"),
            SelectedFile(Uri.parse("content://showcase/studio-renders/frame-04.png"), "frame-04.png", "studio-renders/frame-04.png", 22_020_096L, "studio-renders"),
            SelectedFile(Uri.parse("content://showcase/release-notes.pdf"), "release-notes.pdf", "release-notes.pdf", 1_887_436L, null),
            SelectedFile(Uri.parse("content://showcase/hero-reel.mp4"), "hero-reel.mp4", "hero-reel.mp4", 48_444_211L, null)
        )
        _inbox.value = listOf(
            InboxItem(
                id = "inbox-1",
                peerId = "peer-mbp",
                peerName = "MacBook Pro",
                name = "product-shots.zip",
                totalSize = 134_637_158L,
                isArchive = true,
                entryCount = 12
            )
        )
        _transfers.value = linkedMapOf(
            "tx-2" to TransferProgress(
                id = "tx-2",
                direction = "send",
                peerName = "MacBook Pro",
                fileName = "design-tokens.zip",
                state = "transferring",
                bytesTransferred = 44_879_052L,
                totalBytes = 65_431_142L,
                speedBps = 40_265_318.0,
                etaMs = 1200L
            ),
            "tx-1" to TransferProgress(
                id = "tx-1",
                direction = "send",
                peerName = "Workstation",
                fileName = "brand-kit.tar.zst",
                state = "completed",
                bytesTransferred = 14_889_779L,
                totalBytes = 14_889_779L,
                sha256 = "e3b0c44298fc1c149afbf4c8996fb924"
            ),
            "rx-2" to TransferProgress(
                id = "rx-2",
                direction = "receive",
                peerName = "Workstation",
                fileName = "fto-v2.3.2.apk",
                state = "transferring",
                bytesTransferred = 19_084_083L,
                totalBytes = 25_794_969L,
                speedBps = 43_201_331.0,
                etaMs = 900L
            ),
            "rx-1" to TransferProgress(
                id = "rx-1",
                direction = "receive",
                peerName = "MacBook Pro",
                fileName = "quarterly-deck.pdf",
                state = "completed",
                bytesTransferred = 6_710_886L,
                totalBytes = 6_710_886L,
                sha256 = "8f434346648f6b96df89dda901c5176b",
                savedPath = "/storage/emulated/0/Download/fto/quarterly-deck.pdf"
            )
        )
    }
    fun startMockStressLoad(count: Int = 24) {
        seedShowcaseData()
        startTransferFlushLoop()
        val mockPeers = (1..20).map { i ->
            val trusted = i <= 14
            PeerItem(
                id = "peer-stress-$i",
                name = "Device $i",
                fingerprint = "a1b2c3d4e5f60718293a4b5c6d7e${i.toString().padStart(4, '0')}",
                addrs = listOf("10.0.0.${10 + i}:45972"),
                source = if (i % 2 == 0) "lan" else "signal",
                trusted = trusted,
                autoAccept = i % 3 == 0,
                trustTier = when {
                    !trusted -> ""
                    i % 4 == 0 -> "self"
                    i % 3 == 0 -> "trusted"
                    else -> "ask"
                },
                trustState = when {
                    trusted -> "mutual"
                    i % 2 == 0 -> "pending_outbound"
                    else -> "pending_inbound"
                },
                online = i % 3 != 0
            )
        }
        _peers.value = mockPeers
        val total = 52_428_800L
        val map = LinkedHashMap<String, TransferProgress>(count * 2)
        val ids = ArrayList<String>(count * 2)
        for (i in 1..count) {
            val isCompleted = i > count / 2
            val txId = "tx-stress-$i"
            val tx = TransferProgress(
                id = txId,
                direction = "send",
                peerName = "L5P",
                fileName = "${i.toString().padStart(2, '0')}. You Can't Run From Me.flac",
                state = if (isCompleted) "completed" else "transferring",
                bytesTransferred = if (isCompleted) total else (i * 2_000_000L) % total,
                totalBytes = total,
                speedBps = if (isCompleted) 0.0 else 4_800_000.0,
                sha256 = if (isCompleted) "e3b0c44298fc1c149afbf4c8996fb924" else ""
            )
            map[txId] = tx
            pendingTransfers[txId] = tx
            if (!isCompleted) {
                transferFlows[txId] = MutableStateFlow(tx)
                ids.add(txId)
            }

            val rxId = "rx-stress-$i"
            val rx = TransferProgress(
                id = rxId,
                direction = "receive",
                peerName = "L5P",
                fileName = "${i.toString().padStart(2, '0')}. Studio Master Track.flac",
                state = if (isCompleted) "completed" else "transferring",
                bytesTransferred = if (isCompleted) total else (i * 3_100_000L) % total,
                totalBytes = total,
                speedBps = if (isCompleted) 0.0 else 5_200_000.0,
                sha256 = if (isCompleted) "8f434346648f6b96df89dda901c5176b" else "",
                savedPath = if (isCompleted) "/storage/emulated/0/Download/fto/track-$i.flac" else ""
            )
            map[rxId] = rx
            pendingTransfers[rxId] = rx
            if (!isCompleted) {
                transferFlows[rxId] = MutableStateFlow(rx)
                ids.add(rxId)
            }
        }
        _transfers.value = HashMap(map)
        scope.launch {
            while (true) {
                delay(40L)
                for (id in ids) {
                    val cur = pendingTransfers[id] ?: continue
                    val next = (cur.bytesTransferred + 262_144L) % total
                    pendingTransfers[id] = cur.copy(bytesTransferred = next)
                    dirtyTransferIds.add(id)
                }
                flushSignal.trySend(Unit)
            }
        }
    }
    companion object {
        private const val MAX_RETAINED_TRANSFERS = 50
        @Volatile
        private var instance: FtoRepository? = null
        fun get(context: Context): FtoRepository {
            return instance ?: synchronized(this) {
                instance ?: FtoRepository(context.applicationContext).also { instance = it }
            }
        }
    }
}