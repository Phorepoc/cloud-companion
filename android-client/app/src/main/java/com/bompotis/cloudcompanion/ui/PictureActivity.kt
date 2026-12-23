// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.graphics.Color
import android.net.Uri
import android.os.Bundle
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.widget.FrameLayout
import android.widget.TextView
import androidx.recyclerview.widget.LinearLayoutManager
import androidx.recyclerview.widget.PagerSnapHelper
import androidx.recyclerview.widget.RecyclerView
import com.bompotis.cloudcompanion.R
import com.bompotis.cloudcompanion.api.Rest

/**
 * One picture at a time on black, as the web app's viewer: a swipe goes to the next or the one before (the pictures move
 * with the finger), two fingers or a double tap look closer (ZoomImageView), a video is handed to the phone's player. The list is [Pictures.shown].
 */
class PictureActivity : Screen() {
    private var rest: Rest? = null
    private val items = Pictures.shown
    private lateinit var header: Ui.Header
    private lateinit var pager: RecyclerView

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        if (items.isEmpty()) { finish(); return }
        rest = session.rest()
        header = Ui.Header(this, "", 0xFF1A1A1A.toInt())
        pager = RecyclerView(this).apply {
            layoutManager = LinearLayoutManager(this@PictureActivity, RecyclerView.HORIZONTAL, false)
            adapter = Pages()
            setBackgroundColor(Color.BLACK)
            itemAnimator = null
        }
        PagerSnapHelper().attachToRecyclerView(pager)
        pager.addOnScrollListener(object : RecyclerView.OnScrollListener() {
            override fun onScrolled(rv: RecyclerView, dx: Int, dy: Int) = name()
        })
        page(header, pager)
        val at = (savedInstanceState?.getInt("at") ?: intent.getIntExtra("at", 0)).coerceIn(0, items.size - 1)
        pager.scrollToPosition(at)
        header.title.text = items[at].title
        header.subtitle(if (items.size > 1) getString(R.string.n_of_m, at + 1, items.size) else "")
    }

    private fun at(): Int = (pager.layoutManager as LinearLayoutManager).let { lm ->
        // the page that covers the middle of the screen
        val first = lm.findFirstVisibleItemPosition()
        val v = lm.findViewByPosition(first)
        if (v != null && v.right < pager.width / 2) first + 1 else first
    }.coerceIn(0, items.size - 1)

    private fun name() {
        val i = at()
        header.title.text = items[i].title
        header.subtitle(if (items.size > 1) getString(R.string.n_of_m, i + 1, items.size) else "")
    }

    override fun onSaveInstanceState(outState: Bundle) {
        super.onSaveInstanceState(outState)
        if (::pager.isInitialized) outState.putInt("at", at())
    }

    override fun onOnline() {
        if (rest == null && ::pager.isInitialized) { rest = session.rest(); pager.adapter?.notifyDataSetChanged() }
    }

    private class Holder(val box: FrameLayout, val picture: ZoomImageView, val note: TextView, val play: TextView) : RecyclerView.ViewHolder(box) { var sharp = false }

    private inner class Pages : RecyclerView.Adapter<Holder>() {
        override fun getItemCount() = items.size

        override fun onCreateViewHolder(parent: ViewGroup, viewType: Int): Holder {
            val box = FrameLayout(parent.context).apply { layoutParams = RecyclerView.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT) }
            val picture = ZoomImageView(parent.context)
            box.addView(picture, FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT))
            val note = Ui.text(parent.context, 15f, 0xFFCCCCCC.toInt()).apply { gravity = Gravity.CENTER; setPadding(Ui.dp(context, 24), 0, Ui.dp(context, 24), 0) }
            box.addView(note, FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT, Gravity.CENTER))
            val play = Ui.button(parent.context, getString(R.string.play_video))
            box.addView(play, FrameLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT, Gravity.CENTER_HORIZONTAL or Gravity.BOTTOM).apply { bottomMargin = Ui.dp(parent.context, 48) })
            return Holder(box, picture, note, play)
        }

        override fun onBindViewHolder(holder: Holder, position: Int) {
            val it = items[position]
            holder.picture.reset()
            holder.sharp = false
            // looked at closer, a picture is loaded in full once: a photo's own file in place of its preview
            holder.picture.onCloser = {
                if (!holder.sharp) { holder.sharp = true; Pictures.sharper(holder.picture, rest, it.sharp.ifEmpty { it.address }, SHARP_PIXELS) }
            }
            holder.note.text = ""
            holder.play.visibility = if (it.video.isEmpty()) View.GONE else View.VISIBLE
            holder.play.setOnClickListener { _ -> playVideo(it) }
            if (it.address.isEmpty()) { holder.picture.setImageDrawable(null); holder.note.setText(R.string.video_no_picture); return }
            val side = maxOf(resources.displayMetrics.widthPixels, resources.displayMetrics.heightPixels)
            Pictures.into(holder.picture, rest, it.key, it.address, side) { holder.note.setText(R.string.picture_failed) }
        }

        // a page that was swiped away comes back at its fit
        override fun onViewDetachedFromWindow(holder: Holder) = holder.picture.reset()
    }

    // a video plays in the phone's own player, from the server (the ticket in its address opens it)
    private fun playVideo(it: Pictures.Item) {
        val r = rest ?: return
        try { startActivity(Intent(Intent.ACTION_VIEW).setDataAndType(Uri.parse(r.absolute(it.video)), "video/*")) }
        catch (e: ActivityNotFoundException) { android.widget.Toast.makeText(this, R.string.no_app_for_file, android.widget.Toast.LENGTH_LONG).show() }
    }

    companion object {
        /** The most pixels of a picture loaded for a closer look: a 16 megapixel photo in full, a larger one at half its sides. */
        const val SHARP_PIXELS = 16_000_000L

        fun start(ctx: Context, items: List<Pictures.Item>, at: Int) {
            Pictures.shown = items
            ctx.startActivity(Intent(ctx, PictureActivity::class.java).putExtra("at", at))
        }
    }
}
