// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.content.ActivityNotFoundException
import android.content.Context
import android.content.Intent
import android.graphics.Typeface
import android.net.Uri
import android.os.Bundle
import android.text.Html
import android.text.format.DateFormat
import android.text.method.LinkMovementMethod
import android.view.View
import android.view.ViewGroup
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import androidx.recyclerview.widget.LinearLayoutManager
import androidx.recyclerview.widget.RecyclerView
import com.bompotis.cloudcompanion.R
import com.bompotis.cloudcompanion.api.Access
import com.bompotis.cloudcompanion.api.ApiException
import com.bompotis.cloudcompanion.api.Feeds
import com.bompotis.cloudcompanion.api.Post
import com.bompotis.cloudcompanion.api.Session
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch
import java.time.Instant
import java.time.ZoneId
import java.util.Date

/** The feeds, their posts and the read and starred marks, as last loaded: shared by the lists and the reader. */
object FeedsStore {
    const val ALL = "all"
    const val STARRED = "starred"
    var feeds: Feeds = Feeds(emptyList(), emptyList(), emptyMap())
    var read: Set<String> = emptySet()
    var starred: Set<String> = emptySet()

    fun unread(p: Post) = p.id !in read
    fun postsOf(feed: String): List<Post> = when (feed) {
        ALL -> feeds.posts
        STARRED -> feeds.posts.filter { it.id in starred }
        else -> feeds.posts.filter { it.feedUrl == feed }
    }
    fun unreadOf(feed: String): Int = postsOf(feed).count { unread(it) }

    /** Marks posts here at once and on the server after; [failed] is told what the server said if it refused. */
    fun mark(scope: CoroutineScope, session: Session, op: String, ids: List<String>, failed: (String) -> Unit) {
        if (ids.isEmpty() || !session.access.may("feeds", Access.CHANGE)) return // the marks are the same on every device: they change where that is allowed
        when (op) {
            "read" -> read = read + ids
            "unread" -> read = read - ids.toSet()
            "star" -> starred = starred + ids
            "unstar" -> starred = starred - ids.toSet()
        }
        scope.launch {
            try { session.api { rest, c -> rest.markPosts(c, op, ids) } } catch (e: CancellationException) { throw e } catch (e: ApiException) { failed(e.message.orEmpty()) }
        }
    }

    // each feed its own colour, the same one as in the web app
    private val TINTS = intArrayOf(0xFFFF6A00.toInt(), 0xFF2FA8CC.toInt(), 0xFF7A3FD0.toInt(), 0xFF3D9A36.toInt(), 0xFFD6222A.toInt(), 0xFF0067BC.toInt(), 0xFFC2185B.toInt(), 0xFF8A6D1F.toInt())
    fun tintOf(url: String): Int {
        var h = 7L
        var i = 0
        while (i < url.length) { val cp = url.codePointAt(i); h = (h * 31 + url[i].code) and 0xFFFFFFFFL; i += Character.charCount(cp) }
        return TINTS[(h % TINTS.size).toInt()]
    }

    fun whenText(ctx: Context, iso: String): String {
        val t = try { Instant.parse(iso) } catch (e: Exception) { return "" }
        val date = Date(t.toEpochMilli())
        val today = t.atZone(ZoneId.systemDefault()).toLocalDate() == java.time.LocalDate.now()
        return if (today) DateFormat.getTimeFormat(ctx).format(date) else DateFormat.getDateFormat(ctx).format(date) + " " + DateFormat.getTimeFormat(ctx).format(date)
    }
}

/**
 * Feeds, as the web app's page: the owner's feeds with their unread posts, the posts of one feed (or of all, or the
 * starred ones), and the reader. Read and starred marks are the server's: the web app and every phone agree.
 */
class FeedsActivity : Screen() {
    override val needs = listOf("feeds")
    private lateinit var header: Ui.Header
    private lateinit var markAll: TextView
    private lateinit var problem: TextView
    private lateinit var note: TextView
    private val adapter = Adapter()
    private var feed = "" // "": the list of feeds; otherwise the feed whose posts are shown
    private var rows: List<Any> = emptyList()
    private var loaded = false
    private var loading: Job? = null

