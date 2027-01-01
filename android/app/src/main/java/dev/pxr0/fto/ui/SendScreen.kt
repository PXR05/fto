package dev.pxr0.fto.ui

import android.content.Intent
import android.net.Uri
import androidx.compose.animation.AnimatedContent
import androidx.compose.animation.SizeTransform
import androidx.compose.animation.core.FastOutSlowInEasing
import androidx.compose.animation.core.tween
import androidx.compose.animation.fadeIn
import androidx.compose.animation.fadeOut
import androidx.compose.animation.scaleIn
import androidx.compose.animation.togetherWith
import androidx.compose.foundation.background
import androidx.compose.foundation.border
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.defaultMinSize
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.navigationBarsPadding
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.material3.Icon
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.hapticfeedback.HapticFeedbackType
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalHapticFeedback
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.pxr0.fto.data.OneOffSessionState
import dev.pxr0.fto.data.PeerItem
import dev.pxr0.fto.data.SelectedFile
import dev.pxr0.fto.data.TransferProgress
import kotlinx.coroutines.flow.StateFlow
import dev.pxr0.fto.data.formatBytes
import dev.pxr0.fto.ui.components.FtoDangerButton
import dev.pxr0.fto.ui.components.FtoDivider
import dev.pxr0.fto.ui.components.FtoOnlineDot
import dev.pxr0.fto.ui.components.FtoPrimaryButton
import dev.pxr0.fto.ui.components.FtoProgressBar
import dev.pxr0.fto.ui.components.FtoSecondaryButton
import dev.pxr0.fto.ui.components.FtoSwitch
import dev.pxr0.fto.ui.components.MonochromeQrBox
import dev.pxr0.fto.ui.components.TransferProgressRow
import dev.pxr0.fto.ui.theme.FontMono
import dev.pxr0.fto.ui.theme.MonoCodeTracking
import dev.pxr0.fto.ui.theme.MonoTracking
import dev.pxr0.fto.ui.theme.FontSatoshi
import dev.pxr0.fto.ui.theme.FtoColors
import dev.pxr0.fto.ui.theme.FtoIcons
import dev.pxr0.fto.util.copyText

private enum class SendViewMode { EMPTY, ACTIVE, CODE }

private val CODE_ACTIVE_STATES = setOf("handshaking", "transferring", "verifying", "completed")
private val INDETERMINATE_TX_STATES = setOf("connecting", "handshaking", "waiting_for_peer", "verifying")
private val PeerRowShape = RoundedCornerShape(12.dp)

private sealed interface SendQueueEntry {
    val key: String
    data class FileEntry(val file: SelectedFile) : SendQueueEntry {
        override val key: String get() = "f:${file.uri}"
    }
    data class FolderEntry(
        val folderName: String,
        val fileCount: Int,
        val totalSize: Long
    ) : SendQueueEntry {
        override val key: String get() = "d:$folderName"
    }
}

