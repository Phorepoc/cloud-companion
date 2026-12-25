// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.data

import android.content.Context
import com.bompotis.cloudcompanion.api.News

/** What "Stay connected" keeps between runs: whether it is on, what this phone was last told about, the pace each kind of network allowed. */
class PushStore(ctx: Context) : News.Memory {
    private val prefs = ctx.getSharedPreferences("push", Context.MODE_PRIVATE)

    /** Off until the person switches it on. */
    var enabled: Boolean
        get() = prefs.getBoolean("on", false)
        set(v) { prefs.edit().putBoolean("on", v).apply() }

    /** Push for other apps: off until the person switches it on, and only with [enabled]. */
    var apps: Boolean
        get() = prefs.getBoolean("apps", false)
        set(v) { prefs.edit().putBoolean("apps", v).apply() }

    fun pace(net: String): String? = prefs.getString("pace.$net", null)
    fun setPace(net: String, value: String) { prefs.edit().putString("pace.$net", value).apply() }

    override fun number(key: String): Long? = if (prefs.contains("n.$key")) prefs.getLong("n.$key", 0) else null
    override fun setNumber(key: String, value: Long) { prefs.edit().putLong("n.$key", value).apply() }
    override fun names(key: String): Set<String>? = prefs.getStringSet("s.$key", null)
    override fun setNames(key: String, value: Set<String>) { prefs.edit().putStringSet("s.$key", value).apply() }
    override fun forget() { prefs.edit().apply { prefs.all.keys.filter { it.startsWith("n.") || it.startsWith("s.") }.forEach { remove(it) } }.apply() }
}
