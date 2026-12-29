package dev.pxr0.fto.ble

import android.Manifest
import android.annotation.SuppressLint
import android.bluetooth.BluetoothManager
import android.bluetooth.le.AdvertiseCallback
import android.bluetooth.le.AdvertiseData
import android.bluetooth.le.AdvertiseSettings
import android.bluetooth.le.BluetoothLeAdvertiser
import android.bluetooth.le.BluetoothLeScanner
import android.bluetooth.le.ScanCallback
import android.bluetooth.le.ScanFilter
import android.bluetooth.le.ScanResult
import android.bluetooth.le.ScanSettings
import android.content.Context
import android.content.pm.PackageManager
import android.os.Build
import android.os.ParcelUuid
import android.util.Log
import androidx.core.content.ContextCompat
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import java.util.UUID

class BleProximityManager(
    private val context: Context,
    private val beaconHexProvider: () -> String,
    private val beaconMatcher: (String) -> String,
    private val onPeerMatched: (String) -> Unit
) {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.Default)
    private var rotateJob: Job? = null
    private var advertiser: BluetoothLeAdvertiser? = null
    private var scanner: BluetoothLeScanner? = null
    @Volatile
    private var running = false

    private val advertiseCallback = object : AdvertiseCallback() {
        override fun onStartFailure(errorCode: Int) {
            Log.w(TAG, "BLE advertise failed: code=$errorCode")
        }
    }

    private val scanCallback = object : ScanCallback() {
        override fun onScanResult(callbackType: Int, result: ScanResult?) {
            val data = result?.scanRecord?.getServiceData(SERVICE_UUID) ?: return
            if (data.size < 8) return
            val hexToken = data.take(8).joinToString("") { "%02x".format(it) }
            val matchedFp = runCatching { beaconMatcher(hexToken) }.getOrNull().orEmpty()
            if (matchedFp.isNotBlank()) {
                onPeerMatched(matchedFp)
            }
        }

        override fun onScanFailed(errorCode: Int) {
            Log.w(TAG, "BLE scan failed: code=$errorCode")
        }
    }

    fun hasPermissions(): Boolean = requiredPermissions().all { perm ->
        ContextCompat.checkSelfPermission(context, perm) == PackageManager.PERMISSION_GRANTED
    }

    @SuppressLint("MissingPermission")
    fun start() {
        if (running) return
        if (!hasPermissions()) {
            Log.i(TAG, "BLE permissions not granted; skipping start")
            return
        }
        val bm = context.getSystemService(Context.BLUETOOTH_SERVICE) as? BluetoothManager ?: return
        val adapter = bm.adapter ?: return
        if (!adapter.isEnabled) {
            Log.i(TAG, "Bluetooth disabled; skipping BLE proximity")
            return
        }
        advertiser = adapter.bluetoothLeAdvertiser
        scanner = adapter.bluetoothLeScanner
        running = true

        rotateJob = scope.launch {
            while (isActive && running) {
                restartAdvertise()
                delay(ROTATION_MS)
            }
        }

        runCatching {
            val filter = ScanFilter.Builder().setServiceUuid(SERVICE_UUID).build()
            val settings = ScanSettings.Builder()
                .setScanMode(ScanSettings.SCAN_MODE_LOW_POWER)
                .build()
            scanner?.startScan(listOf(filter), settings, scanCallback)
        }.onFailure {
            Log.w(TAG, "Failed to start BLE scan", it)
        }
    }

    @SuppressLint("MissingPermission")
    private fun restartAdvertise() {
        val adv = advertiser ?: return
        if (!hasPermissions()) return
        runCatching { adv.stopAdvertising(advertiseCallback) }
        val hex = runCatching { beaconHexProvider() }.getOrNull().orEmpty()
        val token = hexToBytes(hex)
        if (token.size != 8) return
        val settings = AdvertiseSettings.Builder()
            .setAdvertiseMode(AdvertiseSettings.ADVERTISE_MODE_LOW_POWER)
            .setTxPowerLevel(AdvertiseSettings.ADVERTISE_TX_POWER_LOW)
            .setConnectable(true)
            .build()
        val data = AdvertiseData.Builder()
            .setIncludeDeviceName(false)
            .addServiceUuid(SERVICE_UUID)
            .addServiceData(SERVICE_UUID, token)
            .build()
        runCatching {
            adv.startAdvertising(settings, data, advertiseCallback)
        }.onFailure {
            Log.w(TAG, "Failed to start BLE advertising", it)
        }
    }

    @SuppressLint("MissingPermission")
    fun stop() {
        running = false
        rotateJob?.cancel()
        rotateJob = null
        if (hasPermissions()) {
            runCatching { advertiser?.stopAdvertising(advertiseCallback) }
            runCatching { scanner?.stopScan(scanCallback) }
        }
        advertiser = null
        scanner = null
    }

    private fun hexToBytes(hex: String): ByteArray {
        val clean = hex.trim()
        if (clean.length != 16) return ByteArray(0)
        return ByteArray(8) { i ->
            clean.substring(i * 2, i * 2 + 2).toInt(16).toByte()
        }
    }

    companion object {
        private const val TAG = "BleProximityManager"
        private const val ROTATION_MS = 15 * 60 * 1000L
        val SERVICE_UUID: ParcelUuid = ParcelUuid(UUID.fromString("0000f700-0000-1000-8000-00805f9b34fb"))

        fun requiredPermissions(): Array<String> = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            arrayOf(
                Manifest.permission.BLUETOOTH_ADVERTISE,
                Manifest.permission.BLUETOOTH_SCAN,
                Manifest.permission.BLUETOOTH_CONNECT
            )
        } else {
            arrayOf(Manifest.permission.ACCESS_FINE_LOCATION)
        }
    }
}
