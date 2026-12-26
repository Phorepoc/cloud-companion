// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.graphics.Color
import android.graphics.drawable.GradientDrawable
import android.os.Bundle
import android.text.Editable
import android.text.TextWatcher
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.view.inputmethod.EditorInfo
import android.widget.EditText
import android.widget.FrameLayout
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.TextView
import androidx.recyclerview.widget.LinearLayoutManager
import androidx.recyclerview.widget.RecyclerView
import com.bompotis.cloudcompanion.R
import com.bompotis.cloudcompanion.api.ApiException
import com.bompotis.cloudcompanion.api.Contact
import com.bompotis.cloudcompanion.api.ContactRules
import com.bompotis.cloudcompanion.api.Event
import com.bompotis.cloudcompanion.api.Session
import com.bompotis.cloudcompanion.api.maps
import com.bompotis.etesian.fastscroll.EtesianFastScroller
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.launch
import java.text.Collator

/**
 * Contacts, as the web app's page: the hub's address book by name under its letters, a search over names, companies,
 * numbers and addresses, and a contact's own page on a tap. A contact deleted there leaves the list with Undo offered;
 * the server is told when Undo was not taken.
 */
class ContactsActivity : Screen() {
    override val needs = listOf("contacts")
    private sealed class Row {
        class Letter(val letter: String) : Row()
        class Person(val contact: Contact) : Row()
    }

