package dev.pxr0.fto.push

import android.content.Context

object PlatformPush {
    fun tryRegisterFcm(
        context: Context,
        onSuccess: (token: String) -> Unit,
        onUnavailable: (reason: String) -> Unit
    ) {
        onUnavailable("FOSS build")
    }
}
