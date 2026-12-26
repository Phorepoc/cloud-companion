// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.content.Context
import android.content.Intent
import android.graphics.Color
import android.graphics.drawable.GradientDrawable
import android.os.Bundle
import android.text.InputType
import android.text.SpannableStringBuilder
import android.text.Spanned
import android.text.format.DateFormat
import android.text.style.ForegroundColorSpan
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.view.inputmethod.EditorInfo
import android.view.inputmethod.InputMethodManager
import android.widget.EditText
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.PopupMenu
import android.widget.TextView
import androidx.recyclerview.widget.LinearLayoutManager
import androidx.recyclerview.widget.RecyclerView
import com.bompotis.cloudcompanion.R
import com.bompotis.cloudcompanion.api.ApiException
import com.bompotis.cloudcompanion.api.MailAccount
import com.bompotis.cloudcompanion.api.MailDraft
import com.bompotis.cloudcompanion.api.MailFolder
import com.bompotis.cloudcompanion.api.MailItem
import com.bompotis.cloudcompanion.api.MailRules
import com.bompotis.cloudcompanion.api.int
import com.bompotis.cloudcompanion.api.maps
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import java.util.Date

/** What the Mail screens share: the folders and accounts as last loaded, the message being written, and a message that is leaving its folder. */
object MailStore {
    var folders: List<MailFolder> = emptyList()
    var accounts: List<MailAccount> = emptyList()
    var folder = ""                       // the folder shown, by id
    var mails: List<MailItem> = emptyList()
    var draft = MailDraft()
    var sent = false                      // a message went out: the list is loaded again

    /** A message moved or deleted in the reader: it leaves the list at once, and the server is told when Undo was not taken. */
    class Leaving(val item: MailItem, val label: String, val op: String, val fields: Map<String, Any?>)
    var leaving: Leaving? = null

    fun current(): MailFolder? = folders.firstOrNull { it.id == folder }

    /** The time of a message today, its day otherwise. */
    fun whenShort(ctx: Context, iso: String): String {
        val t = try { Instant.parse(iso) } catch (e: Exception) { return "" }
        val date = Date(t.toEpochMilli())
        return if (t.atZone(ZoneId.systemDefault()).toLocalDate() == LocalDate.now()) DateFormat.getTimeFormat(ctx).format(date) else DateFormat.format("d MMM", date).toString()
    }

    fun whenLong(ctx: Context, iso: String): String {
        val t = try { Instant.parse(iso) } catch (e: Exception) { return "" }
        return Date(t.toEpochMilli()).let { DateFormat.getMediumDateFormat(ctx).format(it) + ", " + DateFormat.getTimeFormat(ctx).format(it) }
    }
}

/**
 * Mail, as the web app's page: the folders of the owner's mail, a folder's messages (a page at a time, or what a search
 * finds in it), and from a message its reader. A message moved or deleted there leaves the list with Undo offered.
 */
