// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.app.Activity
import android.content.Intent
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.widget.LinearLayout
import android.widget.TextView
import com.bompotis.cloudcompanion.CloudApp
import com.bompotis.cloudcompanion.R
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

    /** Builds the page: [header], the offline strip, then [content]; [bottom] is the view that keeps clear of the navigation bar and the keyboard. */
    protected fun page(header: Ui.Header, content: View, bottom: View = content) {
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
        strip.addView(Ui.link(this, getString(R.string.try_again)).apply { setOnClickListener { session.retryNow() } })
        root.addView(strip)
        offline = strip
        offlineText = t
        root.addView(content, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f))
        setContentView(root)
        Ui.setupWindow(this, root, header.view, bottom)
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
        val away = session.status == Session.Status.OFFLINE
        offline?.visibility = if (away) View.VISIBLE else View.GONE
        offlineText?.text = session.error.ifEmpty { getString(R.string.not_connected) }
        if (session.status == Session.Status.ONLINE && !wasOnline) { wasOnline = true; onOnline() }
        if (session.status != Session.Status.ONLINE) wasOnline = false
    }

    private var wasOnline = false

    /** The app (re)connected while this screen is in view: time to load again. */
    protected open fun onOnline() {}
}
