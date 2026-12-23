// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.app.AlertDialog
import android.content.ActivityNotFoundException
import android.content.Intent
import android.graphics.Typeface
import android.net.Uri
import android.view.Gravity
import android.view.ViewGroup
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.ScrollView
import com.bompotis.cloudcompanion.R
import com.bompotis.cloudcompanion.api.ApiException
import com.bompotis.cloudcompanion.api.Feature
import com.bompotis.cloudcompanion.api.FeatureHealth
import com.bompotis.cloudcompanion.api.FeatureRules
import com.bompotis.cloudcompanion.api.HostJob
import com.bompotis.cloudcompanion.api.JobRules
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import org.json.JSONObject

/**
 * Features, as the web app's page: the optional parts of a board, installed first, then what can be added. Installing
 * downloads and starts a part and removing stops it; either can restart the server, so the screen follows the work and
 * asks for the list again once the server answers.
 */
class FeaturesActivity : ServerScreen("features") {
    private var model = ""
    private var memory = 0L
    private var features: List<Feature> = emptyList()
    private var health: Map<String, FeatureHealth> = emptyMap()
    private val jobs = HashMap<String, HostJob>()
    private var other: HostJob? = null
    private var poll: Job? = null
    private val working get() = other != null || jobs.values.any { it.running }

    override suspend fun load() {
        call("GET", "/phe/host").optJSONObject("system")?.optJSONObject("board")?.let { model = it.optString("model"); memory = it.optLong("memory") }
        features = Feature.list(call("GET", "/phe/host/features"))
        loadHealth()
        // opened while something runs: a feature's own job is followed, anything else is waited for
        val running = try { call("GET", "/phe/host/jobs").optJSONArray("jobs") } catch (e: ApiException) { null }
        for (j in (0 until (running?.length() ?: 0)).map { HostJob.of(running!!.getJSONObject(it)) }) {
            if (j.feature.isNotEmpty() && jobs[j.feature]?.running != true) track(j.feature, j)
            else if (j.feature.isEmpty() && j.kind in setOf("update", "backup", "restore", "backup-setup") && other == null) waitFor(j)
        }
    }

    private suspend fun loadHealth() {
        try { health = FeatureHealth.map(call("GET", "/phe/host/features/status")) } catch (e: ApiException) { /* a moment without an answer: the rows say nothing about it */ }
    }

    override fun onStart() {
        super.onStart()
        poll = scope.launch { while (isActive) { delay(15000); if (features.isNotEmpty() && !working) { loadHealth(); show() } } }
    }

    override fun onStop() {
        super.onStop()
        poll?.cancel()
    }

    override fun show() {
        body.removeAllViews()
        body.addView(Ui.text(this, 14f, Ui.SECONDARY).apply { text = FeatureRules.board(model, memory); setPadding(d(4), d(2), d(4), d(10)) })
        other?.let { o -> body.addView(Ui.text(this, 14f, color).apply { text = FeatureRules.other(o.kind); setPadding(d(4), 0, d(4), d(10)) }) }
        for ((title, items) in listOf(R.string.installed to features.filter { it.on }, R.string.available to features.filter { !it.on })) {
            if (items.isEmpty()) continue
            body.addView(Ui.text(this, 14f, Ui.SECONDARY, Ui.bold).apply { setText(title); setPadding(d(4), d(4), d(4), d(6)) })
            card { for (f in items) row(f) }
        }
    }

