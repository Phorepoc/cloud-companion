// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.app.AlertDialog
import android.content.ActivityNotFoundException
import android.content.Intent
import android.graphics.Typeface
import android.net.Uri
import android.text.format.DateFormat
import android.view.View
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import android.widget.Toast
import com.bompotis.cloudcompanion.R
import com.bompotis.cloudcompanion.api.ApiException
import com.bompotis.cloudcompanion.api.PortainerConfig
import com.bompotis.cloudcompanion.api.ServiceList
import com.bompotis.cloudcompanion.api.ServiceRules
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch
import org.json.JSONObject
import java.util.Date

/**
 * Services, as the web app's page: the containers of the server, from Portainer. A container is started, restarted or
 * stopped (asked first) and its recent log read; Portainer is connected, changed and disconnected here.
 */
class ServicesActivity : ServerScreen("services") {
    private var cfg: PortainerConfig? = null
    private var list: ServiceList? = null
    private var endpoint: Int? = null
    private var changing = false
    private var url = ""
    private var token = ""
    private var insecure = false
    private var wrong = ""

    override suspend fun load() {
        val c = PortainerConfig.of(call("GET", "/phe/services/config"))
        cfg = c
        if (!changing) { url = c.url; insecure = c.insecure }
        list = if (c.configured) loadList() else null
    }

    private suspend fun loadList(): ServiceList? {
        val l = ServiceList.of(call("GET", "/phe/services" + (endpoint?.let { "?endpoint=$it" } ?: "")))
        if (l.endpoint != null) endpoint = l.endpoint
        return if (l.configured) l else null
    }

    override fun show() {
        val c = cfg ?: return
        body.removeAllViews()
        if (!c.configured) {
            if (c.fromEnv) return card { heading(getString(R.string.svc_half_title)); note(getString(R.string.svc_half_text), Ui.TEXT) }.let { }
            card { note(getString(R.string.svc_intro), Ui.TEXT) }
            return form(c, false)
        }
        val l = list
        card {
            note(getString(R.string.svc_from), Ui.TEXT)
            if (l != null && l.open.isNotEmpty()) buttons(getString(R.string.svc_open) to { browse(l.open) })
            if (l != null && l.endpoints.size > 1) item(getString(R.string.svc_environment), l.endpoints.firstOrNull { it.id == endpoint }?.let { ServiceRules.endpoint(it) }.orEmpty()) {
                choose(getString(R.string.svc_environment), l.endpoints.map { ServiceRules.endpoint(it) }, l.endpoints.indexOfFirst { it.id == endpoint }) { i -> endpoint = l.endpoints[i].id; change { list = loadList() } }
            }
        }
        if (l != null) {
            for ((title, items, empty) in ServiceRules.groups(l)) {
                body.addView(Ui.text(this, 14f, Ui.SECONDARY, Ui.bold).apply { text = title; setPadding(d(4), d(4), d(4), d(6)) })
                card {
                    if (items.isEmpty()) note(empty)
                    for (x in items) item(x.name + "  ·  " + ServiceRules.state(x.state), ServiceRules.line(x)) { manage(x) }.apply { contentDescription = getString(R.string.svc_manage, x.name) }
                }
            }
            if (l.stacks.isNotEmpty()) card { heading(getString(R.string.svc_stacks)); note(ServiceRules.stacks(l), Ui.TEXT) }
        }
        if (!c.fromEnv) {
            if (changing) form(c, true) else card {
                heading(getString(R.string.svc_connection))
                note(getString(R.string.svc_connected, c.url), Ui.TEXT)
                buttons(getString(R.string.change) to { changing = true; token = ""; wrong = ""; show() }, getString(R.string.disconnect_word) to {
                    confirm(getString(R.string.svc_disconnect_title), getString(R.string.svc_disconnect_text), getString(R.string.disconnect_word)) {
                        change { call("POST", "/phe/services/config", JSONObject().put("clear", true)); Toast.makeText(this@ServicesActivity, R.string.svc_disconnected, Toast.LENGTH_SHORT).show(); load() }
                    }
                })
            }
        }
    }

    private fun form(c: PortainerConfig, cancel: Boolean) {
        card {
            field(getString(R.string.svc_address), url, getString(R.string.svc_address_help), hint = "https://192.168.1.20:9443") { url = it }
            field(getString(R.string.svc_token), token, getString(if (c.hasToken) R.string.svc_token_keep else R.string.svc_token_help), secret = true) { token = it }
            toggle(getString(R.string.svc_insecure), "", insecure) { insecure = it }
            if (!c.canKeepKeys) note(getString(R.string.svc_no_keys), Ui.NEGATIVE)
            if (wrong.isNotEmpty()) note(wrong, Ui.NEGATIVE).apply { id = R.id.form_problem }
            val connect: Pair<CharSequence, (() -> Unit)?> = getString(if (busy) R.string.connecting else R.string.connect) to (if (c.canKeepKeys) ({ connect(c) }) else null)
            buttons(connect, getString(R.string.cancel) to (if (cancel) ({ changing = false; wrong = ""; show() }) else null))
        }
    }

