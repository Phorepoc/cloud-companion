// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.api

import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.withTimeoutOrNull
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import okio.ByteString
import okio.ByteString.Companion.toByteString
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicInteger

/**
 * The phecloud protocol over the web app's WebSocket (/ws): every message is one binary CBOR frame. The same pairing and
 * HMAC sign-in as the web app (web/src/pheclient.ts). [onFrame] and [onClosed] are called on the socket's own thread.
 */
class CloudSocket(private val http: OkHttpClient, private val address: ServerAddress) {
    /** Every frame after the welcome, except the answers [hub] waits for. */
    var onFrame: (Frame) -> Unit = {}
    /** The connection ended after it had been signed in. */
    var onClosed: () -> Unit = {}
    /** The view (tab) of the cloud browser later requests are about. */
    @Volatile var view = 1

    /** How many frames have arrived: what tells a connection that answers from one that went quiet. */
    @Volatile var heard = 0L
        private set

    private var ws: WebSocket? = null
    private val seq = AtomicInteger()
    private val pending = ConcurrentHashMap<Int, CompletableDeferred<Frame>>()
    private val closed = AtomicBoolean()

    /**
     * Opens the socket and signs in with [creds], or pairs with [code] (the welcome then carries the new device's key).
     * Throws [ApiException] with the server's words when it refuses.
     */
    suspend fun connect(creds: Creds?, code: String? = null, name: String = "Android app"): Welcome {
        val result = CompletableDeferred<Welcome>()
        var stage = "challenge"
        ws = http.newWebSocket(Request.Builder().url(address.url("/ws")).build(), object : WebSocketListener() {
            override fun onMessage(webSocket: WebSocket, bytes: ByteString) {
                val f = try { Cbor.decodeMap(bytes.toByteArray()) } catch (e: Cbor.Malformed) { return }
                heard++
                when (stage) {
                    "challenge" -> {
                        if (f.str("t") != "challenge") { fail("The server's answer was not understood."); return }
                        stage = "welcome"
                        if (code != null) send("pair", mapOf("code" to code, "name" to name), false)
                        else if (creds != null) send("hello", mapOf("dev" to creds.dev, "mac" to Signer.helloMac(creds.key, f.bytes("nonce"))), false)
                        else fail("This device is not connected to a server.")
                    }
                    "welcome" -> when (f.str("t")) {
                        "error" -> fail(f.str("msg"))
                        "welcome" -> { stage = "open"; result.complete(Welcome.of(f)) }
                        else -> fail("The server's answer was not understood.")
                    }
                    else -> when (f.str("t")) {
                        in ANSWERS -> pending.remove(f.int("id"))?.complete(f)
                        // the server's beat is answered here, at once and off the main thread: a phone woken by it is done sooner
                        "beat" -> { send("beat", mapOf("ack" to true), false); onFrame(f) }
                        else -> onFrame(f)
                    }
                }
            }

            private fun fail(message: String) {
                result.completeExceptionally(ApiException(message))
                webSocket().cancel()
            }

            private fun webSocket(): WebSocket = ws!!

            private fun ended(cause: Throwable? = null) {
                pending.values.forEach { it.completeExceptionally(ApiException("The connection to the server was lost.")) }
                pending.clear()
                val wasOpen = stage == "open"
                if (!result.isCompleted) result.completeExceptionally(ApiException(if (cause != null) Rest.unreachable(cause) else Rest.UNREACHABLE))
                if (wasOpen && closed.compareAndSet(false, true)) onClosed()
            }

            override fun onClosing(webSocket: WebSocket, code: Int, reason: String) { webSocket.close(1000, null) }
            override fun onClosed(webSocket: WebSocket, code: Int, reason: String) = ended()
            override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) = ended(t)
        })
        return try { result.await() } catch (e: Exception) { ws?.cancel(); throw e }
    }

    /** Sends a frame; browser frames carry the current [view]. Returns false when the socket is not open. */
    fun send(type: String, fields: Map<String, Any?> = emptyMap(), withView: Boolean = true): Boolean {
        val frame = LinkedHashMap<String, Any?>()
        frame["t"] = type
        if (withView && !fields.containsKey("v")) frame["v"] = view
        frame.putAll(fields)
        return ws?.send(Cbor.encode(frame).toByteString()) ?: false
    }

    /** A request of [type] (hub, chat, smshistory, apppush) and its answer, matched by id. */
    suspend fun ask(type: String, fields: Map<String, Any?> = emptyMap()): Frame {
        val id = seq.incrementAndGet()
        val answer = CompletableDeferred<Frame>()
        pending[id] = answer
        if (!send(type, fields + mapOf("id" to id), false)) {
            pending.remove(id)
            throw ApiException("Not connected to the server.")
        }
        val f = withTimeoutOrNull(25_000) { answer.await() }
        pending.remove(id)
        if (f == null) throw ApiException("The server did not answer. Try again.")
        if (f.str("err").isNotEmpty()) throw ApiException(f.str("err"), code = f.str("code"))
        return f
    }

    /** One request to the personal hub (contacts, calendar, mail). */
    suspend fun hub(op: String, fields: Map<String, Any?> = emptyMap()): Frame {
        val f = ask("hub", fields + mapOf("op" to op))
        if (!f.bool("ok")) throw ApiException("The server did not accept that.")
        return f
    }

    /** Closes the socket; [onClosed] is not called for a close asked for here. */
    fun close() {
        closed.set(true)
        ws?.close(1000, null)
    }

    /** Lets go of a socket that stopped answering: nothing is said to the other side, which is not listening. */
    fun abandon() {
        closed.set(true)
        ws?.cancel()
    }

    private companion object {
        val ANSWERS = setOf("hubres", "chatres", "smshistoryres", "apppushres")
    }
}
