// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.content.Context
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import android.graphics.Path
import android.graphics.drawable.GradientDrawable
import android.os.Bundle
import android.text.Editable
import android.text.TextWatcher
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.widget.EditText
import android.widget.LinearLayout
import android.widget.TextView
import androidx.recyclerview.widget.LinearLayoutManager
import androidx.recyclerview.widget.RecyclerView
import com.bompotis.cloudcompanion.R
import com.bompotis.cloudcompanion.api.ActivityRules
import com.bompotis.cloudcompanion.api.ApiException
import com.bompotis.cloudcompanion.api.Proc
import com.bompotis.cloudcompanion.api.Usage
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch

/**
 * Activity, as the web app's page: what the board's processor and memory are doing, read every two seconds while the
 * screen is in view, each with its last two minutes as a line, and the processes, searched and ordered by name,
 * processor or memory. Only on a board, for a device that can manage Cloud Companion.
 */
class ActivityActivity : Screen() {
    private lateinit var problem: TextView
    private lateinit var cpuBig: TextView
    private lateinit var cpuNote: TextView
    private lateinit var cpuGraph: Graph
    private lateinit var cores: Bars
    private lateinit var memBig: TextView
    private lateinit var memNote: TextView
    private lateinit var memGraph: Graph
    private lateinit var memBar: Bars
    private lateinit var more: TextView
    private lateinit var search: EditText
    private val sorts = ArrayList<TextView>()
    private val adapter = Adapter()
    private var usage: Usage? = null
    private var cpuHistory: List<Double> = emptyList()
    private var memHistory: List<Double> = emptyList()
    private var shown: List<Proc> = emptyList()
    private var sort = "cpu"
    private var poll: Job? = null

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val d = { v: Int -> Ui.dp(this, v) }
        sort = savedInstanceState?.getString("sort") ?: "cpu"
        val header = Ui.Header(this, getString(R.string.activity), COLOR)
        val list = RecyclerView(this).apply {
            layoutManager = LinearLayoutManager(this@ActivityActivity)
            adapter = this@ActivityActivity.adapter
            itemAnimator = null
        }
        page(header, list)

