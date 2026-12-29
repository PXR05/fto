package dev.pxr0.fto

import android.content.Intent
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.widget.Toast
import androidx.activity.ComponentActivity
import dev.pxr0.fto.data.FtoRepository
import dev.pxr0.fto.service.FtoTransferService

class ShareActivity : ComponentActivity() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val repo = FtoRepository.get(this)
        val uris = extractSharedUris(intent)
        val sharedText = intent?.getStringExtra(Intent.EXTRA_TEXT)?.trim().orEmpty()
        val directPeerId = intent?.getStringExtra(Intent.EXTRA_SHORTCUT_ID)
            ?: intent?.getStringExtra(EXTRA_PEER_ID)
            ?: ""

        if (directPeerId.isNotBlank() && (uris.isNotEmpty() || sharedText.isNotEmpty())) {
            repo.ensureStarted()
            FtoTransferService.ensureRunning(this)
            val peerName = repo.peers.value.firstOrNull { it.id == directPeerId }?.name
                ?: intent?.getStringExtra(EXTRA_PEER_NAME)
                ?: "peer"
            Toast.makeText(this, "Sending to $peerName...", Toast.LENGTH_SHORT).show()
            repo.directSendFromShare(directPeerId, uris, sharedText)
            finish()
            return
        }

        if (uris.isNotEmpty()) {
            repo.addDocumentUris(uris, switchToSend = true)
        } else if (sharedText.isNotEmpty()) {
            repo.setPendingSharedText(sharedText, switchToSend = true)
        }
        startActivity(
            Intent(this, MainActivity::class.java).apply {
                flags = Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
            }
        )
        finish()
    }

    private fun extractSharedUris(intent: Intent?): List<Uri> {
        if (intent == null) return emptyList()
        val result = LinkedHashSet<Uri>()
        when (intent.action) {
            Intent.ACTION_SEND -> {
                val uri = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                    intent.getParcelableExtra(Intent.EXTRA_STREAM, Uri::class.java)
                } else {
                    @Suppress("DEPRECATION")
                    intent.getParcelableExtra(Intent.EXTRA_STREAM)
                }
                if (uri != null) result.add(uri)
            }
            Intent.ACTION_SEND_MULTIPLE -> {
                val list = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
                    intent.getParcelableArrayListExtra(Intent.EXTRA_STREAM, Uri::class.java)
                } else {
                    @Suppress("DEPRECATION")
                    intent.getParcelableArrayListExtra(Intent.EXTRA_STREAM)
                }
                list?.let { result.addAll(it) }
            }
        }
        val clip = intent.clipData
        if (clip != null) {
            for (i in 0 until clip.itemCount) {
                clip.getItemAt(i).uri?.let { result.add(it) }
            }
        }
        return result.toList()
    }

    companion object {
        const val EXTRA_PEER_ID = "dev.pxr0.fto.extra.PEER_ID"
        const val EXTRA_PEER_NAME = "dev.pxr0.fto.extra.PEER_NAME"
    }
}
