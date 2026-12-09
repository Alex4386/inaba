package me.alex4386.inaba.yoke.thread

import java.net.Inet6Address
import java.net.InetAddress

/**
 * Whether a server's host name is one of the local network's, where plain http is let through: a name with no dot or
 * under .local, or an address that is the device's own, a private network's or a link's own. What iOS allows yoke by
 * NSAllowsLocalNetworking (apps/apple/InabaYoke/Info.plist), said here as a rule because Android's network security
 * policy cannot tell networks apart; the carrier's shared range (100.64/10) is with them, as the addresses of a
 * private overlay network are there. Never looks a name up.
 */
fun onLocalNetwork(host: String): Boolean {
    val h = host.trim().removeSurrounding("[", "]").trimEnd('.').lowercase()
    if (h.isEmpty()) return false
    if (':' in h) {
        // Only an IPv6 address has a colon, and one is read without asking the network.
        val a = runCatching { InetAddress.getByName(h) }.getOrNull() as? Inet6Address ?: return false
        // fc00::/7 is the private range; Java's isSiteLocalAddress knows only the retired fec0::/10.
        return a.isLoopbackAddress || a.isLinkLocalAddress || (a.address[0].toInt() and 0xfe) == 0xfc
    }
    val parts = h.split('.')
    val bytes = parts.map { it.toIntOrNull()?.takeIf { n -> n in 0..255 && it.length <= 3 } }
    if (parts.size == 4 && bytes.all { it != null }) {
        val (a, b) = bytes.map { it!! }
        return a == 10 || a == 127 || (a == 172 && b in 16..31) || (a == 192 && b == 168) || (a == 169 && b == 254) || (a == 100 && b in 64..127)
    }
    // Anything else of digits and dots alone is an address in a form of its own (a bare number, hexadecimal): not taken for a name.
    if (parts.last().toIntOrNull() != null || parts.last().startsWith("0x")) return false
    return parts.size == 1 || parts.last() == "local"
}
