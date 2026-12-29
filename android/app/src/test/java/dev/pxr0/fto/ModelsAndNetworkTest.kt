package dev.pxr0.fto

import dev.pxr0.fto.data.DaemonSettings
import dev.pxr0.fto.data.FtoJson
import dev.pxr0.fto.data.NetworkInfoProvider
import dev.pxr0.fto.data.SafBridge
import dev.pxr0.fto.data.formatBytes
import dev.pxr0.fto.data.formatEta
import dev.pxr0.fto.data.shortHash
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Test
import java.net.InetAddress

class ModelsAndNetworkTest {

    @Test
    fun classifyLanAndOverlayAddresses() {
        val lan = NetworkInfoProvider.classifyAddress(InetAddress.getByName("192.168.1.44"), "wlan0", false)
        assertNotNull(lan)
        assertEquals("lan", lan?.kind)
        assertEquals("192.168.1.44", lan?.ip)

        val tailscale = NetworkInfoProvider.classifyAddress(InetAddress.getByName("100.93.143.22"), "tun0", true)
        assertNotNull(tailscale)
        assertEquals("overlay_v4", tailscale?.kind)

        val ula = NetworkInfoProvider.classifyAddress(InetAddress.getByName("fd7a:115c:a1e0::1"), "tun0", true)
        assertNotNull(ula)
        assertEquals("overlay_v6", ula?.kind)

        val loopback = NetworkInfoProvider.classifyAddress(InetAddress.getByName("127.0.0.1"), "lo", false)
        assertNull(loopback)

        val p2p = NetworkInfoProvider.classifyAddress(InetAddress.getByName("192.168.49.1"), "p2p-wlan0-0", false)
        assertNotNull(p2p)
        assertEquals("p2p", p2p?.kind)

        val linkLocal = NetworkInfoProvider.classifyAddress(InetAddress.getByName("169.254.12.34"), "p2p0", false)
        assertNull(linkLocal)
    }

    @Test
    fun settingsRoundTrip() {
        val s = DaemonSettings(
            deviceName = "pixel",
            listenPort = 45872,
            lanDiscoveryPort = 45871,
            outputDir = "/tmp/stage",
            policy = "trusted",
            discoverable = false,
            enableLan = true,
            enableNatMap = false,
            enableBirthdayPunch = true,
            birthdaySockets = 64,
            signalUrl = "https://signal.fto.pxr0.dev"
        )
        val parsed = FtoJson.parseSettings(FtoJson.encodeSettings(s))
        assertEquals(s, parsed)
    }

    @Test
    fun formattersAndSanitizer() {
        assertEquals("1.5 KiB", formatBytes(1536))
        assertEquals("1m 5s", formatEta(65_000))
        assertEquals("abcdef12...89012345", shortHash("abcdef120000000089012345"))
        assertEquals("a_b_c.txt", SafBridge.sanitizeSegment("a/b\\c.txt"))
        assertEquals("file", SafBridge.sanitizeSegment(".."))
    }
}
