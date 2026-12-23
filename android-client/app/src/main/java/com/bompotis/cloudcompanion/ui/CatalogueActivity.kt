// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.app.AlertDialog
import android.content.ActivityNotFoundException
import android.content.Intent
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.net.Uri
import android.text.InputType
import android.util.Base64
import android.view.Gravity
import android.view.View
import android.widget.CheckBox
import android.widget.FrameLayout
import android.widget.ImageView
import android.widget.LinearLayout
import com.bompotis.cloudcompanion.R
import com.bompotis.cloudcompanion.api.ApiException
import com.bompotis.cloudcompanion.api.CatApp
import com.bompotis.cloudcompanion.api.CatEntry
import com.bompotis.cloudcompanion.api.CatInfo
import com.bompotis.cloudcompanion.api.CatLibrary
import com.bompotis.cloudcompanion.api.CatRules
import com.bompotis.cloudcompanion.api.CatSource
import com.bompotis.cloudcompanion.api.Upload
import org.json.JSONObject
import java.text.DateFormat
import java.util.Date

/**
 * Catalogue, as the web app's page: the app lists the server hosts for the Catalogue app on a phone. A catalogue is opened
 * to change who can read it, to publish and unpublish the install files of the library (uploaded from the phone, edited,
 * deleted), to merge in other lists, and to see which app comes from where.
 */
class CatalogueActivity : ServerScreen("catalogue") {
    private var cats: List<CatInfo> = emptyList()
    private var cur: CatInfo? = null
    private var sources: List<CatSource> = emptyList()
    private var apps: List<CatApp> = emptyList()
    private var entries: List<CatEntry> = emptyList()
    private var library: CatLibrary? = null
    private val selected = mutableSetOf<String>()
    private var filter = ""
    private var scanMsg = ""
    private var libError = ""
    private var priority = ""
    private var hours = ""
    private var form: Form? = null
    private var listBox: LinearLayout? = null
    private var picked: ((Upload) -> Unit)? = null

    // what is being filled in, in place of the page
    private sealed class Form {
        var wrong = ""
        class NewCat(var id: String = "", var name: String = "", var public: Boolean = false) : Form()
        class NewSource(var url: String = "", var name: String = "", var token: String = "", var priority: String = "50", var mirror: Boolean = false) : Form()
        class Send(var file: Upload? = null, var version: String = "", var publish: Boolean = false, var ok: String = "") : Form()
        class Edit(val entry: CatEntry, val typed: MutableMap<String, String>, var icon: Upload? = null) : Form()
    }

    override suspend fun load() {
        cats = CatInfo.list(call("GET", "/phe/catalogues"))
        cur = cur?.let { c -> cats.firstOrNull { it.id == c.id } }
        loadCur()
    }

    private suspend fun loadCur() {
        val c = cur ?: return
        val id = Uri.encode(c.id)
        priority = c.priority.toString()
        hours = CatRules.hours(c).toString()
        sources = CatSource.list(call("GET", "/phe/catalogue/sources?catalogue=$id"))
        apps = CatApp.list(call("GET", "/phe/catalogue/apps?catalogue=$id"))
        val j = call("GET", "/phe/catalogue/library?catalogue=$id")
        entries = CatEntry.list(j)
        library = CatLibrary.of(j)
        selected.retainAll(entries.map { it.id }.toSet())
    }

    private fun time(seconds: Long): String = DateFormat.getDateTimeInstance(DateFormat.MEDIUM, DateFormat.SHORT).format(Date(seconds * 1000))
    private fun title(text: CharSequence) = body.addView(Ui.text(this, 14f, Ui.SECONDARY, Ui.bold).apply { this.text = text; setPadding(d(4), d(8), d(4), d(6)) })

    // a change to the library: what goes wrong is said in the library, as on the page
    private fun lib(block: suspend () -> Unit) = change {
        libError = ""
        try { block() } catch (e: ApiException) { libError = e.message.orEmpty() }
    }