    private lateinit var header: Ui.Header
    private lateinit var search: EditText
    private lateinit var status: LinearLayout
    private lateinit var statusText: TextView
    private lateinit var retry: TextView
    private lateinit var list: RecyclerView
    private val adapter = Adapter()
    private var scroller: EtesianFastScroller? = null
    private var contacts: List<Pair<Contact, String>> = emptyList() // each with the text the search looks in
    private var rows: List<Row> = emptyList()
    private var loaded = false
    private var error = ""
    private var loading: Job? = null
    private lateinit var undoBar: LinearLayout
    private var pending: Job? = null       // a deletion waiting out its Undo
    private var going: Contact? = null     // the contact it is about

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val d = { v: Int -> Ui.dp(this, v) }
        header = Ui.Header(this, getString(R.string.contacts), COLOR)
        only(header.action(getString(R.string.new_contact)) { startActivity(ContactEditActivity.fresh(this)) }) { mayChange("contacts") }
        header.action(getString(R.string.refresh)) { load() }
        val box = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        search = Ui.field(this, getString(R.string.search_contacts)).apply {
            id = R.id.field_search
            imeOptions = EditorInfo.IME_ACTION_SEARCH
            addTextChangedListener(object : TextWatcher {
                override fun beforeTextChanged(s: CharSequence?, a: Int, b: Int, c: Int) {}
                override fun onTextChanged(s: CharSequence?, a: Int, b: Int, c: Int) {}
                override fun afterTextChanged(s: Editable?) = render()
            })
        }
        box.addView(search, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { setMargins(d(12), d(10), d(12), d(6)) })
        status = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; gravity = Gravity.CENTER_HORIZONTAL; setPadding(d(24), d(28), d(24), d(12)); visibility = View.GONE }
        statusText = Ui.text(this, 15f, Ui.SECONDARY).apply { gravity = Gravity.CENTER; setLineSpacing(0f, 1.2f) }
        retry = Ui.link(this, getString(R.string.try_again)).apply { setOnClickListener { load() } }
        status.addView(statusText)
        status.addView(retry)
        box.addView(status)
        list = RecyclerView(this).apply {
            layoutManager = LinearLayoutManager(this@ContactsActivity)
            adapter = this@ContactsActivity.adapter
            itemAnimator = null
            clipToPadding = false
        }
        // what just left the list, with the way back: over the end of the list, clear of the navigation bar as the list is
        undoBar = LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
            visibility = View.GONE
            background = GradientDrawable().apply { setColor(0xFF2B2B2B.toInt()); cornerRadius = d(8).toFloat() }
            setPadding(d(16), d(6), d(8), d(6))
        }
        undoBar.addView(Ui.text(this, 15f, Color.WHITE).apply { setText(R.string.contact_deleted) }, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
        undoBar.addView(Ui.link(this, getString(R.string.undo)).apply {
            setTextColor(0xFF8FC3FF.toInt())
            minHeight = d(40)
            gravity = Gravity.CENTER
            setPadding(d(12), 0, d(12), 0)
            setOnClickListener { pending?.cancel(); pending = null; going = null; undoBar.visibility = View.GONE; load() } // from the server: the list may have changed since
        })
        val over = FrameLayout(this)
        over.addView(list)
        over.addView(undoBar, FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT, Gravity.BOTTOM))
        box.addView(over, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f))
        page(header, box, list)
    }

    override fun onStart() {
        super.onStart()
        leaving?.let { leaving = null; leave(it) }
        if (changed) { changed = false; if (session.status == Session.Status.ONLINE) load() }
    }

    // leaving the screen: what waited for Undo is done now
    override fun onStop() {
        super.onStop()
        settle(false)
    }

    override fun onOnline() = load()

    /** [c] leaves the list at once; it is deleted on the server when Undo was not taken in time. */
    private fun leave(c: Contact) {
        settle(false)
        going = c
        contacts = contacts.filter { it.first.href != c.href }
        val d = { v: Int -> Ui.dp(this, v) }
        (undoBar.layoutParams as FrameLayout.LayoutParams).setMargins(d(12), 0, d(12), d(10) + list.paddingBottom)
        undoBar.visibility = View.VISIBLE
        render()
        pending = scope.launch { delay(UNDO_MS); pending = null; settle(true) }
    }

    /** The deletion that waits for Undo is done now. With [here] this screen says so when the server refuses; without, it outlives the screen. */
    private fun settle(here: Boolean) {
        pending?.cancel()
        pending = null
        undoBar.visibility = View.GONE
        val c = going ?: return
        going = null
        val fields = mapOf("href" to c.href, "etag" to c.etag)
        if (!here) return session.later { session.hub("contacts.delete", fields) }
        scope.launch {
            try {
                session.hub("contacts.delete", fields)
            } catch (e: CancellationException) {
                throw e
            } catch (e: ApiException) {
                // deleted on another device meanwhile: it is gone, as asked. Else it is still there: back in the list, with the reason
                load(if (ContactRules.refusal(e) == ContactRules.GONE) "" else e.message.orEmpty())
            }
        }
    }

    /** A device saved or deleted a contact: the list is fetched again. */
    override fun onEvent(event: Event) { if (event.topic == "contacts") load() }

    private fun load(because: String = "") {
        loading?.cancel()
        loading = scope.launch {
            error = because
            render()
            try {
                val list = session.hub("contacts.list").maps("contacts").map(Contact::of)
                val byName = Collator.getInstance().apply { strength = Collator.PRIMARY } // Ä beside A
                // one that waits for its Undo stays out of the list
                contacts = list.filter { it.href != going?.href }.sortedWith { a, b -> byName.compare(a.name, b.name) }.map { c ->
                    c to (listOf(c.name, c.org) + c.emails.map { it.value } + c.phones.map { it.value }).joinToString(" ").lowercase()
                }
                loaded = true
            } catch (e: CancellationException) {
                throw e
            } catch (e: ApiException) {
                error = if (Regex("not set up", RegexOption.IGNORE_CASE).containsMatchIn(e.message.orEmpty())) getString(R.string.no_hub) else e.message.orEmpty()
            }
            loading = null
            render()
        }
    }

    private fun render() {
        val q = search.text.toString().trim().lowercase()
        val shown = contacts.filter { q.isEmpty() || it.second.contains(q) }.map { it.first }
        val out = ArrayList<Row>(shown.size + 30)
        var last = ""
        for (c in shown) {
            val l = letter(c)
            if (l != last) { out += Row.Letter(l); last = l }
            out += Row.Person(c)
        }
        rows = out
        // the letters down the edge: only for a long list that is not being searched
        val fast = q.isEmpty() && shown.size > 12
        if (fast != (scroller != null)) {
            scroller?.detach()
            scroller = if (fast) EtesianFastScroller.attach(list) { pos -> rows.getOrNull(pos)?.let { if (it is Row.Letter) it.letter else letter((it as Row.Person).contact) } } else null
        }
        adapter.notifyDataSetChanged()
        header.subtitle(if (contacts.isEmpty()) "" else resources.getQuantityString(R.plurals.contact_count, contacts.size, contacts.size))
        val message = when {
            error.isNotEmpty() -> error
            loading != null && contacts.isEmpty() -> getString(R.string.loading_contacts)
            loaded && contacts.isEmpty() -> getString(R.string.no_contacts)
            contacts.isNotEmpty() && shown.isEmpty() -> getString(R.string.no_contact_matches, search.text.toString().trim())
            else -> ""
        }
        statusText.text = message
        statusText.setTextColor(if (error.isNotEmpty()) Ui.NEGATIVE else Ui.SECONDARY)
        retry.visibility = if (error.isNotEmpty()) View.VISIBLE else View.GONE
        status.visibility = if (message.isEmpty()) View.GONE else View.VISIBLE
    }

    private fun letter(c: Contact): String {
        val first = c.name.trim().ifEmpty { "#" }
        return String(Character.toChars(first.codePointAt(0))).uppercase()
    }

    private class Holder(view: View, val avatar: ImageView?, val title: TextView, val sub: TextView?) : RecyclerView.ViewHolder(view)

    private inner class Adapter : RecyclerView.Adapter<Holder>() {
        override fun getItemCount() = rows.size
        override fun getItemViewType(position: Int) = if (rows[position] is Row.Letter) 0 else 1

        override fun onCreateViewHolder(parent: ViewGroup, viewType: Int): Holder {
            val ctx = parent.context
            val d = { v: Int -> Ui.dp(ctx, v) }
            if (viewType == 0) { // a letter opens its section with a thin rule
                val row = LinearLayout(ctx).apply {
                    orientation = LinearLayout.HORIZONTAL
                    gravity = Gravity.CENTER_VERTICAL
                    setPadding(d(12), 0, d(12), 0)
                    layoutParams = RecyclerView.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, d(28))
                }
                row.addView(View(ctx).apply { setBackgroundColor(Ui.SEPARATOR) }, LinearLayout.LayoutParams(0, d(1), 1f))
                val t = Ui.text(ctx, 13f, Ui.SECONDARY, Ui.bold).apply { setPadding(d(10), 0, 0, 0) }
                row.addView(t)
                return Holder(row, null, t, null)
            }
            val col = FrameLayout(ctx).apply { layoutParams = RecyclerView.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT) }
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
            val texts = LinearLayout(ctx).apply { orientation = LinearLayout.VERTICAL; setPadding(d(11), 0, d(8), 0) }
            val title = Ui.oneLine(Ui.text(ctx, 17f, Ui.TEXT, Ui.bold))
            val sub = Ui.oneLine(Ui.text(ctx, 14f, Ui.SECONDARY))
            texts.addView(title)
            texts.addView(sub)
            row.addView(texts, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
            col.addView(row)
            return Holder(col, avatar, title, sub)
        }

        override fun onBindViewHolder(holder: Holder, position: Int) {
            when (val r = rows[position]) {
                is Row.Letter -> {
                    holder.title.text = r.letter
                    holder.title.visibility = if (scroller != null) View.GONE else View.VISIBLE // the edge already shows the letter
                }
                is Row.Person -> {
                    val c = r.contact
                    holder.avatar?.setImageDrawable(Ui.Tile.contact(c.name))
                    holder.title.text = c.name
                    val second = c.org.ifEmpty { c.emails.firstOrNull()?.value ?: c.phones.firstOrNull()?.value ?: "" }
                    holder.sub?.text = second
                    holder.sub?.visibility = if (second.isEmpty()) View.GONE else View.VISIBLE
                    holder.itemView.setOnClickListener { startActivity(ContactActivity.intent(this@ContactsActivity, c)) }
                }
            }
        }
    }

    companion object {
        const val COLOR = 0xFF007DC9.toInt()
        const val UNDO_MS = 5000L

        /** A contact deleted on its own page: it leaves the list when this screen is back. */
        var leaving: Contact? = null

        /** A contact was saved: the list is loaded again. */
        var changed = false
    }
}
