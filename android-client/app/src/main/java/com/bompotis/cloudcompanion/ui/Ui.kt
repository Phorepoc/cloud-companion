// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.app.Activity
import android.content.Context
import android.content.res.ColorStateList
import android.content.res.Resources
import android.graphics.Canvas
import android.graphics.Color
import android.graphics.ColorFilter
import android.graphics.LinearGradient
import android.graphics.Matrix
import android.graphics.Outline
import android.graphics.Paint
import android.graphics.Path
import android.graphics.PixelFormat
import android.graphics.Rect
import android.graphics.Shader
import android.graphics.Typeface
import android.graphics.drawable.ColorDrawable
import android.graphics.drawable.Drawable
import android.graphics.drawable.GradientDrawable
import android.graphics.drawable.LayerDrawable
import android.graphics.drawable.RippleDrawable
import android.text.InputType
import android.text.TextUtils
import android.util.AttributeSet
import android.util.TypedValue
import android.view.Gravity
import android.view.View
import android.view.ViewGroup
import android.view.ViewOutlineProvider
import android.view.WindowInsets
import android.view.WindowInsetsController
import android.widget.EditText
import android.widget.LinearLayout
import android.widget.TextView
import androidx.core.graphics.PathParser
import com.bompotis.cloudcompanion.R
import com.bompotis.etesian.toolbar.EtesianToolbar
import org.xmlpull.v1.XmlPullParser

/** The N9 palette and the small view helpers every screen uses, as the other Etesian apps for Android have them. */
object Ui {
    const val WINDOW = 0xFFE9E9E9.toInt()
    const val LIST = 0xFFF4F4F4.toInt()
    const val TEXT = 0xFF191919.toInt()
    const val SECONDARY = 0xFF8C8C8C.toInt()
    const val SEPARATOR = 0xFFD6D6D6.toInt()
    const val BLUE = 0xFF00A5E5.toInt()
    const val NEGATIVE = 0xFFB3261E.toInt()
    const val BRAND = 0xFF0B5CAD.toInt()

    val regular: Typeface by lazy { Typeface.create("etesian-text", Typeface.NORMAL) }
    val light: Typeface by lazy { Typeface.create(regular, 300, false) }
    val bold: Typeface by lazy { Typeface.create(regular, 700, false) }

    fun dp(ctx: Context, v: Int): Int = (v * ctx.resources.displayMetrics.density + 0.5f).toInt()

    fun text(ctx: Context, sp: Float, color: Int = TEXT, face: Typeface = regular): TextView =
        TextView(ctx).apply {
            setTextSize(TypedValue.COMPLEX_UNIT_SP, sp)
            setTextColor(color)
            typeface = face
        }

    fun oneLine(t: TextView): TextView = t.apply { maxLines = 1; ellipsize = TextUtils.TruncateAt.END }

