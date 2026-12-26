// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.app.AlertDialog
import android.content.ActivityNotFoundException
import android.content.Intent
import android.graphics.BitmapFactory
import android.net.Uri
import android.text.InputType
import android.util.Base64
import android.view.Gravity
import android.view.View
import android.widget.CheckBox
import android.widget.EditText
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.TextView
import com.bompotis.cloudcompanion.R
import com.bompotis.cloudcompanion.api.Access
import com.bompotis.cloudcompanion.api.ApiException
import com.bompotis.cloudcompanion.api.ConnAccount
import com.bompotis.cloudcompanion.api.ConnField
import com.bompotis.cloudcompanion.api.ConnRules
import com.bompotis.cloudcompanion.api.Duplicate
import com.bompotis.cloudcompanion.api.MadeLogin
import com.bompotis.cloudcompanion.api.OAuthProvider
import com.bompotis.cloudcompanion.api.Routing
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch
import org.json.JSONArray
import org.json.JSONObject

/**
 * Connections, as the web app's page: the accounts the server copies from and sends through (added, tested, synced,
 * removed), who gets which message (phone logins, rules, who hears each connection), and contacts that look like the
 * same person. An account's password goes to the server once, when it is tested or added, and is not kept here.
 */
class ConnectionsActivity : ServerScreen("connections") {
    private var accounts: List<ConnAccount> = emptyList()
    private var hub = true
    private var providers: List<OAuthProvider> = emptyList()
    private var routing: Routing? = null
    private var newLogin = ""
    private var login: String? = null // the login whose access is open
    private var made: MadeLogin? = null
    private var saved = false
    private var dups: List<Duplicate>? = null
    private var undo: Pair<String, String>? = null // a merge on an account that can still be undone: its id, and the account's name
    private var poll: Job? = null

    // the account being added
    private var form: MutableMap<String, String>? = null
    private var drawn: List<String> = emptyList()
    private var result: Pair<Boolean, String>? = null
    private var qr = ""
    private var sign: Job? = null
    private var signState = ""
    private var signError = ""
    private var signPicture = ""
    private var signName = ""
    private var signLink = ""
    private var signId = ""
    private var telegramUser = 0L
    private var telegramPassword = ""

    override suspend fun load() {
        loadAccounts()
        providers = try { OAuthProvider.list(call("GET", "/phe/oauth/providers")) } catch (e: ApiException) { emptyList() }
        loadRouting()
    }

    private suspend fun loadAccounts() {
        val j = call("GET", "/phe/connections")
        accounts = ConnAccount.list(j)
        hub = j.optBoolean("hub", true)
    }

    private suspend fun loadRouting() { routing = Routing.of(call("GET", "/phe/routing")) }

    override fun onStart() {
        super.onStart()
        // an account's state changes on its own (syncing, a problem): asked again every ten seconds, drawn only when it differs
        poll = scope.launch {
            while (isActive) {
                delay(10000)
                if (form != null || busy || routing == null) continue
                val before = accounts.map { listOf(it.id, it.status, it.lastSync, it.lastError) }
                try { loadAccounts() } catch (e: ApiException) { continue }
                if (before != accounts.map { listOf(it.id, it.status, it.lastSync, it.lastError) }) show()
            }
        }
    }

    override fun onStop() {
        super.onStop()
        poll?.cancel()
    }

    private fun title(text: Int) = body.addView(Ui.text(this, 14f, Ui.SECONDARY, Ui.bold).apply { setText(text); setPadding(d(4), d(8), d(4), d(6)) })

