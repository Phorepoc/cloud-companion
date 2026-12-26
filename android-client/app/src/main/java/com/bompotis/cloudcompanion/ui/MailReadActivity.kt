// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.content.ActivityNotFoundException
import android.content.ContentValues
import android.content.Context
import android.content.Intent
import android.graphics.BitmapFactory
import android.graphics.Color
import android.graphics.drawable.BitmapDrawable
import android.graphics.drawable.ColorDrawable
import android.graphics.drawable.Drawable
import android.graphics.drawable.GradientDrawable
import android.net.Uri
import android.os.Bundle
import android.provider.MediaStore
import android.text.Html
import android.text.InputType
import android.util.Base64
import android.text.method.LinkMovementMethod
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.webkit.MimeTypeMap
import android.widget.EditText
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.PopupMenu
import android.widget.ScrollView
import android.widget.TextView
import android.widget.Toast
import androidx.core.content.FileProvider
import com.bompotis.cloudcompanion.R
import com.bompotis.cloudcompanion.api.Access
import com.bompotis.cloudcompanion.api.ApiException
import com.bompotis.cloudcompanion.api.MailBody
import com.bompotis.cloudcompanion.api.MailDraft
import com.bompotis.cloudcompanion.api.MailFile
import com.bompotis.cloudcompanion.api.MailRules
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.File

/**
 * A message, as the web app's reader: its plain text, or the formatted view of the HTML the server made safe (no
 * pictures, scripts, styles or anything loaded from elsewhere; a link opens in the phone's browser). Reply, Forward,
 * Mark as read or unread, Move to and Delete. Opening a message does not mark it read, as in the web app.
 */
class MailReadActivity : Screen() {
    override val needs = listOf("mail")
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

