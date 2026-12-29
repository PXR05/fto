package dev.pxr0.fto.push

import android.content.Context
import android.util.Log
import androidx.work.CoroutineWorker
import androidx.work.WorkerParameters
import dev.pxr0.fto.data.FtoRepository
import dev.pxr0.fto.service.FtoTransferService

class WakeupWorker(
    appContext: Context,
    params: WorkerParameters
) : CoroutineWorker(appContext, params) {
    override suspend fun doWork(): Result {
        val ctx = applicationContext
        val repo = FtoRepository.get(ctx)
        repo.ensureStarted()
        runCatching {
            FtoTransferService.startWakeup(ctx)
        }.onFailure {
            Log.w(TAG, "Unable to start foreground service during wakeup; posting fallback notification", it)
            FtoTransferService.showWakeupFallbackNotification(ctx)
        }
        return runCatching {
            repo.wakeAndWait(DEFAULT_IDLE_SECONDS)
            Result.success()
        }.getOrElse {
            Log.e(TAG, "WakeupWorker failed", it)
            FtoTransferService.showWakeupFallbackNotification(ctx)
            Result.success()
        }
    }

    companion object {
        private const val TAG = "WakeupWorker"
        private const val DEFAULT_IDLE_SECONDS = 45
    }
}
