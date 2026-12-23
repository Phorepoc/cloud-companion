// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.api

import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull

/**
 * Where the server's web app is: its scheme, host and port. Plain http is only for a server at home (a private or local
 * address or name, as the server's own "can it be reached from outside" rule in internal/webui/login.go); anywhere else
 * needs https.
 */
class ServerAddress private constructor(val base: HttpUrl) {
    class Invalid(message: String) : Exception(message)

    /** The address as the user reads it: without a default port or a trailing slash. */
    val text: String get() = base.toString().trimEnd('/')
    val secure: Boolean get() = base.isHttps

    /** A route of the web API, with its query if it has one ("/sms/thread?key=1"). */
    fun url(pathAndQuery: String): HttpUrl = base.resolve(pathAndQuery) ?: throw Invalid("That is not an address this app can open.")

    companion object {
        fun parse(input: String): ServerAddress {
            var s = input.trim()
            if (s.isEmpty()) throw Invalid("Enter the address of your Cloud Companion server.")
            val explicit = Regex("^[a-zA-Z][a-zA-Z0-9+.-]*://").containsMatchIn(s)
            if (!explicit) {
                // no scheme typed: a server at home is tried over http, any other over https
                val host = s.substringBefore('/').let { if (it.startsWith("[")) it.substringBefore(']').drop(1) else it.substringBefore(':') }
                s = (if (isLocal(host)) "http://" else "https://") + s
            }
            val u = s.toHttpUrlOrNull() ?: throw Invalid("That does not look like a server address. Example: cloud.example.org")
            if (!u.isHttps && !isLocal(u.host)) {
                throw Invalid("This address is outside your home network, so it needs https. Plain http is only for a server at home.")
            }
            return ServerAddress(u.newBuilder().encodedPath("/").query(null).fragment(null).username("").password("").build())
        }

        /** A loopback, private or link-local address, or a name that only resolves at home. */
        fun isLocal(host: String): Boolean {
            val h = host.trim('[', ']').lowercase()
            ipv4(h)?.let { a ->
                return a[0] == 127 || a[0] == 10 || (a[0] == 172 && a[1] in 16..31) || (a[0] == 192 && a[1] == 168) || (a[0] == 169 && a[1] == 254) || a.all { it == 0 }
            }
            if (h.contains(':')) { // IPv6: loopback, unique local (fc00::/7), link-local (fe80::/10)
                return h == "::1" || h == "::" || h.startsWith("fc") || h.startsWith("fd") || Regex("^fe[89ab]").containsMatchIn(h)
            }
            if (h == "localhost" || !h.contains('.')) return true
            return listOf(".localhost", ".local", ".lan", ".home", ".home.arpa", ".internal").any { h.endsWith(it) }
        }

        private fun ipv4(h: String): List<Int>? {
            val p = h.split('.')
            if (p.size != 4) return null
            return p.map { it.toIntOrNull()?.takeIf { n -> n in 0..255 && it.length <= 3 } ?: return null }
        }
    }
}
