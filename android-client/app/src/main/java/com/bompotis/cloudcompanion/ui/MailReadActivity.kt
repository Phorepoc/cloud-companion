// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.content.Intent
import android.graphics.Color
import android.graphics.drawable.GradientDrawable
import android.os.Bundle
import android.text.Html
import android.text.InputType
import android.text.method.LinkMovementMethod
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.widget.EditText
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.PopupMenu
import android.widget.ScrollView
import android.widget.TextView
import android.widget.Toast
import com.bompotis.cloudcompanion.R
import com.bompotis.cloudcompanion.api.ApiException
import com.bompotis.cloudcompanion.api.MailBody
import com.bompotis.cloudcompanion.api.MailDraft
import com.bompotis.cloudcompanion.api.MailRules
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch

/**
 * A message, as the web app's reader: its plain text, or the formatted view of the HTML the server made safe (no
 * pictures, scripts, styles or anything loaded from elsewhere; a link opens in the phone's browser). Reply, Forward,
 * Mark as read or unread, Move to and Delete. Opening a message does not mark it read, as in the web app.
 */
class MailReadActivity : Screen() {
    private lateinit var problem: TextView
    private lateinit var content: LinearLayout
    private var msg: MailBody? = null
    private var formatted = false

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val d = { v: Int -> Ui.dp(this, v) }
        val header = Ui.Header(this, MailStore.current()?.name ?: getString(R.string.mail), MailActivity.COLOR)
        content = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(d(16), d(14), d(16), d(24)) }
        problem = Ui.banner(this)
        content.addView(problem)
        content.addView(Ui.text(this, 15f, Ui.SECONDARY).apply { setText(R.string.opening_message) })
        val scroll = ScrollView(this).apply { addView(content); clipToPadding = false }
        page(header, scroll)
        formatted = savedInstanceState?.getBoolean("formatted") ?: false
    }

    override fun onSaveInstanceState(outState: Bundle) {
        super.onSaveInstanceState(outState)
        outState.putBoolean("formatted", formatted)
    }

    override fun onOnline() { if (msg == null) load() }

    private fun say(message: String) {
        problem.text = message
        problem.visibility = if (message.isEmpty()) View.GONE else View.VISIBLE
    }

    private fun load() {
        val id = intent.getStringExtra("id").orEmpty()
        scope.launch {
            try {
                @Suppress("UNCHECKED_CAST")
                val m = session.hub("mail.read", mapOf("id2" to id))["mail"] as? Map<String, Any?> ?: throw ApiException(getString(R.string.message_gone))
                msg = MailBody.of(m).also { b -> MailStore.mails.firstOrNull { it.id == b.id }?.let { b.unread = it.unread } }
                show()
            } catch (e: CancellationException) {
                throw e
            } catch (e: ApiException) {
                content.removeViews(1, content.childCount - 1)
                say(e.message.orEmpty())
            }
        }
    }

    private fun show() {
        val m = msg ?: return
        val d = { v: Int -> Ui.dp(this, v) }
        content.removeViews(1, content.childCount - 1)
        say("")
        fun below(top: Int) = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { topMargin = d(top) }
        content.addView(Ui.text(this, 24f, Ui.TEXT, Ui.light).apply { text = m.subject.ifEmpty { getString(R.string.no_subject) }; setTextIsSelectable(true) })
        val from = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL; gravity = Gravity.CENTER_VERTICAL }
        from.addView(ImageView(this).apply { setImageDrawable(Ui.Tile.person(m.from.ifEmpty { "?" }, m.fromAddress)) }, LinearLayout.LayoutParams(d(43), d(43)))
        val who = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(d(11), 0, 0, 0) }
        who.addView(Ui.text(this, 16f, Ui.TEXT, Ui.bold).apply { text = m.from.ifEmpty { getString(R.string.no_sender) } })
        val line = listOfNotNull(if (m.to.isNotEmpty()) getString(R.string.mail_to, m.to.joinToString(", ")) else null, MailStore.whenLong(this, m.date).ifEmpty { null }).joinToString(" · ")
        who.addView(Ui.text(this, 13f, Ui.SECONDARY).apply { text = line })
        from.addView(who)
        content.addView(from, below(14))
        if (m.attachments) content.addView(Ui.text(this, 13f, Ui.SECONDARY).apply { setText(R.string.attachments_note) }, below(10))
        if (m.safe.isNotEmpty()) {
            val tabs = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL }
            fun tab(label: Int, on: Boolean) = Ui.text(this, 14f, if (formatted == on) Color.WHITE else Ui.TEXT).apply {
                setText(label)
                gravity = Gravity.CENTER
                minHeight = d(36)
                setPadding(d(14), 0, d(14), 0)
                background = GradientDrawable().apply { setColor(if (formatted == on) MailActivity.COLOR else 0x14000000); cornerRadius = d(8).toFloat() }
                isClickable = true
                setOnClickListener { formatted = on; show() }
            }
            tabs.addView(tab(R.string.plain_text, false))
            tabs.addView(tab(R.string.formatted_view, true), LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { marginStart = d(8) })
            content.addView(tabs, below(14))
        }
        if (m.fromHtml && !(formatted && m.safe.isNotEmpty())) content.addView(Ui.text(this, 13f, Ui.SECONDARY).apply { setText(R.string.shown_plain) }, below(10))
        val body = Ui.text(this, 16f).apply {
            id = R.id.mail_body
            setLineSpacing(0f, 1.3f)
            if (formatted && m.safe.isNotEmpty()) {
                // the server's safe HTML as text with its headings, emphasis, lists and links: nothing in it is run or fetched
                text = Html.fromHtml(m.safe.replace(Regex("<li(\\s[^>]*)?>", RegexOption.IGNORE_CASE), "$0&nbsp;"), Html.FROM_HTML_MODE_LEGACY, { null }, null).trim()
                setLinkTextColor(Ui.BLUE)
                movementMethod = LinkMovementMethod.getInstance()
                background = GradientDrawable().apply { setColor(Color.WHITE); cornerRadius = d(10).toFloat(); setStroke(d(1), Ui.SEPARATOR) }
                setPadding(d(14), d(12), d(14), d(12))
            } else {
                text = m.text
                setTextIsSelectable(true)
            }
        }
        content.addView(body, below(12))
        val actions = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        fun row() = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL }.also { actions.addView(it, below(8)) }
        fun quiet(label: CharSequence, onClick: (View) -> Unit) = Ui.text(this, 15f, MailActivity.COLOR).apply {
            text = label
            gravity = Gravity.CENTER
            minHeight = d(40)
            setPadding(d(12), 0, d(12), 0)
            background = GradientDrawable().apply { setColor(Color.TRANSPARENT); cornerRadius = d(8).toFloat(); setStroke(d(1), MailActivity.COLOR) }
            isClickable = true
            setOnClickListener(onClick)
        }
        fun cell(weight: Float = 1f, start: Int = 0) = LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, weight).apply { marginStart = d(start) }
        val first = row()
        first.addView(Ui.button(this, getString(R.string.reply)).apply { setOnClickListener { write(MailRules.reply(m, MailStore.whenLong(this@MailReadActivity, m.date), account())) } }, cell())
        first.addView(quiet(getString(R.string.forward)) { write(MailRules.forward(m, MailStore.whenLong(this, m.date), account())) }, cell(1f, 8))
        val second = row()
        second.addView(quiet(getString(if (m.unread) R.string.mark_as_read else R.string.mark_as_unread)) { toggleRead() }, cell(1.4f))
        second.addView(quiet(getString(R.string.move_to)) { moveTo(it) }, cell(1f, 8))
        second.addView(quiet(getString(R.string.delete)) { leave(MailRules.deletedLabel(MailStore.current()?.role.orEmpty()), "mail.delete", mapOf("id2" to m.id)) }, cell(1f, 8))
        content.addView(actions, below(12))
    }

    // an answer goes out through the account the message came to
    private fun account() = MailRules.accountOf(MailStore.current()?.name.orEmpty(), MailStore.accounts)

    private fun write(draft: MailDraft) {
        MailStore.draft = draft
        startActivity(Intent(this, MailWriteActivity::class.java))
    }

    private fun toggleRead() {
        val m = msg ?: return
        val toRead = m.unread
        scope.launch {
            try {
                session.hub("mail.mark", mapOf("id2" to m.id, "flag" to if (toRead) "read" else "unread"))
                m.unread = !toRead
                MailStore.mails.firstOrNull { it.id == m.id }?.unread = !toRead
                Toast.makeText(this@MailReadActivity, if (toRead) R.string.marked_read else R.string.marked_unread, Toast.LENGTH_SHORT).show()
                show()
            } catch (e: CancellationException) {
                throw e
            } catch (e: ApiException) {
                say(e.message.orEmpty())
            }
        }
    }

    private fun moveTo(anchor: View) {
        val m = msg ?: return
        val targets = MailRules.moveTargets(MailStore.current()?.role.orEmpty(), MailStore.folders)
        val menu = PopupMenu(this, anchor)
        targets.forEachIndexed { i, t -> menu.menu.add(0, i, i, t.second) }
        menu.setOnMenuItemClickListener { val t = targets[it.itemId]; leave(getString(R.string.moved_to, t.second), "mail.move", mapOf("id2" to m.id, "role" to t.first)); true }
        menu.show()
    }

    // the message leaves its folder: the list takes it out and offers Undo before the server is told
    private fun leave(label: String, op: String, fields: Map<String, Any?>) {
        val m = msg ?: return
        MailStore.leaving = MailStore.Leaving(MailStore.mails.firstOrNull { it.id == m.id } ?: m, label, op, fields)
        finish()
    }
}

