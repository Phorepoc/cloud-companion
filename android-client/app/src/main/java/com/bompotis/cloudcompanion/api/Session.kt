// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.api

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Deferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.async
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import okhttp3.OkHttpClient
import java.util.concurrent.CopyOnWriteArrayList

/** Where the server's address and this device's key are kept between runs. */
interface CredentialStore {
    class Saved(val address: String, val creds: Creds)
    fun load(): Saved?
    fun save(address: String, creds: Creds)
    fun clear()
}

/**
 * The app's single connection to its server and what is known about it, as web/src/cloud.ts is for the web app: sign-in,
 * the socket with its reconnects, hub requests, the web API. Everything here runs, and every listener is called, on
 * [scope]'s dispatcher (the main thread in the app).
 */
class Session(private val store: CredentialStore, private val http: OkHttpClient, private val scope: CoroutineScope, private val deviceName: String) {
    enum class Status { SIGNED_OUT, OFFLINE, CONNECTING, ONLINE }

    interface Listener {
        /** [status], [error], [admin] or [has] changed. */
        fun onSession() {}
        /** Something changed on the server in a topic this app follows (docs/nodes.md). */
        fun onEvent(event: Event) {}
        /** A frame of the cloud browser (page, tile, layers, regions, focus, done, dialog, download, tabs, error). */
        fun onFrame(frame: Frame) {}
    }

    var status = Status.SIGNED_OUT; private set
    /** Why the app is not connected, in words for the user; "" when it is, or was never tried. */
    var error = ""; private set
    var admin = false; private set
    var features: List<String> = emptyList(); private set
    var has = ServerHas(); private set
    var address: ServerAddress? = null; private set
    var creds: Creds? = null; private set

    private val listeners = CopyOnWriteArrayList<Listener>()
    private var socket: CloudSocket? = null
    private var connecting: Deferred<Unit>? = null
    private var retry = 0
    private var retryJob: Job? = null
    private var active = false

    fun addListener(l: Listener) { listeners.addIfAbsent(l) }
    fun removeListener(l: Listener) { listeners.remove(l) }
    private fun changed() = listeners.forEach { it.onSession() }

    /** At start: what was saved by an earlier run. */
    fun restore() {
        val saved = try { store.load() } catch (e: Exception) { null } ?: return
        address = try { ServerAddress.parse(saved.address) } catch (e: ServerAddress.Invalid) { return }
        creds = saved.creds
        status = Status.OFFLINE
    }

    /**
     * Whether the app is in use: a screen of it is in view, or its music plays. The connection is kept, and tried again
     * when it drops, only while it is: nothing else runs in the background.
     */
    fun setActive(on: Boolean) {
        if (active == on) return
        active = on
        if (on) {
            if (status == Status.OFFLINE) { retry = 0; reconnectSoon(0) }
        } else {
            retryJob?.cancel()
            socket?.close()
            socket = null
            if (status == Status.ONLINE || status == Status.CONNECTING) { status = Status.OFFLINE; changed() }
        }
    }

    // ---- sign-in ----

    /** Pairs with a one-time code (the same code as for a browser: `phecloud paircode`, or Settings, Pair a new device). */
    suspend fun pair(server: ServerAddress, code: String) {
        drop()
        status = Status.CONNECTING; error = ""; changed()
        val s = CloudSocket(http, server)
        try {
            val w = s.connect(null, code.trim().uppercase(), deviceName)
            val key = w.key ?: throw ApiException("The server's answer was not understood.")
            adopt(server, Creds(w.dev, key))
            opened(s, w)
        } catch (e: Exception) {
            s.close()
            status = Status.SIGNED_OUT; error = e.message ?: Rest.UNREACHABLE; changed()
            throw e
        }
    }

    /** Whether the server's owner has a password, so that signing in with it can be offered. */
    suspend fun hasPassword(server: ServerAddress): Boolean = withContext(Dispatchers.IO) { Rest(http, server).hasPassword() }

