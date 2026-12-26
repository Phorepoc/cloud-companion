// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.content.Context
import android.content.Intent
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import android.graphics.drawable.GradientDrawable
import android.os.Bundle
import android.text.format.DateFormat
import android.view.Gravity
import android.view.MotionEvent
import android.view.View
import android.view.ViewGroup
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.TextView
import androidx.recyclerview.widget.LinearLayoutManager
import androidx.recyclerview.widget.RecyclerView
import com.bompotis.cloudcompanion.R
import com.bompotis.cloudcompanion.api.ApiException
import com.bompotis.cloudcompanion.api.CalEvent
import com.bompotis.cloudcompanion.api.CalendarRules
import com.bompotis.cloudcompanion.api.Event
import com.bompotis.cloudcompanion.api.maps
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch
import java.time.LocalDate
import java.time.LocalDateTime
import java.time.YearMonth
import java.time.format.DateTimeFormatter
import java.time.format.TextStyle
import java.util.Locale

/**
 * Calendar, as the web app's page: a month with its days' events marked and the chosen day's events under it, or the
 * month's agenda. An event opens; New adds one on the chosen day.
 */
class CalendarActivity : Screen() {
    override val needs = listOf("calendar")
    private lateinit var header: Ui.Header
    private lateinit var monthTab: TextView
    private lateinit var agendaTab: TextView
    private lateinit var problem: TextView
    private val adapter = Adapter()
    private val rules = CalendarRules()
    private var month: YearMonth = YearMonth.now()
    private var selected: LocalDate = LocalDate.now()
    private var agenda = false
    private var events: List<CalEvent> = emptyList()
    private var byDay: Map<LocalDate, List<CalEvent>> = emptyMap()
    private var items: List<Item> = emptyList()
    private var loaded = false
    private var loading: Job? = null
    private val prefs by lazy { getSharedPreferences("calendar", MODE_PRIVATE) }