@Composable
fun SendScreen(
    selectedFiles: List<SelectedFile>,
    peers: List<PeerItem>,
    oneOffSession: OneOffSessionState?,
    oneOffLoading: Boolean,
    sendingToPeer: Boolean,
    outboundTransfers: List<TransferProgress>,
    transferFlowProvider: (String) -> StateFlow<TransferProgress>? = { null },
    isActiveTabProvider: () -> Boolean = { true },
    onLaunchFilePicker: () -> Unit,
    onLaunchFolderPicker: () -> Unit,
    onRemoveFile: (Uri) -> Unit,
    onRemoveFolder: (String) -> Unit,
    onClearFiles: () -> Unit,
    onSendToPeer: (String, Boolean) -> Unit,
    onHostOneOff: (Boolean) -> Unit,
    onCancelOneOff: () -> Unit,
    onCancelTransfer: (String) -> Unit,
    onHostWebShare: () -> Unit = {}
) {
    val context = LocalContext.current
    var compress by remember { mutableStateOf(false) }
    var selectedPeerId by remember { mutableStateOf<String?>(null) }

    val totalBytes = remember(selectedFiles) { selectedFiles.sumOf { it.size.coerceAtLeast(0L) } }
    val queueEntries = remember(selectedFiles) {
        val out = ArrayList<SendQueueEntry>()
        val folderIndex = LinkedHashMap<String, Int>()
        val folderCounts = HashMap<String, Int>()
        val folderSizes = HashMap<String, Long>()
        for (f in selectedFiles) {
            val dir = f.folderName
            if (dir != null) {
                val prev = folderIndex[dir]
                val count = (folderCounts[dir] ?: 0) + 1
                val sz = (folderSizes[dir] ?: 0L) + f.size.coerceAtLeast(0L)
                folderCounts[dir] = count
                folderSizes[dir] = sz
                val entry = SendQueueEntry.FolderEntry(dir, count, sz)
                if (prev == null) {
                    folderIndex[dir] = out.size
                    out.add(entry)
                } else {
                    out[prev] = entry
                }
            } else {
                out.add(SendQueueEntry.FileEntry(f))
            }
        }
        out
    }
    val mode = when {
        oneOffSession != null || oneOffLoading -> SendViewMode.CODE
        selectedFiles.isEmpty() && outboundTransfers.isEmpty() -> SendViewMode.EMPTY
        else -> SendViewMode.ACTIVE
    }

    AnimatedContent(
        targetState = mode,
        transitionSpec = {
            (fadeIn(tween(220, easing = FastOutSlowInEasing)) +
                scaleIn(tween(220, easing = FastOutSlowInEasing), initialScale = 0.98f) togetherWith
                fadeOut(tween(140)))
                .using(SizeTransform(clip = false))
        },
        label = "sendMode"
    ) { state ->
        when (state) {
            SendViewMode.CODE -> {
                val session = oneOffSession
                val isWebMode = session?.ticket?.startsWith("https://") == true
                Column(
                    modifier = Modifier
                        .fillMaxSize()
                        .navigationBarsPadding()
                        .padding(start = 20.dp, end = 20.dp, top = 24.dp, bottom = 92.dp),
                    horizontalAlignment = Alignment.CenterHorizontally
                ) {
                    val activeTx = session?.let { active ->
                        outboundTransfers.firstOrNull {
                            it.id == active.transferId && it.state in CODE_ACTIVE_STATES
                        }
                    }
                    val codePhase = when {
                        activeTx != null -> 2
                        session != null -> 1
                        else -> 0
                    }
                    if (activeTx == null) {
                        Row(
                            modifier = Modifier
                                .fillMaxWidth()
                                .clip(RoundedCornerShape(12.dp))
                                .background(FtoColors.Surface)
                                .border(1.dp, FtoColors.Line, RoundedCornerShape(12.dp))
                                .padding(4.dp),
                            horizontalArrangement = Arrangement.spacedBy(4.dp)
                        ) {
                            listOf(false to "Code", true to "Web link").forEach { (webOption, label) ->
                                val selected = isWebMode == webOption
                                Box(
                                    modifier = Modifier
                                        .weight(1f)
                                        .clip(RoundedCornerShape(8.dp))
                                        .background(if (selected) FtoColors.Accent.copy(alpha = 0.14f) else FtoColors.Surface)
                                        .border(
                                            1.dp,
                                            if (selected) FtoColors.Accent else FtoColors.Surface,
                                            RoundedCornerShape(8.dp)
                                        )
                                        .clickable(enabled = !selected) {
                                            if (webOption) {
                                                onHostWebShare()
                                            } else {
                                                onHostOneOff(compress)
                                            }
                                        }
                                        .padding(vertical = 10.dp),
                                    contentAlignment = Alignment.Center
                                ) {
                                    Text(
                                        text = label,
                                        fontFamily = FontSatoshi,
                                        fontWeight = if (selected) FontWeight.Bold else FontWeight.Medium,
                                        fontSize = 13.sp,
                                        color = if (selected) FtoColors.Accent else FtoColors.Muted,
                                        maxLines = 1
                                    )
                                }
                            }
                        }
                        Spacer(modifier = Modifier.height(12.dp))
                    }
                    AnimatedContent(
                        targetState = codePhase,
                        modifier = Modifier
                            .fillMaxWidth()
                            .weight(1f),
                        transitionSpec = {
                            (fadeIn(tween(220, easing = FastOutSlowInEasing)) +
                                scaleIn(tween(220, easing = FastOutSlowInEasing), initialScale = 0.95f) togetherWith
                                fadeOut(tween(140)))
                                .using(SizeTransform(clip = false))
                        },
                        label = "codePhase"
                    ) { phase ->
                        Column(
                            modifier = Modifier.fillMaxSize(),
                            horizontalAlignment = Alignment.CenterHorizontally,
                            verticalArrangement = Arrangement.Center
                        ) {
                            when (phase) {
                                0 -> {
                                    FtoProgressBar(
                                        progress = -1f,
                                        modifier = Modifier.width(180.dp)
                                    )
                                    Spacer(modifier = Modifier.height(16.dp))
                                    Text(
                                        text = "Creating transfer code...",
                                        fontFamily = FontSatoshi,
                                        fontSize = 15.sp,
                                        color = FtoColors.Muted
                                    )
                                }
                                1 -> if (session != null) {
                                    MonochromeQrBox(payload = session.qrPayload, size = 248.dp)
                                    Spacer(modifier = Modifier.height(24.dp))
                                    Text(
                                        text = session.code,
                                        fontFamily = FontMono,
                                        fontWeight = FontWeight.Bold,
                                        fontSize = 34.sp,
                                        letterSpacing = MonoCodeTracking,
                                        color = FtoColors.Accent
                                    )
                                    if (isWebMode) {
                                        Spacer(modifier = Modifier.height(8.dp))
                                        Text(
                                            text = "Open in browser",
                                            fontFamily = FontSatoshi,
                                            fontSize = 13.sp,
                                            color = FtoColors.Muted
                                        )
                                    }
                                }
                                else -> if (activeTx != null) {
                                    val txProgress = when {
                                        activeTx.totalBytes > 0L -> activeTx.fraction
                                        activeTx.state in INDETERMINATE_TX_STATES -> -1f
                                        else -> 0f
                                    }
                                    val pctText = if (activeTx.totalBytes > 0L) {
                                        "${(activeTx.fraction * 100f).toInt().coerceIn(0, 100)}%"
                                    } else {
                                        activeTx.state.replace('_', ' ').replaceFirstChar { it.uppercase() }
                                    }
                                    val detailText = buildString {
                                        if (activeTx.peerName.isNotEmpty()) append("${activeTx.peerName} · ")
                                        append(formatBytes(activeTx.bytesTransferred))
                                        if (activeTx.totalBytes > 0L) append(" / ${formatBytes(activeTx.totalBytes)}")
                                    }
                                    Column(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .clip(RoundedCornerShape(16.dp))
                                            .background(FtoColors.Surface)
                                            .border(1.dp, FtoColors.Line, RoundedCornerShape(16.dp))
                                            .padding(20.dp),
                                        verticalArrangement = Arrangement.spacedBy(12.dp)
                                    ) {
                                        Row(
                                            modifier = Modifier.fillMaxWidth(),
                                            horizontalArrangement = Arrangement.SpaceBetween,
                                            verticalAlignment = Alignment.CenterVertically
                                        ) {
                                            Text(
                                                text = activeTx.fileName.ifBlank { "Sending" },
                                                fontFamily = FontSatoshi,
                                                fontWeight = FontWeight.Bold,
                                                fontSize = 16.sp,
                                                color = FtoColors.Ink,
                                                maxLines = 1,
                                                overflow = TextOverflow.Ellipsis,
                                                modifier = Modifier.weight(1f)
                                            )
                                            Spacer(modifier = Modifier.width(12.dp))
                                            Text(
                                                text = pctText,
                                                fontFamily = FontMono,
                                                fontWeight = FontWeight.Bold,
                                                fontSize = 13.sp,
                                                letterSpacing = MonoTracking,
                                                color = if (activeTx.state == "completed") FtoColors.Good else FtoColors.Accent
                                            )
                                        }
                                        FtoProgressBar(
                                            progress = if (activeTx.state == "completed") 1f else txProgress,
                                            height = 6.dp,
                                            color = if (activeTx.state == "completed") FtoColors.Good else FtoColors.Accent
                                        )
                                        Text(
                                            text = if (activeTx.error.isNotEmpty()) activeTx.error else detailText,
                                            fontFamily = FontMono,
                                            fontSize = 12.sp,
                                            letterSpacing = MonoTracking,
                                            color = if (activeTx.error.isNotEmpty()) FtoColors.Danger else FtoColors.Muted,
                                            maxLines = 1,
                                            overflow = TextOverflow.Ellipsis
                                        )
                                    }
                                }
                            }
                        }
                    }

                    Row(
                        modifier = Modifier.fillMaxWidth(),
                        horizontalArrangement = Arrangement.spacedBy(10.dp)
                    ) {
                        when {
                            activeTx != null && activeTx.state == "completed" -> {
                                FtoPrimaryButton(
                                    text = "Done",
                                    onClick = onCancelOneOff,
                                    modifier = Modifier.fillMaxWidth(),
                                    height = 52.dp
                                )
                            }
                            activeTx != null -> {
                                FtoDangerButton(
                                    text = "Cancel transfer",
                                    onClick = {
                                        onCancelTransfer(activeTx.id)
                                        onCancelOneOff()
                                    },
                                    modifier = Modifier.fillMaxWidth(),
                                    height = 52.dp
                                )
                            }
                            session != null -> {
                                FtoSecondaryButton(
                                    text = if (isWebMode) "Copy link" else "Copy code",
                                    icon = FtoIcons.Copy,
                                    onClick = {
                                        if (isWebMode) {
                                            context.copyText("FTO web link", session.ticket)
                                        } else {
                                            context.copyText("FTO code", session.code)
                                        }
                                    },
                                    modifier = Modifier.weight(1f)
                                )
                                if (isWebMode) {
                                    FtoSecondaryButton(
                                        text = "Share",
                                        icon = FtoIcons.Send,
                                        onClick = {
                                            runCatching {
                                                val send = Intent(Intent.ACTION_SEND).apply {
                                                    type = "text/plain"
                                                    putExtra(Intent.EXTRA_TEXT, session.ticket)
                                                }
                                                context.startActivity(Intent.createChooser(send, "Share link"))
                                            }
                                        },
                                        height = 52.dp
                                    )
                                }
                                FtoDangerButton(
                                    text = "Cancel",
                                    onClick = onCancelOneOff,
                                    height = 52.dp
                                )
                            }
                            else -> {
                                FtoDangerButton(
                                    text = "Cancel",
                                    onClick = onCancelOneOff,
                                    modifier = Modifier.fillMaxWidth(),
                                    height = 52.dp
                                )
                            }
                        }
                    }
                }
            }

            SendViewMode.EMPTY -> {
                val heroTop = (LocalConfiguration.current.screenHeightDp * 0.26f).dp
                Box(
                    modifier = Modifier
                        .fillMaxSize()
                        .navigationBarsPadding()
                        .padding(start = 20.dp, end = 20.dp, bottom = 92.dp)
                ) {
                    Column(
                        modifier = Modifier
                            .align(Alignment.TopCenter)
                            .padding(top = heroTop),
                        horizontalAlignment = Alignment.CenterHorizontally
                    ) {
                        Icon(
                            imageVector = FtoIcons.Send,
                            contentDescription = null,
                            tint = FtoColors.Ink,
                            modifier = Modifier.size(48.dp)
                        )
                        Spacer(modifier = Modifier.height(16.dp))
                        Text(
                            text = "Send",
                            fontFamily = FontSatoshi,
                            fontWeight = FontWeight.Bold,
                            fontSize = 30.sp,
                            letterSpacing = (-0.8).sp,
                            color = FtoColors.Ink
                        )
                    }

                    Column(
                        modifier = Modifier
                            .align(Alignment.BottomCenter)
                            .fillMaxWidth()
                    ) {
                        FtoSecondaryButton(
                            text = "Pick folder",
                            icon = FtoIcons.Folder,
                            onClick = onLaunchFolderPicker,
                            modifier = Modifier.fillMaxWidth()
                        )
                        Spacer(modifier = Modifier.height(10.dp))
                        FtoPrimaryButton(
                            text = "Pick files",
                            icon = FtoIcons.File,
                            onClick = onLaunchFilePicker,
                            modifier = Modifier.fillMaxWidth()
                        )
                    }
                }
            }

            SendViewMode.ACTIVE -> {
                val trustedPeers = remember(peers) { peers.filter { it.trusted } }
                val activeTarget = trustedPeers.firstOrNull { it.id == selectedPeerId } ?: trustedPeers.firstOrNull()

                Column(
                    modifier = Modifier
                        .fillMaxSize()
                        .navigationBarsPadding()
                        .padding(bottom = 76.dp)
                ) {
                    LazyColumn(
                        modifier = Modifier
                            .fillMaxWidth()
                            .weight(1f),
                        contentPadding = PaddingValues(start = 20.dp, end = 20.dp, top = 16.dp, bottom = 16.dp)
                    ) {
                        item {
                            Row(
                                modifier = Modifier.fillMaxWidth(),
                                horizontalArrangement = Arrangement.SpaceBetween,
                                verticalAlignment = Alignment.CenterVertically
                            ) {
                                Column(modifier = Modifier.weight(1f)) {
                                    Text(
                                        text = if (selectedFiles.isEmpty()) "Sent" else "${queueEntries.size} selected",
                                        fontFamily = FontSatoshi,
                                        fontWeight = FontWeight.Bold,
                                        fontSize = 24.sp,
                                        letterSpacing = (-0.5).sp,
                                        color = FtoColors.Ink
                                    )
                                    if (selectedFiles.isNotEmpty()) {
                                        val summary = if (queueEntries.size != selectedFiles.size) {
                                            "${selectedFiles.size} files · ${formatBytes(totalBytes)}"
                                        } else {
                                            formatBytes(totalBytes)
                                        }
                                        Text(
                                            text = summary,
                                            fontFamily = FontMono,
                                            fontSize = 12.sp,
                                            letterSpacing = MonoTracking,
                                            color = FtoColors.Muted
                                        )
                                    }
                                }
                                if (selectedFiles.isNotEmpty()) {
                                    Text(
                                        text = "Clear",
                                        fontFamily = FontSatoshi,
                                        fontSize = 14.sp,
                                        color = FtoColors.Muted,
                                        modifier = Modifier
                                            .clip(RoundedCornerShape(8.dp))
                                            .clickable { onClearFiles() }
                                            .padding(horizontal = 10.dp, vertical = 6.dp)
                                    )
                                }
                            }
                            Spacer(modifier = Modifier.height(12.dp))
                            FtoDivider()
                        }

                        if (queueEntries.isNotEmpty()) {
                            items(
                                items = queueEntries,
                                key = { it.key },
                                contentType = { if (it is SendQueueEntry.FolderEntry) "folder" else "file" }
                            ) { entry ->
                                val itemMod = Modifier
                                when (entry) {
                                    is SendQueueEntry.FolderEntry -> {
                                        val meta = remember(entry.fileCount, entry.totalSize) {
                                            val unit = if (entry.fileCount == 1) "file" else "files"
                                            "${entry.fileCount} $unit · ${formatBytes(entry.totalSize)}"
                                        }
                                        val onRemove = remember(entry.folderName, onRemoveFolder) {
                                            { onRemoveFolder(entry.folderName) }
                                        }
                                        FolderQueueRow(
                                            folderName = entry.folderName,
                                            metaLabel = meta,
                                            onRemove = onRemove,
                                            modifier = itemMod
                                        )
                                    }
                                    is SendQueueEntry.FileEntry -> {
                                        val file = entry.file
                                        val sizeLabel = remember(file.size) {
                                            if (file.size >= 0L) formatBytes(file.size) else ""
                                        }
                                        val onRemove = remember(file.uri, onRemoveFile) {
                                            { onRemoveFile(file.uri) }
                                        }
                                        FileQueueRow(
                                            relPath = file.relPath,
                                            sizeLabel = sizeLabel,
                                            onRemove = onRemove,
                                            modifier = itemMod
                                        )
                                    }
                                }
                            }

                            if (selectedFiles.size > 1) {
                                item {
                                    Row(
                                        modifier = Modifier
                                            .fillMaxWidth()
                                            .padding(vertical = 8.dp),
                                        horizontalArrangement = Arrangement.SpaceBetween,
                                        verticalAlignment = Alignment.CenterVertically
                                    ) {
                                        Text(
                                            text = "Compress archive",
                                            fontFamily = FontSatoshi,
                                            fontSize = 15.sp,
                                            color = FtoColors.Muted
                                        )
                                        FtoSwitch(checked = compress, onCheckedChange = { compress = it })
                                    }
                                    FtoDivider()
                                }
                            }
                        }

                        if (selectedFiles.isNotEmpty() && trustedPeers.isNotEmpty()) {
                            item {
                                Spacer(modifier = Modifier.height(16.dp))
                                Text(
                                    text = "Send to peer",
                                    fontFamily = FontSatoshi,
                                    fontWeight = FontWeight.Medium,
                                    fontSize = 13.sp,
                                    color = FtoColors.Muted
                                )
                                Spacer(modifier = Modifier.height(8.dp))
                            }
                            items(
                                items = trustedPeers,
                                key = { it.id.ifBlank { it.fingerprint } },
                                contentType = { "peer" }
                            ) { peer ->
                                val picked = activeTarget?.id == peer.id
                                val statusLabel = if (peer.online) peer.source.ifBlank { "Online" } else "Offline"
                                val onSelect = remember(peer.id) { { selectedPeerId = peer.id } }
                                SendPeerRow(
                                    name = peer.name,
                                    online = peer.online,
                                    statusLabel = statusLabel,
                                    picked = picked,
                                    onSelect = onSelect
                                )
                            }
                        }

                        if (outboundTransfers.isNotEmpty()) {
                            if (selectedFiles.isNotEmpty()) {
                                item {
                                    Spacer(modifier = Modifier.height(16.dp))
                                    Text(
                                        text = "Sent",
                                        fontFamily = FontSatoshi,
                                        fontWeight = FontWeight.Medium,
                                        fontSize = 13.sp,
                                        color = FtoColors.Muted
                                    )
                                    Spacer(modifier = Modifier.height(4.dp))
                                }
                            }
                            items(outboundTransfers, key = { it.id }, contentType = { "tx" }) { tx ->
                                val flow = remember(tx.id, transferFlowProvider) { transferFlowProvider(tx.id) }
                                Column(modifier = Modifier.fillMaxWidth()) {
                                    TransferProgressRow(
                                        transfer = tx,
                                        onCancel = onCancelTransfer,
                                        liveFlow = flow,
                                        collectLiveProvider = isActiveTabProvider
                                    )
                                    FtoDivider()
                                }
                            }
                        }
                    }

                    AnimatedContent(
                        targetState = selectedFiles.isEmpty(),
                        modifier = Modifier
                            .fillMaxWidth()
                            .padding(horizontal = 20.dp, vertical = 10.dp),
                        transitionSpec = {
                            fadeIn(tween(140, easing = FastOutSlowInEasing)) togetherWith
                                fadeOut(tween(100, easing = FastOutSlowInEasing))
                        },
                        label = "sendBottom"
                    ) { emptyQueue ->
                        Column(
                            modifier = Modifier.fillMaxWidth(),
                            verticalArrangement = Arrangement.spacedBy(10.dp)
                        ) {
                            if (emptyQueue) {
                                FtoSecondaryButton(
                                    text = "Pick folder",
                                    icon = FtoIcons.Folder,
                                    onClick = onLaunchFolderPicker,
                                    modifier = Modifier.fillMaxWidth()
                                )
                                FtoPrimaryButton(
                                    text = "Pick files",
                                    icon = FtoIcons.File,
                                    onClick = onLaunchFilePicker,
                                    modifier = Modifier.fillMaxWidth()
                                )
                            } else {
                                AnimatedContent(
                                    targetState = sendingToPeer,
                                    modifier = Modifier
                                        .fillMaxWidth()
                                        .height(44.dp),
                                    transitionSpec = {
                                        fadeIn(tween(130, easing = FastOutSlowInEasing)) togetherWith
                                            fadeOut(tween(90, easing = FastOutSlowInEasing))
                                    },
                                    label = "sendSecondarySlot"
                                ) { isSending ->
                                    if (isSending) {
                                        Column(
                                            modifier = Modifier.fillMaxSize(),
                                            verticalArrangement = Arrangement.Center
                                        ) {
                                            Text(
                                                text = "Connecting...",
                                                fontFamily = FontMono,
                                                fontSize = 11.sp,
                                                letterSpacing = MonoTracking,
                                                color = FtoColors.Muted
                                            )
                                            Spacer(modifier = Modifier.height(6.dp))
                                            FtoProgressBar(progress = -1f, height = 4.dp)
                                        }
                                    } else {
                                        Row(
                                            modifier = Modifier.fillMaxWidth(),
                                            horizontalArrangement = Arrangement.spacedBy(8.dp)
                                        ) {
                                            FtoSecondaryButton(
                                                text = "Add files",
                                                onClick = onLaunchFilePicker,
                                                modifier = Modifier.weight(1f),
                                                height = 44.dp
                                            )
                                            FtoSecondaryButton(
                                                text = "Folder",
                                                onClick = onLaunchFolderPicker,
                                                modifier = Modifier.weight(1f),
                                                height = 44.dp
                                            )
                                        }
                                    }
                                }
                                AnimatedContent(
                                    targetState = Triple(activeTarget?.id, activeTarget?.name, sendingToPeer),
                                    transitionSpec = {
                                        fadeIn(tween(130, easing = FastOutSlowInEasing)) togetherWith
                                            fadeOut(tween(90, easing = FastOutSlowInEasing))
                                    },
                                    label = "sendCtaRow"
                                ) { (targetId, targetName, isSending) ->
                                    Row(
                                        modifier = Modifier.fillMaxWidth(),
                                        horizontalArrangement = Arrangement.spacedBy(8.dp)
                                    ) {
                                        if (targetId != null && targetName != null) {
                                            FtoPrimaryButton(
                                                text = if (isSending) "Sending..." else "Send to $targetName",
                                                icon = if (isSending) null else FtoIcons.Send,
                                                onClick = { onSendToPeer(targetId.ifBlank { targetName }, compress) },
                                                enabled = !isSending,
                                                modifier = Modifier.weight(1f)
                                            )
                                            FtoSecondaryButton(
                                                text = "Code",
                                                icon = FtoIcons.Qr,
                                                onClick = { onHostOneOff(compress) },
                                                enabled = !isSending
                                            )
                                        } else {
                                            FtoPrimaryButton(
                                                text = "Get code",
                                                icon = FtoIcons.Qr,
                                                onClick = { onHostOneOff(compress) },
                                                modifier = Modifier.weight(1f)
                                            )
                                        }
                                    }
                                }
                            }
                        }
                    }
                }
            }
        }
    }
}