    /** Signs in with the owner's user name and password; a server with two-step verification answers with the second step. */
    suspend fun signIn(server: ServerAddress, username: String, password: String): Rest.Login.SecondStep? {
        val r = withContext(Dispatchers.IO) { Rest(http, server).passwordLogin(username, password, deviceName) }
        if (r is Rest.Login.SecondStep) return r
        drop()
        adopt(server, (r as Rest.Login.Done).creds)
        connect()
        return null
    }

    /** The second step: the 6-digit code of an authenticator app. */
    suspend fun signInCode(server: ServerAddress, ticket: String, code: String) {
        val c = withContext(Dispatchers.IO) { Rest(http, server).totpLogin(ticket, code.trim(), deviceName) }
        drop()
        adopt(server, c)
        connect()
    }

    /** Whether the server has an owner with a recovery code, and passkeys. A server that does not say has none. */
    suspend fun owner(server: ServerAddress): Rest.Owner = withContext(Dispatchers.IO) {
        try { Rest(http, server).owner() } catch (e: ApiException) { if (e.status == 0) throw e else Rest.Owner(false, 0) }
    }

    /** Signs in with the owner's recovery code, which is used up by it; returns the new code, to be shown once. */
    suspend fun signInRecovery(server: ServerAddress, code: String): String {
        val (c, next) = withContext(Dispatchers.IO) { Rest(http, server).recoverLogin(code.trim(), deviceName) }
        drop()
        adopt(server, c)
        connect()
        return next
    }

    private fun adopt(server: ServerAddress, c: Creds) {
        address = server
        creds = c
        store.save(server.text, c)
    }

    /** Forgets the server on this device. The device stays in the server's list until an admin removes it there. */
    fun signOut(why: String = "") {
        drop()
        store.clear()
        creds = null
        address = null
        admin = false
        has = ServerHas()
        status = Status.SIGNED_OUT
        error = why
        changed()
    }

    private fun drop() {
        retryJob?.cancel()
        connecting?.cancel()
        connecting = null
        socket?.close()
        socket = null
    }

    // ---- the connection ----

    /** Returns once the app is connected; throws [ApiException] when the server cannot be reached or refuses. */
    suspend fun connect() {
        if (status == Status.ONLINE) return
        connecting?.let { return it.await() }
        val server = address
        val c = creds
        if (server == null || c == null) throw ApiException("This app is not connected to a server.")
        val job = scope.async {
            status = Status.CONNECTING; changed()
            val s = CloudSocket(http, server)
            try {
                opened(s, s.connect(c, name = deviceName))
            } catch (e: Exception) {
                s.close()
                if (e.message == REVOKED) { connecting = null; removed(); throw ApiException(error) }
                status = Status.OFFLINE; error = e.message ?: Rest.UNREACHABLE; changed()
                throw e
            }
        }
        connecting = job
        try { job.await() } finally { if (connecting === job) connecting = null }
    }

    private fun opened(s: CloudSocket, w: Welcome) {
        socket = s
        admin = w.admin
        features = w.features
        retry = 0
        s.onFrame = { f -> scope.launch { if (socket === s) frame(f) } }
        s.onClosed = { scope.launch { if (socket === s) { socket = null; status = Status.OFFLINE; error = LOST; changed(); reconnectSoon() } } }
        status = Status.ONLINE; error = ""
        // this device follows what changes on the server, and lets the owner's other devices play music on it while
        // it is connected (docs/nodes.md): the server then sends that music at once, so nothing is polled for
        s.send("node", mapOf("caps" to listOf("media.play"), "sync" to listOf("sms", "contacts"), "info" to mapOf("os" to "Android", "app" to "Cloud Companion")), false)
        changed()
        scope.launch { ask(s) }
    }