class MailActivity : Screen() {
    override val needs = listOf("mail")
    private lateinit var header: Ui.Header
    private lateinit var problem: TextView
    private lateinit var note: TextView
    private lateinit var search: EditText
    private lateinit var clear: TextView
    private lateinit var list: RecyclerView
    private lateinit var undoBar: LinearLayout
    private lateinit var undoText: TextView
    private val adapter = Adapter()
    private var total = 0
    private var searched = ""
    private var loading: Job? = null
    private var loaded = false
    private var pending: Job? = null       // a move or delete waiting out its Undo
    private var undo: (() -> Unit)? = null
    private var act: (suspend () -> Unit)? = null

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val d = { v: Int -> Ui.dp(this, v) }
        header = Ui.Header(this, getString(R.string.mail), COLOR)
        lateinit var foldersButton: TextView
        foldersButton = header.action(getString(R.string.folders)) { folders(foldersButton) }
        only(header.action(getString(R.string.write)) { MailStore.draft = MailDraft(); startActivity(Intent(this, MailWriteActivity::class.java)) }) { mayChange("mail") }
        val box = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        val bar = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL; gravity = Gravity.CENTER_VERTICAL; setPadding(d(12), d(8), d(12), d(8)) }
        search = Ui.field(this, getString(R.string.search_folder), InputType.TYPE_CLASS_TEXT).apply {
            id = R.id.field_search
            imeOptions = EditorInfo.IME_ACTION_SEARCH
            maxLines = 1
            setOnEditorActionListener { _, action, _ -> if (action == EditorInfo.IME_ACTION_SEARCH) { find(text.toString()); true } else false }
        }
        bar.addView(search, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
        clear = Ui.link(this, getString(R.string.clear_search)).apply { visibility = View.GONE; setPadding(d(12), 0, d(4), 0); setOnClickListener { search.setText(""); find("") } }
        bar.addView(clear)
        box.addView(bar)
        fun margins() = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { setMargins(d(12), d(2), d(12), d(6)) }
        problem = Ui.banner(this)
        box.addView(problem, margins())
        note = Ui.banner(this, error = false)
        box.addView(note, margins())
        list = RecyclerView(this).apply {
            layoutManager = LinearLayoutManager(this@MailActivity)
            adapter = this@MailActivity.adapter
            itemAnimator = null
            clipToPadding = false
        }
        box.addView(list, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f))
        // what just left the list, with the way back
        undoBar = LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
            visibility = View.GONE
            background = GradientDrawable().apply { setColor(0xFF2B2B2B.toInt()); cornerRadius = d(8).toFloat() }
            setPadding(d(16), d(6), d(8), d(6))
        }
        undoText = Ui.text(this, 15f, Color.WHITE)
        undoBar.addView(undoText, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
        undoBar.addView(Ui.link(this, getString(R.string.undo)).apply {
            setTextColor(0xFF8FC3FF.toInt())
            minHeight = d(40)
            gravity = Gravity.CENTER
            setPadding(d(12), 0, d(12), 0)
            setOnClickListener { pending?.cancel(); pending = null; act = null; undo?.invoke(); undo = null; undoBar.visibility = View.GONE }
        })
        box.addView(undoBar, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { setMargins(d(12), d(6), d(12), d(10)) })
        page(header, box, undoBar)
        render()
    }

    override fun onStart() {
        super.onStart()
        MailStore.leaving?.let { MailStore.leaving = null; leave(it) }
        if (MailStore.sent) { MailStore.sent = false; refresh() }
        render()
    }

    // leaving the screen: what waited for Undo is done now
    override fun onStop() {
        super.onStop()
        settle()
    }

    override fun onOnline() { if (!loaded) refresh() }

    private fun say(message: String) {
        problem.text = message
        problem.visibility = if (message.isEmpty()) View.GONE else View.VISIBLE
    }

    private fun folders(anchor: View) {
        val menu = PopupMenu(this, anchor)
        val list = MailRules.ordered(MailStore.folders)
        list.forEachIndexed { i, f -> menu.menu.add(0, i, i, MailRules.label(f)) }
        menu.menu.add(0, -1, list.size, R.string.refresh)
        menu.setOnMenuItemClickListener {
            if (it.itemId < 0) refresh() else if (list[it.itemId].id != MailStore.folder) {
                settle()
                MailStore.folder = list[it.itemId].id
                MailStore.mails = emptyList()
                searched = ""
                search.setText("")
                load(true)
            }
            true
        }
        menu.show()
    }

    private fun find(words: String) {
        searched = words.trim()
        getSystemService(InputMethodManager::class.java).hideSoftInputFromWindow(search.windowToken, 0)
        search.clearFocus()
        load(true)
    }

    /** The folders and accounts again, then the folder's first page. */
    private fun refresh() {
        scope.launch {
            try {
                MailStore.folders = session.hub("mail.folders").maps("folders").map(MailFolder::of)
                MailStore.accounts = try { session.hub("mail.accounts").maps("accounts").map(MailAccount::of) } catch (e: ApiException) { emptyList() }
                if (MailStore.current() == null) MailStore.folder = MailRules.first(MailStore.folders)?.id.orEmpty()
                loaded = true
                say("")
                if (MailStore.folder.isNotEmpty()) load(true) else render()
            } catch (e: CancellationException) {
                throw e
            } catch (e: ApiException) {
                say(if (Regex("not set up", RegexOption.IGNORE_CASE).containsMatchIn(e.message.orEmpty())) getString(R.string.no_hub) else e.message.orEmpty())
                render()
            }
        }
    }

    private fun load(reset: Boolean) {
        val folder = MailStore.folder
        if (folder.isEmpty() || (!reset && loading?.isActive == true)) return // "Show older" while the list loads again: the place would be wrong
        loading?.cancel()
        val words = searched
        loading = scope.launch {
            render()
            try {
                val fields = mutableMapOf<String, Any?>("folder" to folder, "pos" to if (reset) 0 else MailStore.mails.size)
                if (words.isNotEmpty()) fields["search"] = words
                val r = session.hub("mail.list", fields)
                val got = r.maps("mails").map(MailItem::of)
                MailStore.mails = if (reset) got else MailStore.mails + got
                if (reset) list.scrollToPosition(0) // a folder, a search or a refresh starts at its newest
                total = r.int("total").let { if (it > 0) it else MailStore.mails.size }
                say("")
            } catch (e: CancellationException) {
                throw e
            } catch (e: ApiException) {
                say(e.message.orEmpty())
            }
            loading = null
            render()
        }
    }

    private fun render() {
        val f = MailStore.current()
        header.title.text = f?.name ?: getString(R.string.mail)
        header.subtitle(when {
            f == null -> ""
            searched.isNotEmpty() -> resources.getQuantityString(R.plurals.found_count, total, total)
            else -> MailRules.summary(f, total)
        })
        clear.visibility = if (searched.isNotEmpty()) View.VISIBLE else View.GONE
        val busy = loading?.isActive == true
        note.text = getString(when { busy -> R.string.loading_mail; searched.isNotEmpty() -> R.string.nothing_found; else -> R.string.no_messages })
        note.visibility = if (MailStore.mails.isEmpty() && f != null && problem.visibility != View.VISIBLE) View.VISIBLE else View.GONE
        adapter.notifyDataSetChanged()
    }

    // ---- a message that leaves the list ----

    private fun leave(l: MailStore.Leaving) {
        settle()
        val at = MailStore.mails.indexOfFirst { it.id == l.item.id }
        val from = MailStore.folder
        MailStore.mails = MailStore.mails.filter { it.id != l.item.id }
        undoText.text = l.label
        undoBar.visibility = View.VISIBLE
        // back where it was, if that folder is still the one shown
        undo = { if (MailStore.folder == from && MailStore.mails.none { it.id == l.item.id }) { MailStore.mails = MailStore.mails.toMutableList().apply { add(at.coerceIn(0, size), l.item) }; render() } }
        act = {
            try {
                session.hub(l.op, l.fields)
                MailStore.folders = session.hub("mail.folders").maps("folders").map(MailFolder::of)
                total = (total - 1).coerceAtLeast(MailStore.mails.size)
                render()
            } catch (e: ApiException) {
                say(e.message.orEmpty())
                load(true)
            }
        }
        pending = scope.launch { delay(UNDO_MS); pending = null; settle() }
    }

    /** What waits for Undo is done now. */
    private fun settle() {
        pending?.cancel()
        pending = null
        undo = null
        undoBar.visibility = View.GONE
        val a = act ?: return
        act = null
        session.later { a() } // it outlives this screen
    }

    private class Holder(val row: Ui.Row?, view: View) : RecyclerView.ViewHolder(view) {
        var clip: ImageView? = null
    }

    private inner class Adapter : RecyclerView.Adapter<Holder>() {
        private val more get() = MailStore.mails.isNotEmpty() && MailStore.mails.size < total
        override fun getItemCount() = MailStore.mails.size + if (more) 1 else 0
        override fun getItemViewType(position: Int) = if (position < MailStore.mails.size) 0 else 1

        override fun onCreateViewHolder(parent: ViewGroup, viewType: Int): Holder {
            val ctx = parent.context
            if (viewType == 1) {
                val b = Ui.link(ctx, getString(R.string.show_older)).apply {
                    gravity = Gravity.CENTER
                    minHeight = Ui.dp(ctx, 56)
                    layoutParams = RecyclerView.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT)
                    setOnClickListener { load(false) }
                }
                return Holder(null, b)
            }
            val row = Ui.Row(ctx)
            row.sub.maxLines = 2
            return Holder(row, row.view).apply {
                clip = ImageView(ctx).apply { setImageDrawable(Icons.drawable("attach", Ui.SECONDARY)); contentDescription = getString(R.string.has_attachments) }
                row.line.addView(clip, LinearLayout.LayoutParams(Ui.dp(ctx, 18), Ui.dp(ctx, 18)).apply { marginStart = Ui.dp(ctx, 6) })
            }
        }

        override fun onBindViewHolder(holder: Holder, position: Int) {
            val row = holder.row ?: return
            val m = MailStore.mails[position]
            val from = m.from.ifEmpty { getString(R.string.no_sender) }
            row.picture.setImageDrawable(Ui.Tile.person(from, m.fromAddress))
            val lines = SpannableStringBuilder(m.subject.ifEmpty { getString(R.string.no_subject) })
            lines.setSpan(ForegroundColorSpan(if (m.unread) Ui.TEXT else 0xFF4A4A4A.toInt()), 0, lines.length, Spanned.SPAN_EXCLUSIVE_EXCLUSIVE)
            if (m.preview.isNotEmpty()) lines.append("\n").append(m.preview)
            row.set(from, lines, MailStore.whenShort(this@MailActivity, m.date))
            row.title.typeface = if (m.unread) Ui.bold else Ui.regular
            row.note.setTextColor(if (m.unread) COLOR else Ui.SECONDARY)
            row.note.typeface = if (m.unread) Ui.bold else Ui.regular
            row.line.contentDescription = if (m.unread) getString(R.string.unread_message, from, m.subject) else null
            holder.clip?.visibility = if (m.attachments) View.VISIBLE else View.GONE
            row.line.setOnClickListener { startActivity(Intent(this@MailActivity, MailReadActivity::class.java).putExtra("id", m.id)) }
        }
    }

    companion object {
        const val COLOR = 0xFF0067BC.toInt()
        const val UNDO_MS = 5000L
    }
}
