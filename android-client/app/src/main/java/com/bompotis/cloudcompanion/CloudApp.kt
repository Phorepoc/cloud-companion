// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion

import android.app.Activity
import android.app.AlertDialog
import android.app.Application
import android.content.Context
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import android.widget.Toast
import com.bompotis.cloudcompanion.api.ApiException
import com.bompotis.cloudcompanion.api.Event
import com.bompotis.cloudcompanion.api.Handover
import com.bompotis.cloudcompanion.api.MusicLibrary
import com.bompotis.cloudcompanion.api.Pace
import com.bompotis.cloudcompanion.api.Session
import com.bompotis.cloudcompanion.api.str
import com.bompotis.cloudcompanion.data.KeystoreCredentials
import com.bompotis.cloudcompanion.data.PushStore
import kotlinx.coroutines.MainScope
import kotlinx.coroutines.launch
import okhttp3.OkHttpClient
import java.util.concurrent.TimeUnit

/**
 * The app: one [Session] with the server, connected while a screen is in view or its music plays, and beyond that only
 * when the person switched on "Stay connected" ([Push]).
 */
class CloudApp : Application() {
    lateinit var session: Session
        private set
    lateinit var push: Push
        private set

    private val handler = Handler(Looper.getMainLooper())
    private val scope = MainScope()
    private var started = 0
    private val idle = Runnable { if (!inUse()) session.setActive(false) }

    private fun inUse() = started > 0 || Player.playing

    override fun onCreate() {
        super.onCreate()
        // Switches, check boxes, sliders and dialog buttons as in the other Etesian apps.
        com.bompotis.etesian.controls.EtesianControls.install(this, 0xFF1885DE.toInt())
        // the session itself asks whether the connection is still there (Session, keeping the connection)
        val http = OkHttpClient.Builder().connectTimeout(10, TimeUnit.SECONDS).readTimeout(30, TimeUnit.SECONDS).build()
        val store = PushStore(this)
        push = Push(this, store, Alarms(this), Pace(store::pace, store::setPace))
        session = Session(KeystoreCredentials(this), http, MainScope(), Build.MODEL.ifBlank { "Android phone" }.take(40), push.alarms, push.pace)
        session.restore()
        session.addListener(sentHere)
        push.start(session)
        // while music plays the connection stays, so that another device can send other music or pause this
        Player.listen { handler.post { use() } }
        registerActivityLifecycleCallbacks(object : ActivityLifecycleCallbacks {
            override fun onActivityStarted(a: Activity) {
                started++
                use()
                if (started == 1) push.seen()
                if (started == 1 && session.status == Session.Status.ONLINE) collect()
            }
            override fun onActivityStopped(a: Activity) {
                started--
                use()
            }
            override fun onActivityResumed(a: Activity) {
                top = a
                offer()
            }
            override fun onActivityPaused(a: Activity) { if (top === a) top = null }
            override fun onActivityDestroyed(a: Activity) {
                // the question goes with its screen (the phone was turned): it is asked again on the next one
                val (on, dialog, h) = asking ?: return
                if (on !== a) return
                asking = null
                waiting = h to SystemClock.elapsedRealtime() - maxOf(0, h.ageSeconds) * 1000
                dialog.dismiss()
            }
            override fun onActivityCreated(a: Activity, b: Bundle?) {}
            override fun onActivitySaveInstanceState(a: Activity, b: Bundle) {}
        })
    }

    // connected while in use; not cut at once when that ends: turning the phone stops one screen and starts the next
    private fun use() {
        handler.removeCallbacks(idle)
        if (inUse()) session.setActive(true) else handler.postDelayed(idle, 3000)
    }

    // ---- music another device sends to this phone ("Play on" there) ----
    //
    // While this app is connected the server sends it at once (the event media.play); what was sent while it was not is
    // asked for once when the app is opened. Nothing is polled for. It starts only while a screen of the app is in view
    // or music already plays here, which is also when Android lets an app start playing.

