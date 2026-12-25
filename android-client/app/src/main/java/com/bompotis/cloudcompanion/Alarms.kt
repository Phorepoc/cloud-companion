// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion

import android.app.AlarmManager
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.os.Handler
import android.os.Looper
import android.os.SystemClock
import com.bompotis.cloudcompanion.api.Session
import com.bompotis.cloudcompanion.api.Wake

/**
 * The timers of the connection that waits (is it still there, try the server again): Android alarms, which also go off
 * while the phone sleeps and in its deepest standby. They are not exact: Android may ring them late to wake the phone
 * together with others, which only means that a connection that broke is found a little later. An exact alarm needs a
 * permission of its own that the person would have to grant, and is not asked for.
 */
class Alarms(private val ctx: Context) : Wake {
    private val runs = HashMap<String, () -> Unit>()
    private val manager = ctx.getSystemService(AlarmManager::class.java)

    override fun set(name: String, afterMs: Long, run: () -> Unit) {
        runs[name] = run
        manager.setAndAllowWhileIdle(AlarmManager.ELAPSED_REALTIME_WAKEUP, SystemClock.elapsedRealtime() + afterMs, intent(name))
    }

    override fun cancel(name: String) {
        if (runs.remove(name) != null) manager.cancel(intent(name))
    }

    /** The alarm [name] went off. An alarm from before the app was restarted has nothing to run: the app looked after itself when it started. */
    fun ring(name: String) { runs.remove(name)?.invoke() }

    private fun intent(name: String) = PendingIntent.getBroadcast(ctx, 0, Intent(ctx, Receiver::class.java).setAction(PREFIX + name), PendingIntent.FLAG_IMMUTABLE or PendingIntent.FLAG_UPDATE_CURRENT)

    class Receiver : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) {
            val app = CloudApp.get(context)
            app.push.alarms.ring(intent.action.orEmpty().removePrefix(PREFIX))
            // The phone stays awake while this broadcast is open, and not a moment longer by anything the app holds. What
            // the alarm started runs on the main thread after this returns: the broadcast is kept until it has, and while
            // a connection is being opened, a few seconds at most.
            val pending = goAsync()
            val main = Handler(Looper.getMainLooper())
            var looks = 0
            main.post(object : Runnable {
                override fun run() {
                    if (app.session.status == Session.Status.CONNECTING && ++looks < 16) main.postDelayed(this, 500) else pending.finish()
                }
            })
        }
    }

    private companion object {
        const val PREFIX = "com.bompotis.cloudcompanion.wake."
    }
}
