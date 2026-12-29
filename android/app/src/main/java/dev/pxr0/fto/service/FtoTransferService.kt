package dev.pxr0.fto.service
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.net.wifi.WifiManager
import android.os.Build
import android.os.IBinder
import androidx.core.app.NotificationCompat
import androidx.core.content.ContextCompat
import dev.pxr0.fto.MainActivity
import dev.pxr0.fto.data.FtoRepository
import dev.pxr0.fto.data.InboxItem
import dev.pxr0.fto.data.TransferProgress
import dev.pxr0.fto.data.formatBytes
import dev.pxr0.fto.data.formatSpeed
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.cancel
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.launch
class FtoTransferService : Service() {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    private var multicastLock: WifiManager.MulticastLock? = null
    private lateinit var nm: NotificationManager
    override fun onCreate() {
        super.onCreate()
        isRunning = true
        nm = getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager
        ensureChannels()
        acquireMulticastLock()
        startAsForeground(buildIdleNotification("Starting transfer service"))
        observeTransfers()
    }
    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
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
        return START_NOT_STICKY
    }
    override fun onTimeout(startId: Int, fgsType: Int) {
        stopSelf(startId)
    }
    override fun onDestroy() {
        isRunning = false
        scope.cancel()
        releaseMulticastLock()
        super.onDestroy()
    }
    override fun onBind(intent: Intent?): IBinder? = null
    private fun observeTransfers() {
        val repo = FtoRepository.get(applicationContext)
        scope.launch {
            var lastProgressNotifyMs = 0L
            var lastProgressKey = ""
            var lastInboxId = ""
            combine(
                repo.transfers,
                repo.inbox,
                repo.oneOffSession
            ) { transfers, inbox, oneOff ->
                Triple(transfers.values.filter { it.isActive }, inbox, oneOff)
            }.collect { (activeTransfers, inbox, oneOff) ->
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
                        val now = android.os.SystemClock.elapsedRealtime()
                        val key = "${first.id}:${first.state}"
                        if (key != lastProgressKey || now - lastProgressNotifyMs >= 500L) {
                            lastProgressKey = key
                            lastProgressNotifyMs = now
                            nm.notify(TRANSFER_NOTIFICATION_ID, buildProgressNotification(first))
                        }
                    }
                    oneOff != null -> {
                        nm.notify(
                            TRANSFER_NOTIFICATION_ID,
                            buildIdleNotification("Waiting for receiver (${oneOff.code})", oneOff.transferId)
                        )
                    }
                    inbox.isNotEmpty() -> {
                        nm.notify(
                            TRANSFER_NOTIFICATION_ID,
                            buildIdleNotification("Incoming file from ${inbox.first().peerName}")
                        )
                    }
                    else -> {
                        stopForeground(STOP_FOREGROUND_REMOVE)
                        stopSelf()
                    }
                }
            }
        }
    }
    private fun startAsForeground(notification: Notification) {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            startForeground(
                TRANSFER_NOTIFICATION_ID,
                notification,
                ServiceInfo.FOREGROUND_SERVICE_TYPE_DATA_SYNC
            )
        } else {
            startForeground(TRANSFER_NOTIFICATION_ID, notification)
        }
    }
    private fun buildProgressNotification(t: TransferProgress): Notification {
        val title = if (t.direction == "send") "Sending ${t.fileName}" else "Receiving ${t.fileName}"
        val detail = buildString {
            append(formatBytes(t.bytesTransferred))
            if (t.totalBytes > 0L) {
                append(" / ")
                append(formatBytes(t.totalBytes))
            }
            if (t.speedBps > 0.0) {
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
    private fun buildIdleNotification(text: String, cancelId: String? = null): Notification {
        val builder = NotificationCompat.Builder(this, CHANNEL_TRANSFERS)
            .setSmallIcon(android.R.drawable.stat_sys_upload)
            .setContentTitle("fto")
            .setContentText(text)
            .setOngoing(true)
            .setOnlyAlertOnce(true)
            .setContentIntent(openAppIntent())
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
        return NotificationCompat.Builder(this, CHANNEL_INBOX)
            .setSmallIcon(android.R.drawable.stat_sys_download_done)
            .setContentTitle("Incoming from ${item.peerName}")
            .setContentText("${item.name} (${formatBytes(item.totalSize)})")
            .setPriority(NotificationCompat.PRIORITY_HIGH)
            .setAutoCancel(true)
            .setContentIntent(openAppIntent())
            .addAction(0, "Accept", acceptIntent)
            .addAction(0, "Reject", rejectIntent)
            .build()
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
        val transferChannel = NotificationChannel(
            CHANNEL_TRANSFERS,
            "Active transfers",
            NotificationManager.IMPORTANCE_LOW
        )
        val inboxChannel = NotificationChannel(
            CHANNEL_INBOX,
            "Incoming transfers",
            NotificationManager.IMPORTANCE_HIGH
        )
        nm.createNotificationChannel(transferChannel)
        nm.createNotificationChannel(inboxChannel)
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
        private const val CHANNEL_TRANSFERS = "fto_transfers"
        private const val CHANNEL_INBOX = "fto_inbox"
        private const val TRANSFER_NOTIFICATION_ID = 1001
        private const val INBOX_NOTIFICATION_ID = 1002
        const val ACTION_START = "dev.pxr0.fto.action.START"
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
        }
    }
}