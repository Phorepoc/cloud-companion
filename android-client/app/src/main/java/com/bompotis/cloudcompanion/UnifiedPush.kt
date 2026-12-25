// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion

import android.app.Activity
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.content.BroadcastReceiver
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.ServiceConnection
import android.content.pm.PackageManager
import android.os.BatteryManager
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import androidx.core.app.NotificationCompat
import androidx.core.content.IntentCompat
import com.bompotis.cloudcompanion.api.Distributor
import com.bompotis.cloudcompanion.api.Reach
import com.bompotis.cloudcompanion.ui.HomeActivity
import com.bompotis.cloudcompanion.ui.NotificationsActivity
import kotlinx.coroutines.MainScope
import kotlinx.coroutines.launch
import kotlinx.coroutines.withTimeoutOrNull

/**
 * Push for other apps, towards Android: the broadcasts between this app and the apps that register with it, as the
 * UnifiedPush specification (AND_3.1.0) names them. The rules are in [Distributor]; this is only how Android is spoken to.
 *
 * Both doors, [Receiver] and [LinkActivity], are closed in the manifest and opened by [enable] when the person switches
 * "Notifications for other apps" on: an app finds no distributor here before that.
 */
class UnifiedPush(private val app: CloudApp) : Distributor.Apps {
    private val main = Handler(Looper.getMainLooper())
    private val raised = HashMap<String, Raise>()
    private var watching = false
    private var low = false
    private var power = false

    /** Opens or closes the doors, and watches what decides how urgent a message has to be: power and a low battery. */
    fun enable(on: Boolean) {
        val state = if (on) PackageManager.COMPONENT_ENABLED_STATE_ENABLED else PackageManager.COMPONENT_ENABLED_STATE_DEFAULT
        for (c in listOf(Receiver::class.java, LinkActivity::class.java)) app.packageManager.setComponentEnabledSetting(ComponentName(app, c), state, PackageManager.DONT_KILL_APP)
        if (on == watching) return
        watching = on
        if (on) {
            // as it is now; from here on Android says when it changes. (BatteryManager.isCharging is no use for this: it
            // turns true only some time after the phone was plugged in.)
            val battery = app.registerReceiver(null, IntentFilter(Intent.ACTION_BATTERY_CHANGED))
            low = battery?.getBooleanExtra(BatteryManager.EXTRA_BATTERY_LOW, false) ?: false
            power = (battery?.getIntExtra(BatteryManager.EXTRA_PLUGGED, 0) ?: 0) != 0
            app.registerReceiver(state_, IntentFilter().apply {
                addAction(Intent.ACTION_BATTERY_LOW); addAction(Intent.ACTION_BATTERY_OKAY); addAction(Intent.ACTION_POWER_CONNECTED); addAction(Intent.ACTION_POWER_DISCONNECTED)
            })
            app.registerReceiver(removed, IntentFilter(Intent.ACTION_PACKAGE_FULLY_REMOVED).apply { addDataScheme("package") })
            app.getSystemService(NotificationManager::class.java).createNotificationChannel(
                NotificationChannel(CHANNEL, app.getString(R.string.channel_apps), NotificationManager.IMPORTANCE_DEFAULT).apply { description = app.getString(R.string.channel_apps_about) })
        } else {
            app.unregisterReceiver(state_)
            app.unregisterReceiver(removed)
            raised.values.toList().forEach { it.release() }
            val shade = app.getSystemService(NotificationManager::class.java)
            shade.activeNotifications.filter { it.id == JOINED }.forEach { shade.cancel(it.tag, it.id) }
        }
    }

