package dev.pxr0.fto.update

import android.content.Context
import java.io.File

object AppUpdater {
    suspend fun checkForUpdate(currentVersion: String): UpdateState = UpdateState.UpToDate

    suspend fun downloadApk(
        context: Context,
        release: ReleaseInfo,
        currentVersion: String,
        onProgress: (Float) -> Unit
    ): Result<File> = Result.failure(UnsupportedOperationException("Updates are managed by Google Play"))

    fun installApk(context: Context, apkFile: File): Boolean = false
}
