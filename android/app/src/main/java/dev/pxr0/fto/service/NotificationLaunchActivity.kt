package dev.pxr0.fto.service

import android.app.Activity
import android.app.NotificationManager
import android.os.Bundle
import dev.pxr0.fto.util.openSafeWebUrl
import dev.pxr0.fto.util.openSavedTransfer
import dev.pxr0.fto.util.shareSavedTransfer

class NotificationLaunchActivity : Activity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val action = intent?.action
        val notifId = intent?.getIntExtra(NotificationActionReceiver.EXTRA_NOTIFICATION_ID, -1) ?: -1
        if (notifId != -1) {
            val nm = getSystemService(NOTIFICATION_SERVICE) as NotificationManager
            nm.cancel(notifId)
        }
        when (action) {
            NotificationActionReceiver.ACTION_OPEN_FILE -> {
                val savedPath = intent?.getStringExtra(NotificationActionReceiver.EXTRA_SAVED_PATH).orEmpty()
                val fileName = intent?.getStringExtra(NotificationActionReceiver.EXTRA_FILE_NAME).orEmpty()
                openSavedTransfer(this, savedPath, fileName)
            }
            NotificationActionReceiver.ACTION_SHARE_FILE -> {
                val savedPath = intent?.getStringExtra(NotificationActionReceiver.EXTRA_SAVED_PATH).orEmpty()
                val fileName = intent?.getStringExtra(NotificationActionReceiver.EXTRA_FILE_NAME).orEmpty()
                shareSavedTransfer(this, savedPath, fileName)
            }
            NotificationActionReceiver.ACTION_OPEN_URL -> {
                val url = intent?.getStringExtra(NotificationActionReceiver.EXTRA_TEXT_CONTENT).orEmpty()
                openSafeWebUrl(this, url)
            }
        }
        finish()
    }
}
