// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.app.AlertDialog
import android.content.Context
import android.content.Intent
import android.graphics.Color
import android.graphics.drawable.GradientDrawable
import android.os.Bundle
import android.text.Editable
import android.text.InputType
import android.text.TextWatcher
import android.text.format.DateFormat
import android.util.TypedValue
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.widget.EditText
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.TextView
import androidx.recyclerview.widget.LinearLayoutManager
import androidx.recyclerview.widget.RecyclerView
import com.bompotis.cloudcompanion.CloudApp
import com.bompotis.cloudcompanion.R
import com.bompotis.cloudcompanion.api.ApiException
import com.bompotis.cloudcompanion.api.ChatThread
import com.bompotis.cloudcompanion.api.Event
import com.bompotis.cloudcompanion.api.News
import com.bompotis.cloudcompanion.api.str
import com.bompotis.cloudcompanion.api.SmsDevice
import com.bompotis.cloudcompanion.api.SmsMessage
import com.bompotis.etesian.toolbar.EtesianToolbar
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import java.util.Date

/**
 * One conversation, as the web app shows it: the messages oldest first with the newest in view, and a composer whose
 * message goes out through one of the owner's phones. Opened without a number it is a new message, still to be addressed.
 *
 * Opened for a chat on one of the server's connections (Matrix, XMPP and the like) it shows that chat instead, and what
 * is written goes out on that connection: its end first, older messages when the reader goes up to them, new ones when
 * the server says so (nothing is polled). Without a conversation it is a new chat, addressed as the network names people.
 * A conversation that is opened is read, on every device. A device that may only read shows it without the composer and marks nothing.
 */
class ThreadActivity : Screen() {
    override val needs get() = listOf(if (conn.isEmpty()) "sms" else "chat")
    private val mayWrite get() = mayChange(needs[0])
    private lateinit var header: Ui.Header
    private lateinit var via: TextView
    private lateinit var problem: TextView
    private lateinit var to: EditText
    private lateinit var list: RecyclerView
    private lateinit var field: EditText
    private lateinit var send: ImageView
    private lateinit var readOnly: TextView
    private val adapter = Adapter()

    private var key = ""
    private var number = ""
    private var name = ""
    private var conn = "" // a chat of this connection of the server, with [peer]; "" for text messages
    private var peer = ""
    private var service = ""
    private var thread: ChatThread? = null
    private var returning = false
    private var reading = false // older messages are on their way
    private var several = false // a group chat: more than one person writes in it, so each line says who wrote it
    private val push get() = CloudApp.get(this).push
    private val tag get() = if (conn.isEmpty()) News.SMS + ":" + key else News.chatTag(conn, peer)
    private var messages: List<SmsMessage> = emptyList()
    private var devices: List<SmsDevice> = emptyList()
    private var carriers: List<String> = emptyList() // the phones that carry this conversation
    private var sendVia = ""
    private var seen = ""
    private var convSeen = ""
    private var sending = false
    private var opened = false
    private var poll: Job? = null
    private val one = Mutex()

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val state = savedInstanceState ?: intent.extras ?: Bundle()
        key = state.getString("key", "")
        number = state.getString("number", "")
        name = state.getString("name", "")
        sendVia = state.getString("via", "")
        conn = state.getString("conn", "")
        peer = state.getString("peer", "")
        service = state.getString("service", "")
        if (conn.isNotEmpty()) thread = ChatThread(session, conn, peer)
        val d = { v: Int -> Ui.dp(this, v) }