    private var rendered: CharSequence? = null   // the formatted view with its pictures, once they were asked for
    private var picturing = false
    private var busy = false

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
                rendered = null
                show()
            } catch (e: CancellationException) {
                throw e
            } catch (e: ApiException) {
                content.removeViews(1, content.childCount - 1)
                say(e.message.orEmpty())
            }
        }
    }

    override fun onAccess() = show()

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
        val canFiles = "mailfiles" in session.features
        if (m.attachments && !canFiles) content.addView(Ui.text(this, 13f, Ui.SECONDARY).apply { setText(R.string.attachments_note) }, below(10))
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
        // pictures: never there unless asked for, for this message, this once; the server gets them, this phone loads nothing
        if (formatted && m.safe.isNotEmpty() && m.pictures > 0 && "mailpics" in session.features) {
            if (!m.picturesIn) {
                val row = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL; gravity = Gravity.CENTER_VERTICAL }
                row.addView(Ui.text(this, 13f, Ui.SECONDARY).apply { text = if (picturing) getString(R.string.getting_pictures) else MailRules.picturesNote(m.pictures) },
                    LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
                if (!picturing) row.addView(quiet(this, getString(R.string.show_pictures)) { showPictures() },
                    LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { marginStart = d(8) })
                content.addView(row, below(10))
            } else if (m.picturesLeft > 0) {
                content.addView(Ui.text(this, 13f, Ui.SECONDARY).apply { text = MailRules.leftOutNote(m.picturesLeft) }, below(10))
            }
        }
        val body = Ui.text(this, 16f).apply {
            id = R.id.mail_body
            setLineSpacing(0f, 1.3f)
            if (formatted && m.safe.isNotEmpty()) {
                // the server's safe HTML as text with its headings, emphasis, lists and links: nothing in it is run or fetched
                text = rendered ?: formattedText(m, 0)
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
        if (canFiles && m.files.isNotEmpty()) {
            val files = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
            for (f in m.files) {
                // a file of a kind that runs or installs something is only saved, never handed to another app from here
                val open = if (MailRules.onlySaved(f.name)) null else Triple(getString(R.string.open_file), getString(R.string.open_named, f.name)) { _: View -> open(f) }
                files.addView(fileRow(this, f, listOfNotNull(open, Triple(getString(R.string.save), getString(R.string.save_named, f.name)) { _: View -> save(f) })))
            }
            content.addView(files, below(14))
        }
        if (!mayChange("mail")) return
        val actions = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        fun row() = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL }.also { actions.addView(it, below(8)) }
        fun quiet(label: CharSequence, onClick: (View) -> Unit) = quiet(this, label, onClick)
        fun cell(weight: Float = 1f, start: Int = 0) = LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, weight).apply { marginStart = d(start) }
        val first = row()
        first.addView(Ui.button(this, getString(R.string.reply)).apply { setOnClickListener { write(MailRules.reply(m, MailStore.whenLong(this@MailReadActivity, m.date), account())) } }, cell())
        first.addView(quiet(getString(R.string.forward)) { write(MailRules.forward(m, MailStore.whenLong(this, m.date), account(), "mailfiles" in session.features)) }, cell(1f, 8))
        val second = row()
        second.addView(quiet(getString(if (m.unread) R.string.mark_as_read else R.string.mark_as_unread)) { toggleRead() }, cell(1.4f))
        second.addView(quiet(getString(R.string.move_to)) { moveTo(it) }, cell(1f, 8))
        second.addView(quiet(getString(R.string.delete)) { leave(MailRules.deletedLabel(MailStore.current()?.role.orEmpty()), "mail.delete", mapOf("id2" to m.id)) }, cell(1f, 8))
        content.addView(actions, below(12))
    }

    /**
     * The safe HTML as text with its headings, emphasis, lists and links. A picture is drawn only when it is carried in the
     * text itself (the server put it there when asked); anything else an img names is not fetched and leaves nothing.
     */
    private fun formattedText(m: MailBody, width: Int): CharSequence {
        val density = resources.displayMetrics.density
        val pictures = Html.ImageGetter { src -> (if (m.picturesIn && width > 0) picture(src.orEmpty(), width, density) else null) ?: ColorDrawable(Color.TRANSPARENT).apply { setBounds(0, 0, 0, 0) } }
        return Html.fromHtml(m.safe.replace(Regex("<li(\\s[^>]*)?>", RegexOption.IGNORE_CASE), "$0&nbsp;"), Html.FROM_HTML_MODE_LEGACY, pictures, null).trim()
    }

    private fun picture(src: String, width: Int, density: Float): Drawable? {
        val head = Regex("^data:image/(png|jpeg|gif|webp);base64,").find(src) ?: return null
        val bytes = try { Base64.decode(src.substring(head.value.length), Base64.DEFAULT) } catch (e: IllegalArgumentException) { return null }
        // its size first: a picture of many million points is not opened, a large one is opened smaller
        val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
        BitmapFactory.decodeByteArray(bytes, 0, bytes.size, bounds)
        if (bounds.outWidth <= 0 || bounds.outHeight <= 0 || bounds.outWidth.toLong() * bounds.outHeight > MAX_POINTS) return null
        var sample = 1
        while (bounds.outWidth / sample > width * 2 || bounds.outHeight / sample > 8192) sample *= 2
        val bitmap = BitmapFactory.decodeByteArray(bytes, 0, bytes.size, BitmapFactory.Options().apply { inSampleSize = sample }) ?: return null
        val w = minOf(width.toFloat(), bounds.outWidth * density)
        return BitmapDrawable(resources, bitmap).apply { setBounds(0, 0, w.toInt().coerceAtLeast(1), (w * bounds.outHeight / bounds.outWidth).toInt().coerceAtLeast(1)) }
    }

    // the pictures of this message, this once: opened again, they are not there
    private fun showPictures() {
        val m = msg ?: return
        if (picturing) return
        picturing = true
        show()
        val width = content.width - content.paddingLeft - content.paddingRight - 2 * Ui.dp(this, 14)
        scope.launch {
            try {
                @Suppress("UNCHECKED_CAST")
                val r = session.hub("mail.read", mapOf("id2" to m.id, "pics" to true))["mail"] as? Map<String, Any?> ?: throw ApiException(getString(R.string.message_gone))
                val with = MailBody.of(r).also { it.unread = m.unread }
                rendered = withContext(Dispatchers.Default) { formattedText(with, width) }
                msg = with
            } catch (e: CancellationException) {
                throw e
            } catch (e: ApiException) {
                say(e.message.orEmpty())
            } finally {
                picturing = false
            }
            show()
        }
    }

    private fun working(what: String, failed: Int, block: suspend () -> Unit) {
        if (busy) return
        busy = true
        say("")
        Toast.makeText(this, what, Toast.LENGTH_SHORT).show()
        scope.launch {
            try { block() } catch (e: CancellationException) { throw e } catch (e: ApiException) { say(e.message.orEmpty()) } catch (e: Exception) { say(getString(failed)) }
            finally { busy = false }
        }
    }

    // into this app's own cache, and from there to the app that opens its kind; the kind is told by the name's ending alone
    private fun open(f: MailFile) {
        val m = msg ?: return
        if (MailRules.onlySaved(f.name)) return
        working(getString(R.string.opening, f.name), R.string.open_failed) {
            val dir = File(cacheDir, "open").apply { mkdirs(); listFiles()?.forEach { it.delete() } }
            val file = File(dir, f.name.replace('/', '_'))
            session.api { rest, c -> rest.mailFile(c, m.id, f.id) { stream, _ -> file.outputStream().use { stream.copyTo(it) } } }
            val uri = FileProvider.getUriForFile(this, "$packageName.files", file)
            val type = MimeTypeMap.getSingleton().getMimeTypeFromExtension(MailRules.ending(f.name)) ?: "application/octet-stream"
            try { startActivity(Intent(Intent.ACTION_VIEW).setDataAndType(uri, type).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)) }
            catch (x: ActivityNotFoundException) { say(getString(R.string.no_app_for_file)) }
        }
    }

    private fun save(f: MailFile) {
        val m = msg ?: return
        working(getString(R.string.downloading, f.name), R.string.download_failed) {
            session.api { rest, c ->
                val values = ContentValues().apply { put(MediaStore.Downloads.DISPLAY_NAME, f.name); put(MediaStore.Downloads.IS_PENDING, 1) }
                val uri = contentResolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values) ?: throw ApiException(getString(R.string.download_failed))
                try {
                    rest.mailFile(c, m.id, f.id) { stream, _ -> contentResolver.openOutputStream(uri)!!.use { stream.copyTo(it) } }
                    contentResolver.update(uri, ContentValues().apply { put(MediaStore.Downloads.IS_PENDING, 0) }, null, null)
                } catch (x: Exception) {
                    contentResolver.delete(uri, null, null) // half a file is not kept
                    throw x
                }
            }
            Toast.makeText(this, getString(R.string.saved_on_phone, f.name), Toast.LENGTH_LONG).show()
        }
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

    private companion object {
        const val MAX_POINTS = 40_000_000L
    }
}

