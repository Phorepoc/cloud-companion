// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.api

import okhttp3.MediaType
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.MediaType.Companion.toMediaTypeOrNull
import okhttp3.MultipartBody
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody
import okhttp3.RequestBody.Companion.toRequestBody
import okio.BufferedSink
import okio.source
import org.json.JSONArray
import org.json.JSONObject
import java.io.IOException
import java.io.InputStream

/**
 * The server refused something, or could not be reached; [message] is what the user is told. [code] is the kind of
 * refusal where the server names one for the app to act on (a hub answer's: "conflict", "gone", "away").
 */
class ApiException(message: String, val status: Int = 0, val code: String = "") : IOException(message)

/** The web API: JSON over HTTP, as the web app calls it (web/src/cloud.ts). Every call blocks: call it off the main thread. */
class Rest(private val http: OkHttpClient, private val address: ServerAddress) {
    private val json = "application/json".toMediaType()

    /** A call signed with the device's key (internal/webui/auth.go, v2). */
    fun call(creds: Creds, method: String, path: String, body: JSONObject? = null): JSONObject = send(creds, method, path, body)

    /** A call anyone may make: the sign-in routes. */
    fun open(method: String, path: String, body: JSONObject? = null): JSONObject = send(null, method, path, body)

    private fun send(creds: Creds?, method: String, path: String, body: JSONObject?): JSONObject {
        val bytes = body?.toString()?.toByteArray() ?: ByteArray(0)
        return send(creds, method, path, if (method == "GET") null else bytes.toRequestBody(json), bytes)
    }

    /** [signedBody]: the bytes the signature covers, or null for a body sent as it is read (a form of files). */
    private fun send(creds: Creds?, method: String, path: String, body: RequestBody?, signedBody: ByteArray?, answered: ((okhttp3.Response) -> Unit)? = null): JSONObject {
        val url = address.url(path)
        val req = Request.Builder().url(url).method(method, body)
        if (creds != null) {
            val target = url.encodedPath + (url.encodedQuery?.let { "?$it" } ?: "")
            req.header("X-Phe-Auth", Signer.header(creds, method, target, signedBody))
        }
        val res = try { http.newCall(req.build()).execute() } catch (e: IOException) { throw ApiException(unreachable(e)) }
        res.use {
            val text = try { it.body?.string().orEmpty() } catch (e: IOException) { throw ApiException(UNREACHABLE) }
            val j = try { JSONObject(text) } catch (e: Exception) { JSONObject() }
            if (!it.isSuccessful) throw ApiException(j.optString("error").ifEmpty { "The server did not accept that." }, it.code)
            answered?.invoke(it)
            return j
        }
    }

    // ---- sign-in (internal/webui/login.go) ----

    /** Whether the owner has a password, so that the sign-in form is offered. */
    fun hasPassword(): Boolean = open("GET", "/auth/status").optBoolean("password")

    /** A sign-in ended with a device of this app's own, or asks for the second step. */
    sealed class Login {
        class Done(val creds: Creds) : Login()
        class SecondStep(val ticket: String, val totp: Boolean, val passkey: Boolean) : Login()
    }

    fun passwordLogin(username: String, password: String, name: String): Login {
        val j = open("POST", "/auth/login", JSONObject().put("username", username).put("password", password).put("name", name))
        if (j.optBoolean("second")) return Login.SecondStep(j.optString("ticket"), j.optBoolean("totp"), j.optBoolean("passkey"))
        return Login.Done(adopt(j))
    }

    fun totpLogin(ticket: String, code: String, name: String): Creds =
        adopt(open("POST", "/auth/login/totp", JSONObject().put("ticket", ticket).put("code", code).put("name", name)))

    /** Whether the server has an owner, who then has a recovery code, and how many passkeys (internal/webui/auth.go). */
    class Owner(val exists: Boolean, val passkeys: Int)

