// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.api

/**
 * Where a picture stands in its view: [scale] times the size that fits the view, its middle [x], [y] pixels from the
 * view's middle. [Frame] is what it stands in: the view's size and the picture's size when it just fits.
 * A picture is never smaller than its fit nor larger than [MAX] times it, and no edge of it comes inside the view while
 * it is larger than the view on that side.
 */
data class Zoom(val scale: Float = 1f, val x: Float = 0f, val y: Float = 0f) {
    class Frame(val viewW: Float, val viewH: Float, val fitW: Float, val fitH: Float)

    val zoomed: Boolean get() = scale > 1.01f

    /** Two fingers moved apart or together by [factor] around the point [fx], [fy] (from the view's middle): the picture under them stays under them. */
    fun pinched(factor: Float, fx: Float, fy: Float, f: Frame): Zoom {
        val to = (scale * factor).coerceIn(1f, MAX)
        val by = to / scale
        return Zoom(to, fx + (x - fx) * by, fy + (y - fy) * by).within(f)
    }

    /** A finger moved the picture by [dx], [dy]. */
    fun dragged(dx: Float, dy: Float, f: Frame): Zoom = Zoom(scale, x + dx, y + dy).within(f)

    /** A double tap at [fx], [fy] (from the view's middle): in to [TAP] times around that point, or back out to the fit. */
    fun doubleTapped(fx: Float, fy: Float, f: Frame): Zoom = if (zoomed) Zoom() else pinched(TAP / scale, fx, fy, f)

    fun within(f: Frame): Zoom {
        fun side(at: Float, picture: Float, view: Float): Float { val room = (picture * scale - view) / 2; return if (room <= 0f) 0f else at.coerceIn(-room, room) }
        return Zoom(scale, side(x, f.fitW, f.viewW), side(y, f.fitH, f.viewH))
    }

    companion object {
        const val MAX = 5f
        const val TAP = 2.5f
        /** From where a sharper picture is worth loading. */
        const val SHARPER = 1.5f
    }
}
