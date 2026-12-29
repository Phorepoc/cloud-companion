// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.graphics.Color
import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Bundle
import android.text.InputType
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
import com.bompotis.cloudcompanion.api.Access
import com.bompotis.cloudcompanion.api.ApiException
import com.bompotis.cloudcompanion.api.Cbor
import com.bompotis.cloudcompanion.api.Contact
import com.bompotis.cloudcompanion.api.ContactRules
import com.bompotis.cloudcompanion.api.Labeled
import com.bompotis.cloudcompanion.api.maps
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.launch

private fun Intent.put(c: Contact): Intent = putExtra("contact", Cbor.encode(c.raw))
private fun Intent.contact(): Contact? = getByteArrayExtra("contact")?.let { Contact.of(Cbor.decodeMap(it)) }

/** One contact, as the web app shows it: the big squircle, the name in light type, Call and Email, then the details. */
class ContactActivity : Screen() {
    override val needs = listOf("contacts")
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val c = intent.contact() ?: return finish()
        val name = c.name
        val org = c.org
        val note = c.note
        val phones = c.phones
        val emails = c.emails
        val d = { v: Int -> Ui.dp(this, v) }

        val body = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(0, 0, 0, d(24)) }
        val hero = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; gravity = Gravity.CENTER_HORIZONTAL; setPadding(d(16), d(24), d(16), d(12)) }
        hero.addView(ImageView(this).apply { setImageDrawable(Ui.Tile.hero(name)) }, LinearLayout.LayoutParams(d(148), d(148)))
        hero.addView(Ui.text(this, 34f, Ui.TEXT, Ui.light).apply { text = name; gravity = Gravity.CENTER; setPadding(0, d(14), 0, 0) })
        if (org.isNotEmpty()) hero.addView(Ui.text(this, 16f, Ui.SECONDARY).apply { text = org; gravity = Gravity.CENTER })
        val acts = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL; gravity = Gravity.CENTER; setPadding(0, d(16), 0, 0) }
        fun act(label: Int, look: Ui.Look, uri: String, action: String) = acts.addView(Ui.button(this, getString(label), look).apply { setOnClickListener { open(action, uri) } },
            LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { setMargins(d(5), 0, d(5), 0) })
        phones.firstOrNull()?.let { act(R.string.call, Ui.Look.GREEN, "tel:" + it.value, Intent.ACTION_DIAL) }
        emails.firstOrNull()?.let { act(R.string.email, Ui.Look.BLUE, "mailto:" + it.value, Intent.ACTION_SENDTO) }
        if (acts.childCount > 0) hero.addView(acts)
        body.addView(hero)

        fun section(title: Int) = body.addView(Ui.text(this, 14f, Ui.BLUE).apply { setText(title); setPadding(d(16), d(18), d(16), d(6)) })
        fun fact(value: String, type: String, uri: String?, action: String) {
            val row = LinearLayout(this).apply {
                orientation = LinearLayout.VERTICAL
                setPadding(d(16), d(10), d(16), d(10))
                setBackgroundResource(R.drawable.row_bg)
                if (uri != null) setOnClickListener { open(action, uri) }
            }
            row.addView(Ui.text(this, 16f, Ui.TEXT, Ui.bold).apply { text = value })
            if (type.isNotEmpty()) row.addView(Ui.text(this, 14f, Ui.SECONDARY).apply { text = type })
            body.addView(row)
            body.addView(Ui.separator(this))
        }
        if (phones.isNotEmpty()) { section(R.string.phone); phones.forEach { fact(it.value, typeName(it.type), "tel:" + it.value, Intent.ACTION_DIAL) } }
        if (emails.isNotEmpty()) { section(R.string.email); emails.forEach { fact(it.value, typeName(it.type), "mailto:" + it.value, Intent.ACTION_SENDTO) } }
        if (note.isNotEmpty()) { section(R.string.note); fact(note, "", null, "") }

        val scroll = ScrollView(this).apply { addView(body); clipToPadding = false }
        val header = Ui.Header(this, getString(R.string.contact), ContactsActivity.COLOR)
        only(header.action(getString(R.string.edit)) { startActivity(ContactEditActivity.intent(this, c)); finish() }) { mayChange("contacts") }
        // it leaves the list at once; the list offers Undo before the server is told
        only(header.action(getString(R.string.delete)) { ContactsActivity.leaving = c; finish() }) { mayChange("contacts") }
        page(header, scroll)
    }

    private fun typeName(t: String) = typeName(this, t)

    private fun open(action: String, uri: String) {
        try { startActivity(Intent(action, Uri.parse(uri))) } catch (e: ActivityNotFoundException) { Toast.makeText(this, R.string.no_app_for_that, Toast.LENGTH_SHORT).show() }
    }

    companion object {
        fun intent(ctx: Context, c: Contact): Intent = Intent(ctx, ContactActivity::class.java).put(c)

        fun typeName(ctx: Context, t: String): String = when (t) {
            "cell" -> ctx.getString(R.string.type_mobile)
            "home" -> ctx.getString(R.string.type_home)
            "work" -> ctx.getString(R.string.type_work)
            "other" -> ctx.getString(R.string.type_other)
            else -> t
        }
    }
}

