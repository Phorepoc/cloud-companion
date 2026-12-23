// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.ui

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.os.Handler
import android.os.Looper
import android.util.LruCache
import android.widget.ImageView
import com.bompotis.cloudcompanion.R
import com.bompotis.cloudcompanion.api.Rest
import java.util.concurrent.Executors

/**
 * The pictures the server sends (thumbnails, previews, image files), loaded off the main thread and kept in memory while
 * there is room. A picture is named by a [key] that stays the same when the ticket in its address changes.
 */
object Pictures {
    /** One picture of a viewer's list: what to show and what to call it; [sharp]: where the picture is in full, for a closer look. */
    class Item(val key: String, val address: String, val title: String, val video: String = "", val sharp: String = "")

    /** What the picture viewer shows: set by the screen that opens it (the lists are too long for an intent). */
    @Volatile var shown: List<Item> = emptyList()

    private val pool = Executors.newFixedThreadPool(4)
    private val main = Handler(Looper.getMainLooper())
    private val memory = object : LruCache<String, Bitmap>((Runtime.getRuntime().maxMemory() / 6).toInt()) {
        override fun sizeOf(key: String, value: Bitmap) = value.byteCount
    }

    /**
     * Shows the picture at [address] in [view], scaled down to about [side] pixels on its longer side; [failed] runs when it
     * could not be loaded. A view that was given another picture meanwhile keeps that one.
     */
    fun into(view: ImageView, rest: Rest?, key: String, address: String, side: Int, failed: () -> Unit = {}) {
        val k = "$key@$side"
        view.setTag(R.id.picture_key, k)
        memory.get(k)?.let { view.setImageBitmap(it); return }
        view.setImageDrawable(null)
        if (rest == null) return
        pool.execute {
            val bmp = try {
                val bytes = rest.read(address) { stream, _ -> stream.readBytes() }
                val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
                BitmapFactory.decodeByteArray(bytes, 0, bytes.size, bounds)
                var sample = 1
                while (maxOf(bounds.outWidth, bounds.outHeight) / (sample * 2) >= side) sample *= 2
                BitmapFactory.decodeByteArray(bytes, 0, bytes.size, BitmapFactory.Options().apply { inSampleSize = sample })
            } catch (e: Exception) { null } catch (e: OutOfMemoryError) { null }
            if (bmp != null) memory.put(k, bmp)
            main.post {
                if (view.getTag(R.id.picture_key) != k) return@post
                if (bmp != null) view.setImageBitmap(bmp) else failed()
            }
        }
    }

    /**
     * Replaces the picture in [view] with the one at [address] at up to [pixels] pixels in all, for a closer look: what the view
     * shows stays until the sharper one is there, and stays for good when that one cannot be read. Not kept in memory:
     * one such picture is as large as many of the others.
     */
    fun sharper(view: ImageView, rest: Rest?, address: String, pixels: Long) {
        if (rest == null || address.isEmpty()) return
        val k = view.getTag(R.id.picture_key) ?: return
        val had = view.drawable?.intrinsicWidth ?: 0
        pool.execute {
            val bmp = try {
                val bytes = rest.read(address) { stream, _ -> stream.readBytes() }
                val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
                BitmapFactory.decodeByteArray(bytes, 0, bytes.size, bounds)
                var sample = 1
                while (bounds.outWidth.toLong() * bounds.outHeight / (sample * sample) > pixels) sample *= 2
                if (bounds.outWidth / sample <= had) null // no sharper than what is shown
                else BitmapFactory.decodeByteArray(bytes, 0, bytes.size, BitmapFactory.Options().apply { inSampleSize = sample })
            } catch (e: Exception) { null } catch (e: OutOfMemoryError) { null }
            if (bmp != null) main.post { if (view.getTag(R.id.picture_key) == k) view.setImageBitmap(bmp) }
        }
    }
}
