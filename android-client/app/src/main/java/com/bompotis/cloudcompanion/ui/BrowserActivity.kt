// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.app.AlertDialog
import android.graphics.Color
import android.graphics.drawable.GradientDrawable
import android.net.Uri
import android.os.Bundle
import android.text.InputType
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.view.WindowInsets
import android.view.inputmethod.EditorInfo
import android.view.inputmethod.InputMethodManager
import android.widget.EditText
import android.widget.FrameLayout
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.ProgressBar
import android.widget.TextView
import android.widget.Toast
import com.bompotis.cloudcompanion.R
import com.bompotis.cloudcompanion.api.BrowserWindow
import com.bompotis.cloudcompanion.api.Focus
import com.bompotis.cloudcompanion.api.Frame
import com.bompotis.cloudcompanion.api.Layer
import com.bompotis.cloudcompanion.api.PageDialog
import com.bompotis.cloudcompanion.api.PageInfo
import com.bompotis.cloudcompanion.api.Region
import com.bompotis.cloudcompanion.api.Session
import com.bompotis.cloudcompanion.api.Tile
import com.bompotis.cloudcompanion.api.bool
import com.bompotis.cloudcompanion.api.int
import com.bompotis.cloudcompanion.api.maps
import com.bompotis.cloudcompanion.api.str

/**
 * The cloud browser: Firefox on the server lays each page out for this phone's screen and sends it as pictures
 * (docs/browser.md, "Use Browser on older phones"; the frames of web/src/pheclient.ts). The page scrolls here; taps,
 * typing, Back, Forward and addresses go to the server.
 */
class BrowserActivity : Screen(), BrowserView.Link {
    override val needs = listOf("browser")
    private lateinit var view: BrowserView
    private lateinit var url: EditText
    private lateinit var back: ImageView
    private lateinit var forward: ImageView
    private lateinit var progress: ProgressBar
    private lateinit var problem: TextView
    private lateinit var start: TextView
    private val prefs by lazy { getSharedPreferences("browser", MODE_PRIVATE) }

    private var opened = false       // the server has this device's view
    private var sentW = 0            // the window the server was last told, in its pixels
    private var sentH = 0
    private var page: PageInfo? = null
    private var keyboard = false
    private var sentZoom = 100       // the scale the server was last asked for, in percent
    private var plain = false        // the server refused the scale: pages are asked for at 100%
    private var wanted = ""          // an address typed before the view was open
    private var dialog: AlertDialog? = null

    override fun onCreate(savedInstanceState: Bundle?) {
        super.onCreate(savedInstanceState)
        val d = { v: Int -> Ui.dp(this, v) }
        // the bar: Back, Forward, Reload and the address, in the Browser's colour; no title, the room is the page's
        val header = Ui.Header(this, "", COLOR)
        header.view.removeAllViews()
        header.view.minimumHeight = d(52)
        header.view.setPadding(d(6), d(6), d(8), d(6))
        fun tool(glyph: String, label: Int, action: () -> Unit) = ImageView(this).apply {
            setImageDrawable(Icons.drawable(glyph, Color.WHITE))
            contentDescription = getString(label)
            setPadding(d(8), d(8), d(8), d(8))
            setOnClickListener { action() }
        }.also { header.view.addView(it, LinearLayout.LayoutParams(d(40), d(40))) }
        back = tool("back", R.string.back) { navigate(action = "back") }
        forward = tool("chevron-right", R.string.forward) { navigate(action = "forward") }
        tool("refresh", R.string.reload) { navigate(action = "reload") }
        url = EditText(this).apply {
            id = R.id.field_url
            hint = getString(R.string.address_or_search)
            contentDescription = hint
            inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_URI
            imeOptions = EditorInfo.IME_ACTION_GO or EditorInfo.IME_FLAG_NO_EXTRACT_UI
            setSingleLine()
            setSelectAllOnFocus(true)
            textSize = 15f
            setTextColor(Ui.TEXT)
            setHintTextColor(Ui.SECONDARY)
            typeface = Ui.regular
            background = GradientDrawable().apply { setColor(Color.WHITE); cornerRadius = d(8).toFloat() }
            setPadding(d(10), d(7), d(10), d(7))
            setOnEditorActionListener { _, id, _ -> if (id == EditorInfo.IME_ACTION_GO) { go(text.toString()); true } else false }
        }
        header.view.addView(url, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f).apply { marginStart = d(4) })

