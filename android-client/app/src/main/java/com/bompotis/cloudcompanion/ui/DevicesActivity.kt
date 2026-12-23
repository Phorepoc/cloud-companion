// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.app.AlertDialog
import android.content.ClipData
import android.content.ClipboardManager
import android.content.Intent
import android.graphics.Color
import android.graphics.Typeface
import android.graphics.drawable.GradientDrawable
import android.os.Bundle
import android.os.SystemClock
import android.text.format.DateFormat
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import android.widget.Toast
import androidx.recyclerview.widget.LinearLayoutManager
import androidx.recyclerview.widget.RecyclerView
import com.bompotis.cloudcompanion.R
import com.bompotis.cloudcompanion.api.ApiException
import com.bompotis.cloudcompanion.api.Device
import com.bompotis.cloudcompanion.api.Frame
import com.bompotis.cloudcompanion.api.PairCode
import com.bompotis.cloudcompanion.api.maps
import com.bompotis.cloudcompanion.api.str
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import java.util.Date

/**
 * Devices, as the web app's page: the phones, computers and browsers connected to the account. An admin device signs
 * another one out (it is asked first) and makes the code a new device connects with.
 */
class DevicesActivity : Screen() {
    private lateinit var problem: TextView
    private lateinit var note: TextView
    private val adapter = Adapter()
    private var devices: List<Device> = emptyList()
    private var loaded = false

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val d = { v: Int -> Ui.dp(this, v) }
        val header = Ui.Header(this, getString(R.string.devices), COLOR)
        header.subtitle(getString(R.string.devices_subtitle))
        val pair = header.action(getString(R.string.pair_device)) { startActivity(Intent(this, PairCodeActivity::class.java)) }
        val box = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        fun margins() = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { setMargins(d(12), d(10), d(12), d(4)) }
        problem = Ui.banner(this)
        box.addView(problem, margins())
        note = Ui.banner(this, error = false)
        box.addView(note, margins())
        val list = RecyclerView(this).apply {
            layoutManager = LinearLayoutManager(this@DevicesActivity)
            adapter = this@DevicesActivity.adapter
            itemAnimator = null
            clipToPadding = false
        }
        box.addView(list, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f))
        page(header, box, list)
        if (!session.admin) {
            pair.visibility = View.GONE
            note.setText(R.string.devices_admin_only)
            note.visibility = View.VISIBLE
        }
    }

    // back from pairing: the new device is in the list
    override fun onStart() {
        super.onStart()
        if (loaded) load()
    }

    override fun onOnline() = load()

    private fun load() {
        if (session.admin && !session.request("devices")) say(getString(R.string.not_connected))
    }

    override fun onFrame(frame: Frame) {
        when (frame.str("t")) {
            "devicelist" -> {
                devices = frame.maps("list").map(Device::of)
                loaded = true
                say("")
                adapter.notifyDataSetChanged()
            }
            "error" -> if (Regex("admin only").containsMatchIn(frame.str("msg"))) say(frame.str("msg"))
        }
    }

    private fun say(message: String) {
        problem.text = message
        problem.visibility = if (message.isEmpty()) View.GONE else View.VISIBLE
    }

    private fun time(t: Long): String = Date(t * 1000).let { DateFormat.getDateFormat(this).format(it) + " " + DateFormat.getTimeFormat(this).format(it) }

    private fun confirm(d: Device) {
        AlertDialog.Builder(this).setTitle(getString(R.string.sign_out_device, d.name.ifEmpty { d.id })).setMessage(R.string.sign_out_device_text)
            .setPositiveButton(R.string.sign_out) { _, _ ->
                if (!session.request("revoke", mapOf("id" to d.id))) return@setPositiveButton say(getString(R.string.not_connected))
                scope.launch { delay(300); load() }
            }
            .setNegativeButton(android.R.string.cancel, null).show()
    }

    private class Holder(val row: Ui.Row, val out: TextView) : RecyclerView.ViewHolder(row.view)

    private inner class Adapter : RecyclerView.Adapter<Holder>() {
        override fun getItemCount() = devices.size

        override fun onCreateViewHolder(parent: ViewGroup, viewType: Int): Holder {
            val row = Ui.Row(parent.context)
            row.sub.maxLines = 3
            val out = Ui.link(parent.context, getString(R.string.sign_out)).apply { setTextColor(Ui.NEGATIVE); setPadding(Ui.dp(context, 10), 0, Ui.dp(context, 4), 0) }
            row.line.addView(out)
            return Holder(row, out)
        }

        override fun onBindViewHolder(holder: Holder, position: Int) {
            val d = devices[position]
            val mine = d.id == session.creds?.dev
            val name = d.name.ifEmpty { d.id }
            holder.row.picture.setImageDrawable(Ui.glyph(if (d.admin) COLOR else 0xFF4591FF.toInt(), if (Regex("phone|n9|android|symbian", RegexOption.IGNORE_CASE).containsMatchIn(d.name)) "phone" else "globe"))
            val marks = listOfNotNull(if (mine) getString(R.string.this_device) else null, if (d.admin) getString(R.string.admin) else null, if (d.revoked) getString(R.string.signed_out) else null)
            holder.row.set(name, (if (marks.isEmpty()) "" else marks.joinToString(" · ") + "\n") +
                getString(R.string.device_times, time(d.created), if (d.seen > 0) time(d.seen) else getString(R.string.never)))
            holder.row.view.alpha = if (d.revoked) 0.55f else 1f
            holder.out.visibility = if (mine || d.revoked) View.GONE else View.VISIBLE
            holder.out.contentDescription = getString(R.string.sign_out_device, name)
            holder.out.setOnClickListener { confirm(d) }
        }
    }

    companion object {
        const val COLOR = 0xFFF77219.toInt()
    }
}

