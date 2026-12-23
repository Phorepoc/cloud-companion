// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion

import com.bompotis.cloudcompanion.api.Zoom
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

/** The picture viewer's zoom: what a pinch, a drag and a double tap make of where the picture stands. */
class ZoomTest {
    // a landscape picture in a portrait view: it fits the width, with black above and below
    private val f = Zoom.Frame(1000f, 2000f, 1000f, 750f)

    @Test fun aPinchKeepsThePictureUnderTheFingers() {
        val z = Zoom().pinched(2f, 300f, 0f, f)
        assertEquals(2f, z.scale, 0.001f)
        // the point under the fingers was 300 right of the picture's middle; at twice the size it is 600 right of it, still at 300 in the view
        assertEquals(-300f, z.x, 0.001f)
        assertEquals(0f, z.y, 0.001f) // 1500 high in a view of 2000: it stays in the middle
        assertTrue(z.zoomed)
    }

    @Test fun aPictureIsNeverSmallerThanItsFitNorHuge() {
        assertEquals(Zoom(), Zoom().pinched(0.4f, 200f, 300f, f))
        assertFalse(Zoom().pinched(0.4f, 200f, 300f, f).zoomed)
        assertEquals(Zoom.MAX, Zoom().pinched(3f, 0f, 0f, f).pinched(3f, 0f, 0f, f).scale, 0.001f)
        // out again from a corner: back in the middle
        assertEquals(Zoom(), Zoom().pinched(4f, 500f, 300f, f).pinched(0.1f, -400f, 0f, f))
    }

    @Test fun aDragStopsAtThePicturesEdges() {
        val z = Zoom(4f) // 4000 x 3000 in 1000 x 2000: 1500 of room each side across, 500 up and down
        assertEquals(Zoom(4f, 200f, -100f), z.dragged(200f, -100f, f))
        assertEquals(Zoom(4f, 1500f, 500f), z.dragged(9000f, 9000f, f))
        assertEquals(Zoom(4f, -1500f, -500f), z.dragged(-9000f, -9000f, f))
        assertEquals(Zoom(), Zoom().dragged(50f, 50f, f)) // a fitted picture does not move: the swipe is the pager's
        assertEquals(Zoom(4f, 1500f, 0f), Zoom(4f, 1500f, 0f).dragged(30f, 0f, f)) // at its edge it moves no further
    }

    @Test fun aDoubleTapGoesInAroundThePointAndOutAgain() {
        val z = Zoom().doubleTapped(-200f, 100f, f)
        assertEquals(Zoom.TAP, z.scale, 0.001f)
        assertEquals(300f, z.x, 0.001f)  // -200 + 200 * 2.5
        assertEquals(0f, z.y, 0.001f)    // 1875 high: no room to move up or down
        assertEquals(Zoom(), z.doubleTapped(0f, 0f, f))
    }
}
