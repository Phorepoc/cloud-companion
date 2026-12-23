// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.Paint
import android.os.SystemClock
import android.text.InputType
import android.view.GestureDetector
import android.view.KeyEvent
import android.view.MotionEvent
import android.view.View
import android.view.inputmethod.BaseInputConnection
import android.view.inputmethod.EditorInfo
import android.view.inputmethod.InputConnection
import android.view.inputmethod.InputMethodManager
import android.widget.OverScroller
import com.bompotis.cloudcompanion.api.Focus
import com.bompotis.cloudcompanion.api.Hit
import com.bompotis.cloudcompanion.api.Layer
import com.bompotis.cloudcompanion.api.PageInfo
import com.bompotis.cloudcompanion.api.Region
import com.bompotis.cloudcompanion.api.Tile
import java.util.concurrent.Executors

/**
 * The cloud browser's page, drawn here: the tiles of the page with its layers on top (fixed, sticky, scroll boxes),
 * scrolled on this phone, with taps and typing sent to the server. The same rules as the web app's renderer
 * (web/src/renderer.ts): nothing here talks to the server except through [Link].
 *
 * Units: the server sends tiles, layers and regions in the pixels of its own render scale ("page units"); the view shows
 * a window of [windowW] page units across its whole width: one to one when that is the view's own width in pixels.
 */
class BrowserView(context: Context) : View(context) {
    /** What the view asks of the server. */
    interface Link {
        fun tap(layer: Int, x: Int, y: Int, scrollY: Int)
        fun scrolled(y: Int)
        fun text(text: String)
        fun key(name: String)
        fun select(region: Region)
    }

    var link: Link? = null
    /** The server's window in page units: its width is what the view's width shows, its height where the page's fixed parts sit. */
    var windowW = 360
        private set
    var windowH = 0
        private set

    fun window(w: Int, h: Int) { windowW = w; windowH = h; clamp(); invalidate() }

    private var page: PageInfo? = null
    private val tiles = HashMap<Int, HashMap<Long, Bitmap>>() // layer id -> (x, y) -> picture; layer 0 is the page
    private var layers: List<Layer> = emptyList()
    private var regions: List<Region> = emptyList()
    private var focus = Focus.NONE
    private var scrollPos = 0f
    private val local = HashMap<Int, Hit.Point>() // the scroll boxes' own scroll, by layer id
    private var highlight: Region? = null
    private var highlightAt = 0L
    private var epoch = 0 // tiles decoded for an earlier page are dropped

    private val decoder = Executors.newSingleThreadExecutor()
    private val paint = Paint(Paint.FILTER_BITMAP_FLAG)
    private val glow = Paint()
    private val scroller = OverScroller(context)
    private var flingLayer: Layer? = null
    private val report = Runnable { link?.scrolled(Math.round(scrollPos)) }

    init {
        isFocusable = true
        isFocusableInTouchMode = true
    }

    // ---- what the server sent ----

    fun onPage(p: PageInfo) {
        val old = page
        if (old == null || old.pid != p.pid || p.reset) {
            // another page, or the same one at another scale: its tiles are of no use
            drop()
            if (old == null || old.pid != p.pid || old.zoom != p.zoom) { scrollPos = 0f; local.clear(); scroller.forceFinished(true) }
        }
        page = p
        clamp()
        invalidate()
    }

    fun onTile(t: Tile) {
        if (t.pid != page?.pid) return
        val at = epoch
        decoder.execute {
            val bmp = BitmapFactory.decodeByteArray(t.data, 0, t.data.size) ?: return@execute
            post {
                if (at != epoch) { bmp.recycle(); return@post }
                tiles.getOrPut(t.layer) { HashMap() }.put(key(t.x, t.y), bmp)?.recycle()
                invalidate()
            }
        }
    }

    fun onLayers(list: List<Layer>) { layers = list; local.keys.retainAll(list.map { it.id }.toSet()); invalidate() }
    fun onRegions(list: List<Region>) { regions = list }

