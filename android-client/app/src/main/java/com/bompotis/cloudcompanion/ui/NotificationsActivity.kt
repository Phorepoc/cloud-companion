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
import android.text.format.DateUtils
import com.bompotis.cloudcompanion.CloudApp
import com.bompotis.cloudcompanion.Notifier
import com.bompotis.cloudcompanion.R
import com.bompotis.cloudcompanion.api.News
import com.bompotis.cloudcompanion.api.Reach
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
        if (push.apps) look()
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
                // what this device's list keeps from it is not announced either
                if (session.access.opens(News.SMS)) kind(News.SMS, R.string.channel_sms)
                if (session.access.opens(News.CHAT)) kind(News.CHAT, R.string.channel_chat)
                if (session.access.opens(News.MAIL)) kind(News.MAIL, R.string.channel_mail)
                note(getString(R.string.told_about_note))
            }
        }
        card {
            val kept = getSystemService(PowerManager::class.java).isIgnoringBatteryOptimizations(packageName)
            item(getString(R.string.standby), getString(if (kept) R.string.standby_kept else R.string.standby_cut)) { if (kept) batterySettings() else askStandby() }
        }
        others()
    }

    /** Other apps on the phone that get their notifications through this one (UnifiedPush). */
    private fun others() {
        val can = session.features.contains("push")
        val apps = push.apps
        card {
            heading(getString(R.string.other_apps))
            if (!can && !apps && session.status == Session.Status.ONLINE) {
                note(getString(R.string.other_apps_old_server))
                return@card
            }
            toggle(getString(R.string.other_apps_switch), getString(R.string.other_apps_about), apps) { want -> push.setApps(want); if (want) look(); show() }
            if (!apps) {
                note(getString(R.string.other_apps_off))
                return@card
            }
            if (push.reach == Reach.HOME) note(getString(R.string.other_apps_unreachable, session.address?.text.orEmpty()), Ui.NEGATIVE)
            val regs = push.distributor.all().groupBy { it.app }
            if (regs.isEmpty()) note(getString(R.string.other_apps_none, getString(R.string.app_name)))
            for ((pkg, rs) in regs) {
                val name = push.unified.label(pkg)
                val last = rs.maxOf { it.last }
                // what the app says each registration is for (an account, mostly): the first few of them
                val about = rs.map { it.about }.filter { it.isNotEmpty() }.distinct()
                val parts = listOfNotNull(
                    if (about.size > 3) getString(R.string.other_app_more, about.take(2).joinToString(", "), about.size - 2) else about.joinToString(", ").ifEmpty { null },
                    if (rs.any { it.reg.isEmpty() }) getString(R.string.other_app_waiting) else null,
                    if (last > 0) getString(R.string.other_app_last, DateUtils.getRelativeTimeSpanString(last, System.currentTimeMillis(), DateUtils.MINUTE_IN_MILLIS)) else getString(R.string.other_app_nothing_yet),
                )
                row(name, name, parts.joinToString("\n"), getString(R.string.remove) to {
                    confirm(getString(R.string.other_app_remove, name), getString(R.string.other_app_remove_text, name), getString(R.string.remove)) {
                        change { push.distributor.remove(pkg) }
                    }
                })
            }
            note(getString(R.string.other_apps_note))
        }
    }

    // whether the server's address is one that the servers of other apps can reach: its name is looked up
    private fun look() = push.look { if (drawn && !isDestroyed) show() }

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