    fun owner(): Owner = open("GET", "/passkey/status").let { Owner(it.optBoolean("owner"), it.optInt("passkeys")) }

    /** Signs in with the owner's recovery code. The code is used up: the answer carries the new one, to be shown once. */
    fun recoverLogin(code: String, name: String): Pair<Creds, String> {
        val j = try { open("POST", "/passkey/recover", JSONObject().put("code", code).put("name", name)) } catch (e: ApiException) {
            throw when (e.status) {
                403 -> ApiException(BAD_RECOVERY, 403)
                429 -> ApiException(TOO_MANY, 429)
                else -> e
            }
        }
        return adopt(j) to j.optString("recovery")
    }

    private fun adopt(j: JSONObject): Creds {
        val dev = j.optString("dev")
        val key = j.optString("key")
        if (dev.isEmpty() || key.isEmpty() || key.length % 2 != 0) throw ApiException("The server's answer was not understood.")
        return Creds(dev, Signer.unhex(key))
    }

    // ---- text messages (internal/webui/sms.go) ----

    /** [same] when nothing changed since the [seen] the caller sent: the lists are then empty and the caller keeps its own. */
    class Conversations(val same: Boolean, val seen: String, val list: List<SmsConversation>, val devices: List<SmsDevice>)
    class Thread(val same: Boolean, val seen: String, val messages: List<SmsMessage>)

    fun conversations(creds: Creds, seen: String = ""): Conversations {
        val j = call(creds, "GET", "/sms/conversations" + if (seen.isEmpty()) "" else "?seen=$seen")
        if (j.optBoolean("same")) return Conversations(true, j.optString("seen"), emptyList(), emptyList())
        val cs = j.optJSONArray("conversations")
        val ds = j.optJSONArray("devices")
        return Conversations(false, j.optString("seen"),
            (0 until (cs?.length() ?: 0)).map { i ->
                val c = cs!!.getJSONObject(i)
                val devs = c.optJSONArray("devices")
                SmsConversation(c.optString("key"), c.optString("number"), if (c.isNull("name")) "" else c.optString("name"), c.optString("last"), c.optLong("last_ts"),
                    c.optString("last_dir") == "out", c.optInt("count"), (0 until (devs?.length() ?: 0)).map { devs!!.optString(it) },
                    c.optBoolean("last_failed"), c.optInt("unread"))
            },
            (0 until (ds?.length() ?: 0)).map { i -> ds!!.getJSONObject(i).let { SmsDevice(it.optString("device"), it.optString("name")) } })
    }

    fun thread(creds: Creds, key: String, seen: String = ""): Thread {
        val q = address.url("/sms/thread").newBuilder().addQueryParameter("key", key).apply { if (seen.isNotEmpty()) addQueryParameter("seen", seen) }.build()
        val j = call(creds, "GET", q.encodedPath + "?" + q.encodedQuery)
        if (j.optBoolean("same")) return Thread(true, j.optString("seen"), emptyList())
        val ms = j.optJSONArray("messages")
        return Thread(false, j.optString("seen"), (0 until (ms?.length() ?: 0)).map { i ->
            val m = ms!!.getJSONObject(i)
            SmsMessage(m.optLong("id"), m.optString("device"), m.optString("number"), m.optString("dir") == "out", m.optString("body"), m.optLong("ts"),
                m.optString("status"), m.optString("error"))
        })
    }

    /** Queues a text for a phone to send; returns the conversation it went to, however the number was typed. */
    fun sendSms(creds: Creds, device: String, number: String, body: String): String =
        call(creds, "POST", "/sms/send", JSONObject().put("device", device).put("number", number).put("body", body)).optString("key")

    /** Marks a conversation read, on every device. */
    fun smsRead(creds: Creds, key: String) { call(creds, "POST", "/sms/read", JSONObject().put("key", key)) }

