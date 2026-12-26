// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.app.AlertDialog
import android.graphics.Color
import android.graphics.drawable.GradientDrawable
import android.os.Bundle
import android.text.InputType
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.widget.EditText
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.Switch
import android.widget.TextView
import com.bompotis.cloudcompanion.R
import com.bompotis.cloudcompanion.api.Access
import com.bompotis.cloudcompanion.api.ApiException
import com.bompotis.cloudcompanion.api.Followed
import com.bompotis.cloudcompanion.api.HostJob
import com.bompotis.cloudcompanion.api.JobRules
import com.bompotis.cloudcompanion.api.Section
import com.bompotis.cloudcompanion.api.Sections
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import org.json.JSONObject

/**
 * A page of the server's own (System, Updates and the like): cards of rows under a header, one thing at a time, what goes
 * wrong said at the top. An action that restarts the server is followed through the server going away and coming back.
 */
abstract class ServerScreen(private val section: Section) : Screen() {
    constructor(sectionId: String) : this(Sections.all.first { it.id == sectionId })

    protected val color = section.color
    override val needs get() = section.needs
    private lateinit var problem: TextView
    protected lateinit var body: LinearLayout
    protected var busy = false
    private var loaded = false

    protected fun d(v: Int) = Ui.dp(this, v)

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val col = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(d(12), d(10), d(12), d(24)) }
        problem = Ui.banner(this)
        col.addView(problem, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { bottomMargin = d(8) })
        body = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        body.addView(Ui.text(this, 15f, Ui.SECONDARY).apply { setText(R.string.asking_server); setPadding(d(4), d(8), d(4), 0) })
        col.addView(body)
        page(Ui.Header(this, section.label, color), ScrollView(this).apply { addView(col); clipToPadding = false })
    }

    override fun onOnline() { if (!loaded) reload() }

    /** Asks the server for what the page shows; called with the page empty and after every change. */
    protected abstract suspend fun load()

    /** Draws the page from what [load] got. */
    protected abstract fun show()

    protected fun reload() {
        scope.launch {
            try { load(); loaded = true; say(""); show() } catch (e: CancellationException) { throw e } catch (e: ApiException) { say(e.message.orEmpty()) }
        }
    }

    protected fun say(message: String) {
        problem.text = message
        problem.visibility = if (message.isEmpty()) View.GONE else View.VISIBLE
    }

    /** One change at a time: the page is drawn again when it ends, what went wrong is said. */
    protected fun change(block: suspend () -> Unit) {
        if (busy) return
        busy = true
        say("")
        show()
        scope.launch {
            try { block() } catch (e: CancellationException) { throw e } catch (e: ApiException) { say(e.message.orEmpty()) }
            busy = false
            show()
        }
    }

    protected suspend fun call(method: String, path: String, body: JSONObject? = null): JSONObject = session.api { rest, c -> rest.call(c, method, path, body) }

    /**
     * Follows a manager's job to its end, asked once a second. The server not answering is waited out ([JobRules.PATIENCE]):
     * an update or a restore stops it for a while. [each] hears the job as it goes and whether the server is away just now.
     */
    protected suspend fun follow(first: HostJob, each: (HostJob, Boolean) -> Unit): Followed {
        var job = first
        var away = 0
        var wasAway = false
        each(job, false)
        while (job.running) {
            delay(1000)
            try {
                job = HostJob.of(call("GET", "/phe/host/jobs/" + job.id))
                away = 0
            } catch (e: ApiException) {
                if (JobRules.forgotten(e)) break
                wasAway = true
                if (++away > JobRules.PATIENCE) throw e
            }
            each(job, away > 0)
        }
        return Followed(job, wasAway)
    }

    // ---- what a page is made of ----

    protected fun card(fill: LinearLayout.() -> Unit): LinearLayout = LinearLayout(this).apply {
        orientation = LinearLayout.VERTICAL
        background = GradientDrawable().apply { setColor(Color.WHITE); cornerRadius = d(10).toFloat() }
        setPadding(d(14), d(6), d(14), d(6))
        fill()
        body.addView(this, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { bottomMargin = d(10) })
    }

    private fun LinearLayout.line() {
        if (childCount > 0) addView(View(context).apply { setBackgroundColor(Ui.SEPARATOR) }, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, d(1)))
    }

    private fun texts(title: CharSequence, subtitle: CharSequence) = LinearLayout(this).apply {
        orientation = LinearLayout.VERTICAL
        addView(Ui.text(context, 16f).apply { text = title })
        if (subtitle.isNotEmpty()) addView(Ui.text(context, 13f, Ui.SECONDARY).apply { text = subtitle })
    }

    /** A row: a title over what it is now; with [onClick] it can be changed, unless something is being changed already. */
    protected fun LinearLayout.item(title: CharSequence, subtitle: CharSequence = "", onClick: (() -> Unit)? = null): View {
        line()
        return texts(title, subtitle).apply {
            setPadding(0, d(10), 0, d(10))
            minimumHeight = d(52)
            gravity = Gravity.CENTER_VERTICAL
            if (onClick != null) { isClickable = true; isEnabled = !busy; alpha = if (busy) 0.5f else 1f; setOnClickListener { onClick() } }
        }.also { addView(it) }
    }

    /** A row with a switch. The switch shows what the server said; a tap asks for the change and the page is drawn again. */
    protected fun LinearLayout.toggle(title: CharSequence, subtitle: CharSequence, on: Boolean, onChange: (Boolean) -> Unit): Switch {
        line()
        val row = LinearLayout(context).apply { orientation = LinearLayout.HORIZONTAL; gravity = Gravity.CENTER_VERTICAL; setPadding(0, d(10), 0, d(10)); minimumHeight = d(52) }
        row.addView(texts(title, subtitle), LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
        val s = Switch(context).apply {
            isChecked = on
            isEnabled = !busy
            contentDescription = title
            setOnCheckedChangeListener { _, checked -> onChange(checked) }
        }
        row.addView(s)
        addView(row)
        return s
    }

    protected fun LinearLayout.note(text: CharSequence, color: Int = Ui.SECONDARY, size: Float = 14f): TextView =
        Ui.text(context, size, color).apply { this.text = text; setPadding(0, d(8), 0, d(8)); setLineSpacing(0f, 1.2f) }.also { addView(it) }

    protected fun LinearLayout.heading(text: CharSequence): TextView =
        Ui.text(context, 18f, Ui.TEXT, Ui.bold).apply { this.text = text; setPadding(0, d(8), 0, d(2)) }.also { addView(it) }

    /** Buttons side by side: the first is the main one. A null action leaves its button out. */
    protected fun LinearLayout.buttons(vararg actions: Pair<CharSequence, (() -> Unit)?>) {
        val row = LinearLayout(context).apply { orientation = LinearLayout.HORIZONTAL; setPadding(0, d(8), 0, d(8)) }
        actions.filter { it.second != null }.forEachIndexed { i, (label, action) ->
            val b = if (i == 0) Ui.button(context, label) else Ui.text(context, 15f, color).apply {
                text = label; gravity = Gravity.CENTER; minHeight = d(40); setPadding(d(14), 0, d(14), 0)
                background = GradientDrawable().apply { setColor(Color.TRANSPARENT); cornerRadius = d(8).toFloat(); setStroke(d(1), color) }
                isClickable = true
            }
            b.isEnabled = !busy
            b.alpha = if (busy) 0.5f else 1f
            b.setOnClickListener { action!!() }
            row.addView(b, LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { if (i > 0) marginStart = d(8) })
        }
        if (row.childCount > 0) addView(row)
    }

    /** A field of a form on the page: what is typed is handed to [onChange] as it is typed, so a redraw loses nothing. */
    protected fun LinearLayout.field(label: CharSequence, value: String, help: CharSequence = "", secret: Boolean = false, hint: CharSequence = "", onChange: (String) -> Unit): EditText {
        addView(Ui.text(context, 13f, Ui.SECONDARY).apply { text = label; setPadding(0, d(8), 0, d(4)) })
        val e = Ui.field(context, hint, if (secret) InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_PASSWORD else InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS).apply {
            setText(value)
            contentDescription = label
            addTextChangedListener(object : android.text.TextWatcher {
                override fun beforeTextChanged(s: CharSequence?, a: Int, b: Int, c: Int) {}
                override fun onTextChanged(s: CharSequence?, a: Int, b: Int, c: Int) {}
                override fun afterTextChanged(s: android.text.Editable?) = onChange(s.toString())
            })
        }
        addView(e)
        if (help.isNotEmpty()) addView(Ui.text(context, 12f, Ui.SECONDARY).apply { text = help; setPadding(0, d(4), 0, 0) })
        return e
    }

    /** One of a few choices, each with a line saying what it is: the platform's own radio button, the chosen one marked. */
    /** A row with its own actions at the end, each named after [name] for a screen reader. */
    protected fun LinearLayout.row(name: CharSequence, title: CharSequence, subtitle: CharSequence, vararg actions: Pair<CharSequence, () -> Unit>) {
        val row = LinearLayout(context).apply { orientation = LinearLayout.HORIZONTAL; gravity = Gravity.CENTER_VERTICAL; minimumHeight = d(52); setPadding(0, d(6), 0, d(6)) }
        row.addView(LinearLayout(context).apply {
            orientation = LinearLayout.VERTICAL
            addView(Ui.text(context, 16f).apply { text = title })
            if (subtitle.isNotEmpty()) addView(Ui.text(context, 13f, Ui.SECONDARY).apply { text = subtitle })
        }, LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f))
        for ((label, onClick) in actions) row.addView(Ui.text(context, 15f, color).apply {
            text = label; gravity = Gravity.CENTER; minHeight = d(44); setPadding(d(12), 0, d(4), 0); isClickable = true; isEnabled = !busy; alpha = if (busy) 0.5f else 1f
            contentDescription = "$label $name"
            setOnClickListener { onClick() }
        })
        addView(row)
    }

    protected fun LinearLayout.option(title: CharSequence, text: CharSequence, chosen: Boolean, onPick: () -> Unit) {
        val row = LinearLayout(context).apply { orientation = LinearLayout.HORIZONTAL; gravity = Gravity.CENTER_VERTICAL; setPadding(0, d(6), 0, d(6)); minimumHeight = d(52); isClickable = true }
        row.addView(android.widget.RadioButton(context).apply { isChecked = chosen; isClickable = false; contentDescription = title })
        row.addView(texts(title, text).apply { setPadding(d(6), 0, 0, 0) }, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
        row.setOnClickListener { if (!chosen) onPick() }
        addView(row)
    }

    /**
     * What a device or a service may do, one row per kind with its level and what that allows ([of]: the kinds that apply to
     * it; [manage]: whether "Can manage Cloud Companion" does). [onChange] gets the list as it would be.
     */
    protected fun LinearLayout.accessRows(access: Access, of: List<String>? = null, manage: Boolean = true, onChange: (Access) -> Unit) {
        if (manage) toggle(Access.MANAGE_LABEL, Access.MANAGE_TEXT, access.manage) { onChange(access.managing(it)) }
        for (k in Access.KINDS) {
            if (of != null && k.id !in of) continue
            val level = access.kinds[k.id] ?: Access.OFF
            val line = k.levels[level] ?: Access.NONE
            if (Access.ON in k.levels) toggle(k.label, line, level != Access.OFF) { onChange(access.with(k.id, if (it) Access.ON else Access.OFF)) }
            else item(k.label, Access.LEVELS[level] + ". " + line) {
                val levels = listOf(Access.OFF) + k.levels.keys
                choose(k.label, levels.map { Access.LEVELS.getValue(it) }, levels.indexOf(level)) { onChange(access.with(k.id, levels[it])) }
            }
        }
    }

    // ---- questions ----

    /** Asks before something that cannot be taken back or stops the server for a while. */
    protected fun confirm(title: CharSequence, text: CharSequence, ok: CharSequence, cancel: CharSequence = getString(R.string.cancel), onOk: () -> Unit) {
        AlertDialog.Builder(this).setTitle(title).setMessage(text).setNegativeButton(cancel, null).setPositiveButton(ok) { _, _ -> onOk() }.show()
    }

    /** One of [options], the one now marked. */
    protected fun choose(title: CharSequence, options: List<String>, current: Int, onPick: (Int) -> Unit) {
        AlertDialog.Builder(this).setTitle(title).setNegativeButton(R.string.cancel, null)
            .setSingleChoiceItems(options.toTypedArray(), current) { dialog, i -> dialog.dismiss(); if (i != current) onPick(i) }.show()
    }

    /** A field to ask for: its label, what it holds, the help under it, and whether it is a password. */
    class Ask(val label: CharSequence, val value: String = "", val help: CharSequence = "", val secret: Boolean = false)

    /**
     * Asks for [fields]. [onOk] gets what was typed and says what is wrong with it, or "" to close; the dialog stays open,
     * saying so, until then.
     */
    protected fun ask(title: CharSequence, intro: CharSequence, fields: List<Ask>, ok: CharSequence, onOk: (List<String>) -> String) {
        val col = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(d(20), d(8), d(20), 0) }
        if (intro.isNotEmpty()) col.addView(Ui.text(this, 14f, Ui.SECONDARY).apply { text = intro; setPadding(0, 0, 0, d(6)) })
        val wrong = Ui.text(this, 14f, Ui.NEGATIVE).apply { visibility = View.GONE; setPadding(0, 0, 0, d(6)) }
        col.addView(wrong)
        val edits = fields.map { f ->
            col.addView(Ui.text(this, 13f, Ui.SECONDARY).apply { text = f.label; setPadding(0, d(6), 0, d(2)) })
            val e = EditText(this).apply {
                setText(f.value)
                setSingleLine()
                contentDescription = f.label
                inputType = if (f.secret) InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_PASSWORD else InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS
            }
            col.addView(e)
            if (f.help.isNotEmpty()) col.addView(Ui.text(this, 12f, Ui.SECONDARY).apply { text = f.help })
            e
        }
        val dialog = AlertDialog.Builder(this).setTitle(title).setView(ScrollView(this).apply { addView(col) })
            .setNegativeButton(R.string.cancel, null).setPositiveButton(ok, null).create()
        dialog.setOnShowListener {
            dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener {
                val said = onOk(edits.map { it.text.toString() })
                if (said.isEmpty()) dialog.dismiss() else { wrong.text = said; wrong.visibility = View.VISIBLE }
            }
        }
        dialog.show()
    }
}
