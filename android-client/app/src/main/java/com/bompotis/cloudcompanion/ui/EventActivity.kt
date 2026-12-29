// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.graphics.Color
import android.app.DatePickerDialog
import android.app.TimePickerDialog
import android.content.Context
import android.content.Intent
import android.os.Bundle
import android.text.InputType
import android.text.format.DateFormat
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.widget.CheckBox
import android.widget.EditText
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import android.widget.Toast
import com.bompotis.cloudcompanion.R
import com.bompotis.cloudcompanion.api.Access
import com.bompotis.cloudcompanion.api.ApiException
import com.bompotis.cloudcompanion.api.CalEvent
import com.bompotis.cloudcompanion.api.CalendarRules
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch
import java.time.LocalDate
import java.time.LocalTime
import java.time.ZoneId

private fun Intent.put(e: CalEvent): Intent = putExtra("href", e.href).putExtra("etag", e.etag).putExtra("title", e.title).putExtra("start", e.start).putExtra("end", e.end)
    .putExtra("allday", e.allDay).putExtra("location", e.location).putExtra("notes", e.notes).putExtra("recurs", e.recurs).putExtra("tz", e.tz)

private fun Intent.event() = CalEvent(getStringExtra("href").orEmpty(), getStringExtra("etag").orEmpty(), getStringExtra("title").orEmpty(), getStringExtra("start").orEmpty(),
    getStringExtra("end").orEmpty(), getBooleanExtra("allday", false), getStringExtra("location").orEmpty(), getStringExtra("notes").orEmpty(), getBooleanExtra("recurs", false), getStringExtra("tz").orEmpty())

/** One event, as the web app's dialog shows it: when, where, its notes, and Edit. */
class EventActivity : Screen() {
    override val needs = listOf("calendar")
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val d = { v: Int -> Ui.dp(this, v) }
        val e = intent.event()
        val header = Ui.Header(this, e.title.ifEmpty { getString(R.string.no_title) }, CalendarActivity.COLOR)
        only(header.action(getString(R.string.edit)) { startActivity(Intent(this, EventEditActivity::class.java).put(e)); finish() }) { mayChange("calendar") }
        val col = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(d(16), d(16), d(16), d(24)) }
        fun part(label: Int, value: String, size: Float = 16f) {
            if (value.isEmpty()) return
            col.addView(Ui.text(this, 13f, Ui.SECONDARY).apply { setText(label); setPadding(0, d(10), 0, d(2)) })
            col.addView(Ui.text(this, size).apply { text = value; setTextIsSelectable(true); setLineSpacing(0f, 1.15f) })
        }
        part(R.string.event_when, CalendarActivity.fullWhen(this, CalendarRules(), e), 18f)
        if (e.recurs) col.addView(Ui.text(this, 14f, CalendarActivity.COLOR).apply { setText(R.string.repeats); setPadding(0, d(4), 0, 0) })
        part(R.string.event_location, e.location)
        part(R.string.event_notes, e.notes)
        val scroll = ScrollView(this).apply { addView(col); clipToPadding = false }
        page(header, scroll)
    }

    companion object {
        fun intent(ctx: Context, e: CalEvent): Intent = Intent(ctx, EventActivity::class.java).put(e)
    }
}

