package dev.pxr0.fto.data

import android.content.Context
import android.content.Intent
import androidx.core.app.Person
import androidx.core.content.pm.ShortcutInfoCompat
import androidx.core.content.pm.ShortcutManagerCompat
import androidx.core.graphics.drawable.IconCompat
import dev.pxr0.fto.R
import dev.pxr0.fto.ShareActivity

object DirectShareManager {
    private const val SHARE_CATEGORY = "dev.pxr0.fto.category.SHARE_TARGET"
    @Volatile
    private var lastSyncedKey: String? = null

    fun syncShortcuts(context: Context, peers: List<PeerItem>) {
        runCatching {
            val ranked = peers
                .filter { it.trusted && it.id.isNotBlank() }
                .sortedWith(
                    compareByDescending<PeerItem> { it.online }
                        .thenBy { tierRank(it.trustTier) }
                        .thenBy { it.name.lowercase() }
                )
                .take(4)

            val syncKey = ranked.joinToString("|") { "${it.id}:${it.name}:${it.trustTier}" }
            if (syncKey == lastSyncedKey) return
            lastSyncedKey = syncKey

            val shortcuts = ranked.mapIndexed { idx, peer ->
                val label = peer.name.ifBlank { shortHash(peer.fingerprint) }
                val person = Person.Builder().setName(label).setKey(peer.id).build()
                val intent = Intent(context, ShareActivity::class.java).apply {
                    action = Intent.ACTION_SEND
                    putExtra(ShareActivity.EXTRA_PEER_ID, peer.id)
                    putExtra(ShareActivity.EXTRA_PEER_NAME, label)
                }
                ShortcutInfoCompat.Builder(context, peer.id)
                    .setShortLabel(label)
                    .setLongLabel("Send to $label")
                    .setIcon(IconCompat.createWithResource(context, R.mipmap.ic_launcher))
                    .setPerson(person)
                    .setLongLived(true)
                    .setRank(idx)
                    .setCategories(setOf(SHARE_CATEGORY))
                    .setIntent(intent)
                    .build()
            }
            ShortcutManagerCompat.setDynamicShortcuts(context, shortcuts)
        }
    }

    private fun tierRank(tier: String): Int = when (tier) {
        "self" -> 0
        "trusted" -> 1
        else -> 2
    }
}