/**
 * The form of a new contact or of one being changed, with the web app's fields and checks. A contact that another device
 * changed or deleted meanwhile is never written over unasked: the edit stays in the form, and the person chooses.
 */
class ContactEditActivity : Screen() {
    override val needs = listOf("contacts")
    override val level = Access.CHANGE
    /** A number or an address being edited: its field, and the label picked for it. */
    private class Line(val was: Labeled, val field: EditText, var type: String)

    private var old: Contact? = null
    private lateinit var given: EditText
    private lateinit var family: EditText
    private lateinit var org: EditText
    private lateinit var note: EditText
    private lateinit var phoneBox: LinearLayout
    private lateinit var emailBox: LinearLayout
    private lateinit var problem: TextView
    private lateinit var save: TextView
    private lateinit var choiceBox: LinearLayout
    private lateinit var choiceText: TextView
    private lateinit var mine: TextView
    private lateinit var theirs: TextView
    // what stands between the edit and its save: nothing (""), or the contact was changed (ContactRules.CONFLICT) or
    // deleted (ContactRules.GONE) on another device
    private var choice = ""
    private val phones = ArrayList<Line>()
    private val emails = ArrayList<Line>()
    private var saving = false

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val d = { v: Int -> Ui.dp(this, v) }
        // the contact the edit started from; after "changed on another device", the newer one the person chose to go on from
        old = savedInstanceState?.getByteArray("old")?.let { Contact.of(Cbor.decodeMap(it)) } ?: intent.contact()
        // the form as it was when the phone was turned, or the contact's own
        val form = savedInstanceState?.getByteArray("form")?.let { ContactRules.form(Contact.of(Cbor.decodeMap(it))) } ?: ContactRules.form(old)
        val header = Ui.Header(this, getString(if (old == null) R.string.new_contact_title else R.string.edit_contact), ContactsActivity.COLOR)
        val col = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(d(16), d(12), d(16), d(24)) }
        fun label(text: Int) = col.addView(Ui.text(this, 13f, Ui.SECONDARY).apply { setText(text); setPadding(0, d(12), 0, d(4)) })
        val names = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_PERSON_NAME or InputType.TYPE_TEXT_FLAG_CAP_WORDS
        label(R.string.first_name)
        given = Ui.field(this, getString(R.string.first_name), names).apply { id = R.id.field_given; setText(form.given) }
        col.addView(given)
        label(R.string.last_name)
        family = Ui.field(this, getString(R.string.last_name), names).apply { id = R.id.field_family; setText(form.family) }
        col.addView(family)
        label(R.string.company)
        org = Ui.field(this, getString(R.string.company), InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_CAP_WORDS).apply { id = R.id.field_org; setText(form.org) }
        col.addView(org)

        label(R.string.phone)
        phoneBox = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        col.addView(phoneBox)
        col.addView(Ui.link(this, getString(R.string.add_phone)).apply { setOnClickListener { line(phoneBox, phones, Labeled(ContactRules.NEW_PHONE, ""), true) } })
        label(R.string.email)
        emailBox = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        col.addView(emailBox)
        lines(form)
        col.addView(Ui.link(this, getString(R.string.add_email)).apply { setOnClickListener { line(emailBox, emails, Labeled(ContactRules.NEW_EMAIL, ""), true) } })

        label(R.string.note)
        note = Ui.field(this, getString(R.string.note), InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_MULTI_LINE or InputType.TYPE_TEXT_FLAG_CAP_SENTENCES).apply {
            id = R.id.field_notes
            isSingleLine = false
            minLines = 3
            gravity = Gravity.TOP
            setText(form.note)
        }
        col.addView(note)
        problem = Ui.banner(this).apply { id = R.id.form_problem }
        col.addView(problem, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { topMargin = d(14) })
        save = Ui.button(this, getString(R.string.save)).apply { setOnClickListener { save() } }
        col.addView(save, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { topMargin = d(16) })
        // in place of Save when the contact was changed or deleted on another device: what happened, and the two ways on
        choiceBox = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; visibility = View.GONE }
        choiceText = Ui.banner(this).apply { id = R.id.form_choice; visibility = View.VISIBLE }
        choiceBox.addView(choiceText)
        mine = Ui.button(this, "").apply { setOnClickListener { keepMine() } }
        choiceBox.addView(mine, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { topMargin = d(12) })
        theirs = Ui.button(this, "", Ui.Look.GREY).apply { setOnClickListener { takeTheirs() } }
        choiceBox.addView(theirs, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { topMargin = d(10) })
        col.addView(choiceBox, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { topMargin = d(16) })
        val scroll = ScrollView(this).apply { addView(col); clipToPadding = false }
        page(header, scroll)
        savedInstanceState?.getString("choice").orEmpty().let { if (it.isNotEmpty()) offer(it) }
    }

    /** The form's numbers and addresses, one line each. */
    private fun lines(form: ContactRules.Form) {
        phoneBox.removeAllViews()
        phones.clear()
        form.phones.forEach { line(phoneBox, phones, it, false) }
        emailBox.removeAllViews()
        emails.clear()
        form.emails.forEach { line(emailBox, emails, it, false) }
    }

    /** One number or address: its field, and beside it the label, picked from a menu. */
    private fun line(box: LinearLayout, lines: ArrayList<Line>, entry: Labeled, focus: Boolean) {
        val d = { v: Int -> Ui.dp(this, v) }
        val phone = lines === phones
        val n = lines.size + 1
        val field = Ui.field(this, getString(if (phone) R.string.phone_n else R.string.email_n, n),
            if (phone) InputType.TYPE_CLASS_PHONE else InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_EMAIL_ADDRESS).apply {
            isSaveEnabled = false // the lines are put back from the saved form, not by their place in the page
            setText(entry.value)
        }
        val l = Line(entry, field, entry.type)
        val type = Ui.text(this, 16f).apply {
            background = Ui.Box(context, Color.WHITE, stroke = 0xFFBDBDBD.toInt())
            setPadding(d(12), d(10), d(12), d(10))
            gravity = Gravity.CENTER_VERTICAL
            isClickable = true
            isFocusable = true
        }
        fun show() {
            type.text = if (l.type.isEmpty()) getString(R.string.type_none) else ContactActivity.typeName(this, l.type)
            type.contentDescription = getString(if (phone) R.string.phone_type_n else R.string.email_type_n, n, type.text)
        }
        type.setOnClickListener {
            val options = ContactRules.types(if (phone) ContactRules.PHONE_TYPES else ContactRules.EMAIL_TYPES, l.type)
            val menu = PopupMenu(this, type)
            options.forEachIndexed { i, t -> menu.menu.add(0, i, i, ContactActivity.typeName(this, t)) }
            menu.setOnMenuItemClickListener { l.type = options[it.itemId]; show(); true }
            menu.show()
        }
        show()
        val row = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL }
        row.addView(field, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
        row.addView(type, LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.MATCH_PARENT).apply { marginStart = d(8) })
        box.addView(row, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { bottomMargin = d(8) })
        lines += l
        if (focus) field.requestFocus()
    }

    private fun form() = ContactRules.Form(given.text.toString(), family.text.toString(), org.text.toString(), note.text.toString(),
        phones.map { it.was.copy(type = it.type, value = it.field.text.toString()) }, emails.map { it.was.copy(type = it.type, value = it.field.text.toString()) })

    override fun onSaveInstanceState(outState: Bundle) {
        super.onSaveInstanceState(outState)
        // every line, the empty ones too: they are on the screen
        val f = form()
        fun all(list: List<Labeled>) = list.map { it.raw + mapOf("type" to it.type, "value" to it.value) }
        outState.putByteArray("form", Cbor.encode(mapOf("given" to f.given, "family" to f.family, "org" to f.org, "note" to f.note, "phones" to all(f.phones), "emails" to all(f.emails))))
        old?.let { outState.putByteArray("old", Cbor.encode(it.raw)) }
        outState.putString("choice", choice)
    }

    private fun say(message: String) {
        problem.text = message
        problem.visibility = if (message.isEmpty()) View.GONE else View.VISIBLE
    }

    private fun save() = work(true) { send(old) }

    /** Runs a save or one of the two ways on, one at a time; a refusal for a change made on another device opens the choice. */
    private fun work(saves: Boolean, block: suspend () -> Unit) {
        if (saving) return
        if (saves && ContactRules.name(form()).isEmpty()) return say(getString(R.string.contact_needs_name))
        saving = true
        listOf(save, mine, theirs).forEach { it.alpha = 0.5f }
        say("")
        scope.launch {
            try {
                block()
            } catch (x: CancellationException) {
                throw x
            } catch (x: ApiException) {
                val kind = ContactRules.refusal(x)
                if (kind.isEmpty()) say(x.message.orEmpty()) else {
                    ContactsActivity.changed = true // the list shows what the other device did
                    offer(kind)
                }
            }
            saving = false
            listOf(save, mine, theirs).forEach { it.alpha = 1f }
        }
    }

    /** Saves the form over [base] (a new contact without one) and leaves. */
    private suspend fun send(base: Contact?) {
        session.hub("contacts.save", mapOf("contact" to ContactRules.frame(base, form())))
        ContactsActivity.changed = true
        Toast.makeText(this, if (base == null) R.string.contact_added else R.string.contact_saved, Toast.LENGTH_SHORT).show()
        finish()
    }

    /** The contact as the server has it now; null when it was deleted. */
    private suspend fun newest(): Contact? = ContactRules.newest(session.hub("contacts.list").maps("contacts").map(Contact::of), old?.href.orEmpty())

    /** The edit was not saved because of what another device did ([kind]): says so, and offers the two ways on in place of Save. */
    private fun offer(kind: String) {
        choice = kind
        val gone = kind == ContactRules.GONE
        choiceText.setText(if (gone) R.string.contact_deleted_elsewhere else R.string.contact_changed_elsewhere)
        mine.setText(if (gone) R.string.add_again else R.string.save_mine)
        theirs.setText(if (gone) R.string.leave_deleted else R.string.use_newer)
        choiceBox.visibility = View.VISIBLE
        save.visibility = View.GONE
    }

    private fun settled() {
        choice = ""
        choiceBox.visibility = View.GONE
        save.visibility = View.VISIBLE
    }

    // "Save mine over it": the form's fields on top of the contact as it is now, which keeps its version and what it has
    // besides. "Add it again", of a deleted one: a new contact from the form.
    private fun keepMine() = work(true) {
        if (choice == ContactRules.GONE) return@work send(null)
        val now = newest() ?: return@work offer(ContactRules.GONE)
        old = now
        send(now)
    }

    // "Use the newer version": the form shows the contact as it is now, and Save is back. "Leave it deleted": nothing to save.
    private fun takeTheirs() {
        if (choice == ContactRules.GONE) {
            if (saving) return
            ContactsActivity.changed = true
            return finish()
        }
        work(false) {
            val now = newest() ?: return@work offer(ContactRules.GONE)
            old = now
            val f = ContactRules.form(now)
            given.setText(f.given)
            family.setText(f.family)
            org.setText(f.org)
            note.setText(f.note)
            lines(f)
            settled()
            Toast.makeText(this, R.string.newer_shown, Toast.LENGTH_SHORT).show()
        }
    }

    companion object {
        fun fresh(ctx: Context): Intent = Intent(ctx, ContactEditActivity::class.java)
        fun intent(ctx: Context, c: Contact): Intent = Intent(ctx, ContactEditActivity::class.java).put(c)
    }
}
