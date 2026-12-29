package dev.pxr0.fto.service

import android.app.NotificationManager
import android.content.BroadcastReceiver
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.widget.Toast
import dev.pxr0.fto.data.FtoRepository
import dev.pxr0.fto.util.openSafeWebUrl
import dev.pxr0.fto.util.openSavedTransfer
import dev.pxr0.fto.util.shareSavedTransfer

class NotificationActionReceiver : BroadcastReceiver() {
    override fun onReceive(context: Context, intent: Intent?) {
        val action = intent?.action ?: return
        val notifId = intent.getIntExtra(EXTRA_NOTIFICATION_ID, -1)
        val nm = context.getSystemService(Context.NOTIFICATION_SERVICE) as NotificationManager

        when (action) {
            ACTION_OPEN_FILE -> {
                val savedPath = intent.getStringExtra(EXTRA_SAVED_PATH).orEmpty()
                val fileName = intent.getStringExtra(EXTRA_FILE_NAME).orEmpty()
                openSavedTransfer(context, savedPath, fileName)
            }
            ACTION_SHARE_FILE -> {
                val savedPath = intent.getStringExtra(EXTRA_SAVED_PATH).orEmpty()
                val fileName = intent.getStringExtra(EXTRA_FILE_NAME).orEmpty()
                shareSavedTransfer(context, savedPath, fileName)
            }
            ACTION_COPY_TEXT -> {
                val text = intent.getStringExtra(EXTRA_TEXT_CONTENT).orEmpty()
                if (text.isNotEmpty()) {
                    val cm = context.getSystemService(Context.CLIPBOARD_SERVICE) as ClipboardManager
                    cm.setPrimaryClip(ClipData.newPlainText("FTO", text))
                    Toast.makeText(context, "Copied to clipboard", Toast.LENGTH_SHORT).show()
                }
            }
            ACTION_OPEN_URL -> {
                val url = intent.getStringExtra(EXTRA_TEXT_CONTENT).orEmpty()
                openSafeWebUrl(context, url)
            }
            ACTION_ACCEPT_TRUST -> {
                val peerId = intent.getStringExtra(EXTRA_PEER_ID).orEmpty()
                if (peerId.isNotEmpty()) {
                    FtoRepository.get(context).respondTrustRequest(peerId, true)
                }
            }
            ACTION_DECLINE_TRUST -> {
                val peerId = intent.getStringExtra(EXTRA_PEER_ID).orEmpty()
                if (peerId.isNotEmpty()) {
                    FtoRepository.get(context).respondTrustRequest(peerId, false)
                }
            }
        }
        if (notifId != -1) {
            nm.cancel(notifId)
        }
    }

    companion object {
        const val ACTION_OPEN_FILE = "dev.pxr0.fto.action.OPEN_FILE"
        const val ACTION_SHARE_FILE = "dev.pxr0.fto.action.SHARE_FILE"
        const val ACTION_COPY_TEXT = "dev.pxr0.fto.action.COPY_TEXT"
        const val ACTION_OPEN_URL = "dev.pxr0.fto.action.OPEN_URL"
        const val ACTION_ACCEPT_TRUST = "dev.pxr0.fto.action.ACCEPT_TRUST"
        const val ACTION_DECLINE_TRUST = "dev.pxr0.fto.action.DECLINE_TRUST"
        const val EXTRA_SAVED_PATH = "saved_path"
        const val EXTRA_FILE_NAME = "file_name"
        const val EXTRA_TEXT_CONTENT = "text_content"
        const val EXTRA_PEER_ID = "peer_id"
        const val EXTRA_NOTIFICATION_ID = "notification_id"
    }
}