    private sealed class Item {
        object Grid : Item()
        class Day(val label: String, val today: Boolean) : Item()
        class Row(val event: CalEvent) : Item()
        class Note(val text: String) : Item()
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val d = { v: Int -> Ui.dp(this, v) }
        agenda = prefs.getString("view", "month") == "agenda"
        savedInstanceState?.getString("month")?.let { month = YearMonth.parse(it) }
        savedInstanceState?.getString("selected")?.let { selected = LocalDate.parse(it) }
        header = Ui.Header(this, "", COLOR)
        header.action(getString(R.string.today)) { month = YearMonth.now(); selected = LocalDate.now(); shown() }
        only(header.action(getString(R.string.new_event)) { startActivity(EventEditActivity.fresh(this, if (agenda && YearMonth.from(selected) != month) month.atDay(1) else selected)) }) { mayChange("calendar") }
        val box = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        // the bar: the month before and after, and the two views
        val bar = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL; gravity = Gravity.CENTER_VERTICAL; setPadding(d(8), d(6), d(12), d(6)); setBackgroundColor(Ui.LIST) }
        fun arrow(glyph: String, label: Int, by: Long) = ImageView(this).apply {
            setImageDrawable(Icons.drawable(glyph, Ui.TEXT))
            contentDescription = getString(label)
            setPadding(d(11), d(11), d(11), d(11))
            setBackgroundResource(R.drawable.row_bg)
            isClickable = true
            setOnClickListener { month = month.plusMonths(by); selected = if (YearMonth.now() == month) LocalDate.now() else month.atDay(1); shown() }
        }
        bar.addView(arrow("back", R.string.month_before, -1), LinearLayout.LayoutParams(d(44), d(44)))
        bar.addView(arrow("chevron-right", R.string.month_after, 1), LinearLayout.LayoutParams(d(44), d(44)))
        bar.addView(View(this), LinearLayout.LayoutParams(0, 1, 1f))
        fun tab(label: Int, on: Boolean) = Ui.text(this, 15f).apply {
            setText(label)
            gravity = Gravity.CENTER
            minWidth = d(84)
            minHeight = d(36)
            isClickable = true
            setOnClickListener { agenda = on; prefs.edit().putString("view", if (on) "agenda" else "month").apply(); render() }
        }
        monthTab = tab(R.string.month, false)
        agendaTab = tab(R.string.agenda, true)
        bar.addView(monthTab)
        bar.addView(agendaTab)
        box.addView(bar)
        box.addView(Ui.separator(this))
        problem = Ui.banner(this)
        box.addView(problem, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { setMargins(d(12), d(10), d(12), d(4)) })
        val list = RecyclerView(this).apply {
            layoutManager = LinearLayoutManager(this@CalendarActivity)
            adapter = this@CalendarActivity.adapter
            itemAnimator = null
            clipToPadding = false
        }
        box.addView(list, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f))
        page(header, box, list)
        render()
    }

    override fun onSaveInstanceState(outState: Bundle) {
        super.onSaveInstanceState(outState)
        outState.putString("month", month.toString())
        outState.putString("selected", selected.toString())
    }

    // back from an event or its form: what was saved shows
    override fun onStart() {
        super.onStart()
        if (loaded) load()
    }

    override fun onOnline() = load()

    /** The hub's calendar changed on another device. */
    override fun onEvent(event: Event) { if (event.topic == "calendar" || event.topic == "events") load() }

    private fun shown() {
        events = emptyList()
        byDay = emptyMap()
        loaded = false
        render()
        load()
    }

    private fun load() {
        loading?.cancel() // another month was chosen meanwhile: that month's events, not this one's
        val days = CalendarRules.gridDays(month) // the grid shows days of the months beside it too
        loading = scope.launch {
            try {
                val list = session.hub("events.list", mapOf("from" to days[0].toString(), "to" to days[41].plusDays(1).toString())).maps("events").map(CalEvent::of)
                events = list
                byDay = rules.byDay(list)
                loaded = true
                say("")
            } catch (e: CancellationException) {
                throw e
            } catch (e: ApiException) {
                say(if (Regex("not set up", RegexOption.IGNORE_CASE).containsMatchIn(e.message.orEmpty())) getString(R.string.no_hub) else e.message.orEmpty())
            }
            render()
        }
    }

    private fun say(message: String) {
        problem.text = message
        problem.visibility = if (message.isEmpty()) View.GONE else View.VISIBLE
    }

    private fun render() {
        header.title.text = MONTH.format(month.atDay(1))
        for ((t, on) in listOf(monthTab to !agenda, agendaTab to agenda)) {
            t.setTextColor(if (on) Color.WHITE else Ui.TEXT)
            t.background = GradientDrawable().apply { setColor(if (on) COLOR else 0x14000000); cornerRadius = Ui.dp(this@CalendarActivity, 8).toFloat() }
        }
        val out = ArrayList<Item>()
        val today = LocalDate.now()
        if (agenda) {
            val groups = rules.agenda(events, month)
            for ((day, list) in groups) { out += Item.Day(dayLabel(day), day == today); list.forEach { out += Item.Row(it) } }
            if (groups.isEmpty() && loaded) out += Item.Note(getString(R.string.nothing_this_month))
        } else {
            out += Item.Grid
            out += Item.Day(dayLabel(selected), selected == today)
            val list = byDay[selected].orEmpty()
            list.forEach { out += Item.Row(it) }
            if (list.isEmpty() && loaded) out += Item.Note(getString(R.string.nothing_planned))
        }
        items = out
        adapter.notifyDataSetChanged()
    }

    private fun dayLabel(d: LocalDate): String = DAY.format(d)
    private fun whenLabel(e: CalEvent): String = if (e.allDay) getString(R.string.all_day) else timeLabel(this, rules.start(e))

    private class Holder(view: View, val text: TextView? = null, val grid: MonthView? = null, val row: Ui.Row? = null, val time: TextView? = null) : RecyclerView.ViewHolder(view)

    private inner class Adapter : RecyclerView.Adapter<Holder>() {
        override fun getItemCount() = items.size
        override fun getItemViewType(position: Int) = when (items[position]) { Item.Grid -> 0; is Item.Day -> 1; is Item.Row -> 2; is Item.Note -> 3 }

        override fun onCreateViewHolder(parent: ViewGroup, viewType: Int): Holder {
            val ctx = parent.context
            val d = { v: Int -> Ui.dp(ctx, v) }
            val wide = RecyclerView.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT)
            return when (viewType) {
                0 -> MonthView(ctx).let { it.layoutParams = wide; Holder(it, grid = it) }
                1 -> Ui.text(ctx, 15f, Ui.TEXT, Ui.bold).let { it.layoutParams = wide; it.setPadding(d(12), d(14), d(12), d(6)); Holder(it, text = it) }
                2 -> Ui.Row(ctx).let { row ->
                    row.picture.visibility = View.GONE
                    val time = Ui.text(ctx, 13f, Ui.SECONDARY)
                    row.line.addView(time, 0, LinearLayout.LayoutParams(d(68), ViewGroup.LayoutParams.WRAP_CONTENT))
                    row.line.minimumHeight = d(56)
                    Holder(row.view, row = row, time = time)
                }
                else -> Ui.text(ctx, 14f, Ui.SECONDARY).let { it.layoutParams = wide; it.setPadding(d(12), d(6), d(12), d(12)); Holder(it, text = it) }
            }
        }

        override fun onBindViewHolder(holder: Holder, position: Int) {
            when (val it = items[position]) {
                Item.Grid -> holder.grid!!.show()
                is Item.Day -> {
                    holder.text!!.text = if (it.today) getString(R.string.day_today, it.label) else it.label
                    holder.text.setTextColor(if (it.today) COLOR else Ui.TEXT)
                }
                is Item.Row -> {
                    holder.time!!.text = whenLabel(it.event)
                    holder.row!!.set(it.event.title.ifEmpty { getString(R.string.no_title) }, it.event.location, if (it.event.recurs) getString(R.string.repeats) else "")
                    holder.row.line.setOnClickListener { _ -> startActivity(EventActivity.intent(this@CalendarActivity, it.event)) }
                }
                is Item.Note -> holder.text!!.text = it.text
            }
        }
    }

    /** The month: weekdays from Monday, six weeks of days. A day with events has a mark for each (two at most, then a count). */
    private inner class MonthView(ctx: Context) : View(ctx) {
        private val p = Paint(Paint.ANTI_ALIAS_FLAG).apply { textAlign = Paint.Align.CENTER; typeface = Ui.regular }
        private var days = CalendarRules.gridDays(month)
        private val head = Ui.dp(ctx, 26).toFloat()
        private val names = (1..7).map { java.time.DayOfWeek.of(it).getDisplayName(TextStyle.SHORT, Locale.getDefault()) }

        fun show() { days = CalendarRules.gridDays(month); contentDescription = MONTH.format(month.atDay(1)); invalidate() }

        override fun onMeasure(w: Int, h: Int) {
            val width = MeasureSpec.getSize(w)
            setMeasuredDimension(width, (head + 6 * cell(width)).toInt())
        }

        private fun cell(width: Int): Float = minOf(width / 7f * 0.92f, Ui.dp(context, 64).toFloat())

        override fun onDraw(c: Canvas) {
            val cw = width / 7f
            val ch = cell(width)
            val sp = resources.displayMetrics.scaledDensity
            val dp = resources.displayMetrics.density
            p.style = Paint.Style.FILL
            p.textSize = 12 * sp
            p.color = Ui.SECONDARY
            p.typeface = Ui.regular
            names.forEachIndexed { i, n -> c.drawText(n, cw * i + cw / 2, head - 8 * dp, p) }
            val today = LocalDate.now()
            days.forEachIndexed { i, d ->
                val x = cw * (i % 7) + cw / 2
                val top = head + ch * (i / 7)
                val out = YearMonth.from(d) != month
                val r = minOf(cw, ch) * 0.30f
                val cy = top + ch * 0.40f
                if (d == selected) { p.color = COLOR; c.drawPath(Ui.squirclePath(r * 2, x - r, cy - r), p) }
                p.textSize = 16 * sp
                p.typeface = if (d == today) Ui.bold else Ui.regular
                p.color = when { d == selected -> Color.WHITE; d == today -> COLOR; out -> 0xFFB5B5B5.toInt(); else -> Ui.TEXT }
                c.drawText(d.dayOfMonth.toString(), x, cy - (p.descent() + p.ascent()) / 2, p)
                // the day's events: a mark each, two at most, then how many more
                val n = byDay[d]?.size ?: 0
                if (n > 0) {
                    p.color = if (out) 0xFFB5B5B5.toInt() else COLOR
                    val y = top + ch * 0.82f
                    val marks = minOf(n, 2)
                    val gap = 7 * dp
                    val more = n > 2
                    val start = x - (marks - 1) * gap / 2 - (if (more) 7 * dp else 0f)
                    for (k in 0 until marks) c.drawCircle(start + k * gap, y, 2.5f * dp, p)
                    if (more) { p.textSize = 10 * sp; p.typeface = Ui.regular; c.drawText("+${n - 2}", start + marks * gap + 5 * dp, y + 3.5f * dp, p) }
                }
            }
        }

        override fun onTouchEvent(e: MotionEvent): Boolean {
            if (e.action == MotionEvent.ACTION_UP && e.y > head) {
                val i = ((e.y - head) / cell(width)).toInt().coerceIn(0, 5) * 7 + (e.x / (width / 7f)).toInt().coerceIn(0, 6)
                selected = days[i]
                performClick()
                render()
            }
            return true
        }

        override fun performClick(): Boolean { super.performClick(); return true }
    }

    companion object {
        const val COLOR = 0xFFEF5500.toInt()
        private val MONTH = DateTimeFormatter.ofPattern("LLLL yyyy")
        private val DAY = DateTimeFormatter.ofPattern("EEEE, d MMMM")

        fun timeLabel(ctx: Context, t: LocalDateTime): String = DateTimeFormatter.ofPattern(if (DateFormat.is24HourFormat(ctx)) "HH:mm" else "h:mm a").format(t)
        fun dayLabel(d: LocalDate): String = DAY.format(d)

        /** "Tuesday, 10 March, 09:00 to 10:00", or the days of an all-day event. */
        fun fullWhen(ctx: Context, rules: CalendarRules, e: CalEvent): String {
            val s = rules.start(e)
            val en = rules.local(e.end) ?: s
            if (e.allDay) {
                val last = en.minusDays(1).toLocalDate()
                return if (last > s.toLocalDate()) ctx.getString(R.string.from_to, dayLabel(s.toLocalDate()), dayLabel(last)) else dayLabel(s.toLocalDate())
            }
            val end = if (en.toLocalDate() == s.toLocalDate()) timeLabel(ctx, en) else dayLabel(en.toLocalDate()) + ", " + timeLabel(ctx, en)
            return dayLabel(s.toLocalDate()) + ", " + ctx.getString(R.string.from_to, timeLabel(ctx, s), end)
        }
    }
}