    override fun show() {
        body.removeAllViews()
        listBox = null
        form?.let { ownBack(true); return fillIn(it) }
        ownBack(false)
        body.addView(Ui.text(this, 14f, Ui.SECONDARY).apply { setText(R.string.cat_intro); setPadding(d(4), d(2), d(4), d(10)); setLineSpacing(0f, 1.2f) })
        title(getString(R.string.cat_yours))
        card {
            if (cats.isEmpty()) note(getString(R.string.cat_none))
            for (c in cats) {
                row(c.name, c.name + "  ·  " + CatRules.chip(c), CatRules.line(c), getString(R.string.cat_open) to { open(c) }, getString(R.string.remove) to {
                    confirm(getString(R.string.cat_remove_title), CatRules.removeText(c), getString(R.string.remove)) {
                        change { call("POST", "/phe/catalogues/remove", JSONObject().put("id", c.id)); if (cur?.id == c.id) cur = null; load() }
                    }
                })
                note(getString(R.string.cat_address, c.indexUrl), Ui.TEXT, 13f).setTextIsSelectable(true)
            }
            buttons(getString(R.string.cat_new) to { form = Form.NewCat(); show() })
        }
        val c = cur ?: return
        title(getString(R.string.cat_settings, c.name))
        card {
            toggle(getString(R.string.cat_public), getString(R.string.cat_public_sub), c.public) { on -> patch(JSONObject().put("public", on)) }
            if (!c.public) {
                note(getString(R.string.cat_private))
                buttons(getString(R.string.cat_new_token) to { patch(JSONObject().put("rotate_token", true)) })
            }
            field(getString(R.string.cat_priority), priority, getString(R.string.cat_priority_help)) { priority = it }.inputType = InputType.TYPE_CLASS_NUMBER or InputType.TYPE_NUMBER_FLAG_SIGNED
            field(getString(R.string.cat_interval), hours) { hours = it }.inputType = InputType.TYPE_CLASS_NUMBER
            buttons(getString(R.string.save) to { change { call("POST", "/phe/catalogues/update", CatRules.settings(c.id, priority, hours)); load() } })
        }
        title(getString(R.string.cat_library))
        card {
            note(CatRules.library(library, ::time))
            buttons(getString(R.string.cat_rescan) to { lib { scanMsg = CatRules.scanned(call("POST", "/phe/catalogue/library/scan", JSONObject()).optJSONObject("result") ?: JSONObject()); loadCur() } },
                getString(R.string.cat_upload) to { form = Form.Send(); show() })
            if (scanMsg.isNotEmpty()) note(scanMsg, Ui.TEXT)
            for (e in entries.filter { it.status == "missing" }) note(CatRules.missing(e), Ui.NEGATIVE)
            if (entries.isEmpty()) note(getString(R.string.cat_lib_empty)) else {
                field(getString(R.string.search), filter) { filter = it; fill() }
                listBox = LinearLayout(context).apply { orientation = LinearLayout.VERTICAL }.also { addView(it) }
                fill()
            }
            if (libError.isNotEmpty()) note(libError, Ui.NEGATIVE).id = R.id.form_problem
        }
        title(getString(R.string.cat_sources))
        card {
            note(getString(R.string.cat_sources_text))
            if (sources.isEmpty()) note(getString(R.string.cat_no_sources))
            for (s in sources) {
                item(s.name + "  ·  " + getString(if (s.enabled) R.string.on else R.string.off), s.url + "\n" + CatRules.sourceLine(s, ::time) + "\n" +
                    getString(R.string.cat_src_state, s.priority, getString(if (s.mirror) R.string.on else R.string.off))) { manage(s) }
                for (p in listOf(s.lastError).filter { it.isNotEmpty() } + s.mirrorProblems) note(p, Ui.NEGATIVE, 13f)
            }
            buttons(getString(R.string.cat_add_source) to { form = Form.NewSource(); show() }, getString(R.string.cat_sync_all) to { sync(JSONObject().put("catalogue", c.id)) })
        }
        title(getString(R.string.cat_apps))
        card {
            if (apps.isEmpty()) note(getString(R.string.cat_nothing))
            for (a in apps) item(a.name + "  ·  " + a.id, (listOf(a.from) + a.others).joinToString("\n"))
        }
    }

