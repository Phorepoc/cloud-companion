// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import com.bompotis.cloudcompanion.R
import com.bompotis.cloudcompanion.api.HostJob
import com.bompotis.cloudcompanion.api.UpdateInfo
import com.bompotis.cloudcompanion.api.UpdateRules
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch
import org.json.JSONObject

/**
 * Updates, as the web app's page: whether a new version waits, installing it now, and automatic updates. An update stops
 * the server for a few minutes: the screen says what it is doing, waits for the server to come back and shows the result.
 */
class UpdatesActivity : ServerScreen("updates") {
    private var info: UpdateInfo? = null
    private var job: HostJob? = null
    private var away = false
    private var checking = false
    private var following = false

    override suspend fun load() {
        info = UpdateInfo.of(call("GET", "/phe/host/update"))
        // opened while an update is being installed: follow it, rather than offering "Update now" again
        val jobs = call("GET", "/phe/host/jobs").optJSONArray("jobs")
        val run = (0 until (jobs?.length() ?: 0)).map { HostJob.of(jobs!!.getJSONObject(it)) }.firstOrNull { it.kind == "update" }
        if (run != null && !following) track(run)
    }

    override fun show() {
        val i = info ?: return
        val running = job?.running == true
        body.removeAllViews()
        card {
            heading(UpdateRules.title(i)).apply { setTextColor(when (UpdateRules.health(i)) { "new" -> color; "bad" -> Ui.NEGATIVE; else -> Ui.TEXT }) }
            note(UpdateRules.text(i), Ui.TEXT)
            val line = UpdateRules.job(job, away)
            if (line.isNotEmpty()) note(line, if (job?.failed == true) Ui.NEGATIVE else color, 15f).apply { id = R.id.job_line }
            val check: Pair<CharSequence, (() -> Unit)?> = getString(if (checking) R.string.checking else R.string.check_updates) to (if (running || checking) null else ({ check() }))
            if (i.newVersion.isNotEmpty() && !running) buttons(getString(R.string.update_now) to { updateNow() }, check) else buttons(check)
        }
        if (i.notes.isNotEmpty()) card {
            heading(getString(R.string.whats_new, i.newVersion))
            note(i.notes, Ui.TEXT)
        }
        card {
            toggle(getString(R.string.auto_updates), UpdateRules.auto(i), i.auto) { on -> change { info = UpdateInfo.of(call("PUT", "/phe/host/update", JSONObject().put("auto", on))) } }
            item(getString(R.string.installed_version), if (i.version.isNotEmpty()) getString(R.string.cc_version, i.version) else getString(R.string.dev_build))
            when {
                i.last?.ok == true -> item(getString(R.string.last_update), UpdateRules.last(i))
                i.last != null -> item(getString(R.string.last_update_failed), UpdateRules.last(i))
            }
        }
    }

    private fun check() {
        checking = true
        change { try { info = UpdateInfo.of(call("POST", "/phe/host/update/check")) } finally { checking = false } }
    }

    private fun updateNow() = change { track(HostJob.of(call("POST", "/phe/host/update", JSONObject()))) }

    // an update restarts the server and maybe its manager: the job is followed through that gap, then the page asks again
    private fun track(first: HostJob) {
        following = true
        scope.launch {
            try {
                val end = follow(first) { j, gone -> job = j; away = gone; show() }
                job = if (end.job.running) null else end.job // a job the new manager forgot: its result is in what the page asks next
                away = false
                load()
            } catch (e: CancellationException) {
                throw e
            } catch (e: com.bompotis.cloudcompanion.api.ApiException) {
                say(e.message.orEmpty())
            } finally {
                following = false
            }
            show()
        }
    }
}