/**
 * Pair a new device, as the web app's Settings: a single-use code made on the server, shown large with the time it has
 * left and the server certificate's fingerprint the new device can check.
 */
class PairCodeActivity : Screen() {
    private lateinit var normalTab: TextView
    private lateinit var adminTab: TextView
    private lateinit var adminNote: TextView
    private lateinit var problem: TextView
    private lateinit var make: TextView
    private lateinit var result: LinearLayout
    private lateinit var codeText: TextView
    private lateinit var left: TextView
    private lateinit var print: TextView
    private lateinit var printLabel: TextView
    private var admin = false
    private var code: PairCode? = null
    private var until = 0L // on the phone's own clock since it started: a changed wall clock does not move it
    private var busy = false

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val d = { v: Int -> Ui.dp(this, v) }
        val header = Ui.Header(this, getString(R.string.pair_new_title), DevicesActivity.COLOR)
        val col = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(d(16), d(16), d(16), d(24)) }
        col.addView(Ui.text(this, 15f, 0xFF3C4043.toInt()).apply { setText(R.string.pair_intro); setLineSpacing(0f, 1.2f) })
        val tabs = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL; setPadding(0, d(14), 0, 0) }
        fun tab(label: Int, on: Boolean) = Ui.text(this, 15f).apply {
            setText(label)
            gravity = Gravity.CENTER
            minHeight = d(40)
            isClickable = true
            setOnClickListener { admin = on; show() }
        }
        normalTab = tab(R.string.normal_device, false)
        adminTab = tab(R.string.admin_device, true)
        tabs.addView(normalTab, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
        tabs.addView(adminTab, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f).apply { marginStart = d(8) })
        col.addView(tabs)
        fun below(top: Int) = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { topMargin = d(top) }
        adminNote = Ui.banner(this, error = false).apply { setText(R.string.admin_device_note) }
        col.addView(adminNote, below(12))
        problem = Ui.banner(this)
        col.addView(problem, below(12))
        make = Ui.button(this, getString(R.string.make_code)).apply { setOnClickListener { make() } }
        col.addView(make, below(16))
        result = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; visibility = View.GONE }
        codeText = Ui.text(this, 34f, Ui.TEXT).apply {
            typeface = Typeface.MONOSPACE
            gravity = Gravity.CENTER
            letterSpacing = 0.08f
            setTextIsSelectable(true)
            background = GradientDrawable().apply { setColor(Color.WHITE); cornerRadius = d(10).toFloat(); setStroke(d(1), Ui.SEPARATOR) }
            setPadding(d(8), d(18), d(8), d(18))
        }
        result.addView(codeText, below(20))
        left = Ui.text(this, 14f, Ui.SECONDARY).apply { gravity = Gravity.CENTER; setPadding(0, d(8), 0, 0) }
        result.addView(left)
        result.addView(Ui.link(this, getString(R.string.copy_code)).apply { gravity = Gravity.CENTER; setOnClickListener { copy(code?.code.orEmpty(), R.string.code_copied) } })
        printLabel = Ui.text(this, 13f, Ui.SECONDARY).apply { setText(R.string.fingerprint_label); setPadding(0, d(14), 0, d(4)); setLineSpacing(0f, 1.15f) }
        result.addView(printLabel)
        print = Ui.text(this, 13f).apply { typeface = Typeface.MONOSPACE; setTextIsSelectable(true); setLineSpacing(0f, 1.2f) }
        result.addView(print)
        col.addView(result)
        val scroll = ScrollView(this).apply { addView(col); clipToPadding = false }
        page(header, scroll)
        if (!session.admin) { make.visibility = View.GONE; tabs.visibility = View.GONE; problem.setText(R.string.pair_admin_only); problem.visibility = View.VISIBLE }
        show()
        scope.launch { while (true) { tick(); delay(1000) } }
    }

    private fun show() {
        for ((t, on) in listOf(normalTab to !admin, adminTab to admin)) {
            t.setTextColor(if (on) Color.WHITE else Ui.TEXT)
            t.background = GradientDrawable().apply { setColor(if (on) DevicesActivity.COLOR else 0x14000000); cornerRadius = Ui.dp(this@PairCodeActivity, 8).toFloat() }
        }
        adminNote.visibility = if (admin) View.VISIBLE else View.GONE
    }

    private fun make() {
        if (busy) return
        busy = true
        make.alpha = 0.5f
        problem.visibility = View.GONE
        scope.launch {
            try {
                val c = session.api { rest, creds -> rest.pairCode(creds, admin) }
                code = c
                until = SystemClock.elapsedRealtime() + c.ttl * 1000L
                codeText.text = c.code
                print.text = c.fingerprint.chunked(4).joinToString(" ")
                val has = c.fingerprint.isNotEmpty()
                print.visibility = if (has) View.VISIBLE else View.GONE
                printLabel.visibility = print.visibility
                result.visibility = View.VISIBLE
                make.setText(R.string.make_another_code)
                tick()
            } catch (e: CancellationException) {
                throw e
            } catch (e: ApiException) {
                problem.text = e.message
                problem.visibility = View.VISIBLE
            }
            busy = false
            make.alpha = 1f
        }
    }

    private fun tick() {
        val c = code ?: return
        val s = ((until - SystemClock.elapsedRealtime()) / 1000).coerceAtLeast(0)
        left.text = if (s == 0L) getString(R.string.code_expired)
            else getString(R.string.code_expires, "%d:%02d".format(s / 60, s % 60), getString(if (c.admin) R.string.admin_device_small else R.string.normal_device_small))
        codeText.alpha = if (s == 0L) 0.35f else 1f
    }

    private fun copy(text: String, said: Int) {
        getSystemService(ClipboardManager::class.java).setPrimaryClip(ClipData.newPlainText("", text))
        Toast.makeText(this, said, Toast.LENGTH_SHORT).show()
    }
}