@Composable
private fun FileQueueRow(
    relPath: String,
    sizeLabel: String,
    onRemove: () -> Unit,
    modifier: Modifier = Modifier
) {
    Column(modifier = modifier.fillMaxWidth()) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically
        ) {
            Column(modifier = Modifier.weight(1f)) {
                Text(
                    text = relPath,
                    fontFamily = FontSatoshi,
                    fontSize = 15.sp,
                    color = FtoColors.Ink,
                    maxLines = 1,
                    overflow = TextOverflow.Ellipsis
                )
                if (sizeLabel.isNotEmpty()) {
                    Text(
                        text = sizeLabel,
                        fontFamily = FontMono,
                        fontSize = 12.sp,
                        letterSpacing = MonoTracking,
                        color = FtoColors.Dim
                    )
                }
            }
            Box(
                modifier = Modifier
                    .size(36.dp)
                    .clip(CircleShape)
                    .clickable(onClick = onRemove),
                contentAlignment = Alignment.Center
            ) {
                Icon(
                    imageVector = FtoIcons.Close,
                    contentDescription = "Remove",
                    tint = FtoColors.Muted,
                    modifier = Modifier.size(16.dp)
                )
            }
        }
        FtoDivider()
    }
}

@Composable
private fun SendPeerRow(
    name: String,
    online: Boolean,
    statusLabel: String,
    picked: Boolean,
    onSelect: () -> Unit,
    modifier: Modifier = Modifier
) {
    val haptics = LocalHapticFeedback.current
    val bg = if (picked) FtoColors.Surface2 else FtoColors.Bg
    val borderColor = if (picked) FtoColors.Accent.copy(alpha = 0.65f) else FtoColors.Line

    Row(
        modifier = modifier
            .fillMaxWidth()
            .padding(vertical = 3.dp)
            .background(bg, PeerRowShape)
            .border(1.dp, borderColor, PeerRowShape)
            .clickable(
                onClick = {
                    haptics.performHapticFeedback(HapticFeedbackType.TextHandleMove)
                    onSelect()
                }
            )
            .defaultMinSize(minHeight = 48.dp)
            .padding(horizontal = 12.dp, vertical = 9.dp),
        verticalAlignment = Alignment.CenterVertically,
        horizontalArrangement = Arrangement.SpaceBetween
    ) {
        Row(
            modifier = Modifier.weight(1f),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(8.dp)
        ) {
            FtoOnlineDot(online = online, dotSize = 6.dp)
            Text(
                text = name,
                fontFamily = FontSatoshi,
                fontWeight = if (picked) FontWeight.Bold else FontWeight.Medium,
                fontSize = 15.sp,
                color = FtoColors.Ink,
                maxLines = 1,
                overflow = TextOverflow.Ellipsis
            )
        }
        Text(
            text = statusLabel,
            fontFamily = FontMono,
            fontSize = 11.sp,
            letterSpacing = MonoTracking,
            color = if (picked) FtoColors.Muted else FtoColors.Dim
        )
    }
}

