package dev.pxr0.fto.p2p

import android.Manifest
import android.annotation.SuppressLint
import android.content.Context
import android.content.pm.PackageManager
import android.net.wifi.WpsInfo
import android.net.wifi.p2p.WifiP2pConfig
import android.net.wifi.p2p.WifiP2pManager
import android.os.Build
import android.os.Looper
import android.util.Log
import androidx.core.content.ContextCompat

class WifiDirectManager(
    private val context: Context,
    private val onEndpointReady: (ip: String, port: Int) -> Unit,
    private val onNetworkChanged: () -> Unit
) {
    private val manager: WifiP2pManager? =
        context.getSystemService(Context.WIFI_P2P_SERVICE) as? WifiP2pManager
    private var channel: WifiP2pManager.Channel? = null

    fun hasPermissions(): Boolean = requiredPermissions().all { perm ->
        ContextCompat.checkSelfPermission(context, perm) == PackageManager.PERMISSION_GRANTED
    }

    private fun ensureChannel(): WifiP2pManager.Channel? {
        val m = manager ?: return null
        return channel ?: m.initialize(context, Looper.getMainLooper(), null).also { channel = it }
    }

    @SuppressLint("MissingPermission")
    fun startGroupOwner(quicPort: Int, onResult: (Boolean) -> Unit = {}) {
        val m = manager ?: run { onResult(false); return }
        val ch = ensureChannel() ?: run { onResult(false); return }
        if (!hasPermissions()) {
            Log.i(TAG, "Wi-Fi Direct permissions missing; skipping group owner")
            onResult(false)
            return
        }
        m.createGroup(ch, object : WifiP2pManager.ActionListener {
            override fun onSuccess() {
                onNetworkChanged()
                onEndpointReady(GROUP_OWNER_IP, quicPort)
                onResult(true)
            }

            override fun onFailure(reason: Int) {
                Log.w(TAG, "createGroup failed: reason=$reason")
                onResult(false)
            }
        })
    }

    @SuppressLint("MissingPermission")
    fun connectToPeer(
        deviceAddress: String,
        networkName: String? = null,
        passphrase: String? = null,
        quicPort: Int = 45872,
        onResult: (Boolean) -> Unit = {}
    ) {
        val m = manager ?: run { onResult(false); return }
        val ch = ensureChannel() ?: run { onResult(false); return }
        if (!hasPermissions()) {
            onResult(false)
            return
        }
        val config = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q &&
            !networkName.isNullOrBlank() &&
            networkName.startsWith("DIRECT-") &&
            !passphrase.isNullOrBlank() &&
            passphrase.length >= 8
        ) {
            WifiP2pConfig.Builder()
                .setNetworkName(networkName)
                .setPassphrase(passphrase)
                .build()
        } else {
            WifiP2pConfig().apply {
                this.deviceAddress = deviceAddress
                wps.setup = WpsInfo.PBC
            }
        }
        m.connect(ch, config, object : WifiP2pManager.ActionListener {
            override fun onSuccess() {
                onNetworkChanged()
                onEndpointReady(GROUP_OWNER_IP, quicPort)
                onResult(true)
            }

            override fun onFailure(reason: Int) {
                Log.w(TAG, "Wi-Fi Direct connect failed: reason=$reason")
                onResult(false)
            }
        })
    }

    @SuppressLint("MissingPermission")
    fun teardownGroup() {
        val m = manager ?: return
        val ch = channel ?: return
        if (!hasPermissions()) return
        runCatching {
            m.removeGroup(ch, object : WifiP2pManager.ActionListener {
                override fun onSuccess() {
                    onNetworkChanged()
                }

                override fun onFailure(reason: Int) {
                    Log.w(TAG, "removeGroup failed: reason=$reason")
                }
            })
        }
    }

    companion object {
        private const val TAG = "WifiDirectManager"
        const val GROUP_OWNER_IP = "192.168.49.1"

        fun requiredPermissions(): Array<String> = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            arrayOf(Manifest.permission.NEARBY_WIFI_DEVICES)
        } else {
            arrayOf(Manifest.permission.ACCESS_FINE_LOCATION)
        }
    }
}
