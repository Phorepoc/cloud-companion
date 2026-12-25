// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.api

import java.net.Inet4Address
import java.net.Inet6Address
import java.net.InetAddress

/**
 * Whether the servers of other apps can send to this server. They are somewhere on the internet, and reach an address
 * only if it is a public one.
 */
enum class Reach {
    /** As far as this phone can tell, anybody can reach the address. */
    OPEN,
    /** An address of a home network, of Tailscale or of this phone itself: nobody outside reaches it. */
    HOME;

    companion object {
        /** [lookup] turns the host's name into its addresses (java.net.InetAddress.getAllByName); it may throw. */
        fun of(server: ServerAddress, lookup: (String) -> List<InetAddress>): Reach {
            if (ServerAddress.isLocal(server.base.host)) return HOME
            val ips = try { lookup(server.base.host) } catch (e: Exception) { emptyList() }
            return if (ips.any { inside(it) }) HOME else OPEN
        }

        private fun inside(a: InetAddress): Boolean {
            if (a.isLoopbackAddress || a.isAnyLocalAddress || a.isLinkLocalAddress || a.isSiteLocalAddress) return true
            val b = a.address
            return when (a) {
                is Inet4Address -> (b[0].toInt() and 0xFF) == 100 && (b[1].toInt() and 0xC0) == 64 // 100.64.0.0/10: carrier NAT, and Tailscale
                is Inet6Address -> (b[0].toInt() and 0xFE) == 0xFC // fc00::/7: local addresses, and Tailscale's
                else -> false
            }
        }
    }
}