    fun separator(ctx: Context): View = View(ctx).apply {
        setBackgroundColor(SEPARATOR)
        layoutParams = LinearLayout.LayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, dp(ctx, 1))
    }

    /** The squircle on a 100 x 100 box: the N9 shape of every icon, avatar and thumbnail. */
    private const val SQUIRCLE = "M100.00 50.00L99.92 57.13L99.69 61.68L99.31 65.56L98.78 69.04L98.09 72.23L97.25 75.18L96.26 77.92L95.12 80.48L93.82 82.86L92.38 85.08L90.78 87.13L89.04 89.04L87.13 90.78L85.08 92.38L82.86 93.82L80.48 95.12L77.92 96.26L75.18 97.25L72.23 98.09L69.04 98.78L65.56 99.31L61.68 99.69L57.13 99.92L50.00 100.00L42.87 99.92L38.32 99.69L34.44 99.31L30.96 98.78L27.77 98.09L24.82 97.25L22.08 96.26L19.52 95.12L17.14 93.82L14.92 92.38L12.87 90.78L10.96 89.04L9.22 87.13L7.62 85.08L6.18 82.86L4.88 80.48L3.74 77.92L2.75 75.18L1.91 72.23L1.22 69.04L0.69 65.56L0.31 61.68L0.08 57.13L0.00 50.00L0.08 42.87L0.31 38.32L0.69 34.44L1.22 30.96L1.91 27.77L2.75 24.82L3.74 22.08L4.88 19.52L6.18 17.14L7.62 14.92L9.22 12.87L10.96 10.96L12.87 9.22L14.92 7.62L17.14 6.18L19.52 4.88L22.08 3.74L24.82 2.75L27.77 1.91L30.96 1.22L34.44 0.69L38.32 0.31L42.87 0.08L50.00 0.00L57.13 0.08L61.68 0.31L65.56 0.69L69.04 1.22L72.23 1.91L75.18 2.75L77.92 3.74L80.48 4.88L82.86 6.18L85.08 7.62L87.13 9.22L89.04 10.96L90.78 12.87L92.38 14.92L93.82 17.14L95.12 19.52L96.26 22.08L97.25 24.82L98.09 27.77L98.78 30.96L99.31 34.44L99.69 38.32L99.92 42.87Z"

    fun squirclePath(size: Float, left: Float = 0f, top: Float = 0f): Path = PathParser.createPathFromPathData(SQUIRCLE).apply {
        transform(Matrix().apply { setScale(size / 100f, size / 100f); postTranslate(left, top) })
    }

    /**
     * The shape of everything that is not an icon: a button, a field, a card. Its corners are the squircle's, [corner] dp
     * deep and never deeper than half of it, so that a button or a badge has squircle ends.
     */
    class Box(density: Float, private val top: Int, private val bottom: Int, corner: Int, stroke: Int) : Drawable() {
        constructor(ctx: Context, top: Int, bottom: Int = top, corner: Int = 20, stroke: Int = Color.TRANSPARENT) :
            this(ctx.resources.displayMetrics.density, top, bottom, corner, stroke)

        private val r = corner * density
        private val fill = Paint(Paint.ANTI_ALIAS_FLAG)
        private val edge = if (stroke == Color.TRANSPARENT) null else Paint(Paint.ANTI_ALIAS_FLAG).apply {
            style = Paint.Style.STROKE; color = stroke; strokeWidth = density
        }
        private val shape = Path()

        override fun onBoundsChange(b: Rect) {
            val i = (edge?.strokeWidth ?: 0f) / 2
            val w = b.width() / 2f - i
            val h = b.height() / 2f - i
            val c = minOf(r, w, h).coerceAtLeast(0f)
            shape.rewind()
            for (k in 0 until 96) {
                val x = kotlin.math.cos(2 * Math.PI * k / 96).toFloat()
                val y = kotlin.math.sin(2 * Math.PI * k / 96).toFloat()
                fun at(v: Float, half: Float) = Math.copySign(half - c + c * Math.pow(Math.abs(v).toDouble(), 2 / 2.8).toFloat(), v)
                val px = b.exactCenterX() + at(x, w)
                val py = b.exactCenterY() + at(y, h)
                if (k == 0) shape.moveTo(px, py) else shape.lineTo(px, py)
            }
            shape.close()
            fill.shader = LinearGradient(0f, b.top.toFloat(), 0f, b.bottom.toFloat(), top, bottom, Shader.TileMode.CLAMP)
        }

        override fun draw(canvas: Canvas) {
            canvas.drawPath(shape, fill)
            edge?.let { canvas.drawPath(shape, it) }
        }

        override fun getOutline(outline: Outline) = outline.setPath(shape)
        override fun setAlpha(alpha: Int) { fill.alpha = alpha; edge?.alpha = alpha }
        override fun setColorFilter(filter: ColorFilter?) { fill.colorFilter = filter }
        @Deprecated("Deprecated in Java") override fun getOpacity() = PixelFormat.TRANSLUCENT
    }

    /** What stands behind a dialog or a menu (res/drawable names it, for the theme): white, with squircle corners. */
    class Sheet : Drawable() {
        private var box: Box? = null
        override fun inflate(r: Resources, parser: XmlPullParser, attrs: AttributeSet, theme: Resources.Theme?) = Unit
        private fun box() = box ?: Box(Resources.getSystem().displayMetrics.density, Color.WHITE, Color.WHITE, 24, Color.TRANSPARENT).also { box = it }
        override fun onBoundsChange(b: Rect) { box().bounds = b }
        override fun draw(canvas: Canvas) = box().draw(canvas)
        override fun getOutline(outline: Outline) = box().getOutline(outline)
        override fun setAlpha(alpha: Int) = box().setAlpha(alpha)
        override fun setColorFilter(filter: ColorFilter?) = box().setColorFilter(filter)
        @Deprecated("Deprecated in Java") override fun getOpacity() = PixelFormat.TRANSLUCENT
    }

    /**
     * A squircle tile: one colour (lit from above), with an Etesian icon or a person's initials in white on it. The
     * sections of Home, the avatars of contacts and conversations.
     */
    class Tile(private val top: Int, private val bottom: Int, private val glyph: String? = null, private val initials: String = "",
               private val face: Typeface = bold, private val textScale: Float = 0.42f) : Drawable() {
        private val fill = Paint(Paint.ANTI_ALIAS_FLAG)
        private val label = Paint(Paint.ANTI_ALIAS_FLAG).apply { color = Color.WHITE; textAlign = Paint.Align.CENTER; typeface = face }
        private var shape = Path()
        private var icon: Drawable? = null

        override fun onBoundsChange(b: Rect) {
            val sz = minOf(b.width(), b.height()).toFloat()
            val l = b.left + (b.width() - sz) / 2
            val t = b.top + (b.height() - sz) / 2
            shape = squirclePath(sz, l, t)
            fill.shader = LinearGradient(0f, t, 0f, t + sz, top, bottom, Shader.TileMode.CLAMP)
            label.textSize = sz * textScale
            icon = glyph?.let { Icons.drawable(it, Color.WHITE) }?.apply {
                val pad = (sz * 0.22f).toInt()
                setBounds((l + pad).toInt(), (t + pad).toInt(), (l + sz - pad).toInt(), (t + sz - pad).toInt())
            }
        }

        override fun draw(canvas: Canvas) {
            canvas.drawPath(shape, fill)
            icon?.draw(canvas)
            if (icon == null && initials.isNotEmpty()) {
                val b = bounds
                canvas.drawText(initials, b.exactCenterX(), b.exactCenterY() - (label.descent() + label.ascent()) / 2, label)
            }
        }

        override fun setAlpha(alpha: Int) {}
        override fun setColorFilter(filter: ColorFilter?) {}
        @Deprecated("Deprecated in Java") override fun getOpacity() = PixelFormat.TRANSLUCENT

        companion object {
            /** A section's tile: its N9 application colour, a little lighter at the top. */
            fun section(color: Int, glyph: String) = Tile(lighten(color, 0.16f), color, glyph)
            /** A contact in a list: the dark squircle with white initials of the N9 Contacts list. */
            fun contact(name: String) = Tile(0xFF3A3A3A.toInt(), 0xFF0A0A0A.toInt(), initials = initials(name))
            /** A contact's own page: the big blue squircle with light initials. */
            fun hero(name: String) = Tile(0xFF7FB0D8.toInt(), 0xFF2A5B8A.toInt(), initials = initials(name), face = light, textScale = 0.38f)
            /** Who a conversation is with: initials for a name, the person icon for a bare number, on one of the avatar colours. */
            fun person(name: String, number: String): Tile {
                val tint = TINTS[(name.ifEmpty { number }).sumOf { it.code } % TINTS.size]
                return if (name.isNotEmpty() || number.none { it.isDigit() }) Tile(lighten(tint, 0.16f), tint, initials = initials(name.ifEmpty { number }))
                else Tile(lighten(tint, 0.16f), tint, glyph = "person")
            }

            private val TINTS = intArrayOf(0xFF007DC9.toInt(), 0xFF09A7CC.toInt(), 0xFF62B700.toInt(), 0xFF821DDE.toInt(), 0xFFCC09BA.toInt(), 0xFFEF5500.toInt(), 0xFFED9507.toInt(), 0xFF0067BC.toInt())
        }
    }

    /** The first letters of the first two words, upper case: "Ada Lovelace" is AL. */
    fun initials(name: String): String = name.trim().split(Regex("\\s+")).filter { it.isNotEmpty() }.take(2)
        .joinToString("") { String(Character.toChars(it.codePointAt(0))).uppercase() }.ifEmpty { "?" }

    fun lighten(color: Int, by: Float): Int = Color.rgb(
        (Color.red(color) + (255 - Color.red(color)) * by).toInt(), (Color.green(color) + (255 - Color.green(color)) * by).toInt(), (Color.blue(color) + (255 - Color.blue(color)) * by).toInt())

    fun darken(color: Int, by: Float): Int = Color.rgb((Color.red(color) * (1 - by)).toInt(), (Color.green(color) * (1 - by)).toInt(), (Color.blue(color) * (1 - by)).toInt())

    /** What an action button is for, by its colour. */
    enum class Look(private val top: Int, private val bottom: Int) {
        BLUE(0xFF2FBAEF.toInt(), 0xFF0091CB.toInt()), GREEN(0xFF7BBF45.toInt(), 0xFF55A32A.toInt()), GREY(0xFFC4C7C9.toInt(), 0xFFA3A7A9.toInt());

        fun box(ctx: Context) = Box(ctx, top, bottom)
    }

    /** An action button with squircle ends. */
    fun button(ctx: Context, label: CharSequence, look: Look = Look.BLUE): TextView = text(ctx, 15f, Color.WHITE).apply {
        text = label
        gravity = Gravity.CENTER
        minWidth = dp(ctx, 88)
        minHeight = dp(ctx, 40)
        setPadding(dp(ctx, 14), 0, dp(ctx, 14), 0)
        setShadowLayer(1f, 0f, -1f, 0x40000000)
        this.background = RippleDrawable(ColorStateList.valueOf(0x40FFFFFF), look.box(ctx), null)
        isClickable = true
        isFocusable = true
    }

    /** A plain text link: the quieter actions ("Try again", "Use another server"). */
    fun link(ctx: Context, label: CharSequence): TextView = text(ctx, 15f, BLUE).apply {
        text = label
        minHeight = dp(ctx, 44)
        gravity = Gravity.CENTER_VERTICAL
        setPadding(dp(ctx, 4), 0, dp(ctx, 4), 0)
        isClickable = true
        isFocusable = true
    }

    /** A one-line field on the white field of the other Etesian apps. */
    fun field(ctx: Context, hint: CharSequence, type: Int = InputType.TYPE_CLASS_TEXT): EditText = EditText(ctx).apply {
        this.hint = hint
        contentDescription = hint
        setSingleLine()
        inputType = type // after setSingleLine, which would put a password back in plain sight
        setTextSize(TypedValue.COMPLEX_UNIT_SP, 16f)
        setTextColor(TEXT)
        setHintTextColor(SECONDARY)
        typeface = regular
        background = Box(ctx, Color.WHITE, stroke = 0xFFBDBDBD.toInt())
        setPadding(dp(ctx, 12), dp(ctx, 10), dp(ctx, 12), dp(ctx, 10))
    }

    /** A note across the page: what is wrong ([error]) or what to know. */
    fun banner(ctx: Context, error: Boolean = true): TextView = text(ctx, 14f, if (error) NEGATIVE else 0xFF3C4043.toInt()).apply {
        background = Box(ctx, if (error) 0xFFFDECEA.toInt() else 0xFFE4EEF7.toInt(), corner = 14)
        setPadding(dp(ctx, 12), dp(ctx, 10), dp(ctx, 12), dp(ctx, 10))
        setLineSpacing(0f, 1.15f)
        visibility = View.GONE
    }

    /** The page's coloured title bar, as the web app's pages have it: the section's colour, the title in light type. */
    class Header(ctx: Context, titleText: CharSequence, color: Int) {
        val view = LinearLayout(ctx).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
            background = GradientDrawable(GradientDrawable.Orientation.TOP_BOTTOM, intArrayOf(lighten(color, 0.10f), darken(color, 0.06f)))
            minimumHeight = dp(ctx, 72)
            setPadding(dp(ctx, 16), dp(ctx, 8), dp(ctx, 12), dp(ctx, 8))
        }
        private val texts = LinearLayout(ctx).apply { orientation = LinearLayout.VERTICAL }
        val title: TextView = oneLine(text(ctx, 28f, Color.WHITE, light)).apply { text = titleText }
        val subtitle: TextView = oneLine(text(ctx, 14f, 0xE6FFFFFF.toInt())).apply { visibility = View.GONE }

        init {
            texts.addView(title)
            texts.addView(subtitle)
            view.addView(texts, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
        }

        fun subtitle(text: CharSequence) {
            subtitle.text = text
            subtitle.visibility = if (text.isEmpty()) View.GONE else View.VISIBLE
        }

        /** A button in the bar, on the translucent dark of the bar itself. */
        fun action(label: CharSequence, onClick: () -> Unit): TextView {
            val ctx = view.context
            val b = text(ctx, 15f, Color.WHITE).apply {
                text = label
                gravity = Gravity.CENTER
                minWidth = dp(ctx, 64)
                minHeight = dp(ctx, 40)
                setPadding(dp(ctx, 14), 0, dp(ctx, 14), 0)
                background = Box(ctx, 0x33000000)
                isClickable = true
                isFocusable = true
                setOnClickListener { onClick() }
            }
            view.addView(b, LinearLayout.LayoutParams(ViewGroup.LayoutParams.WRAP_CONTENT, ViewGroup.LayoutParams.WRAP_CONTENT).apply { marginStart = dp(ctx, 8) })
            return b
        }
    }

    /**
     * A row of a list, as every list of the app has them: a squircle picture, a title with a quieter line under it, and on
     * the right a short note or a button. With [separator] the line under it.
     */
    class Row(ctx: Context, separator: Boolean = true) {
        val view = LinearLayout(ctx).apply {
            orientation = LinearLayout.VERTICAL
            layoutParams = ViewGroup.MarginLayoutParams(ViewGroup.LayoutParams.MATCH_PARENT, ViewGroup.LayoutParams.WRAP_CONTENT)
        }
        val line = LinearLayout(ctx).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
            minimumHeight = dp(ctx, 64)
            setPadding(dp(ctx, 12), dp(ctx, 8), dp(ctx, 12), dp(ctx, 8))
            setBackgroundResource(R.drawable.row_bg)
        }
        val picture = android.widget.ImageView(ctx)
        val title: TextView = oneLine(text(ctx, 16f, TEXT, bold))
        val sub: TextView = oneLine(text(ctx, 14f, SECONDARY))
        val note: TextView = text(ctx, 12f, SECONDARY).apply { setPadding(dp(ctx, 8), 0, 0, 0) }

        init {
            line.addView(picture, LinearLayout.LayoutParams(dp(ctx, 43), dp(ctx, 43)))
            val texts = LinearLayout(ctx).apply { orientation = LinearLayout.VERTICAL; setPadding(dp(ctx, 11), 0, 0, 0) }
            texts.addView(title)
            texts.addView(sub)
            line.addView(texts, LinearLayout.LayoutParams(0, ViewGroup.LayoutParams.WRAP_CONTENT, 1f))
            line.addView(note)
            view.addView(line)
            if (separator) view.addView(separator(ctx))
        }

        fun set(titleText: CharSequence, subText: CharSequence = "", noteText: CharSequence = "") {
            title.text = titleText
            sub.text = subText
            sub.visibility = if (subText.isEmpty()) View.GONE else View.VISIBLE
            note.text = noteText
            note.visibility = if (noteText.isEmpty()) View.GONE else View.VISIBLE
        }

        /** A button at the row's right end: an icon of the design language, named for screen readers. */
        fun button(glyph: String, label: CharSequence, onClick: (View) -> Unit): View {
            val ctx = view.context
            val b = android.widget.ImageView(ctx).apply {
                setImageDrawable(Icons.drawable(glyph, SECONDARY))
                contentDescription = label
                setPadding(dp(ctx, 10), dp(ctx, 10), dp(ctx, 10), dp(ctx, 10))
                setBackgroundResource(R.drawable.row_bg)
                isClickable = true
                isFocusable = true
                setOnClickListener(onClick)
            }
            line.addView(b, LinearLayout.LayoutParams(dp(ctx, 44), dp(ctx, 44)))
            return b
        }
    }

    /** A squircle tile with a few letters on it: a file's kind by its ending ("PDF"), where the design language has no icon. */
    fun letters(text: String, color: Int = 0xFF6A6A6A.toInt()): Drawable = Tile(lighten(color, 0.16f), color, initials = text, textScale = if (text.length > 3) 0.24f else if (text.length > 2) 0.30f else 0.38f)

    /** A section's kind of tile with one of the design language's icons on it. */
    fun glyph(color: Int, glyph: String): Drawable = Tile.section(color, glyph)

    /** "12 KB", "3.4 MB": a file's size as the web app writes it. */
    fun size(bytes: Long): String {
        if (bytes < 1024) return "$bytes B"
        val units = listOf("KB", "MB", "GB", "TB")
        var n = bytes.toDouble()
        var i = -1
        do { n /= 1024; i++ } while (n >= 1024 && i < units.size - 1)
        return (if (n < 10) String.format(java.util.Locale.ROOT, "%.1f", n) else Math.round(n).toString()) + " " + units[i]
    }

    /** Clips a view to the N9 squircle (largest centred square). */
    fun squircle(view: View) {
        view.outlineProvider = object : ViewOutlineProvider() {
            override fun getOutline(v: View, outline: Outline) {
                val sz = minOf(v.width, v.height).toFloat()
                if (sz > 0f) outline.setPath(squirclePath(sz, (v.width - sz) / 2f, (v.height - sz) / 2f))
            }
        }
        view.clipToOutline = true
    }

    /**
     * Edge to edge: the header grows under the status bar (white icons on its colour), [bottom] gets the navigation
     * bar's and the keyboard's inset. When [bottom] is a [bar] of the page's own, it ends over the line of Android's
     * gestures and that strip is black; with navigation buttons it goes on under them, and on an Etesian phone the
     * system's toolbar is there.
     */
    fun setupWindow(activity: Activity, root: View, header: View, bottom: View, bar: Boolean = false) {
        activity.window.setDecorFitsSystemWindows(false)
        activity.window.insetsController?.setSystemBarsAppearance(
            WindowInsetsController.APPEARANCE_LIGHT_NAVIGATION_BARS,
            WindowInsetsController.APPEARANCE_LIGHT_STATUS_BARS or WindowInsetsController.APPEARANCE_LIGHT_NAVIGATION_BARS,
        )
        val hTop = header.paddingTop
        val bBottom = bottom.paddingBottom
        val face = bottom.background
        val ownBar = bar && !EtesianToolbar.isAvailable(activity)
        root.setOnApplyWindowInsetsListener { _, insets ->
            val bars = insets.getInsets(WindowInsets.Type.systemBars() or WindowInsets.Type.displayCutout() or WindowInsets.Type.ime())
            header.setPadding(header.paddingLeft, hTop + bars.top, header.paddingRight, header.paddingBottom)
            // Navigation buttons take taps; the gesture line does not.
            val line = ownBar && insets.getInsets(WindowInsets.Type.navigationBars()).bottom > 0 &&
                insets.getInsets(WindowInsets.Type.tappableElement()).bottom == 0
            if (ownBar) {
                bottom.background = if (!line) face else LayerDrawable(arrayOf(ColorDrawable(Color.BLACK), face)).apply { setLayerInsetBottom(1, bars.bottom) }
                val light = WindowInsetsController.APPEARANCE_LIGHT_NAVIGATION_BARS
                activity.window.insetsController?.setSystemBarsAppearance(if (line && bottom.visibility == View.VISIBLE) 0 else light, light)
            }
            bottom.setPadding(bottom.paddingLeft, bottom.paddingTop, bottom.paddingRight, bBottom + bars.bottom)
            root.setPadding(bars.left, 0, bars.right, 0)
            insets
        }
    }
}
