package dev.pxr0.fto.service
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.net.NetworkRequest
import android.net.wifi.WifiInfo
import android.net.wifi.WifiManager
import android.os.Build
import android.os.IBinder
import android.util.Log
import androidx.core.app.NotificationCompat
import androidx.core.content.ContextCompat
import dev.pxr0.fto.R
import dev.pxr0.fto.MainActivity
import dev.pxr0.fto.data.FtoRepository
import dev.pxr0.fto.data.InboxItem
import dev.pxr0.fto.data.TransferProgress
import dev.pxr0.fto.data.decodeThumbnailBitmap
import dev.pxr0.fto.data.formatBytes
import dev.pxr0.fto.data.formatSpeed
import dev.pxr0.fto.util.isSafeWebUrl
import dev.pxr0.fto.util.resolveSavedContentUri
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.launch
class FtoTransferService : Service() {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    private var multicastLock: WifiManager.MulticastLock? = null
    private var ssidCallback: ConnectivityManager.NetworkCallback? = null
    private val listenerMode = MutableStateFlow(false)
    private val wakeupMode = MutableStateFlow(false)
    @Volatile
    private var observing = false
    @Volatile
    private var isForeground = false
    @Volatile
    private var onTrustedWifi = true
    private lateinit var nm: NotificationManager
    override fun onCreate() {
        super.onCreate()
        isRunning = true
        nm = getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
        ensureChannels()
        acquireMulticastLock()
        registerSsidWatcher()
    }
    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        when (intent?.action) {
            ACTION_START_LISTENER -> {
                listenerMode.value = true
                wakeupMode.value = false
                startAsForeground(
                    buildIdleNotification(listenerSubtitle(), channelId = CHANNEL_LISTENER),
                    preferConnectedDevice = true
                )
            }
            ACTION_WAKEUP -> {
                wakeupMode.value = true
                startAsForeground(
                    buildIdleNotification("Checking for incoming transfers", channelId = CHANNEL_LISTENER),
                    preferConnectedDevice = false
                )
            }
            ACTION_STOP_LISTENER -> {
                listenerMode.value = false
                if (!isForeground) {
                    val repo = FtoRepository.get(applicationContext)
                    val busy = repo.transfers.value.values.any { it.isActive } ||
                        repo.inbox.value.isNotEmpty() ||
                        repo.oneOffSession.value != null ||
                        wakeupMode.value
                    if (!busy) {
                        stopSelf()
                        return START_NOT_STICKY
                    }
                    startAsForeground(
                        buildIdleNotification("Starting transfer service", channelId = CHANNEL_TRANSFERS),
                        preferConnectedDevice = false
                    )
                }
            }
            else -> {
                if (!isForeground) {
                    startAsForeground(
                        buildIdleNotification("Starting transfer service", channelId = CHANNEL_TRANSFERS),
                        preferConnectedDevice = false
                    )
                }
                when (intent?.action) {
                    ACTION_CANCEL_TRANSFER -> {
                        val id = intent.getStringExtra(EXTRA_TRANSFER_ID).orEmpty()
                        if (id.isNotEmpty()) {
                            FtoRepository.get(applicationContext).cancelTransfer(id)
                        }
                    }
                    ACTION_ACCEPT_INBOX -> {
                        val id = intent.getStringExtra(EXTRA_INBOX_ID).orEmpty()
                        if (id.isNotEmpty()) {
                            FtoRepository.get(applicationContext).respondInbox(id, true)
                            nm.cancel(INBOX_NOTIFICATION_ID)
                        }
                    }
                    ACTION_REJECT_INBOX -> {
                        val id = intent.getStringExtra(EXTRA_INBOX_ID).orEmpty()
                        if (id.isNotEmpty()) {
                            FtoRepository.get(applicationContext).respondInbox(id, false)
                            nm.cancel(INBOX_NOTIFICATION_ID)
                        }
                    }
                }
            }
        }
        ensureObserving()
        return START_NOT_STICKY
    }
    override fun onTimeout(startId: Int, fgsType: Int) {
        stopSelf(startId)
    }
    override fun onDestroy() {
        isRunning = false
        isForeground = false
        observing = false
        unregisterSsidWatcher()
        scope.cancel()
        releaseMulticastLock()
        super.onDestroy()
    }
    override fun onBind(intent: Intent?): IBinder? = null
    private fun ensureObserving() {
        if (observing) return
        observing = true
        observeTransfers()
    }
    private data class ServiceSnapshot(
        val activeTransfers: List<TransferProgress>,
        val inbox: List<InboxItem>,
        val oneOff: dev.pxr0.fto.data.OneOffSessionState?,
        val listener: Boolean,
        val wakeup: Boolean
    )
    private fun observeTransfers() {
        val repo = FtoRepository.get(applicationContext)
        scope.launch {
            var lastProgressNotifyMs = 0L
            var lastProgressKey = ""
            var lastInboxId = ""
            var trackedTransferId: String? = null
            var progressJob: Job? = null
            combine(
                repo.transfers,
                repo.inbox,
                repo.oneOffSession,
                listenerMode,
                wakeupMode
            ) { transfers, inbox, oneOff, listener, wakeup ->
                ServiceSnapshot(
                    activeTransfers = transfers.values.filter { it.isActive },
                    inbox = inbox,
                    oneOff = oneOff,
                    listener = listener,
                    wakeup = wakeup
                )
            }.collect { (activeTransfers, inbox, oneOff, listener, wakeup) ->
                val inboxId = inbox.firstOrNull()?.id.orEmpty()
                if (inboxId != lastInboxId) {
                    lastInboxId = inboxId
                    if (inbox.isNotEmpty()) {
                        nm.notify(INBOX_NOTIFICATION_ID, buildInboxNotification(inbox.first()))
                    } else {
                        nm.cancel(INBOX_NOTIFICATION_ID)
                    }
                }
                when {
                    activeTransfers.isNotEmpty() -> {
                        val first = activeTransfers.first()
                        if (first.id != trackedTransferId || progressJob?.isActive != true) {
                            progressJob?.cancel()
                            trackedTransferId = first.id
                            lastProgressKey = "${first.id}:${first.state}"
                            lastProgressNotifyMs = android.os.SystemClock.elapsedRealtime()
                            nm.notify(TRANSFER_NOTIFICATION_ID, buildProgressNotification(first))
                            val flow = repo.transferFlow(first.id)
                            if (flow != null) {
                                progressJob = scope.launch {
                                    flow.collect { tp ->
                                        if (!tp.isActive) return@collect
                                        val now = android.os.SystemClock.elapsedRealtime()
                                        val key = "${tp.id}:${tp.state}"
                                        if (key != lastProgressKey || now - lastProgressNotifyMs >= 500L) {
                                            lastProgressKey = key
                                            lastProgressNotifyMs = now
                                            nm.notify(TRANSFER_NOTIFICATION_ID, buildProgressNotification(tp))
                                        }
                                    }
                                }
                            }
                        }
                    }
                    oneOff != null -> {
                        progressJob?.cancel()
                        progressJob = null
                        trackedTransferId = null
                        nm.notify(
                            TRANSFER_NOTIFICATION_ID,
                            buildIdleNotification("Waiting for receiver (${oneOff.code})", oneOff.transferId)
                        )
                    }
                    inbox.isNotEmpty() -> {
                        progressJob?.cancel()
                        progressJob = null
                        trackedTransferId = null
                        nm.notify(
                            TRANSFER_NOTIFICATION_ID,
                            buildIdleNotification("Incoming file from ${inbox.first().peerName}")
                        )
                    }
                    listener -> {
                        progressJob?.cancel()
                        progressJob = null
                        trackedTransferId = null
                        nm.notify(
                            TRANSFER_NOTIFICATION_ID,
                            buildIdleNotification(listenerSubtitle(), channelId = CHANNEL_LISTENER)
                        )
                    }
                    wakeup -> {
                        progressJob?.cancel()
                        progressJob = null
                        trackedTransferId = null
                        nm.notify(
                            TRANSFER_NOTIFICATION_ID,
                            buildIdleNotification("Waiting for wake transfer", channelId = CHANNEL_LISTENER)
                        )
                    }
                    else -> {
                        progressJob?.cancel()
                        progressJob = null
                        trackedTransferId = null
                        stopForeground(STOP_FOREGROUND_REMOVE)
                        nm.cancel(TRANSFER_NOTIFICATION_ID)
                        isForeground = false
                        stopSelf()
                    }
                }
            }
        }
    }
    private fun listenerSubtitle(): String {
        val repo = FtoRepository.get(applicationContext)
        val allow = repo.trustedSsids.value
        return when {
            allow.isEmpty() -> "Running in background"
            onTrustedWifi -> "Active on trusted Wi-Fi"
            else -> "Waiting for trusted Wi-Fi"
        }
    }
    private fun registerSsidWatcher() {
        if (ssidCallback != null) return
        val cm = getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager ?: return
        val req = NetworkRequest.Builder()
            .addTransportType(NetworkCapabilities.TRANSPORT_WIFI)
            .build()
        val cb = object : ConnectivityManager.NetworkCallback() {
            override fun onAvailable(network: Network) {
                updateTrustedWifiState(cm, network)
                FtoRepository.get(applicationContext).notifyNetworkChange()
            }
            override fun onCapabilitiesChanged(network: Network, caps: NetworkCapabilities) {
                updateTrustedWifiState(cm, network, caps)
            }
            override fun onLost(network: Network) {
                onTrustedWifi = FtoRepository.get(applicationContext).trustedSsids.value.isEmpty()
                FtoRepository.get(applicationContext).notifyNetworkChange()
                if (listenerMode.value) {
                    nm.notify(TRANSFER_NOTIFICATION_ID, buildIdleNotification(listenerSubtitle(), channelId = CHANNEL_LISTENER))
                }
            }
        }
        runCatching {
            cm.registerNetworkCallback(req, cb)
            ssidCallback = cb
        }
    }
    private fun unregisterSsidWatcher() {
        val cb = ssidCallback ?: return
        val cm = getSystemService(Context.CONNECTIVITY_SERVICE) as? ConnectivityManager
        runCatching { cm?.unregisterNetworkCallback(cb) }
        ssidCallback = null
    }
    private fun updateTrustedWifiState(
        cm: ConnectivityManager,
        network: Network,
        caps: NetworkCapabilities? = null
    ) {
        val allow = FtoRepository.get(applicationContext).trustedSsids.value
        if (allow.isEmpty()) {
            onTrustedWifi = true
            return
        }
        val nc = caps ?: cm.getNetworkCapabilities(network)
        val wifiInfo = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            nc?.transportInfo as? WifiInfo
        } else {
            @Suppress("DEPRECATION")
            (applicationContext.getSystemService(Context.WIFI_SERVICE) as? WifiManager)?.connectionInfo
        }
        val rawSsid = wifiInfo?.ssid?.trim()?.removePrefix("\"")?.removeSuffix("\"").orEmpty()
        val matched = rawSsid.isNotBlank() && allow.any { it.equals(rawSsid, ignoreCase = true) }
        onTrustedWifi = matched
        if (listenerMode.value) {
            nm.notify(TRANSFER_NOTIFICATION_ID, buildIdleNotification(listenerSubtitle(), channelId = CHANNEL_LISTENER))
        }
    }
    private fun startAsForeground(notification: Notification, preferConnectedDevice: Boolean) {
        runCatching {
            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                val fgsType = if (preferConnectedDevice) {
                    ServiceInfo.FOREGROUND_SERVICE_TYPE_CONNECTED_DEVICE
                } else {
                    ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC
                }
                startForeground(TRANSFER_NOTIFICATION_ID, notification, fgsType)
            } else {
                startForeground(TRANSFER_NOTIFICATION_ID, notification)
            }
            isForeground = true
        }.onFailure {
            Log.w(TAG, "startForeground failed; posting fallback notification", it)
            showWakeupFallbackNotification(applicationContext)
        }
    }
    private fun buildProgressNotification(t: TransferProgress): Notification {
        val title = if (t.direction == "send") "Sending ${t.fileName}" else "Receiving ${t.fileName}"
        val detail = buildString {
            when (t.state) {
                "reconnecting" -> append("Reconnecting… · ")
                "resuming" -> append("Resuming… · ")
            }
            append(formatBytes(t.bytesTransferred))
            if (t.totalBytes > 0L) {
                append(" / ")
                append(formatBytes(t.totalBytes))
            }
            if (t.speedBps > 0.0 && t.state == "transferring") {
                append(" · ")
                append(formatSpeed(t.speedBps))
            }
        }
        val cancelIntent = PendingIntent.getService(
            this,
            t.id.hashCode(),
            Intent(this, FtoTransferService::class.java).apply {
                action = ACTION_CANCEL_TRANSFER
                putExtra(EXTRA_TRANSFER_ID, t.id)
            },
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        )
        val pct = (t.fraction * 100f).toInt()
        return NotificationCompat.Builder(this, CHANNEL_TRANSFERS)
            .setSmallIcon(android.R.drawable.stat_sys_download)
            .setContentTitle(title)
            .setContentText(detail)
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setContentIntent(openAppIntent())
            .setProgress(100, pct, t.totalBytes <= 0L)
            .addAction(0, "Cancel", cancelIntent)
            .build()
    }
    private fun buildIdleNotification(
        text: String,
        cancelId: String? = null,
        channelId: String = CHANNEL_TRANSFERS
    ): Notification {
        val builder = NotificationCompat.Builder(this, channelId)
            .setSmallIcon(R.drawable.ic_stat_fto)
            .setContentTitle("FTO")
            .setContentText(text)
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setContentIntent(openAppIntent())
        if (channelId == CHANNEL_LISTENER) {
            builder
                .setPriority(NotificationCompat.PRIORITY_MIN)
                .setSilent(true)
                .setVisibility(NotificationCompat.VISIBILITY_SECRET)
                .setForegroundServiceBehavior(NotificationCompat.FOREGROUND_SERVICE_DEFERRED)
        }
        if (!cancelId.isNullOrEmpty()) {
            val cancelIntent = PendingIntent.getService(
                this,
                cancelId.hashCode(),
                Intent(this, FtoTransferService::class.java).apply {
                    action = ACTION_CANCEL_TRANSFER
                    putExtra(EXTRA_TRANSFER_ID, cancelId)
                },
                PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
            )
            builder.addAction(0, "Cancel", cancelIntent)
        }
        return builder.build()
    }
    private fun buildInboxNotification(item: InboxItem): Notification {
        val acceptIntent = PendingIntent.getService(
            this,
            (item.id + ":accept").hashCode(),
            Intent(this, FtoTransferService::class.java).apply {
                action = ACTION_ACCEPT_INBOX
                putExtra(EXTRA_INBOX_ID, item.id)
            },
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        )
        val rejectIntent = PendingIntent.getService(
            this,
            (item.id + ":reject").hashCode(),
            Intent(this, FtoTransferService::class.java).apply {
                action = ACTION_REJECT_INBOX
                putExtra(EXTRA_INBOX_ID, item.id)
            },
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        )
        val builder = NotificationCompat.Builder(this, CHANNEL_INBOX)
            .setSmallIcon(android.R.drawable.stat_sys_download_done)
            .setContentTitle("Incoming from ${item.peerName}")
            .setContentText("${item.name} (${formatBytes(item.totalSize)})")
            .setPriority(NotificationCompat.PRIORITY_HIGH)
            .setAutoCancel(true)
            .setContentIntent(openAppIntent())
            .addAction(0, "Accept", acceptIntent)
            .addAction(0, "Reject", rejectIntent)
        val thumbBmp = decodeThumbnailBitmap(item.thumbnailB64, item.thumbnailMime)
        if (thumbBmp != null) {
            builder.setLargeIcon(thumbBmp)
            builder.setStyle(
                NotificationCompat.BigPictureStyle()
                    .bigPicture(thumbBmp)
                    .bigLargeIcon(null as Bitmap?)
            )
        }
        return builder.build()
    }
    private fun openAppIntent(): PendingIntent {
        return PendingIntent.getActivity(
            this,
            0,
            Intent(this, MainActivity::class.java).apply {
                flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
            },
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
        )
    }
    private fun ensureChannels() {
        ensureChannelsFor(nm)
    }
    private fun acquireMulticastLock() {
        runCatching {
            val wifi = applicationContext.getSystemService(Context.WIFI_SERVICE) as WifiManager
            multicastLock = wifi.createMulticastLock("fto-lan-discovery").apply {
                setReferenceCounted(false)
                acquire()
            }
        }
    }
    private fun releaseMulticastLock() {
        runCatching {
            if (multicastLock?.isHeld == true) {
                multicastLock?.release()
            }
            multicastLock = null
        }
    }
    companion object {
        private const val TAG = "FtoTransferService"
        private const val CHANNEL_TRANSFERS = "fto_transfers"
        private const val CHANNEL_LISTENER = "fto_listener_v2"
        private const val CHANNEL_INBOX = "fto_inbox"
        private const val CHANNEL_COMPLETE = "fto_complete_v2"
        private const val CHANNEL_TRUST = "fto_trust"
        private const val TRANSFER_NOTIFICATION_ID = 1001
        private const val INBOX_NOTIFICATION_ID = 1002
        private const val WAKEUP_NOTIFICATION_ID = 1003
        const val ACTION_START = "dev.pxr0.fto.action.START"
        const val ACTION_START_LISTENER = "dev.pxr0.fto.action.START_LISTENER"
        const val ACTION_STOP_LISTENER = "dev.pxr0.fto.action.STOP_LISTENER"
        const val ACTION_WAKEUP = "dev.pxr0.fto.action.WAKEUP"
        const val ACTION_CANCEL_TRANSFER = "dev.pxr0.fto.action.CANCEL_TRANSFER"
        const val ACTION_ACCEPT_INBOX = "dev.pxr0.fto.action.ACCEPT_INBOX"
        const val ACTION_REJECT_INBOX = "dev.pxr0.fto.action.REJECT_INBOX"
        const val EXTRA_TRANSFER_ID = "transfer_id"
        const val EXTRA_INBOX_ID = "inbox_id"
        @Volatile
        private var isRunning = false

        fun ensureRunning(context: Context) {
            if (isRunning) return
            val intent = Intent(context, FtoTransferService::class.java).apply {
                action = ACTION_START
            }
            runCatching { ContextCompat.startForegroundService(context, intent) }
                .onFailure {
                    Log.w(TAG, "ensureRunning blocked", it)
                    showWakeupFallbackNotification(context)
                }
        }

        fun setListenerMode(context: Context, enabled: Boolean) {
            val intent = Intent(context, FtoTransferService::class.java).apply {
                action = if (enabled) ACTION_START_LISTENER else ACTION_STOP_LISTENER
            }
            if (enabled) {
                runCatching { ContextCompat.startForegroundService(context, intent) }
                    .onFailure {
                        Log.w(TAG, "startListener blocked", it)
                        showWakeupFallbackNotification(context)
                    }
            } else if (isRunning) {
                runCatching { context.startService(intent) }
            }
        }

        fun startWakeup(context: Context) {
            val intent = Intent(context, FtoTransferService::class.java).apply {
                action = ACTION_WAKEUP
            }
            ContextCompat.startForegroundService(context, intent)
        }

        fun showWakeupFallbackNotification(context: Context) {
            runCatching {
                val nm = context.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
                ensureChannelsFor(nm)
                val openIntent = PendingIntent.getActivity(
                    context,
                    WAKEUP_NOTIFICATION_ID,
                    Intent(context, MainActivity::class.java).apply {
                        flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
                    },
                    PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
                )
                val notif = NotificationCompat.Builder(context, CHANNEL_INBOX)
                    .setSmallIcon(android.R.drawable.stat_sys_download)
                    .setContentTitle("Incoming transfer")
                    .setContentText("Tap to open FTO and receive")
                    .setPriority(NotificationCompat.PRIORITY_HIGH)
                    .setAutoCancel(true)
                    .setContentIntent(openIntent)
                    .build()
                nm.notify(WAKEUP_NOTIFICATION_ID, notif)
            }
        }

        fun ensureChannelsFor(nm: NotificationManager) {
            nm.createNotificationChannel(
                NotificationChannel(CHANNEL_TRANSFERS, "Active transfers", NotificationManager.IMPORTANCE_LOW)
            )
            nm.createNotificationChannel(
                NotificationChannel(CHANNEL_LISTENER, "Background listener", NotificationManager.IMPORTANCE_MIN).apply {
                    setShowBadge(false)
                    enableLights(false)
                    enableVibration(false)
                    setSound(null, null)
                }
            )
            nm.createNotificationChannel(
                NotificationChannel(CHANNEL_INBOX, "Incoming transfers", NotificationManager.IMPORTANCE_HIGH)
            )
            nm.createNotificationChannel(
                NotificationChannel(CHANNEL_COMPLETE, "Completed transfers", NotificationManager.IMPORTANCE_HIGH)
            )
            nm.createNotificationChannel(
                NotificationChannel(CHANNEL_TRUST, "Trust requests", NotificationManager.IMPORTANCE_HIGH)
            )
        }

        fun showCompletedNotification(context: Context, tp: TransferProgress) {
            runCatching {
                val nm = context.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
                ensureChannelsFor(nm)
                val notifId = 2000 + (tp.id.hashCode() and 0x7FFF)
                val title = if (tp.peerName.isNotBlank()) "Received from ${tp.peerName}" else "Transfer received"
                val body = when (tp.payloadType) {
                    "text", "url" -> tp.textContent.ifBlank { tp.fileName }.take(120)
                    else -> "${tp.fileName.ifBlank { "File" }} (${formatBytes(tp.bytesTransferred)})"
                }
                val contentIntent = PendingIntent.getActivity(
                    context,
                    notifId,
                    Intent(context, MainActivity::class.java).apply {
                        flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
                    },
                    PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
                )
                val builder = NotificationCompat.Builder(context, CHANNEL_COMPLETE)
                    .setSmallIcon(android.R.drawable.stat_sys_download_done)
                    .setContentTitle(title)
                    .setContentText(body)
                    .setAutoCancel(true)
                    .setContentIntent(contentIntent)

                when {
                    tp.payloadType == "url" && isSafeWebUrl(tp.textContent) -> {
                        val openUrlIntent = PendingIntent.getActivity(
                            context,
                            notifId + 1,
                            Intent(context, NotificationLaunchActivity::class.java).apply {
                                action = NotificationActionReceiver.ACTION_OPEN_URL
                                putExtra(NotificationActionReceiver.EXTRA_TEXT_CONTENT, tp.textContent)
                                putExtra(NotificationActionReceiver.EXTRA_NOTIFICATION_ID, notifId)
                                addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP)
                            },
                            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
                        )
                        val copyIntent = PendingIntent.getBroadcast(
                            context,
                            notifId + 2,
                            Intent(context, NotificationActionReceiver::class.java).apply {
                                action = NotificationActionReceiver.ACTION_COPY_TEXT
                                putExtra(NotificationActionReceiver.EXTRA_TEXT_CONTENT, tp.textContent)
                                putExtra(NotificationActionReceiver.EXTRA_NOTIFICATION_ID, notifId)
                            },
                            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
                        )
                        builder.addAction(0, "Open Link", openUrlIntent)
                        builder.addAction(0, "Copy", copyIntent)
                    }
                    tp.payloadType == "text" && tp.textContent.isNotBlank() -> {
                        val copyIntent = PendingIntent.getBroadcast(
                            context,
                            notifId + 1,
                            Intent(context, NotificationActionReceiver::class.java).apply {
                                action = NotificationActionReceiver.ACTION_COPY_TEXT
                                putExtra(NotificationActionReceiver.EXTRA_TEXT_CONTENT, tp.textContent)
                                putExtra(NotificationActionReceiver.EXTRA_NOTIFICATION_ID, notifId)
                            },
                            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
                        )
                        builder.addAction(0, "Copy", copyIntent)
                    }
                    tp.savedPath.isNotBlank() -> {
                        val openIntent = PendingIntent.getActivity(
                            context,
                            notifId + 1,
                            Intent(context, NotificationLaunchActivity::class.java).apply {
                                action = NotificationActionReceiver.ACTION_OPEN_FILE
                                putExtra(NotificationActionReceiver.EXTRA_SAVED_PATH, tp.savedPath)
                                putExtra(NotificationActionReceiver.EXTRA_FILE_NAME, tp.fileName)
                                putExtra(NotificationActionReceiver.EXTRA_NOTIFICATION_ID, notifId)
                                addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP)
                            },
                            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
                        )
                        val shareIntent = PendingIntent.getActivity(
                            context,
                            notifId + 2,
                            Intent(context, NotificationLaunchActivity::class.java).apply {
                                action = NotificationActionReceiver.ACTION_SHARE_FILE
                                putExtra(NotificationActionReceiver.EXTRA_SAVED_PATH, tp.savedPath)
                                putExtra(NotificationActionReceiver.EXTRA_FILE_NAME, tp.fileName)
                                putExtra(NotificationActionReceiver.EXTRA_NOTIFICATION_ID, notifId)
                                addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TOP)
                            },
                            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
                        )
                        builder.addAction(0, "Open", openIntent)
                        builder.addAction(0, "Share", shareIntent)

                        if (tp.payloadType == "media" && tp.mimeType.startsWith("image/")) {
                            val bmp = loadPreviewBitmap(context, tp.savedPath, tp.fileName)
                            if (bmp != null) {
                                builder.setLargeIcon(bmp)
                                builder.setStyle(
                                    NotificationCompat.BigPictureStyle()
                                        .bigPicture(bmp)
                                        .bigLargeIcon(null as Bitmap?)
                                )
                            }
                        }
                    }
                }
                nm.notify(notifId, builder.build())
            }
        }

        fun showTrustRequestNotification(context: Context, peerId: String, peerName: String) {
            runCatching {
                val nm = context.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
                ensureChannelsFor(nm)
                val notifId = 3000 + (peerId.hashCode() and 0x7FFF)
                val acceptIntent = PendingIntent.getBroadcast(
                    context,
                    notifId + 1,
                    Intent(context, NotificationActionReceiver::class.java).apply {
                        action = NotificationActionReceiver.ACTION_ACCEPT_TRUST
                        putExtra(NotificationActionReceiver.EXTRA_PEER_ID, peerId)
                        putExtra(NotificationActionReceiver.EXTRA_NOTIFICATION_ID, notifId)
                    },
                    PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
                )
                val declineIntent = PendingIntent.getBroadcast(
                    context,
                    notifId + 2,
                    Intent(context, NotificationActionReceiver::class.java).apply {
                        action = NotificationActionReceiver.ACTION_DECLINE_TRUST
                        putExtra(NotificationActionReceiver.EXTRA_PEER_ID, peerId)
                        putExtra(NotificationActionReceiver.EXTRA_NOTIFICATION_ID, notifId)
                    },
                    PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
                )
                val openIntent = PendingIntent.getActivity(
                    context,
                    notifId,
                    Intent(context, MainActivity::class.java).apply {
                        flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
                    },
                    PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE
                )
                val notif = NotificationCompat.Builder(context, CHANNEL_TRUST)
                    .setSmallIcon(android.R.drawable.stat_sys_download_done)
                    .setContentTitle("Trust request from $peerName")
                    .setContentText("$peerName wants to pair with this device")
                    .setPriority(NotificationCompat.PRIORITY_HIGH)
                    .setAutoCancel(true)
                    .setContentIntent(openIntent)
                    .addAction(0, "Accept", acceptIntent)
                    .addAction(0, "Decline", declineIntent)
                    .build()
                nm.notify(notifId, notif)
            }.onFailure {
                android.util.Log.e("FtoTransferService", "showTrustRequestNotification failed", it)
            }
        }

        private fun loadPreviewBitmap(context: Context, savedPath: String, fileName: String): Bitmap? {
            val resolved = resolveSavedContentUri(context, savedPath, fileName) ?: return null
            return runCatching {
                val opts = BitmapFactory.Options().apply { inSampleSize = 4 }
                context.contentResolver.openInputStream(resolved.first)?.use { stream ->
                    BitmapFactory.decodeStream(stream, null, opts)
                }
            }.getOrNull()
        }
    }
}