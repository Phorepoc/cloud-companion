// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.animation.ValueAnimator
import android.annotation.SuppressLint
import android.content.Context
import android.graphics.Matrix
import android.graphics.drawable.Drawable
import android.view.GestureDetector
import android.view.MotionEvent
import android.view.ScaleGestureDetector
import android.widget.ImageView
import com.bompotis.cloudcompanion.api.Zoom
import kotlin.math.abs
import kotlin.math.min

/**
 * A picture that fits its view and can be looked at closer: two fingers apart or together change its size around the
 * point between them, one finger moves a larger picture, a double tap goes in around the tapped point and out again.
 * The picture moves with the fingers. While it just fits, a sideways swipe is left to what holds the view (the viewer's
 * pages); so is one that pulls a larger picture past its edge.
 */
@SuppressLint("ClickableViewAccessibility")
class ZoomImageView(context: Context) : ImageView(context) {
    var zoom = Zoom(); private set
    /** Called when the picture came to rest larger than [Zoom.SHARPER] times its fit. */
    var onCloser: () -> Unit = {}

    private val matrixNow = Matrix()
    private var animator: ValueAnimator? = null
    private var gesture = NONE // what this touch is doing

    private val scales = ScaleGestureDetector(context, object : ScaleGestureDetector.SimpleOnScaleGestureListener() {
        override fun onScaleBegin(d: ScaleGestureDetector): Boolean { gesture = OURS; parent?.requestDisallowInterceptTouchEvent(true); return frame() != null }
        override fun onScale(d: ScaleGestureDetector): Boolean {
            val f = frame() ?: return false
            set(zoom.pinched(d.scaleFactor, d.focusX - width / 2f, d.focusY - height / 2f, f))
            return true
        }
        override fun onScaleEnd(d: ScaleGestureDetector) { if (zoom.scale >= Zoom.SHARPER) onCloser() }
    })

    private val taps = GestureDetector(context, object : GestureDetector.SimpleOnGestureListener() {
        override fun onDown(e: MotionEvent) = true
        override fun onScroll(e1: MotionEvent?, e2: MotionEvent, dx: Float, dy: Float): Boolean {
            val f = frame() ?: return false
            if (gesture == THEIRS || e2.pointerCount > 1) return false
            val to = zoom.dragged(-dx, -dy, f)
            if (gesture == NONE) {
                // the first move decides: a sideways pull the picture cannot follow belongs to the pages
                gesture = if (to.x == zoom.x && abs(dx) > abs(dy)) THEIRS else OURS
                parent?.requestDisallowInterceptTouchEvent(gesture == OURS)
                if (gesture == THEIRS) return false
            }
            set(to)
            return true
        }
        override fun onDoubleTap(e: MotionEvent): Boolean {
            val f = frame() ?: return false
            glide(zoom.doubleTapped(e.x - width / 2f, e.y - height / 2f, f))
            return true
        }
    })

    init { scaleType = ScaleType.MATRIX }

    override fun onTouchEvent(event: MotionEvent): Boolean {
        if (event.actionMasked == MotionEvent.ACTION_DOWN) {
            gesture = NONE
            animator?.cancel()
            // a larger picture keeps its touches until the first move shows whose they are; a fitted one leaves swipes to the pages
            if (zoom.zoomed) parent?.requestDisallowInterceptTouchEvent(true)
        }
        if (event.pointerCount > 1) parent?.requestDisallowInterceptTouchEvent(true) // two fingers are never a page swipe
        scales.onTouchEvent(event)
        if (!scales.isInProgress) taps.onTouchEvent(event)
        return true
    }

    override fun setImageDrawable(drawable: Drawable?) {
        super.setImageDrawable(drawable)
        place()
    }

    override fun onSizeChanged(w: Int, h: Int, oldw: Int, oldh: Int) {
        super.onSizeChanged(w, h, oldw, oldh)
        frame()?.let { zoom = zoom.within(it) }
        place()
    }

    /** Back to the size that fits. */
    fun reset() { animator?.cancel(); zoom = Zoom(); place() }

    private fun frame(): Zoom.Frame? {
        val d = drawable ?: return null
        if (width == 0 || height == 0 || d.intrinsicWidth <= 0 || d.intrinsicHeight <= 0) return null
        val fit = min(width.toFloat() / d.intrinsicWidth, height.toFloat() / d.intrinsicHeight)
        return Zoom.Frame(width.toFloat(), height.toFloat(), d.intrinsicWidth * fit, d.intrinsicHeight * fit)
    }

    private fun set(to: Zoom) { zoom = to; place() }

    private fun glide(to: Zoom) {
        val from = zoom
        animator?.cancel()
        animator = ValueAnimator.ofFloat(0f, 1f).apply {
            duration = 180
            addUpdateListener { a ->
                val t = a.animatedValue as Float
                set(Zoom(from.scale + (to.scale - from.scale) * t, from.x + (to.x - from.x) * t, from.y + (to.y - from.y) * t))
                if (t == 1f && to.scale >= Zoom.SHARPER) onCloser()
            }
            start()
        }
    }

    private fun place() {
        val f = frame() ?: return
        val d = drawable ?: return
        val s = f.fitW / d.intrinsicWidth * zoom.scale
        matrixNow.setScale(s, s)
        matrixNow.postTranslate(width / 2f + zoom.x - d.intrinsicWidth * s / 2f, height / 2f + zoom.y - d.intrinsicHeight * s / 2f)
        imageMatrix = matrixNow
    }

    private companion object {
        const val NONE = 0
        const val OURS = 1
        const val THEIRS = 2
    }
}