    /** A path with its query, the values escaped as they are sent. */
    private fun target(path: String, vararg query: Pair<String, String>): String {
        val u = address.url(path).newBuilder().apply { for ((k, v) in query) if (v.isNotEmpty()) addQueryParameter(k, v) }.build()
        return u.encodedPath + (u.encodedQuery?.let { "?$it" } ?: "")
    }

    /**
     * Reads what a ticket's address holds (a file, a picture): such an address needs no signature, the ticket in it opens
     * that one thing for a while. [block] gets the stream and its length (-1 when the server did not say).
     */
    fun <T> read(address: String, block: (InputStream, Long) -> T): T {
        val res = try { http.newCall(Request.Builder().url(this.address.url(address)).build()).execute() } catch (e: IOException) { throw ApiException(unreachable(e)) }
        res.use {
            val body = it.body
            if (!it.isSuccessful || body == null) throw ApiException(if (it.code == 403 || it.code == 401) EXPIRED else "The server did not send that.", it.code)
            try { return block(body.byteStream(), body.contentLength()) } catch (e: ApiException) { throw e } catch (e: IOException) { throw ApiException(UNREACHABLE) }
        }
    }

    // ---- mail files (internal/webui/mail.go) ----

    /** Reads the file [part] of the message [id]: a signed request, the stream and its length to [block]. */
    fun <T> mailFile(creds: Creds, id: String, part: String, block: (InputStream, Long) -> T): T {
        val path = target("/phe/mail/file", "id" to id, "part" to part)
        val req = Request.Builder().url(address.url(path)).header("X-Phe-Auth", Signer.header(creds, "GET", path, ByteArray(0))).build()
        val res = try { http.newCall(req).execute() } catch (e: IOException) { throw ApiException(unreachable(e)) }
        res.use {
            val body = it.body
            if (!it.isSuccessful || body == null) {
                val said = try { JSONObject(body?.string().orEmpty()).optString("error") } catch (e: Exception) { "" }
                throw ApiException(said.ifEmpty { "The server did not send that." }, it.code)
            }
            try { return block(body.byteStream(), body.contentLength()) } catch (e: ApiException) { throw e } catch (e: IOException) { throw ApiException(UNREACHABLE) }
        }
    }

    /** Sends [files] to go with a message being written; each as the server holds it for a while (its id goes in `mail.send`). */
    fun mailUpload(creds: Creds, files: List<Upload>): List<MailFile> {
        val form = MultipartBody.Builder().setType(MultipartBody.FORM)
        for (f in files) form.addFormDataPart("file", f.name, object : RequestBody() {
            override fun contentType(): MediaType? = f.type.toMediaTypeOrNull()
            override fun contentLength() = f.length
            override fun writeTo(sink: BufferedSink) { f.open().use { sink.writeAll(it.source()) } }
        })
        val j = send(creds, "POST", "/phe/mail/upload", form.build(), null)
        return j.optJSONArray("files").objects().map { MailFile(it.text("id"), it.text("name"), it.optLong("size")) }
    }

    /** Sends a form with one file in it as its part [part] (the catalogue's uploads); the server's answer. */
    fun form(creds: Creds, path: String, fields: List<Pair<String, String>>, part: String, file: Upload): JSONObject {
        val form = MultipartBody.Builder().setType(MultipartBody.FORM)
        for ((k, v) in fields) form.addFormDataPart(k, v)
        form.addFormDataPart(part, file.name, object : RequestBody() {
            override fun contentType(): MediaType? = file.type.toMediaTypeOrNull()
            override fun contentLength() = file.length
            override fun writeTo(sink: BufferedSink) { file.open().use { sink.writeAll(it.source()) } }
        })
        return send(creds, "POST", path, form.build(), null)
    }

    /** The whole address of a ticket's address, for another app to open (a video player). */
    fun absolute(address: String): String = this.address.url(address).toString()

    // ---- files (internal/webui/files.go) ----

