package dev.pxr0.fto.data
import android.content.Context
import android.net.ConnectivityManager
import android.net.LinkProperties
import android.net.Network
import android.net.NetworkCapabilities
import android.net.NetworkRequest
import java.net.Inet4Address
import java.net.Inet6Address
import java.net.InetAddress
import java.util.concurrent.ConcurrentHashMap
class NetworkInfoProvider(
    context: Context,
    private val onInterfacesChanged: (String) -> Unit,
    private val onNetworkChanged: (() -> Unit)? = null
) {
    private val cm = context.getSystemService(Context.CONNECTIVITY_SERVICE) as ConnectivityManager
    private val trackedNetworks = ConcurrentHashMap.newKeySet<Network>()
    private var registered = false
    private val callback = object : ConnectivityManager.NetworkCallback() {
        override fun onAvailable(network: Network) {
            trackedNetworks.add(network)
            pushSnapshot()
            if (registered) onNetworkChanged?.invoke()
        }
        override fun onLost(network: Network) {
            trackedNetworks.remove(network)
            pushSnapshot()
            if (registered) onNetworkChanged?.invoke()
        }
        override fun onLinkPropertiesChanged(network: Network, linkProperties: LinkProperties) {
            trackedNetworks.add(network)
            pushSnapshot()
        }
        override fun onCapabilitiesChanged(network: Network, networkCapabilities: NetworkCapabilities) {
            trackedNetworks.add(network)
            pushSnapshot()
        }
    }
    fun start() {
        if (registered) return
        runCatching { cm.activeNetwork?.let { trackedNetworks.add(it) } }
        val req = NetworkRequest.Builder()
            .removeCapability(NetworkCapabilities.NET_CAPABILITY_NOT_VPN)
            .build()
        runCatching {
            cm.registerNetworkCallback(req, callback)
            registered = true
        }
        pushSnapshot()
    }
    fun stop() {
        if (!registered) return
        runCatching { cm.unregisterNetworkCallback(callback) }
        trackedNetworks.clear()
        registered = false
    }
    fun pushSnapshot() {
        val entries = collectInterfaces()
        onInterfacesChanged(FtoJson.encodeLocalInterfaces(entries))
    }
    fun collectInterfaces(): List<LocalInterfaceInfo> {
        val out = ArrayList<LocalInterfaceInfo>()
        val seen = HashSet<String>()
        val networks = trackedNetworks.toList().ifEmpty {
            listOfNotNull(runCatching { cm.activeNetwork }.getOrNull())
        }
        for (net in networks) {
            val caps = runCatching { cm.getNetworkCapabilities(net) }.getOrNull() ?: continue
            val isWifiOrEth = caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) ||
                caps.hasTransport(NetworkCapabilities.TRANSPORT_ETHERNET)
            val isVpn = caps.hasTransport(NetworkCapabilities.TRANSPORT_VPN)
            if (!isWifiOrEth && !isVpn) continue
            val lp = runCatching { cm.getLinkProperties(net) }.getOrNull() ?: continue
            val ifaceName = lp.interfaceName ?: if (isVpn) "tun0" else "wlan0"
            for (linkAddr in lp.linkAddresses) {
                val addr = linkAddr.address ?: continue
                val classified = classifyAddress(addr, ifaceName, isVpn) ?: continue
                if (seen.add(classified.ip)) {
                    out.add(classified)
                }
            }
        }
        return out
    }
    companion object {
        fun classifyAddress(addr: InetAddress, ifaceName: String, isVpn: Boolean): LocalInterfaceInfo? {
            if (addr.isLoopbackAddress || addr.isLinkLocalAddress || addr.isMulticastAddress || addr.isAnyLocalAddress) {
                return null
            }
            val rawIp = addr.hostAddress?.substringBefore('%') ?: return null
            if (addr is Inet4Address) {
                val b = addr.address
                val isP2p = isP2pIface(ifaceName) ||
                    ((b[0].toInt() and 0xFF) == 192 && (b[1].toInt() and 0xFF) == 168 && (b[2].toInt() and 0xFF) == 49)
                val isCgnat = (b[0].toInt() and 0xFF) == 100 && (b[1].toInt() and 0xFF) in 64..127
                val kind = when {
                    isP2p -> "p2p"
                    isVpn || isCgnat || isOverlayIface(ifaceName) -> "overlay_v4"
                    else -> "lan"
                }
                return LocalInterfaceInfo(ip = rawIp, kind = kind, iface = ifaceName)
            }
            if (addr is Inet6Address) {
                val firstByte = addr.address[0].toInt() and 0xFF
                val isUla = (firstByte and 0xFE) == 0xFC
                if (isUla || isVpn || isOverlayIface(ifaceName)) {
                    return LocalInterfaceInfo(ip = rawIp, kind = "overlay_v6", iface = ifaceName)
                }
            }
            return null
        }
        private fun isP2pIface(name: String): Boolean {
            val lower = name.lowercase()
            return lower.startsWith("p2p-") || lower == "p2p0" || lower.startsWith("wfd")
        }

        private fun isOverlayIface(name: String): Boolean {
            val lower = name.lowercase()
            return lower.startsWith("tun") ||
                lower.startsWith("wg") ||
                lower.startsWith("tailscale") ||
                lower.startsWith("zt") ||
                lower.startsWith("nebula")
        }
    }
}