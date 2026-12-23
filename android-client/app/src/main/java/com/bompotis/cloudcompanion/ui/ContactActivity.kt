// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.net.Uri
import android.os.Bundle
import android.view.Gravity
import android.view.ViewGroup
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.Toast
import com.bompotis.cloudcompanion.R
import com.bompotis.cloudcompanion.api.Contact
import com.bompotis.cloudcompanion.api.Labeled

/** One contact, as the web app shows it: the big squircle, the name in light type, Call and Email, then the details. */
class ContactActivity : Screen() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val name = intent.getStringExtra("name") ?: return finish()
        val org = intent.getStringExtra("org").orEmpty()
        val note = intent.getStringExtra("note").orEmpty()
        fun labeled(k: String) = intent.getStringArrayExtra(k).orEmpty().toList().chunked(2).map { Labeled(it[0], it[1]) }
        val phones = labeled("phones")
        val emails = labeled("emails")
        val d = { v: Int -> Ui.dp(this, v) }

        val body = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(0, 0, 0, d(24)) }
        val hero = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; gravity = Gravity.CENTER_HORIZONTAL; setPadding(d(16), d(24), d(16), d(12)) }
        hero.addView(ImageView(this).apply { setImageDrawable(Ui.Tile.hero(name)) }, LinearLayout.LayoutParams(d(148), d(148)))
        hero.addView(Ui.text(this, 34f, Ui.TEXT, Ui.light).apply { text = name; gravity = Gravity.CENTER; setPadding(0, d(14), 0, 0) })
        if (org.isNotEmpty()) hero.addView(Ui.text(this, 16f, Ui.SECONDARY).apply { text = org; gravity = Gravity.CENTER })
        val acts = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL; gravity = Gravity.CENTER; setPadding(0, d(16), 0, 0) }
        fun act(label: Int, bg: Int, uri: String, action: String) = acts.addView(Ui.button(this, getString(label), bg).apply { setOnClickListener { open(action, uri) } },
            LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { setMargins(d(5), 0, d(5), 0) })
        phones.firstOrNull()?.let { act(R.string.call, R.drawable.btn_green, "tel:" + it.value, Intent.ACTION_DIAL) }
        emails.firstOrNull()?.let { act(R.string.email, R.drawable.btn_blue, "mailto:" + it.value, Intent.ACTION_SENDTO) }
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
        page(Ui.Header(this, getString(R.string.contact), ContactsActivity.COLOR), scroll)
    }

    private fun typeName(t: String) = when (t) {
        "cell" -> getString(R.string.type_mobile)
        "home" -> getString(R.string.type_home)
        "work" -> getString(R.string.type_work)
        "other" -> getString(R.string.type_other)
        else -> t
    }

    private fun open(action: String, uri: String) {
        try { startActivity(Intent(action, Uri.parse(uri))) } catch (e: ActivityNotFoundException) { Toast.makeText(this, R.string.no_app_for_that, Toast.LENGTH_SHORT).show() }
    }

    companion object {
        fun intent(ctx: Context, c: Contact): Intent = Intent(ctx, ContactActivity::class.java)
            .putExtra("name", c.name).putExtra("org", c.org).putExtra("note", c.note)
            .putExtra("phones", c.phones.flatMap { listOf(it.type, it.value) }.toTypedArray())
            .putExtra("emails", c.emails.flatMap { listOf(it.type, it.value) }.toTypedArray())
    }
}
