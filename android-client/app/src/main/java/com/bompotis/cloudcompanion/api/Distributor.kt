// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.api

import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withTimeoutOrNull

/**
 * Push for other apps: this app as a UnifiedPush distributor (specification AND_3.1.0). The apps on the phone register
 * here; each registration gets an address at the person's own server (docs/nodes.md, Push for other apps), and what the
 * app's server sends there arrives over the connection this app keeps anyway and is handed to the app as it came. This
 * app cannot read it: its sender encrypted it for the app.
 *
 * Nothing here touches Android: [Apps] is where the broadcasts to the apps go, [Regs] where the registrations are kept.
 */
class Distributor(private val session: Session, private val regs: Regs, private val apps: Apps, private val scope: CoroutineScope) : Session.Listener {
    /**
     * A registration of an app. [token] is the app's own name for it, a secret between the app and this one; [reg] is the
     * server's, the end of its address ("" while the server has not given one). [about] is what the app says it is for.
     */
    data class Reg(val token: String, val app: String, val reg: String, val vapid: String, val about: String, val created: Long, val last: Long = 0)

    /** What is kept between runs. */
    interface Regs {
        fun all(): List<Reg>
        fun put(r: Reg)
        fun remove(token: String)
        /** Whether the person was told that [app] uses this; [know] notes that they were, or that they are to be told again. */
        fun known(app: String): Boolean
        fun know(app: String, told: Boolean = true)
        /** Notes a message's number; false when it was noted before (the server sends one again until it hears it arrived). */
        fun fresh(mid: Long): Boolean
        /** The server still has registrations to take away, from when this was switched off without a connection. */
        var purge: Boolean
        fun forget()
    }

    /** The apps on the phone. Each call is a broadcast to one app, as the specification names them. */
    interface Apps {
        fun endpoint(app: String, token: String, url: String, id: String)
        fun message(app: String, token: String, body: ByteArray, id: String)
        fun failed(app: String, token: String, reason: String)
        fun unregistered(app: String, token: String)
        fun unavailable(app: String, token: String)
        fun installed(app: String): Boolean
        /** An app uses this for the first time: the person is told, once. */
        fun joined(app: String)
        /** The least urgent message wanted in the state the phone is in: very-low, low, normal or high. */
        fun wanted(): String
    }

    var on = false; private set
    private var wasOnline = false
    private val one = Mutex()
    private var ids = 0L

    /** Called once, when the app starts: goes on where the person left it. */
    fun start(enabled: Boolean) {
        session.addListener(this)
        on = enabled
        wasOnline = session.status == Session.Status.ONLINE
        if (wasOnline && (on || regs.purge)) scope.launch { settle() }
    }

    /** The person switched it on or off. Off, every app is told that its registrations are gone, and the server forgets them. */
    fun set(enabled: Boolean) {
        if (on == enabled) return
        on = enabled
        if (!enabled) drop()
        scope.launch { settle() }
    }

    // Every app is told that its registrations are gone; the server is told in [settle]. An app that registers after
    // this was switched on again is new: the person is told.
    private fun drop() {
        regs.all().forEach { regs.remove(it.token); regs.know(it.app, false); apps.unregistered(it.app, it.token) }
        regs.purge = true
    }

    /** Off, and the server is told before the app leaves it for good ("Disconnect"), if it can be told within a few seconds. */
    suspend fun leave() {
        if (!on && !regs.purge) return
        on = false
        drop()
        withTimeoutOrNull(5000) { settle() }
    }

    /** The server is forgotten on this phone: its addresses are of no use any more. */
    fun forget() {
        on = false
        regs.all().forEach { apps.unregistered(it.app, it.token) }
        regs.forget()
    }

    fun all(): List<Reg> = regs.all()

    /** The address of a registration: where the app's own server sends. */
    fun url(reg: String): String = session.address?.text.orEmpty() + "/push/" + reg

    // ---- what the apps ask for ----

    /** An app registers, or says again that it is registered. */
    suspend fun register(app: String, token: String, vapid: String, about: String) = one.withLock {
        // "Any request containing an extra that do not follow the specification MUST be ignored."
        if (!on || app.isEmpty() || token.isEmpty() || bytes(token) > 100 || bytes(about) > 100 || (vapid.isNotEmpty() && vapid.length != 87)) return@withLock
        val old = regs.all().firstOrNull { it.token == token }
        if (old != null && old.app != app) return@withLock apps.failed(app, token, INTERNAL_ERROR) // the token is another app's
        if (old != null && old.reg.isNotEmpty() && old.vapid == vapid) { // nothing changed: the same address again
            if (old.about != about) regs.put(old.copy(about = about))
            return@withLock apps.endpoint(app, token, url(old.reg), nextId())
        }
        if (old == null && regs.all().count { it.app == app } >= PER_APP) return@withLock apps.failed(app, token, ACTION_REQUIRED)
        if (!regs.known(app)) { regs.know(app); apps.joined(app) }
        val away = session.status == Session.Status.OFFLINE
        val made = when {
            // no network: the app tries again, with a new token, when there is one
            !session.hasNetwork -> return@withLock apps.failed(app, token, NETWORK)
            // the server is away: kept, and the app gets its address when the server is back ([settle])
            away -> ""
            // a server from before this: the person has to update it
            session.status == Session.Status.ONLINE && !session.features.contains("push") -> return@withLock apps.failed(app, token, ACTION_REQUIRED)
            else -> try {
                session.appPush("add", mapOf("vapid" to vapid)).str("reg")
            } catch (e: ApiException) {
                when {
                    session.status == Session.Status.ONLINE -> return@withLock apps.failed(app, token, if (e.message.orEmpty().contains("too many")) ACTION_REQUIRED else INTERNAL_ERROR)
                    !session.hasNetwork -> return@withLock apps.failed(app, token, NETWORK)
                }
                ""
            }
        }
        if (old != null && old.reg.isNotEmpty()) gone(old.reg) // the app's server changed its key: the old address is no more
        regs.put(Reg(token, app, made, vapid, about, old?.created ?: now()))
        if (made.isEmpty()) apps.unavailable(app, token) else apps.endpoint(app, token, url(made), nextId())
    }

