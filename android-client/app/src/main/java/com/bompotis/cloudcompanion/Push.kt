// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.net.ConnectivityManager
import android.net.Network
import android.net.NetworkCapabilities
import android.os.Handler
import android.os.Looper
import com.bompotis.cloudcompanion.api.Distributor
import com.bompotis.cloudcompanion.api.News
import com.bompotis.cloudcompanion.api.Pace
import com.bompotis.cloudcompanion.api.Reach
import com.bompotis.cloudcompanion.api.Session
import com.bompotis.cloudcompanion.data.PushApps
import com.bompotis.cloudcompanion.data.PushStore
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.MainScope
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/**
 * "Stay connected": the person's choice to keep the app connected to their server while it is closed, so that it can
 * tell them what is new. Off, none of this runs: no service, no alarm, no watching of the network, no connection.
 *
 * On, the session keeps its connection ([Session.stayConnected]); [News] turns what the server says into notifications
 * ([Notifier]); the phone's network is watched so that the server is tried when there is a way to it and not otherwise;
 * and [KeepService] is what Android wants to see of an app that goes on unseen. That service is the only part an app
 * could do without where Android lets it run in the background anyway.
 */
class Push(private val app: CloudApp, val store: PushStore, val alarms: Alarms, val pace: Pace) {
    val notifier = Notifier(app)
    lateinit var news: News
        private set

    /** Push for other apps ([Distributor], [UnifiedPush]): the person's second choice, possible only with the first. */
    lateinit var distributor: Distributor
        private set
    val unified = UnifiedPush(app)
    private val regs = PushApps(app)

    /** Whether the servers of other apps can reach this server at all; looked up when the page is opened ([look]). */
    @Volatile var reach = Reach.OPEN
        private set

    /** The kind of network the phone is on: "wifi", "mobile" or another. */
    var net = Pace.OTHER
        private set
    private val main = Handler(Looper.getMainLooper())
    private val network = app.getSystemService(ConnectivityManager::class.java)
    private var watching = false
    private var current: Network? = null

    /** The service while Android runs it. */
    var keep: KeepService? = null

    val on: Boolean get() = store.enabled

    /** When the app starts, for whatever reason: goes on where the person left it. */
    fun start(session: Session) {
        news = News(session, store, notifier, MainScope())
        distributor = Distributor(session, regs, unified, MainScope())
        session.addListener(object : Session.Listener {
            // signed out: there is no server to stay connected to
            override fun onSession() {
                if (session.status != Session.Status.SIGNED_OUT) return
                if (on) set(false)
                regs.forget()
            }
        })
        if (on) apply(true)
        val others = on && store.apps
        unified.enable(others)
        distributor.start(others)
    }

    fun set(enabled: Boolean) {
        if (!enabled) setApps(false) // other apps get their messages over this connection: without it they get none
        store.enabled = enabled
        apply(enabled)
    }

    /** Whether other apps on the phone may get their notifications through this app. */
    val apps: Boolean get() = on && store.apps

    fun setApps(enabled: Boolean) {
        if (store.apps == enabled) return
        store.apps = enabled
        unified.enable(enabled)
        distributor.set(enabled)
    }

    /** Finds out whether the server's address is one that other servers can reach; [done] is called when it is known. */
    fun look(done: () -> Unit) {
        val address = app.session.address ?: return
        MainScope().launch {
            reach = withContext(Dispatchers.IO) { Reach.of(address) { java.net.InetAddress.getAllByName(it).toList() } }
            done()
        }
    }

    /** The app came into view: the phone's settings may have changed what is wanted, and the service can be shown if it could not before. */
    fun seen() {
        if (!on) return
        news.follow()
        KeepService.start(app)
    }

    private fun apply(enabled: Boolean) {
        val session = app.session
        if (enabled) {
            notifier.channels()
            watch(true)
            session.stayConnected(true)
            news.set(true)
            KeepService.start(app)
        } else {
            news.set(false)
            session.stayConnected(false)
            watch(false)
            keep?.end()
            session.network(true) // not watched any more: tried whenever the app is opened, as before
        }
    }

    // ---- the phone's network ----

    private val callback = object : ConnectivityManager.NetworkCallback() {
        override fun onAvailable(n: Network) { main.post { available(n) } }
        override fun onLost(n: Network) { main.post { if (current == n) { current = null; app.session.network(false) } } }
        override fun onCapabilitiesChanged(n: Network, caps: NetworkCapabilities) { main.post { if (current == n) on(kind(caps)) } }
        // Android itself keeps the app off the network (the phone's deep standby, with the app not exempt): nothing is tried meanwhile
        override fun onBlockedStatusChanged(n: Network, blocked: Boolean) { main.post { if (current == n) app.session.network(!blocked) } }
    }

    private fun available(n: Network) {
        if (!watching) return
        // another network took the place of the one the connection went through: that connection is dead
        if (current != null && current != n) app.session.network(false)
        current = n
        on(kind(network.getNetworkCapabilities(n)))
        app.session.network(true)
    }

    private fun on(kind: String) {
        pace.on(kind)
        if (net == kind) return
        net = kind
        distributor.urgency() // on Wi-Fi the less urgent messages are wanted too
    }

    private fun kind(caps: NetworkCapabilities?) = when {
        caps == null -> Pace.OTHER
        caps.hasTransport(NetworkCapabilities.TRANSPORT_WIFI) -> "wifi"
        caps.hasTransport(NetworkCapabilities.TRANSPORT_CELLULAR) -> "mobile"
        else -> Pace.OTHER
    }

    private fun watch(yes: Boolean) {
        if (watching == yes) return
        watching = yes
        if (yes) {
            current = network.activeNetwork
            if (current == null) app.session.network(false) else on(kind(network.getNetworkCapabilities(current)))
            network.registerDefaultNetworkCallback(callback)
        } else {
            network.unregisterNetworkCallback(callback)
            current = null
        }
    }

    /** The phone was started, or the app was updated: Android starts the app for this, and with it what was switched on. */
    class Boot : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) {
            if (intent.action != Intent.ACTION_BOOT_COMPLETED && intent.action != Intent.ACTION_MY_PACKAGE_REPLACED) return
            CloudApp.get(context).push.seen()
        }
    }
}