    private class Source(val id: String, val title: String, val color: Int, val unread: Int, val count: Int, val error: String, val updated: String)

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val d = { v: Int -> Ui.dp(this, v) }
        feed = savedInstanceState?.getString("feed").orEmpty()
        header = Ui.Header(this, getString(R.string.feeds), COLOR)
        markAll = header.action(getString(R.string.mark_all_read)) {
            FeedsStore.mark(scope, session, "read", FeedsStore.postsOf(feed).filter { FeedsStore.unread(it) }.map { it.id }) { say(it); load() }
            render()
        }
        header.action(getString(R.string.refresh)) { load() }
        val box = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        fun margins() = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { setMargins(d(12), d(10), d(12), d(4)) }
        problem = Ui.banner(this)
        box.addView(problem, margins())
        note = Ui.banner(this, error = false)
        box.addView(note, margins())
        val list = RecyclerView(this).apply {
            layoutManager = LinearLayoutManager(this@FeedsActivity)
            adapter = this@FeedsActivity.adapter
            itemAnimator = null
            clipToPadding = false
        }
        box.addView(list, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, 0, 1f))
        page(header, box, list)
        loaded = FeedsStore.feeds.feeds.isNotEmpty()
        render()
    }

    override fun onSaveInstanceState(outState: Bundle) {
        super.onSaveInstanceState(outState)
        outState.putString("feed", feed)
    }

    // back from the reader: the post it showed is read now
    override fun onStart() {
        super.onStart()
        render()
    }

    override fun onOnline() = load()

    // Back goes from a feed's posts to the feeds, and leaves from there
    override fun onBack() { feed = ""; render() }

    private fun load() {
        if (loading?.isActive == true) return
        loading = scope.launch {
            try {
                val (f, m) = session.api { rest, c -> rest.feeds(c) to rest.feedMarks(c) }
                FeedsStore.feeds = f
                FeedsStore.read = m.read
                FeedsStore.starred = m.starred
                loaded = true
                say("")
            } catch (e: CancellationException) {
                throw e
            } catch (e: ApiException) {
                say(getString(R.string.could_not_load, e.message.orEmpty()))
            }
            render()
        }
    }

    private fun say(message: String) {
        problem.text = message
        problem.visibility = if (message.isEmpty()) View.GONE else View.VISIBLE
    }

    private fun title(of: String): String = when (of) {
        FeedsStore.ALL -> getString(R.string.all_posts)
        FeedsStore.STARRED -> getString(R.string.starred)
        else -> FeedsStore.feeds.feeds.firstOrNull { it.url == of }?.title?.ifEmpty { of } ?: of
    }

    override fun onAccess() = render()

    private fun render() {
        val f = FeedsStore.feeds
        ownBack(feed.isNotEmpty())
        if (feed.isEmpty()) {
            header.title.text = getString(R.string.feeds)
            markAll.visibility = View.GONE
            val out = ArrayList<Any>()
            if (f.feeds.isNotEmpty()) {
                out += Source(FeedsStore.ALL, getString(R.string.all_posts), COLOR, FeedsStore.unreadOf(FeedsStore.ALL), f.posts.size, "", "")
                if (FeedsStore.starred.isNotEmpty()) out += Source(FeedsStore.STARRED, getString(R.string.starred), 0xFFE0A400.toInt(), 0, FeedsStore.postsOf(FeedsStore.STARRED).size, "", "")
                for (s in f.feeds) {
                    val posts = FeedsStore.postsOf(s.url)
                    out += Source(s.url, s.title.ifEmpty { s.url }, FeedsStore.tintOf(s.url), posts.count { FeedsStore.unread(it) }, posts.size, f.errors[s.url].orEmpty(),
                        posts.maxOfOrNull { it.published }?.let { FeedsStore.whenText(this, it) }.orEmpty())
                }
            }
            rows = out
            note.text = getString(if (mayChange("feeds")) R.string.no_feeds_owner else R.string.no_feeds)
            note.visibility = if (loaded && f.feeds.isEmpty()) View.VISIBLE else View.GONE
        } else {
            header.title.text = title(feed)
            val posts = FeedsStore.postsOf(feed)
            markAll.visibility = if (mayChange("feeds") && posts.any { FeedsStore.unread(it) }) View.VISIBLE else View.GONE
            rows = posts
            note.text = getString(R.string.no_posts)
            note.visibility = if (posts.isEmpty()) View.VISIBLE else View.GONE
        }
        adapter.notifyDataSetChanged()
    }

    private class Holder(val row: Ui.Row) : RecyclerView.ViewHolder(row.view) {
        val star = row.button("star", "") {} as ImageView
    }

    private inner class Adapter : RecyclerView.Adapter<Holder>() {
        override fun getItemCount() = rows.size
        override fun onCreateViewHolder(parent: ViewGroup, viewType: Int) = Holder(Ui.Row(parent.context))

        override fun onBindViewHolder(holder: Holder, position: Int) {
            val row = holder.row
            when (val it = rows[position]) {
                is Source -> {
                    row.picture.visibility = View.VISIBLE
                    // a feed is known by its letter and colour, as in the web app; the two lists over them by their signs
                    row.picture.setImageDrawable(when (it.id) {
                        FeedsStore.ALL -> Ui.glyph(it.color, "rss")
                        FeedsStore.STARRED -> Ui.glyph(it.color, "star")
                        else -> Ui.letters(it.title.take(1).uppercase(), it.color)
                    })
                    val sub = when {
                        it.error.isNotEmpty() -> getString(R.string.feed_error, it.error)
                        it.id == FeedsStore.STARRED -> resources.getQuantityString(R.plurals.post_count, it.count, it.count)
                        it.unread > 0 -> resources.getQuantityString(R.plurals.unread_posts, it.unread, it.unread)
                        else -> getString(R.string.all_read)
                    }
                    row.set(it.title, sub, it.updated)
                    row.title.typeface = if (it.unread > 0) Ui.bold else Ui.regular
                    row.sub.setTextColor(if (it.error.isNotEmpty()) Ui.NEGATIVE else Ui.SECONDARY)
                    holder.star.visibility = View.GONE
                    row.line.setOnClickListener { _ -> feed = it.id; render() }
                }
                is Post -> {
                    val unread = FeedsStore.unread(it)
                    val starred = it.id in FeedsStore.starred
                    row.picture.visibility = View.GONE
                    row.set(it.title.ifEmpty { getString(R.string.no_title) }, it.feed + " · " + FeedsStore.whenText(this@FeedsActivity, it.published))
                    row.title.typeface = if (unread) Ui.bold else Ui.regular
                    row.title.setTextColor(if (unread) Ui.TEXT else 0xFF5A5A5A.toInt())
                    row.title.maxLines = 2
                    row.sub.setTextColor(if (unread) 0xFFD96A00.toInt() else Ui.SECONDARY)
                    holder.star.visibility = if (mayChange("feeds")) View.VISIBLE else View.GONE
                    holder.star.setImageDrawable(Icons.drawable("star", if (starred) 0xFFE0A400.toInt() else 0xFFBDBDBD.toInt()))
                    holder.star.contentDescription = getString(if (starred) R.string.unstar else R.string.star)
                    holder.star.setOnClickListener { _ -> FeedsStore.mark(scope, session, if (starred) "unstar" else "star", listOf(it.id)) { m -> say(m); load() }; render() }
                    row.line.setOnClickListener { _ ->
                        FeedsStore.mark(scope, session, "read", listOf(it.id)) { m -> say(m) }
                        startActivity(Intent(this@FeedsActivity, PostActivity::class.java).putExtra("id", it.id))
                    }
                }
            }
        }
    }

    companion object {
        const val COLOR = 0xFFFF8500.toInt()
    }
}

