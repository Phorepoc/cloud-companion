// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.api

import kotlin.math.abs
import kotlin.math.roundToInt

/**
 * The cloud browser's window on the server for a view of this phone: [width] x [height] in the server's pixels, drawn at
 * [zoom] percent. The page comes in those pixels; at a scale the server lays it out for a window that many times narrower
 * and draws it that many times larger.
 */
class BrowserWindow(val width: Int, val height: Int, val zoom: Int) {
    companion object {
        /** The scales the server draws at (internal/proto ZoomLadder). */
        val LADDER = listOf(100, 125, 150, 200, 250, 300)
        // a window this many pixels wide, or a multiple, is a whole number of the page's pixels at the scale
        private val EVEN = mapOf(100 to 1, 125 to 5, 150 to 3, 200 to 2, 250 to 5, 300 to 3)
        // the server's limits for a window (internal/server/viewport.go)
        private const val MIN = 240
        private const val MAX_W = 2560
        private const val MAX_H = 1600

        /**
         * The window for a view of [viewW] x [viewH] screen pixels at the screen's [density]. With [scales] (the server
         * draws at scales) it is the view in the screen's own pixels, at the ladder's scale nearest to the density: every
         * pixel of the page is one of the screen. It is cut to a width the scale divides evenly, a few pixels at most, and
         * to the server's largest: a tall phone's window ends above the screen's bottom. Without scales it is the view as a
         * page sees it (CSS pixels), and the page is stretched over the screen.
         */
        fun of(viewW: Int, viewH: Int, density: Float, scales: Boolean): BrowserWindow {
            val zoom = if (scales) LADDER.minBy { abs(it - density * 100) } else 100
            if (zoom == 100) {
                return BrowserWindow((viewW / density).roundToInt().coerceIn(MIN, MAX_W), (viewH / density).roundToInt().coerceIn(MIN, MAX_H), 100)
            }
            val even = EVEN.getValue(zoom)
            return BrowserWindow((viewW.coerceAtMost(MAX_W) / even * even).coerceAtLeast(MIN), viewH.coerceIn(MIN, MAX_H), zoom)
        }
    }
}