    private fun LinearLayout.row(f: Feature) {
        val job = jobs[f.id]
        val h = health[f.id]
        val line = LinearLayout(context).apply { orientation = LinearLayout.HORIZONTAL; gravity = Gravity.CENTER_VERTICAL; isClickable = true; setOnClickListener { about(f) } }
        line.addView(ImageView(context).apply { setImageDrawable(Ui.Tile.person(f.title, f.id)) }, LinearLayout.LayoutParams(d(43), d(43)).apply { marginEnd = d(11) })
        val texts = item(f.title, FeatureRules.row(f, job, h, features))
        removeView(texts)
        if (f.on && h?.state == "failing") (texts as? LinearLayout)?.getChildAt(1)?.let { (it as android.widget.TextView).setTextColor(Ui.NEGATIVE) }
        line.addView(texts, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
        if (!f.on && !f.core) line.addView(Ui.button(context, getString(if (job?.running == true) R.string.installing else R.string.install)).apply {
            contentDescription = getString(R.string.install_named, f.title)
            val can = FeatureRules.canSwitch(f, working)
            isEnabled = can
            alpha = if (can) 1f else 0.45f
            setOnClickListener { flip(f, true) }
        }, LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { marginStart = d(8) })
        addView(line)
        val said = job?.let { FeatureRules.job(it) }.orEmpty()
        if (said.isNotEmpty()) note(said, if (job?.failed == true) Ui.NEGATIVE else color, 13f)
    }

    // a feature's own page: what it is, how it is doing, Install or Remove
    private fun about(f: Feature) {
        val col = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(d(22), d(8), d(22), 0) }
        fun line(text: CharSequence, colour: Int = Ui.TEXT, size: Float = 15f) = col.addView(Ui.text(this, size, colour).apply { this.text = text; setPadding(0, d(4), 0, d(4)); setLineSpacing(0f, 1.2f) })
        line(f.about)
        FeatureRules.note(f, features).let { if (it.isNotEmpty()) line(it, Ui.SECONDARY) }
        if (f.on) line(getString(if (f.core) R.string.always_on else R.string.installed), Ui.SECONDARY)
        val h = health[f.id]
        if (f.on && h != null) {
            line(FeatureRules.stateTitle(h), if (h.state == "failing") Ui.NEGATIVE else color, 16f)
            if (h.message.isNotEmpty()) line(h.message)
            for (c in h.containers) line(FeatureRules.container(c), Ui.SECONDARY, 14f)
            if (h.logs.isNotEmpty()) {
                line(getString(R.string.latest_log), Ui.SECONDARY, 14f)
                col.addView(Ui.text(this, 12f).apply { text = h.logs; typeface = Typeface.MONOSPACE; setTextIsSelectable(true) })
            }
        }
        val can = FeatureRules.canSwitch(f, working)
        val dialog = AlertDialog.Builder(this).setTitle(f.title).setView(ScrollView(this).apply { addView(col) }).setNegativeButton(R.string.close, null)
        if (!f.core && can) dialog.setPositiveButton(if (f.on) R.string.remove else R.string.install) { _, _ -> flip(f, !f.on) }
        if (f.on && !f.core && f.asked.isNotEmpty() && can) dialog.setNeutralButton(R.string.settings_word) { _, _ -> settings(f) }
        else if (f.url.isNotEmpty()) dialog.setNeutralButton(R.string.website) { _, _ ->
            try { startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(f.url))) } catch (e: ActivityNotFoundException) { say(getString(R.string.no_app_for_link)) }
        }
        dialog.show()
    }

    private fun flip(f: Feature, on: Boolean) = when {
        !on -> run(f, "DELETE", null)
        f.asked.isNotEmpty() -> settings(f)
        else -> run(f, "POST", JSONObject())
    }

    // what the feature needs to know: asked before it is installed, and changed later (a secret left empty stays as it is)
    private fun settings(f: Feature) = ask(f.title, "", f.asked.map { s ->
        Ask(s.label, f.values[s.key].orEmpty(), when { s.secret && f.on -> getString(R.string.keep_current); s.min > 0 -> getString(R.string.at_least, s.min); else -> "" }, s.secret)
    }, getString(if (f.on) R.string.save else R.string.install)) { typed ->
        run(f, "POST", JSONObject().apply { f.asked.forEachIndexed { i, s -> put(s.key, typed[i]) } })
        ""
    }

    private fun run(f: Feature, method: String, settings: JSONObject?) {
        scope.launch {
            try {
                track(f.id, HostJob.of(call(method, "/phe/host/features/" + f.id, settings?.let { JSONObject().put("settings", it) })))
            } catch (e: CancellationException) {
                throw e
            } catch (e: ApiException) {
                jobs[f.id] = HostJob("", "", f.id, "failed", e.message.orEmpty(), emptyList())
                show()
            }
        }
    }

    private fun track(id: String, first: HostJob) {
        jobs[id] = first
        show()
        scope.launch {
            try {
                val end = follow(first) { j, _ -> jobs[id] = j; show() }
                if (end.job.running) jobs.remove(id) // forgotten by a manager that restarted: the list shows where it ended up
            } catch (e: CancellationException) {
                throw e
            } catch (e: ApiException) {
                jobs[id] = HostJob("", "", id, "failed", e.message.orEmpty(), emptyList())
            }
            again()
        }
    }

    // the list again, once the server answers
    private suspend fun again() {
        for (i in 0 until 60) {
            try { load(); say(""); break } catch (e: ApiException) { say(e.message.orEmpty()); delay(1000) }
        }
        show()
    }

    private fun waitFor(first: HostJob) {
        other = first
        scope.launch {
            var j = first
            var away = 0
            while (j.running && away < 600) {
                delay(2000)
                try { j = HostJob.of(call("GET", "/phe/host/jobs/" + j.id)); away = 0 } catch (e: ApiException) { if (JobRules.forgotten(e)) break; away++ }
            }
            other = null
            again()
        }
    }
}
