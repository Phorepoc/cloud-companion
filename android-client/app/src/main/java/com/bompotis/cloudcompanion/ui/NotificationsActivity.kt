// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.Manifest
import android.content.ActivityNotFoundException
import android.content.Intent
import android.content.pm.PackageManager
import android.net.Uri
import android.os.Build
import android.os.Bundle
import android.os.PowerManager
import android.provider.Settings
import com.bompotis.cloudcompanion.CloudApp
import com.bompotis.cloudcompanion.Notifier
import com.bompotis.cloudcompanion.R
import com.bompotis.cloudcompanion.api.News
import com.bompotis.cloudcompanion.api.Section
import com.bompotis.cloudcompanion.api.Session

/**
 * Notifications: the one switch "Stay connected", off until the person turns it on, and what follows from it. The page
 * says what Android shows while it is on (a permanent notification, which can be hidden), lists the kinds of news with
 * the phone's own switch for each, and says whether the connection lives through the phone's standby. Android's leave
 * for notifications and for standby is asked for when the switch is turned on, not before.
 */
class NotificationsActivity : ServerScreen(SECTION) {
    private val push get() = CloudApp.get(this).push
    private var drawn = false

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        drawn = true
        show()
    }

    override suspend fun load() {}

    override fun onResume() {
        super.onResume()
        push.seen() // back from the phone's settings: a kind may have been switched off there
        show()
    }

    override fun onSession() {
        super.onSession()
        if (drawn && session.status != Session.Status.SIGNED_OUT) show()
    }

    override fun show() {
        body.removeAllViews()
        val on = push.on
        card {
            toggle(getString(R.string.stay_connected), getString(R.string.stay_connected_about), on) { want -> if (want) turnOn() else { push.set(false); show() } }
            if (on) note(when (session.status) {
                Session.Status.ONLINE -> getString(R.string.connected_to, session.address?.base?.host.orEmpty())
                Session.Status.CONNECTING -> getString(R.string.connecting)
                else -> session.error.ifEmpty { getString(R.string.not_connected) }
            }, Ui.TEXT)
            note(getString(if (on) R.string.stay_permanent else R.string.stay_off_about))
            if (on) item(getString(R.string.stay_hide), getString(if (push.notifier.shows(Notifier.CHANNEL_KEEP)) R.string.stay_shown else R.string.stay_hidden)) { channel(Notifier.CHANNEL_KEEP) }
        }
        if (!on) return
        card {
            heading(getString(R.string.told_about))
            if (!push.notifier.allowed()) {
                item(getString(R.string.notifications_blocked), getString(R.string.notifications_blocked_about)) { appSettings() }
            } else {
                // text messages are the owner's: a device that is not signed in as the owner has none
                if (session.admin) kind(News.SMS, R.string.channel_sms)
                kind(News.CHAT, R.string.channel_chat)
                kind(News.MAIL, R.string.channel_mail)
                note(getString(R.string.told_about_note))
            }
        }
        card {
            val kept = getSystemService(PowerManager::class.java).isIgnoringBatteryOptimizations(packageName)
            item(getString(R.string.standby), getString(if (kept) R.string.standby_kept else R.string.standby_cut)) { if (kept) batterySettings() else askStandby() }
        }
    }

    private fun android.widget.LinearLayout.kind(id: String, label: Int) {
        item(getString(label), getString(if (push.notifier.shows(id)) R.string.on else R.string.off)) { channel(id) }
    }

    private fun turnOn() {
        // Android's leave to show notifications, asked for now that there is a reason
        if (Build.VERSION.SDK_INT >= 33 && !push.notifier.allowed() && checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED) {
            requestPermissions(arrayOf(Manifest.permission.POST_NOTIFICATIONS), ASK_NOTIFICATIONS)
            show() // the switch waits for the answer
            return
        }
        enable()
    }

    private fun enable() {
        push.set(true)
        show()
        if (!getSystemService(PowerManager::class.java).isIgnoringBatteryOptimizations(packageName)) askStandby()
    }

    override fun onRequestPermissionsResult(requestCode: Int, permissions: Array<out String>, grantResults: IntArray) {
        if (requestCode != ASK_NOTIFICATIONS) return super.onRequestPermissionsResult(requestCode, permissions, grantResults)
        enable() // refused: the app stays connected, and the page says that it cannot tell anything
    }

    // Android's own question: may this app keep its connection through the phone's deep standby
    private fun askStandby() = open(Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS, Uri.parse("package:$packageName")))

    private fun batterySettings() = open(Intent(Settings.ACTION_IGNORE_BATTERY_OPTIMIZATION_SETTINGS))

    private fun channel(id: String) = open(Intent(Settings.ACTION_CHANNEL_NOTIFICATION_SETTINGS).putExtra(Settings.EXTRA_APP_PACKAGE, packageName).putExtra(Settings.EXTRA_CHANNEL_ID, id))

    private fun appSettings() = open(Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS).putExtra(Settings.EXTRA_APP_PACKAGE, packageName))

    private fun open(intent: Intent) {
        try { startActivity(intent) } catch (e: ActivityNotFoundException) { say(getString(R.string.no_such_setting)) }
    }

    companion object {
        val SECTION = Section("notifications", "Notifications", "settings", 0xFF0B5CAD.toInt())
        private const val ASK_NOTIFICATIONS = 2
    }
}