    override fun show() {
        val r = routing ?: return
        body.removeAllViews()
        form?.let { return add(it) }
        login?.let { return loginAccess(r, it) }
        body.addView(Ui.text(this, 14f, Ui.SECONDARY).apply { setText(R.string.conn_intro); setPadding(d(4), d(2), d(4), d(8)); setLineSpacing(0f, 1.2f) })
        if (!hub) card { note(getString(R.string.conn_no_hub), Ui.TEXT) }

        title(R.string.conn_accounts)
        card {
            if (accounts.isEmpty()) note(getString(R.string.conn_none))
            val now = System.currentTimeMillis() / 1000
            for (a in accounts) row(a.name, a.name + "  ·  " + ConnRules.status(a), ConnRules.line(a, now) + (if (a.writes) "\n" + Access.LEVELS[a.access] else "") + (if (a.lastError.isNotEmpty()) "\n" + a.lastError else ""),
                *(if (a.writes) arrayOf(getString(R.string.conn_access) to { accountAccess(a) }) else emptyArray()),
                getString(R.string.sync) to { sync(a) },
                getString(R.string.remove) to { confirm(getString(R.string.conn_remove_title), ConnRules.removeText(a), getString(R.string.remove)) { change { call("POST", "/phe/connections/remove", JSONObject().put("id", a.id)); loadAccounts() } } })
            buttons(getString(R.string.conn_add) to { openForm() })
            for (p in providers) item(getString(R.string.conn_sign_in_with, p.label)) { oauth(p) }
        }

        title(R.string.conn_messaging)
        card { note(getString(R.string.conn_messaging_text)) }
        title(R.string.conn_logins)
        card {
            if (r.logins.isEmpty()) note(getString(R.string.conn_no_logins))
            for (l in r.logins) row(l, l, getString(R.string.conn_login_line) + (if (session.lists) "\n" + Access.detail(r.access[l].orEmpty(), Access.LOGIN_KINDS) else ""), *(if (session.lists) arrayOf(getString(R.string.conn_access) to { login = l; show() }) else emptyArray()), getString(R.string.remove) to {
                change { call("POST", "/phe/sip/logins/remove", JSONObject().put("name", l)); if (made?.name == l) made = null; loadRouting() }
            })
            field(getString(R.string.conn_new_login), newLogin, hint = getString(R.string.conn_new_login_hint)) { newLogin = it }
            buttons(getString(R.string.add) to {
                val name = newLogin.trim().lowercase()
                if (name.isNotEmpty()) change { made = MadeLogin.of(call("POST", "/phe/sip/logins", JSONObject().put("name", name))); newLogin = ""; loadRouting() }
            })
            made?.let { note(it.text, Ui.TEXT).apply { setTextIsSelectable(true); id = R.id.made_key } }
        }
        title(R.string.conn_rules)
        card {
            if (r.routes.isEmpty()) note(getString(R.string.conn_no_rules))
            r.routes.forEachIndexed { i, route -> item("${i + 1}. " + r.text(route)) { rule(r, i) } }
            buttons(getString(R.string.conn_add_rule) to { r.routes.add(r.newRoute()); saved = false; show(); rule(r, r.routes.size - 1) })
        }
        title(R.string.conn_receivers)
        card {
            for (c in r.connections) item(c.label, r.heard(c.id)) { receivers(r, c) }
            buttons(getString(R.string.save) to { change { saved = false; call("PUT", "/phe/routing", r.body()); saved = true; loadRouting() } })
            if (saved) note(getString(R.string.saved_word), Ui.TEXT)
        }

        title(R.string.conn_duplicates)
        card {
            note(getString(R.string.conn_duplicates_text))
            buttons(getString(R.string.conn_find_duplicates) to { change { findDuplicates() } })
            val found = dups
            if (found != null && found.isEmpty()) note(getString(R.string.conn_no_duplicates), Ui.TEXT)
            for (x in found.orEmpty()) item(getString(R.string.conn_pair, x.nameA, x.nameB), x.reason) { duplicate(x) }
            undo?.let { u ->
                note(getString(R.string.conn_merged_on, u.second), Ui.TEXT)
                buttons(getString(R.string.undo) to { change { call("POST", "/phe/devmerge/undo", JSONObject().put("id", u.first)); undo = null; findDuplicates() } })
            }
        }
    }

    private suspend fun findDuplicates() { dups = Duplicate.list(call("GET", "/phe/duplicates")) }

