// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.api

/**
 * Layer geometry and hit-testing of the cloud browser's page, by the same rules as the web app (web/src/hit.ts) and the C
 * core: the topmost layer under the point wins, then the smallest tap region inside it. Fixed layers are tapped in layer
 * coordinates, scroll layers in content coordinates, page and sticky points in document coordinates.
 */
object Hit {
    class Point(var x: Float, var y: Float)
    class Rect(val x: Float, val y: Float, val w: Float, val h: Float)
    class Result(val layer: Int, val region: Region?, val tapLayer: Int, val tapX: Float, val tapY: Float)

    /**
     * Screen y of a layer's top edge for the page scroll [scroll], in a window [viewH] high. The server placed the page's
     * fixed parts in its own window, [windowH] high: where that is shorter than this one, those of its lower half keep their
     * distance to the bottom (a bar at the foot of the page stays at the foot of the screen).
     */
    fun layerScreenY(l: Layer, scroll: Float, viewH: Float, windowH: Float = viewH): Float {
        if (l.kind == "fixed") return if (viewH > windowH && l.y + l.h / 2f > windowH / 2f) l.y + viewH - windowH else l.y.toFloat()
        var y = l.y - scroll
        if (l.kind == "scroll") return y
        if (l.top != null) { if (y < l.top) y = l.top.toFloat() }
        else if (l.bottom != null) { if (y + l.h > viewH - l.bottom) y = viewH - l.bottom - l.h }
        return y
    }

    /** What is under the window point ([sx], [sy]); [local] is the scroll boxes' own scroll, by layer id. */
    fun test(layers: List<Layer>, regions: List<Region>, scroll: Float, local: Map<Int, Point>, sx: Float, sy: Float, viewH: Float, windowH: Float = viewH): Result {
        var top: Layer? = null
        for (l in layers) {
            val y = layerScreenY(l, scroll, viewH, windowH)
            if (sx < l.x || sx >= l.x + l.w || sy < y || sy >= y + l.h) continue
            val t = top
            if (t == null || l.z > t.z || (l.z == t.z && l.id > t.id)) top = l
        }
        var layer = 0
        var lx = sx
        var ly = sy + scroll
        top?.let { t ->
            layer = t.id
            lx = sx - t.x
            ly = sy - layerScreenY(t, scroll, viewH, windowH)
            if (t.kind == "scroll") {
                lx += local[t.id]?.x ?: t.sx.toFloat()
                ly += local[t.id]?.y ?: t.sy.toFloat()
            }
        }
        var best: Region? = null
        for (r in regions) {
            if (r.layer != layer) continue
            if (lx < r.x || lx >= r.x + r.w || ly < r.y || ly >= r.y + r.h) continue
            val b = best
            if (b == null || r.w * r.h < b.w * b.h) best = r
        }
        val t = top
        return if (t != null && t.kind != "sticky") Result(layer, best, layer, lx, ly) else Result(layer, best, 0, sx, sy + scroll)
    }

    /** A region's rectangle in the window (for the tap highlight); null when its layer is gone. */
    fun regionRect(layers: List<Layer>, r: Region, scroll: Float, local: Map<Int, Point>, viewH: Float, windowH: Float = viewH): Rect? {
        if (r.layer == 0) return Rect(r.x.toFloat(), r.y - scroll, r.w.toFloat(), r.h.toFloat())
        val l = layers.firstOrNull { it.id == r.layer } ?: return null
        val sy = layerScreenY(l, scroll, viewH, windowH)
        if (l.kind == "scroll") {
            val sx0 = local[l.id]?.x ?: l.sx.toFloat()
            val sy0 = local[l.id]?.y ?: l.sy.toFloat()
            return Rect(l.x + r.x - sx0, sy + r.y - sy0, r.w.toFloat(), r.h.toFloat())
        }
        return Rect((l.x + r.x).toFloat(), sy + r.y, r.w.toFloat(), r.h.toFloat())
    }
}
