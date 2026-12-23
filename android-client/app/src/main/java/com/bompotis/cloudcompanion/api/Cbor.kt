// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
package com.bompotis.cloudcompanion.api

import java.io.ByteArrayOutputStream

/**
 * The part of CBOR (RFC 8949) the phecloud protocol uses (internal/proto/proto.go): every frame is one map with text keys.
 * Values are Long (any integer), Double, Boolean, String, ByteArray, List, Map and null.
 */
object Cbor {
    class Malformed(message: String) : Exception(message)

    fun encode(value: Any?): ByteArray = ByteArrayOutputStream().also { write(it, value) }.toByteArray()

    private fun head(out: ByteArrayOutputStream, major: Int, n: Long) {
        val m = major shl 5
        when {
            n < 0 -> { out.write(m or 27); for (s in 56 downTo 0 step 8) out.write((n ushr s).toInt() and 0xff) } // above 2^63: unsigned
            n < 24 -> out.write(m or n.toInt())
            n < 0x100 -> { out.write(m or 24); out.write(n.toInt()) }
            n < 0x10000 -> { out.write(m or 25); out.write((n shr 8).toInt()); out.write(n.toInt() and 0xff) }
            n < 0x100000000 -> { out.write(m or 26); for (s in 24 downTo 0 step 8) out.write((n shr s).toInt() and 0xff) }
            else -> { out.write(m or 27); for (s in 56 downTo 0 step 8) out.write((n shr s).toInt() and 0xff) }
        }
    }

    private fun write(out: ByteArrayOutputStream, v: Any?) {
        when (v) {
            null -> out.write(0xf6)
            is Boolean -> out.write(if (v) 0xf5 else 0xf4)
            is Int -> write(out, v.toLong())
            is Long -> if (v >= 0) head(out, 0, v) else head(out, 1, -1 - v)
            is Double -> {
                out.write(0xfb)
                val bits = java.lang.Double.doubleToRawLongBits(v)
                for (s in 56 downTo 0 step 8) out.write((bits ushr s).toInt() and 0xff)
            }
            is Float -> write(out, v.toDouble())
            is ByteArray -> { head(out, 2, v.size.toLong()); out.write(v) }
            is String -> { val b = v.toByteArray(Charsets.UTF_8); head(out, 3, b.size.toLong()); out.write(b) }
            is List<*> -> { head(out, 4, v.size.toLong()); v.forEach { write(out, it) } }
            is Map<*, *> -> {
                head(out, 5, v.size.toLong())
                v.forEach { (k, x) -> write(out, k as String); write(out, x) }
            }
            else -> throw IllegalArgumentException("cannot encode ${v.javaClass.name}")
        }
    }

    /** Decodes one value; a frame is a map with text keys. */
    fun decode(data: ByteArray): Any? {
        val r = Reader(data)
        val v = r.value(0)
        if (r.pos != data.size) throw Malformed("data after the value")
        return v
    }

    @Suppress("UNCHECKED_CAST")
    fun decodeMap(data: ByteArray): Map<String, Any?> =
        decode(data) as? Map<String, Any?> ?: throw Malformed("not a map")

    private object Break

    private class Reader(val b: ByteArray) {
        var pos = 0

        fun byte(): Int {
            if (pos >= b.size) throw Malformed("cut short")
            return b[pos++].toInt() and 0xff
        }

        fun uint(info: Int): Long = when {
            info < 24 -> info.toLong()
            info == 24 -> byte().toLong()
            info == 25 -> (byte().toLong() shl 8) or byte().toLong()
            info == 26 -> { var n = 0L; repeat(4) { n = (n shl 8) or byte().toLong() }; n }
            info == 27 -> { var n = 0L; repeat(8) { n = (n shl 8) or byte().toLong() }; n }
            else -> throw Malformed("bad length")
        }

        fun take(n: Long): ByteArray {
            if (n < 0 || n > b.size - pos) throw Malformed("cut short")
            return b.copyOfRange(pos, pos + n.toInt()).also { pos += n.toInt() }
        }

        fun chunks(major: Int): ByteArray {
            val out = ByteArrayOutputStream()
            while (true) {
                val h = byte()
                if (h == 0xff) return out.toByteArray()
                if (h shr 5 != major) throw Malformed("bad chunk")
                out.write(take(uint(h and 31)))
            }
        }

        fun value(depth: Int): Any? {
            if (depth > 32) throw Malformed("nested too deep")
            val h = byte()
            val major = h shr 5
            val info = h and 31
            return when (major) {
                0 -> uint(info)
                1 -> -1 - uint(info)
                2 -> if (info == 31) chunks(2) else take(uint(info))
                3 -> String(if (info == 31) chunks(3) else take(uint(info)), Charsets.UTF_8)
                4 -> {
                    val list = ArrayList<Any?>()
                    if (info == 31) {
                        while (true) { val v = value(depth + 1); if (v === Break) break; list.add(v) }
                    } else {
                        val n = uint(info)
                        if (n < 0 || n > b.size - pos) throw Malformed("bad array length")
                        repeat(n.toInt()) { list.add(item(depth)) }
                    }
                    list
                }
                5 -> {
                    val map = LinkedHashMap<String, Any?>()
                    if (info == 31) {
                        while (true) { val k = value(depth + 1); if (k === Break) break; map[k.toString()] = item(depth) }
                    } else {
                        val n = uint(info)
                        if (n < 0 || n > b.size - pos) throw Malformed("bad map length")
                        repeat(n.toInt()) { val k = item(depth); map[k.toString()] = item(depth) }
                    }
                    map
                }
                6 -> { uint(info); item(depth) } // a tag: its content
                else -> when (info) {
                    20 -> false
                    21 -> true
                    22, 23 -> null
                    25 -> half((byte() shl 8) or byte())
                    26 -> java.lang.Float.intBitsToFloat(uint(26).toInt()).toDouble()
                    27 -> java.lang.Double.longBitsToDouble(uint(27))
                    31 -> Break
                    else -> throw Malformed("unknown simple value")
                }
            }
        }

        private fun item(depth: Int): Any? = value(depth + 1).also { if (it === Break) throw Malformed("stray break") }

        private fun half(h: Int): Double {
            val exp = (h shr 10) and 0x1f
            val mant = h and 0x3ff
            val v = when (exp) {
                0 -> Math.scalb(mant.toDouble(), -24)
                31 -> if (mant == 0) Double.POSITIVE_INFINITY else Double.NaN
                else -> Math.scalb((mant + 1024).toDouble(), exp - 25)
            }
            return if (h and 0x8000 != 0) -v else v
        }
    }
}