    /** What has the keyboard in the page: a text field brings this phone's keyboard up, anything else puts it away. */
    fun onFocus(f: Focus) {
        val was = focus
        focus = f
        val imm = context.getSystemService(InputMethodManager::class.java)
        if (typing()) {
            val other = was.id != f.id || was.kind != f.kind
            if (other || !hasFocus()) {
                requestFocus()
                imm.restartInput(this)
                imm.showSoftInput(this, 0)
            }
            // the field comes into view when it gets the keyboard and as it is typed in; the server names the focus with every
            // update, and one that says nothing new must not pull back a page the user has scrolled away from the field
            if (other || was.value != f.value) reveal()
        } else if (was.kind == "text" || was.kind == "textarea") {
            imm.hideSoftInputFromWindow(windowToken, 0)
        }
    }

    /** The view no longer shows a page (the connection went away): what it had is dropped. */
    fun clear() {
        page = null
        drop()
        layers = emptyList(); regions = emptyList(); focus = Focus.NONE
        scrollPos = 0f
        invalidate()
    }

    private fun drop() {
        epoch++
        tiles.values.forEach { m -> m.values.forEach { it.recycle() } }
        tiles.clear()
    }

    fun release() {
        drop()
        decoder.shutdownNow()
        removeCallbacks(report)
    }

    // ---- geometry ----

    private fun key(x: Int, y: Int): Long = (x.toLong() shl 32) or (y.toLong() and 0xffffffffL)
    // a window a few pixels narrower than the view (cut to what its scale divides) is shown as it is, not stretched over them
    private val scale: Float get() = if (windowW <= 0 || width <= 0 || width - windowW in 0..5) 1f else width.toFloat() / windowW
    private val winH: Float get() = if (windowH > 0) windowH.toFloat() else viewH
    private val viewH: Float get() = height / scale
    private fun maxScroll(): Float = maxOf(0f, (page?.h ?: 0) - viewH)
    private fun clamp() { scrollPos = scrollPos.coerceIn(0f, maxScroll()) }
    private fun typing() = focus.kind == "text" || focus.kind == "textarea"

    override fun onSizeChanged(w: Int, h: Int, oldw: Int, oldh: Int) {
        clamp()
        if (typing()) post { reveal() } // the keyboard took room: the field being typed in stays in view
    }

    // scrolls so that the focused field is in the window
    private fun reveal() {
        val r = regions.firstOrNull { it.id == focus.id } ?: return
        if (r.layer != 0) return
        val top = r.y - scrollPos
        if (top < 0 || top + r.h > viewH) {
            scrollPos = r.y - (viewH - r.h) / 2
            clamp()
            invalidate()
            scheduleReport()
        }
    }

    private fun scheduleReport() {
        removeCallbacks(report)
        postDelayed(report, 400)
    }

    // ---- drawing ----

    override fun onDraw(canvas: Canvas) {
        canvas.drawColor(Color.WHITE)
        val k = scale
        val vh = viewH
        canvas.save()
        canvas.scale(k, k)
        tiles[0]?.forEach { (at, bmp) ->
            val x = (at shr 32).toInt()
            val y = at.toInt()
            if (y + bmp.height >= scrollPos && y <= scrollPos + vh) canvas.drawBitmap(bmp, x.toFloat(), y - scrollPos, paint)
        }
        for (l in layers.sortedWith(compareBy<Layer> { it.z }.thenBy { it.id })) {
            val m = tiles[l.id] ?: continue
            val ly = Hit.layerScreenY(l, scrollPos, vh, winH)
            canvas.save()
            canvas.clipRect(l.x.toFloat(), ly, (l.x + l.w).toFloat(), ly + l.h)
            val sx = if (l.kind == "scroll") local[l.id]?.x ?: l.sx.toFloat() else 0f
            val sy = if (l.kind == "scroll") local[l.id]?.y ?: l.sy.toFloat() else 0f
            m.forEach { (at, bmp) -> canvas.drawBitmap(bmp, l.x + (at shr 32).toInt() - sx, ly + at.toInt() - sy, paint) }
            canvas.restore()
        }
        // a short highlight of what was tapped: it answers the finger before the server does
        highlight?.let { r ->
            val age = SystemClock.uptimeMillis() - highlightAt
            if (age < 350) {
                Hit.regionRect(layers, r, scrollPos, local, vh, winH)?.let { b ->
                    glow.color = Color.argb((77 * (1 - age / 350f)).toInt(), 30, 120, 255)
                    canvas.drawRect(b.x, b.y, b.x + b.w, b.y + b.h, glow)
                }
                postInvalidateOnAnimation()
            } else highlight = null
        }
        canvas.restore()
    }