    private fun connect(c: PortainerConfig) {
        wrong = ServiceRules.formProblem(url, token, c.hasToken)
        if (wrong.isNotEmpty()) return show()
        change {
            try {
                call("POST", "/phe/services/config", JSONObject().put("url", url.trim()).put("token", token.trim()).put("insecure", insecure))
                token = ""
                changing = false
                Toast.makeText(this, R.string.svc_connected_toast, Toast.LENGTH_SHORT).show()
                load()
            } catch (e: ApiException) { wrong = e.message.orEmpty() }
        }
    }

    private fun browse(address: String) {
        try { startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(address))) } catch (e: ActivityNotFoundException) { say(getString(R.string.no_app_for_link)) }
    }

    // one container: what it is, its recent log, and Start, or Restart and Stop
    private fun manage(first: ServiceList.Container) {
        var c = first
        var working = false
        val col = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(d(22), d(8), d(22), 0) }
        val dialog = AlertDialog.Builder(this).setTitle(c.name).setView(ScrollView(this).apply { addView(col) }).setNegativeButton(R.string.close, null).create()
        fun draw(problem: String = "", logs: String? = null) {
            col.removeAllViews()
            fun line(label: Int, value: String) = col.addView(Ui.text(this, 14f).apply { text = getString(label) + ": " + value; setPadding(0, d(3), 0, d(3)) })
            line(R.string.svc_state, "${ServiceRules.state(c.state)} (${c.status})")
            line(R.string.svc_image, c.image)
            if (c.stack.isNotEmpty()) line(R.string.svc_stack, c.stack)
            line(R.string.svc_created, DateFormat.getMediumDateFormat(this).format(Date(c.created * 1000)) + " " + DateFormat.getTimeFormat(this).format(Date(c.created * 1000)))
            if (c.ports.isNotEmpty()) line(R.string.svc_ports, c.ports.joinToString(", ") { ServiceRules.port(it) })
            if (problem.isNotEmpty()) col.addView(Ui.text(this, 14f, Ui.NEGATIVE).apply { text = problem; setPadding(0, d(6), 0, d(6)) })
            if (logs != null) {
                col.addView(Ui.text(this, 14f, Ui.TEXT, Ui.bold).apply { setText(R.string.svc_log); setPadding(0, d(8), 0, d(4)) })
                col.addView(Ui.text(this, 11f).apply { text = logs.ifEmpty { getString(R.string.svc_log_empty) }; typeface = Typeface.MONOSPACE; setTextIsSelectable(true); id = R.id.service_log })
            }
            fun act(label: Int, colour: Int = color, onClick: () -> Unit): TextView = Ui.text(this, 15f, colour).apply {
                setText(label); minHeight = d(44); gravity = android.view.Gravity.CENTER_VERTICAL; isClickable = true; isEnabled = !working; alpha = if (working) 0.5f else 1f
                setOnClickListener { onClick() }
            }.also { col.addView(it) }
            fun run(action: String) {
                working = true
                draw(logs = logs)
                scope.launch {
                    var said = ""
                    try {
                        call("POST", "/phe/services/$endpoint/${Uri.encode(c.id)}/$action", JSONObject())
                        Toast.makeText(this@ServicesActivity, ServiceRules.done(action, c.name), Toast.LENGTH_SHORT).show()
                        list = loadList()
                        show()
                        c = list?.containers?.firstOrNull { it.id == c.id } ?: return@launch dialog.dismiss()
                    } catch (e: CancellationException) { throw e } catch (e: ApiException) { said = e.message.orEmpty() }
                    working = false
                    draw(said, logs)
                }
            }
            act(R.string.svc_show_log) {
                working = true
                draw(logs = logs)
                scope.launch {
                    var said = ""
                    var got = logs
                    try { got = call("GET", "/phe/services/$endpoint/${Uri.encode(c.id)}/logs").optString("logs") } catch (e: CancellationException) { throw e } catch (e: ApiException) { said = e.message.orEmpty() }
                    working = false
                    draw(said, got)
                }
            }
            if (c.state != "running") act(R.string.svc_start) { run("start") } else {
                act(R.string.svc_restart) { run("restart") }
                act(R.string.svc_stop, Ui.NEGATIVE) { confirm(getString(R.string.svc_stop_title, c.name), ServiceRules.stopText(c), getString(R.string.svc_stop)) { run("stop") } }
            }
        }
        draw()
        dialog.show()
    }
}