/** The composer, as the web app's: who from (with a connected account), who to, the subject and the text. */
class MailWriteActivity : Screen() {
    override val needs = listOf("mail")
    override val level = Access.CHANGE
    private lateinit var problem: TextView
    private lateinit var to: EditText
    private lateinit var subject: EditText
    private lateinit var body: EditText
    private lateinit var send: TextView
    private var account = ""
    private var sending = false
    private var attaching = false
    private var filesBox: LinearLayout? = null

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
        // files go with the message only through a server that takes them
        if ("mailfiles" in session.features) {
            filesBox = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
            col.addView(filesBox, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { topMargin = d(12) })
            col.addView(quiet(this, getString(R.string.attach_files)) { pick() }, LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { topMargin = d(10) })
            showFiles()
        }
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

    private fun showFiles() {
        val box = filesBox ?: return
        box.removeAllViews()
        for (f in MailStore.draft.files) box.addView(fileRow(this, f, listOf(Triple(getString(R.string.remove), getString(R.string.remove_named, f.name)) { _: View ->
            MailStore.draft = MailStore.draft.copy(files = MailStore.draft.files - f)
            showFiles()
        })))
    }

    private fun pick() {
        if (attaching || sending) return
        try { startActivityForResult(Intent(Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("*/*").putExtra(Intent.EXTRA_ALLOW_MULTIPLE, true), PICK) }
        catch (e: ActivityNotFoundException) { say(getString(R.string.no_file_picker)) }
    }

    @Deprecated("Deprecated in Java")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        super.onActivityResult(requestCode, resultCode, data)
        if (requestCode != PICK || resultCode != RESULT_OK || data == null) return
        val uris: List<Uri> = data.clipData?.let { c -> (0 until c.itemCount).map { c.getItemAt(it).uri } } ?: listOfNotNull(data.data)
        if (uris.isEmpty() || attaching) return
        attaching = true
        send.alpha = 0.5f
        say("")
        val telling = Toast.makeText(this, resources.getQuantityString(R.plurals.uploading, uris.size, uris.size), Toast.LENGTH_SHORT).also { it.show() }
        scope.launch {
            try {
                val files = withContext(Dispatchers.IO) { uris.map { FilesActivity.uploadOf(this@MailWriteActivity, it) } }
                val held = session.api { rest, c -> rest.mailUpload(c, files) }
                MailStore.draft = MailStore.draft.copy(files = MailStore.draft.files + held)
                showFiles()
            } catch (e: CancellationException) {
                throw e
            } catch (e: ApiException) {
                say(e.message.orEmpty())
            } catch (e: Exception) {
                say(getString(R.string.upload_failed))
            }
            telling.cancel()
            attaching = false
            send.alpha = 1f
        }
    }