    private var top: Activity? = null
    private var wasOnline = false
    /** Music that could not start when it came, or is too old to start unasked, and when it was sent (on this phone's running clock). */
    private var waiting: Pair<Handover, Long>? = null
    private var asking: Triple<Activity, AlertDialog, Handover>? = null

    private val sentHere = object : Session.Listener {
        override fun onSession() {
            val online = session.status == Session.Status.ONLINE
            if (online && !wasOnline && started > 0) collect()
            wasOnline = online
            if (!session.access.opens("music")) { waiting = null; Player.stop(this@CloudApp) } // music was switched off for this phone
            if (session.status == Session.Status.SIGNED_OUT) {
                waiting = null
                asking?.second?.dismiss()
                asking = null
            }
        }

        override fun onEvent(event: Event) {
            if (event.topic != "media.play") return
            when (event.kind) {
                "play" -> Handover.of(event.data)?.let { arrived(it) }
                // pause, next and the like, of what plays here; the app that was just left is not started again by one
                "control" -> if (inUse()) when (MusicLibrary.control(event.data.str("op"), Player.playing)) {
                    MusicLibrary.Do.TOGGLE -> Player.toggle(this@CloudApp)
                    MusicLibrary.Do.NEXT -> Player.next(this@CloudApp)
                    MusicLibrary.Do.PREVIOUS -> Player.previous(this@CloudApp)
                    MusicLibrary.Do.STOP -> Player.stop(this@CloudApp)
                    null -> {}
                }
            }
        }
    }

    /** What was sent while this app was not connected: asked for once. */
    private fun collect() {
        scope.launch {
            val h = try { session.api { rest, c -> rest.musicRemote(c) } } catch (e: ApiException) { null } ?: return@launch
            arrived(h)
        }
    }

    private fun arrived(h: Handover) {
        if (inUse() && MusicLibrary.playsAtOnce(h)) return play(h)
        // the app was just left, or the music was sent minutes ago: it waits for the person
        waiting = h to SystemClock.elapsedRealtime() - maxOf(0, h.ageSeconds) * 1000
        offer()
    }

    /** Music that waits: played when the app is back in view and it is still fresh, else asked about on the screen in view. */
    private fun offer() {
        val a = top ?: return
        if (asking != null) return
        val (was, since) = waiting ?: return
        waiting = null
        val age = if (was.ageSeconds < 0) -1 else (SystemClock.elapsedRealtime() - since) / 1000
        val h = Handover(was.from, was.name, was.paths, was.index, age)
        if (MusicLibrary.playsAtOnce(h)) return play(h)
        val minutes = (age / 60).toInt()
        val dialog = AlertDialog.Builder(a)
            .setTitle(if (h.name.isEmpty()) getString(R.string.music_from_unknown) else getString(R.string.music_from, h.name))
            .setMessage(if (age < 0) getString(R.string.music_sent_earlier) else resources.getQuantityString(R.plurals.music_sent_minutes, minutes, minutes))
            .setPositiveButton(R.string.play) { _, _ -> asking = null; play(h) }
            .setNegativeButton(R.string.not_now) { _, _ -> asking = null }
            .setOnCancelListener { asking = null }
            .create()
        asking = Triple(a, dialog, h)
        dialog.show()
    }

    private fun play(h: Handover) {
        scope.launch {
            // the songs' names and covers are the library's; without it they play under their files' names
            val library = try { session.api { rest, c -> rest.music(c) } } catch (e: ApiException) { emptyList() }
            if (!inUse()) { // the app was left meanwhile: it waits for the person
                waiting = h to SystemClock.elapsedRealtime() - maxOf(0, h.ageSeconds) * 1000
                return@launch
            }
            Player.playSent(this@CloudApp, MusicLibrary.received(h.paths, library), h.index, h.name)
            if (top != null) Toast.makeText(this@CloudApp, if (h.name.isEmpty()) getString(R.string.playing_sent_unknown) else getString(R.string.playing_sent, h.name), Toast.LENGTH_SHORT).show()
        }
    }

    companion object {
        fun get(context: Context): CloudApp = context.applicationContext as CloudApp
    }
}