    // what Cloud Companion may do on the account itself: read only sends nothing through it and changes nothing on it
    private fun accountAccess(a: ConnAccount) {
        val levels = listOf(Access.READ, Access.CHANGE)
        choose(a.name, levels.map { Access.LEVELS.getValue(it) }, levels.indexOf(a.access)) { i ->
            change { call("PUT", "/phe/connections/" + Uri.encode(a.id) + "/access", JSONObject().put("access", levels[i])); loadAccounts() }
        }
    }

    private fun loginAccess(r: Routing, name: String) {
        ownBack(true)
        card {
            heading(name)
            accessRows(Access(false, r.access[name].orEmpty()), Access.LOGIN_KINDS, manage = false) { a ->
                change { call("PUT", "/phe/sip/logins/" + Uri.encode(name) + "/access", JSONObject().put("access", a.kindsJson())); loadRouting() }
            }
            buttons(getString(R.string.done) to { onBack() })
        }
    }

    private fun sync(a: ConnAccount) = change {
        try {
            val r = call("POST", "/phe/connections/sync", JSONObject().put("id", a.id))
            if (!r.optBoolean("ok")) say(a.name + ": " + r.optString("detail"))
        } finally { try { loadAccounts() } catch (e: ApiException) { /* said already */ } }
    }

    // ---- who gets which message

    private fun rule(r: Routing, i: Int) {
        val route = r.routes.getOrNull(i) ?: return
        val conn = r.conn(route.conn)
        val rows = mutableListOf<Pair<String, () -> Unit>>()
        rows += getString(R.string.conn_addresses) + ": " + (Routing.KINDS.firstOrNull { it.first == route.kind }?.second ?: route.kind) to {
            choose(getString(R.string.conn_addresses), Routing.KINDS.map { it.second }, Routing.KINDS.indexOfFirst { it.first == route.kind }) { k -> route.kind = Routing.KINDS[k].first; show(); rule(r, i) }
        }
        if (route.kind == "prefix") rows += getString(R.string.conn_starting_with) + ": " + route.value to {
            ask(getString(R.string.conn_starting_with), "", listOf(Ask(getString(R.string.conn_starting_with), route.value, "signal.")), getString(R.string.done)) { typed -> route.value = typed[0]; show(); rule(r, i); "" }
        }
        rows += getString(R.string.conn_go_to) + ": " + (conn?.label ?: route.conn) to {
            choose(getString(R.string.conn_go_to), r.connections.map { it.label }, r.connections.indexOfFirst { it.id == route.conn }) { k -> route.conn = r.connections[k].id; route.opt = ""; show(); rule(r, i) }
        }
        val ways = conn?.options.orEmpty()
        if (ways.isNotEmpty()) rows += getString(R.string.conn_through) + ": " + (ways.firstOrNull { it.first == route.opt }?.second ?: "") to {
            choose(getString(R.string.conn_through), ways.map { it.second }, ways.indexOfFirst { it.first == route.opt }) { k -> route.opt = ways[k].first; show(); rule(r, i) }
        }
        if (i > 0) rows += getString(R.string.conn_move_up) to { r.routes.add(i - 1, r.routes.removeAt(i)); show() }
        rows += getString(R.string.remove) to { r.routes.removeAt(i); show() }
        saved = false
        AlertDialog.Builder(this).setTitle(getString(R.string.conn_rule_n, i + 1)).setItems(rows.map { it.first }.toTypedArray()) { _, which -> rows[which].second() }
            .setPositiveButton(R.string.done, null).show()
    }

    private fun receivers(r: Routing, c: Routing.Conn) {
        if (r.logins.isEmpty()) return say(getString(R.string.conn_no_logins))
        val picked = r.logins.map { it in r.deliver[c.id].orEmpty() }.toBooleanArray()
        AlertDialog.Builder(this).setTitle(c.label).setMultiChoiceItems(r.logins.toTypedArray(), picked) { _, which, on -> picked[which] = on }
            .setNegativeButton(R.string.cancel, null).setPositiveButton(R.string.done) { _, _ -> r.deliver[c.id] = r.logins.filterIndexed { k, _ -> picked[k] }; saved = false; show() }.show()
    }