        // the list's head: a note when it cannot be read, the two cards, then the search and the order of the processes
        head = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(d(12), d(10), d(12), d(4))
            layoutParams = RecyclerView.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT)
        }
        problem = Ui.banner(this)
        head.addView(problem, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { bottomMargin = d(8) })
        fun card(title: Int, fill: LinearLayout.() -> Unit) = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            background = GradientDrawable().apply { setColor(Color.WHITE); cornerRadius = d(10).toFloat() }
            setPadding(d(14), d(12), d(14), d(12))
            addView(Ui.text(this@ActivityActivity, 16f, Ui.TEXT, Ui.bold).apply { setText(title) })
            fill()
            head.addView(this, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { bottomMargin = d(10) })
        }
        fun wide(h: Int, top: Int = 6) = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, d(h)).apply { topMargin = d(top) }
        card(R.string.processor) {
            cpuBig = Ui.text(context, 28f, Ui.TEXT, Ui.light); addView(cpuBig)
            cpuGraph = Graph(context); addView(cpuGraph, wide(56))
            cores = Bars(context, upright = true); addView(cores, wide(28))
            cpuNote = Ui.text(context, 13f, Ui.SECONDARY).apply { setPadding(0, d(6), 0, 0) }; addView(cpuNote)
        }
        card(R.string.memory) {
            memBig = Ui.text(context, 28f, Ui.TEXT, Ui.light); addView(memBig)
            memGraph = Graph(context); addView(memGraph, wide(56))
            memBar = Bars(context, upright = false).apply { contentDescription = getString(R.string.memory_in_use) }; addView(memBar, wide(10))
            memNote = Ui.text(context, 13f, Ui.SECONDARY).apply { setPadding(0, d(6), 0, 0) }; addView(memNote)
        }
        head.addView(Ui.text(this, 16f, Ui.TEXT, Ui.bold).apply { setText(R.string.processes); setPadding(d(2), d(4), 0, d(6)) })
        search = Ui.field(this, getString(R.string.search)).apply {
            id = R.id.field_search
            addTextChangedListener(object : TextWatcher {
                override fun beforeTextChanged(s: CharSequence?, a: Int, b: Int, c: Int) {}
                override fun onTextChanged(s: CharSequence?, a: Int, b: Int, c: Int) {}
                override fun afterTextChanged(s: Editable?) = list()
            })
        }
        head.addView(search)
        val order = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL; setPadding(0, d(8), 0, d(4)) }
        for ((id, label) in listOf("name" to R.string.sort_name, "cpu" to R.string.processor, "memory" to R.string.memory)) {
            val t = Ui.text(this, 14f).apply {
                setText(label); gravity = Gravity.CENTER; minHeight = d(36); tag = id; isClickable = true
                setOnClickListener { sort = id; list() }
            }
            sorts += t
            order.addView(t, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f).apply { if (sorts.size > 1) marginStart = d(8) })
        }
        head.addView(order)
        more = Ui.text(this, 13f, Ui.SECONDARY).apply { setPadding(d(14), d(10), d(14), d(16)); layoutParams = RecyclerView.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT) }
        show()
    }

    private lateinit var head: LinearLayout

    override fun onSaveInstanceState(outState: Bundle) {
        super.onSaveInstanceState(outState)
        outState.putString("sort", sort)
    }

    override fun onStart() {
        super.onStart()
        poll = scope.launch {
            while (isActive) {
                try {
                    val u = session.api { rest, c -> rest.usage(c) }
                    usage = u
                    cpuHistory = ActivityRules.kept(cpuHistory, u.cpu)
                    memHistory = ActivityRules.kept(memHistory, u.memPercent)
                    problem.visibility = View.GONE
                } catch (e: CancellationException) {
                    throw e
                } catch (e: ApiException) {
                    problem.text = getString(R.string.activity_failed, e.message.orEmpty())
                    problem.visibility = View.VISIBLE
                }
                show()
                delay(2000)
            }
        }
    }

    override fun onStop() {
        super.onStop()
        poll?.cancel()
    }

    private fun show() {
        val u = usage
        cpuBig.text = if (u == null) "" else ActivityRules.percent(u.cpu)
        memBig.text = if (u == null) "" else getString(R.string.used_of, ActivityRules.size(u.memUsed), ActivityRules.size(u.memTotal))
        if (u != null) {
            cpuNote.text = listOfNotNull(resources.getQuantityString(R.plurals.core_count, u.cores.size, u.cores.size),
                getString(R.string.load, u.load.joinToString(", ") { "%.2f".format(java.util.Locale.ROOT, it) }),
                u.temperature?.let { getString(R.string.degrees, Math.round(it)) }).joinToString(" · ")
            memNote.text = listOfNotNull(getString(R.string.memory_cache, ActivityRules.size(u.memCache)),
                if (u.swapTotal > 0) getString(R.string.swap, ActivityRules.size(u.swapUsed), ActivityRules.size(u.swapTotal)) else null,
                getString(R.string.up, ActivityRules.uptime(u.uptime))).joinToString(" · ")
            cores.set(u.cores, emptyList())
            memBar.set(listOf(u.memPercent), listOf(u.cachePercent))
        }
        cpuGraph.set(cpuHistory)
        memGraph.set(memHistory)
        list()
    }

    private fun list() {
        val all = ActivityRules.matching(usage?.processes.orEmpty(), search.text.toString(), sort)
        shown = all.take(ActivityRules.LIMIT)
        more.text = if (all.size > shown.size) getString(R.string.more_processes, all.size - shown.size) else ""
        for (t in sorts) {
            val on = t.tag == sort
            t.setTextColor(if (on) Color.WHITE else Ui.TEXT)
            t.background = GradientDrawable().apply { setColor(if (on) COLOR else 0x14000000); cornerRadius = Ui.dp(this@ActivityActivity, 8).toFloat() }
        }
        adapter.notifyDataSetChanged()
    }

    private class Holder(view: View, val name: TextView? = null, val part: TextView? = null, val cpu: TextView? = null, val memory: TextView? = null) : RecyclerView.ViewHolder(view)

    private inner class Adapter : RecyclerView.Adapter<Holder>() {
        override fun getItemCount() = shown.size + 2
        override fun getItemViewType(position: Int) = when (position) { 0 -> 0; shown.size + 1 -> 2; else -> 1 }

        override fun onCreateViewHolder(parent: ViewGroup, viewType: Int): Holder {
            if (viewType == 0) return Holder(head)
            if (viewType == 2) return Holder(more)
            val ctx = parent.context
            val d = { v: Int -> Ui.dp(ctx, v) }
            val line = LinearLayout(ctx).apply {
                orientation = LinearLayout.HORIZONTAL
                gravity = Gravity.CENTER_VERTICAL
                setBackgroundColor(Ui.LIST)
                setPadding(d(14), d(8), d(14), d(8))
                minimumHeight = d(52)
                layoutParams = RecyclerView.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT)
            }
            val names = LinearLayout(ctx).apply { orientation = LinearLayout.VERTICAL }
            val name = Ui.oneLine(Ui.text(ctx, 15f, Ui.TEXT, Ui.bold))
            val part = Ui.oneLine(Ui.text(ctx, 13f, Ui.SECONDARY))
            names.addView(name); names.addView(part)
            line.addView(names, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
            val cpu = Ui.text(ctx, 14f).apply { gravity = Gravity.END }
            val memory = Ui.text(ctx, 14f).apply { gravity = Gravity.END }
            line.addView(cpu, LinearLayout.LayoutParams(d(64), ViewGroup.LayoutParams.WRAP_CONTENT))
            line.addView(memory, LinearLayout.LayoutParams(d(84), ViewGroup.LayoutParams.WRAP_CONTENT))
            return Holder(line, name, part, cpu, memory)
        }

        override fun onBindViewHolder(holder: Holder, position: Int) {
            if (holder.name == null) return
            val p = shown[position - 1]
            holder.name.text = p.name
            holder.part!!.text = listOf(p.container, p.user).filter { it.isNotEmpty() }.joinToString(" · ")
            holder.cpu!!.text = ActivityRules.percent(p.cpu)
            holder.memory!!.text = ActivityRules.size(p.memory)
            holder.itemView.contentDescription = getString(R.string.process_line, p.name, ActivityRules.percent(p.cpu), ActivityRules.size(p.memory))
        }
    }

    /** A history of percentages as a line, the newest at the right. */
    private class Graph(ctx: Context) : View(ctx) {
        private var points: List<Double> = emptyList()
        private val pen = Paint(Paint.ANTI_ALIAS_FLAG).apply { style = Paint.Style.STROKE; color = COLOR; strokeWidth = Ui.dp(ctx, 2).toFloat(); strokeJoin = Paint.Join.ROUND }
        private val path = Path()
        fun set(history: List<Double>) { points = history; invalidate() }
        override fun onDraw(canvas: Canvas) {
            val n = ActivityRules.HISTORY
            val inset = pen.strokeWidth
            path.reset()
            points.takeLast(n).let { a ->
                a.forEachIndexed { i, v ->
                    val x = (i + n - a.size) * width.toFloat() / (n - 1)
                    val y = inset + (height - 2 * inset) * (1 - (v.coerceIn(0.0, 100.0) / 100).toFloat())
                    if (i == 0) path.moveTo(x, y) else path.lineTo(x, y)
                }
            }
            canvas.drawPath(path, pen)
        }
    }

    /** Percentages as bars: one upright bar a core, or one lying bar with a paler part after it (memory in use, then what holds files). */
    private class Bars(ctx: Context, private val upright: Boolean) : View(ctx) {
        private var values: List<Double> = emptyList()
        private var pale: List<Double> = emptyList()
        private val back = Paint(Paint.ANTI_ALIAS_FLAG).apply { color = 0x1F7F7F7F }
        private val fill = Paint(Paint.ANTI_ALIAS_FLAG).apply { color = COLOR }
        private val paler = Paint(Paint.ANTI_ALIAS_FLAG).apply { color = COLOR; alpha = 90 }
        private val gap = Ui.dp(ctx, 4).toFloat()
        private val round = Ui.dp(ctx, 3).toFloat()
        fun set(v: List<Double>, p: List<Double>) { values = v; pale = p; invalidate() }
        override fun onDraw(canvas: Canvas) {
            if (upright) {
                if (values.isEmpty()) return
                val w = (width - gap * (values.size - 1)) / values.size
                values.forEachIndexed { i, v ->
                    val x = i * (w + gap)
                    canvas.drawRoundRect(x, 0f, x + w, height.toFloat(), round, round, back)
                    canvas.drawRoundRect(x, height * (1 - (v.coerceIn(0.0, 100.0) / 100).toFloat()), x + w, height.toFloat(), round, round, fill)
                }
            } else {
                canvas.drawRoundRect(0f, 0f, width.toFloat(), height.toFloat(), height / 2f, height / 2f, back)
                val used = width * ((values.firstOrNull() ?: 0.0).coerceIn(0.0, 100.0) / 100).toFloat()
                val cache = width * ((pale.firstOrNull() ?: 0.0).coerceIn(0.0, 100.0) / 100).toFloat()
                canvas.save()
                canvas.clipPath(Path().apply { addRoundRect(0f, 0f, width.toFloat(), height.toFloat(), height / 2f, height / 2f, Path.Direction.CW) })
                canvas.drawRect(0f, 0f, used, height.toFloat(), fill)
                canvas.drawRect(used, 0f, used + cache, height.toFloat(), paler)
                canvas.restore()
            }
        }
    }

    companion object {
        const val COLOR = 0xFFB3261E.toInt()
    }
}
