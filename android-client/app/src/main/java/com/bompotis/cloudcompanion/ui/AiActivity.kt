// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.app.AlertDialog
import android.content.ClipData
import android.content.ClipboardManager
import android.graphics.Typeface
import android.text.format.DateFormat
import android.widget.Toast
import com.bompotis.cloudcompanion.R
import com.bompotis.cloudcompanion.api.AiConfig
import com.bompotis.cloudcompanion.api.AiForm
import com.bompotis.cloudcompanion.api.AiKey
import com.bompotis.cloudcompanion.api.AiRules
import com.bompotis.cloudcompanion.api.ApiException
import org.json.JSONObject
import java.util.Date

/**
 * AI, as the web app's page: the AI services the server reaches for its phones (added, changed, switched off, removed),
 * and the keys other apps use them with. A key is shown once, when it is made; the services' own keys stay on the server.
 */
class AiActivity : ServerScreen("ai") {
    private var cfg: AiConfig? = null
    private var keys: List<AiKey> = emptyList()
    private var form: AiForm? = null
    private var wrong = ""

    override suspend fun load() {
        cfg = AiConfig.of(call("GET", "/phe/ai/connections"))
        keys = AiKey.list(call("GET", "/phe/ai/keys"))
    }

    override fun show() {
        val c = cfg ?: return
        body.removeAllViews()
        body.addView(Ui.text(this, 14f, Ui.SECONDARY).apply { setText(R.string.ai_intro); setPadding(d(4), d(2), d(4), d(10)); setLineSpacing(0f, 1.2f) })
        form?.let { return edit(c, it) }
        body.addView(Ui.text(this, 14f, Ui.SECONDARY, Ui.bold).apply { setText(R.string.services_word); setPadding(d(4), d(4), d(4), d(6)) })
        card {
            if (c.connections.isEmpty()) note(getString(R.string.ai_none))
            for (x in c.connections) {
                val (label, bad) = AiRules.badge(x)
                item(x.name + "  ·  " + label, AiRules.line(x, c) + (if (x.enabled && x.error.isNotEmpty()) "\n" + x.error else "") + (if (x.fixed) "\n" + getString(R.string.ai_this_board) else ""),
                    if (x.fixed) null else ({ manage(x) })).apply { if (bad) ((this as android.widget.LinearLayout).getChildAt(0) as android.widget.TextView).setTextColor(Ui.NEGATIVE) }
            }
            buttons(getString(R.string.ai_add) to { form = AiForm(); wrong = ""; show() })
        }
        body.addView(Ui.text(this, 14f, Ui.SECONDARY, Ui.bold).apply { setText(R.string.ai_other_apps); setPadding(d(4), d(4), d(4), d(6)) })
        card {
            note(getString(R.string.ai_other_text), Ui.TEXT)
            note(AiRules.address(session.address?.text.orEmpty()), Ui.TEXT, 14f).apply { typeface = Typeface.MONOSPACE; setTextIsSelectable(true) }
            if (c.openWebUI) note(getString(R.string.ai_openwebui))
            for (k in keys) item(k.name, getString(R.string.ai_key_line, k.last4, DateFormat.getMediumDateFormat(this@AiActivity).format(Date(k.created * 1000)))) {
                confirm(getString(R.string.ai_revoke_title, k.name), getString(R.string.ai_revoke_text), getString(R.string.ai_revoke)) {
                    change { call("DELETE", "/phe/ai/keys/" + android.net.Uri.encode(k.id)); Toast.makeText(this@AiActivity, R.string.ai_revoked, Toast.LENGTH_SHORT).show(); load() }
                }
            }.apply { contentDescription = getString(R.string.ai_revoke_named, k.name) }
            buttons(getString(R.string.ai_new_key) to { newKey() })
        }
    }

