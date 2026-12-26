// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.content.ActivityNotFoundException
import android.content.ContentValues
import android.content.Intent
import android.net.Uri
import android.os.Bundle
import android.provider.MediaStore
import android.provider.OpenableColumns
import android.text.format.DateFormat
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.widget.HorizontalScrollView
import android.widget.LinearLayout
import android.widget.PopupMenu
import android.widget.TextView
import android.widget.Toast
import androidx.core.content.FileProvider
import androidx.recyclerview.widget.LinearLayoutManager
import androidx.recyclerview.widget.RecyclerView
import com.bompotis.cloudcompanion.R
import com.bompotis.cloudcompanion.api.ApiException
import com.bompotis.cloudcompanion.api.FileEntry
import com.bompotis.cloudcompanion.api.Upload
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import java.io.File
import java.time.Instant
import java.time.ZoneId
import java.util.Date

/**
 * Files, as the web app's page: the owner's folders on the server. A folder opens, a file opens in this phone's app for
 * its kind (a picture in the app's own viewer), and a file's menu saves it into this phone's Downloads. Upload sends
 * files of this phone into the folder shown. Folders of another service (Nextcloud, WebDAV) are read only here.
 */
class FilesActivity : Screen() {
    override val needs = listOf("files")
    private lateinit var header: Ui.Header
    private lateinit var upload: TextView
    private lateinit var crumbs: LinearLayout
    private lateinit var crumbScroll: HorizontalScrollView
    private lateinit var problem: TextView
    private lateinit var note: TextView
    private val adapter = Adapter()
    private var path = ""
    private var entries: List<FileEntry> = emptyList()
    private val mounts = HashMap<String, String>() // "~<account>" -> its name, from the top listing
    private var photoDirs: List<String> = emptyList()
    private var loading: Job? = null
    private var loaded = false
    private var busy = false

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val d = { v: Int -> Ui.dp(this, v) }
        path = savedInstanceState?.getString("path") ?: intent.getStringExtra("dir").orEmpty()
        header = Ui.Header(this, getString(R.string.files), COLOR)
        upload = header.action(getString(R.string.upload)) { pick() }
        val box = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        crumbs = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL; gravity = Gravity.CENTER_VERTICAL; setPadding(d(12), 0, d(12), 0) }
        crumbScroll = HorizontalScrollView(this).apply { isHorizontalScrollBarEnabled = false; addView(crumbs); setBackgroundColor(Ui.LIST) }
        box.addView(crumbScroll)
        fun margins() = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { setMargins(d(12), d(10), d(12), d(4)) }
        problem = Ui.banner(this)
        box.addView(problem, margins())
        note = Ui.banner(this, error = false)
        box.addView(note, margins())
        val list = RecyclerView(this).apply {
            layoutManager = LinearLayoutManager(this@FilesActivity)
            adapter = this@FilesActivity.adapter
            itemAnimator = null
            clipToPadding = false
        }
        box.addView(list, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f))
        page(header, box, list)
        render()
    }

    override fun onSaveInstanceState(outState: Bundle) {
        super.onSaveInstanceState(outState)
        outState.putString("path", path)
    }

    override fun onOnline() = load()

    // Back goes up a folder, and leaves from the top
    override fun onBack() = go(path.substringBeforeLast('/', ""))

    private fun go(to: String) {
        path = to
        entries = emptyList()
        loaded = false
        render()
        load()
    }

    private fun load() {
        loading?.cancel() // another folder was opened meanwhile: its own list, not this one
        val of = path
        loading = scope.launch {
            try {
                val list = session.api { rest, c ->
                    val l = rest.files(c, of)
                    // a folder of another service names its account at the top only
                    if (of.startsWith("~") && mounts[of.substringBefore('/')] == null) rest.files(c, "").forEach { if (it.source.isNotEmpty()) mounts[it.path] = it.name }
                    l
                }
                list.forEach { if (it.source.isNotEmpty()) mounts[it.path] = it.name }
                entries = list
                loaded = true
                say("")
                if (session.access.manage) photoDirs = try { session.api { rest, c -> rest.photoFolders(c) } } catch (e: ApiException) { photoDirs }
            } catch (e: CancellationException) {
                throw e
            } catch (e: ApiException) {
                say(e.message.orEmpty())
            }
            render()
        }
    }

    private fun say(message: String) {
        problem.text = message
        problem.visibility = if (message.isEmpty()) View.GONE else View.VISIBLE
    }

    private fun tell(message: String) {
        note.text = message
        note.visibility = if (message.isEmpty()) View.GONE else View.VISIBLE
    }

    private fun mountName(top: String) = if (top.startsWith("~")) mounts[top] ?: getString(R.string.another_service) else top
    private val readOnly: Boolean get() = path.startsWith("~")

    override fun onAccess() = render()

    private fun render() {
        val parts = path.split('/').filter { it.isNotEmpty() }
        ownBack(parts.isNotEmpty())
        header.title.text = if (parts.isEmpty()) getString(R.string.files) else if (parts.size == 1) mountName(parts[0]) else parts.last()
        upload.visibility = if (readOnly || !mayChange("files")) View.GONE else View.VISIBLE
        // the way back up, as links: at the top the title already says Files
        crumbs.removeAllViews()
        crumbScroll.visibility = if (parts.isEmpty()) View.GONE else View.VISIBLE
        var p = ""
        (listOf("") + parts).forEachIndexed { i, n ->
            p = if (i == 0) "" else if (p.isEmpty()) n else "$p/$n"
            val to = p
            val last = i == parts.size
            if (i > 0) crumbs.addView(Ui.text(this, 15f, Ui.SECONDARY).apply { text = "›"; setPadding(Ui.dp(context, 2), 0, Ui.dp(context, 2), 0) })
            crumbs.addView(Ui.link(this, if (i == 0) getString(R.string.files) else if (i == 1) mountName(n) else n).apply {
                if (last) { setTextColor(Ui.TEXT); isClickable = false } else setOnClickListener { go(to) }
            })
        }
        crumbScroll.post { crumbScroll.fullScroll(View.FOCUS_RIGHT) }
        adapter.notifyDataSetChanged()
        if (!busy) tell(if (loaded && entries.isEmpty()) getString(if (readOnly || !mayChange("files")) R.string.folder_empty else R.string.folder_empty_upload) else "")
    }

    private inner class Adapter : RecyclerView.Adapter<RowHolder>() {
        override fun getItemCount() = entries.size
        override fun onCreateViewHolder(parent: ViewGroup, viewType: Int) = RowHolder(Ui.Row(parent.context))

        override fun onBindViewHolder(holder: RowHolder, position: Int) {
            val e = entries[position]
            val row = holder.row
            row.picture.setImageDrawable(picture(e))
            row.set(e.name, if (e.source.isNotEmpty()) e.source else (if (e.dir) getString(R.string.folder) else Ui.size(e.size)) + " · " + whenText(e.mod))
            row.line.setOnClickListener { open(e) }
            holder.more.visibility = if (!e.dir || (session.access.manage && !e.readOnly && e.source.isEmpty())) View.VISIBLE else View.GONE
            holder.more.contentDescription = getString(R.string.more_for, e.name)
            holder.more.setOnClickListener { menu(it, e) }
        }
    }

    private class RowHolder(val row: Ui.Row) : RecyclerView.ViewHolder(row.view) {
        val more: View = row.button("more-vert", "") {}
    }

    // a folder, a picture, a song and a film have an icon of the design language; any other file shows its ending
    private fun picture(e: FileEntry) = when {
        e.dir -> Ui.glyph(COLOR, "folder")
        e.type.startsWith("image/") -> Ui.glyph(0xFF7A3FD0.toInt(), "photo")
        e.type.startsWith("audio/") -> Ui.glyph(0xFFE6007E.toInt(), "music")
        e.type.startsWith("video/") -> Ui.glyph(0xFF3A3A3A.toInt(), "play")
        else -> Ui.letters(e.name.substringAfterLast('.', "").take(4).uppercase().ifEmpty { "?" })
    }

    // today the time, otherwise the date, as the web page
    private fun whenText(iso: String): String {
        val t = try { Instant.parse(iso) } catch (e: Exception) { return "" }
        val day = t.atZone(ZoneId.systemDefault()).toLocalDate()
        val date = Date(t.toEpochMilli())
        return if (day == java.time.LocalDate.now()) DateFormat.getTimeFormat(this).format(date) else DateFormat.getDateFormat(this).format(date)
    }

    private fun menu(anchor: View, e: FileEntry) {
        val m = PopupMenu(this, anchor)
        if (!e.dir) m.menu.add(R.string.download).setOnMenuItemClickListener { download(e); true }
        if (e.dir && session.access.manage) m.menu.add(if (e.path in photoDirs) R.string.photos_hide else R.string.photos_show).setOnMenuItemClickListener { togglePhotos(e); true }
        m.show()
    }

    // folders the owner marked as photo folders: Photos shows what is in them
    private fun togglePhotos(e: FileEntry) {
        val on = e.path !in photoDirs
        scope.launch {
            try {
                photoDirs = session.api { rest, c -> rest.setPhotoFolders(c, if (on) photoDirs + e.path else photoDirs - e.path) }
                Toast.makeText(this@FilesActivity, getString(if (on) R.string.photos_shows else R.string.photos_shows_not, e.name), Toast.LENGTH_SHORT).show()
            } catch (x: ApiException) { say(x.message.orEmpty()) }
        }
    }

    private fun open(e: FileEntry) {
        if (e.dir) return go(e.path)
        if (busy) return
        say("")
        if (e.type.startsWith("image/")) {
            // every picture of the folder, so that a swipe goes on to the next
            val pics = entries.filter { !it.dir && it.type.startsWith("image/") }
            scope.launch {
                try {
                    val items = session.api { rest, c -> pics.map { Pictures.Item("file:" + it.path + ":" + it.mod, rest.fileTicket(c, it.path), it.name) } }
                    PictureActivity.start(this@FilesActivity, items, pics.indexOf(e))
                } catch (x: ApiException) { say(x.message.orEmpty()) }
            }
            return
        }
        work(getString(R.string.opening, e.name)) {
            // into this app's own cache, and from there to the app that opens its kind
            val dir = File(cacheDir, "open").apply { mkdirs(); listFiles()?.forEach { it.delete() } }
            val file = File(dir, e.name.replace('/', '_'))
            session.api { rest, c -> rest.read(rest.fileTicket(c, e.path)) { stream, _ -> file.outputStream().use { stream.copyTo(it) } } }
            val uri = FileProvider.getUriForFile(this, "$packageName.files", file)
            val type = e.type.ifEmpty { "application/octet-stream" }
            try { startActivity(Intent(Intent.ACTION_VIEW).setDataAndType(uri, type).addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)) }
            catch (x: ActivityNotFoundException) { say(getString(R.string.no_app_for_file)) }
        }
    }

    private fun download(e: FileEntry) = work(getString(R.string.downloading, e.name)) {
        session.api { rest, c ->
            val values = ContentValues().apply {
                put(MediaStore.Downloads.DISPLAY_NAME, e.name)
                if (e.type.isNotEmpty()) put(MediaStore.Downloads.MIME_TYPE, e.type)
                put(MediaStore.Downloads.IS_PENDING, 1)
            }
            val uri = contentResolver.insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, values) ?: throw ApiException(getString(R.string.download_failed))
            try {
                rest.read(rest.fileTicket(c, e.path, download = true)) { stream, _ -> contentResolver.openOutputStream(uri)!!.use { stream.copyTo(it) } }
                contentResolver.update(uri, ContentValues().apply { put(MediaStore.Downloads.IS_PENDING, 0) }, null, null)
            } catch (x: Exception) {
                contentResolver.delete(uri, null, null) // half a file is not kept
                throw x
            }
        }
        Toast.makeText(this, getString(R.string.saved_on_phone, e.name), Toast.LENGTH_LONG).show()
    }

    /** One thing at a time, said while it runs; what goes wrong is said in its place. */
    private fun work(what: String, block: suspend () -> Unit) {
        if (busy) return
        busy = true
        tell(what)
        scope.launch {
            try { block() } catch (e: CancellationException) { throw e } catch (e: ApiException) { say(e.message.orEmpty()) } catch (e: Exception) { say(getString(R.string.download_failed)) }
            finally { busy = false; tell(""); render() }
        }
    }

    // ---- upload ----

    private fun pick() {
        if (busy) return
        try { startActivityForResult(Intent(Intent.ACTION_OPEN_DOCUMENT).addCategory(Intent.CATEGORY_OPENABLE).setType("*/*").putExtra(Intent.EXTRA_ALLOW_MULTIPLE, true), PICK) }
        catch (e: ActivityNotFoundException) { say(getString(R.string.no_file_picker)) }
    }

    @Deprecated("Deprecated in Java")
    override fun onActivityResult(requestCode: Int, resultCode: Int, data: Intent?) {
        super.onActivityResult(requestCode, resultCode, data)
        if (requestCode != PICK || resultCode != RESULT_OK || data == null) return
        val uris = data.clipData?.let { c -> (0 until c.itemCount).map { c.getItemAt(it).uri } } ?: listOfNotNull(data.data)
        if (uris.isEmpty()) return
        val into = path
        say("")
        work(resources.getQuantityString(R.plurals.uploading, uris.size, uris.size)) {
            val saved = withContext(Dispatchers.IO) { uris.map { upload(it) } }.let { files -> session.api { rest, c -> rest.upload(c, into, files) } }
            Toast.makeText(this, resources.getQuantityString(R.plurals.uploaded, saved.size, saved.size), Toast.LENGTH_SHORT).show()
            if (path == into) load()
        }
    }

    private fun upload(uri: Uri): Upload = uploadOf(this, uri)

    companion object {
        const val COLOR = 0xFFEA650A.toInt()
        private const val PICK = 7

        /** A document the user picked, as a file to send: its name and size as its provider gives them. */
        fun uploadOf(ctx: android.content.Context, uri: Uri): Upload {
            var name = ""
            var size = -1L
            ctx.contentResolver.query(uri, arrayOf(OpenableColumns.DISPLAY_NAME, OpenableColumns.SIZE), null, null, null)?.use { c ->
                if (c.moveToFirst()) {
                    name = c.getString(0).orEmpty()
                    if (!c.isNull(1)) size = c.getLong(1)
                }
            }
            if (name.isEmpty()) name = uri.lastPathSegment?.substringAfterLast('/').orEmpty().ifEmpty { "file" }
            return Upload(name, ctx.contentResolver.getType(uri).orEmpty(), size) { ctx.contentResolver.openInputStream(uri) ?: throw java.io.IOException("cannot read $uri") }
        }
    }
}
