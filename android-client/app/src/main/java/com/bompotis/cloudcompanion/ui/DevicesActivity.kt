// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.app.AlertDialog
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Context
import android.content.Intent
import android.graphics.Typeface
import android.os.Bundle
import android.os.SystemClock
import android.text.format.DateFormat
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.widget.LinearLayout
import android.widget.TextView
import android.widget.Toast
import androidx.recyclerview.widget.LinearLayoutManager
import androidx.recyclerview.widget.RecyclerView
import com.bompotis.cloudcompanion.R
import com.bompotis.cloudcompanion.api.Access
import com.bompotis.cloudcompanion.api.ApiException
import com.bompotis.cloudcompanion.api.Device
import com.bompotis.cloudcompanion.api.Frame
import com.bompotis.cloudcompanion.api.PairCode
import com.bompotis.cloudcompanion.api.Section
import com.bompotis.cloudcompanion.api.maps
import com.bompotis.cloudcompanion.api.str
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import java.util.Date

/**
 * Devices, as the web app's page: the phones, computers and browsers connected to the account. A tap opens the device's own
 * page ([DeviceActivity]); Pair makes the code a new one connects with ([PairCodeActivity]).
 */
class DevicesActivity : Screen() {
    override val needs = listOf(Access.MANAGE)
    private lateinit var problem: TextView
    private val adapter = Adapter()
    private var devices: List<Device> = emptyList()
    private var loaded = false

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val d = { v: Int -> Ui.dp(this, v) }
        val header = Ui.Header(this, getString(R.string.devices), COLOR)
        header.subtitle(getString(R.string.devices_subtitle))
        header.action(getString(R.string.pair_device)) { startActivity(Intent(this, PairCodeActivity::class.java)) }
        val box = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        problem = Ui.banner(this)
        box.addView(problem, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { setMargins(d(12), d(10), d(12), d(4)) })
        val list = RecyclerView(this).apply {
            layoutManager = LinearLayoutManager(this@DevicesActivity)
            adapter = this@DevicesActivity.adapter
            itemAnimator = null
            clipToPadding = false
        }
        box.addView(list, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f))
        page(header, box, list)
    }

    // back from pairing or from a device's page: the list may have changed
    override fun onStart() {
        super.onStart()
        if (loaded) load()
    }

    override fun onOnline() = load()

    private fun load() { if (!session.request("devices")) say(getString(R.string.not_connected)) }

    override fun onFrame(frame: Frame) {
        when (frame.str("t")) {
            "devicelist" -> {
                devices = frame.maps("list").map { Device.of(it, session.lists) }
                loaded = true
                say("")
                adapter.notifyDataSetChanged()
            }
            "error" -> if (frame.str("code") == "access") say(frame.str("msg"))
        }
    }

    private fun say(message: String) {
        problem.text = message
        problem.visibility = if (message.isEmpty()) View.GONE else View.VISIBLE
    }

    private class Holder(val row: Ui.Row) : RecyclerView.ViewHolder(row.view)

    private inner class Adapter : RecyclerView.Adapter<Holder>() {
        override fun getItemCount() = devices.size

        override fun onCreateViewHolder(parent: ViewGroup, viewType: Int) = Holder(Ui.Row(parent.context).apply { sub.maxLines = 3 })

        override fun onBindViewHolder(holder: Holder, position: Int) {
            val d = devices[position]
            holder.row.picture.setImageDrawable(Ui.glyph(0xFF4591FF.toInt(), if (Regex("phone|n9|android|symbian", RegexOption.IGNORE_CASE).containsMatchIn(d.name)) "phone" else "globe"))
            val marks = listOfNotNull(if (d.id == session.creds?.dev) getString(R.string.this_device) else null, if (d.access.manage && !d.revoked) getString(R.string.can_manage) else null, if (d.revoked) getString(R.string.signed_out) else null)
            holder.row.set(d.name.ifEmpty { d.id }, (if (marks.isEmpty()) "" else marks.joinToString(" · ") + "\n") + getString(R.string.last_seen, seen(this@DevicesActivity, d.seen)))
            holder.row.view.alpha = if (d.revoked) 0.55f else 1f
            holder.row.line.setOnClickListener { startActivity(Intent(this@DevicesActivity, DeviceActivity::class.java).putExtra("id", d.id)) }
        }
    }

    companion object {
        const val COLOR = 0xFFF77219.toInt()
        fun time(ctx: Context, t: Long): String = Date(t * 1000).let { DateFormat.getDateFormat(ctx).format(it) + " " + DateFormat.getTimeFormat(ctx).format(it) }
        fun seen(ctx: Context, t: Long): String = if (t > 0) time(ctx, t) else ctx.getString(R.string.never)
    }
}

/**
 * One device, as its page in the web app: its name, when it was last seen, whether it can manage Cloud Companion, its level
 * for each kind of data, and signing it out. A change is made at once; the page shows what the server kept.
 */
class DeviceActivity : ServerScreen("devices") {
    private var device: Device? = null
    private val id get() = intent.getStringExtra("id").orEmpty()

    override suspend fun load() { if (!session.request("devices")) throw ApiException(getString(R.string.not_connected)) }