    /** What is in the folder [path] ("" is the top of Files). */
    fun files(creds: Creds, path: String): List<FileEntry> =
        call(creds, "GET", target("/phe/files", "path" to path)).optJSONArray("entries").objects().map(FileEntry::of)

    /** An address that opens the file for 12 hours without a signature; with [download] it is sent as a file to keep. */
    fun fileTicket(creds: Creds, path: String, download: Boolean = false): String =
        call(creds, "POST", "/phe/files/ticket", JSONObject().put("path", path)).optString("url") + if (download) "&dl=1" else ""

    /** Sends [files] into the folder [dir]; the names they were saved under. */
    fun upload(creds: Creds, dir: String, files: List<Upload>): List<String> {
        val form = MultipartBody.Builder().setType(MultipartBody.FORM)
        for (f in files) form.addFormDataPart("file", f.name, object : RequestBody() {
            override fun contentType(): MediaType? = f.type.toMediaTypeOrNull()
            override fun contentLength() = f.length
            override fun writeTo(sink: BufferedSink) { f.open().use { sink.writeAll(it.source()) } }
        })
        val j = send(creds, "POST", target("/phe/files/upload", "path" to dir), form.build(), null)
        return j.optJSONArray("saved").objects().map { it.text("name") }
    }

    fun makeFolder(creds: Creds, path: String) { call(creds, "POST", "/phe/files/mkdir", JSONObject().put("path", path)) }

    // ---- photos (internal/webui/photos.go) ----

    /** A page of the timeline, or of [album]: 150 photos older than [before] (a photo's `taken`), newest first. */
    fun photos(creds: Creds, before: String = "", album: PhotoAlbum? = null): PhotoPage {
        val j = if (album == null) call(creds, "GET", target("/phe/photos", "n" to "150", "before" to before))
            else call(creds, "GET", target("/phe/photos/album", "n" to "150", "src" to album.src, "id" to album.id, "before" to before))
        return PhotoPage(j.optJSONArray("items").objects().map(Photo::of), j.optBoolean("more"), j.text("ticket"))
    }

    /** The albums, and the ticket that opens their covers. */
    fun albums(creds: Creds): Pair<List<PhotoAlbum>, String> =
        call(creds, "GET", "/phe/photos/albums").let { it.optJSONArray("albums").objects().map(PhotoAlbum::of) to it.text("ticket") }

    /** The folders of Files that show in Photos. */
    fun photoFolders(creds: Creds): List<String> = call(creds, "GET", "/phe/photos/folders").optJSONArray("folders").strings()

    /** Owner only. */
    fun setPhotoFolders(creds: Creds, folders: List<String>): List<String> =
        call(creds, "POST", "/phe/photos/folders", JSONObject().put("folders", JSONArray(folders))).optJSONArray("folders").strings()

    /**
     * A picture's address: [size] "thumb", "preview" or "" for the original (a photo folder's files have one size); a
     * video's own address is its original with [video].
     */
    fun photoAddress(ticket: String, src: String, id: String, size: String = "thumb", video: Boolean = false): String =
        target("/phe/photos/img", "t" to ticket, "src" to src, "id" to id, "size" to (if (src == "f") "" else size), "video" to (if (video && size.isEmpty()) "1" else ""))

    // ---- feeds (internal/webui/feeds.go) ----

    fun feeds(creds: Creds): Feeds {
        val j = call(creds, "GET", "/phe/feeds")
        val errors = j.optJSONObject("errors")
        return Feeds(j.optJSONArray("feeds").objects().map { Feed(it.text("url"), it.text("title")) }, j.optJSONArray("posts").objects().map(Post::of),
            errors?.keys()?.asSequence()?.associateWith { errors.optString(it) } ?: emptyMap())
    }

    fun feedMarks(creds: Creds): FeedMarks =
        call(creds, "GET", "/phe/feeds/state").let { FeedMarks(it.optJSONArray("read").strings().toSet(), it.optJSONArray("starred").strings().toSet()) }

