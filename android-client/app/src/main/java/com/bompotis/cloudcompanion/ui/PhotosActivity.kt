// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.app.AlertDialog
import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.graphics.Color
import android.os.Bundle
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.widget.FrameLayout
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.TextView
import android.widget.Toast
import androidx.recyclerview.widget.GridLayoutManager
import androidx.recyclerview.widget.RecyclerView
import com.bompotis.cloudcompanion.R
import com.bompotis.cloudcompanion.api.ApiException
import com.bompotis.cloudcompanion.api.Photo
import com.bompotis.cloudcompanion.api.PhotoAlbum
import com.bompotis.cloudcompanion.api.Rest
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter

/**
 * Photos, as the web app's page: the owner's Immich library and photo folders by month, newest first, or by album. A
 * picture opens in the viewer; older ones load as the end of the grid comes into view. Upload sends pictures of this
 * phone into a photo folder.
 */
class PhotosActivity : Screen() {
    override val needs = listOf("photos")
    private lateinit var header: Ui.Header
    private lateinit var views: TextView
    private lateinit var problem: TextView
    private lateinit var note: TextView
    private lateinit var grid: RecyclerView
    private val adapter = Adapter()
    private var album: PhotoAlbum? = null
    private var albumsView = false
    private var photos: List<Photo> = emptyList()
    private var albums: List<PhotoAlbum> = emptyList()
    private var cells: List<Cell> = emptyList()
    private var ticket = ""
    private var more = false
    private var loaded = false
    private var busy = false
    private var loading: Job? = null
    private var rest: Rest? = null
    private val month = DateTimeFormatter.ofPattern("LLLL yyyy")

