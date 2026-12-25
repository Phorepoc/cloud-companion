// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.data

import android.content.Context
import com.bompotis.cloudcompanion.api.Distributor
import com.bompotis.cloudcompanion.api.Distributor.Reg
import org.json.JSONArray
import org.json.JSONObject

/**
 * What push for other apps keeps between runs: the apps' registrations, which apps the person was told about, and the
 * numbers of the last messages (the server sends one again until it hears that it arrived). No message is kept.
 */
class PushApps(ctx: Context) : Distributor.Regs {
    private val prefs = ctx.getSharedPreferences("push_apps", Context.MODE_PRIVATE)
    private var regs: MutableMap<String, Reg>? = null

    private fun map(): MutableMap<String, Reg> = regs ?: LinkedHashMap<String, Reg>().also { m ->
        val a = try { JSONArray(prefs.getString("regs", "[]")) } catch (e: org.json.JSONException) { JSONArray() }
        for (i in 0 until a.length()) a.optJSONObject(i)?.let { o ->
            m[o.optString("token")] = Reg(o.optString("token"), o.optString("app"), o.optString("reg"), o.optString("vapid"), o.optString("about"), o.optLong("created"), o.optLong("last"))
        }
        regs = m
    }

    private fun save() {
        val a = JSONArray()
        for (r in map().values) a.put(JSONObject().put("token", r.token).put("app", r.app).put("reg", r.reg).put("vapid", r.vapid).put("about", r.about).put("created", r.created).put("last", r.last))
        prefs.edit().putString("regs", a.toString()).apply()
    }

    override fun all(): List<Reg> = map().values.toList()
    override fun put(r: Reg) { map()[r.token] = r; save() }
    override fun remove(token: String) { if (map().remove(token) != null) save() }

    override fun known(app: String): Boolean = prefs.getStringSet("known", emptySet()).orEmpty().contains(app)
    override fun know(app: String, told: Boolean) {
        val known = prefs.getStringSet("known", emptySet()).orEmpty()
        prefs.edit().putStringSet("known", if (told) known + app else known - app).apply()
    }

    override fun fresh(mid: Long): Boolean {
        val seen = prefs.getString("mids", "").orEmpty().split(',').filter { it.isNotEmpty() }
        if (mid.toString() in seen) return false
        prefs.edit().putString("mids", (seen + mid.toString()).takeLast(MIDS).joinToString(",")).apply()
        return true
    }

    override var purge: Boolean
        get() = prefs.getBoolean("purge", false)
        set(v) { prefs.edit().putBoolean("purge", v).apply() }

    override fun forget() {
        regs = null
        prefs.edit().clear().apply()
    }

    private companion object {
        /** More than the server keeps for a phone: every message it may send again is still known. */
        const val MIDS = 600
    }
}
