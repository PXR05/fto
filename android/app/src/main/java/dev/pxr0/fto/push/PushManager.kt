package dev.pxr0.fto.push

import android.app.Activity
import android.content.Context
import android.util.Log
import org.unifiedpush.android.connector.UnifiedPush

object PushManager {
    private const val TAG = "PushManager"

    fun register(
        context: Context,
        activity: Activity? = null,
        onFcmToken: (String) -> Unit,
        onUnavailable: () -> Unit
    ) {
        PlatformPush.tryRegisterFcm(
            context = context,
            onSuccess = onFcmToken,
            onUnavailable = { reason ->
                Log.i(TAG, "FCM unavailable ($reason); trying UnifiedPush fallback")
                tryUnifiedPush(context, activity, onUnavailable)
            }
        )
    }

    private fun tryUnifiedPush(
        context: Context,
        activity: Activity?,
        onUnavailable: () -> Unit
    ) {
        val distributors = runCatching { UnifiedPush.getDistributors(context) }.getOrDefault(emptyList())
        if (distributors.isEmpty()) {
            onUnavailable()
            return
        }
        val saved = runCatching { UnifiedPush.getSavedDistributor(context) }.getOrNull()
        when {
            activity != null && distributors.size > 1 -> {
                UnifiedPush.tryPickDistributor(activity) { ok ->
                    if (ok) {
                        runCatching { UnifiedPush.register(activity) }
                            .onFailure { onUnavailable() }
                    } else {
                        onUnavailable()
                    }
                }
            }
            saved != null && saved in distributors -> {
                runCatching { UnifiedPush.register(context) }
                    .onFailure { onUnavailable() }
            }
            distributors.size == 1 -> {
                runCatching {
                    UnifiedPush.saveDistributor(context, distributors.first())
                    UnifiedPush.register(context)
                }.onFailure { onUnavailable() }
            }
            else -> {
                UnifiedPush.tryUseCurrentOrDefaultDistributor(context) { ok ->
                    if (ok) {
                        runCatching { UnifiedPush.register(context) }
                            .onFailure { onUnavailable() }
                    } else {
                        onUnavailable()
                    }
                }
            }
        }
    }
}
