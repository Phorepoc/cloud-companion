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
import android.app.AlertDialog
import android.graphics.Color
import android.graphics.drawable.GradientDrawable
import com.bompotis.cloudcompanion.api.ChatList
import com.bompotis.cloudcompanion.api.Event
import com.bompotis.cloudcompanion.api.Talk
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import java.util.Calendar
import java.util.Date

/**
 * Chats, as the web app's page: the text messages (SMS) of the owner's phones, one conversation per number, newest
 * first. The list is fetched again when the server says a phone brought new messages, and every few seconds while the
 * page is in view (the server answers "the same" when nothing changed).
 *
 * With a chat network connected to the server (Matrix, XMPP, Signal and the like), its conversations are in the same
 * list: each row then names its network and counts what is unread. Those are asked for when the server says one
 * changed, never by the clock.
 */
class ChatsActivity : Screen() {
    override val needs = listOf("sms", "chat")
    private lateinit var header: Ui.Header
    private lateinit var search: EditText
    private lateinit var note: TextView
    private lateinit var problem: TextView
    private lateinit var all: ChatList
    private val adapter = Adapter()
    private var shown: List<Talk> = emptyList()
    private var poll: Job? = null
    private var returning = false

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val d = { v: Int -> Ui.dp(this, v) }
        all = ChatList(session)
        header = Ui.Header(this, getString(R.string.chats), COLOR)
        only(header.action(getString(R.string.new_message)) { newMessage() }) { mayChange("sms") || mayChange("chat") }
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
        session.watch("chat", true) // before the connection is looked at: the server answers a device that follows chats
        super.onStart()
        poll = scope.launch { while (true) { loadTexts(); delay(5000) } }
        // back on this screen: what changed meanwhile was not told to it (the first time, onOnline asks)
        if (returning) scope.launch { loadChats() }
        returning = true
    }

    override fun onStop() {
        poll?.cancel()
        session.watch("chat", false)
        super.onStop()
    }

    /** The server is there (again): the chats may have changed while it was not. */
    override fun onOnline() { scope.launch { loadChats() } }

    /**
     * A phone uploaded new messages, a chat has a new one, or a conversation was read elsewhere: look now. For text
     * messages that is ahead of the next check; for chats it is the only time they are asked for.
     */
    override fun onEvent(event: Event) {
        when (event.topic) {
            "sms" -> scope.launch { loadTexts() }
            "chat" -> scope.launch { loadChats() }
        }
    }

    override fun onAccess() { scope.launch { loadTexts(); loadChats() } }

    private suspend fun loadTexts() { all.loadTexts(); render() }

    private suspend fun loadChats() { all.loadChats(); render() }

    // "New": a text message, as ever; with chat networks connected, first where it goes
    private fun newMessage() {
        val text = ThreadActivity.intent(this, "", "", "")
        val texts = mayChange("sms")
        val conns = if (mayChange("chat")) all.conns else emptyList()
        if (conns.isEmpty()) return if (texts) startActivity(text) else android.widget.Toast.makeText(this, R.string.no_chat_network, android.widget.Toast.LENGTH_SHORT).show()
        val names = (if (texts) listOf(getString(R.string.text_message)) else emptyList()) + conns.map { it.label }
        AlertDialog.Builder(this).setTitle(R.string.new_message_title).setItems(names.toTypedArray()) { _, i ->
            val c = conns.getOrNull(if (texts) i - 1 else i)
            startActivity(if (c == null) text else ThreadActivity.chat(this, c.conn, "", "", c.label))
        }.show()
    }

    private fun render() {
        val texts = all.textsError
        val message = when {
            texts != null -> texts.message.orEmpty()
            else -> all.chatsError?.message.orEmpty()
        }
        problem.text = message
        problem.visibility = if (message.isEmpty()) View.GONE else View.VISIBLE
        val count = all.texts.size + all.chats.size
        search.visibility = if (count > 4 || search.text.isNotEmpty()) View.VISIBLE else View.GONE
        shown = all.rows(search.text.toString())
        adapter.notifyDataSetChanged()
        val phones = all.devices.joinToString(", ") { it.name.ifEmpty { getString(R.string.a_phone) } }
        header.subtitle(when {
            all.devices.isEmpty() && !all.networks -> getString(R.string.chats_subtitle)
            else -> listOf(resources.getQuantityString(R.plurals.conversation_count, count, count), phones).filter { it.isNotEmpty() }.joinToString(" · ")
        })
        val text = when {
            !session.access.opens("sms") -> if (count == 0) getString(R.string.no_chats_yet) else ""
            all.networks -> if (count == 0 && (all.loaded || texts != null)) getString(R.string.no_chats_yet) else ""
            all.loaded && all.devices.isEmpty() -> getString(R.string.no_sms_devices)
            all.loaded && all.texts.isEmpty() -> getString(R.string.no_conversations)
            else -> ""
        }
        note.text = text
        note.visibility = if (text.isEmpty()) View.GONE else View.VISIBLE
    }

    private class Holder(view: View, val avatar: ImageView, val title: TextView, val time: TextView, val sub: TextView, val count: TextView, val network: TextView,
                         val failed: TextView) : RecyclerView.ViewHolder(view)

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
            // the design's count bubble for list rows (HdCountBubble, large): a pill in the accent's fill, the number in white
            val count = Ui.text(ctx, 13f, Color.WHITE, Ui.bold).apply {
                gravity = Gravity.CENTER
                minWidth = d(27)
                minHeight = d(27)
                includeFontPadding = false
                setPadding(d(7), 0, d(7), 0)
                background = GradientDrawable().apply { setColor(UNREAD); cornerRadius = d(14).toFloat() }
            }
            val middle = LinearLayout(ctx).apply { orientation = LinearLayout.HORIZONTAL; gravity = Gravity.CENTER_VERTICAL }
            middle.addView(sub, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
            middle.addView(count, LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { marginStart = d(8) })
            val network = Ui.oneLine(Ui.text(ctx, 12f, Ui.SECONDARY))
            val failed = Ui.text(ctx, 12f, Ui.NEGATIVE).apply { setText(R.string.not_sent) }
            texts.addView(top)
            texts.addView(middle)
            texts.addView(network)
            texts.addView(failed)
            row.addView(texts, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
            col.addView(row)
            col.addView(Ui.separator(ctx))
            return Holder(col, avatar, title, time, sub, count, network, failed)
        }

        override fun onBindViewHolder(holder: Holder, position: Int) {
            val t = shown[position]
            val sms = t.sms
            // a line of a group chat is named "Bob (Team)": the initials are the person's
            holder.avatar.setImageDrawable(if (sms != null) Ui.Tile.person(sms.name, sms.number) else Ui.Tile.person(t.title.substringBefore(" (").ifEmpty { t.title }, ""))
            holder.title.text = t.title
            holder.time.text = shortWhen(t.ts)
            holder.sub.text = (if (t.lastOut) getString(R.string.you_prefix) else "") + t.last
            holder.failed.visibility = if (t.failed) View.VISIBLE else View.GONE
            // with a chat network in the list, a row says where it is from and how much of it is unread
            val unread = if (all.networks) t.unread else 0
            holder.count.visibility = if (unread > 0) View.VISIBLE else View.GONE
            holder.count.text = if (unread > 999) "999+" else unread.toString()
            holder.count.contentDescription = resources.getQuantityString(R.plurals.unread_count, unread, unread)
            holder.network.visibility = if (all.networks) View.VISIBLE else View.GONE
            holder.network.text = t.network.ifEmpty { getString(R.string.text_message) }
            holder.network.setTextColor(if (unread > 0) UNREAD else Ui.SECONDARY)
            holder.itemView.setOnClickListener {
                val c = t.chat
                startActivity(if (sms != null) ThreadActivity.intent(this@ChatsActivity, sms.key, sms.number, sms.name)
                    else ThreadActivity.chat(this@ChatsActivity, c!!.conn, c.peer, c.name, c.label))
            }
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
        /** The section's colour as the design fills with it behind white text: the count of what is unread. */
        const val UNREAD = 0xFF007DA1.toInt()
    }
}