/** The reader: one post's own text, here in the app (its page opens only when asked for). */
class PostActivity : Screen() {
    override val needs = listOf("feeds")
    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val d = { v: Int -> Ui.dp(this, v) }
        val post = FeedsStore.feeds.posts.firstOrNull { it.id == intent.getStringExtra("id") }
        if (post == null) { finish(); return }
        val header = Ui.Header(this, post.feed, FeedsActivity.COLOR)
        val problem = Ui.banner(this)
        lateinit var star: TextView
        fun label() { star.setText(if (post.id in FeedsStore.starred) R.string.starred_one else R.string.star) }
        star = header.action("") {
            FeedsStore.mark(scope, session, if (post.id in FeedsStore.starred) "unstar" else "star", listOf(post.id)) { problem.text = it; problem.visibility = View.VISIBLE }
            label()
        }
        label()
        only(star) { mayChange("feeds") }
        only(header.action(getString(R.string.mark_unread)) {
            FeedsStore.mark(scope, session, "unread", listOf(post.id)) {}
            finish()
        }) { mayChange("feeds") }
        val col = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(d(16), d(16), d(16), d(24)) }
        col.addView(problem)
        col.addView(Ui.text(this, 22f, Ui.TEXT, Ui.bold).apply { text = post.title.ifEmpty { getString(R.string.no_title) }; setLineSpacing(0f, 1.1f); setTextIsSelectable(true) })
        col.addView(Ui.text(this, 13f, Ui.SECONDARY).apply { text = post.feed + " · " + FeedsStore.whenText(context, post.published); setPadding(0, d(6), 0, d(14)) })
        // the post's own text, as text: no page, no script, and no picture is fetched from its site
        val body = post.html.ifEmpty { post.summary }.replace(Regex("<li(\\s[^>]*)?>", RegexOption.IGNORE_CASE), "$0&nbsp;") // a list's mark stands clear of its text
        col.addView(Ui.text(this, 16f).apply {
            text = Html.fromHtml(body, Html.FROM_HTML_MODE_LEGACY, { null }, null).trim()
            setLineSpacing(0f, 1.3f)
            setLinkTextColor(Ui.BLUE)
            movementMethod = LinkMovementMethod.getInstance()
            typeface = Typeface.create(Ui.regular, Typeface.NORMAL)
        })
        if (Regex("^https?://").containsMatchIn(post.link)) {
            col.addView(Ui.button(this, getString(R.string.open_in_browser)).apply {
                setOnClickListener {
                    try { startActivity(Intent(Intent.ACTION_VIEW, Uri.parse(post.link))) } catch (e: ActivityNotFoundException) { problem.setText(R.string.no_browser); problem.visibility = View.VISIBLE }
                }
            }, LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { topMargin = d(20) })
        }
        val scroll = ScrollView(this).apply { addView(col); clipToPadding = false }
        page(header, scroll)
    }
}