    // ---- touch: scrolling here, taps to the server ----

    private val gestures = GestureDetector(context, object : GestureDetector.SimpleOnGestureListener() {
        override fun onDown(e: MotionEvent): Boolean {
            scroller.forceFinished(true)
            return true
        }

        override fun onSingleTapUp(e: MotionEvent): Boolean {
            val k = scale
            val h = Hit.test(layers, regions, scrollPos, local, e.x / k, e.y / k, viewH, winH)
            val r = h.region
            if (r != null && r.kind == "select" && r.options.isNotEmpty()) { link?.select(r); return true }
            if (r != null) { highlight = r; highlightAt = SystemClock.uptimeMillis(); invalidate() }
            link?.tap(h.tapLayer, Math.round(h.tapX), Math.round(h.tapY), Math.round(scrollPos))
            return true
        }

        override fun onScroll(e1: MotionEvent?, e2: MotionEvent, dx: Float, dy: Float): Boolean {
            scrollBy(e2.x, e2.y, dx / scale, dy / scale)
            return true
        }

        override fun onFling(e1: MotionEvent?, e2: MotionEvent, vx: Float, vy: Float): Boolean {
            val box = boxAt(e2.x, e2.y)
            val s = box?.let { local[it.id] }
            flingLayer = if (box != null && s != null && s.y > 0f && s.y < maxOf(0, box.ch - box.h)) box else null
            val l = flingLayer
            if (l != null) scroller.fling(0, (local.getValue(l.id).y * scale).toInt(), 0, -vy.toInt(), 0, 0, 0, (maxOf(0, l.ch - l.h) * scale).toInt())
            else scroller.fling(0, (scrollPos * scale).toInt(), 0, -vy.toInt(), 0, 0, 0, (maxScroll() * scale).toInt())
            postInvalidateOnAnimation()
            return true
        }
    })

    private fun boxAt(px: Float, py: Float): Layer? {
        val h = Hit.test(layers, regions, scrollPos, local, px / scale, py / scale, viewH, winH)
        return layers.firstOrNull { it.id == h.layer && it.kind == "scroll" }
    }

    // a scroll box under the finger scrolls first; the page takes over at the box's end
    private fun scrollBy(px: Float, py: Float, dx: Float, dy: Float) {
        boxAt(px, py)?.let { l ->
            val s = local.getOrPut(l.id) { Hit.Point(l.sx.toFloat(), l.sy.toFloat()) }
            val nx = (s.x + dx).coerceIn(0f, maxOf(0, maxOf(l.cw, l.w) - l.w).toFloat())
            val ny = (s.y + dy).coerceIn(0f, maxOf(0, maxOf(l.ch, l.h) - l.h).toFloat())
            val moved = nx != s.x || ny != s.y
            s.x = nx; s.y = ny
            if (moved) { invalidate(); return }
        }
        val before = scrollPos
        scrollPos += dy
        clamp()
        if (scrollPos != before) { invalidate(); scheduleReport() }
    }

    override fun computeScroll() {
        if (!scroller.computeScrollOffset()) return
        val y = scroller.currY / scale
        val l = flingLayer
        if (l != null) local.getOrPut(l.id) { Hit.Point(l.sx.toFloat(), l.sy.toFloat()) }.y = y
        else { scrollPos = y; clamp(); scheduleReport() }
        postInvalidateOnAnimation()
    }

    @Suppress("ClickableViewAccessibility")
    override fun onTouchEvent(event: MotionEvent): Boolean = gestures.onTouchEvent(event)

    // ---- typing: this phone's keyboard writes into the page's field ----

    override fun onCheckIsTextEditor() = typing()

