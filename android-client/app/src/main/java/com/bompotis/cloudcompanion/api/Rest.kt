// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.api

import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import org.json.JSONObject
import java.io.IOException

/** The server refused something, or could not be reached; [message] is what the user is told. */
class ApiException(message: String, val status: Int = 0) : IOException(message)

/** The web API: JSON over HTTP, as the web app calls it (web/src/cloud.ts). Every call blocks: call it off the main thread. */
class Rest(private val http: OkHttpClient, private val address: ServerAddress) {
    private val json = "application/json".toMediaType()

    /** A call signed with the device's key (internal/webui/auth.go, v2). */
    fun call(creds: Creds, method: String, path: String, body: JSONObject? = null): JSONObject = send(creds, method, path, body)

    /** A call anyone may make: the sign-in routes. */
    fun open(method: String, path: String, body: JSONObject? = null): JSONObject = send(null, method, path, body)

    private fun send(creds: Creds?, method: String, path: String, body: JSONObject?): JSONObject {
        val url = address.url(path)
        val bytes = body?.toString()?.toByteArray() ?: ByteArray(0)
        val req = Request.Builder().url(url).method(method, if (method == "GET") null else bytes.toRequestBody(json))
        if (creds != null) {
            val target = url.encodedPath + (url.encodedQuery?.let { "?$it" } ?: "")
            req.header("X-Phe-Auth", Signer.header(creds, method, target, bytes))
        }
        val res = try { http.newCall(req.build()).execute() } catch (e: IOException) { throw ApiException(UNREACHABLE) }
        res.use {
            val text = try { it.body?.string().orEmpty() } catch (e: IOException) { throw ApiException(UNREACHABLE) }
            val j = try { JSONObject(text) } catch (e: Exception) { JSONObject() }
            if (!it.isSuccessful) throw ApiException(j.optString("error").ifEmpty { "The server did not accept that." }, it.code)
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
                    c.optBoolean("last_failed"))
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

    companion object {
        const val UNREACHABLE = "Could not reach the server. Check the address and your connection."
    }
}
