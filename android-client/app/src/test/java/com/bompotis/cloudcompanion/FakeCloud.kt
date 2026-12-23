// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion

import com.bompotis.cloudcompanion.api.Cbor
import com.bompotis.cloudcompanion.api.Frame
import com.bompotis.cloudcompanion.api.ServerAddress
import com.bompotis.cloudcompanion.api.Signer
import com.bompotis.cloudcompanion.api.bytes
import com.bompotis.cloudcompanion.api.int
import com.bompotis.cloudcompanion.api.str
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import okio.ByteString
import okio.ByteString.Companion.toByteString
import org.json.JSONArray
import org.json.JSONObject
import java.security.MessageDigest
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.LinkedBlockingQueue
import java.util.concurrent.TimeUnit

/** The frames the server's own protocol definitions encode (android-client/tools/fixtures.go), by name. */
object Fixtures {
    val frames: Map<String, ByteArray> by lazy {
        Fixtures::class.java.getResourceAsStream("/frames.txt")!!.bufferedReader().readLines().filter { it.isNotBlank() }
            .associate { it.substringBefore(' ') to Signer.unhex(it.substringAfter(' ')) }
    }
    fun bytes(name: String): ByteArray = frames[name] ?: error("no fixture $name")
    fun frame(name: String): Frame = Cbor.decodeMap(bytes(name))
}

/**
 * A Cloud Companion server for the unit tests, on this machine: the socket's sign-in and frames (/ws) and the web API's
 * routes with the server's own signature rules (internal/webui/auth.go). It holds no real data and no real key.
 */
class FakeCloud {
    val dev = "dev-fake-1"
    val key = ByteArray(32) { 0x42 }
    val pairCode = "ABCD-EFGH"
    @Volatile var admin = true
    @Volatile var revoked = false
    @Volatile var hub = true
    @Volatile var password = false
    @Volatile var totp = false
    @Volatile var board = false
    @Volatile var browser = true

    /** The frames the app sent after it signed in, in order. */
    val received = LinkedBlockingQueue<Frame>()
    /** The web API's requests that passed the signature check: "METHOD target". */
    val calls = CopyOnWriteArrayList<String>()
    val refused = CopyOnWriteArrayList<String>()
    val sent = CopyOnWriteArrayList<JSONObject>()
    @Volatile var conversations = JSONArray()
    @Volatile var messages = JSONArray()
    @Volatile var socket: WebSocket? = null
    @Volatile var connections = 0

    private val usedSignatures = HashSet<String>()
    private val server = MockWebServer()
    val address: ServerAddress get() = ServerAddress.parse("http://127.0.0.1:${server.port}")

