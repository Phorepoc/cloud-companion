// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.content.Intent
import android.graphics.Color
import android.graphics.PorterDuff
import android.graphics.drawable.GradientDrawable
import android.os.Bundle
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.widget.FrameLayout
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.SeekBar
import android.widget.TextView
import androidx.recyclerview.widget.GridLayoutManager
import androidx.recyclerview.widget.RecyclerView
import com.bompotis.cloudcompanion.Player
import com.bompotis.cloudcompanion.R
import com.bompotis.cloudcompanion.api.Album
import com.bompotis.cloudcompanion.api.ApiException
import com.bompotis.cloudcompanion.api.Artist
import com.bompotis.cloudcompanion.api.MusicLibrary
import com.bompotis.cloudcompanion.api.Track
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import kotlinx.coroutines.launch

/**
 * Music, as the web app's page: the songs in the owner's files by album, by artist or one by one; an album opens to its
 * songs, a song plays from there to the album's end. What plays is in the bar at the bottom (previous, play or pause,
 * next, and where the song is) and goes on when the app is left (MusicService).
 */
class MusicActivity : Screen() {
    private lateinit var header: Ui.Header
    private lateinit var problem: TextView
    private lateinit var note: TextView
    private lateinit var tabs: LinearLayout
    private lateinit var grid: RecyclerView
    private val tabViews = ArrayList<TextView>()
    private val adapter = Adapter()
    private var tracks: List<Track> = emptyList()
    private var albums: List<Album> = emptyList()
    private var artists: List<Artist> = emptyList()
    private var loaded = false
    private var tab = "albums"
    private var album: Album? = null
    private var artist = ""
    private var cells: List<Any> = emptyList()
    private val covers = HashMap<String, String>() // a cover's path -> its address

    // the bar of what is playing
    private lateinit var bar: LinearLayout
    private lateinit var nowCover: ImageView
    private lateinit var nowTitle: TextView
    private lateinit var nowSub: TextView
    private lateinit var nowError: TextView
    private lateinit var toggle: ImageView
    private lateinit var seek: SeekBar
    private lateinit var pos: TextView
    private lateinit var dur: TextView
    private var seeking = false
    private var ticker: Job? = null
    private val onPlayer: () -> Unit = { runOnUiThread { now() } }

