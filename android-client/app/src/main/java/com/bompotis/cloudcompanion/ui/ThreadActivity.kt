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
import com.bompotis.cloudcompanion.api.Event
import com.bompotis.cloudcompanion.api.News
import com.bompotis.cloudcompanion.api.bool
import com.bompotis.cloudcompanion.api.long
import com.bompotis.cloudcompanion.api.maps
import com.bompotis.cloudcompanion.api.str
import com.bompotis.cloudcompanion.api.SmsDevice
import com.bompotis.cloudcompanion.api.SmsMessage
import com.bompotis.etesian.toolbar.EtesianToolbar
import kotlinx.coroutines.CancellationException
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
 * Opened from a notification about a chat on one of the server's connections (Matrix, XMPP and the like) it shows that
 * chat instead, and the answer goes out on that connection. A conversation that is opened is read, on every device.
 */
class ThreadActivity : Screen() {
    private lateinit var header: Ui.Header
    private lateinit var via: TextView
    private lateinit var problem: TextView
    private lateinit var to: EditText
    private lateinit var list: RecyclerView
    private lateinit var field: EditText
    private lateinit var send: ImageView
    private val adapter = Adapter()

    private var key = ""
    private var number = ""
    private var name = ""
    private var conn = "" // a chat of this connection of the server, with [peer]; "" for text messages
    private var peer = ""
    private var service = ""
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
        val d = { v: Int -> Ui.dp(this, v) }

        header = Ui.Header(this, "", ChatsActivity.COLOR)
        via = header.action("") { chooseDevice() }.apply { visibility = View.GONE }
        val box = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        fun margins() = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { setMargins(d(12), d(10), d(12), d(4)) }
        problem = Ui.banner(this)
        box.addView(problem, margins())
        to = Ui.field(this, getString(R.string.to_number), InputType.TYPE_CLASS_PHONE).apply { id = R.id.field_number }
        box.addView(to, margins())
        list = RecyclerView(this).apply {
            layoutManager = LinearLayoutManager(this@ThreadActivity).apply { stackFromEnd = true }
            adapter = this@ThreadActivity.adapter
            itemAnimator = null
            clipToPadding = false
            setPadding(d(12), d(12), d(12), d(12))
        }
        box.addView(list, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f))

        // the composer strip of the N9 Messages: the light toolbar, a dark rounded field, a grey squircle Send
        val bar = LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
            background = EtesianToolbar.barBackground(this@ThreadActivity, false)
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
        box.addView(bar)
        page(header, box, bar)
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
        super.onStart()
        // what is on screen needs no notification, and the one that led here has done its work
        push.news.viewing = tag
        push.notifier.clear(tag)
        poll = scope.launch { while (true) { load(); delay(5000) } }
    }

    override fun onStop() {
        poll?.cancel()
        if (push.news.viewing == tag) push.news.viewing = ""
        super.onStop()
    }

    /** A phone uploaded new messages, or a chat has a new one: the conversation is read again at once. */
    override fun onEvent(event: Event) { if (event.topic == (if (conn.isEmpty()) "sms" else "chat")) scope.launch { load() } }

    private suspend fun loadChat() {
        val ms = session.chat("thread", mapOf("conn" to conn, "peer" to peer, "after" to 0, "limit" to 500)).maps("messages")
        val next = ms.map { SmsMessage(it.long("seq"), "", peer, it.str("dir") == "out", it.str("body"), it.long("ts"), "", "") }
        if (next.size != messages.size || next.lastOrNull()?.id != messages.lastOrNull()?.id) show(next)
        if (ms.any { it.bool("unread") }) session.chat("read", mapOf("conn" to conn, "peer" to peer))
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
                    if (it.unread > 0) session.api { rest, creds -> rest.smsRead(creds, key) } // read here: read everywhere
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
            say(if (e.status == 403) getString(R.string.chats_owner_only) else e.message.orEmpty())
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
            header.title.text = name.ifEmpty { peer }
            header.subtitle(service)
            via.visibility = View.GONE
            to.visibility = View.GONE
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
        via.visibility = if (devices.size > 1) View.VISIBLE else View.GONE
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
        val body = field.text.toString()
        sending = true
        renderHead()
        scope.launch {
            try {
                session.chat("send", mapOf("conn" to conn, "peer" to peer, "body" to body))
                field.setText("")
                opened = false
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

    private fun statusText(m: SmsMessage) = when (m.status) {
        "queued" -> getString(R.string.status_queued)
        "sent" -> getString(R.string.status_sent)
        "delivered" -> getString(R.string.status_delivered)
        "failed" -> getString(R.string.status_failed) + if (m.error.isEmpty()) "" else " (${m.error})"
        else -> m.status
    }

    private fun stamp(m: SmsMessage): String {
        val date = Date(m.ts * 1000)
        val text = DateFormat.format("d MMM", date).toString() + ", " + DateFormat.getTimeFormat(this).format(date)
        return if (devices.size > 1) text + " · " + deviceName(m.device) else text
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
            val state = Ui.text(ctx, 12f, Ui.SECONDARY).apply { visibility = if (out) View.VISIBLE else View.GONE }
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
            }
        }
    }

    companion object {
        fun intent(ctx: Context, key: String, number: String, name: String): Intent =
            Intent(ctx, ThreadActivity::class.java).putExtra("key", key).putExtra("number", number).putExtra("name", name)

        /** A chat on one of the server's connections; [service] is that connection's name ("Matrix"). */
        fun chat(ctx: Context, conn: String, peer: String, name: String, service: String): Intent =
            Intent(ctx, ThreadActivity::class.java).putExtra("conn", conn).putExtra("peer", peer).putExtra("name", name).putExtra("service", service)
    }
}