    /** [op]: read, unread, star or unstar. */
    fun markPosts(creds: Creds, op: String, ids: Collection<String>) {
        // the server takes up to 3000 ids at once
        for (part in ids.chunked(3000)) call(creds, "POST", "/phe/feeds/mark", JSONObject().put("op", op).put("ids", JSONArray(part)))
    }

    // ---- devices (internal/webui: pairing) ----

    /** A single-use code for another device, which may then do what [access] says (`admin`: a server from before the lists reads only that). */
    fun pairCode(creds: Creds, access: Access): PairCode =
        call(creds, "POST", "/phe/pair/code", access.json().put("admin", access.manage)).let { PairCode(it.text("code"), it.optInt("ttl"), Access.of(it), it.text("fingerprint")) }

    /** Sets what the device [id] may do; returns it as the server kept it. */
    fun setAccess(creds: Creds, id: String, access: Access): Access = Access.of(call(creds, "PUT", "/phe/devices/" + id + "/access", access.json()))

    // ---- the board (internal/webui/host.go): only for a device that can manage it, only where the server has a host manager ----

    /** What the board's processor, memory and processes are doing now. */
    fun usage(creds: Creds): Usage = Usage.of(call(creds, "GET", "/phe/host/usage"))

    // ---- music (internal/webui/files.go, internal/files/music.go) ----

    /** Every song in the owner's files. A song is played from its file's address ([fileTicket]). */
    fun music(creds: Creds): List<Track> = call(creds, "GET", "/phe/music").optJSONArray("tracks").objects().map(Track::of)

    /** Hands the songs at [paths] to [device], to play from song [index]. True when that device is connected and plays at once. */
    fun musicCast(creds: Creds, device: String, paths: List<String>, index: Int): Boolean =
        call(creds, "POST", "/phe/music/cast", JSONObject().put("device", device).put("paths", JSONArray(paths)).put("index", index)).optBoolean("live")

    /**
     * Music another device sent to this one while it was not connected, or null. The server hands it out once and keeps it
     * ten minutes; how long ago it was sent is told by the server's own clock (the answer's Date), not this phone's.
     */
    fun musicRemote(creds: Creds): Handover? {
        var now = 0L
        val j = send(creds, "GET", "/phe/music/remote", null, ByteArray(0)) { now = it.headers.getDate("Date")?.time ?: 0L }
        return j.optJSONObject("cast")?.let { Handover.of(it, now) }
    }

    companion object {
        const val EXPIRED = "That could not be opened any more. Go back and open it again."
        const val UNREACHABLE = "Could not reach the server. Check the address and your connection."
        const val BAD_RECOVERY = "That recovery code did not work. Check it and try again."
        const val TOO_MANY = "Too many attempts. Wait a minute and try again."

        /**
         * The server answered with a certificate this phone does not trust: it has a new one (a server that makes its own
         * and was set up again), the certificate ran out, it is for another name, or something else answers at this address.
         */
        const val UNTRUSTED = "This phone does not trust the certificate the server showed, so nothing was sent to it. " +
            "The server may have a new certificate, or this may not be your server. " +
            "If your server makes its own certificate, install its current one on this phone; otherwise check the address."

        /**
         * Why a connection was not made, in words. The app trusts what the phone trusts (its own authorities and the ones
         * the user installed, res/xml/network_security_config.xml) and has no way to accept anything else: a certificate that
         * is not trusted ends the connection before anything is sent, and is said as that, not as a server that is away.
         */
        fun unreachable(e: Throwable): String {
            var c: Throwable? = e
            while (c != null) {
                if (c is java.security.cert.CertificateException || c is java.security.cert.CertPathValidatorException || c is javax.net.ssl.SSLPeerUnverifiedException) return UNTRUSTED
                c = if (c.cause === c) null else c.cause
            }
            return UNREACHABLE
        }
    }
}
