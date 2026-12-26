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

/** A timer that still goes off while the phone sleeps (an Android alarm): what looks after the connection that waits. */
interface Wake {
    /** Calls [run] once, [afterMs] from now or later; a timer of the same [name] set before is dropped. */
    fun set(name: String, afterMs: Long, run: () -> Unit)
    fun cancel(name: String)
}

/**
 * The app's single connection to its server and what is known about it, as web/src/cloud.ts is for the web app: sign-in,
 * the socket with its reconnects, hub requests, the web API. Everything here runs, and every listener is called, on
 * [scope]'s dispatcher (the main thread in the app).
 */
class Session(
    private val store: CredentialStore, private val http: OkHttpClient, private val scope: CoroutineScope, private val deviceName: String,
    private val alarms: Wake? = null, private val pace: Pace = Pace({ null }, { _, _ -> }), private val random: () -> Double = Math::random,
    private val times: Times = Times(),
) {
    /**
     * The session's waits, in milliseconds. [ping]: between two questions to a connection in use; [answer]: how long an
     * answer may take before the connection counts as gone; [settle]: what a network that just came up is given before it
     * is used; [waits]: between the tries for a server that stays away while the app only waits; [second]: a second of [Pace].
     */
    class Times(
        val ping: Long = 30_000L, val answer: Long = 10_000L, val settle: Long = 1500L,
        val waits: List<Long> = listOf(5_000L, 15_000L, 30_000L, 60_000L, 120_000L, 300_000L, 600_000L), val second: Long = 1000L,
    )

    enum class Status { SIGNED_OUT, OFFLINE, CONNECTING, ONLINE }

    interface Listener {
        /** [status], [error], [access] or [has] changed. */
        fun onSession() {}
        /** Something changed on the server in a topic this app follows (docs/nodes.md). */
        fun onEvent(event: Event) {}
        /** A frame of the cloud browser (page, tile, layers, regions, focus, done, dialog, download, tabs, error). */
        fun onFrame(frame: Frame) {}
    }

    var status = Status.SIGNED_OUT; private set
    /** Why the app is not connected, in words for the user; "" when it is, or was never tried. */
    var error = ""; private set
    /** What this device may do, as the server said last. */
    var access = Access.UNKNOWN; private set
    var features: List<String> = emptyList(); private set
    /** Whether the server keeps a list of what each device may do; one from before them only knows who can manage it. */
    val lists: Boolean get() = Access.FEATURE in features
    var has = ServerHas(); private set
    var address: ServerAddress? = null; private set
    var creds: Creds? = null; private set

    private val listeners = CopyOnWriteArrayList<Listener>()
    private var socket: CloudSocket? = null
    private var connecting: Deferred<Unit>? = null
    private var retry = 0
    private val timers = HashMap<String, Job>()
    private var inUse = false
    private var stay = false
    private var networkUp = true
    private var follows: Set<String> = emptySet()
    private val watched = HashMap<String, Int>()
    private var beating = false // the server was asked for beats on this connection
    private var beats = 0L
    private var quiet = false   // the connection went quiet while it waited: if a new one works, the pace was too slow
    private val active get() = inUse || stay
    /** Connected for what may arrive, with no screen in view: looked after as rarely as can be, by timers that outlast sleep. */
    private val waiting get() = stay && !inUse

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
     * when it drops, while it is in use or asked to stay connected ([stayConnected]); otherwise nothing runs.
     */
    fun setActive(on: Boolean) {
        if (inUse == on) return
        inUse = on
        modeChanged()
    }

    /** Whether the connection stays while the app is not in use, for what arrives then (the user's choice, off at first). */
    fun stayConnected(on: Boolean) {
        if (stay == on) return
        stay = on
        modeChanged()
    }

    /** The topics the server tells this device about beyond those its screens need: those the user is notified of. */
    fun follow(topics: Set<String>) {
        val before = topics()
        follows = topics
        if (topics() != before) socket?.let { announce(it) }
    }

    /**
     * A screen in view needs the server's word about [topic] ("chat"), or needs it no more. The screens are counted: the
     * one that is left does not take the topic from the one that follows it.
     */
    fun watch(topic: String, on: Boolean) {
        val before = topics()
        val n = (watched[topic] ?: 0) + if (on) 1 else -1
        if (n > 0) watched[topic] = n else watched.remove(topic)
        if (topics() != before) socket?.let { announce(it) }
    }

    private fun topics() = (follows + watched.keys).sorted()

    /** Whether the phone has a network at all, as far as the app was told ([network]). */
    val hasNetwork: Boolean get() = networkUp

    /**
     * Whether the phone has a network. Without one nothing is tried; when one is there again, or another one took its
     * place (the connection through the old one is dead), the server is connected to at once.
     */
    fun network(up: Boolean) {
        if (networkUp == up) return
        networkUp = up
        if (!up) {
            quiet = false
            stopTimers()
            socket?.abandon()
            socket = null
            if (status == Status.ONLINE || status == Status.CONNECTING) { status = Status.OFFLINE; error = NO_NETWORK; changed() }
        } else if (active && status == Status.OFFLINE) {
            retry = 0
            reconnectSoon(times.settle)
        }
    }

    private fun modeChanged() {
        if (!active) {
            stopTimers()
            socket?.close()
            socket = null
            if (status == Status.ONLINE || status == Status.CONNECTING) { status = Status.OFFLINE; changed() }
            return
        }
        when (status) {
            Status.OFFLINE -> { retry = 0; reconnectSoon(0) } // in view: now; left: the next try moves to a timer that outlasts sleep
            Status.ONLINE -> keep()
            else -> {}
        }
    }

    // ---- timers: the app's own while it is in use, alarms while it waits ----

    private fun timer(name: String, ms: Long, run: () -> Unit) {
        stop(name)
        val a = alarms
        if (waiting && a != null && ms > 0) a.set(name, ms) { scope.launch { run() } }
        else timers[name] = scope.launch { delay(ms); timers.remove(name); run() }
    }

    private fun stop(name: String) {
        timers.remove(name)?.cancel()
        alarms?.cancel(name)
    }

    private fun stopTimers() = listOf("retry", "ping", "pong", "beat").forEach { stop(it) }

    // ---- keeping the connection: is it still there? ----
    //
    // In use, the app asks every 30 s (a ping) and expects any word within 10 s. While it waits, the server sends a beat at
    // the pace this app asks for (Pace) and the app only answers: an arriving frame wakes a sleeping phone, a timer of the
    // app's own would not be on time. An alarm a little after each beat is due finds the connection that went quiet. A
    // server from before beats is pinged at the same pace instead.

    private fun keep() {
        listOf("ping", "pong", "beat").forEach { stop(it) }
        val s = socket ?: return
        if (!waiting) {
            if (beating) { beating = false; s.send("beat", mapOf("every" to 0), false) }
            pingLater(s)
        } else if ("beat" in features) {
            beating = true
            s.send("beat", mapOf("every" to pace.seconds), false)
            watchBeat(s)
        } else pingLater(s)
    }

    private fun pingLater(s: CloudSocket) {
        timer("ping", if (waiting) pace.seconds * times.second else times.ping) {
            if (socket !== s) return@timer
            val mark = s.heard
            s.send("ping", emptyMap(), false)
            timer("pong", times.answer) {
                if (socket !== s) return@timer
                if (s.heard == mark) return@timer lost(s)
                if (waiting) pace.arrived()
                pingLater(s)
            }
        }
    }

    private fun watchBeat(s: CloudSocket) {
        val mark = beats
        timer("beat", pace.seconds * times.second + times.answer) { if (socket === s && beats == mark) lost(s) }
    }

    private fun beat() {
        beats++
        val s = socket ?: return
        if (!waiting || !beating) return
        if (pace.arrived()) s.send("beat", mapOf("every" to pace.seconds), false)
        watchBeat(s)
    }

    // The connection stopped answering: it is let go and a new one opened at once. One that works says the server and the
    // network are there, so it was the idle connection that something in between dropped.
    private fun lost(s: CloudSocket) {
        if (socket !== s) return
        quiet = waiting
        stopTimers()
        s.abandon()
        socket = null
        status = Status.OFFLINE; error = LOST; changed()
        retry = 0
        reconnectSoon(0)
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

    /** Forgets the server on this device. The device stays in the server's list until it is signed out there. */
    fun signOut(why: String = "") {
        drop()
        store.clear()
        creds = null
        address = null
        access = Access.UNKNOWN
        has = ServerHas()
        status = Status.SIGNED_OUT
        error = why
        changed()
    }

    private fun drop() {
        stopTimers()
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
        if (!active) return s.close() // the app was left while this was on its way
        socket = s
        access = w.access
        features = w.features
        retry = 0
        beating = false
        if (quiet) { quiet = false; pace.dropped() }
        s.onFrame = { f -> scope.launch { if (socket === s) frame(f) } }
        s.onClosed = { scope.launch { if (socket === s) { socket = null; stopTimers(); status = Status.OFFLINE; error = LOST; changed(); reconnectSoon() } } }
        status = Status.ONLINE; error = ""
        announce(s)
        keep()
        changed()
        scope.launch { ask(s) }
    }

    // this device follows what changes on the server, and lets the owner's other devices play music on it while
    // it is connected (docs/nodes.md): the server then sends that music at once, so nothing is polled for
    private fun announce(s: CloudSocket) {
        s.send("node", mapOf("caps" to listOf("media.play"), "sync" to listOf("sms", "contacts") + topics(), "info" to mapOf("os" to "Android", "app" to "Cloud Companion")), false)
    }

    private fun frame(f: Frame) {
        when (f.str("t")) {
            "event" -> Event.of(f).let { e -> listeners.forEach { it.onEvent(e) } }
            "error" -> if (f.str("msg") == REVOKED) removed() else listeners.forEach { it.onFrame(f) }
            "beat" -> beat()
            // what this device may do was changed on another one: the screens follow, and what is there now is asked again
            "access" -> { access = Access.of(f); changed(); socket?.let { s -> scope.launch { ask(s) } } }
            "pong", "sessionlist", "sent" -> {}
            else -> listeners.forEach { it.onFrame(f) }
        }
    }

    // This device was removed from the server: its key is useless, so it is forgotten and the app goes back to connecting.
    private fun removed() = signOut("This app was signed out from another device. Connect it again to keep using it.")

    // The server went away (restarted for a backup or an update, or the network dropped): connect again until it answers.
    // In use: after 1 s, then less often up to every 30 s. While the app only waits, a server that stays away must not
    // cost the battery: after 5 s, then ever less often up to every 10 minutes, each a little early or late so that
    // phones do not all come back in the same second. Android rings such an alarm up to three quarters of the wait
    // late, so the rarest tries are 10 to 18 minutes apart. Without a network nothing is tried ([network]).
    private fun reconnectSoon(first: Long = -1, anyway: Boolean = false) {
        stop("retry")
        if (creds == null || !active || !(networkUp || anyway)) return
        val wait = when {
            first >= 0 -> first
            waiting -> (times.waits[minOf(retry++, times.waits.lastIndex)] * (0.8 + 0.4 * random())).toLong()
            else -> minOf(30_000L, 1000L shl minOf(retry++, 5))
        }
        timer("retry", wait) {
            if (status != Status.OFFLINE || creds == null) return@timer
            scope.launch { try { connect() } catch (e: Exception) { if (status == Status.OFFLINE) reconnectSoon() } }
        }
    }

    /** Connect again now (the "Try again" of a screen that says the server cannot be reached). */
    fun retryNow() { if (status == Status.OFFLINE) { retry = 0; reconnectSoon(0, anyway = true) } }

    // which optional parts the server has: each asked on its own route, a failed question leaves the part listed
    private suspend fun ask(s: CloudSocket) {
        val c = creds ?: return
        val server = address ?: return
        val rest = Rest(http, server)
        suspend fun configured(path: String, field: String): Boolean = try {
            withContext(Dispatchers.IO) { rest.call(c, "GET", path) }.optBoolean(field, true)
        } catch (e: Exception) { true }
        val hub = try { s.hub("events.list", mapOf("from" to "2000-01-01T00:00:00Z", "to" to "2000-01-01T00:00:01Z")); true } catch (e: ApiException) { !Regex("not set up").containsMatchIn(e.message.orEmpty()) }
        val browser = configured(if (access.manage) "/phe/browser/settings" else "/phe/browser/ticket", "configured")
        val android = if (access.may("android")) configured("/phe/android/ticket", "configured") else true
        val board = if (access.manage) configured("/phe/host", "available") else true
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

    /**
     * One request about the chats of the server's connections (docs/nodes.md, Chat history): list, thread, send, read or
     * conns. The server answers a device that follows "chat" ([follow], [watch]).
     */
    suspend fun chat(op: String, fields: Map<String, Any?> = emptyMap()): Frame {
        connect()
        val s = socket ?: throw ApiException("Not connected to the server.")
        return s.ask("chat", fields + mapOf("op" to op))
    }

    /** The stored text messages after the one numbered [after]; -1 asks only where they end now (`last`). */
    suspend fun smsHistory(after: Long, limit: Int = 200): Frame {
        connect()
        val s = socket ?: throw ApiException("Not connected to the server.")
        return s.ask("smshistory", mapOf("after" to after, "limit" to limit))
    }

    /** One request about push for other apps (docs/nodes.md): add, remove, list or min. */
    suspend fun appPush(op: String, fields: Map<String, Any?> = emptyMap()): Frame {
        connect()
        val s = socket ?: throw ApiException("Not connected to the server.")
        return s.ask("apppush", fields + mapOf("op" to op))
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
        const val NO_NETWORK = "This phone has no network connection."

    }
}
