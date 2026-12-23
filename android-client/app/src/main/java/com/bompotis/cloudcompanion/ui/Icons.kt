// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.graphics.Canvas
import android.graphics.ColorFilter
import android.graphics.Matrix
import android.graphics.Paint
import android.graphics.Path
import android.graphics.PixelFormat
import android.graphics.drawable.Drawable
import androidx.core.graphics.PathParser

/**
 * The icons this app shows: the line icons of the Etesian Design Language (github.com/Etesian-design/design,
 * packages/vue/src/components/icons.ts, AGPL-3.0-only), the same ones the web app uses, copied as they are. 24 x 24 grid,
 * 2 px stroke, round caps; stroke only.
 */
object Icons {
    private val paths = mapOf(
        "globe" to "M12 3a9 9 0 1 1 0 18 9 9 0 0 1 0-18zM3 12h18M12 3c3 3.5 3 14.5 0 18M12 3c-3 3.5-3 14.5 0 18",
        "message" to "M4 5h16v11H9l-5 4V5z",
        "mail" to "M3 6h18v12H3zM3 6l9 7 9-7",
        "calendar" to "M4 6h16v14H4zM4 10h16M8 3v5M16 3v5",
        "person" to "M12 4a4 4 0 1 1 0 8 4 4 0 0 1 0-8zM4 21a8 8 0 0 1 16 0",
        "folder" to "M3 6h6l2 2h10v11H3z",
        "photo" to "M3 5h18v14H3zM3 16l5-5 4 4 3-3 6 6M15.5 8.5h.01",
        "rss" to "M5 5a14 14 0 0 1 14 14M5 11a8 8 0 0 1 8 8M6 18h.01",
        "music" to "M9 18V5l11-2v13M9 18a3 3 0 1 1-6 0 3 3 0 0 1 6 0zM20 16a3 3 0 1 1-6 0 3 3 0 0 1 6 0z",
        "phone" to "M6 3h3l2 5-2.5 1.5a11 11 0 0 0 6 6L16 13l5 2v3a3 3 0 0 1-3 3A15 15 0 0 1 3 6a3 3 0 0 1 3-3z",
        "settings" to "M12 9a3 3 0 1 1 0 6 3 3 0 0 1 0-6zM12 3v3M12 18v3M3 12h3M18 12h3M5.6 5.6l2.1 2.1M16.3 16.3l2.1 2.1M5.6 18.4l2.1-2.1M16.3 7.7l2.1-2.1",
        "split" to "M4 5h16v14H4zM12 5v14",
        "window" to "M4 5h16v14H4zM4 9h16",
        "grid" to "M5 5h5v5H5zM14 5h5v5h-5zM5 14h5v5H5zM14 14h5v5h-5z",
        "list" to "M8 6h12M8 12h12M8 18h12M4 6h.01M4 12h.01M4 18h.01",
        "data" to "M8 20V5M4.5 8.5 8 5l3.5 3.5M16 4v15M12.5 15.5 16 19l3.5-3.5",
        "refresh" to "M19 12a7 7 0 1 1-2-4.9M19 4v4h-4",
        "save" to "M5 4h11l3 3v13H5zM8 4v5h7V4M8 20v-6h8v6",
        "bag" to "M5 8h14l-1 12H6zM9 8V6a3 3 0 0 1 6 0v2",
        "back" to "M15 5l-7 7 7 7",
        "chevron-right" to "M9 5l7 7-7 7",
        "search" to "M10.5 4a6.5 6.5 0 1 1 0 13 6.5 6.5 0 0 1 0-13zM15.5 15.5L20 20",
        "add" to "M12 5v14M5 12h14",
        "close" to "M6 6l12 12M18 6L6 18",
        "info" to "M12 3a9 9 0 1 1 0 18 9 9 0 0 1 0-18zM12 11v6M12 7.5h.01",
        "warning" to "M12 3l10 18H2L12 3zM12 10v5M12 18h.01",
        "more-vert" to "M12 5h.01M12 12h.01M12 19h.01",
        "check" to "M5 12.5l4.5 4.5L19 7",
        "edit" to "M4 20h4L19 9l-4-4L4 16v4zM13 7l4 4",
        "share" to "M12 4v11M7 9l5-5 5 5M5 14v6h14v-6",
        "star" to "M12 3l2.7 5.6 6.1.9-4.4 4.3 1 6.1L12 17l-5.4 2.9 1-6.1L3.2 9.5l6.1-.9z",
        "lock" to "M6 11h12v10H6zM8 11V7a4 4 0 0 1 8 0v4",
        "clock" to "M12 3a9 9 0 1 1 0 18 9 9 0 0 1 0-18zM12 7v5l3 2",
        "location" to "M12 21s-6-5.7-6-11a6 6 0 0 1 12 0c0 5.3-6 11-6 11zM12 8a2 2 0 1 1 0 4 2 2 0 0 1 0-4z",
        "play" to "M7 4l13 8-13 8z",
        "undo" to "M9 14L4 9l5-5M4 9h10a6 6 0 0 1 0 12h-3",
        "attach" to "M16.5 6.5 8.6 14.4a2 2 0 0 0 2.8 2.8l8-8a4 4 0 0 0-5.6-5.6l-8 8a6 6 0 0 0 8.5 8.5l7-7",
        "delete" to "M5 7h14M10 7V4h4v3M7 7l1 13h8l1-13",
        "pause" to "M6 4h4v16H6zM14 4h4v16h-4z",
        "chevron-down" to "M5 9l7 7 7-7",
    )

    fun path(name: String): Path = PathParser.createPathFromPathData(paths[name] ?: paths.getValue("info"))

    /** The icon [name] as a drawable of one colour, scaled to its bounds. */
    fun drawable(name: String, color: Int): Drawable = Glyph(path(name), color)

    private class Glyph(private val source: Path, color: Int) : Drawable() {
        private val paint = Paint(Paint.ANTI_ALIAS_FLAG).apply {
            style = Paint.Style.STROKE
            strokeCap = Paint.Cap.ROUND
            strokeJoin = Paint.Join.ROUND
            this.color = color
        }
        private val scaled = Path()

        override fun onBoundsChange(b: android.graphics.Rect) {
            val s = minOf(b.width(), b.height()) / 24f
            source.transform(Matrix().apply { setScale(s, s); postTranslate(b.left + (b.width() - 24 * s) / 2, b.top + (b.height() - 24 * s) / 2) }, scaled)
            paint.strokeWidth = 2f * s
        }

        override fun draw(canvas: Canvas) = canvas.drawPath(scaled, paint)
        override fun setAlpha(alpha: Int) { paint.alpha = alpha }
        override fun setColorFilter(filter: ColorFilter?) { paint.colorFilter = filter }
        @Deprecated("Deprecated in Java") override fun getOpacity() = PixelFormat.TRANSLUCENT
        override fun getIntrinsicWidth() = -1
        override fun getIntrinsicHeight() = -1
    }
}