    // ---- contacts that look like the same person

    private fun duplicate(x: Duplicate) {
        val rows = mutableListOf<Pair<String, () -> Unit>>(
            getString(R.string.conn_keep, ConnRules.short(x.nameA)) to { merge(x.a, x.b) },
            getString(R.string.conn_keep, ConnRules.short(x.nameB)) to { merge(x.b, x.a) })
        if (x.sameSource.isNotEmpty()) rows += getString(R.string.conn_merge_on, x.sourceName) + "…" to {
            change {
                val p = call("POST", "/phe/devmerge/preview", JSONObject().put("account", x.sameSource).put("a", x.a).put("b", x.b))
                val changes = p.optJSONArray("changes")?.let { a -> (0 until a.length()).joinToString("\n") { "• " + a.optString(it) } }.orEmpty()
                confirm(getString(R.string.conn_merge_on, x.sourceName) + "?", getString(R.string.conn_merge_text) + "\n\n" + changes, getString(R.string.conn_merge)) {
                    change {
                        val id = p.optString("id")
                        call("POST", "/phe/devmerge/apply", JSONObject().put("id", id))
                        undo = id to x.sourceName
                        scope.launch { delay(10 * 60 * 1000L); if (undo?.first == id) { undo = null; show() } }
                        findDuplicates()
                    }
                }
            }
        }
        rows += getString(R.string.conn_not_same) to { change { call("POST", "/phe/duplicates/dismiss", JSONObject().put("a", x.a).put("b", x.b)); dups = dups?.filter { it !== x } } }
        AlertDialog.Builder(this).setTitle(getString(R.string.conn_pair, x.nameA, x.nameB)).setItems(rows.map { it.first }.toTypedArray()) { _, which -> rows[which].second() }
            .setNegativeButton(R.string.cancel, null).show()
    }

    private fun merge(keep: String, drop: String) = change { call("POST", "/phe/duplicates/merge", JSONObject().put("keep", keep).put("drop", drop)); findDuplicates() }

    // ---- signing in at a service itself

