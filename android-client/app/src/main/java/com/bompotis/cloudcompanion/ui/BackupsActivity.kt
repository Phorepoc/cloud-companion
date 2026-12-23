// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.app.TimePickerDialog
import android.content.ClipData
import android.content.ClipboardManager
import android.graphics.Typeface
import android.widget.Toast
import com.bompotis.cloudcompanion.R
import com.bompotis.cloudcompanion.api.ApiException
import com.bompotis.cloudcompanion.api.BackupForm
import com.bompotis.cloudcompanion.api.BackupInfo
import com.bompotis.cloudcompanion.api.BackupRules
import com.bompotis.cloudcompanion.api.HostJob
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch
import org.json.JSONObject

/**
 * Backups, as the web app's page: whether the data is backed up, backing up now, where the backups go and when, and
 * turning them off. A backup pauses the server for a minute or two: the screen says so and waits for it to come back.
 * Restoring is done when a new server is set up, not here.
 */
class BackupsActivity : ServerScreen("backups") {
    private var info: BackupInfo? = null
    private var disks: List<BackupInfo.Disk> = emptyList()
    private var job: HostJob? = null
    private var form = BackupForm()
    private var editing = false
    private var moreKinds = false
    private var following = false
    private var wrong = ""

    override suspend fun load() {
        val b = BackupInfo.of(call("GET", "/phe/host/backup"))
        info = b
        if (!editing) form = b.dest?.let { BackupRules.fill(it) } ?: BackupForm(kind = form.kind, usb = form.usb)
        loadDisks()
        // opened while a backup or a restore runs: follow it
        val jobs = try { call("GET", "/phe/host/jobs").optJSONArray("jobs") } catch (e: ApiException) { null }
        val run = (0 until (jobs?.length() ?: 0)).map { HostJob.of(jobs!!.getJSONObject(it)) }.firstOrNull { it.kind == "backup" || it.kind == "restore" }
        if (run != null && !following) track(run) {}
    }

    private suspend fun loadDisks() {
        disks = try { BackupInfo.disks(call("GET", "/phe/host/backup/usb")) } catch (e: ApiException) { emptyList() }
        if (disks.none { it.uuid == form.usb } && disks.isNotEmpty()) form.usb = disks[0].uuid
    }

    override fun show() {
        val b = info ?: return
        val running = job?.running == true
        body.removeAllViews()
        card {
            heading(BackupRules.title(b)).apply { setTextColor(when (BackupRules.health(b)) { "ok" -> color; "wait" -> Ui.TEXT; else -> Ui.NEGATIVE }) }
            note(BackupRules.text(b), Ui.TEXT)
            val line = BackupRules.job(job)
            if (line.isNotEmpty()) note(line, if (job?.failed == true) Ui.NEGATIVE else color, 15f).apply { id = R.id.job_line }
            if (b.on && !editing && !running) buttons(getString(R.string.back_up_now) to { runNow() })
        }
        if (!b.on || editing) setUp(b, running) else {
            card {
                item(getString(R.string.bk_location), BackupRules.where(b.dest, disks)) { editing = true; form = (b.dest?.let { BackupRules.fill(it) } ?: BackupForm()); wrong = ""; show() }
                item(getString(R.string.bk_schedule), getString(R.string.bk_every_night, b.at)) { pickTime(b) }
                note(getString(R.string.bk_restoring), Ui.TEXT)
            }
            card {
                buttons(getString(R.string.bk_turn_off) to (if (running) null else ({
                    confirm(getString(R.string.bk_turn_off_title), getString(R.string.bk_turn_off_text), getString(R.string.bk_turn_off_ok), getString(R.string.bk_keep_on)) { change { call("PUT", "/phe/host/backup", JSONObject().put("on", false)); job = null; load() } }
                })))
            }
        }
    }

