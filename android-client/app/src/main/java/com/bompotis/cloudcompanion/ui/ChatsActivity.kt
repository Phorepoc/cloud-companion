// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.os.Bundle
import android.text.Editable
import android.text.TextWatcher
import android.text.format.DateFormat
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.widget.EditText
import android.widget.FrameLayout
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.TextView
import androidx.recyclerview.widget.LinearLayoutManager
import androidx.recyclerview.widget.RecyclerView
import com.bompotis.cloudcompanion.R
import com.bompotis.cloudcompanion.api.ApiException
import com.bompotis.cloudcompanion.api.Event
import com.bompotis.cloudcompanion.api.SmsConversation
import com.bompotis.cloudcompanion.api.SmsDevice
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import java.util.Calendar
import java.util.Date

/**
 * Chats, as the web app's page: the text messages (SMS) of the owner's phones, one conversation per number, newest
 * first. The list is fetched again when the server says a phone brought new messages, and every few seconds while the
 * page is in view (the server answers "the same" when nothing changed).
 */
class ChatsActivity : Screen() {
    private lateinit var header: Ui.Header
    private lateinit var search: EditText
    private lateinit var note: TextView
    private lateinit var problem: TextView
    private val adapter = Adapter()
    private var convs: List<SmsConversation> = emptyList()
    private var devices: List<SmsDevice> = emptyList()
    private var shown: List<SmsConversation> = emptyList()
    private var loaded = false
    private var seen = ""
    private var poll: Job? = null
    private val one = Mutex() // each check waits for the one before: on a slow link they would pile up

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val d = { v: Int -> Ui.dp(this, v) }
        header = Ui.Header(this, getString(R.string.chats), COLOR)
        header.action(getString(R.string.new_message)) { startActivity(ThreadActivity.intent(this, "", "", "")) }
        val box = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        search = Ui.field(this, getString(R.string.search_chats)).apply {
            id = R.id.field_search
            visibility = View.GONE
            addTextChangedListener(object : TextWatcher {
                override fun beforeTextChanged(s: CharSequence?, a: Int, b: Int, c: Int) {}
                override fun onTextChanged(s: CharSequence?, a: Int, b: Int, c: Int) {}
                override fun afterTextChanged(s: Editable?) = render()
            })
        }
        fun margins() = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { setMargins(d(12), d(10), d(12), d(4)) }
        box.addView(search, margins())
        problem = Ui.banner(this)
        box.addView(problem, margins())
        note = Ui.banner(this, error = false)
        box.addView(note, margins())
        val list = RecyclerView(this).apply {
            layoutManager = LinearLayoutManager(this@ChatsActivity)
            adapter = this@ChatsActivity.adapter
            itemAnimator = null
            clipToPadding = false
        }
        box.addView(list, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f))
        page(header, box, list)
    }

    override fun onStart() {
        super.onStart()
        poll = scope.launch { while (true) { load(); delay(5000) } }
    }

    override fun onStop() {
        poll?.cancel()
        super.onStop()
    }

    /** A phone uploaded new messages, or a conversation was read elsewhere: look now, not at the next check. */
    override fun onEvent(event: Event) { if (event.topic == "sms") scope.launch { load() } }

    private suspend fun load() = one.withLock {
        try {
            val r = session.api { rest, c -> rest.conversations(c, seen) }
            seen = r.seen
            if (!r.same) { convs = r.list; devices = r.devices }
            say("")
            loaded = true
        } catch (e: CancellationException) {
            throw e
        } catch (e: ApiException) {
            say(if (e.status == 403) getString(R.string.chats_owner_only) else e.message.orEmpty())
        }
        render()
    }

    private fun say(message: String) {
        problem.text = message
        problem.visibility = if (message.isEmpty()) View.GONE else View.VISIBLE
    }

    private fun render() {
        search.visibility = if (convs.size > 4 || search.text.isNotEmpty()) View.VISIBLE else View.GONE
        val w = search.text.toString().trim().lowercase()
        shown = if (w.isEmpty()) convs else convs.filter { c -> listOf(c.name, c.number, c.last).any { it.lowercase().contains(w) } }
        adapter.notifyDataSetChanged()
        header.subtitle(if (devices.isEmpty()) getString(R.string.chats_subtitle)
            else resources.getQuantityString(R.plurals.conversation_count, convs.size, convs.size) + " · " + devices.joinToString(", ") { it.name.ifEmpty { getString(R.string.a_phone) } })
        val text = when {
            loaded && devices.isEmpty() -> getString(R.string.no_sms_devices)
            loaded && convs.isEmpty() -> getString(R.string.no_conversations)
            else -> ""
        }
        note.text = text
        note.visibility = if (text.isEmpty()) View.GONE else View.VISIBLE
    }

    private class Holder(view: View, val avatar: ImageView, val title: TextView, val time: TextView, val sub: TextView, val failed: TextView) : RecyclerView.ViewHolder(view)

    private inner class Adapter : RecyclerView.Adapter<Holder>() {
        override fun getItemCount() = shown.size

        override fun onCreateViewHolder(parent: ViewGroup, viewType: Int): Holder {
            val ctx = parent.context
            val d = { v: Int -> Ui.dp(ctx, v) }
            val col = LinearLayout(ctx).apply {
                orientation = LinearLayout.VERTICAL
                layoutParams = RecyclerView.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT)
            }
            val row = LinearLayout(ctx).apply {
                orientation = LinearLayout.HORIZONTAL
                gravity = Gravity.CENTER_VERTICAL
                minimumHeight = d(64)
                setPadding(d(12), d(8), d(12), d(8))
                setBackgroundResource(R.drawable.row_bg)
                isDuplicateParentStateEnabled = true
            }
            val avatar = ImageView(ctx)
            row.addView(avatar, LinearLayout.LayoutParams(d(43), d(43)))
            val texts = LinearLayout(ctx).apply { orientation = LinearLayout.VERTICAL; setPadding(d(11), 0, 0, 0) }
            val top = LinearLayout(ctx).apply { orientation = LinearLayout.HORIZONTAL; gravity = Gravity.CENTER_VERTICAL }
            val title = Ui.oneLine(Ui.text(ctx, 16f, Ui.TEXT, Ui.bold))
            val time = Ui.text(ctx, 12f, Ui.SECONDARY).apply { setPadding(d(8), 0, 0, 0) }
            top.addView(title, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
            top.addView(time)
            val sub = Ui.oneLine(Ui.text(ctx, 14f, Ui.SECONDARY))
            val failed = Ui.text(ctx, 12f, Ui.NEGATIVE).apply { setText(R.string.not_sent) }
            texts.addView(top)
            texts.addView(sub)
            texts.addView(failed)
            row.addView(texts, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
            col.addView(row)
            col.addView(Ui.separator(ctx))
            return Holder(col, avatar, title, time, sub, failed)
        }

        override fun onBindViewHolder(holder: Holder, position: Int) {
            val c = shown[position]
            holder.avatar.setImageDrawable(Ui.Tile.person(c.name, c.number))
            holder.title.text = c.name.ifEmpty { c.number }
            holder.time.text = shortWhen(c.lastTs)
            holder.sub.text = (if (c.lastOut) getString(R.string.you_prefix) else "") + c.last
            holder.failed.visibility = if (c.lastFailed) View.VISIBLE else View.GONE
            holder.itemView.setOnClickListener { startActivity(ThreadActivity.intent(this@ChatsActivity, c.key, c.number, c.name)) }
        }
    }

    // today the time, this week the day, before that the date
    private fun shortWhen(ts: Long): String {
        val then = Calendar.getInstance().apply { timeInMillis = ts * 1000 }
        val now = Calendar.getInstance()
        val date = Date(ts * 1000)
        return when {
            then[Calendar.YEAR] == now[Calendar.YEAR] && then[Calendar.DAY_OF_YEAR] == now[Calendar.DAY_OF_YEAR] -> DateFormat.getTimeFormat(this).format(date)
            now.timeInMillis - then.timeInMillis < 6 * 86_400_000L -> DateFormat.format("EEE", date).toString()
            else -> DateFormat.format("d MMM", date).toString()
        }
    }

    companion object {
        const val COLOR = 0xFF09A7CC.toInt()
    }
}