    private fun browse(address: String) {
        try { startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(address))) } catch (e: ActivityNotFoundException) { say(getString(R.string.no_app_for_link)) }
    }

    private fun oauth(p: OAuthProvider) {
        val col = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(d(22), d(8), d(22), 0) }
        col.addView(Ui.text(this, 14f, Ui.SECONDARY).apply { text = getString(R.string.conn_oauth_text, p.label); setPadding(0, 0, 0, d(8)) })
        val name = EditText(this).apply { setSingleLine(); hint = getString(R.string.conn_oauth_name_hint); contentDescription = getString(R.string.sys_name_label) }
        col.addView(name)
        val boxes = p.kinds.map { k -> CheckBox(this).apply { text = ConnRules.oauthKind(k); isChecked = k == "mail" }.also { col.addView(it) } }
        if (p.id == "microsoft") col.addView(Ui.text(this, 13f, Ui.SECONDARY).apply { setText(R.string.conn_oauth_microsoft) })
        AlertDialog.Builder(this).setTitle(getString(R.string.conn_sign_in_with, p.label)).setView(col).setNegativeButton(R.string.cancel, null)
            .setPositiveButton(R.string.continue_word) { _, _ ->
                val kinds = p.kinds.filterIndexed { i, _ -> boxes[i].isChecked }
                if (kinds.isNotEmpty()) change {
                    browse(call("POST", "/phe/oauth/start", JSONObject().put("provider", p.id).put("kinds", JSONArray(kinds)).put("name", name.text.toString())).optString("url"))
                }
            }.show()
    }

    // ---- adding an account

    private fun openForm() {
        form = ConnRules.blank()
        ownBack(true)
        result = null
        qr = ""
        signReset()
        show()
    }

    private fun closeForm() {
        form = null
        ownBack(false)
        signReset()
        show()
    }

    private fun signReset() {
        sign?.cancel()
        sign = null
        signState = ""; signError = ""; signPicture = ""; signName = ""; signLink = ""; signId = ""; telegramUser = 0; telegramPassword = ""
    }

    private fun LinearLayout.picture(png: String, description: Int) {
        val bytes = try { Base64.decode(png, Base64.DEFAULT) } catch (e: IllegalArgumentException) { return }
        val bitmap = BitmapFactory.decodeByteArray(bytes, 0, bytes.size) ?: return
        addView(ImageView(context).apply { setImageBitmap(bitmap); contentDescription = getString(description); id = R.id.sign_picture },
            LinearLayout.LayoutParams(d(220), d(220)).apply { gravity = Gravity.CENTER_HORIZONTAL; topMargin = d(8); bottomMargin = d(8) })
    }

    private fun add(v: MutableMap<String, String>) {
        val kind = v["kind"].orEmpty()
        val fields = ConnRules.fields(v)
        drawn = fields.map { it.key }
        card {
            heading(getString(R.string.conn_add))
            item(getString(R.string.conn_type), ConnRules.KINDS.firstOrNull { it.first == kind }?.second ?: kind) {
                choose(getString(R.string.conn_type), ConnRules.KINDS.map { it.second }, ConnRules.KINDS.indexOfFirst { it.first == kind }) { i -> v["kind"] = ConnRules.KINDS[i].first; result = null; show() }
            }
            field(getString(R.string.sys_name_label), v["name"].orEmpty(), getString(R.string.conn_name_help)) { v["name"] = it }
            ConnRules.intro(kind).let { if (it.isNotEmpty()) note(it) }
            for (f in fields) {
                if (kind == "ncfiles" && f.key == "user") nextcloud(v)
                when (f.type) {
                    ConnField.Type.CHECK -> toggle(f.label, "", v[f.key] == "true") { v[f.key] = it.toString() }
                    ConnField.Type.CHOICE -> item(f.label, f.options.firstOrNull { it.first == v[f.key] }?.second.orEmpty()) {
                        choose(f.label, f.options.map { it.second }, f.options.indexOfFirst { it.first == v[f.key] }) { i -> v[f.key] = f.options[i].first; show() }
                    }
                    else -> field(f.label, v[f.key].orEmpty(), f.help, secret = f.type == ConnField.Type.SECRET) { v[f.key] = it }.apply {
                        if (f.type == ConnField.Type.NUMBER) inputType = InputType.TYPE_CLASS_NUMBER
                        // a part that shows only once another is filled in (a nickname, once there are group chats)
                        setOnFocusChangeListener { _, has -> if (!has && form === v && ConnRules.fields(v).map { it.key } != drawn) show() }
                    }
                }
                if (kind == "signal" && f.key == "url") signal(v)
            }
            if (kind == "telegram") telegram(v)
            ConnRules.note(kind).let { if (it.isNotEmpty()) note(it) }
            result?.let { (ok, text) -> note(text, if (ok) Ui.TEXT else Ui.NEGATIVE).apply { id = R.id.form_problem } }
            buttons(getString(R.string.add) to { send(v, true) }, getString(R.string.test) to { send(v, false) }, getString(R.string.cancel) to { closeForm() })
        }
    }

    private fun send(v: Map<String, String>, add: Boolean) = change {
        result = null
        try {
            val r = call("POST", if (add) "/phe/connections" else "/phe/connections/test", ConnRules.payload(v, telegramUser))
            if (add) { form = null; ownBack(false); signReset(); loadAccounts() } else result = r.optBoolean("ok") to r.optString("detail")
        } catch (e: ApiException) { result = false to e.message.orEmpty() }
    }

    private fun LinearLayout.signal(v: Map<String, String>) {
        buttons(getString(R.string.conn_signal_link) to {
            change {
                result = null; qr = ""
                try { qr = call("POST", "/phe/signal/link", JSONObject().put("api", v["url"].orEmpty().trim())).optString("png") } catch (e: ApiException) { result = false to e.message.orEmpty() }
            }
        })
        if (qr.isNotEmpty()) { picture(qr, R.string.conn_signal_picture); note(getString(R.string.conn_signal_scan)) }
    }

    // Nextcloud's own sign-in, in a browser: the server waits for it and hands back an app password made for this account
    private fun LinearLayout.nextcloud(v: MutableMap<String, String>) {
        buttons(getString(R.string.conn_nc_sign_in) to {
            signReset(); signState = "starting"; result = null
            sign = scope.launch {
                try {
                    val j = call("POST", "/phe/nextcloud/login", JSONObject().put("url", v["url"].orEmpty().trim()).put("insecure", v["insecure"] == "true"))
                    signId = j.optString("id"); signLink = j.optString("login"); signState = "waiting"
                    show()
                    browse(signLink)
                    while (isActive && signState == "waiting") {
                        delay(2000)
                        val s = call("GET", "/phe/nextcloud/login?id=" + Uri.encode(signId))
                        when (s.optString("state")) {
                            "done" -> { v["user"] = s.optString("user"); v["secret"] = s.optString("password"); signState = "done" }
                            "failed" -> { signState = "failed"; signError = s.optString("error") }
                        }
                    }
                } catch (e: CancellationException) { throw e } catch (e: ApiException) { signState = "failed"; signError = e.message.orEmpty() }
                if (form === v) show()
            }
        })
        when (signState) {
            "waiting" -> { note(getString(R.string.conn_nc_waiting), Ui.TEXT); buttons(getString(R.string.conn_nc_reopen) to { browse(signLink) }) }
            "done" -> note(getString(R.string.conn_signed_in, v["user"].orEmpty()), Ui.TEXT)
        }
        if (signError.isNotEmpty()) note(signError, Ui.NEGATIVE)
        note(getString(R.string.conn_nc_or), Ui.TEXT)
    }

    private fun LinearLayout.telegram(v: Map<String, String>) {
        buttons(getString(R.string.conn_tg_sign_in) to {
            signReset(); signState = "starting"; result = null
            sign = scope.launch {
                try {
                    signId = call("POST", "/phe/telegram/login", JSONObject().put("api_id", v["apiId"].orEmpty().trim().toLongOrNull() ?: 0).put("api_hash", v["secret"].orEmpty().trim())).optString("id")
                    while (isActive && signState != "done" && signState != "failed") {
                        val s = call("GET", "/phe/telegram/login?id=" + Uri.encode(signId))
                        val before = signState to signPicture
                        signState = s.optString("state"); signPicture = s.optString("png"); signError = s.optString("error"); telegramUser = s.optLong("user_id"); signName = s.optString("name")
                        if (form === v && before != (signState to signPicture)) show() // not while its password is being typed
                        if (signState != "done" && signState != "failed") delay(1500)
                    }
                } catch (e: CancellationException) { throw e } catch (e: ApiException) { signState = "failed"; signError = e.message.orEmpty(); if (form === v) show() }
            }
        })
        when (signState) {
            "waiting" -> if (signPicture.isNotEmpty()) { picture(signPicture, R.string.conn_tg_picture); note(getString(R.string.conn_tg_scan)) }
            "password" -> {
                field(getString(R.string.conn_tg_password), telegramPassword, secret = true) { telegramPassword = it }
                buttons(getString(R.string.continue_word) to {
                    scope.launch {
                        try { call("POST", "/phe/telegram/login/password", JSONObject().put("id", signId).put("password", telegramPassword)); telegramPassword = ""; signError = "" }
                        catch (e: CancellationException) { throw e } catch (e: ApiException) { signError = e.message.orEmpty(); show() }
                    }
                })
            }
            "done" -> note(getString(R.string.conn_signed_in, signName), Ui.TEXT)
        }
        if (signError.isNotEmpty()) note(signError, Ui.NEGATIVE)
    }

    // Back from the form goes to the page, not out of it
    override fun onBack() { if (login != null) { login = null; ownBack(false); show() } else closeForm() }
}