    /** An app gives a registration up. [app] is "" when Android did not say who asked. */
    suspend fun unregister(app: String, token: String) = one.withLock {
        val old = regs.all().firstOrNull { it.token == token } ?: return@withLock // not known: ignored
        if (app.isNotEmpty() && app != old.app) return@withLock
        regs.remove(token)
        if (old.reg.isNotEmpty()) gone(old.reg)
        apps.unregistered(old.app, token)
    }

    /**
     * The person removes an app from the list, or the app was removed from the phone. An app that registers again after
     * that is new: the person is told.
     */
    suspend fun remove(app: String) = one.withLock {
        regs.know(app, false)
        for (r in regs.all().filter { it.app == app }) {
            regs.remove(r.token)
            if (r.reg.isNotEmpty()) gone(r.reg)
            apps.unregistered(app, r.token)
        }
    }

    /** The phone's state changed (power, Wi-Fi, a low battery): the server holds back what is not urgent enough for it. */
    fun urgency() {
        if (on && session.status == Session.Status.ONLINE) scope.launch { try { session.appPush("min", mapOf("min" to apps.wanted())) } catch (e: ApiException) { /* said again when the connection is back */ } }
    }

    // a registration the server could not be told about now is taken away when the connection is back ([settle])
    private suspend fun gone(reg: String) {
        try { session.appPush("remove", mapOf("reg" to reg)) } catch (e: ApiException) { regs.purge = true }
    }

    // ---- the connection ----

    override fun onSession() {
        val online = session.status == Session.Status.ONLINE
        if (session.status == Session.Status.SIGNED_OUT && (on || regs.all().isNotEmpty())) forget()
        if (online && !wasOnline && (on || regs.purge)) scope.launch { settle() }
        wasOnline = online
    }

    /**
     * Makes the server's list and the phone's the same, and asks for the messages: what the server has and the phone does
     * not know is taken away there; what the phone has and the server does not (it was away when the app registered, or
     * it lost it) is made anew, and its app gets the new address.
     */
    private suspend fun settle() = one.withLock {
        if (session.status != Session.Status.ONLINE || !session.features.contains("push")) return@withLock
        try {
            val there = session.appPush("list").strings("regs").toSet()
            for (r in regs.all()) if (!apps.installed(r.app)) regs.remove(r.token)
            val here = regs.all()
            for (reg in there - here.map { it.reg }.toSet()) session.appPush("remove", mapOf("reg" to reg))
            regs.purge = false
            if (!on) return@withLock
            for (r in here.filter { it.reg !in there }) {
                val made = session.appPush("add", mapOf("vapid" to r.vapid)).str("reg")
                regs.put(r.copy(reg = made))
                apps.endpoint(r.app, r.token, url(made), nextId())
            }
            session.appPush("min", mapOf("min" to apps.wanted()))
        } catch (e: ApiException) {
            // the connection went again: done when it is back
        }
    }

    override fun onFrame(frame: Frame) {
        if (frame.str("t") != "apppushmsg") return
        val mid = frame.long("mid")
        val r = regs.all().firstOrNull { it.reg == frame.str("reg") && it.reg.isNotEmpty() }
        val body = frame.bytes("body")
        if (on && r != null && body.isNotEmpty() && regs.fresh(mid)) {
            apps.message(r.app, r.token, body, mid.toString())
            regs.put(r.copy(last = now()))
        }
        // handed to Android for the app, or of no use to anybody: the server forgets it
        session.request("apppushack", mapOf("mids" to listOf(mid)))
    }

    /** The app has a message, or a new address. Nothing depends on it here: the server was told when Android took the message. */
    fun acked(token: String, id: String) { /* accepted, as the specification asks */ }

    private fun nextId(): String = "e" + now() + "-" + (++ids)
    private fun now() = System.currentTimeMillis()
    private fun bytes(s: String) = s.toByteArray(Charsets.UTF_8).size

    companion object {
        /** Registrations one app may have; the specification asks for more than 1000. */
        const val PER_APP = 2000
        const val INTERNAL_ERROR = "INTERNAL_ERROR"
        const val NETWORK = "NETWORK"
        const val ACTION_REQUIRED = "ACTION_REQUIRED"
    }
}