@Composable
private fun FolderQueueRow(
    folderName: String,
    metaLabel: String,
    onRemove: () -> Unit,
    modifier: Modifier = Modifier
) {
    Column(modifier = modifier.fillMaxWidth()) {
        Row(
            modifier = Modifier
                .fillMaxWidth()
                .padding(vertical = 10.dp),
            verticalAlignment = Alignment.CenterVertically
        ) {
            Column(modifier = Modifier.weight(1f)) {
                Row(
                    verticalAlignment = Alignment.CenterVertically,
                    horizontalArrangement = Arrangement.spacedBy(6.dp)
                ) {
                    Icon(
                        imageVector = FtoIcons.Folder,
                        contentDescription = "Folder",
                        tint = FtoColors.Accent,
                        modifier = Modifier.size(16.dp)
                    )
                    Text(
                        text = folderName,
                        fontFamily = FontSatoshi,
                        fontWeight = FontWeight.Medium,
                        fontSize = 15.sp,
                        color = FtoColors.Ink,
                        maxLines = 1,
                        overflow = TextOverflow.Ellipsis
                    )
                }
                Text(
                    text = metaLabel,
                    fontFamily = FontMono,
                    fontSize = 12.sp,
                    letterSpacing = MonoTracking,
                    color = FtoColors.Dim
                )
            }
            Box(
                modifier = Modifier
                    .size(36.dp)
                    .clip(CircleShape)
                    .clickable(onClick = onRemove),
                contentAlignment = Alignment.Center
            ) {
                Icon(
                    imageVector = FtoIcons.Close,
                    contentDescription = "Remove folder",
                    tint = FtoColors.Muted,
                    modifier = Modifier.size(16.dp)
                )
            }
        }
        FtoDivider()
    }
}