    init {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse = route(request)
        }
        server.start(java.net.InetAddress.getByName("127.0.0.1"), 0)
    }

    fun stop() {
        try { socket?.close(1001, null) } catch (e: Exception) { /* already gone */ }
        try { server.shutdown() } catch (e: java.io.IOException) { /* a connection that was slow to end: the test's own result stands */ }
    }

    /** Sends a frame to the app, as the server's definitions encode it. */
    fun push(fixture: String) { socket!!.send(Fixtures.bytes(fixture).toByteString()) }

    /** The server goes away under the app. */
    fun drop() { socket?.close(1001, "going away") }

    /** The next frame of type [t] the app sent (others before it are skipped). */
    fun next(t: String): Frame {
        while (true) {
            val f = received.poll(5, TimeUnit.SECONDS) ?: error("the app sent no $t frame")
            if (f.str("t") == t) return f
        }
    }

    private fun json(code: Int, body: JSONObject) = MockResponse().setResponseCode(code).setHeader("Content-Type", "application/json").setBody(body.toString())
    private fun bad(code: Int, msg: String) = json(code, JSONObject().put("error", msg))

    // v2: "v2.<dev>.<ts>.<nonce>.<body sha256>.<hex HMAC(key, v2.dev.ts.nonce.body.METHOD path?query)>", good once, within a minute
    private fun signed(r: RecordedRequest, body: ByteArray): Boolean {
        val p = (r.getHeader("X-Phe-Auth") ?: return false).split(".")
        if (p.size != 6 || p[0] != "v2" || p[1] != dev || revoked) return false
        val ts = p[2].toLongOrNull() ?: return false
        if (Math.abs(System.currentTimeMillis() / 1000 - ts) > 60 || p[3].length !in 16..64) return false
        if (p[4] != Signer.hex(MessageDigest.getInstance("SHA-256").digest(body))) return false
        val want = Signer.hex(Signer.hmac(key, "v2.${p[1]}.${p[2]}.${p[3]}.${p[4]}.${r.method} ${r.path}".toByteArray()))
        if (want != p[5]) return false
        return synchronized(usedSignatures) { usedSignatures.add(p[5]) }
    }

    private fun seen(r: RecordedRequest, v: JSONObject): MockResponse {
        val mark = Signer.hex(MessageDigest.getInstance("SHA-256").digest(v.toString().toByteArray())).take(16)
        if (r.requestUrl!!.queryParameter("seen") == mark) return json(200, JSONObject().put("same", true).put("seen", mark))
        return json(200, v.put("seen", mark))
    }

    private fun route(r: RecordedRequest): MockResponse {
        val path = r.requestUrl!!.encodedPath
        val body = r.body.readByteArray()
        if (path == "/ws") { connections++; return MockResponse().withWebSocketUpgrade(Conn()) }
        if (path == "/auth/status") return json(200, JSONObject().put("password", password).put("required", false))
        if (path == "/auth/login") {
            val j = JSONObject(String(body))
            if (j.optString("username") != "owner" || j.optString("password") != "correct horse") return bad(401, "That user name and password did not match.")
            if (totp) return json(200, JSONObject().put("second", true).put("ticket", "ticket-1").put("totp", true).put("passkey", false))
            return json(200, JSONObject().put("dev", dev).put("key", Signer.hex(key)))
        }
        if (path == "/auth/login/totp") {
            val j = JSONObject(String(body))
            if (j.optString("ticket") != "ticket-1") return bad(400, "The sign-in expired. Start again.")
            if (j.optString("code") != "123456") return bad(401, "That code did not work. Enter the current code from your authenticator app.")
            return json(200, JSONObject().put("dev", dev).put("key", Signer.hex(key)))
        }
        if (!signed(r, body)) { refused += "${r.method} ${r.path}"; return bad(403, "sign in as the owner") }
        calls += "${r.method} ${r.path}"
        return when (path) {
            "/sms/conversations" -> if (!admin) bad(403, "sign in as the owner") else
                seen(r, JSONObject().put("conversations", conversations).put("devices", JSONArray().put(JSONObject().put("device", "phone-1").put("name", "Pixel").put("last_sync", 1700000000))))
            "/sms/thread" -> {
                val k = r.requestUrl!!.queryParameter("key")
                val list = JSONArray()
                for (i in 0 until messages.length()) messages.getJSONObject(i).let { if (it.optString("key") == k) list.put(it) }
                seen(r, JSONObject().put("messages", list))
            }
            "/sms/send" -> {
                val j = JSONObject(String(body))
                if (j.optString("device") != "phone-1") return bad(404, "that device does not sync SMS")
                sent += j
                json(200, JSONObject().put("id", 100 + sent.size).put("key", j.optString("number").filter { it.isDigit() }.takeLast(9)))
            }
            "/phe/host" -> json(200, JSONObject().put("available", board))
            "/phe/browser/settings" -> json(200, JSONObject().put("configured", browser))
            "/phe/android/ticket" -> json(200, JSONObject().put("configured", false))
            else -> bad(404, "not found")
        }
    }

    private inner class Conn : WebSocketListener() {
        private val nonce = "0123456789abcdef".toByteArray()
        private var open = false

        override fun onOpen(webSocket: WebSocket, response: Response) { webSocket.send(Fixtures.bytes("challenge").toByteString()) }

        override fun onMessage(webSocket: WebSocket, bytes: ByteString) {
            val f = Cbor.decodeMap(bytes.toByteArray())
            if (!open) {
                val answer = when {
                    f.str("t") == "pair" && f.str("code") == pairCode -> "welcome-pair"
                    f.str("t") == "pair" -> "error-code"
                    f.str("t") == "hello" && !revoked && f.str("dev") == dev && f.bytes("mac").contentEquals(Signer.helloMac(key, nonce)) -> if (admin) "welcome" else "welcome-plain"
                    else -> "error-revoked"
                }
                webSocket.send(Fixtures.bytes(answer).toByteString())
                if (answer.startsWith("welcome")) { open = true; socket = webSocket } else webSocket.close(1000, null)
                return
            }
            received += f
            if (f.str("t") == "hub") {
                val fixture = when {
                    !hub -> "hubres-nohub"
                    f.str("op") == "contacts.list" -> "hubres-contacts"
                    else -> "hubres-empty"
                }
                // the answer carries the request's id
                webSocket.send(Cbor.encode(Fixtures.frame(fixture) + mapOf("id" to f.int("id"))).toByteString())
            }
        }
    }
}
