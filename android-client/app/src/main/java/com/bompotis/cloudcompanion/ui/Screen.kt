// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.annotation.SuppressLint
import android.app.Activity
import android.content.Intent
import android.content.pm.PackageManager
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.widget.LinearLayout
import android.widget.TextView
import com.bompotis.cloudcompanion.CloudApp
import com.bompotis.cloudcompanion.R
import com.bompotis.cloudcompanion.api.Access
import com.bompotis.cloudcompanion.api.Session
import kotlinx.coroutines.MainScope
import kotlinx.coroutines.cancel

/**
 * What every screen of a connected app shares: the session, a coroutine scope that ends with the screen, the page frame
 * (coloured header, a strip that says when the server cannot be reached, the content), and the way back to connecting
 * when this device is signed out.
 */
abstract class Screen : Activity(), Session.Listener {
    protected val session: Session get() = CloudApp.get(this).session
    protected val scope = MainScope()
    private var offline: LinearLayout? = null
    private var offlineText: TextView? = null

    /** The kinds this screen is for ([Access.MANAGE] for the server's own pages): it closes when the last of them is off. */
    protected open val needs: List<String> = emptyList()
    /** The level it needs: a form that saves something needs "change". */
    protected open val level: String = ""
    private val gates = ArrayList<Pair<View, () -> Boolean>>()
    private var shownFor: Access? = null

    /** [view] shows only while [open] says so: an action this device may not do isn't offered. */
    protected fun <V : View> only(view: V, open: () -> Boolean): V { gates += view to open; view.visibility = if (open()) View.VISIBLE else View.GONE; return view }
    protected fun mayChange(kind: String) = session.access.may(kind, Access.CHANGE)
    /** What this device may do changed: the screen draws again what depends on it. */
    protected open fun onAccess() {}

    // false when the screen closed
    private fun followAccess(): Boolean {
        val a = session.access
        if (a === shownFor) return true
        shownFor = a
        if (a.known && needs.isNotEmpty() && needs.none { a.opens(it) && (level.isEmpty() || a.may(it, level)) }) { finish(); return false }
        gates.forEach { (v, open) -> v.visibility = if (open()) View.VISIBLE else View.GONE }
        onAccess()
        return true
    }

    /** Builds the page: [header], the offline strip, then [content]; [bottom] is the view that keeps clear of the navigation bar and the keyboard, a [bar] or the page itself. */
    protected fun page(header: Ui.Header, content: View, bottom: View = content, bar: Boolean = false) {
        val root = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setBackgroundColor(Ui.WINDOW)
        }
        root.addView(header.view)
        val d = { v: Int -> Ui.dp(this, v) }
        val strip = LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
            setBackgroundColor(0xFFFDECEA.toInt())
            setPadding(d(16), d(4), d(8), d(4))
            visibility = View.GONE
        }
        val t = Ui.text(this, 14f, Ui.NEGATIVE)
        strip.addView(t, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
        strip.addView(Ui.link(this, getString(R.string.try_again)).apply { setOnClickListener { retry() } })
        root.addView(strip)
        offline = strip
        offlineText = t
        root.addView(content, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f))
        setContentView(root)
        Ui.setupWindow(this, root, header.view, bottom, bar)
    }

    // A server at home that cannot be reached may be Android keeping the app off the local network (the user took the
    // leave back in Settings): it is asked for again before the next try.
    private fun retry() {
        val a = session.address
        if (a != null && LocalNetwork.needed(this, a)) requestPermissions(arrayOf(LocalNetwork.PERMISSION), 1) else session.retryNow()
    }

    override fun onRequestPermissionsResult(requestCode: Int, permissions: Array<out String>, grantResults: IntArray) {
        super.onRequestPermissionsResult(requestCode, permissions, grantResults)
        if (grantResults.firstOrNull() == PackageManager.PERMISSION_GRANTED) session.retryNow() else offlineText?.setText(R.string.local_network_needed)
    }

    override fun onStart() {
        super.onStart()
        session.addListener(this)
        onSession()
    }

    override fun onStop() {
        session.removeListener(this)
        super.onStop()
    }

    override fun onDestroy() {
        scope.cancel()
        super.onDestroy()
    }

    /** The connection changed: a signed-out device goes back to connecting; a server that is away is said so. */
    override fun onSession() {
        if (session.status == Session.Status.SIGNED_OUT) {
            startActivity(Intent(this, ConnectActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TASK))
            finish()
            return
        }
        if (!followAccess()) return
        // said from the first failed try until the server answers: the tries in between do not take the strip away
        when (session.status) {
            Session.Status.OFFLINE -> { offline?.visibility = View.VISIBLE; offlineText?.text = offlineReason() }
            Session.Status.ONLINE -> offline?.visibility = View.GONE
            else -> {}
        }
        if (session.status == Session.Status.ONLINE && !wasOnline) { wasOnline = true; onOnline() }
        if (session.status != Session.Status.ONLINE) wasOnline = false
    }

    private fun offlineReason(): String {
        val a = session.address
        return if (a != null && LocalNetwork.needed(this, a)) getString(R.string.local_network_needed) else session.error.ifEmpty { getString(R.string.not_connected) }
    }

    private var wasOnline = false

    // ---- Back inside a screen (up a folder, from a feed's posts to the feeds) ----

    private var ownBack = false
    private val backCallback: Any? = if (android.os.Build.VERSION.SDK_INT >= 33) android.window.OnBackInvokedCallback { onBack() } else null

    /** While [on], Back runs [onBack] instead of leaving the screen. */
    protected fun ownBack(on: Boolean) {
        if (on == ownBack) return
        ownBack = on
        if (android.os.Build.VERSION.SDK_INT >= 33) {
            val cb = backCallback as android.window.OnBackInvokedCallback
            if (on) onBackInvokedDispatcher.registerOnBackInvokedCallback(android.window.OnBackInvokedDispatcher.PRIORITY_DEFAULT, cb)
            else onBackInvokedDispatcher.unregisterOnBackInvokedCallback(cb)
        }
    }

    protected open fun onBack() {}

    // Android 12: Back comes here. From Android 13 it goes to the callback above and never here, which is what lint's
    // GestureBackNavigation says; the remedy it names, AndroidX's dispatcher, is for AndroidX's activities, and these
    // are the platform's own. So both ways are kept, and the check does not apply.
    @SuppressLint("GestureBackNavigation")
    @Deprecated("Deprecated in Java")
    override fun onBackPressed() {
        if (ownBack) onBack() else super.onBackPressed()
    }

    /** The app (re)connected while this screen is in view: time to load again. */
    protected open fun onOnline() {}
}