/** The form of a new event or of one being changed, with the web app's fields and checks. */
class EventEditActivity : Screen() {
    override val needs = listOf("calendar")
    override val level = Access.CHANGE
    private val rules = CalendarRules()
    private lateinit var old: CalEvent
    private lateinit var fields: CalendarRules.Fields
    private lateinit var title: EditText
    private lateinit var location: EditText
    private lateinit var notes: EditText
    private lateinit var allDay: CheckBox
    private lateinit var startDate: TextView
    private lateinit var startTime: TextView
    private lateinit var endDate: TextView
    private lateinit var endTime: TextView
    private lateinit var problem: TextView
    private lateinit var save: TextView
    private var saving = false

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val d = { v: Int -> Ui.dp(this, v) }
        old = intent.event()
        fields = if (old.href.isEmpty()) rules.fresh(LocalDate.parse(intent.getStringExtra("day") ?: LocalDate.now().toString())) else rules.toFields(old)
        savedInstanceState?.getStringArray("fields")?.let {
            fields = CalendarRules.Fields(it[0] == "1", LocalDate.parse(it[1]), LocalTime.parse(it[2]), LocalDate.parse(it[3]), LocalTime.parse(it[4]))
        }
        val header = Ui.Header(this, getString(if (old.href.isEmpty()) R.string.new_event_title else R.string.edit_event), CalendarActivity.COLOR)
        val col = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(d(16), d(12), d(16), d(24)) }
        fun label(text: Int) = col.addView(Ui.text(this, 13f, Ui.SECONDARY).apply { setText(text); setPadding(0, d(12), 0, d(4)) })
        label(R.string.event_title)
        title = Ui.field(this, getString(R.string.event_title), InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_CAP_SENTENCES).apply { id = R.id.field_title; setText(old.title) }
        col.addView(title)
        allDay = CheckBox(this).apply {
            setText(R.string.all_day)
            textSize = 16f
            setTextColor(Ui.TEXT)
            isChecked = fields.allDay
            setPadding(d(8), d(8), 0, d(8))
            setOnCheckedChangeListener { _, on -> fields = fields.copy(allDay = on); show() }
        }
        col.addView(allDay)
        fun pick(onClick: () -> Unit) = Ui.text(this, 16f).apply {
            background = Ui.Box(context, Color.WHITE, stroke = 0xFFBDBDBD.toInt())
            setPadding(d(12), d(10), d(12), d(10))
            gravity = Gravity.CENTER_VERTICAL
            isClickable = true
            isFocusable = true
            setOnClickListener { onClick() }
        }
        fun line(text: Int, date: TextView, time: TextView) {
            label(text)
            val row = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL }
            row.addView(date, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
            row.addView(time, LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { marginStart = d(8) })
            col.addView(row)
        }
        startDate = pick { date(fields.startDate) { v -> fields = fields.copy(startDate = v, endDate = if (fields.endDate < v) v else fields.endDate) } }
        startTime = pick { time(fields.startTime) { v ->
            // the end keeps its distance to the start, as long as it stays on its day
            val length = java.time.Duration.between(fields.startTime, fields.endTime)
            val end = if (fields.startDate == fields.endDate && !length.isNegative && v.plus(length) > v) v.plus(length) else fields.endTime
            fields = fields.copy(startTime = v, endTime = end)
        } }
        endDate = pick { date(fields.endDate) { v -> fields = fields.copy(endDate = v) } }
        endTime = pick { time(fields.endTime) { v -> fields = fields.copy(endTime = v) } }
        line(R.string.event_starts, startDate, startTime)
        line(R.string.event_ends, endDate, endTime)
        label(R.string.event_location)
        location = Ui.field(this, getString(R.string.event_location), InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_CAP_SENTENCES).apply { id = R.id.field_location; setText(old.location) }
        col.addView(location)
        label(R.string.event_notes)
        notes = Ui.field(this, getString(R.string.event_notes), InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_MULTI_LINE or InputType.TYPE_TEXT_FLAG_CAP_SENTENCES).apply {
            id = R.id.field_notes
            isSingleLine = false
            minLines = 3
            gravity = Gravity.TOP
            setText(old.notes)
        }
        col.addView(notes)
        if (old.recurs) col.addView(Ui.text(this, 14f, Ui.SECONDARY).apply { setText(R.string.repeats_note); setPadding(0, d(12), 0, 0) })
        problem = Ui.banner(this)
        col.addView(problem, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { topMargin = d(14) })
        save = Ui.button(this, getString(R.string.save)).apply { setOnClickListener { save() } }
        col.addView(save, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { topMargin = d(16) })
        val scroll = ScrollView(this).apply { addView(col); clipToPadding = false }
        page(header, scroll)
        show()
    }

    override fun onSaveInstanceState(outState: Bundle) {
        super.onSaveInstanceState(outState)
        outState.putStringArray("fields", arrayOf(if (fields.allDay) "1" else "0", fields.startDate.toString(), fields.startTime.toString(), fields.endDate.toString(), fields.endTime.toString()))
    }

    private fun show() {
        startDate.text = CalendarActivity.dayLabel(fields.startDate) + ", " + fields.startDate.year
        endDate.text = CalendarActivity.dayLabel(fields.endDate) + ", " + fields.endDate.year
        startTime.text = CalendarActivity.timeLabel(this, fields.startDate.atTime(fields.startTime))
        endTime.text = CalendarActivity.timeLabel(this, fields.endDate.atTime(fields.endTime))
        startTime.visibility = if (fields.allDay) View.GONE else View.VISIBLE
        endTime.visibility = startTime.visibility
        startDate.contentDescription = getString(R.string.event_starts) + ": " + startDate.text
        endDate.contentDescription = getString(R.string.event_ends) + ": " + endDate.text
        startTime.contentDescription = getString(R.string.event_starts) + ": " + startTime.text
        endTime.contentDescription = getString(R.string.event_ends) + ": " + endTime.text
    }

    private fun date(now: LocalDate, set: (LocalDate) -> Unit) {
        DatePickerDialog(this, { _, y, m, day -> set(LocalDate.of(y, m + 1, day)); show() }, now.year, now.monthValue - 1, now.dayOfMonth).show()
    }

    private fun time(now: LocalTime, set: (LocalTime) -> Unit) {
        TimePickerDialog(this, { _, h, m -> set(LocalTime.of(h, m)); show() }, now.hour, now.minute, DateFormat.is24HourFormat(this)).show()
    }

    private fun say(message: String) {
        problem.text = message
        problem.visibility = if (message.isEmpty()) View.GONE else View.VISIBLE
    }

    private fun save() {
        if (saving) return
        val name = title.text.toString().trim()
        if (name.isEmpty()) return say(getString(R.string.event_needs_title))
        val (start, end) = rules.fromFields(fields)
        if (end < start) return say(getString(R.string.event_ends_before))
        saving = true
        save.alpha = 0.5f
        say("")
        val e = CalEvent(old.href, old.etag, name, start, end, fields.allDay, location.text.toString(), notes.text.toString(), old.recurs, "")
        scope.launch {
            try {
                session.hub("events.save", mapOf("event" to e.toFrame(ZoneId.systemDefault().id)))
                Toast.makeText(this@EventEditActivity, if (old.href.isEmpty()) R.string.event_added else R.string.event_saved, Toast.LENGTH_SHORT).show()
                finish()
            } catch (x: CancellationException) {
                throw x
            } catch (x: ApiException) {
                say(x.message.orEmpty())
            }
            saving = false
            save.alpha = 1f
        }
    }

    companion object {
        fun fresh(ctx: Context, day: LocalDate): Intent = Intent(ctx, EventEditActivity::class.java).putExtra("day", day.toString())
    }
}
