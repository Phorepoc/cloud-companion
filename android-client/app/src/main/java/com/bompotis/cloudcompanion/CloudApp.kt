// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion

import android.app.Activity
import android.app.Application
import android.content.Context
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.Looper
import com.bompotis.cloudcompanion.api.Session
import com.bompotis.cloudcompanion.data.KeystoreCredentials
import kotlinx.coroutines.MainScope
import okhttp3.OkHttpClient
import java.util.concurrent.TimeUnit

/** The app: one [Session] with the server, connected only while a screen is in view. */
class CloudApp : Application() {
    lateinit var session: Session
        private set

    private val handler = Handler(Looper.getMainLooper())
    private var started = 0
    private val idle = Runnable { if (started == 0) session.setActive(false) }

    override fun onCreate() {
        super.onCreate()
        // a ping every 30 s: a connection that died without a word is noticed and opened again
        val http = OkHttpClient.Builder().connectTimeout(10, TimeUnit.SECONDS).readTimeout(30, TimeUnit.SECONDS).pingInterval(30, TimeUnit.SECONDS).build()
        session = Session(KeystoreCredentials(this), http, MainScope(), Build.MODEL.ifBlank { "Android phone" }.take(40))
        session.restore()
        registerActivityLifecycleCallbacks(object : ActivityLifecycleCallbacks {
            override fun onActivityStarted(a: Activity) {
                started++
                handler.removeCallbacks(idle)
                session.setActive(true)
            }
            override fun onActivityStopped(a: Activity) {
                started--
                // not at once: turning the phone stops one screen and starts the next
                if (started == 0) handler.postDelayed(idle, 3000)
            }
            override fun onActivityCreated(a: Activity, b: Bundle?) {}
            override fun onActivityResumed(a: Activity) {}
            override fun onActivityPaused(a: Activity) {}
            override fun onActivitySaveInstanceState(a: Activity, b: Bundle) {}
            override fun onActivityDestroyed(a: Activity) {}
        })
    }

    companion object {
        fun get(context: Context): CloudApp = context.applicationContext as CloudApp
    }
}