    private class Head(val album: Album)
    private class Title(val text: String)

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val d = { v: Int -> Ui.dp(this, v) }
        tab = savedInstanceState?.getString("tab") ?: getSharedPreferences("music", MODE_PRIVATE).getString("tab", "albums")!!
        header = Ui.Header(this, getString(R.string.music), COLOR)
        val box = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        tabs = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL; setPadding(d(12), d(8), d(12), d(8)) }
        for ((id, label) in listOf("albums" to R.string.albums, "artists" to R.string.artists, "songs" to R.string.songs)) {
            val t = Ui.text(this, 15f).apply {
                setText(label)
                gravity = Gravity.CENTER
                minHeight = d(40)
                tag = id
                isClickable = true
                setOnClickListener { tab = id; album = null; artist = ""; getSharedPreferences("music", MODE_PRIVATE).edit().putString("tab", id).apply(); render() }
            }
            tabViews += t
            tabs.addView(t, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f).apply { if (tabViews.size > 1) marginStart = d(8) })
        }
        box.addView(tabs)
        fun margins() = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { setMargins(d(12), d(2), d(12), d(6)) }
        problem = Ui.banner(this)
        box.addView(problem, margins())
        note = Ui.banner(this, error = false)
        box.addView(note, margins())
        grid = RecyclerView(this).apply {
            layoutManager = GridLayoutManager(this@MusicActivity, 2).apply {
                spanSizeLookup = object : GridLayoutManager.SpanSizeLookup() {
                    override fun getSpanSize(position: Int) = if (cells[position] is Album) 1 else 2
                }
            }
            adapter = this@MusicActivity.adapter
            itemAnimator = null
            clipToPadding = false
        }
        box.addView(grid, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f))
        box.addView(nowBar(), LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT))
        page(header, box, bar)
        render()
    }

    override fun onSaveInstanceState(outState: Bundle) {
        super.onSaveInstanceState(outState)
        outState.putString("tab", tab)
    }

    override fun onStart() {
        super.onStart()
        Player.listen(onPlayer)
        now()
        ticker = scope.launch { while (isActive) { delay(1000); if (Player.playing) clock() } }
    }

    override fun onStop() {
        super.onStop()
        Player.forget(onPlayer)
        ticker?.cancel()
    }

    override fun onOnline() { if (!loaded) load() }

    // Back goes from an album to where it was opened, from an artist to the artists, and leaves from there
    override fun onBack() {
        if (album != null) album = null else artist = ""
        render()
    }

    private fun load() {
        scope.launch {
            try {
                tracks = session.api { rest, c -> rest.music(c) }
                albums = MusicLibrary.albums(tracks)
                artists = MusicLibrary.artists(tracks)
                loaded = true
                problem.visibility = View.GONE
            } catch (e: CancellationException) {
                throw e
            } catch (e: ApiException) {
                problem.text = getString(R.string.could_not_load, e.message.orEmpty())
                problem.visibility = View.VISIBLE
            }
            render()
        }
    }

    private fun render() {
        val a = album
        ownBack(a != null || artist.isNotEmpty())
        header.title.text = when { a != null -> a.name; artist.isNotEmpty() -> artist; else -> getString(R.string.music) }
        header.subtitle(if (a != null) a.artist else "")
        tabs.visibility = if (a != null || artist.isNotEmpty() || tracks.isEmpty()) View.GONE else View.VISIBLE
        for (t in tabViews) {
            val on = t.tag == tab
            t.setTextColor(if (on) Color.WHITE else Ui.TEXT)
            t.background = GradientDrawable().apply { setColor(if (on) COLOR else 0x14000000); cornerRadius = Ui.dp(this@MusicActivity, 8).toFloat() }
        }
        cells = when {
            a != null -> listOf(Head(a)) + a.tracks
            tab == "artists" && artist.isNotEmpty() -> albums.filter { it.artist == artist }
            tab == "artists" -> artists
            tab == "songs" -> tracks
            else -> albums
        }
        note.setText(R.string.no_music)
        note.visibility = if (loaded && tracks.isEmpty()) View.VISIBLE else View.GONE
        adapter.notifyDataSetChanged()
    }

    /** An album's picture, or the made one: its letters on a colour of its own. */
    private fun cover(view: ImageView, name: String, path: String, side: Int) {
        val made = { view.setImageDrawable(Ui.letters(Ui.initials(name).ifEmpty { "?" }, FeedsStore.tintOf(name))) }
        if (path.isEmpty()) { view.setTag(R.id.picture_key, null); made(); return }
        covers[path]?.let { Pictures.into(view, session.rest(), "cover:$path", it, side, made); return }
        val wait = "wait:$path"
        view.setTag(R.id.picture_key, wait)
        made()
        scope.launch {
            val address = try { session.api { rest, c -> rest.fileTicket(c, path) } } catch (e: ApiException) { return@launch }
            covers[path] = address
            if (view.getTag(R.id.picture_key) == wait) Pictures.into(view, session.rest(), "cover:$path", address, side, made)
        }
    }

    private class Holder(view: View, val row: Ui.Row? = null, val picture: ImageView? = null, val title: TextView? = null, val sub: TextView? = null, val button: View? = null) : RecyclerView.ViewHolder(view)

    private inner class Adapter : RecyclerView.Adapter<Holder>() {
        override fun getItemCount() = cells.size
        override fun getItemViewType(position: Int) = when (cells[position]) { is Album -> 0; is Head -> 1; else -> 2 }

        override fun onCreateViewHolder(parent: ViewGroup, viewType: Int): Holder {
            val ctx = parent.context
            val d = { v: Int -> Ui.dp(ctx, v) }
            return when (viewType) {
                0 -> { // an album in the grid: its square picture over its name and artist
                    val col = LinearLayout(ctx).apply {
                        orientation = LinearLayout.VERTICAL
                        setPadding(d(8), d(8), d(8), d(8))
                        layoutParams = RecyclerView.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT)
                        setBackgroundResource(android.util.TypedValue().also { theme.resolveAttribute(android.R.attr.selectableItemBackground, it, true) }.resourceId)
                        isClickable = true
                    }
                    val square = object : FrameLayout(ctx) { override fun onMeasure(w: Int, h: Int) = super.onMeasure(w, w) }
                    val picture = ImageView(ctx).apply { scaleType = ImageView.ScaleType.CENTER_CROP }
                    square.addView(picture, FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT))
                    col.addView(square)
                    val title = Ui.oneLine(Ui.text(ctx, 15f, Ui.TEXT, Ui.bold)).apply { setPadding(0, d(6), 0, 0) }
                    val sub = Ui.oneLine(Ui.text(ctx, 13f, Ui.SECONDARY))
                    col.addView(title); col.addView(sub)
                    Holder(col, picture = picture, title = title, sub = sub)
                }
                1 -> { // an album's own page starts with its picture, what it is and Play
                    val line = LinearLayout(ctx).apply {
                        orientation = LinearLayout.HORIZONTAL
                        gravity = Gravity.CENTER_VERTICAL
                        setPadding(d(12), d(12), d(12), d(12))
                        layoutParams = RecyclerView.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT)
                    }
                    val picture = ImageView(ctx).apply { scaleType = ImageView.ScaleType.CENTER_CROP }
                    line.addView(picture, LinearLayout.LayoutParams(d(120), d(120)))
                    val col = LinearLayout(ctx).apply { orientation = LinearLayout.VERTICAL; setPadding(d(14), 0, 0, 0) }
                    val title = Ui.text(ctx, 20f, Ui.TEXT, Ui.light)
                    val sub = Ui.text(ctx, 14f, Ui.SECONDARY).apply { setPadding(0, d(2), 0, d(10)) }
                    val play = Ui.button(ctx, getString(R.string.play))
                    col.addView(title); col.addView(sub); col.addView(play, LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT))
                    line.addView(col, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
                    Holder(line, picture = picture, title = title, sub = sub, button = play)
                }
                else -> Ui.Row(ctx).let { Holder(it.view, row = it) }
            }
        }

        override fun onBindViewHolder(holder: Holder, position: Int) {
            when (val c = cells[position]) {
                is Album -> {
                    holder.title!!.text = c.name
                    holder.sub!!.text = if (artist.isNotEmpty()) resources.getQuantityString(R.plurals.song_count, c.tracks.size, c.tracks.size) else c.artist
                    cover(holder.picture!!, c.name, c.cover, Ui.dp(this@MusicActivity, 200))
                    holder.itemView.setOnClickListener { album = c; render(); grid.scrollToPosition(0) }
                }
                is Head -> {
                    val a = c.album
                    holder.title!!.text = a.name
                    holder.sub!!.text = a.artist + " · " + resources.getQuantityString(R.plurals.song_count, a.tracks.size, a.tracks.size)
                    cover(holder.picture!!, a.name, a.cover, Ui.dp(this@MusicActivity, 240))
                    holder.button!!.setOnClickListener { Player.play(this@MusicActivity, a.tracks, 0) }
                }
                is Artist -> {
                    val row = holder.row!!
                    row.picture.setImageDrawable(Ui.glyph(0xFF8A8A8A.toInt(), "person"))
                    row.set(c.name, resources.getQuantityString(R.plurals.album_count, c.albums, c.albums) + " · " + resources.getQuantityString(R.plurals.song_count, c.songs, c.songs))
                    row.title.setTextColor(Ui.TEXT)
                    row.line.setOnClickListener { artist = c.name; render(); grid.scrollToPosition(0) }
                }
                is Track -> {
                    val row = holder.row!!
                    val list = album?.tracks ?: tracks
                    val playing = Player.current?.path == c.path
                    row.picture.setImageDrawable(if (playing) Ui.glyph(COLOR, if (Player.playing) "play" else "pause") else Ui.letters(if (c.n > 0) c.n.toString() else "·", 0xFF9A9A9A.toInt()))
                    row.set(c.title, c.artist + " · " + c.album)
                    row.title.setTextColor(if (playing) COLOR else Ui.TEXT)
                    row.line.setOnClickListener { Player.play(this@MusicActivity, list, list.indexOf(c)) }
                }
            }
        }
    }

    // ---- what is playing ----

    private fun nowBar(): View {
        val d = { v: Int -> Ui.dp(this, v) }
        bar = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setBackgroundColor(0xFF1E1E1E.toInt()); visibility = View.GONE; setPadding(d(12), d(10), d(12), d(6)) }
        val line = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL; gravity = Gravity.CENTER_VERTICAL }
        nowCover = ImageView(this).apply { scaleType = ImageView.ScaleType.CENTER_CROP }
        line.addView(nowCover, LinearLayout.LayoutParams(d(52), d(52)))
        val texts = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(d(10), 0, d(6), 0) }
        nowTitle = Ui.oneLine(Ui.text(this, 15f, Color.WHITE, Ui.bold))
        nowSub = Ui.oneLine(Ui.text(this, 13f, 0xFFB8B8B8.toInt()))
        nowError = Ui.text(this, 13f, 0xFFFF8A80.toInt()).apply { visibility = View.GONE }
        texts.addView(nowTitle); texts.addView(nowSub); texts.addView(nowError)
        line.addView(texts, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
        fun control(label: Int, onClick: () -> Unit) = ImageView(this).apply {
            contentDescription = getString(label)
            setPadding(d(11), d(11), d(11), d(11))
            setBackgroundResource(android.util.TypedValue().also { theme.resolveAttribute(android.R.attr.selectableItemBackgroundBorderless, it, true) }.resourceId)
            isClickable = true
            setOnClickListener { onClick() }
        }
        // previous and next are Android's own media signs (the design library has none); play and pause are the design library's
        val previous = control(R.string.previous) { Player.previous(this) }.apply { setImageResource(android.R.drawable.ic_media_previous); setColorFilter(Color.WHITE, PorterDuff.Mode.SRC_IN) }
        toggle = control(R.string.play) { Player.toggle(this) }
        val next = control(R.string.next) { Player.next(this) }.apply { setImageResource(android.R.drawable.ic_media_next); setColorFilter(Color.WHITE, PorterDuff.Mode.SRC_IN) }
        for (c in listOf(previous, toggle, next)) line.addView(c, LinearLayout.LayoutParams(d(46), d(46)))
        bar.addView(line)
        seek = SeekBar(this).apply {
            contentDescription = getString(R.string.position)
            progressTintList = android.content.res.ColorStateList.valueOf(COLOR)
            thumbTintList = android.content.res.ColorStateList.valueOf(COLOR)
            setOnSeekBarChangeListener(object : SeekBar.OnSeekBarChangeListener {
                override fun onProgressChanged(s: SeekBar, value: Int, fromUser: Boolean) { if (fromUser) pos.text = MusicLibrary.mmss(value) }
                override fun onStartTrackingTouch(s: SeekBar) { seeking = true }
                override fun onStopTrackingTouch(s: SeekBar) { seeking = false; Player.seek(this@MusicActivity, s.progress) }
            })
        }
        bar.addView(seek, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { topMargin = d(4) })
        val times = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL; setPadding(d(14), 0, d(14), 0) }
        pos = Ui.text(this, 12f, 0xFFB8B8B8.toInt())
        dur = Ui.text(this, 12f, 0xFFB8B8B8.toInt()).apply { gravity = Gravity.END }
        times.addView(pos, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
        times.addView(dur, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
        bar.addView(times)
        return bar
    }

    private var shownPath = ""

    /** The bar follows the player: the song, whether it plays, and the list's mark of it. */
    private fun now() {
        val t = Player.current
        bar.visibility = if (t == null) View.GONE else View.VISIBLE
        if (t == null) { if (shownPath.isNotEmpty()) { shownPath = ""; adapter.notifyDataSetChanged() }; return }
        nowTitle.text = getString(R.string.now_title, t.title, Player.index + 1, Player.queue.size)
        nowSub.text = listOf(t.artist, t.album).filter { it.isNotEmpty() }.joinToString(" · ")
        nowError.text = Player.error
        nowError.visibility = if (Player.error.isEmpty()) View.GONE else View.VISIBLE
        toggle.setImageDrawable(Icons.drawable(if (Player.playing) "pause" else "play", Color.WHITE))
        toggle.contentDescription = getString(if (Player.playing) R.string.pause else R.string.play)
        if (shownPath != t.path) { shownPath = t.path; cover(nowCover, t.album, t.cover, Ui.dp(this, 104)) }
        adapter.notifyDataSetChanged()
        clock()
    }

    private fun clock() {
        // a song whose length the phone guessed short (it guesses for some streamed files) is as long as it has played
        val length = Player.durationSeconds.let { if (it > 0) maxOf(it, Player.positionSeconds) else 0 }
        dur.text = if (length > 0) MusicLibrary.mmss(length) else ""
        if (seeking) return
        seek.max = length.coerceAtLeast(1)
        seek.progress = Player.positionSeconds
        pos.text = MusicLibrary.mmss(Player.positionSeconds)
    }

    companion object {
        const val COLOR = 0xFFE6007E.toInt()
    }
}