    private fun open(c: CatInfo) {
        cur = c
        selected.clear()
        scanMsg = ""
        libError = ""
        filter = ""
        change { loadCur() }
    }

    private fun patch(body: JSONObject) {
        val id = cur?.id ?: return
        change { call("POST", "/phe/catalogues/update", body.put("id", id)); load() }
    }

    // ---- the library ----

    // the entries the search shows, with what is chosen of them; drawn again on its own, so that the search keeps the keyboard
    private fun fill() {
        val box = listBox ?: return
        box.removeAllViews()
        val shown = CatRules.shown(entries, filter)
        box.addView(CheckBox(this).apply {
            setText(R.string.cat_select_all)
            isChecked = shown.isNotEmpty() && shown.all { it.id in selected }
            isEnabled = !busy
            setOnCheckedChangeListener { _, on -> selected.clear(); if (on) selected.addAll(CatRules.all(shown)); box.post { fill() } }
        })
        box.buttons(getString(R.string.cat_publish, selected.size) to { publish(true) }, getString(R.string.cat_unpublish) to { publish(false) })
        if (selected.isEmpty()) (box.getChildAt(box.childCount - 1) as LinearLayout).let { r -> for (i in 0 until r.childCount) r.getChildAt(i).apply { isEnabled = false; alpha = 0.5f } }
        for (e in shown) {
            val line = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL; gravity = Gravity.CENTER_VERTICAL }
            line.addView(CheckBox(this).apply {
                isChecked = e.id in selected
                isEnabled = !busy && CatRules.selectable(e)
                contentDescription = getString(R.string.cat_select_named, e.name)
                setOnCheckedChangeListener { _, on -> if (on) selected.add(e.id) else selected.remove(e.id); box.post { fill() } }
            })
            icon(e)?.let { line.addView(ImageView(this).apply { setImageBitmap(it) }, LinearLayout.LayoutParams(d(40), d(40)).apply { marginEnd = d(8) }) }
            val lines = CatRules.lines(e)
            line.addView(LinearLayout(this).apply {
                orientation = LinearLayout.VERTICAL
                row(e.name, e.name + "  " + e.version + "  ·  " + CatRules.status(e), lines.filter { !it.second }.joinToString("\n") { it.first },
                    getString(R.string.edit) to { form = Form.Edit(e, e.edits.toMutableMap()); show() }, getString(R.string.delete) to { delete(e) })
                for ((text, _) in lines.filter { it.second }) note(text, Ui.NEGATIVE, 13f)
            }, LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f))
            box.addView(line)
        }
    }

    // an entry's own picture, when the server sends one this phone can draw (a PNG)
    private fun icon(e: CatEntry): Bitmap? {
        val data = e.icon.substringAfter("base64,", "")
        if (data.isEmpty() || data.length > 400_000) return null
        return runCatching { Base64.decode(data, Base64.DEFAULT).let { BitmapFactory.decodeByteArray(it, 0, it.size) } }.getOrNull()
    }

    private fun publish(on: Boolean) {
        val id = cur?.id ?: return
        lib {
            val j = call("POST", "/phe/catalogue/library/publish", CatRules.publish(id, selected, on))
            load()
            libError = CatRules.problems(j, entries)
        }
    }

    private fun delete(e: CatEntry) {
        val also = CheckBox(this).apply { setText(R.string.cat_also_file); visibility = if (CatRules.hasFile(e)) View.VISIBLE else View.GONE }
        AlertDialog.Builder(this).setMessage(CatRules.deleteText(e)).setView(FrameLayout(this).apply { setPadding(d(20), 0, d(20), 0); addView(also) })
            .setNegativeButton(R.string.cancel, null)
            .setPositiveButton(R.string.delete) { _, _ -> lib { call("POST", "/phe/catalogue/library/remove", JSONObject().put("id", e.id).put("delete_file", also.isChecked)); loadCur() } }.show()
    }

    // ---- the sources ----

    private fun sync(body: JSONObject) = change {
        val j = call("POST", "/phe/catalogue/sources/sync", body)
        loadCur()
        CatRules.syncProblems(j).let { if (it.isNotEmpty()) say(it) }
    }

    private fun patch(s: CatSource, body: JSONObject) = change { call("POST", "/phe/catalogue/sources/update", body.put("id", s.id)); loadCur() }

    private fun manage(s: CatSource) {
        val actions = listOf<Pair<String, () -> Unit>>(
            getString(R.string.cat_sync_named, s.name) to { sync(JSONObject().put("id", s.id)) },
            getString(if (s.enabled) R.string.cat_turn_off else R.string.cat_turn_on, s.name) to { patch(s, JSONObject().put("enabled", !s.enabled)) },
            getString(R.string.cat_src_priority) to {
                ask(getString(R.string.cat_src_priority), "", listOf(Ask(getString(R.string.cat_src_priority), s.priority.toString())), getString(R.string.save)) { v ->
                    patch(s, JSONObject().put("priority", v[0].trim().toIntOrNull() ?: 0)); ""
                }
            },
            getString(if (s.mirror) R.string.cat_src_mirror_stop else R.string.cat_src_mirror_start) to { patch(s, JSONObject().put("mirror", !s.mirror)) },
            getString(R.string.remove) to { change { call("POST", "/phe/catalogue/sources/remove", JSONObject().put("id", s.id)); loadCur() } },
        )
        AlertDialog.Builder(this).setTitle(s.name).setItems(actions.map { it.first }.toTypedArray()) { _, i -> actions[i].second() }.setNegativeButton(R.string.cancel, null).show()
    }

    // ---- what is filled in ----

    private fun fillIn(f: Form) {
        val c = cur
        card {
            when (f) {
                is Form.NewCat -> {
                    heading(getString(R.string.cat_new))
                    field(getString(R.string.cat_id), f.id, getString(R.string.cat_id_help)) { f.id = it }
                    field(getString(R.string.sys_name_label), f.name) { f.name = it }
                    toggle(getString(R.string.cat_public_new), "", f.public) { f.public = it }
                    buttons(getString(R.string.cat_create) to {
                        change {
                            val made = call("POST", "/phe/catalogues", CatRules.create(f.id, f.name, f.public)).optJSONObject("catalogue")?.let(CatInfo::of)
                            form = null
                            selected.clear()
                            scanMsg = ""
                            libError = ""
                            cur = made
                            load()
                        }
                    }, getString(R.string.cancel) to { onBack() })
                }
                is Form.NewSource -> {
                    heading(getString(R.string.cat_add_source))
                    field(getString(R.string.cat_src_url), f.url, getString(R.string.cat_src_url_help)) { f.url = it }
                    field(getString(R.string.sys_name_label), f.name) { f.name = it }
                    field(getString(R.string.cat_src_token), f.token, secret = true) { f.token = it }
                    field(getString(R.string.cat_src_priority), f.priority) { f.priority = it }.inputType = InputType.TYPE_CLASS_NUMBER or InputType.TYPE_NUMBER_FLAG_SIGNED
                    toggle(getString(R.string.cat_src_mirror), "", f.mirror) { f.mirror = it }
                    buttons(getString(R.string.add) to {
                        change { call("POST", "/phe/catalogue/sources", CatRules.source(c?.id.orEmpty(), f.url, f.name, f.token, f.priority, f.mirror)); form = null; loadCur() }
                    }, getString(R.string.cancel) to { onBack() })
                }
                is Form.Send -> {
                    heading(getString(R.string.cat_upload))
                    note(getString(R.string.cat_upload_text))
                    item(getString(R.string.cat_file), f.file?.name ?: getString(R.string.cat_choose)) { pick("*/*") { f.file = it; f.ok = ""; f.wrong = ""; show() } }
                    field(getString(R.string.cat_version_opt), f.version) { f.version = it }
                    toggle(getString(R.string.cat_publish_now), "", f.publish) { f.publish = it }
                    if (f.ok.isNotEmpty()) note(f.ok, Ui.TEXT)
                    buttons(getString(R.string.upload) to { send(f) }, getString(R.string.close) to { onBack() })
                }
                is Form.Edit -> {
                    heading(getString(R.string.cat_edit_named, f.entry.name))
                    note(getString(R.string.cat_edit_text))
                    field(getString(R.string.sys_name_label), f.typed["name"].orEmpty(), hint = if (f.entry.read) "" else f.entry.name) { f.typed["name"] = it }
                    field(getString(R.string.cat_app_id), f.typed["app_id"].orEmpty(), getString(R.string.cat_app_id_help)) { f.typed["app_id"] = it }
                    field(getString(R.string.cat_version), f.typed["version"].orEmpty()) { f.typed["version"] = it }
                    field(getString(R.string.cat_summary), f.typed["summary"].orEmpty()) { f.typed["summary"] = it }
                    field(getString(R.string.cat_description), f.typed["description"].orEmpty(), getString(R.string.cat_description_help)) { f.typed["description"] = it }.apply {
                        isSingleLine = false
                        inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_MULTI_LINE
                        minLines = 3
                        gravity = Gravity.TOP
                    }
                    field(getString(R.string.cat_homepage), f.typed["homepage"].orEmpty()) { f.typed["homepage"] = it }
                    item(getString(R.string.cat_icon), f.icon?.name ?: getString(R.string.cat_choose)) { pick("image/png") { f.icon = it; show() } }
                    buttons(getString(R.string.save) to { save(f) }, getString(R.string.cancel) to { onBack() })
                }
            }
            if (f.wrong.isNotEmpty()) note(f.wrong, Ui.NEGATIVE).id = R.id.form_problem
        }
    }

    private fun send(f: Form.Send) {
        val file = f.file
        val id = cur?.id ?: return
        f.ok = ""
        f.wrong = ""
        if (file == null) { f.wrong = getString(R.string.cat_choose_first); return show() }
        change {
            try {
                val fields = listOf("catalogue" to id, "publish" to if (f.publish) "1" else "0") + (if (f.version.isNotBlank()) listOf("version" to f.version) else emptyList())
                session.api { rest, c -> rest.form(c, "/phe/catalogue/upload", fields, "file", file) }
                f.ok = getString(R.string.cat_uploaded, file.name)
                f.file = null
                f.version = ""
                loadCur()
            } catch (e: ApiException) { f.wrong = e.message.orEmpty() }
        }
    }

    private fun save(f: Form.Edit) = change {
        f.wrong = ""
        try {
            call("POST", "/phe/catalogue/library/edit", CatRules.edits(f.entry.id, f.typed))
            f.icon?.let { icon -> session.api { rest, c -> rest.form(c, "/phe/catalogue/library/icon", listOf("id" to f.entry.id), "icon", icon) } }
            form = null
            loadCur()
        } catch (e: ApiException) { f.wrong = e.message.orEmpty() }
    }

    // a file of the phone, chosen in its own file picker
    private fun pick(type: String, then: (Upload) -> Unit) {
        picked = then
        try { startActivityForResult(Intent(Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType(type), PICK) } catch (e: ActivityNotFoundException) { say(getString(R.string.no_app_for_that)) }
    }

    @Deprecated("the platform's own way for an Activity without the support libraries")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        super.onActivityResult(requestCode, resultCode, data)
        val uri = data?.data
        if (requestCode == PICK && resultCode == RESULT_OK && uri != null) picked?.invoke(FilesActivity.uploadOf(this, uri))
        picked = null
    }

    override fun onBack() {
        form = null
        show()
    }

    private companion object {
        const val PICK = 41
    }
}