    private val state_ = object : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) {
            when (intent.action) {
                Intent.ACTION_BATTERY_LOW -> low = true
                Intent.ACTION_BATTERY_OKAY -> low = false
                Intent.ACTION_POWER_CONNECTED -> power = true
                Intent.ACTION_POWER_DISCONNECTED -> power = false
            }
            app.push.distributor.urgency()
        }
    }

    // an app that is gone from the phone has no registrations: its addresses are taken away at the server
    private val removed = object : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) {
            val gone = intent.data?.schemeSpecificPart ?: return
            MainScope().launch { app.push.distributor.remove(gone) }
        }
    }

    // ---- to the apps ----

    private fun to(pkg: String, action: String, token: String) = Intent(action).setPackage(pkg).putExtra(TOKEN, token)

    override fun endpoint(app: String, token: String, url: String, id: String) = this.app.sendBroadcast(to(app, NEW_ENDPOINT, token).putExtra("endpoint", url).putExtra("id", id))
    override fun failed(app: String, token: String, reason: String) = this.app.sendBroadcast(to(app, REGISTRATION_FAILED, token).putExtra("reason", reason))
    override fun unregistered(app: String, token: String) = this.app.sendBroadcast(to(app, UNREGISTERED, token))
    override fun unavailable(app: String, token: String) = this.app.sendBroadcast(to(app, TEMP_UNAVAILABLE, token))

    /** A message for an app. The app is raised first, so that Android lets it work on the message although nobody is using it. */
    override fun message(app: String, token: String, body: ByteArray, id: String) {
        raised.getOrPut(app) { Raise(app) }.send(to(app, MESSAGE, token).putExtra("bytesMessage", body).putExtra("id", id))
    }

    override fun installed(app: String): Boolean = try { this.app.packageManager.getApplicationInfo(app, 0); true } catch (e: PackageManager.NameNotFoundException) { false }

    override fun joined(app: String) {
        val open = PendingIntent.getActivities(this.app, 0, arrayOf(
            Intent(this.app, HomeActivity::class.java).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK), Intent(this.app, NotificationsActivity::class.java)), PendingIntent.FLAG_IMMUTABLE)
        val home = this.app.push.reach == Reach.HOME
        val text = this.app.getString(if (home) R.string.app_joined_unreachable else R.string.app_joined_text)
        this.app.getSystemService(NotificationManager::class.java).notify("app:$app", JOINED, NotificationCompat.Builder(this.app, CHANNEL)
            .setSmallIcon(R.drawable.ic_stat_connection)
            .setContentTitle(this.app.getString(R.string.app_joined, label(app)))
            .setContentText(text)
            .setStyle(NotificationCompat.BigTextStyle().bigText(text))
            .setAutoCancel(true)
            .setContentIntent(open)
            .build())
    }

    /** The app's name as the phone shows it. */
    fun label(pkg: String): String = try {
        app.packageManager.getApplicationInfo(pkg, 0).loadLabel(app.packageManager).toString()
    } catch (e: PackageManager.NameNotFoundException) {
        pkg
    }

    // The specification's table: on power and Wi-Fi everything, on one of them not the least urgent, on neither only
    // normal and more, with a low battery only the urgent.
    override fun wanted(): String {
        val wifi = app.push.net == "wifi"
        return when {
            low -> "high"
            power && wifi -> "very-low"
            power || wifi -> "low"
            else -> "normal"
        }
    }

    /**
     * Android gives an app that nobody is using little room: no service of its own, for one. The specification has the
     * distributor lend it some for five seconds with each message, by binding to a service the app offers for this. This
     * app counts as in use while it stays connected (its own service), and what is bound to it counts likewise.
     */
    private inner class Raise(private val pkg: String) : ServiceConnection {
        private var bound = false
        private var up = false
        private val waiting = ArrayList<Intent>()
        private val unbind = Runnable { release() }
        private val anyway = Runnable { flush() }

        fun send(intent: Intent) {
            main.removeCallbacks(unbind)
            main.postDelayed(unbind, HOLD)
            if (up) return app.sendBroadcast(intent)
            waiting += intent
            if (bound) return
            bound = try { app.bindService(Intent(RAISE_TO_FOREGROUND).setPackage(pkg), this, Context.BIND_AUTO_CREATE) } catch (e: SecurityException) { false }
            // an app without that service, or one that is slow to answer, gets its message all the same
            if (bound) main.postDelayed(anyway, 1000) else { release(); flush() }
        }

        private fun flush() {
            main.removeCallbacks(anyway)
            waiting.forEach { app.sendBroadcast(it) }
            waiting.clear()
        }

        fun release() {
            main.removeCallbacks(unbind)
            flush()
            try { app.unbindService(this) } catch (e: IllegalArgumentException) { /* was not bound */ }
            bound = false
            up = false
            raised.remove(pkg)
        }

        override fun onServiceConnected(name: ComponentName?, service: IBinder?) { up = true; flush() }
        override fun onNullBinding(name: ComponentName?) { up = true; flush() }
        override fun onServiceDisconnected(name: ComponentName?) { up = false }
        override fun onBindingDied(name: ComponentName?) = release()
    }

    /** What the apps send: REGISTER, UNREGISTER and MESSAGE_ACK. */
    class Receiver : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) {
            val d = CloudApp.get(context).push.distributor
            val token = intent.getStringExtra(TOKEN) ?: return
            val from = sender(context, intent)
            val pending = goAsync()
            MainScope().launch {
                withTimeoutOrNull(9000) { // Android gives a receiver some ten seconds
                    when (intent.action) {
                        REGISTER -> if (from != null) d.register(from, token, intent.getStringExtra("vapid").orEmpty(), intent.getStringExtra("message").orEmpty())
                        UNREGISTER -> d.unregister(from.orEmpty(), token)
                        MESSAGE_ACK -> d.acked(token, intent.getStringExtra("id").orEmpty())
                    }
                }
                pending.finish()
            }
        }

        // Who sent this: Android says so itself when the app asked it to (FLAG_SHARE_IDENTITY, Android 14 and later). An
        // app made for an earlier Android sends a PendingIntent of its own making along, and Android says who made that.
        private fun sender(context: Context, intent: Intent): String? {
            if (Build.VERSION.SDK_INT >= 34) sentFromPackage?.let { return it }
            val pkg = IntentCompat.getParcelableExtra(intent, "pi", PendingIntent::class.java)?.creatorPackage ?: return null
            val target = try { context.packageManager.getApplicationInfo(pkg, 0).targetSdkVersion } catch (e: PackageManager.NameNotFoundException) { return null }
            return if (Build.VERSION.SDK_INT >= 34 && target >= 34) null else pkg // such an app has to use the first way
        }
    }

    /**
     * The link `unifiedpush://link`: how an app finds the distributors on the phone and the person picks one, with
     * Android's own chooser. The answer is a PendingIntent of this app's making, which tells the app who answered.
     */
    class LinkActivity : Activity() {
        override fun onCreate(savedInstanceState: Bundle?) {
            super.onCreate(savedInstanceState)
            if (intent?.data != null && callingPackage != null) {
                val pi = PendingIntent.getBroadcast(this, 0, Intent().setPackage(DUMMY), PendingIntent.FLAG_IMMUTABLE)
                setResult(RESULT_OK, Intent().putExtra("pi", pi))
            } else {
                setResult(RESULT_CANCELED)
            }
            finish()
        }
    }

    companion object {
        const val REGISTER = "org.unifiedpush.android.distributor.REGISTER"
        const val UNREGISTER = "org.unifiedpush.android.distributor.UNREGISTER"
        const val MESSAGE_ACK = "org.unifiedpush.android.distributor.MESSAGE_ACK"
        const val NEW_ENDPOINT = "org.unifiedpush.android.connector.NEW_ENDPOINT"
        const val REGISTRATION_FAILED = "org.unifiedpush.android.connector.REGISTRATION_FAILED"
        const val MESSAGE = "org.unifiedpush.android.connector.MESSAGE"
        const val UNREGISTERED = "org.unifiedpush.android.connector.UNREGISTERED"
        const val TEMP_UNAVAILABLE = "org.unifiedpush.android.connector.TEMP_UNAVAILABLE"
        const val RAISE_TO_FOREGROUND = "org.unifiedpush.android.connector.RAISE_TO_FOREGROUND"
        private const val DUMMY = "org.unifiedpush.dummy_app"
        private const val TOKEN = "token"
        /** How long an app is raised with each message. */
        private const val HOLD = 5000L
        const val CHANNEL = "apps"
        /** "An app uses this now": told apart by their tags. */
        const val JOINED = 5
    }
}
