package dev.pxr0.fto.update

import java.io.File

data class ReleaseInfo(
    val version: String,
    val apkUrl: String,
    val fileName: String,
    val notes: String = "",
    val checksumsUrl: String? = null
)

sealed interface UpdateState {
    data object Idle : UpdateState
    data object Checking : UpdateState
    data object UpToDate : UpdateState
    data class Available(val release: ReleaseInfo) : UpdateState
    data class Downloading(val release: ReleaseInfo, val progress: Float) : UpdateState
    data class ReadyToInstall(val release: ReleaseInfo, val apkFile: File) : UpdateState
    data class Error(val message: String) : UpdateState
}