    private sealed class Cell {
        class Month(val title: String) : Cell()
        class Picture(val photo: Photo, val index: Int) : Cell()
        class Album(val album: PhotoAlbum) : Cell()
    }

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val d = { v: Int -> Ui.dp(this, v) }
        intent.getStringExtra("album_id")?.let { album = PhotoAlbum(intent.getStringExtra("album_src").orEmpty(), it, intent.getStringExtra("album_name").orEmpty(), 0, "", "") }
        albumsView = savedInstanceState?.getBoolean("albums") ?: false
        header = Ui.Header(this, album?.name ?: getString(R.string.photos), COLOR)
        views = header.action("") { albumsView = !albumsView; photos = emptyList(); albums = emptyList(); loaded = false; render(); load() }
        only(header.action(getString(R.string.upload)) { pick() }) { album == null && mayChange("files") } // a photo is uploaded into a folder of Files
        if (album != null) views.visibility = View.GONE
        val box = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        fun margins() = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { setMargins(d(12), d(10), d(12), d(4)) }
        problem = Ui.banner(this)
        box.addView(problem, margins())
        note = Ui.banner(this, error = false)
        box.addView(note, margins())
        val columns = (resources.displayMetrics.widthPixels / d(104)).coerceAtLeast(3)
        grid = RecyclerView(this).apply {
            layoutManager = GridLayoutManager(this@PhotosActivity, columns).apply {
                spanSizeLookup = object : GridLayoutManager.SpanSizeLookup() {
                    override fun getSpanSize(position: Int) = if (cells[position] is Cell.Picture) 1 else columns
                }
            }
            adapter = this@PhotosActivity.adapter
            itemAnimator = null
            clipToPadding = false
            addOnScrollListener(object : RecyclerView.OnScrollListener() {
                override fun onScrolled(rv: RecyclerView, dx: Int, dy: Int) {
                    if ((layoutManager as GridLayoutManager).findLastVisibleItemPosition() >= cells.size - columns * 4) loadMore()
                }
            })
        }
        box.addView(grid, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f))
        page(header, box, grid)
        box.setBackgroundColor(Color.BLACK) // pictures stand on black, as in the web app
        render()
    }

    override fun onSaveInstanceState(outState: Bundle) {
        super.onSaveInstanceState(outState)
        outState.putBoolean("albums", albumsView)
    }

    override fun onOnline() {
        rest = session.rest()
        load()
    }

    private fun say(message: String) {
        problem.text = message
        problem.visibility = if (message.isEmpty()) View.GONE else View.VISIBLE
    }

    private fun tell(message: String) {
        note.text = message
        note.visibility = if (message.isEmpty()) View.GONE else View.VISIBLE
    }

    private fun load() {
        loading?.cancel() // the other view was chosen meanwhile: what is on its way is not for this one
        val listAlbums = albumsView && album == null
        loading = scope.launch {
            try {
                if (listAlbums) {
                    val (list, t) = session.api { rest, c -> rest.albums(c) }
                    albums = list; ticket = t
                } else {
                    val p = session.api { rest, c -> rest.photos(c, album = album) }
                    photos = p.items; more = p.more; ticket = p.ticket
                }
                loaded = true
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

    // older photos, as the end of the grid comes into view
    private fun loadMore() {
        if (loading != null || !more || photos.isEmpty() || (albumsView && album == null)) return
        val before = photos.last().taken
        loading = scope.launch {
            try {
                val p = session.api { rest, c -> rest.photos(c, before, album) }
                photos = photos + p.items; more = p.more; ticket = p.ticket
            } catch (e: CancellationException) {
                throw e
            } catch (e: ApiException) {
                say(e.message.orEmpty())
            }
            loading = null
            render()
        }
    }

    private fun monthOf(p: Photo): String = try { month.format(Instant.parse(p.taken).atZone(ZoneId.systemDefault())) } catch (e: Exception) { "" }

    private fun render() {
        val listAlbums = albumsView && album == null
        views.text = getString(if (albumsView) R.string.timeline else R.string.albums)
        val out = ArrayList<Cell>()
        if (listAlbums) albums.forEach { out += Cell.Album(it) }
        else {
            var last: String? = null
            photos.forEachIndexed { i, p ->
                val m = monthOf(p)
                if (m != last) { out += Cell.Month(m); last = m }
                out += Cell.Picture(p, i)
            }
        }
        cells = out
        adapter.notifyDataSetChanged()
        if (!busy) tell(when {
            !loaded || out.isNotEmpty() -> ""
            listAlbums -> getString(R.string.no_albums)
            album != null -> getString(R.string.album_empty)
            else -> getString(if (session.access.manage) R.string.no_photos_owner else R.string.no_photos)
        })
    }

    private class Holder(view: View, val title: TextView? = null, val picture: ImageView? = null, val play: ImageView? = null, val row: Ui.Row? = null) : RecyclerView.ViewHolder(view)

    private inner class Adapter : RecyclerView.Adapter<Holder>() {
        override fun getItemCount() = cells.size
        override fun getItemViewType(position: Int) = when (cells[position]) { is Cell.Month -> 0; is Cell.Picture -> 1; is Cell.Album -> 2 }

        override fun onCreateViewHolder(parent: ViewGroup, viewType: Int): Holder {
            val ctx = parent.context
            val d = { v: Int -> Ui.dp(ctx, v) }
            return when (viewType) {
                0 -> Ui.text(ctx, 15f, Color.WHITE, Ui.bold).apply {
                    setPadding(d(12), d(14), d(12), d(6))
                    layoutParams = RecyclerView.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT)
                }.let { Holder(it, title = it) }
                1 -> {
                    // a square cell, whatever the picture's shape
                    val box = object : FrameLayout(ctx) {
                        override fun onMeasure(w: Int, h: Int) = super.onMeasure(w, w)
                    }.apply {
                        layoutParams = RecyclerView.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT)
                        setPadding(d(1), d(1), d(1), d(1))
                    }
                    val picture = ImageView(ctx).apply { scaleType = ImageView.ScaleType.CENTER_CROP; setBackgroundColor(0xFF1E1E1E.toInt()) }
                    box.addView(picture, FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT))
                    val play = ImageView(ctx).apply { setImageDrawable(Icons.drawable("play", Color.WHITE)); setBackgroundColor(0x66000000); setPadding(d(5), d(5), d(5), d(5)) }
                    box.addView(play, FrameLayout.LayoutParams(d(26), d(26), Gravity.END or Gravity.BOTTOM).apply { setMargins(0, 0, d(4), d(4)) })
                    Holder(box, picture = picture, play = play)
                }
                else -> Ui.Row(ctx, separator = false).let {
                    it.line.setBackgroundResource(R.drawable.row_bg_dark)
                    it.title.setTextColor(Color.WHITE)
                    it.sub.setTextColor(0xFFB0B0B0.toInt())
                    Holder(it.view, row = it)
                }
            }
        }

        override fun onBindViewHolder(holder: Holder, position: Int) {
            when (val c = cells[position]) {
                is Cell.Month -> holder.title!!.text = c.title
                is Cell.Picture -> {
                    val p = c.photo
                    holder.play!!.visibility = if (p.video) View.VISIBLE else View.GONE
                    holder.picture!!.contentDescription = p.name
                    if (p.hasThumb) Pictures.into(holder.picture, rest, "photo:${p.src}:${p.id}", rest?.photoAddress(ticket, p.src, p.id).orEmpty(), Ui.dp(this@PhotosActivity, 160))
                    else { holder.picture.setTag(R.id.picture_key, null); holder.picture.setImageDrawable(null) }
                    holder.itemView.setOnClickListener { view(c.index) }
                }
                is Cell.Album -> {
                    val a = c.album
                    val row = holder.row!!
                    row.set(a.name, resources.getQuantityString(R.plurals.item_count, a.count, a.count) + " · " + getString(if (a.src == "f") R.string.folder else R.string.immich))
                    Ui.squircle(row.picture)
                    row.picture.scaleType = ImageView.ScaleType.CENTER_CROP
                    row.picture.setBackgroundColor(0xFF1E1E1E.toInt())
                    if (a.cover.isNotEmpty()) Pictures.into(row.picture, rest, "photo:${a.coverSrc.ifEmpty { a.src }}:${a.cover}", rest?.photoAddress(ticket, a.coverSrc.ifEmpty { a.src }, a.cover).orEmpty(), Ui.dp(this@PhotosActivity, 96))
                    else { row.picture.setTag(R.id.picture_key, null); row.picture.setImageDrawable(null) }
                    row.line.setOnClickListener { startActivity(Intent(this@PhotosActivity, PhotosActivity::class.java).putExtra("album_id", a.id).putExtra("album_src", a.src).putExtra("album_name", a.name)) }
                }
            }
        }
    }

    private fun view(index: Int) {
        val r = rest ?: return
        PictureActivity.start(this, photos.map { p ->
            Pictures.Item("photo:${p.src}:${p.id}:preview", if (p.video && !p.hasThumb) "" else r.photoAddress(ticket, p.src, p.id, if (p.video) "thumb" else "preview"), p.name,
                if (p.video) r.photoAddress(ticket, p.src, p.id, "", video = true) else "",
                sharp = if (p.video) "" else r.photoAddress(ticket, p.src, p.id, ""))
        }, index)
    }

    // ---- upload: into a photo folder of Files ----

    private fun pick() {
        if (busy) return
        try {
            startActivityForResult(Intent(Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("*/*")
                .putExtra(Intent.EXTRA_MIME_TYPES, arrayOf("image/*", "video/*")).putExtra(Intent.EXTRA_ALLOW_MULTIPLE, true), PICK)
        } catch (e: ActivityNotFoundException) { say(getString(R.string.no_file_picker)) }
    }

    @Deprecated("Deprecated in Java")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        super.onActivityResult(requestCode, resultCode, data)
        if (requestCode != PICK || resultCode != RESULT_OK || data == null) return
        val uris = data.clipData?.let { c -> (0 until c.itemCount).map { c.getItemAt(it).uri } } ?: listOfNotNull(data.data)
        if (uris.isEmpty()) return
        say("")
        scope.launch {
            val folders = try { session.api { rest, c -> rest.photoFolders(c) } } catch (e: ApiException) { say(e.message.orEmpty()); return@launch }
            when (folders.size) {
                0 -> say(getString(if (session.access.manage) R.string.no_photo_folder_owner else R.string.no_photo_folder))
                1 -> send(uris, folders[0])
                else -> AlertDialog.Builder(this@PhotosActivity).setTitle(R.string.upload_to).setItems(folders.toTypedArray()) { _, i -> send(uris, folders[i]) }
                    .setNegativeButton(android.R.string.cancel, null).show()
            }
        }
    }

    private fun send(uris: List<android.net.Uri>, folder: String) {
        if (busy) return
        busy = true
        tell(resources.getQuantityString(R.plurals.uploading, uris.size, uris.size))
        scope.launch {
            try {
                val files = withContext(Dispatchers.IO) { uris.map { FilesActivity.uploadOf(this@PhotosActivity, it) } }
                val saved = session.api { rest, c -> rest.upload(c, folder, files) }
                Toast.makeText(this@PhotosActivity, getString(R.string.uploaded_to, resources.getQuantityString(R.plurals.uploaded, saved.size, saved.size), folder), Toast.LENGTH_LONG).show()
            } catch (e: CancellationException) { throw e } catch (e: ApiException) { say(e.message.orEmpty()) } catch (e: Exception) { say(getString(R.string.upload_failed)) }
            busy = false
            tell("")
            load()
        }
    }

    companion object {
        const val COLOR = 0xFF7A3FD0.toInt()
        private const val PICK = 8
    }
}
