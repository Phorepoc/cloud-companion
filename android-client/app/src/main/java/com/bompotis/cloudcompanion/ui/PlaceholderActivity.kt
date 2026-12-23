// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.content.Context
import android.content.Intent
import android.os.Bundle
import android.view.Gravity
import android.widget.ImageView
import android.widget.LinearLayout
import com.bompotis.cloudcompanion.R
import com.bompotis.cloudcompanion.api.Section
import com.bompotis.cloudcompanion.api.Sections

/** A part of Cloud Companion this app has no screen for: it says so, and where the part is. */
class PlaceholderActivity : Screen() {
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val s = Sections.all.firstOrNull { it.id == intent.getStringExtra(EXTRA_ID) } ?: return finish()
        val d = { v: Int -> Ui.dp(this, v) }
        val box = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            gravity = Gravity.CENTER
            setPadding(d(32), d(24), d(32), d(24))
        }
        box.addView(ImageView(this).apply { setImageDrawable(Ui.Tile.section(s.color, s.glyph)) }, LinearLayout.LayoutParams(d(96), d(96)))
        box.addView(Ui.text(this, 24f, Ui.TEXT, Ui.light).apply { setText(R.string.not_in_app); gravity = Gravity.CENTER; setPadding(0, d(20), 0, d(8)) })
        box.addView(Ui.text(this, 15f, Ui.SECONDARY).apply {
            text = getString(R.string.not_in_app_text, s.label, session.address?.text.orEmpty())
            gravity = Gravity.CENTER
            setLineSpacing(0f, 1.2f)
        })
        page(Ui.Header(this, s.label, s.color), box)
    }

    companion object {
        private const val EXTRA_ID = "id"
        fun start(ctx: Context, s: Section) = ctx.startActivity(Intent(ctx, PlaceholderActivity::class.java).putExtra(EXTRA_ID, s.id))
    }
}
