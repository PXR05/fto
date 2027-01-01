package dev.pxr0.fto.push

import android.util.Log
import com.google.firebase.messaging.FirebaseMessagingService
import com.google.firebase.messaging.RemoteMessage
import dev.pxr0.fto.data.FtoRepository
import dev.pxr0.fto.service.FtoTransferService

class FtoFirebaseMessagingService : FirebaseMessagingService() {
    override fun onNewToken(token: String) {
        Log.i(TAG, "FCM token refreshed")
        FtoRepository.get(applicationContext).onPushEndpointUpdated("fcm", token)
    }

    override fun onMessageReceived(message: RemoteMessage) {
        Log.i(TAG, "FCM wake ping received (${message.data.size} fields)")
        val ctx = applicationContext
        FtoRepository.get(ctx).ensureStarted()
        runCatching {
            FtoTransferService.startWakeup(ctx)
        }.onFailure { err ->
            Log.w(TAG, "Direct wakeup startForegroundService failed: ${err.message}")
            FtoTransferService.showWakeupFallbackNotification(ctx)
        }
        UnifiedPushReceiver.enqueueWakeup(ctx)
    }

    companion object {
        private const val TAG = "FtoFcmService"
    }
}