        // the page fills the room; the progress line, a problem and the start note lie over it, so the page keeps its size
        val box = FrameLayout(this).apply { setBackgroundColor(Color.WHITE) }
        view = BrowserView(this).apply { link = this@BrowserActivity }
        box.addView(view, FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.MATCH_PARENT))
        start = Ui.text(this, 15f, Ui.SECONDARY).apply { setText(R.string.browser_start); gravity = Gravity.CENTER_HORIZONTAL; setPadding(d(24), d(40), d(24), 0); visibility = View.GONE }
        box.addView(start, FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT))
        progress = ProgressBar(this, null, android.R.attr.progressBarStyleHorizontal).apply { isIndeterminate = true; visibility = View.INVISIBLE }
        box.addView(progress, FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, d(3)))
        problem = Ui.banner(this)
        box.addView(problem, FrameLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { setMargins(d(12), d(8), d(12), d(8)) })
        page(header, box, box)
        // the page is laid out for the view without the keyboard: the keyboard only covers part of it
        view.addOnLayoutChangeListener { v, _, _, _, _, _, _, _, _ ->
            keyboard = v.rootWindowInsets?.isVisible(WindowInsets.Type.ime()) == true
            if (!keyboard) v.post { size() }
        }
        tools()
    }

    override fun onDestroy() {
        dialog?.dismiss()
        view.release()
        super.onDestroy()
    }

    override fun onSession() {
        super.onSession()
        if (session.status != Session.Status.ONLINE && opened) {
            // the server closed this device's views with the connection: the page is opened again when it is back
            opened = false
            progress.visibility = View.INVISIBLE
        }
    }

    override fun onOnline() { view.post { size() } }

    // ---- the window: the server lays pages out for it ----

    /** Tells the server the window and the scale for this view ([BrowserWindow]). */
    private fun size() {
        if (session.status != Session.Status.ONLINE || view.width == 0 || view.height == 0 || keyboard) return
        val win = BrowserWindow.of(view.width, view.height, resources.displayMetrics.density, !plain && "zoom" in session.features, "tall" in session.features)
        val w = win.width
        val h = win.height
        val zoom = win.zoom
        // the site a phone gets, whichever way it is held: turning it must not load the page again as on a desktop
        val site = if (resources.configuration.smallestScreenWidthDp < 600) "mobile" else ""
        if (!opened) {
            val url = wanted.ifEmpty { prefs.getString("url", "").orEmpty() }
            start.visibility = if (url.isEmpty()) View.VISIBLE else View.GONE
            if (url.isEmpty()) return // nothing to show yet: the first address opens the view
            opened = true
            wanted = ""
            page = null
            view.clear() // a new connection numbers its pages from the start: what was shown is not this page
            view.window(w, h)
            session.view = 1
            say("")
            loading(true)
            for ((type, fields) in win.opening(url, site, "openzoom" in session.features)) session.send(type, fields)
        } else if (w != sentW || h != sentH || zoom != sentZoom) {
            loading(true)
            view.window(w, h)
            if (zoom != sentZoom) session.send("zoom", mapOf("pct" to zoom))
            session.send("viewport", mapOf("width" to w, "height" to h, "site" to site))
        }
        sentW = w; sentH = h; sentZoom = zoom
    }

    /**
     * Is the page that is arriving drawn at the scale asked for? On a server that does not take the scale with the page,
     * a view opens at the plain scale and is drawn again at this screen's a moment later: the first, laid out for a window
     * several times as wide, is not shown.
     */
    private fun scaled() = (page?.zoom ?: 0).coerceAtLeast(100) == sentZoom

    // ---- what the server sent ----

    override fun onFrame(frame: Frame) {
        val v = frame.int("v")
        when (frame.str("t")) {
            "page" -> if (v <= 1) PageInfo.of(frame).let { p ->
                page = p
                if (!url.hasFocus()) url.setText(if (p.url == "about:blank") "" else p.url)
                if (p.url.isNotEmpty() && p.url != "about:blank") prefs.edit().putString("url", p.url).apply()
                loading(true)
                tools()
                if (scaled()) view.onPage(p)
            }
            "tile" -> if (v <= 1 && scaled()) view.onTile(Tile.of(frame))
            "layers" -> if (v <= 1 && scaled()) view.onLayers(frame.maps("list").map(Layer::of))
            "regions" -> if (v <= 1 && scaled()) view.onRegions(frame.maps("list").map(Region::of))
            "focus" -> if (v <= 1 && scaled()) view.onFocus(Focus.of(frame))
            "done" -> if (v <= 1 && !frame.bool("more") && scaled()) { loading(false); say("") }
            "dialog" -> ask(PageDialog.of(frame))
            "download" -> Toast.makeText(this, getString(R.string.download_saved, frame.str("name").ifEmpty { frame.str("url") }), Toast.LENGTH_LONG).show()
            "error" -> if (opened && page != null && !scaled() && !plain) {
                plain = true // the server did not take the scale: the page is shown at its plain one, laid out for this window
                size()
            } else { loading(false); say(friendly(frame.str("msg"))) }
        }
    }

    private fun friendly(message: String) = when {
        message.contains("browser is not set up") -> getString(R.string.browser_not_set_up)
        message.contains("no page to go to") -> ""
        else -> message
    }

    private fun say(message: String) {
        problem.text = message
        problem.visibility = if (message.isEmpty()) View.GONE else View.VISIBLE
    }

    private fun loading(on: Boolean) { progress.visibility = if (on) View.VISIBLE else View.INVISIBLE }

    private fun tools() {
        back.alpha = if (page?.back == true) 1f else 0.4f
        forward.alpha = if (page?.fwd == true) 1f else 0.4f
    }

    // ---- what the user does ----

    /** An address as typed: a web address is opened, anything else is searched for (as the web app's address field). */
    private fun go(typed: String) {
        var u = typed.trim()
        if (u.isEmpty()) return
        if (!Regex("^[a-z][a-z0-9+.-]*:", RegexOption.IGNORE_CASE).containsMatchIn(u)) {
            u = if (u.contains(Regex("\\s")) || !u.contains('.')) "https://duckduckgo.com/?q=" + Uri.encode(u) else "https://$u"
        }
        getSystemService(InputMethodManager::class.java).hideSoftInputFromWindow(url.windowToken, 0)
        url.clearFocus()
        url.setText(u)
        navigate(url = u)
    }

    private fun navigate(url: String = "", action: String = "") {
        if (action == "back" && page?.back != true || action == "forward" && page?.fwd != true) return
        say("")
        if (!opened) { // the first address of this visit opens the view
            if (url.isNotEmpty()) { wanted = url; size() }
            return
        }
        if (session.send("navigate", if (url.isNotEmpty()) mapOf("url" to url) else mapOf("action" to action))) loading(true)
    }

    // input is for a page that is open: before the first address there is nothing to tap or type into
    private fun input(kind: String, vararg fields: Pair<String, Any?>) {
        if (opened) session.send("input", mapOf("kind" to kind, *fields))
    }

    override fun tap(layer: Int, x: Int, y: Int, scrollY: Int) {
        if (url.hasFocus()) url.clearFocus()
        input("tap", "layer" to layer, "x" to x, "y" to y, "sy" to scrollY)
    }

    override fun scrolled(y: Int) = input("scroll", "y" to y)
    override fun text(text: String) = input("text", "text" to text)
    override fun key(name: String) = input("key", "text" to name)

    /** A page's list of choices is offered as this phone's own. */
    override fun select(region: Region) {
        val labels = region.options.map { it.label }.toTypedArray()
        AlertDialog.Builder(this)
            .setSingleChoiceItems(labels, region.options.indexOfFirst { it.selected }) { d, i ->
                input("select", "id" to region.id, "index" to i)
                d.dismiss()
            }.show()
    }

    /** The page (or Firefox) asks something: an alert, a question, a text, a sign-in, a certificate it does not trust. */
    private fun ask(d: PageDialog) {
        fun reply(ok: Boolean, text: String = "", pass: String = "") {
            session.send("dialogreply", mapOf("id" to d.id, "ok" to ok, "text" to text, "pass" to pass))
        }
        val pad = Ui.dp(this, 20)
        val fields = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(pad, 0, pad, 0) }
        val first = EditText(this).apply { setText(d.default); if (d.kind == "auth") setHint(R.string.username) }
        val second = EditText(this).apply { setHint(R.string.password); inputType = InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_PASSWORD }
        if (d.kind == "prompt" || d.kind == "auth") fields.addView(first)
        if (d.kind == "auth") fields.addView(second)
        val b = AlertDialog.Builder(this).setMessage(d.message.ifEmpty { getString(R.string.page_asks) })
            .setPositiveButton(if (d.kind == "cert") R.string.continue_anyway else android.R.string.ok) { _, _ -> reply(true, first.text.toString(), second.text.toString()) }
            .setOnCancelListener { reply(false) }
        if (fields.childCount > 0) b.setView(fields)
        if (d.kind != "alert") b.setNegativeButton(android.R.string.cancel) { _, _ -> reply(false) }
        dialog = b.show()
    }

    private companion object {
        const val COLOR = 0xFF4591FF.toInt()
    }
}