    override fun onFrame(frame: Frame) {
        if (frame.str("t") != "devicelist" || busy) return
        device = frame.maps("list").map { Device.of(it, session.lists) }.firstOrNull { it.id == id } ?: return finish()
        show()
    }

    override fun show() {
        val d = device ?: return
        val mine = d.id == session.creds?.dev
        body.removeAllViews()
        card {
            heading(d.name.ifEmpty { d.id })
            note((if (mine) getString(R.string.this_device) + ". " else "") + getString(R.string.device_times, DevicesActivity.time(this@DeviceActivity, d.created), DevicesActivity.seen(this@DeviceActivity, d.seen)))
            if (d.revoked) note(getString(R.string.device_signed_out))
        }
        if (d.revoked) return
        card {
            if (session.lists) accessRows(d.access) { a ->
                if (mine && d.access.manage && !a.manage) stepDown(a) else save(a)
            } else {
                if (d.access.manage) note(getString(R.string.can_manage), Ui.TEXT)
                note(getString(R.string.access_needs_update))
            }
        }
        if (!mine) card { buttons(getString(R.string.sign_out) to { signOut(d) }) }
    }

    private fun save(a: Access) = change {
        val kept = session.api { rest, c -> rest.setAccess(c, id, a) }
        device = device?.let { Device(it.id, it.name, it.created, it.seen, it.revoked, kept) }
    }

    // taking the settings away from this very phone is asked first: it can't give them back to itself
    private fun stepDown(a: Access) {
        AlertDialog.Builder(this).setTitle(R.string.step_down_title).setMessage(R.string.step_down_text).setNegativeButton(R.string.cancel, null)
            .setPositiveButton(R.string.step_down) { _, _ -> save(a) }.setOnDismissListener { show() }.show()
    }

    private fun signOut(d: Device) = confirm(getString(R.string.sign_out_device, d.name.ifEmpty { d.id }), getString(R.string.sign_out_device_text), getString(R.string.sign_out)) {
        change {
            if (!session.request("revoke", mapOf("id" to d.id))) throw ApiException(getString(R.string.not_connected))
            finish()
        }
    }
}

/**
 * Pair a new device, as the web app's Settings: what the new device may do, then a single-use code made on the server that
 * carries it, shown large with the time it has left and the server certificate's fingerprint the new device can check.
 */
class PairCodeActivity : ServerScreen(Section("devices", "Pair a new device", "window", DevicesActivity.COLOR, needs = listOf(Access.MANAGE))) {
    private var access = Access.ORDINARY
    private var code: PairCode? = null
    private var until = 0L // on the phone's own clock since it started: a changed wall clock does not move it
    private var leftText: TextView? = null
    private var codeText: TextView? = null

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        show()
        scope.launch { while (true) { tick(); delay(1000) } }
    }

    override suspend fun load() {}

    override fun show() {
        body.removeAllViews()
        body.addView(Ui.text(this, 14f, Ui.SECONDARY).apply { setText(R.string.pair_intro); setPadding(d(4), d(2), d(4), d(8)); setLineSpacing(0f, 1.2f) })
        // the list belongs to the code: a changed list asks for a new one
        card {
            accessRows(access, if (session.lists) null else emptyList()) { a -> access = a; code = null; show() }
            if (!session.lists) note(getString(R.string.access_needs_update))
        }
        val c = code
        card {
            if (c != null) {
                codeText = Ui.text(context, 34f, Ui.TEXT).apply { text = c.code; typeface = Typeface.MONOSPACE; gravity = Gravity.CENTER; letterSpacing = 0.08f; setTextIsSelectable(true); setPadding(0, d(14), 0, d(4)) }.also { addView(it) }
                leftText = note("").apply { gravity = Gravity.CENTER }
                addView(Ui.link(context, getString(R.string.copy_code)).apply { gravity = Gravity.CENTER; setOnClickListener { copy(c.code) } })
                if (c.fingerprint.isNotEmpty()) {
                    note(getString(R.string.fingerprint_label), size = 13f)
                    note(c.fingerprint.chunked(4).joinToString(" "), Ui.TEXT, 13f).apply { typeface = Typeface.MONOSPACE; setTextIsSelectable(true) }
                }
            }
            buttons(getString(if (c == null) R.string.make_code else R.string.make_another_code) to { make() })
        }
        tick()
    }

    private fun make() = change {
        val c = session.api { rest, creds -> rest.pairCode(creds, access) }
        code = c
        until = SystemClock.elapsedRealtime() + c.ttl * 1000L
    }

    private fun tick() {
        if (code == null) return
        val s = ((until - SystemClock.elapsedRealtime()) / 1000).coerceAtLeast(0)
        leftText?.text = if (s == 0L) getString(R.string.code_expired) else getString(R.string.code_expires, "%d:%02d".format(s / 60, s % 60))
        codeText?.alpha = if (s == 0L) 0.35f else 1f
    }

    private fun copy(text: String) {
        getSystemService(ClipboardManager::class.java).setPrimaryClip(ClipData.newPlainText("", text))
        Toast.makeText(this, R.string.code_copied, Toast.LENGTH_SHORT).show()
    }
}