    private fun frame(f: Frame) {
        when (f.str("t")) {
            "event" -> Event.of(f).let { e -> listeners.forEach { it.onEvent(e) } }
            "error" -> if (f.str("msg") == REVOKED) removed() else listeners.forEach { it.onFrame(f) }
            "pong", "nodelist", "sessionlist", "sent" -> {}
            else -> listeners.forEach { it.onFrame(f) }
        }
    }

    // This device was removed from the server: its key is useless, so it is forgotten and the app goes back to connecting.
    private fun removed() = signOut("This app was signed out from another device. Connect it again to keep using it.")

    // The server went away (restarted for a backup or an update, or the network dropped): connect again, after 1 s, then
    // less often up to every 30 s, until it answers, for as long as a screen is in view.
    private fun reconnectSoon(first: Long = -1) {
        retryJob?.cancel()
        if (creds == null || !active) return
        val wait = if (first >= 0) first else minOf(30_000L, 1000L shl minOf(retry++, 5))
        retryJob = scope.launch {
            delay(wait)
            if (status != Status.OFFLINE || creds == null) return@launch
            try { connect() } catch (e: Exception) { if (status == Status.OFFLINE) reconnectSoon() }
        }
    }

    /** Connect again now (the "Try again" of a screen that says the server cannot be reached). */
    fun retryNow() { if (status == Status.OFFLINE) { retry = 0; reconnectSoon(0) } }

    // which optional parts the server has: each asked on its own route, a failed question leaves the part listed
    private suspend fun ask(s: CloudSocket) {
        val c = creds ?: return
        val server = address ?: return
        val rest = Rest(http, server)
        suspend fun configured(path: String, field: String): Boolean = try {
            withContext(Dispatchers.IO) { rest.call(c, "GET", path) }.optBoolean(field, true)
        } catch (e: Exception) { true }
        val hub = try { s.hub("events.list", mapOf("from" to "2000-01-01T00:00:00Z", "to" to "2000-01-01T00:00:01Z")); true } catch (e: ApiException) { !Regex("not set up").containsMatchIn(e.message.orEmpty()) }
        val browser = configured(if (admin) "/phe/browser/settings" else "/phe/browser/ticket", "configured")
        val android = if (admin) configured("/phe/android/ticket", "configured") else true
        val board = if (admin) configured("/phe/host", "available") else true
        if (socket !== s) return
        has = ServerHas(board = board, browser = browser, android = android, hub = hub)
        changed()
    }

    // ---- requests ----

    /** One request to the personal hub (contacts, calendar, mail). */
    suspend fun hub(op: String, fields: Map<String, Any?> = emptyMap()): Frame {
        connect()
        val s = socket ?: throw ApiException("Not connected to the server.")
        return s.hub(op, fields)
    }

    /** A frame of the cloud browser, for the current view. Returns false when the app is not connected. */
    fun send(type: String, fields: Map<String, Any?> = emptyMap()): Boolean = socket?.send(type, fields) ?: false

    /** A request about the account itself (the list of devices, signing one out): no view goes with it. */
    fun request(type: String, fields: Map<String, Any?> = emptyMap()): Boolean = socket?.send(type, fields, false) ?: false

    /** The cloud browser's view (tab) later frames are about. */
    var view: Int
        get() = socket?.view ?: 1
        set(v) { socket?.view = v }

    /** Work that must end even when the screen that started it has gone (a deletion whose Undo was not taken). */
    fun later(block: suspend () -> Unit) { scope.launch { try { block() } catch (e: ApiException) { /* the next load shows what is there */ } } }

    /** A call of the web API signed by this device, off the main thread. */
    suspend fun <T> api(block: (Rest, Creds) -> T): T {
        val server = address
        val c = creds
        if (server == null || c == null) throw ApiException("This app is not connected to a server.")
        return withContext(Dispatchers.IO) { block(Rest(http, server), c) }
    }

    /** The web API of the server this app is connected to, for what reads a ticket's address on a thread of its own (pictures). */
    fun rest(): Rest? = address?.let { Rest(http, it) }

    companion object {
        const val LOST = "The connection to the server was lost. Trying again…"
    }
}
