// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion

import android.app.Notification
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Context
import android.content.Intent
import android.content.pm.ServiceInfo
import android.os.Build
import android.os.IBinder
import com.bompotis.cloudcompanion.api.Session
import com.bompotis.cloudcompanion.ui.NotificationsActivity

/**
 * What lets the app stay connected while none of its screens is open ("Stay connected"): to Android, a service the person
 * can see, with a permanent notification that says so. It holds nothing itself: the connection is the session's, the
 * alarms are [Alarms], no wake lock is taken. An app that Android lets run without being seen (one that is part of the
 * system) would need none of this file; [Push] is what does the work.
 *
 * Its kind is "remote messaging", which Android describes as "Transfer text messages from one device to another. Assists
 * with continuity of a user's messaging tasks when they switch devices": the texts and chats of the person's server and
 * other phones, arriving here. Unlike "data sync" it has no limit of hours a day and may be started when the phone has
 * started.
 */
class KeepService : Service(), Session.Listener {
    private val session get() = CloudApp.get(this).session
    private var said = ""
    private var shown = false

    override fun onBind(intent: Intent?): IBinder? = null

    override fun onCreate() {
        super.onCreate()
        CloudApp.get(this).push.keep = this
        session.addListener(this)
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        said = text()
        try {
            // Android ends an app whose service was asked for in this way and never showed itself: shown first, also
            // when it is not wanted any more
            if (Build.VERSION.SDK_INT >= 34) startForeground(Notifier.KEEP, notification(said), ServiceInfo.FOREGROUND_SERVICE_TYPE_REMOTE_MESSAGING)
            else startForeground(Notifier.KEEP, notification(said))
            shown = true
        } catch (e: IllegalStateException) {
            // Android does not let it start from where the app is now (in the background, not exempt): the connection
            // goes on for as long as the app lives, and this is tried again when the app is opened
            stopSelf()
            return START_NOT_STICKY
        }
        if (!CloudApp.get(this).push.on) { // switched off while this was on its way
            leave()
            return START_NOT_STICKY
        }
        return START_STICKY // Android starts it again after it needed the memory
    }

    /** Ends the service. One that is still on its way ends itself when it arrives: see onStartCommand. */
    fun end() { if (shown) leave() }

    private fun leave() {
        shown = false
        stopForeground(STOP_FOREGROUND_REMOVE)
        stopSelf()
    }

    override fun onDestroy() {
        CloudApp.get(this).push.let { if (it.keep === this) it.keep = null }
        session.removeListener(this)
        super.onDestroy()
    }

    override fun onSession() {
        if (!shown) return // ended, and Android has not taken it away yet: its notification is not put back
        val now = text()
        if (now == said) return
        said = now
        getSystemService(NotificationManager::class.java).notify(Notifier.KEEP, notification(now))
    }

    private fun text(): String = when (session.status) {
        Session.Status.ONLINE -> getString(R.string.connected_to, session.address?.base?.host.orEmpty())
        Session.Status.CONNECTING -> getString(R.string.connecting)
        Session.Status.OFFLINE -> if (session.error == Session.NO_NETWORK) getString(R.string.keep_no_network) else getString(R.string.keep_waiting, session.address?.base?.host.orEmpty())
        Session.Status.SIGNED_OUT -> getString(R.string.not_connected)
    }

    private fun notification(text: String): Notification = Notification.Builder(this, Notifier.CHANNEL_KEEP)
        .setSmallIcon(R.drawable.ic_stat_connection)
        .setContentTitle(getString(R.string.keep_title))
        .setContentText(text)
        .setOngoing(true)
        .setShowWhen(false)
        .setOnlyAlertOnce(true)
        .setCategory(Notification.CATEGORY_SERVICE)
        .setForegroundServiceBehavior(Notification.FOREGROUND_SERVICE_IMMEDIATE)
        .setContentIntent(PendingIntent.getActivity(this, 0, Intent(this, NotificationsActivity::class.java), PendingIntent.FLAG_IMMUTABLE))
        .build()

    companion object {
        /** Shows the service; false when Android does not allow it from where the app is now. */
        fun start(ctx: Context): Boolean = try {
            ctx.startForegroundService(Intent(ctx, KeepService::class.java))
            true
        } catch (e: IllegalStateException) {
            false
        }
    }
}