    // a service: changed, or removed after a question
    private fun manage(x: AiConfig.Conn) {
        AlertDialog.Builder(this).setTitle(x.name).setItems(arrayOf(getString(R.string.edit), getString(R.string.remove))) { _, which ->
            if (which == 0) { form = AiRules.edit(x); wrong = ""; show() } else confirm(getString(R.string.ai_remove_title, x.name), getString(R.string.ai_remove_text), getString(R.string.remove)) {
                change { call("DELETE", "/phe/ai/connections/" + android.net.Uri.encode(x.id)); Toast.makeText(this@AiActivity, R.string.removed, Toast.LENGTH_SHORT).show(); load() }
            }
        }.setNegativeButton(R.string.cancel, null).show()
    }

    private fun edit(c: AiConfig, f: AiForm) {
        val p = c.preset(f.kind)
        card {
            heading(if (f.id.isEmpty()) getString(R.string.ai_add) else getString(R.string.edit_named, f.name))
            if (f.id.isEmpty()) item(getString(R.string.service_word), p?.name ?: f.kind) {
                choose(getString(R.string.service_word), c.presets.map { it.name }, c.presets.indexOfFirst { it.kind == f.kind }) { i -> f.kind = c.presets[i].kind; f.url = ""; f.name = ""; show() }
            }
            if (p != null && p.hint.isNotEmpty()) note(p.hint)
            field(getString(R.string.sys_name_label), f.name, hint = p?.name.orEmpty()) { f.name = it }
            if (p?.needsUrl == true || f.url.isNotEmpty()) field(getString(R.string.address_word), f.url, hint = if (p?.needsUrl == true) "http://192.168.1.20:11434" else p?.url.orEmpty()) { f.url = it }
            if (p?.keyAllowed == true) field(getString(R.string.ai_api_key), f.key, AiRules.keyHelp(f, p), secret = true) { f.key = it }
            if (p?.keyAllowed == true && !c.canKeepKeys) note(getString(R.string.ai_no_keys), Ui.NEGATIVE)
            toggle(getString(R.string.on), "", f.enabled) { f.enabled = it }
            if (wrong.isNotEmpty()) note(wrong, Ui.NEGATIVE).apply { id = R.id.form_problem }
            buttons(getString(if (busy) R.string.connecting else R.string.save) to { save(c, f) }, getString(R.string.cancel) to { form = null; wrong = ""; show() })
        }
    }

    private fun save(c: AiConfig, f: AiForm) {
        wrong = AiRules.problem(f, c.preset(f.kind))
        if (wrong.isNotEmpty()) return show()
        change {
            try {
                call("POST", "/phe/ai/connections", AiRules.body(f))
                form = null
                Toast.makeText(this, if (f.id.isEmpty()) R.string.connected_word else R.string.saved_word, Toast.LENGTH_SHORT).show()
                load()
            } catch (e: ApiException) { wrong = e.message.orEmpty() }
        }
    }

    private fun newKey() = ask(getString(R.string.ai_new_key), "", listOf(Ask(getString(R.string.ai_key_for), "")), getString(R.string.ai_make_key)) { typed ->
        change {
            val key = call("POST", "/phe/ai/keys", JSONObject().put("name", typed[0].trim())).optString("key")
            load()
            made(key)
        }
        ""
    }

    // the one time the key is shown
    private fun made(key: String) {
        val text = Ui.text(this, 14f).apply { this.text = key; typeface = Typeface.MONOSPACE; setTextIsSelectable(true); setPadding(d(22), d(8), d(22), 0); id = R.id.made_key }
        AlertDialog.Builder(this).setTitle(R.string.ai_made_title).setMessage(R.string.ai_made_text).setView(text)
            .setNeutralButton(R.string.copy) { _, _ ->
                getSystemService(ClipboardManager::class.java).setPrimaryClip(ClipData.newPlainText(getString(R.string.ai_api_key), key))
                Toast.makeText(this, R.string.bk_copied, Toast.LENGTH_SHORT).show()
            }.setPositiveButton(R.string.done, null).show()
    }
}
