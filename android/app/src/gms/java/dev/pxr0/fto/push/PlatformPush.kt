package dev.pxr0.fto.push

import android.content.Context
import android.util.Log
import com.google.android.gms.common.ConnectionResult
import com.google.android.gms.common.GoogleApiAvailability
import com.google.firebase.FirebaseApp
import com.google.firebase.messaging.FirebaseMessaging

object PlatformPush {
    private const val TAG = "PlatformPush"

    fun tryRegisterFcm(
        context: Context,
        onSuccess: (token: String) -> Unit,
        onUnavailable: (reason: String) -> Unit
    ) {
        val status = runCatching {
            GoogleApiAvailability.getInstance().isGooglePlayServicesAvailable(context)
        }.getOrDefault(ConnectionResult.SERVICE_MISSING)
        if (status != ConnectionResult.SUCCESS) {
            onUnavailable("Play Services unavailable")
            return
        }

        val firebaseReady = runCatching {
            FirebaseApp.getApps(context).isNotEmpty() || FirebaseApp.initializeApp(context) != null
        }.getOrDefault(false)
        if (!firebaseReady) {
            onUnavailable("Firebase not configured")
            return
        }

        runCatching {
            FirebaseMessaging.getInstance().token.addOnCompleteListener { task ->
                val token = if (task.isSuccessful) task.result.orEmpty() else ""
                if (token.isNotBlank()) {
                    onSuccess(token)
                } else {
                    val reason = task.exception?.message ?: "FCM token unavailable"
                    Log.i(TAG, "FCM token unavailable: $reason")
                    onUnavailable(reason)
                }
            }
        }.onFailure { err ->
            Log.i(TAG, "FCM registration failed: ${err.message}")
            onUnavailable(err.message ?: "FCM registration failed")
        }
    }
}