/** The composer, as the web app's: who from (with a connected account), who to, the subject and the text. */
class MailWriteActivity : Screen() {
    private lateinit var problem: TextView
    private lateinit var to: EditText
    private lateinit var subject: EditText
    private lateinit var body: EditText
    private lateinit var send: TextView
    private var account = ""
    private var sending = false

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val d = { v: Int -> Ui.dp(this, v) }
        val draft = MailStore.draft
        account = savedInstanceState?.getString("account") ?: draft.account
        val header = Ui.Header(this, getString(when { draft.replyTo.isNotEmpty() -> R.string.reply; draft.body.isNotEmpty() -> R.string.forward; else -> R.string.new_mail_title }), MailActivity.COLOR)
        send = header.action(getString(R.string.send)) { send() }
        val col = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(d(16), d(12), d(16), d(24)) }
        problem = Ui.banner(this)
        col.addView(problem)
        fun label(text: Int) = col.addView(Ui.text(this, 13f, Ui.SECONDARY).apply { setText(text); setPadding(0, d(10), 0, d(4)) })
        if (MailStore.accounts.isNotEmpty()) {
            label(R.string.mail_from)
            val from = Ui.text(this, 16f).apply {
                minHeight = d(44)
                gravity = Gravity.CENTER_VERTICAL
                setPadding(d(12), 0, d(12), 0)
                background = GradientDrawable().apply { setColor(Color.WHITE); cornerRadius = d(8).toFloat(); setStroke(d(1), Ui.SEPARATOR) }
                isClickable = true
            }
            fun name(id: String) = MailStore.accounts.firstOrNull { it.id == id }?.let { "${it.name} <${it.from}>" } ?: getString(R.string.hub_address)
            from.text = name(account)
            from.setOnClickListener {
                val menu = PopupMenu(this, from)
                menu.menu.add(0, 0, 0, getString(R.string.hub_address))
                MailStore.accounts.forEachIndexed { i, a -> menu.menu.add(0, i + 1, i + 1, "${a.name} <${a.from}>") }
                menu.setOnMenuItemClickListener { account = if (it.itemId == 0) "" else MailStore.accounts[it.itemId - 1].id; from.text = name(account); true }
                menu.show()
            }
            col.addView(from)
            col.addView(Ui.text(this, 12f, Ui.SECONDARY).apply { setText(R.string.account_note); setPadding(0, d(4), 0, 0) })
        }
        label(R.string.mail_to_label)
        to = Ui.field(this, getString(R.string.to_hint), InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_EMAIL_ADDRESS).apply { id = R.id.field_to; setText(draft.to) }
        col.addView(to)
        label(R.string.subject)
        subject = Ui.field(this, "", InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_CAP_SENTENCES).apply { id = R.id.field_subject; setText(draft.subject) }
        col.addView(subject)
        label(R.string.message)
        body = Ui.field(this, "", InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_MULTI_LINE or InputType.TYPE_TEXT_FLAG_CAP_SENTENCES).apply {
            id = R.id.field_body
            // a message has lines: the helper's fields are of one line, which would run a quoted message together
            isSingleLine = false
            inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_MULTI_LINE or InputType.TYPE_TEXT_FLAG_CAP_SENTENCES
            minLines = 8
            gravity = Gravity.TOP
            setText(draft.body)
        }
        col.addView(body)
        val scroll = ScrollView(this).apply { addView(col); clipToPadding = false }
        page(header, scroll)
        // an answer starts above the quoted text; a new message with who it is to
        if (draft.to.isEmpty()) to.requestFocus() else { body.requestFocus(); body.setSelection(0) }
    }

    override fun onSaveInstanceState(outState: Bundle) {
        super.onSaveInstanceState(outState)
        outState.putString("account", account)
    }

    private fun say(message: String) {
        problem.text = message
        problem.visibility = if (message.isEmpty()) View.GONE else View.VISIBLE
    }

    private fun send() {
        if (sending) return
        val wrong = MailRules.recipientsProblem(to.text.toString())
        say(wrong)
        if (wrong.isNotEmpty()) return
        sending = true
        send.alpha = 0.5f
        val draft = MailStore.draft.copy(to = to.text.toString(), subject = subject.text.toString(), body = body.text.toString(), account = account)
        scope.launch {
            try {
                session.hub("mail.send", draft.toFrame())
                MailStore.sent = true
                Toast.makeText(this@MailWriteActivity, R.string.message_sent, Toast.LENGTH_SHORT).show()
                finish()
            } catch (e: CancellationException) {
                throw e
            } catch (e: ApiException) {
                say(e.message.orEmpty())
            }
            sending = false
            send.alpha = 1f
        }
    }
}
