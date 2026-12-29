package dev.pxr0.fto.push

import android.content.Context
import android.util.Log
import androidx.work.ExistingWorkPolicy
import androidx.work.OneTimeWorkRequestBuilder
import androidx.work.OutOfQuotaPolicy
import androidx.work.WorkManager
import dev.pxr0.fto.data.FtoRepository
import org.unifiedpush.android.connector.FailedReason
import org.unifiedpush.android.connector.MessagingReceiver
import org.unifiedpush.android.connector.data.PushEndpoint
import org.unifiedpush.android.connector.data.PushMessage

class UnifiedPushReceiver : MessagingReceiver() {
    override fun onNewEndpoint(context: Context, endpoint: PushEndpoint, instance: String) {
        Log.i(TAG, "UnifiedPush endpoint received")
        FtoRepository.get(context).onPushEndpointUpdated("unifiedpush", endpoint.url)
    }

    override fun onRegistrationFailed(context: Context, reason: FailedReason, instance: String) {
        Log.w(TAG, "UnifiedPush registration failed: $reason")
        FtoRepository.get(context).onPushRegistrationFailed()
    }

    override fun onUnregistered(context: Context, instance: String) {
        Log.i(TAG, "UnifiedPush unregistered")
        FtoRepository.get(context).onPushUnregistered()
    }

    override fun onMessage(context: Context, message: PushMessage, instance: String) {
        Log.i(TAG, "UnifiedPush wake ping received (${message.content.size} bytes)")
        enqueueWakeup(context)
    }

    companion object {
        private const val TAG = "UnifiedPushReceiver"
        const val UNIQUE_WAKE_WORK = "fto_push_wakeup"

        fun enqueueWakeup(context: Context) {
            val req = OneTimeWorkRequestBuilder<WakeupWorker>()
                .setExpedited(OutOfQuotaPolicy.RUN_AS_NON_EXPEDITED_WORK_REQUEST)
                .build()
            WorkManager.getInstance(context).enqueueUniqueWork(
                UNIQUE_WAKE_WORK,
                ExistingWorkPolicy.KEEP,
                req
            )
        }
    }
}
