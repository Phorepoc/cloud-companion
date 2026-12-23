// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.api

import java.security.MessageDigest
import java.security.SecureRandom
import javax.crypto.Mac
import javax.crypto.spec.SecretKeySpec

/** What a paired device proves with its key: who it is on the socket, and each request of the web API. */
object Signer {
    private val random = SecureRandom()

    fun hex(b: ByteArray): String = b.joinToString("") { "%02x".format(it) }
    fun unhex(s: String): ByteArray = ByteArray(s.length / 2) { s.substring(it * 2, it * 2 + 2).toInt(16).toByte() }

    fun hmac(key: ByteArray, message: ByteArray): ByteArray =
        Mac.getInstance("HmacSHA256").apply { init(SecretKeySpec(key, "HmacSHA256")) }.doFinal(message)

    /** The `hello` frame's proof: HMAC-SHA256(key, nonce || "phecloud-v1") (internal/server MAC). */
    fun helloMac(key: ByteArray, nonce: ByteArray): ByteArray = hmac(key, nonce + "phecloud-v1".toByteArray())

    /**
     * The X-Phe-Auth header (v2, internal/webui/auth.go): good for this one request, its address with the query, and its
     * body. [target] is the path and query exactly as they are sent.
     */
    fun header(creds: Creds, method: String, target: String, body: ByteArray?, now: Long = System.currentTimeMillis() / 1000,
               nonce: String = hex(ByteArray(12).also { random.nextBytes(it) })): String {
        // a form of files is not part of what is signed ("u"): it is sent as it is read
        val bodyHash = if (body == null) "u" else hex(MessageDigest.getInstance("SHA-256").digest(body))
        val head = "v2.${creds.dev}.$now.$nonce.$bodyHash"
        return head + "." + hex(hmac(creds.key, "$head.$method $target".toByteArray()))
    }
}