    override fun onCreateInputConnection(out: EditorInfo): InputConnection? {
        if (!typing()) return null
        // no suggestions and no composing: each letter goes to the page as it is typed
        out.inputType = when {
            focus.type == "number" || focus.inputMode == "numeric" || focus.inputMode == "decimal" -> InputType.TYPE_CLASS_NUMBER or InputType.TYPE_NUMBER_FLAG_DECIMAL or InputType.TYPE_NUMBER_FLAG_SIGNED
            focus.type == "tel" || focus.inputMode == "tel" -> InputType.TYPE_CLASS_PHONE
            focus.type == "password" -> InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_VARIATION_PASSWORD
            focus.kind == "textarea" -> InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_MULTI_LINE or InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS or InputType.TYPE_TEXT_VARIATION_VISIBLE_PASSWORD
            else -> InputType.TYPE_CLASS_TEXT or InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS or InputType.TYPE_TEXT_VARIATION_VISIBLE_PASSWORD
        }
        val action = when (focus.enter.ifEmpty { if (focus.type == "search") "search" else "" }) {
            "search" -> EditorInfo.IME_ACTION_SEARCH
            "send" -> EditorInfo.IME_ACTION_SEND
            "next" -> EditorInfo.IME_ACTION_NEXT
            "done" -> EditorInfo.IME_ACTION_DONE
            else -> if (focus.kind == "textarea") EditorInfo.IME_ACTION_NONE else EditorInfo.IME_ACTION_GO
        }
        out.imeOptions = action or EditorInfo.IME_FLAG_NO_EXTRACT_UI or EditorInfo.IME_FLAG_NO_FULLSCREEN
        return object : BaseInputConnection(this, false) {
            private var composing = ""

            // what the keyboard is still composing is already in the page: only the difference is sent
            private fun put(next: String) {
                val same = composing.commonPrefixWith(next).length
                repeat(composing.codePointCount(same, composing.length)) { link?.key("Backspace") }
                write(next.substring(same))
            }

            override fun commitText(text: CharSequence, newCursorPosition: Int): Boolean { put(text.toString()); composing = ""; return true }
            override fun setComposingText(text: CharSequence, newCursorPosition: Int): Boolean { put(text.toString()); composing = text.toString(); return true }
            override fun finishComposingText(): Boolean { composing = ""; return true }
            override fun deleteSurroundingText(before: Int, after: Int): Boolean {
                repeat(before) { link?.key("Backspace") }
                repeat(after) { link?.key("Delete") }
                return true
            }
            override fun sendKeyEvent(event: KeyEvent): Boolean = if (event.action == KeyEvent.ACTION_DOWN) key(event) else true
            override fun performEditorAction(actionCode: Int): Boolean { link?.key("Enter"); return true }
        }
    }

    private fun write(text: String) {
        // a line break is the Enter key; the text between goes as text
        text.split('\n').forEachIndexed { i, part ->
            if (i > 0) link?.key("Enter")
            if (part.isNotEmpty()) link?.text(part)
        }
    }

    private fun key(event: KeyEvent): Boolean {
        val name = when (event.keyCode) {
            KeyEvent.KEYCODE_DEL -> "Backspace"
            KeyEvent.KEYCODE_FORWARD_DEL -> "Delete"
            KeyEvent.KEYCODE_ENTER, KeyEvent.KEYCODE_NUMPAD_ENTER -> "Enter"
            KeyEvent.KEYCODE_DPAD_LEFT -> "ArrowLeft"
            KeyEvent.KEYCODE_DPAD_RIGHT -> "ArrowRight"
            KeyEvent.KEYCODE_ESCAPE -> "Escape"
            else -> null
        }
        if (name != null) { link?.key(name); return true }
        val c = event.unicodeChar
        if (c >= 32) { link?.text(String(Character.toChars(c))); return true }
        return false
    }

    /** A keyboard attached to the phone types into the page's field as well. */
    override fun onKeyDown(keyCode: Int, event: KeyEvent): Boolean = (typing() && key(event)) || super.onKeyDown(keyCode, event)
}