        header = Ui.Header(this, "", ChatsActivity.COLOR)
        via = header.action("") { chooseDevice() }.apply { visibility = View.GONE }
        val box = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        fun margins() = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { setMargins(d(12), d(10), d(12), d(4)) }
        problem = Ui.banner(this)
        box.addView(problem, margins())
        // who a new conversation is with: a phone number, or an address as the chat network writes them
        val kind = conn.substringBefore(':')
        to = when {
            conn.isEmpty() -> Ui.field(this, getString(R.string.to_number), InputType.TYPE_CLASS_PHONE)
            kind == "signal" -> Ui.field(this, getString(R.string.to_signal), InputType.TYPE_CLASS_PHONE)
            else -> Ui.field(this, getString(TO[kind] ?: R.string.to_chat), InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_EMAIL_ADDRESS)
        }.apply { id = R.id.field_number }
        box.addView(to, margins())
        list = RecyclerView(this).apply {
            layoutManager = LinearLayoutManager(this@ThreadActivity).apply { stackFromEnd = true }
            adapter = this@ThreadActivity.adapter
            itemAnimator = null
            clipToPadding = false
            setPadding(d(12), d(12), d(12), d(12))
            // a chat is read from its end: going up to its first message here brings the ones before it
            addOnScrollListener(object : RecyclerView.OnScrollListener() {
                override fun onScrolled(view: RecyclerView, dx: Int, dy: Int) {
                    if (dy < 0 && (layoutManager as LinearLayoutManager).findFirstVisibleItemPosition() <= 3) older()
                }
            })
        }
        box.addView(list, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f))

        // the composer strip of the N9 Messages: the light toolbar, a dark rounded field, a grey squircle Send
        val bar = LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
            setPadding(d(8), d(6), d(8), d(6))
        }
        field = EditText(this).apply {
            id = R.id.field_message
            hint = getString(R.string.write_message)
            contentDescription = hint
            inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_MULTI_LINE or InputType.TYPE_TEXT_FLAG_CAP_SENTENCES
            maxLines = 5
            setTextSize(TypedValue.COMPLEX_UNIT_SP, 16f)
            setTextColor(Color.WHITE)
            setHintTextColor(0xFF9A9A9A.toInt())
            typeface = Ui.regular
            background = GradientDrawable().apply { setColor(0xFF222222.toInt()); cornerRadius = d(12).toFloat(); setStroke(d(1), 0x99000000.toInt()) }
            setPadding(d(12), d(9), d(12), d(9))
            addTextChangedListener(object : TextWatcher {
                override fun beforeTextChanged(s: CharSequence?, a: Int, b: Int, c: Int) {}
                override fun onTextChanged(s: CharSequence?, a: Int, b: Int, c: Int) {}
                override fun afterTextChanged(s: Editable?) = renderHead()
            })
        }
        bar.addView(field, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
        send = ImageView(this).apply {
            setImageDrawable(Ui.Tile(0xFFA6A6A8.toInt(), 0xFF6C6C6E.toInt(), glyph = "message"))
            contentDescription = getString(R.string.send)
            setOnClickListener { send() }
        }
        bar.addView(send, LinearLayout.LayoutParams(d(44), d(44)).apply { marginStart = d(8) })
        only(bar) { mayWrite }
        // in the composer's place on a device that may only read
        readOnly = Ui.text(this, 14f, Ui.TEXT).apply { setText(if (conn.isEmpty()) R.string.sms_read_only else R.string.chat_read_only); gravity = Gravity.CENTER; setPadding(d(16), d(14), d(16), d(14)) }
        only(readOnly) { session.access.known && !mayWrite }
        val foot = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; background = EtesianToolbar.barBackground(this@ThreadActivity, false); addView(bar); addView(readOnly) }
        box.addView(foot)
        page(header, box, foot, bar = true)
        renderHead()
    }

    override fun onSaveInstanceState(outState: Bundle) {
        super.onSaveInstanceState(outState)
        outState.putString("key", key)
        outState.putString("number", number)
        outState.putString("name", name)
        outState.putString("via", sendVia)
        outState.putString("conn", conn)
        outState.putString("peer", peer)
        outState.putString("service", service)
    }

    override fun onStart() {
        if (conn.isNotEmpty()) session.watch("chat", true) // before the connection is looked at: the server answers a device that follows chats
        super.onStart()
        // what is on screen needs no notification, and the one that led here has done its work
        push.news.viewing = tag
        push.notifier.clear(tag)
        if (conn.isEmpty()) {
            poll = scope.launch { while (true) { load(); delay(5000) } }
            return
        }
        // a chat: the server tells when it changes, so it is asked on coming here (the first time by onOnline) and then only on its word
        if (returning) scope.launch { load() }
        returning = true
    }

    override fun onStop() {
        poll?.cancel()
        if (conn.isNotEmpty()) session.watch("chat", false)
        if (push.news.viewing == tag) push.news.viewing = ""
        super.onStop()
    }

    /** The server is there (again): a chat may have new messages from the time it was not. */
    override fun onOnline() { if (conn.isNotEmpty()) scope.launch { load() } }

    /** A phone uploaded new messages, or this chat has a new one: the conversation is read again at once. */
    override fun onEvent(event: Event) {
        if (conn.isEmpty()) { if (event.topic == "sms") scope.launch { load() } }
        else if (event.topic == "chat" && event.kind == "new" && event.data.str("conn") == conn && event.data.str("peer") == peer) scope.launch { load() }
    }

    private suspend fun loadChat() {
        thread?.open()
        showChat()
    }

    private fun chatLines(): List<SmsMessage> {
        val lines = thread?.lines.orEmpty()
        several = lines.asSequence().filter { !it.out && it.name.isNotEmpty() }.map { it.name }.distinct().take(2).count() > 1
        return lines.map { SmsMessage(it.id, "", peer, it.out, it.body, it.ts, it.state, it.error, it.name) }
    }

    private fun showChat() = show(chatLines())

    private fun older() {
        val t = thread ?: return
        if (reading || !t.more) return
        reading = true
        scope.launch {
            try {
                val named = several
                val added = t.older()
                messages = chatLines()
                adapter.notifyItemRangeInserted(0, added) // what is in view stays where it is
                if (several != named) adapter.notifyItemRangeChanged(added, messages.size - added)
            } catch (e: CancellationException) {
                throw e
            } catch (e: ApiException) {
                say(e.message.orEmpty())
            } finally {
                reading = false
            }
        }
    }

    private suspend fun load() = one.withLock {
        try {
            if (conn.isNotEmpty()) {
                loadChat()
                say("")
                renderHead()
                return@withLock
            }
            val c = session.api { rest, creds -> rest.conversations(creds, convSeen) }
            convSeen = c.seen
            if (!c.same) {
                devices = c.devices
                c.list.firstOrNull { it.key == key && key.isNotEmpty() }?.let {
                    carriers = it.devices; if (it.name.isNotEmpty()) name = it.name; number = it.number
                    if (it.unread > 0 && mayWrite) session.api { rest, creds -> rest.smsRead(creds, key) } // read here: read everywhere
                }
            }
            // answer through a phone that carries this conversation; with none chosen yet, the first phone
            if (sendVia.isEmpty() || devices.none { it.device == sendVia }) {
                sendVia = devices.firstOrNull { it.device in carriers }?.device ?: devices.firstOrNull()?.device.orEmpty()
            }
            if (key.isNotEmpty()) {
                val t = session.api { rest, creds -> rest.thread(creds, key, seen) }
                seen = t.seen
                if (!t.same) show(t.messages)
            }
            say("")
        } catch (e: CancellationException) {
            throw e
        } catch (e: ApiException) {
            say(e.message.orEmpty())
        }
        renderHead()
    }

    // the newest message in view: on opening the conversation, and when one arrives while the reader is at the end
    private fun show(next: List<SmsMessage>) {
        val lm = list.layoutManager as LinearLayoutManager
        val atEnd = !opened || messages.isEmpty() || lm.findLastVisibleItemPosition() >= messages.size - 1
        messages = next
        adapter.notifyDataSetChanged()
        if (atEnd && next.isNotEmpty()) list.scrollToPosition(next.size - 1)
        opened = true
    }

    private fun say(message: String) {
        problem.text = message
        problem.visibility = if (message.isEmpty()) View.GONE else View.VISIBLE
    }

    private fun deviceName(id: String) = devices.firstOrNull { it.device == id }?.name?.ifEmpty { null } ?: getString(R.string.a_phone)

    private fun renderHead() {
        if (conn.isNotEmpty()) {
            header.title.text = name.ifEmpty { peer.ifEmpty { getString(R.string.new_message_title) } }
            header.subtitle(service)
            via.visibility = View.GONE
            to.visibility = if (peer.isEmpty()) View.VISIBLE else View.GONE
            val ready = field.text.isNotBlank() && !sending
            send.alpha = if (ready) 1f else 0.55f
            send.isEnabled = ready
            return
        }
        header.title.text = name.ifEmpty { number.ifEmpty { getString(R.string.new_message_title) } }
        val through = when {
            devices.isEmpty() -> getString(R.string.text_messages)
            else -> getString(R.string.sent_through, deviceName(sendVia))
        }
        header.subtitle(if (name.isNotEmpty()) "$number · $through" else through)
        // several phones: which one sends is chosen here, not in the composer
        via.visibility = if (mayWrite && devices.size > 1) View.VISIBLE else View.GONE
        via.text = deviceName(sendVia)
        to.visibility = if (key.isEmpty()) View.VISIBLE else View.GONE
        val ready = field.text.isNotBlank() && sendVia.isNotEmpty() && !sending
        send.alpha = if (ready) 1f else 0.55f
        send.isEnabled = ready
    }

    private fun chooseDevice() {
        val names = devices.map { it.name.ifEmpty { it.device } }.toTypedArray()
        AlertDialog.Builder(this).setTitle(R.string.send_through)
            .setSingleChoiceItems(names, devices.indexOfFirst { it.device == sendVia }) { dialog, i -> sendVia = devices[i].device; renderHead(); dialog.dismiss() }.show()
    }

    private fun send() {
        if (sending) return // a second tap while the first is on its way sends once
        if (conn.isNotEmpty()) return sendChat()
        val target = if (key.isNotEmpty()) number else to.text.toString().trim()
        if (target.isEmpty()) return say(getString(R.string.enter_number))
        val body = field.text.toString()
        sending = true
        renderHead()
        scope.launch {
            try {
                val filed = session.api { rest, c -> rest.sendSms(c, sendVia, target, body) }
                field.setText("")
                if (key.isEmpty()) { key = filed; number = target; seen = ""; convSeen = "" } // the conversation the server filed it under
                opened = false
                sending = false
                load()
            } catch (e: CancellationException) {
                throw e
            } catch (e: ApiException) {
                say(e.message.orEmpty())
            } finally {
                sending = false
                renderHead()
            }
        }
    }

    private fun sendChat() {
        val t = thread ?: return
        val body = field.text.toString()
        if (t.peer.isEmpty()) return startChat(t, body)
        // in a conversation the message shows at once, and says how it fares
        field.setText("")
        say("")
        scope.launch {
            val work = launch(start = CoroutineStart.UNDISPATCHED) { t.send(body) } // it is among the lines when this returns
            opened = false
            showChat()
            work.join()
            showChat()
        }
    }

    // the first message of a new chat: only when the network took it is there a conversation
    private fun startChat(t: ChatThread, body: String) {
        val target = to.text.toString().trim()
        if (target.isEmpty()) return say(getString(R.string.enter_address))
        sending = true
        renderHead()
        scope.launch {
            try {
                t.send(body, target)
                field.setText("")
                peer = t.peer
                push.news.viewing = tag
                say("")
                opened = false
                showChat()
            } catch (e: CancellationException) {
                throw e
            } catch (e: ApiException) {
                say(e.message.orEmpty())
            } finally {
                sending = false
                renderHead()
            }
        }
    }

    private fun again(id: Long) {
        val t = thread ?: return
        scope.launch {
            val work = launch(start = CoroutineStart.UNDISPATCHED) { t.again(id) }
            showChat()
            work.join()
            showChat()
        }
    }

    private fun statusText(m: SmsMessage) = when (m.status) {
        "queued" -> getString(R.string.status_queued)
        "sending" -> getString(R.string.status_sending)
        "sent" -> getString(R.string.status_sent)
        "delivered" -> getString(R.string.status_delivered)
        "failed" -> getString(R.string.status_failed) + (if (m.error.isEmpty()) "" else " (${m.error})") + if (conn.isEmpty()) "" else ". " + getString(R.string.try_again_tap)
        else -> m.status
    }

    private fun stamp(m: SmsMessage): String {
        val date = Date(m.ts * 1000)
        val text = DateFormat.format("d MMM", date).toString() + ", " + DateFormat.getTimeFormat(this).format(date)
        val timed = if (!m.out && several && m.from.isNotEmpty()) m.from + " · " + text else text
        return if (devices.size > 1) timed + " · " + deviceName(m.device) else timed
    }

    private class Holder(val row: LinearLayout, val bubble: LinearLayout, val body: TextView, val stamp: TextView, val state: TextView) : RecyclerView.ViewHolder(row)

    private inner class Adapter : RecyclerView.Adapter<Holder>() {
        override fun getItemCount() = messages.size
        override fun getItemViewType(position: Int) = if (messages[position].out) 1 else 0

        override fun onCreateViewHolder(parent: ViewGroup, viewType: Int): Holder {
            val ctx = parent.context
            val d = { v: Int -> Ui.dp(ctx, v) }
            val out = viewType == 1
            val row = LinearLayout(ctx).apply {
                orientation = LinearLayout.VERTICAL
                gravity = if (out) Gravity.END else Gravity.START
                layoutParams = RecyclerView.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { bottomMargin = d(8) }
                setPadding(if (out) d(56) else 0, 0, if (out) 0 else d(56), 0)
            }
            val r = d(12).toFloat()
            val bubble = LinearLayout(ctx).apply {
                orientation = LinearLayout.VERTICAL
                setPadding(d(11), d(7), d(11), d(7))
                // the corner at the sender's side is square
                background = GradientDrawable().apply {
                    setColor(if (out) 0xFF268CE1.toInt() else Color.WHITE)
                    cornerRadii = if (out) floatArrayOf(r, r, r, r, 0f, 0f, r, r) else floatArrayOf(r, r, r, r, r, r, 0f, 0f)
                    if (!out) setStroke(d(1), Ui.SEPARATOR)
                }
            }
            val body = Ui.text(ctx, 16f, if (out) Color.WHITE else Ui.TEXT).apply { setLineSpacing(0f, 1.15f); setTextIsSelectable(true) }
            val stamp = Ui.text(ctx, 12f, if (out) 0xBFFFFFFF.toInt() else Ui.SECONDARY)
            bubble.addView(body)
            bubble.addView(stamp)
            row.addView(bubble, LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT))
            val state = Ui.text(ctx, 12f, Ui.SECONDARY).apply { visibility = if (out) View.VISIBLE else View.GONE; gravity = Gravity.END }
            row.addView(state, LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT))
            return Holder(row, bubble, body, stamp, state)
        }

        override fun onBindViewHolder(holder: Holder, position: Int) {
            val m = messages[position]
            holder.body.text = m.body
            holder.stamp.text = stamp(m)
            if (m.out) {
                holder.state.text = statusText(m)
                holder.state.visibility = if (m.status.isEmpty()) View.GONE else View.VISIBLE
                holder.state.setTextColor(if (m.status == "failed") Ui.NEGATIVE else Ui.SECONDARY)
                // a chat message that was not sent is tried again from where it says so
                val retry = conn.isNotEmpty() && m.status == "failed" && mayWrite
                holder.state.setOnClickListener(if (retry) View.OnClickListener { again(m.id) } else null)
                holder.state.isClickable = retry
                holder.state.minHeight = if (retry) Ui.dp(this@ThreadActivity, 32) else 0
            }
        }
    }

    companion object {
        // how each kind of network writes who a message is for (docs/messaging.md)
        private val TO = mapOf("matrix" to R.string.to_matrix, "xmpp" to R.string.to_xmpp, "irc" to R.string.to_irc, "telegram" to R.string.to_telegram,
            "nctalk" to R.string.to_nctalk, "sipsvc" to R.string.to_sipsvc)

        fun intent(ctx: Context, key: String, number: String, name: String): Intent =
            Intent(ctx, ThreadActivity::class.java).putExtra("key", key).putExtra("number", number).putExtra("name", name)

        /** A chat on one of the server's connections; [service] is that connection's name ("Matrix"). Without a [peer], a new one. */
        fun chat(ctx: Context, conn: String, peer: String, name: String, service: String): Intent =
            Intent(ctx, ThreadActivity::class.java).putExtra("conn", conn).putExtra("peer", peer).putExtra("name", name).putExtra("service", service)
    }
}
