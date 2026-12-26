// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion

import com.bompotis.cloudcompanion.api.Access
import com.bompotis.cloudcompanion.api.Cbor
import com.bompotis.cloudcompanion.api.Frame
import com.bompotis.cloudcompanion.api.ServerAddress
import com.bompotis.cloudcompanion.api.Signer
import com.bompotis.cloudcompanion.api.bool
import com.bompotis.cloudcompanion.api.bytes
import com.bompotis.cloudcompanion.api.long
import com.bompotis.cloudcompanion.api.int
import com.bompotis.cloudcompanion.api.str
import com.bompotis.cloudcompanion.api.strings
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
    /** What the app's device may do; [change] sets it while the app is connected, as another device does. */
    @Volatile var access = Access.of(Fixtures.frame("welcome"))
    fun change(a: Access) {
        access = a
        socket?.send(Cbor.encode(mapOf("t" to "access", "manage" to a.manage, "access" to a.kinds)).toByteString())
    }
    private val manage get() = access.manage
    private fun lacks(kind: String, level: String = "") = if (access.may(kind, level)) null else JSONObject().put("code", "access").put("error", "This device can't do that with $kind. You can change that in Settings, Devices.")
    @Volatile var revoked = false
    @Volatile var hub = true
    @Volatile var hubRefuses = "" // what the hub answers a save or a delete with, when it refuses one
    // The address book once a test sets it: a save or a delete is then checked against it as the hub checks one (the
    // version it was read at, and whether it is still there), and answered with the kind of refusal.
    @Volatile var contacts: List<Frame>? = null

    @Suppress("UNCHECKED_CAST")
    private fun addressBook(f: Frame): Frame {
        val book = contacts.orEmpty()
        if (f.str("op") == "contacts.list") return mapOf("ok" to true, "contacts" to book)
        val sent = (f["contact"] as? Map<String, Any?>) ?: f
        val href = sent.str("href")
        val gone = f.str("op") == "contacts.delete"
        val has = book.firstOrNull { it.str("href") == href }
        return when {
            href.isEmpty() -> (sent + mapOf("href" to "/dav/card/owner/default/new.vcf", "etag" to "\"1\"")).let { contacts = book + it; mapOf("ok" to true, "contact" to it) }
            has == null -> mapOf("ok" to false, "code" to "gone", "err" to if (gone) "This was already deleted on another device" else "This was deleted on another device, so this edit wasn't saved")
            has.str("etag") != sent.str("etag") -> mapOf("ok" to false, "code" to "conflict", "err" to "This contact was changed on another device, so this edit wasn't saved. The newer version is shown now")
            gone -> { contacts = book - has; mapOf("ok" to true) }
            // the hub keeps what a card has besides the fields a save sends
            else -> (has + sent + mapOf("etag" to "\"" + (has.str("etag").trim('"').toInt() + 1) + "\"")).let { now -> contacts = book.map { if (it === has) now else it }; mapOf("ok" to true, "contact" to now) }
        }
    }
    @Volatile var password = false
    @Volatile var totp = false
    val casts = java.util.concurrent.CopyOnWriteArrayList<JSONObject>() // what was handed to other devices
    @Volatile var castDevices = setOf("dev-web-1", "dev-phone-2")       // the account's other devices
    @Volatile var castLive = "dev-phone-2"                              // the one that is connected and plays at once
    @Volatile var remote: JSONObject? = null                            // music sent to this device while it was away: handed out once
    @Volatile var clock = ""                                            // the Date the server's answers carry
    @Volatile var recovery = ""       // the owner's recovery code; none while there is no owner
    @Volatile var passkeys = 0
    @Volatile var ownerStatus = true  // false: a server from before /passkey/status
    @Volatile var recoverTries = 0
    @Volatile var board = false
    @Volatile var browser = true

    /** The frames the app sent after it signed in, in order. */
    val received = LinkedBlockingQueue<Frame>()
    /** The web API's requests that passed the signature check: "METHOD target". */
    val calls = CopyOnWriteArrayList<String>()
    val refused = CopyOnWriteArrayList<String>()
    val sent = CopyOnWriteArrayList<JSONObject>()
    /** Files: a folder's entries by its path, each a name and a size (-1: a folder). */
    val files = mutableMapOf("" to listOf("Documents" to -1L, "notes.txt" to 12L), "Documents" to listOf("a b's.txt" to 5L, "photo.jpg" to 2048L))
    val uploads = CopyOnWriteArrayList<Triple<String, String, String>>() // folder, name, content
    val made = CopyOnWriteArrayList<String>()
    @Volatile var photoFolders = listOf<String>()
    val read = java.util.concurrent.ConcurrentSkipListSet<String>()
    val starred = java.util.concurrent.ConcurrentSkipListSet<String>()
    @Volatile var conversations = JSONArray()
    @Volatile var messages = JSONArray()
    @Volatile var socket: WebSocket? = null
    @Volatile var connections = 0

    // ---- what a phone that stays connected asks about (docs/nodes.md) ----
    /** The server's text messages, each with seq, key, number, dir, body, ts and unread. */
    val smsLog = java.util.concurrent.CopyOnWriteArrayList<Frame>()
    /** The chats of the server's connections, each message with seq, conn, peer, name, label, dir, body, ts and unread. */
    val chatLog = java.util.concurrent.CopyOnWriteArrayList<Frame>()
    /** The unread mail of the inboxes, newest first. */
    @Volatile var unreadMail: List<Frame> = emptyList()
    /** Whether the server answers at all once a device is signed in: false is a connection that went quiet. */
    @Volatile var answers = true
    @Volatile var features = listOf("zoom", "tabs", "beat", "chatpage", "access")
    /** The chat connections a conversation can be started on: id to label. */
    @Volatile var chatConns: List<Pair<String, String>> = emptyList()
    /** Why the network takes no message now; "" when it does. */
    @Volatile var chatRefuses = ""
    /** What this device said it follows, in its last `node` frame. */
    @Volatile var syncs: List<String> = emptyList()

    fun sms(seq: Long, number: String, body: String, dir: String = "in", unread: Boolean = dir == "in") {
        smsLog += mapOf("seq" to seq, "dev" to "phone-1", "number" to number, "key" to number.filter { it.isDigit() }.takeLast(9), "dir" to dir, "body" to body, "ts" to 1700000000L + seq, "unread" to unread)
    }

    fun chat(seq: Long, peer: String, body: String, dir: String = "in", unread: Boolean = dir == "in", conn: String = "matrix:me", name: String = "Ada", label: String = "Matrix") {
        chatLog += mapOf("seq" to seq, "conn" to conn, "peer" to peer, "name" to name, "label" to label, "dir" to dir, "body" to body, "ts" to 1700000000L + seq, "unread" to unread)
    }

    /** A conversation was read on another device. */
    fun readChat(peer: String) { chatLog.replaceAll { if (it.str("peer") == peer) it + mapOf("unread" to false) else it } }

    fun readSms(key: String) { smsLog.replaceAll { if (it.str("key") == key) it + mapOf("unread" to false) else it } }

    private fun smsConversations() = JSONArray().apply {
        smsLog.groupBy { it.str("key") }.forEach { (key, ms) ->
            put(JSONObject().put("key", key).put("number", ms.last().str("number")).put("name", if (key == "711234567") "Grace Hopper" else JSONObject.NULL).put("last", ms.last().str("body"))
                .put("last_ts", ms.last().long("ts")).put("last_dir", ms.last().str("dir")).put("count", ms.size).put("devices", JSONArray().put("phone-1")).put("unread", ms.count { it.bool("unread") }))
        }
    }

    // ---- push for other apps (docs/nodes.md) ----
    /** The registrations the server has for this device. */
    val pushRegs = CopyOnWriteArrayList<String>()
    /** The least urgent message the phone last said it wants. */
    @Volatile var pushMin = ""
    /** How often the phone asked for its registrations, and with that for its messages. */
    @Volatile var pushListed = 0
    private val pushSeq = java.util.concurrent.atomic.AtomicInteger()

    /** A message for a registration, as an app's own server sent it. */
    fun appPush(mid: Long, reg: String, body: String) {
        socket!!.send(Cbor.encode(mapOf("t" to "apppushmsg", "mid" to mid, "reg" to reg, "body" to body.toByteArray())).toByteString())
    }

    private fun pushAnswer(f: Frame): Frame = when (f.str("op")) {
        "add" -> ("reg" + pushSeq.incrementAndGet()).let { pushRegs += it; mapOf("reg" to it, "regs" to emptyList<String>()) }
        "remove" -> { pushRegs -= f.str("reg"); mapOf("regs" to emptyList<String>()) }
        "list" -> { pushListed++; mapOf("regs" to pushRegs.toList()) }
        "min" -> { pushMin = f.str("min"); mapOf("regs" to emptyList<String>()) }
        else -> mapOf("err" to "unknown op")
    }

    /** Tells the app that something changed, as the server does. */
    fun event(topic: String, kind: String, data: Map<String, Any?> = emptyMap()) {
        socket!!.send(Cbor.encode(mapOf("t" to "event", "topic" to topic, "kind" to kind, "data" to data)).toByteString())
    }

    /** The server's beat. */
    fun beat() { socket!!.send(Cbor.encode(mapOf("t" to "beat")).toByteString()) }

    // as internal/server/chat.go answers; an address is filed in lower case without its "@", as a network names a person
    private fun chatAnswer(f: Frame): Frame {
        val paged = "chatpage" in features
        fun of(conv: Frame) = chatLog.filter { it.str("conn") == conv.str("conn") && it.str("peer") == conv.str("peer") }
        return when {
            "chat" !in syncs -> mapOf("err" to "this device does not sync chat")
            f.str("op") == "list" -> mapOf("convs" to chatLog.groupBy { it.str("conn") to it.str("peer") }.values.sortedByDescending { it.last().long("seq") }.map { ms ->
                val l = ms.last()
                mapOf("conn" to l.str("conn"), "peer" to l.str("peer"), "name" to (ms.lastOrNull { it.str("name").isNotEmpty() }?.str("name") ?: ""), "label" to l.str("label"),
                    "address" to "m." + l.str("peer"), "last" to l.str("body"), "last_dir" to l.str("dir"), "ts" to l.long("ts"), "seq" to l.long("seq"), "unread" to ms.count { it.bool("unread") })
            })
            f.str("op") == "thread" && paged && f.long("before") != 0L -> {
                val before = f.long("before").let { if (it < 0) Long.MAX_VALUE else it }
                mapOf("messages" to of(f).filter { it.long("seq") < before }.takeLast(f.int("limit")).map { it - "conn" - "peer" - "label" })
            }
            f.str("op") == "thread" -> mapOf("messages" to of(f).filter { it.long("seq") > f.long("after") }.take(f.int("limit").let { if (it <= 0) 500 else it }).map { it - "conn" - "peer" - "label" })
            f.str("op") == "send" && chatRefuses.isNotEmpty() -> mapOf("err" to chatRefuses)
            f.str("op") == "send" -> {
                val peer = f.str("peer").trim().removePrefix("@").lowercase()
                val label = chatConns.firstOrNull { it.first == f.str("conn") }?.second ?: "Matrix"
                chat((chatLog.maxOfOrNull { it.long("seq") } ?: 0L) + 1, peer, f.str("body"), "out", conn = f.str("conn"), name = "", label = label)
                event("chat", "new", mapOf("conn" to f.str("conn"), "peer" to peer)) // the sender is told as every device is
                mapOf("peer" to peer)
            }
            f.str("op") == "read" -> { readChat(f.str("peer")); emptyMap() }
            f.str("op") == "conns" && paged -> mapOf("conns" to chatConns.map { mapOf("conn" to it.first, "label" to it.second) })
            else -> mapOf("err" to "unknown op")
        }
    }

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
        // a form of files is signed without its body ("u"), as the server allows for uploads
        val form = r.getHeader("Content-Type").orEmpty().startsWith("multipart/form-data")
        if (p[4] != (if (form) "u" else Signer.hex(MessageDigest.getInstance("SHA-256").digest(body)))) return false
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
        if (path == "/passkey/status" && ownerStatus) return json(200, JSONObject().put("owner", recovery.isNotEmpty()).put("passkeys", passkeys))
        if (path == "/passkey/recover") {
            val j = JSONObject(String(body))
            recoverTries++
            if (recoverTries > 8) return bad(429, "too many attempts, wait a minute")
            // the server reads the code without its dashes and in any case
            if (recovery.isEmpty() || j.optString("code").replace("-", "").uppercase() != recovery.replace("-", "")) return bad(403, "that recovery code did not work")
            recovery = "WXYZ-2345-6789-ABCD" // it works once: the next one
            return json(200, JSONObject().put("dev", dev).put("key", Signer.hex(key)).put("recovery", recovery))
        }
        // a ticket's address needs no signature
        if (path == "/phe/files/raw") {
            val t = r.requestUrl!!.queryParameter("t").orEmpty()
            return if (t.startsWith("ticket-")) MockResponse().setBody("the file $t" + if (r.requestUrl!!.queryParameter("dl") == "1") " to keep" else "") else bad(403, "the link expired")
        }
        if (!signed(r, body)) { refused += "${r.method} ${r.path}"; return bad(403, "sign in as the owner") }
        calls += "${r.method} ${r.path}"
        return when (path) {
            "/sms/conversations" -> lacks("sms")?.let { json(403, it) } ?:
                seen(r, JSONObject().put("conversations", if (smsLog.isEmpty()) conversations else smsConversations()).put("devices", JSONArray().put(JSONObject().put("device", "phone-1").put("name", "Pixel").put("last_sync", 1700000000))))
            "/sms/thread" -> {
                val k = r.requestUrl!!.queryParameter("key")
                val list = JSONArray()
                for (i in 0 until messages.length()) messages.getJSONObject(i).let { if (it.optString("key") == k) list.put(it) }
                seen(r, JSONObject().put("messages", list))
            }
            "/sms/read" -> { readSms(JSONObject(String(body)).optString("key")); json(200, JSONObject().put("ok", true)) }
            "/sms/send" -> {
                val j = JSONObject(String(body))
                if (j.optString("device") != "phone-1") return bad(404, "that device does not sync SMS")
                sent += j
                json(200, JSONObject().put("id", 100 + sent.size).put("key", j.optString("number").filter { it.isDigit() }.takeLast(9)))
            }
            "/phe/files" -> {
                val dir = r.requestUrl!!.queryParameter("path").orEmpty()
                val list = files[dir] ?: return bad(404, "no such folder")
                json(200, JSONObject().put("path", dir).put("entries", JSONArray(list.map { (name, size) ->
                    val folder = size < 0
                    JSONObject().put("name", name).put("path", if (dir.isEmpty()) name else "$dir/$name").put("dir", folder).put("size", if (folder) 0 else size)
                        .put("mod", "2026-03-01T10:00:00Z").apply { if (!folder) put("type", if (name.endsWith(".jpg")) "image/jpeg" else "text/plain") }
                })))
            }
            "/phe/files/ticket" -> json(200, JSONObject().put("url", "/phe/files/raw?t=ticket-" + JSONObject(String(body)).optString("path").replace("/", "_")))
            "/phe/files/upload" -> {
                val dir = r.requestUrl!!.queryParameter("path").orEmpty()
                if (dir.startsWith("~")) return bad(422, "This folder cannot be changed from here.")
                // the names and contents of the form's parts
                val text = String(body, Charsets.ISO_8859_1)
                val saved = JSONArray()
                for (m in Regex("name=\"file\"; filename=\"([^\"]*)\"\r\n(?:[^\r]*\r\n)*?\r\n([\\s\\S]*?)\r\n--").findAll(text)) {
                    uploads += Triple(dir, m.groupValues[1], m.groupValues[2])
                    saved.put(JSONObject().put("name", m.groupValues[1]))
                }
                json(200, JSONObject().put("saved", saved))
            }
            // a message's file: by message and part, as a plain download whatever it is
            "/phe/mail/file" -> {
                val q = r.requestUrl!!
                if (q.queryParameter("id") != "m3" || q.queryParameter("part") != "2") return bad(404, "that file is not in this message")
                MockResponse().setHeader("Content-Type", "application/octet-stream").setHeader("Content-Disposition", "attachment; filename*=UTF-8''report.pdf").setBody("%PDF-1.4 the report")
            }
            "/phe/mail/upload" -> {
                val text = String(body, Charsets.ISO_8859_1)
                val held = JSONArray()
                for (m in Regex("name=\"file\"; filename=\"([^\"]*)\"\r\n(?:[^\r]*\r\n)*?\r\n([\\s\\S]*?)\r\n--").findAll(text)) {
                    if (m.groupValues[2].isEmpty()) return bad(422, "the file \"${m.groupValues[1]}\" is empty")
                    uploads += Triple("mail", m.groupValues[1], m.groupValues[2])
                    held.put(JSONObject().put("id", "held-${uploads.size}").put("name", m.groupValues[1].substringAfterLast('/')).put("size", m.groupValues[2].length))
                }
                json(200, JSONObject().put("files", held))
            }
            "/phe/files/mkdir" -> { made += JSONObject(String(body)).optString("path"); json(200, JSONObject()) }
            "/phe/photos", "/phe/photos/album" -> {
                val before = r.requestUrl!!.queryParameter("before").orEmpty()
                val all = (1..200).map { n -> JSONObject().put("src", if (n % 2 == 0) "f" else "im:1").put("id", "p$n").put("name", "IMG_$n.jpg").put("taken", "2026-02-%02dT10:%02d:00Z".format(28 - n / 10, 59 - n % 60)).put("video", n == 3) }
                    .sortedByDescending { it.getString("taken") }
                val rest = if (before.isEmpty()) all else all.filter { it.getString("taken") < before }
                json(200, JSONObject().put("items", JSONArray(rest.take(150))).put("more", rest.size > 150).put("ticket", "pt 1"))
            }
            "/phe/photos/albums" -> json(200, JSONObject().put("ticket", "pt 1").put("albums", JSONArray().put(JSONObject().put("src", "im:1").put("id", "a1").put("name", "Summer").put("count", 12).put("cover", "p1"))))
            "/phe/photos/folders" -> {
                if (r.method == "POST") {
                    if (!manage) return bad(403, CANT)
                    photoFolders = JSONObject(String(body)).optJSONArray("folders").let { a -> (0 until a!!.length()).map { a.getString(it) } }
                }
                json(200, JSONObject().put("folders", JSONArray(photoFolders)))
            }
            "/phe/host/usage" -> if (!manage) bad(403, CANT) else json(200, JSONObject()
                .put("cpu", 12.5).put("cores", JSONArray(listOf(20, 5, 0, 25))).put("load", JSONArray(listOf(0.5, 0.25, 0.1))).put("temperature", 51).put("uptime", 7380)
                .put("memory", JSONObject().put("total", 8L shl 30).put("used", 2L shl 30).put("cache", 3L shl 30).put("swapTotal", 0).put("swapUsed", 0))
                .put("processes", JSONArray()
                    .put(JSONObject().put("pid", 101).put("name", "phecloud").put("command", "/phecloud serve").put("user", "phe").put("cpu", 3.5).put("memory", 60L shl 20).put("container", "phe-cloud"))
                    .put(JSONObject().put("pid", 202).put("name", "firefox").put("command", "firefox --headless").put("user", "phe").put("cpu", 8.0).put("memory", 400L shl 20).put("container", "phe-browser"))
                    .put(JSONObject().put("pid", 7).put("name", "sshd").put("command", "sshd -D").put("user", "root").put("cpu", 0.0).put("memory", 4L shl 20))))
            "/phe/music" -> json(200, JSONObject().put("tracks", JSONArray()
                .put(JSONObject().put("path", "Music/The Tides/Daylight/01 Morning.mp3").put("title", "Morning").put("artist", "The Tides").put("album", "Daylight").put("n", 1).put("cover", "Music/The Tides/Daylight/cover.png").put("size", 2048))
                .put(JSONObject().put("path", "Music/The Tides/Daylight/02 Noon.mp3").put("title", "Noon").put("artist", "The Tides").put("album", "Daylight").put("n", 2).put("cover", "Music/The Tides/Daylight/cover.png").put("size", 4096))
                .put(JSONObject().put("path", "Music/The Tides/Night Boat/01 Harbour.mp3").put("title", "Harbour").put("artist", "The Tides").put("album", "Night Boat").put("n", 1).put("size", 1024))
                .put(JSONObject().put("path", "Loose song.ogg").put("title", "Loose song").put("artist", "Unknown artist").put("album", "Unknown album").put("size", 512))))
            "/phe/music/remote" -> json(200, JSONObject().also { j -> remote?.let { j.put("cast", it) }; remote = null }).also { if (clock.isNotEmpty()) it.setHeader("Date", clock) }
            "/phe/music/cast" -> {
                val j = JSONObject(String(body))
                casts += j
                // the server's own checks and words (internal/webui/files.go)
                val paths = j.optJSONArray("paths") ?: JSONArray()
                when {
                    j.optString("device") !in castDevices -> bad(400, "pick another of your devices")
                    paths.length() == 0 || paths.length() > 500 || j.optInt("index") !in 0 until paths.length() -> bad(400, "nothing to play")
                    (0 until paths.length()).any { paths.getString(it).startsWith("Gone/") } -> bad(422, "a song is missing: " + paths.getString(0))
                    else -> json(200, JSONObject().put("ok", true).also { if (j.optString("device") == castLive) it.put("live", true) })
                }
            }
            "/phe/feeds" -> json(200, JSONObject()
                .put("feeds", JSONArray().put(JSONObject().put("url", "https://a.example/feed").put("title", "A blog")).put(JSONObject().put("url", "https://b.example/rss").put("title", "")))
                .put("posts", JSONArray().put(JSONObject().put("id", "a2").put("feed", "A blog").put("feedURL", "https://a.example/feed").put("title", "Second").put("link", "https://a.example/2").put("published", "2026-03-02T08:00:00Z").put("html", "<p>Two</p>"))
                    .put(JSONObject().put("id", "a1").put("feed", "A blog").put("feedURL", "https://a.example/feed").put("title", "First").put("link", "https://a.example/1").put("published", "2026-03-01T08:00:00Z").put("summary", "One")))
                .put("errors", JSONObject().put("https://b.example/rss", "not a feed")))
            "/phe/feeds/state" -> json(200, JSONObject().put("read", JSONArray(read.toList())).put("starred", JSONArray(starred.toList())))
            "/phe/feeds/mark" -> {
                val j = JSONObject(String(body))
                val ids = j.optJSONArray("ids").let { a -> (0 until (a?.length() ?: 0)).map { a!!.getString(it) } }
                when (j.optString("op")) {
                    "read" -> read += ids
                    "unread" -> read -= ids.toSet()
                    "star" -> starred += ids
                    "unstar" -> starred -= ids.toSet()
                    else -> return bad(400, "op is read, unread, star or unstar, with up to 3000 ids")
                }
                json(200, JSONObject())
            }
            "/phe/pair/code" -> if (!manage) bad(403, CANT) else JSONObject(String(body)).let {
                json(200, JSONObject().put("code", "WXYZ-2345").put("ttl", 600).put("expires", 1700000600).put("manage", it.optBoolean("manage")).put("access", it.getJSONObject("access")).put("fingerprint", "ab:cd"))
            }
            "/phe/devices/dev-2/access" -> if (!manage) bad(403, CANT) else JSONObject(String(body)).let { json(200, JSONObject().put("manage", it.optBoolean("manage")).put("access", it.getJSONObject("access"))) }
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
                    f.str("t") == "hello" && !revoked && f.str("dev") == dev && f.bytes("mac").contentEquals(Signer.helloMac(key, nonce)) -> "welcome"
                    else -> "error-revoked"
                }
                webSocket.send(if (answer.startsWith("welcome")) Cbor.encode(Fixtures.frame(answer) + ("features" to features) + (if ("access" in features) mapOf("manage" to access.manage, "access" to access.kinds) else mapOf("admin" to access.manage))).toByteString() else Fixtures.bytes(answer).toByteString())
                if (answer.startsWith("welcome")) { open = true; socket = webSocket } else webSocket.close(1000, null)
                return
            }
            received += f
            if (!answers) return
            fun answer(type: String, fields: Frame) = webSocket.send(Cbor.encode(mapOf("t" to type, "id" to f.int("id")) + fields).toByteString())
            when (f.str("t")) {
                "node" -> syncs = f.strings("sync")
                "ping" -> webSocket.send(Cbor.encode(mapOf("t" to "pong")).toByteString())
                "chat" -> answer("chatres", chatAnswer(f))
                "apppush" -> answer("apppushres", pushAnswer(f))
                "smshistory" -> answer("smshistoryres", mapOf(
                    "messages" to (if (f.long("after") < 0) emptyList() else smsLog.filter { it.long("seq") > f.long("after") }), "next" to 0L, "last" to (smsLog.maxOfOrNull { it.long("seq") } ?: 0L)))
            }
            if (f.str("t") == "hub" && f.str("op") == "mail.unread") { answer("hubres", mapOf("ok" to true, "mails" to unreadMail)); return }
            if (f.str("t") == "hub" && f.str("op") == "mail.mark" && hub) {
                if (hubRefuses.isNotEmpty()) { answer("hubres", mapOf("err" to hubRefuses)); return }
                if (f.str("flag") == "read") unreadMail = unreadMail.filter { it.str("id") != f.str("id2") }
                answer("hubres", mapOf("ok" to true))
                return
            }
            if (f.str("t") == "nodes") webSocket.send(Fixtures.bytes("nodelist").toByteString())
            if (f.str("t") == "devices") webSocket.send(Fixtures.bytes(if (manage) "devicelist" else "error-access").toByteString())
            if (f.str("t") == "hub" && hubRefuses.isNotEmpty() && (f.str("op").endsWith(".save") || f.str("op").endsWith(".delete"))) {
                webSocket.send(Cbor.encode(mapOf("t" to "hubres", "id" to f.int("id"), "err" to hubRefuses)).toByteString())
            } else if (f.str("t") == "hub" && contacts != null && f.str("op").startsWith("contacts.")) {
                webSocket.send(Cbor.encode(mapOf("t" to "hubres", "id" to f.int("id")) + addressBook(f)).toByteString())
            } else if (f.str("t") == "hub") {
                val fixture = when {
                    !hub -> "hubres-nohub"
                    f.str("op") == "contacts.list" -> "hubres-contacts"
                    f.str("op") == "events.list" -> "hubres-events"
                    f.str("op") == "mail.folders" -> "hubres-folders"
                    f.str("op") == "mail.accounts" -> "hubres-accounts"
                    f.str("op") == "mail.list" -> "hubres-mails"
                    f.str("op") == "mail.read" -> "hubres-mail"
                    f.str("op") == "events.save" -> "hubres-event"
                    else -> "hubres-empty"
                }
                // the answer carries the request's id
                webSocket.send(Cbor.encode(Fixtures.frame(fixture) + mapOf("id" to f.int("id"))).toByteString())
            }
        }
    }

    companion object { const val CANT = "This device can't manage Cloud Companion. You can change that in Settings, Devices." }
}