    private fun send() {
        if (sending || attaching) return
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

    private companion object {
        const val PICK = 8
    }
}

/** An outlined action in the Mail colour. */
private fun quiet(ctx: Context, label: CharSequence, onClick: (View) -> Unit): TextView = Ui.text(ctx, 15f, MailActivity.COLOR).apply {
    text = label
    gravity = Gravity.CENTER
    minHeight = Ui.dp(ctx, 40)
    setPadding(Ui.dp(ctx, 12), 0, Ui.dp(ctx, 12), 0)
    background = GradientDrawable().apply { setColor(Color.TRANSPARENT); cornerRadius = Ui.dp(ctx, 8).toFloat(); setStroke(Ui.dp(ctx, 1), MailActivity.COLOR) }
    isClickable = true
    setOnClickListener(onClick)
}

/** A file of a message: its name and size under a line, and what can be done with it (label, what it says to a screen reader, action). */
private fun fileRow(ctx: Context, f: MailFile, actions: List<Triple<String, String, (View) -> Unit>>): View {
    val d = { v: Int -> Ui.dp(ctx, v) }
    val wrap = ViewGroup.LayoutParams.WRAP_CONTENT
    val all = LinearLayout(ctx).apply { orientation = LinearLayout.VERTICAL }
    all.addView(View(ctx).apply { setBackgroundColor(Ui.SEPARATOR) }, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, d(1)))
    val row = LinearLayout(ctx).apply { orientation = LinearLayout.HORIZONTAL; gravity = Gravity.CENTER_VERTICAL; setPadding(0, d(8), 0, d(8)) }
    val col = LinearLayout(ctx).apply { orientation = LinearLayout.VERTICAL }
    col.addView(Ui.text(ctx, 16f).apply { text = f.name })
    col.addView(Ui.text(ctx, 13f, Ui.SECONDARY).apply { text = MailRules.size(f.size) })
    row.addView(col, LinearLayout.LayoutParams(0, wrap, 1f))
    for ((label, says, onClick) in actions) row.addView(quiet(ctx, label, onClick).apply { contentDescription = says }, LinearLayout.LayoutParams(wrap, wrap).apply { marginStart = d(8) })
    all.addView(row)
    return all
}