    // turning on, or changing where they go: three questions
    private fun setUp(b: BackupInfo, running: Boolean) {
        card {
            heading(getString(R.string.bk_step1))
            for ((id, title, text) in BackupRules.KINDS.filter { it.first != "rest" || moreKinds || form.kind == "rest" }) option(title, text, form.kind == id) {
                form.kind = id
                show()
                if (id == "usb") scope.launch { loadDisks(); show() }
            }
            if (!moreKinds && form.kind != "rest") buttons(getString(R.string.bk_more) to { moreKinds = true; show() })
        }
        card {
            heading(getString(R.string.bk_step2, BackupRules.stepTwo(form.kind)))
            when (form.kind) {
                "usb" -> {
                    if (disks.isEmpty()) note(getString(R.string.bk_no_usb))
                    for (d in disks) option(d.name, d.size, form.usb == d.uuid) { form.usb = d.uuid; show() }
                    buttons(getString(R.string.refresh) to { scope.launch { loadDisks(); show() } })
                }
                "sftp" -> {
                    field(getString(R.string.bk_host), form.host, getString(R.string.bk_host_help), hint = "nas.local") { form.host = it }
                    field(getString(R.string.sys_ssh_user), form.user) { form.user = it }
                    field(getString(R.string.bk_folder), form.folder, getString(R.string.bk_folder_help)) { form.folder = it }
                    note(getString(R.string.bk_allow), Ui.TEXT)
                    note(b.sshKey, Ui.TEXT, 12f).apply { typeface = Typeface.MONOSPACE; setTextIsSelectable(true) }
                    buttons(getString(R.string.bk_copy_key) to {
                        getSystemService(ClipboardManager::class.java).setPrimaryClip(ClipData.newPlainText(getString(R.string.bk_key), b.sshKey))
                        Toast.makeText(this@BackupsActivity, R.string.bk_copied, Toast.LENGTH_SHORT).show()
                    })
                }
                "s3" -> {
                    field(getString(R.string.bk_endpoint), form.endpoint, getString(R.string.bk_endpoint_help), hint = "s3.eu-central-003.backblazeb2.com") { form.endpoint = it }
                    field(getString(R.string.bk_bucket), form.bucket) { form.bucket = it }
                    field(getString(R.string.bk_key_id), form.keyId) { form.keyId = it }
                    field(getString(R.string.bk_secret), form.secret, if (editing) getString(R.string.bk_secret_keep) else "", secret = true) { form.secret = it }
                }
                else -> field(getString(R.string.bk_rest), form.rest, getString(R.string.bk_rest_help), hint = "https://backup.example.com:8000/cloud") { form.rest = it }
            }
        }
        card {
            heading(getString(if (editing) R.string.bk_step3_edit else R.string.bk_step3))
            note(getString(R.string.bk_password_note), Ui.TEXT)
            field(getString(R.string.password), form.pass1, getString(if (editing) R.string.bk_password_keep else R.string.sys_ssh_password_help), secret = true) { form.pass1 = it }
            field(getString(R.string.sys_ssh_password2), form.pass2, secret = true) { form.pass2 = it }
            if (wrong.isNotEmpty()) note(wrong, Ui.NEGATIVE).apply { id = R.id.form_problem }
            val cancel: Pair<CharSequence, (() -> Unit)?> = getString(R.string.cancel) to (if (editing) ({ editing = false; wrong = ""; reload() }) else null)
            if (!running) buttons(getString(if (editing) R.string.save else R.string.bk_turn_on) to { save(b) }, cancel)
        }
    }

    private fun save(b: BackupInfo) {
        wrong = BackupRules.problem(form, editing)
        if (wrong.isNotEmpty()) return show()
        put(JSONObject().put("on", true).put("at", b.at).put("dest", BackupRules.dest(form))) { editing = false; form.pass1 = ""; form.pass2 = ""; form.secret = "" }
    }

    private fun pickTime(b: BackupInfo) {
        val (h, m) = b.at.split(':').map { it.toIntOrNull() ?: 0 }.let { (it.getOrNull(0) ?: 3) to (it.getOrNull(1) ?: 30) }
        TimePickerDialog(this, { _, hour, minute ->
            val at = "%02d:%02d".format(hour, minute)
            if (at != b.at && b.dest != null) put(JSONObject().put("on", true).put("at", at).put("dest", BackupRules.dest(b.dest))) {}
        }, h, m, true).show()
    }

    // the manager checks the place before it saves: a job to follow, or nothing when there was nothing to check
    private fun put(body: JSONObject, done: () -> Unit) = change {
        val j = call("PUT", "/phe/host/backup", body)
        if (j.optString("id").isEmpty()) { done(); load() } else track(HostJob.of(j), done)
    }

    private fun runNow() = change { track(HostJob.of(call("POST", "/phe/host/backup/run", JSONObject()))) {} }

    // a backup pauses the server: the job is followed through that, then the page asks again
    private fun track(first: HostJob, done: () -> Unit) {
        following = true
        scope.launch {
            try {
                val end = follow(first) { j, _ -> job = j; show() }
                if (end.job.failed) wrong = end.job.error
                if (end.job.state == "done") { wrong = ""; done() }
                job = if (end.job.running) null else end.job // forgotten by a manager that restarted: no progress to show any more
                load()
            } catch (e: CancellationException) {
                throw e
            } catch (e: ApiException) {
                say(e.message.orEmpty())
            } finally {
                following = false
            }
            show()
        }
    }
}
